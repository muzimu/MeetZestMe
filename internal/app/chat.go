package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

func readPreferences(raw string) map[string]string {
	var values map[string]string
	_ = json.Unmarshal([]byte(raw), &values)
	return values
}

func mergePreferences(previous, changes map[string]string) map[string]string {
	merged := make(map[string]string)
	for name, value := range previous {
		merged[name] = value
	}
	for name, value := range changes {
		if value == "" {
			delete(merged, name)
		} else {
			merged[name] = value
		}
	}
	return merged
}

// 只对完整、无歧义的指令走快捷路径，带条件的自然语言仍交给意图提取器。
func quickIntent(e Event, in chatInput) (chatDecision, bool) {
	if e.ActivePlan == 0 || e.Stale || e.Result == nil || len(e.Result.Candidates) == 0 {
		return chatDecision{}, false
	}
	question := strings.TrimRight(strings.TrimSpace(in.Question), "。！!")
	patch := intentPatch{}
	switch question {
	case "换一批", "再换一批", "换一批地点":
		patch.Intent = "refresh"
	default:
		sort := map[string]string{
			"按评分排序": "rating", "按评分排一下": "rating", "按评分高低排一下": "rating", "口碑优先": "rating",
			"按平均用时排序": "mean", "平均最快": "mean", "最均衡": "variance", "按用时差排序": "variance",
			"最远优先": "balanced", "按最长用时排序": "balanced",
		}[question]
		if sort == "" {
			return chatDecision{}, false
		}
		patch.Intent, patch.Sort = "sort", &sort
	}
	d, err := resolveIntent(e, in, patch)
	return d, err == nil && d.Intent == patch.Intent
}

func venueOrder(candidates []Candidate) []string {
	names := make([]string, len(candidates))
	for i, candidate := range candidates {
		names[i] = candidate.Place.Name
	}
	return names
}

func sortAnswer(result *Result) string {
	label := map[string]string{"mean": "平均用时最短", "variance": "大家用时最接近", "balanced": "最远成员用时最短", "rating": "评分最高"}[result.Options.Sort]
	return fmt.Sprintf("已按%s优先重新排列，排在第一的是「%s」。", label, result.Candidates[0].Place.Name)
}

// 复用同一方案只改变本人的排序。比较、追问不触发路线补算或新搜索。
func (a *app) chatResult(ctx context.Context, u actor, e Event, req venueRequest, first *ChatLog) (*Result, error) {
	opts := req.Options
	if opts.Reuse && !req.Refresh && !e.Stale && e.ActivePlan > 0 && e.Result != nil && len(e.Result.Candidates) > 0 && sameReuseOptions(opts, e.Result.Options) {
		result := e.Result
		result.planID = e.ActivePlan
		if opts.Sort != result.Options.Sort {
			result.sortBy(opts.Sort)
			if err := a.saveReusedPlan(e, u.ID, result, false); err != nil {
				return nil, err
			}
		}
		return result, nil
	}
	opts.Reuse = false
	if !req.CopyHistory {
		e.Chats = nil
	}
	if req.Refresh {
		var plans []EventPlan
		if err := a.db.Where("event = ? AND guest_hash = ?", e.ID, guestHash(e.Guests)).Find(&plans).Error; err != nil {
			return nil, err
		}
		opts.excluded = make(map[string]bool)
		for _, plan := range plans {
			var previous Result
			if json.Unmarshal([]byte(plan.Result), &previous) != nil || previous.Options.Keyword != opts.Keyword {
				continue
			}
			for _, candidate := range previous.Candidates {
				opts.excluded[placeKey(candidate.Place)] = true
			}
		}
	}
	return a.planWithQuestion(ctx, u, e, opts, first)
}

func (a *app) syncLocalChat(r *http.Request, u actor) (any, error) {
	var in struct {
		Plan                                     int
		LocalID, Question, Answer, Model, Intent string
		VenueOrder                               []string
		Followups                                []string
		Preferences                              map[string]string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Plan <= 0 || !valid(in.LocalID, 64) || !validChatIntent(in.Intent) || !valid(in.Model, 256) {
		return nil, bad("本地模型或方案信息无效")
	}
	if !valid(in.Question, 800) || !valid(in.Answer, 16000) {
		return nil, bad("请检查本地模型的提问和回答内容")
	}
	if len(in.VenueOrder) > 20 {
		return nil, bad("候选地点过多")
	}
	for _, name := range in.VenueOrder {
		if !valid(name, 256) {
			return nil, bad("候选地点名称无效")
		}
	}
	if len(in.Followups) > 5 {
		return nil, bad("你可能想问的内容无效")
	}
	for _, question := range in.Followups {
		if !valid(question, 80) {
			return nil, bad("你可能想问的内容无效")
		}
	}
	for key, value := range in.Preferences {
		if !preferenceKey(key) || len([]rune(value)) > 80 {
			return nil, bad("方案偏好无效")
		}
	}
	chat := ChatLog{
		Event: integer(r.PathValue("id")), Plan: in.Plan, UID: u.ID, Created: time.Now().Unix(),
		LocalID: in.LocalID, Model: strings.TrimSpace(in.Model), Question: in.Question, Answer: in.Answer,
		Intent: in.Intent, VenueOrder: encode(in.VenueOrder), Followups: encode(in.Followups),
	}
	if err := a.finishChat(u, &chat, in.Preferences); err != nil {
		return nil, err
	}
	return object{"id": chat.ID}, nil
}

// 生成回答期间用户可能切换了方案。始终写入这次计算返回的方案，并和删除操作串行。
func (a *app) finishChat(u actor, chat *ChatLog, changes map[string]string) error {
	return a.transaction(func(tx *gorm.DB) error {
		if _, _, err := eventForUser(tx, chat.Event, u, true); err != nil {
			return err
		}
		plan, err := findEventPlan(tx, chat.Event, chat.Plan)
		if err != nil {
			return err
		}
		// 活动行已加锁。网络重试只确认已保存的回答，避免重复追加或覆盖之后的偏好。
		if chat.LocalID != "" {
			var existing ChatLog
			if err := tx.Where("plan = ? AND uid = ? AND local_id = ?", plan.ID, u.ID, chat.LocalID).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID != 0 {
				if existing.Question != chat.Question || existing.Answer != chat.Answer || existing.Model != chat.Model {
					return bad("该对话已同步，内容不一致")
				}
				chat.ID = existing.ID
				return nil
			}
		}
		newTurn := chat.ID == 0
		if newTurn {
			if err := tx.Create(chat).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(chat).Updates(map[string]any{"answer": chat.Answer, "venue_order": chat.VenueOrder, "followups": chat.Followups}).Error; err != nil {
				return err
			}
		}
		if newTurn && len(changes) > 0 {
			memory := mergePreferences(readPreferences(plan.Preferences), changes)
			if err := tx.Model(&plan).Update("preferences", encode(memory)).Error; err != nil {
				return err
			}
		}
		return tx.Model(&EventRow{}).Where("id = ?", chat.Event).Update("revision", gorm.Expr("revision + 1")).Error
	})
}
