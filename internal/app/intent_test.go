package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func intentPointer[T any](value T) *T {
	return &value
}

func intentTestEvent(result *Result) Event {
	return Event{
		ID: 1, Title: "测试活动", Starts: "2026-12-19 19:00",
		Guests: []Guest{{ID: 1, Name: "小明", Place: Place{
			ID: "home", Name: "出发地", Location: "116.400000,40.000000", City: "110101",
		}}},
		Result: result,
	}
}

func TestDecodeIntentStrictSchema(t *testing.T) {
	content := `{
		"keyword":"美食",
		"keywords":["亚舍汤泉","V汤泉"],
		"sort":"mean",
		"reuse":true,
		"traffic":false,
		"departure":"18:20",
		"constraints":{
			"minRating":{"value":4.5},
			"minCost":{"value":60,"exclusive":true},
			"maxCost":{"clear":true}
		},
		"inferred":{"minRating":4.0}
	}`
	patch, err := decodeIntent([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if patch.Keyword == nil || *patch.Keyword != "美食" || patch.Sort == nil || *patch.Sort != "mean" {
		t.Fatalf("unexpected keyword/sort: %+v", patch)
	}
	if patch.Reuse == nil || !*patch.Reuse || patch.Traffic == nil || *patch.Traffic {
		t.Fatalf("unexpected boolean fields: %+v", patch)
	}
	if patch.Departure == nil || *patch.Departure != "18:20" {
		t.Fatalf("unexpected departure: %+v", patch.Departure)
	}
	if patch.Constraints.MinRating == nil || patch.Constraints.MinRating.Value != 4.5 || patch.Constraints.MinRating.Exclusive {
		t.Fatalf("unexpected rating constraint: %+v", patch.Constraints.MinRating)
	}
	if patch.Constraints.MinCost == nil || patch.Constraints.MinCost.Value != 60 || !patch.Constraints.MinCost.Exclusive {
		t.Fatalf("unexpected min cost: %+v", patch.Constraints.MinCost)
	}
	if patch.Constraints.MaxCost == nil || !patch.Constraints.MaxCost.Clear {
		t.Fatalf("unexpected max cost: %+v", patch.Constraints.MaxCost)
	}
	if patch.Inferred.MinRating == nil || *patch.Inferred.MinRating != 4.0 {
		t.Fatalf("unexpected inferred filters: %+v", patch.Inferred)
	}
	if len(patch.Keywords) != 2 || patch.Keywords[0] != "亚舍汤泉" || patch.Keywords[1] != "V汤泉" {
		t.Fatalf("unexpected keywords: %+v", patch.Keywords)
	}

	invalid := []string{
		``,
		"```json\n{}\n```",
		`{} trailing`,
		`[]`,
		`null`,
		`{"unknown":true}`,
		`{"minCost":60}`,
		`{"keyword":"A","keyword":"B"}`,
		`{"constraints":{"minRating":{"value":5.1}}}`,
		`{"constraints":{"minRating":{"value":0}}}`,
		`{"constraints":{"minRating":{"value":4.5,"clear":true}}}`,
		`{"constraints":{"minRating":{"clear":false}}}`,
		`{"constraints":{"maxCost":{"value":120,"exclusive":"yes"}}}`,
		`{"constraints":{"maxCost":null}}`,
		`{"constraints":{"unknown":{"value":1}}}`,
		`{"inferred":{"minRating":0}}`,
		`{"sort":"fastest"}`,
		`{"departure":"25:00"}`,
		`{"reuse":"true"}`,
		`{"dependsOnHistory":"false"}`,
		`{"keywords":"亚舍汤泉"}`,
		`{"keywords":null}`,
		`{"keywords":[]}`,
		`{"keywords":["亚舍汤泉",1]}`,
		`{"keywords":["亚舍汤泉",""]}`,
		`{"keywords":["A","B","C","D","E","F"]}`,
	}
	for _, raw := range invalid {
		if _, err := decodeIntent([]byte(raw)); err == nil {
			t.Fatalf("decodeIntent(%q) succeeded, want error", raw)
		}
	}
}

func TestResolveIntentAppliesStructuredPriority(t *testing.T) {
	t.Run("explicit overrides manual and existing", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MinRating: 4.2,
			MinCost: 40, MaxCost: 150, Traffic: true,
		}}
		in := chatInput{
			Question: "人均60-120、评分4.5以上",
			Options: Options{
				Keyword: "美食", Count: 5, Sort: "balanced", MinRating: 4.8,
				MinCost: 80, MaxCost: 120, Traffic: true,
			},
			Manual: &manualOptions{MinRating: true, MinCost: true, MaxCost: true},
		}
		patch := intentPatch{
			Reuse: intentPointer(true),
			Constraints: constraintPatch{
				MinRating: &numberPatch{Value: 4.5},
				MinCost:   &numberPatch{Value: 60},
				MaxCost:   &numberPatch{Value: 120},
			},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, patch)
		if err != nil {
			t.Fatal(err)
		}
		if opts.MinRating != 4.5 || opts.MinCost != 60 || opts.MaxCost != 120 {
			t.Fatalf("filters = %+v, want 4.5 and 60-120", opts)
		}
		if opts.Reuse {
			t.Fatal("changed filters must not reuse old candidates")
		}
	})

	t.Run("manual survives omitted model values and inferred cannot override", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MinRating: 4.2,
			MinCost: 70, MaxCost: 150, Traffic: true,
		}}
		in := chatInput{
			Question: "找个地方坐坐",
			Options: Options{
				Keyword: "美食", Count: 5, Sort: "balanced", MinRating: 4.2,
				MinCost: 80, MaxCost: 120, Traffic: true,
			},
			Manual: &manualOptions{MinCost: true, MaxCost: true},
		}
		patch := intentPatch{Inferred: inferredFilters{
			MinRating: intentPointer(4.0),
			MinCost:   intentPointer(50.0),
			MaxCost:   intentPointer(100.0),
		}}
		opts, err := resolveIntent(intentTestEvent(existing), in, patch)
		if err != nil {
			t.Fatal(err)
		}
		if opts.MinCost != 80 || opts.MaxCost != 120 || opts.MinRating != 4.2 {
			t.Fatalf("filters = %+v, want manual 80-120 and existing rating 4.2", opts)
		}
	})

	t.Run("inferred applies only when unfiltered", func(t *testing.T) {
		existing := &Result{Options: Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true}}
		in := chatInput{
			Question: "评分高一点",
			Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true},
			Manual:   &manualOptions{},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, intentPatch{
			Inferred: inferredFilters{MinRating: intentPointer(4.0)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.MinRating != 4.0 || opts.MinRatingExclusive {
			t.Fatalf("rating = %+v, want inferred inclusive 4.0", opts)
		}
	})

	t.Run("manual zero blocks inference", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MinCost: 70, Traffic: true,
		}}
		in := chatInput{
			Question: "随便吃点",
			Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true},
			Manual:   &manualOptions{MinCost: true},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, intentPatch{
			Inferred: inferredFilters{MinCost: intentPointer(50.0)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.MinCost != 0 {
			t.Fatalf("minCost = %.0f, want manual clear to stay zero", opts.MinCost)
		}
	})

	t.Run("explicit clear overrides manual and inferred", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MinRating: 4.6,
			MinCost: 40, MaxCost: 150, Traffic: true,
		}}
		in := chatInput{
			Question: "预算不限，评分4.5以上",
			Options: Options{
				Keyword: "美食", Count: 5, Sort: "balanced", MinRating: 4.8,
				MinCost: 60, MaxCost: 100, Traffic: true,
			},
			Manual: &manualOptions{MinRating: true, MinCost: true, MaxCost: true},
		}
		patch := intentPatch{
			Constraints: constraintPatch{
				MinCost:   &numberPatch{Clear: true},
				MaxCost:   &numberPatch{Clear: true},
				MinRating: &numberPatch{Value: 4.5},
			},
			Inferred: inferredFilters{MinRating: intentPointer(4.0), MinCost: intentPointer(30.0)},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, patch)
		if err != nil {
			t.Fatal(err)
		}
		if opts.MinCost != 0 || opts.MaxCost != 0 || opts.MinRating != 4.5 {
			t.Fatalf("options = %+v, want only rating >= 4.5", opts)
		}
	})

	t.Run("omitted lower bound keeps existing upper bound", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MaxCost: 150, Traffic: true,
		}}
		in := chatInput{
			Question: "人均不低于60",
			Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", MaxCost: 150, Traffic: true},
			Manual:   &manualOptions{},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, intentPatch{
			Constraints: constraintPatch{MinCost: &numberPatch{Value: 60}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.MinCost != 60 || opts.MaxCost != 150 {
			t.Fatalf("budget = %.0f-%.0f, want 60-150", opts.MinCost, opts.MaxCost)
		}
	})

	t.Run("strict upper bound is exclusive", func(t *testing.T) {
		existing := &Result{Options: Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true}}
		in := chatInput{
			Question: "人均低于120",
			Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true},
			Manual:   &manualOptions{},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, intentPatch{
			Constraints: constraintPatch{MaxCost: &numberPatch{Value: 120, Exclusive: true}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if opts.MaxCost != 120 || !opts.MaxCostExclusive {
			t.Fatalf("max cost = %+v, want strict <120", opts)
		}
		if placeAllowed(Place{Cost: 120}, opts.Options) || !placeAllowed(Place{Cost: 119.5}, opts.Options) {
			t.Fatal("strict budget boundary was not enforced")
		}
	})

	t.Run("reuse stays enabled for sort-only follow-up", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MinCost: 60, MaxCost: 120, Traffic: true,
		}}
		in := chatInput{
			Question: "改按平均最快排序",
			Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", MinCost: 60, MaxCost: 120, Traffic: true},
			Manual:   &manualOptions{},
		}
		existing.Candidates = []Candidate{{Place: Place{Name: "甲店"}}}
		event := intentTestEvent(existing)
		event.ActivePlan = 1
		opts, err := resolveIntent(event, in, intentPatch{
			Reuse: intentPointer(true), Sort: intentPointer("mean"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !opts.Reuse || opts.Sort != "mean" || opts.MinCost != 60 || opts.MaxCost != 120 {
			t.Fatalf("options = %+v, want sort-only reuse", opts)
		}
	})

	t.Run("reuse cannot bypass manual filter change", func(t *testing.T) {
		existing := &Result{Options: Options{
			Keyword: "美食", Count: 5, Sort: "balanced", MinCost: 60, MaxCost: 120, Traffic: true,
		}}
		in := chatInput{
			Question: "刚才这些呢",
			Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", MinCost: 60, MaxCost: 80, Traffic: true},
			Manual:   &manualOptions{MaxCost: true},
		}
		opts, err := resolveIntent(intentTestEvent(existing), in, intentPatch{Reuse: intentPointer(true)})
		if err != nil {
			t.Fatal(err)
		}
		if opts.Reuse || opts.MaxCost != 80 {
			t.Fatalf("options = %+v, want new maxCost and reuse disabled", opts)
		}
	})
}

func TestResolveIntentSearchesNamedPlaces(t *testing.T) {
	existing := &Result{Options: Options{
		Keyword: "汤泉", Count: 2, Sort: "balanced", Traffic: true,
	}, Candidates: []Candidate{{Place: Place{Name: "甲店"}}}}
	event := intentTestEvent(existing)
	event.ActivePlan = 1
	in := chatInput{
		Question: "对比一下 亚舍汤泉 V汤泉 九号汤泉",
		Options:  Options{Keyword: "汤泉", Count: 2, Sort: "balanced", Traffic: true},
	}
	decision, err := resolveIntent(event, in, intentPatch{
		Intent: "compare", Keywords: []string{"亚舍汤泉", "V汤泉", "九号汤泉"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Intent != "search" || decision.Reuse || decision.Keyword != "" || decision.Brand != "" {
		t.Fatalf("decision = %+v, want fresh named search", decision)
	}
	if len(decision.Keywords) != 3 || decision.Count != 3 {
		t.Fatalf("keywords = %+v, count = %d", decision.Keywords, decision.Count)
	}
	// 点名地点优先于界面上的手动关键词。
	in.Manual = &manualOptions{Keyword: true}
	in.Options.Keyword = "KTV"
	decision, err = resolveIntent(event, in, intentPatch{Keywords: []string{"亚舍汤泉"}})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Keyword != "" || len(decision.Keywords) != 1 {
		t.Fatalf("decision = %+v, want named search to win over manual keyword", decision)
	}
}

func TestKeepNamedFirst(t *testing.T) {
	candidates := []Candidate{
		{Place: Place{Name: "路人甲"}}, {Place: Place{Name: "九号汤泉(望京店)"}},
		{Place: Place{Name: "亚舍汤泉"}}, {Place: Place{Name: "V汤泉"}},
		{Place: Place{Name: "路人乙"}},
	}
	got := keepNamedFirst(candidates, []string{"亚舍汤泉", "V汤泉", "九号汤泉", "查无此店"})
	want := []string{"亚舍汤泉", "V汤泉", "九号汤泉(望京店)", "路人甲", "路人乙"}
	if len(got) != len(want) {
		t.Fatalf("got %d candidates, want %d", len(got), len(want))
	}
	for i, name := range want {
		if got[i].Place.Name != name {
			t.Fatalf("candidate %d = %q, want %q", i, got[i].Place.Name, name)
		}
	}
	if reordered := keepNamedFirst(candidates, nil); reordered[0].Place.Name != "路人甲" {
		t.Fatal("empty keywords must keep the sorted order")
	}
}

func TestChatMessagesUseLastFourTurnsInOrder(t *testing.T) {
	e := intentTestEvent(nil)
	e.Chats = []ChatView{
		{Question: "旧的问题", Answer: "旧的回答"},
		{Question: "想吃火锅", Answer: "可以去甲店"},
		{Question: "换成川菜", Answer: "可以去乙店"},
		{Question: "人均一百以内", Answer: "丙店更合适"},
		{Question: "再近点呢", Answer: "丁店更近"},
	}
	in := chatInput{Question: "这几家哪家口碑好？"}
	for _, system := range []string{planner, guide} {
		msgs := messages(system, e, in, nil)
		if len(msgs) != 10 || msgs[0].Role != "system" || msgs[0].Content != system {
			t.Fatalf("unexpected conversation: %#v", msgs)
		}
		for i, turn := range e.Chats[1:] {
			question, answer := msgs[2*i+1], msgs[2*i+2]
			if question.Role != "user" || question.Content != turn.Question ||
				answer.Role != "assistant" || answer.Content != turn.Answer {
				t.Fatalf("turn %d: %#v %#v", i, question, answer)
			}
		}
		last := msgs[len(msgs)-1]
		var data object
		if err := json.Unmarshal([]byte(last.Content), &data); err != nil {
			t.Fatal(err)
		}
		if last.Role != "user" || data["需求"] != in.Question || data["最近对话"] != nil {
			t.Fatalf("unexpected final turn: %#v", last)
		}
	}
}

func TestRecommendationVenues(t *testing.T) {
	result := &Result{}
	for _, name := range []string{"甲店(北店)", "乙店", "丙店", "丁店", "戊店", "己店"} {
		result.Candidates = append(result.Candidates, Candidate{Place: Place{Name: name, Category: "川菜"}})
	}
	venues := recommendationVenues(result)
	if len(venues) != 5 || len(summary(result.Candidates, nil)) != 6 {
		t.Fatal("expected five recommendations and six MCP results")
	}
	msgs := messages(guide, Event{}, chatInput{}, venues)
	var data struct {
		Count  int      `json:"推荐数量"`
		Venues []object `json:"候选"`
	}
	if err := json.Unmarshal([]byte(msgs[1].Content), &data); err != nil {
		t.Fatal(err)
	}
	if data.Count != 5 || len(data.Venues) != 5 || data.Venues[0]["品类"] != "川菜" || data.Venues[4]["地点"] != "戊店" {
		t.Fatalf("unexpected recommendation data: %+v", data)
	}
	answer := "我会选「甲店（北店）」，「乙店」和「丙店」也不错。"
	if extra := omittedVenues(answer, venues); extra != "\n还可以看看「丁店」、「戊店」。" {
		t.Fatalf("unexpected supplement: %q", extra)
	}
	result.Candidates = result.Candidates[:3]
	if extra := omittedVenues(answer, recommendationVenues(result)); extra != "" {
		t.Fatalf("complete answer got supplement: %q", extra)
	}
}

func TestIntentProviders(t *testing.T) {
	const standard = `{"response_format":{"type":"json_object"}}`
	const disabled = `{"response_format":{"type":"json_object"},"thinking":{"type":"disabled"}}`
	const low = `{"reasoning_effort":"low","response_format":{"type":"json_object"}}`
	const magpie = "https://ai.muzimu.cn"
	for _, tt := range []struct {
		url, model, base, options string
	}{
		{magpie, "moonshot-cn/kimi-k2.6", magpie + "/v1", disabled},
		{magpie, "moonshot-cn/kimi-k2.7-code-highspeed", magpie + "/v1", standard},
		{magpie, "auto/kimi-k3.1-pro-highspeed", magpie + "/v1", low},
		{magpie, "antmaas/glm-5.4", magpie + "/v1", low},
		{magpie, "antmaas/deepseek-flash", magpie + "/v1", `{"reasoning_effort":"none","response_format":{"type":"json_object"},"thinking":{"type":"disabled"}}`},
		{"https://api.deepseek.com", "deepseek-v4-flash", "https://api.deepseek.com/v1", `{"response_format":{"type":"json_object"},"thinking":{"type":"disabled"}}`},
		{"https://api.moonshot.cn/v1/", "kimi-k2.5", "https://api.moonshot.cn/v1", `{"response_format":{"type":"json_object"},"thinking":{"type":"disabled"}}`},
		{"https://api.moonshot.ai", "kimi-k3", "https://api.moonshot.ai/v1", `{"reasoning_effort":"low","response_format":{"type":"json_object"}}`},
		{"https://dashscope.aliyuncs.com", "qwen-plus", "https://dashscope.aliyuncs.com/compatible-mode/v1", `{"enable_thinking":false,"response_format":{"type":"json_object"}}`},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", "qwq-32b", "https://dashscope.aliyuncs.com/compatible-mode/v1", "null"},
		{"https://api.anthropic.com", "claude-sonnet-4-5", "https://api.anthropic.com/v1", "null"},
		{"https://open.bigmodel.cn/api/paas/v4/", "glm-4.5", "https://open.bigmodel.cn/api/paas/v4", `{"response_format":{"type":"json_object"}}`},
		{"https://generativelanguage.googleapis.com", "gemini-2.5-flash", "https://generativelanguage.googleapis.com/v1beta/openai", `{"response_format":{"type":"json_object"}}`},
		{"https://gateway.example/api", "deepseek/deepseek-v4-flash", "https://gateway.example/api/v1", `{"response_format":{"type":"json_object"}}`},
	} {
		s := settings{URL: tt.url, Model: tt.model}
		if got := providerURL(tt.url); got != tt.base {
			t.Errorf("%s: got base %q, want %q", tt.url, got, tt.base)
		}
		if got := s.completionPayload(nil, false)["model"]; got != tt.model {
			t.Errorf("model ID changed from %q to %q", tt.model, got)
		}
		if got := encode(s.intentJSONOptions()); got != tt.options {
			t.Errorf("%s: got %s, want %s", tt.model, got, tt.options)
		}
	}
}

func TestCompletionDisablesRelayReasoning(t *testing.T) {
	for _, tt := range []struct {
		url, model string
		want       bool
	}{
		{"https://ai.muzimu.cn", "minimax-code/DeepSeek-Flash", true},
		{"https://ai.muzimu.cn", "antmaas/deepseek-flash", true},
		{"https://ai.muzimu.cn", "antmaas/minimax-m4", false},
		{"https://api.deepseek.com", "deepseek-v4-flash", false},
	} {
		got := (settings{URL: tt.url, Model: tt.model}).completionExtras()
		_, ok := got["reasoning_effort"]
		if ok != tt.want {
			t.Errorf("%s %s: reasoning_effort present=%v, want %v", tt.url, tt.model, ok, tt.want)
		}
	}
}

func TestAllRequestsDisableReasoning(t *testing.T) {
	s := settings{URL: "https://ai.muzimu.cn", Model: "deepseek-flash"}
	models := s.chatModels()
	for name, payload := range map[string]object{
		"json":   models.json.(gatewayModel).payload(nil, false),
		"plain":  models.plain.(gatewayModel).payload(nil, false),
		"stream": models.plain.(gatewayModel).payload(nil, true),
	} {
		if payload["reasoning_effort"] != "none" || encode(payload["thinking"]) != `{"type":"disabled"}` {
			t.Fatalf("%s payload=%v", name, payload)
		}
	}
	kimi := settings{URL: "https://api.moonshot.cn/v1", Model: "kimi-k2.5"}
	for name, payload := range map[string]object{
		"json":   kimi.chatModels().json.(gatewayModel).payload(nil, false),
		"plain":  kimi.chatModels().plain.(gatewayModel).payload(nil, false),
		"stream": kimi.chatModels().plain.(gatewayModel).payload(nil, true),
	} {
		if encode(payload["thinking"]) != `{"type":"disabled"}` {
			t.Fatalf("%s kimi payload=%v", name, payload)
		}
	}
	other := settings{URL: "https://gateway.example/api", Model: "deepseek/deepseek-v4-flash"}
	for name, payload := range map[string]object{
		"json":   other.chatModels().json.(gatewayModel).payload(nil, false),
		"plain":  other.chatModels().plain.(gatewayModel).payload(nil, false),
		"stream": other.chatModels().plain.(gatewayModel).payload(nil, true),
	} {
		if payload["thinking"] != nil || payload["reasoning_effort"] != nil {
			t.Fatalf("%s unknown provider payload=%v", name, payload)
		}
	}
}

type intentModelStub struct {
	message *schema.Message
	err     error
}

func (m intentModelStub) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return m.message, m.err
}

func (intentModelStub) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.ErrUnsupported
}

func TestInterpretWithAlternateModel(t *testing.T) {
	models := chatModels{
		json:  intentModelStub{err: errors.Join(errors.New("JSON mode"), errors.ErrUnsupported)},
		plain: intentModelStub{message: schema.AssistantMessage(`{"intent":"search","keyword":"KTV"}`, nil)},
	}
	in := chatInput{Question: "找KTV"}
	decision, err := models.interpret(t.Context(), intentTestEvent(nil), in)
	if err != nil || decision.Keyword != "KTV" {
		t.Fatalf("decision = %+v, err = %v", decision, err)
	}
	models.json = intentModelStub{err: context.Canceled}
	if _, err := models.interpret(t.Context(), intentTestEvent(nil), in); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request fell back, err = %v", err)
	}
}

func TestInterpretUsesJSONModeAndFallsBack(t *testing.T) {
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		requests = append(requests, payload)
		if _, ok := payload["response_format"]; ok {
			http.Error(w, `{"error":"response_format unsupported"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"finish_reason": "stop",
				"message": map[string]any{"content": `{
					"keyword":"美食",
					"reuse":true,
					"constraints":{
						"minRating":{"value":4.5},
						"minCost":{"value":60},
						"maxCost":{"value":120}
					}
				}`},
			}},
		})
	}))
	defer server.Close()

	existing := &Result{Options: Options{
		Keyword: "KTV", Count: 5, Sort: "balanced", MinCost: 80, MaxCost: 150, MinRating: 4.0, Traffic: true,
	}}
	in := chatInput{
		Question: "人均60-120、评分4.5以上的好吃的",
		Options:  Options{Keyword: "KTV", Count: 5, Sort: "balanced", MinCost: 80, MaxCost: 150, MinRating: 4.0, Traffic: true},
		Manual:   &manualOptions{},
	}
	opts, err := (settings{URL: server.URL, Key: "test-key", Model: "deepseek-flash"}).chatModels().
		interpret(context.Background(), intentTestEvent(existing), in)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Keyword != "美食" || opts.MinRating != 4.5 || opts.MinCost != 60 || opts.MaxCost != 120 {
		t.Fatalf("options = %+v", opts)
	}
	if opts.Reuse {
		t.Fatal("reuse should be disabled after explicit filter changes")
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want JSON-mode request and one compatibility retry", len(requests))
	}
	if format, ok := requests[0]["response_format"].(map[string]any); !ok || format["type"] != "json_object" {
		t.Fatalf("first request response_format = %#v", requests[0]["response_format"])
	}
	if _, exists := requests[1]["response_format"]; exists {
		t.Fatal("fallback request must omit response_format")
	}
	msgs, ok := requests[0]["messages"].([]any)
	if !ok || len(msgs) != 2 {
		t.Fatalf("messages = %#v", requests[0]["messages"])
	}
	userContent, _ := msgs[1].(map[string]any)["content"].(string)
	var userData map[string]any
	if err := json.Unmarshal([]byte(userContent), &userData); err != nil {
		t.Fatal(err)
	}
	filters, _ := userData["当前筛选"].(map[string]any)
	if _, ok := filters["minRatingExclusive"]; !ok {
		t.Fatalf("current filters missing exclusive fields: %#v", filters)
	}
}

func TestInterpretRejectsInvalidOrIncompleteModelOutput(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		finishReason string
		content      string
		responseBody string
		wantRequests int
	}{
		{"empty content", 200, "stop", "", "", 2},
		{"markdown fenced JSON", 200, "stop", "```json\n{\"keyword\":\"美食\"}\n```", "", 2},
		{"truncated by tokens", 200, "length", `{"keyword":"美食"`, "", 1},
		{"unknown field", 200, "stop", `{"keyword":"美食","minCost":60}`, "", 2},
		{"out of range rating", 200, "stop", `{"constraints":{"minRating":{"value":5.2}}}`, "", 2},
		{"invalid response envelope", 200, "stop", "", "", 2},
		{"parameter rejected", 422, "stop", "", "", 2},
		{"upstream token limit", 400, "stop", "", "maximum context length exceeded", 1},
		{"content filter", 200, "content_filter", "", "", 1},
		{"rejected intent", 200, "stop", `{"reject":true}`, "", 1},
		{"unauthorized", 401, "stop", "", "", 1},
		{"rate limit", 429, "stop", "", "", 1},
		{"gateway failure does not retry", 500, "stop", `{"keyword":"美食"}`, "", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				var payload object
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if _, ok := payload["response_format"]; ok != (requests == 1) {
					t.Errorf("request %d: response_format present = %t", requests, ok)
				}
				if test.status != 200 {
					body := test.responseBody
					if body == "" {
						body = "upstream error"
					}
					http.Error(w, body, test.status)
					return
				}
				if test.name == "invalid response envelope" {
					_, _ = w.Write([]byte("{not json"))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"finish_reason": test.finishReason,
						"message":       map[string]any{"content": test.content},
					}},
				})
			}))
			defer server.Close()
			existing := &Result{Options: Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true}}
			in := chatInput{
				Question: "人均60-120",
				Options:  Options{Keyword: "美食", Count: 5, Sort: "balanced", Traffic: true},
				Manual:   &manualOptions{},
			}
			_, err := (settings{URL: server.URL, Key: "test-key", Model: "deepseek-flash"}).chatModels().
				interpret(context.Background(), intentTestEvent(existing), in)
			if err == nil {
				t.Fatal("expected interpretation error")
			}
			var issue problem
			if !errors.As(err, &issue) || issue.status != 400 {
				t.Fatalf("error = %#v, want user-facing 400 problem", err)
			}
			if requests != test.wantRequests {
				t.Fatalf("requests = %d, want %d", requests, test.wantRequests)
			}
		})
	}
}

