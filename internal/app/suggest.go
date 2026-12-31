package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"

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
	questions, err := a.generateFollowups(r.Context(), e, chat, u)
	if err != nil {
		return nil, err
	}
	if questions == nil {
		questions = []string{}
	}
	return object{"followups": questions}, nil
}

type followupFlight struct {
	done      chan struct{}
	questions []string
	err       error
}

func (a *app) generateFollowups(ctx context.Context, e Event, chat ChatLog, u actor) ([]string, error) {
	flight := &followupFlight{done: make(chan struct{})}
	if existing, loaded := a.followupFlights.LoadOrStore(chat.ID, flight); loaded {
		flight = existing.(*followupFlight)
		select {
		case <-flight.done:
			return flight.questions, flight.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	defer func() {
		close(flight.done)
		a.followupFlights.Delete(chat.ID)
	}()
	flight.questions, flight.err = a.runFollowups(ctx, e, chat, u)
	return flight.questions, flight.err
}

type followupRequest struct {
	e          Event
	input      chatInput
	candidates []Candidate
	settings   settings
	uid        int
}

// 在回答流开始前生成推荐问题，等对话落库拿到 ID 后再保存。
func (a *app) beginFollowups(e Event, chat ChatLog, u actor) (*followupFlight, chan int, context.CancelFunc) {
	flight := &followupFlight{done: make(chan struct{})}
	saveID := make(chan int, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	req, err := a.prepareFollowups(e, chat, u)
	go func() {
		defer close(flight.done)
		defer cancel()
		if err != nil {
			flight.err = err
		} else if req != nil {
			flight.questions, flight.err = a.askFollowups(ctx, *req)
		}
		id := <-saveID
		if id != 0 && req != nil && flight.err == nil {
			if err := a.saveFollowups(e.ID, id, flight.questions); err != nil {
				flight.err = err
			}
		}
		if id != 0 {
			a.followupFlights.CompareAndDelete(id, flight)
		}
	}()
	return flight, saveID, cancel
}

func (a *app) runFollowups(ctx context.Context, e Event, chat ChatLog, u actor) ([]string, error) {
	eventID := e.ID
	var cached []string
	if json.Unmarshal([]byte(chat.Followups), &cached) == nil && len(cached) > 0 {
		return cached, nil
	}
	req, err := a.prepareFollowups(e, chat, u)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, nil
	}
	questions, err := a.askFollowups(ctx, *req)
	if err != nil {
		return nil, err
	}
	if err := a.saveFollowups(eventID, chat.ID, questions); err != nil {
		return nil, err
	}
	return questions, nil
}

func (a *app) prepareFollowups(e Event, chat ChatLog, u actor) (*followupRequest, error) {
	eventID := e.ID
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
		return nil, nil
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
	s.Model = s.suggestModel()
	return &followupRequest{e: e, input: input, candidates: candidates, settings: s, uid: u.ID}, nil
}

func (a *app) askFollowups(ctx context.Context, req followupRequest) ([]string, error) {
	if err := a.limit(fmt.Sprintf("suggest:%d", req.uid), 60, 20); err != nil {
		return nil, err
	}
	questions, err := req.settings.chatModels().suggest(ctx, req.e, req.input, req.candidates)
	if err != nil {
		log.Printf("suggest failed: %v", err)
		return nil, err
	}
	return questions, nil
}

func (a *app) saveFollowups(eventID, chatID int, questions []string) error {
	return a.transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&ChatLog{}).Where("id = ? AND event = ?", chatID, eventID).Update("followups", encode(questions)).Error; err != nil {
			return err
		}
		return tx.Model(&EventRow{}).Where("id = ?", eventID).Update("revision", gorm.Expr("revision + 1")).Error
	})
}
