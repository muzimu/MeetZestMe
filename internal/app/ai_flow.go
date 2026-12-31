package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

type chatModels struct {
	plain model.BaseChatModel
	// 可选。适配器仅在 JSON 模式不受支持时返回或包装 errors.ErrUnsupported。
	json model.BaseChatModel
}

func (m chatModels) interpret(ctx context.Context, e Event, in chatInput) (chatDecision, error) {
	msgs := messages(planner, e, in, nil)
	limit := model.WithMaxTokens(1200)
	if m.json != nil {
		msg, err := m.json.Generate(ctx, msgs, limit)
		if err == nil {
			if patch, err := readIntent(msg); err == nil {
				return resolveIntent(e, in, patch)
			}
		} else if !errors.Is(err, errors.ErrUnsupported) {
			return chatDecision{}, err
		}
	}
	// 仅在 JSON 参数遭拒或输出无法解析时，去掉扩展参数重试一次。
	msg, err := m.plain.Generate(ctx, msgs, limit)
	if err != nil {
		return chatDecision{}, err
	}
	patch, err := readIntent(msg)
	if err != nil {
		return chatDecision{}, err
	}
	return resolveIntent(e, in, patch)
}

func readIntent(msg *schema.Message) (intentPatch, error) {
	if msg == nil {
		return intentPatch{}, bad("模型未返回需求解析结果，请重试")
	}
	if msg.ResponseMeta != nil {
		switch msg.ResponseMeta.FinishReason {
		case "content_filter":
			return intentPatch{Reject: true}, nil
		case "length":
			return intentPatch{}, bad("模型返回的需求解析不完整，请重试")
		}
	}
	return parseIntentContent(msg.Content)
}

func (m chatModels) suggest(ctx context.Context, e Event, in chatInput, candidates []Candidate) ([]string, error) {
	msgs := messages(suggest, e, in, candidates)
	limit := model.WithMaxTokens(1200)
	if m.json != nil {
		msg, err := m.json.Generate(ctx, msgs, limit)
		if err == nil {
			if questions, parseErr := parseQuestions(msg); parseErr == nil {
				return questions, nil
			}
		} else if !errors.Is(err, errors.ErrUnsupported) {
			return nil, err
		}
	}
	msg, err := m.plain.Generate(ctx, msgs, limit)
	if err != nil {
		return nil, err
	}
	return parseQuestions(msg)
}

func parseQuestions(msg *schema.Message) ([]string, error) {
	if msg == nil {
		return nil, errors.New("empty suggestion response")
	}
	if msg.ResponseMeta != nil {
		switch msg.ResponseMeta.FinishReason {
		case "content_filter", "length":
			return nil, errors.New("incomplete suggestion response")
		}
	}
	fields, err := decodeObjectFields([]byte(strings.TrimSpace(msg.Content)), func(key string) bool {
		return key == "questions"
	})
	if err != nil {
		return nil, err
	}
	raw, ok := fields["questions"]
	if !ok {
		return nil, errors.New("missing questions")
	}
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	questions := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || len([]rune(item)) > 40 || slices.Contains(questions, item) {
			continue
		}
		questions = append(questions, item)
		if len(questions) == 4 {
			break
		}
	}
	if len(questions) == 0 {
		return nil, errors.New("empty questions")
	}
	return questions, nil
}

// 编译后的链可并发复用，模型配置、方案和推送函数仅属于本次请求。
var chatFlow = sync.OnceValues(func() (compose.Runnable[*chatTurn, *schema.Message], error) {
	return compose.NewChain[*chatTurn, *schema.Message]().
		AppendLambda(compose.InvokableLambda(interpretChat), compose.WithNodeName("intent")).
		AppendLambda(compose.InvokableLambda(planChat), compose.WithNodeName("venues")).
		AppendLambda(compose.StreamableLambda(answerChat), compose.WithNodeName("answer")).
		Compile(context.Background())
})

type chatTurn struct {
	app              *app
	user             actor
	event            Event
	input            chatInput
	models           chatModels
	send             func(object) error
	quick            bool
	decision         chatDecision
	chat             ChatLog
	venues           []Candidate
	followups        *followupFlight
	followupID       chan int
	followupCancel   context.CancelFunc
	followupAttached bool
}