func TestValidateOptionsExclusiveBounds(t *testing.T) {
	e := intentTestEvent(nil)
	invalid := []Options{
		{Keyword: "美食", MinRating: 0, MinRatingExclusive: true},
		{Keyword: "美食", MinRating: 5, MinRatingExclusive: true},
		{Keyword: "美食", MinCost: 0, MinCostExclusive: true},
		{Keyword: "美食", MaxCost: 0, MaxCostExclusive: true},
		{Keyword: "美食", MinCost: 100, MaxCost: 100, MinCostExclusive: true},
	}
	for _, opts := range invalid {
		if err := validateOptions(&opts, e); err == nil {
			t.Fatalf("validateOptions(%+v) succeeded, want error", opts)
		}
	}
	valid := Options{Keyword: "美食", MinRating: 4.5, MinRatingExclusive: true, MinCost: 60, MinCostExclusive: true, MaxCost: 120, MaxCostExclusive: true}
	if err := validateOptions(&valid, e); err != nil {
		t.Fatal(err)
	}
}

func TestResolveIntentRequiresKeywordForFreshSearch(t *testing.T) {
	in := chatInput{Question: "帮我看看", Options: Options{Count: 5, Sort: "balanced", Traffic: true}}
	if _, err := resolveIntent(intentTestEvent(nil), in, intentPatch{}); err == nil || !strings.Contains(err.Error(), "想去的地点类型") {
		t.Fatalf("error = %v, want missing-keyword error", err)
	}
}

