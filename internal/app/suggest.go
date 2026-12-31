package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"gorm.io/gorm"
)

// 回答完成后单独生成「你可能想问」，失败不影响主流程；全站固定使用管理员指定的模型。
func (a *app) suggestChat(r *http.Request, u actor) (any, error) {
	var in struct{ Chat int }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	eventID := integer(r.PathValue("id"))
	e, err := a.loadEvent(eventID, u)
	if err != nil {
		return nil, err
	}
	var chat ChatLog
	if in.Chat <= 0 || a.db.Where("id = ? AND event = ? AND uid = ?", in.Chat, eventID, u.ID).First(&chat).Error != nil {
		return nil, bad("对话不存在或已删除")
	}
	var cached []string
	if json.Unmarshal([]byte(chat.Followups), &cached) == nil && len(cached) > 0 {
		return object{"followups": cached}, nil
	}
	plan, err := findEventPlan(a.db, eventID, chat.Plan)
	if err != nil {
		return nil, err
	}
	var result Result
	if err := json.Unmarshal([]byte(plan.Result), &result); err != nil {
		return nil, err
	}
	var order []string
	_ = json.Unmarshal([]byte(chat.VenueOrder), &order)
	candidates := make([]Candidate, 0, len(order))
	for _, name := range order {
		if i := slices.IndexFunc(result.Candidates, func(c Candidate) bool { return c.Place.Name == name }); i >= 0 {
			candidates = append(candidates, result.Candidates[i])
		}
	}
	if len(candidates) == 0 {
		candidates = recommendationVenues(&result)
	}
	if len(candidates) == 0 {
		return object{"followups": []string{}}, nil
	}
	var history []ChatLog
	if err := a.db.Where("event = ? AND plan = ? AND id <> ? AND answer <> ''", eventID, chat.Plan, chat.ID).Order("id").Find(&history).Error; err != nil {
		return nil, err
	}
	e.Chats = make([]ChatView, 0, len(history))
	for _, item := range history[max(0, len(history)-4):] {
		var order []string
		_ = json.Unmarshal([]byte(item.VenueOrder), &order)
		e.Chats = append(e.Chats, ChatView{Question: item.Question, Answer: item.Answer, VenueOrder: order})
	}
	e.Result = &result
	e.ActivePlan = plan.ID
	e.Preferences = readPreferences(plan.Preferences)
	input := chatInput{Question: chat.Question, intent: chat.Intent, Options: result.Options}
	s, err := a.settings()
	if err != nil {
		return nil, err
	}
	if err := a.limit(fmt.Sprintf("suggest:%d", u.ID), 60, 20); err != nil {
		return nil, err
	}
	s.Model = s.suggestModel()
	questions, err := s.chatModels().suggest(r.Context(), e, input, candidates)
	if err != nil {
		return nil, err
	}
	if err := a.saveFollowups(eventID, chat.ID, questions); err != nil {
		return nil, err
	}
	return object{"followups": questions}, nil
}

func (a *app) saveFollowups(eventID, chatID int, questions []string) error {
	return a.transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&ChatLog{}).Where("id = ? AND event = ?", chatID, eventID).Update("followups", encode(questions)).Error; err != nil {
			return err
		}
		return tx.Model(&EventRow{}).Where("id = ?", eventID).Update("revision", gorm.Expr("revision + 1")).Error
	})
}