func (t *chatTurn) run(ctx context.Context) error {
	flow, err := chatFlow()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		if t.followupID != nil && !t.followupAttached {
			t.followupCancel()
			if t.chat.ID != 0 && t.followups != nil {
				t.app.followupFlights.CompareAndDelete(t.chat.ID, t.followups)
			}
			t.followupID <- 0
		}
	}()
	stream, err := flow.Stream(ctx, t)
	if err != nil {
		return err
	}
	defer stream.Close()
	emit := func(text string) error { return t.send(object{"text": text}) }
	t.chat.Answer, err = readStream(stream, emit)
	if err != nil {
		return err
	}
	if !t.decision.Reuse {
		if extra := omittedVenues(t.chat.Answer, t.venues); extra != "" {
			if err := emit(extra); err != nil {
				return err
			}
			t.chat.Answer += extra
		}
	}
	t.chat.VenueOrder = encode(venueOrder(t.venues))
	// 推荐问题与回答流并行生成并写回，不阻塞本次回复。
	t.chat.Followups = "[]"
	if err := t.app.finishChat(t.user, &t.chat, t.decision.Preferences); err != nil {
		return err
	}
	if t.followups != nil && t.chat.ID != 0 {
		t.app.followupFlights.LoadOrStore(t.chat.ID, t.followups)
		t.followupID <- t.chat.ID
		t.followupAttached = true
	}
	return nil
}

func interpretChat(ctx context.Context, t *chatTurn) (*chatTurn, error) {
	if t.quick {
		return t, nil
	}
	if err := t.send(object{"status": "正在理解聚会需求…"}); err != nil {
		return nil, err
	}
	decision, err := t.models.interpret(ctx, t.event, t.input)
	t.decision = decision
	return t, err
}

func planChat(ctx context.Context, t *chatTurn) (*chatTurn, error) {
	d := t.decision
	if !d.Reuse {
		if err := t.send(object{"status": "正在查询高德并计算全员路线…"}); err != nil {
			return nil, err
		}
		if d.Intent == "search" {
			t.event.Preferences = nil
		}
	}
	t.event.Preferences = mergePreferences(t.event.Preferences, d.Preferences)
	t.chat = ChatLog{
		Event: t.event.ID, UID: t.user.ID, Question: t.input.Question,
		Model: t.input.Model, Created: time.Now().Unix(), Intent: d.Intent,
	}
	request := venueRequest{Options: d.Options, Refresh: d.Intent == "refresh", CopyHistory: d.CopyHistory}
	result, err := t.app.chatResult(ctx, t.user, t.event, request, &t.chat)
	if err != nil {
		return nil, err
	}
	t.chat.Plan = result.planID
	t.input.Options, t.input.intent = result.Options, d.Intent
	t.venues = result.Candidates
	if !d.Reuse {
		// 新方案的推荐仅使用本轮候选。
		t.event.Chats = nil
		t.event.Result = nil
		t.venues = recommendationVenues(result)
	}
	if d.Intent == "sort" {
		t.chat.Answer = sortAnswer(result)
	}
	if err := t.send(object{"plan": fmt.Sprint(t.chat.Plan), "copyHistory": d.CopyHistory}); err != nil {
		return nil, err
	}
	// 推荐问题只依赖本轮问题和候选，不依赖回答，方案确定后即可与回答流并行。
	t.chat.VenueOrder = encode(venueOrder(t.venues))
	t.followups, t.followupID, t.followupCancel = t.app.beginFollowups(t.event, t.chat, t.user)
	if t.chat.ID != 0 {
		t.app.followupFlights.Store(t.chat.ID, t.followups)
	}
	return t, nil
}

func answerChat(ctx context.Context, t *chatTurn) (*schema.StreamReader[*schema.Message], error) {
	if t.decision.Intent == "sort" {
		return schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage(t.chat.Answer, nil)}), nil
	}
	status := "正在比较各地点的优缺点…"
	if t.decision.Reuse {
		status = "正在查看当前方案…"
	}
	if err := t.send(object{"status": status}); err != nil {
		return nil, err
	}
	msgs := messages(guide, t.event, t.input, t.venues)
	return t.models.plain.Stream(ctx, msgs, model.WithMaxTokens(1800))
}

func readStream(stream *schema.StreamReader[*schema.Message], emit func(string) error) (string, error) {
	var answer strings.Builder
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if msg == nil {
			continue
		}
		if msg.ResponseMeta != nil {
			switch msg.ResponseMeta.FinishReason {
			case "content_filter":
				return "", bad("模型回答被安全过滤，请调整需求后重试")
			case "length":
				return "", bad("模型 Token 超过限制，请精简内容后重试")
			}
		}
		if msg.Content == "" {
			continue
		}
		if answer.Len()+len(msg.Content) > 32000 {
			return "", bad("模型响应过长")
		}
		answer.WriteString(msg.Content)
		if err := emit(msg.Content); err != nil {
			return "", err
		}
	}
	if answer.Len() == 0 {
		return "", bad("模型响应中断，请重试")
	}
	return answer.String(), nil
}