func TestChatInputDecodesManualFlags(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/event/1/chat", strings.NewReader(
		`{"Question":"找好吃的","Options":{"keyword":"美食","minCost":80},"Manual":{"minCost":true}}`,
	))
	var input chatInput
	if err := decode(request, &input); err != nil {
		t.Fatal(err)
	}
	if input.Manual == nil || !input.Manual.MinCost || input.Manual.MaxCost {
		t.Fatalf("manual flags = %+v, want only minCost", input.Manual)
	}
}

func TestFollowupDoesNotChangeFilters(t *testing.T) {
	existing := &Result{
		Options:    Options{Keyword: "美食", Count: 5, Sort: "mean", MaxCost: 80},
		Candidates: []Candidate{{}, {}},
	}
	e := intentTestEvent(existing)
	e.ActivePlan = 1
	in := chatInput{
		Question: "人均一百二以内的有哪几家？",
		Options:  Options{Keyword: "美食", Count: 5, Sort: "mean", MaxCost: 80},
	}
	decision, err := resolveIntent(e, in, intentPatch{
		Intent:      "followup",
		Constraints: constraintPatch{MaxCost: &numberPatch{Value: 120}},
	})
	if err != nil || !decision.Reuse || decision.Intent != "followup" || decision.MaxCost != 80 {
		t.Fatalf("decision=%+v err=%v", decision, err)
	}
}
