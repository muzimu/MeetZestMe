package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/tidwall/gjson"
)

func TestChatCandidateLimit(t *testing.T) {
	for _, test := range []struct {
		intent        string
		old, incoming int
		manual        bool
		want          int
		reuse         bool
	}{
		{"search", 2, 2, false, 5, false},
		{"search", 2, 5, false, 5, false},
		{"refresh", 2, 5, false, 5, false},
		{"search", 2, 3, true, 3, false},
		{"search", 8, 8, false, 8, false},
		{"followup", 2, 5, false, 2, true},
		{"compare", 2, 5, false, 2, true},
		{"sort", 2, 5, false, 2, true},
		{"followup", 2, 8, true, 8, false},
	} {
		opts := Options{Keyword: "羽毛球", Count: test.old, Sort: "mean"}
		e := intentTestEvent(&Result{Options: opts, Candidates: []Candidate{{}, {}}})
		e.ActivePlan = 1
		opts.Count = test.incoming
		in := chatInput{Options: opts, Manual: &manualOptions{Count: test.manual}}
		decision, err := resolveIntent(e, in, intentPatch{Intent: test.intent, Reuse: intentPointer(!test.reuse)})
		if err != nil || decision.Count != test.want || decision.Reuse != test.reuse {
			t.Errorf("%+v: decision=%+v error=%v", test, decision, err)
		}
	}
}

func TestBrandSearchFiltersBeforeRouting(t *testing.T) {
	guests := planTestGuests()
	a, e := newPlanTestApp(t, guests...)
	store := aroundPOIWithCategory("store", "牛 ＮＥＷ·寿喜烧(长楹天街店)", "116.350000,40.075000", 4.6, 183, "寿喜烧")
	store["business"].(map[string]any)["tag"] = "日式火锅"
	store["children"] = []object{{"name": "商场停车场"}, {"name": "便利店"}}
	store["indoor"] = object{"truefloor": "3F"}
	unrelated := aroundPOI("school", "犀牛国际教育(中关村店)", "116.340000,40.070000", 5, 0)
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/place/around") {
			if r.URL.Query().Get("keywords") != "牛New" {
				t.Error("unexpected category expansion")
			}
			return aroundBody(unrelated, store)
		}
		if r.URL.Query().Get("destination") != store["location"] {
			t.Error("unrelated POI reached routing")
		}
		return object{"status": "1", "route": object{"transits": []object{{"cost": object{"duration": "900"}, "distance": "1000"}}}}
	})
	result, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "牛New"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 1 || result.Candidates[0].Place.ID != "store" {
		t.Fatalf("unexpected matches: %v", result.Candidates)
	}
	row := summary(result.Candidates, e.Guests)[0]
	if row["特色标签"] != "日式火锅" || row["关联设施"] != "商场停车场" || row["楼层"] != "3F" {
		t.Errorf("wrong POI data: %v", row)
	}
	if times, ok := row["用时"].([]string); !ok || len(times) != len(e.Guests) || !strings.HasPrefix(times[0], e.Guests[0].Name+" ") {
		t.Errorf("routes should use guest names: %v", row["用时"])
	}
	if searchBrand(Options{Keyword: "北京KTV"}) != "" {
		t.Error("category treated as brand")
	}
}

func chatTestApp(t *testing.T) (*app, func(string, object) string) {
	t.Helper()
	guests := planTestGuests()
	a, _ := newPlanTestApp(t, guests...)
	a.maps = fakeMultiPlanMaps(guests)
	key := token()
	if err := a.db.Create(&Session{Token: digest(key), UID: 1, Expires: time.Now().Add(time.Hour).Unix()}).Error; err != nil {
		t.Fatal(err)
	}
	handler := a.serve()
	return a, func(path string, payload object) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(encode(payload)))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-06-18")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
}

func TestVenueToolsRespectPlanSelection(t *testing.T) {
	a, post := chatTestApp(t)
	call := func(name string, opts object) string {
		return post("/mcp/1", object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": name, "arguments": opts}})
	}
	result := call("find_venues", object{"keyword": "KTV", "plan": 0, "count": 5})
	plan := gjson.Get(result, "result.structuredContent.plan").Int()
	if plan < 1 || gjson.Get(result, "result.structuredContent.venues.#").Int() != 2 {
		t.Fatal(result)
	}
	if current := call("current_venues", object{"plan": plan}); gjson.Get(current, "result.structuredContent.plan").Int() != plan {
		t.Fatal(current)
	}
	if stale := call("current_venues", object{"plan": 0}); !gjson.Get(stale, "result.isError").Bool() {
		t.Fatal(stale)
	}
	post("/api/event/1/local-chat", object{
		"plan": plan, "localId": "first", "model": "test", "intent": "search", "question": "找KTV", "answer": "推荐酷秀KTV",
	})
	if refreshed := call("find_venues", object{"plan": plan, "keyword": "KTV", "refresh": true, "copyHistory": true}); !strings.Contains(refreshed, "新地点") {
		t.Fatal(refreshed)
	}
	refined := call("find_venues", object{"plan": plan, "keyword": "KTV", "maxCost": 80, "copyHistory": true})
	next, err := a.loadEvent(1, actor{ID: 1})
	if err != nil || int64(next.ActivePlan) == plan || len(next.Chats) != 1 || next.Chats[0].LocalID != "first" {
		t.Fatalf("refine: %s, chats=%+v, err=%v", refined, next.Chats, err)
	}
	independent := call("find_venues", object{"plan": next.ActivePlan, "keyword": "羽毛球馆", "copyHistory": false})
	fresh, err := a.loadEvent(1, actor{ID: 1})
	if err != nil || fresh.ActivePlan == next.ActivePlan || len(fresh.Chats) != 0 {
		t.Fatalf("search: %s, chats=%+v, err=%v", independent, fresh.Chats, err)
	}
}

func TestLocalChatSync(t *testing.T) {
	a, post := chatTestApp(t)
	owner, guest := actor{ID: 1}, actor{ID: 2}
	first := Result{Options: Options{Keyword: "KTV"}}
	if err := a.saveNewPlan(Event{ID: 1}, owner.ID, &first, nil); err != nil {
		t.Fatal(err)
	}
	before, err := a.loadEvent(1, guest)
	if err != nil {
		t.Fatal(err)
	}
	payload := object{
		"plan": first.planID, "localId": "turn-1", "model": "deepseek/deepseek-flash",
		"question": "去哪唱歌？", "answer": "推荐甲店", "intent": "search",
		"venueOrder": []string{"甲店"}, "followups": []string{"哪家更便宜？", "换一批"},
		"preferences": object{"area": "西单"},
	}
	post("/api/event/1/local-chat", payload)
	synced := post("/api/event/1/local-chat", payload)
	after, err := a.loadEvent(1, guest)
	if err != nil || len(after.Chats) != 1 || after.Revision != before.Revision+1 {
		t.Fatalf("guest saw %v after retry, revision %d, err=%v", after.Chats, after.Revision, err)
	}
	turn := after.Chats[0]
	if !turn.Local || turn.LocalID != "turn-1" || turn.Model != payload["model"] || turn.UID != owner.ID ||
		turn.Name != "muzimu" || turn.Question != payload["question"] || turn.Answer != payload["answer"] ||
		len(turn.VenueOrder) != 1 || turn.VenueOrder[0] != "甲店" || after.Preferences["area"] != "西单" ||
		len(turn.Followups) != 2 || turn.Followups[0] != "哪家更便宜？" {
		t.Fatalf("wrong local chat: %+v, preferences: %v", turn, after.Preferences)
	}
	var usage int64
	if err := a.db.Model(&DailyUsage{}).Count(&usage).Error; err != nil || usage != 0 {
		t.Fatalf("unexpected platform usage: %d, err=%v", usage, err)
	}
	second := Result{Options: Options{Keyword: "KTV", MaxCost: 80}}
	if err := a.saveNewPlan(after, guest.ID, &second, nil); err != nil {
		t.Fatal(err)
	}
	next, err := a.loadEvent(1, guest)
	if err != nil || len(next.Chats) != 1 || !next.Chats[0].Local || next.Chats[0].Model != turn.Model || next.Chats[0].Plan != second.planID {
		t.Fatalf("lost local attribution on new plan: %+v, err=%v", next.Chats, err)
	}
	request := func(user actor) error {
		r := httptest.NewRequest(http.MethodPost, "/api/event/1/local-chat", strings.NewReader(encode(payload)))
		r.SetPathValue("id", "1")
		_, err := a.syncLocalChat(r, user)
		return err
	}
	if request(actor{ID: 3}) == nil {
		t.Fatal("non-participant synced a local chat")
	}
	payload["plan"] = second.planID + 1
	if request(owner) == nil {
		t.Fatal("accepted missing plan")
	}
	payload["plan"] = first.planID
	payload["uid"] = guest.ID
	if request(owner) == nil {
		t.Fatal("accepted client-provided author")
	}
	payload["followups"] = []string{strings.Repeat("问", 81)}
	if request(owner) == nil {
		t.Fatal("accepted overlong followup")
	}
	chatID := gjson.Get(synced, "id").Int()
	if chatID != int64(turn.ID) {
		t.Fatalf("synced chat id = %d, want %d", chatID, turn.ID)
	}
	other := httptest.NewRequest(http.MethodPost, "/api/event/1/suggest", strings.NewReader(encode(object{"Chat": chatID})))
	other.SetPathValue("id", "1")
	if _, err := a.suggestChat(other, actor{ID: 2}); err == nil {
		t.Fatal("other participant generated followups for someone else's chat")
	}
}

func TestPlatformChatRetriesEmptyIntentOnce(t *testing.T) {
	a, post := chatTestApp(t)
	var mu sync.Mutex
	var attempts []string
	var sawQuestion bool
	record := func(name string) {
		mu.Lock()
		attempts = append(attempts, name)
		mu.Unlock()
	}
	suggestSeen := make(chan struct{})
	var suggestOnce sync.Once
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req object
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req["stream"] == true {
			select {
			case <-suggestSeen:
			case <-time.After(2 * time.Second):
				t.Error("suggest did not start before answer stream")
			}
			record("answer")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"回答\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		if messages, ok := req["messages"].([]any); ok && len(messages) > 0 {
			if first, ok := messages[0].(map[string]any); ok {
				if system, _ := first["content"].(string); strings.Contains(system, "最可能想问") {
					suggestOnce.Do(func() { close(suggestSeen) })
					record("suggest:" + fmt.Sprint(req["model"]))
					if last, ok := messages[len(messages)-1].(map[string]any); ok {
						if content, _ := last["content"].(string); strings.Contains(content, `"需求":"找KTV"`) {
							mu.Lock()
							sawQuestion = true
							mu.Unlock()
						}
					}
					_ = json.NewEncoder(w).Encode(object{"choices": []object{{"message": object{"content": `{"questions":["哪家评分最高？","换一批"]}`}}}})
					return
				}
			}
		}
		content := `{"intent":"search","keyword":"KTV"}`
		if req["response_format"] != nil {
			record("json")
			content = "   "
		} else {
			record("plain")
		}
		_ = json.NewEncoder(w).Encode(object{"choices": []object{{"message": object{"content": content}}}})
	}))
	defer model.Close()
	if err := a.db.Model(&Setting{}).Where("id = 1").Update("data", encode(settings{URL: model.URL, Model: "test", SuggestModel: "fast", Models: []string{"test"}})).Error; err != nil {
		t.Fatal(err)
	}
	result := post("/api/event/1/chat", object{"Plan": 0, "Question": "找KTV", "Model": "test", "Options": Options{Count: 5}})
	if !strings.Contains(result, `"done":"ok"`) || strings.Contains(result, `"followups"`) {
		t.Fatalf("result=%s", result)
	}
	e, err := a.loadEvent(1, actor{ID: 1})
	if err != nil || len(e.Plans) != 1 || len(e.Chats) != 1 {
		t.Fatalf("plans=%d chats=%+v err=%v", len(e.Plans), e.Chats, err)
	}
	suggested := post("/api/event/1/suggest", object{"Chat": e.Chats[0].ID})
	mu.Lock()
	got := slices.Clone(attempts)
	sawQ := sawQuestion
	mu.Unlock()
	slices.Sort(got)
	if !strings.Contains(suggested, `"followups":["哪家评分最高？","换一批"]`) || strings.Join(got, ",") != "answer,json,plain,suggest:fast" || !sawQ {
		t.Fatalf("attempts=%v sawQuestion=%t suggested=%s", got, sawQ, suggested)
	}
	e, err = a.loadEvent(1, actor{ID: 1})
	if err != nil || len(e.Chats) != 1 || len(e.Chats[0].Followups) != 2 || e.Chats[0].Followups[0] != "哪家评分最高？" {
		t.Fatalf("chats=%+v err=%v", e.Chats, err)
	}
	cached := post("/api/event/1/suggest", object{"Chat": e.Chats[0].ID})
	mu.Lock()
	got = slices.Clone(attempts)
	mu.Unlock()
	if !strings.Contains(cached, `"followups":["哪家评分最高？","换一批"]`) || len(got) != 4 {
		t.Fatalf("cached attempts=%v suggested=%s", got, cached)
	}
	var usage DailyUsage
	if err := a.db.Where("uid = 1 AND model = ?", "test").First(&usage).Error; err != nil || usage.Count != 1 {
		t.Fatalf("usage=%d err=%v", usage.Count, err)
	}
}

func TestPlatformChatRefundsInterruptedStream(t *testing.T) {
	for _, tt := range []struct{ name, lastChoice, message string }{
		{"disconnect", "", "模型响应中断，请重试"},
		{"length", `{"finish_reason":"length"}`, "模型 Token 超过限制，请精简内容后重试"},
		{"filter", `{"finish_reason":"content_filter"}`, "模型回答被安全过滤，请调整需求后重试"},
		{"refusal", `{"delta":{"refusal":"refused"},"finish_reason":"stop"}`, "模型回答被安全过滤，请调整需求后重试"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkChatRefund(t, tt.lastChoice, tt.message)
		})
	}
}

func checkChatRefund(t *testing.T, lastChoice, message string) {
	t.Helper()
	a, post := chatTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool
			Limit  int `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if !req.Stream {
			if req.Limit != 1200 {
				t.Errorf("intent limit = %d", req.Limit)
			}
			_ = json.NewEncoder(w).Encode(object{"choices": []object{{"message": object{"content": `{"intent":"search","keyword":"KTV"}`}}}})
			return
		}
		if req.Limit != 1800 {
			t.Errorf("answer limit = %d", req.Limit)
		}
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"半句"}}]}`)
		if lastChoice != "" {
			fmt.Fprintf(w, "\ndata: {\"choices\":[%s]}\n\ndata: [DONE]\n\n", lastChoice)
		}
	}))
	defer server.Close()
	if err := a.db.Model(&Setting{}).Where("id = 1").Update("data", encode(settings{URL: server.URL, Models: []string{"test"}})).Error; err != nil {
		t.Fatal(err)
	}
	result := post("/api/event/1/chat", object{"Plan": 0, "Question": "找KTV", "Model": "test"})
	if !strings.Contains(result, `"text":"半句"`) || !strings.Contains(result, encode(object{"error": message})) || strings.Contains(result, `"done"`) {
		t.Fatal(result)
	}
	var chat ChatLog
	if err := a.db.First(&chat).Error; err != nil || chat.Answer != "" {
		t.Fatalf("saved answer = %q, err = %v", chat.Answer, err)
	}
	var usage DailyUsage
	if err := a.db.First(&usage).Error; err != nil || usage.Count != 0 {
		t.Fatalf("usage = %d, err = %v", usage.Count, err)
	}
	var logs int64
	if err := a.db.Model(&AIUsageLog{}).Count(&logs).Error; err != nil || logs != 0 {
		t.Fatalf("usage logs = %d, err = %v", logs, err)
	}
}

func TestPlatformChatSwitchesWithPlan(t *testing.T) {
	a, post := chatTestApp(t)
	if err := a.db.Model(&User{}).Where("id = 1").Update("quota", 5).Error; err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "最可能想问") {
			_ = json.NewEncoder(w).Encode(object{"choices": []object{{"message": object{"content": `{"questions":["哪家更合适？"]}`}}}})
			return
		}
		last := req.Messages[len(req.Messages)-1].Content
		question := gjson.Get(last, "需求").String()
		patch := object{"intent": "search", "keyword": question}
		switch question {
		case "KTV":
			patch["preferences"] = object{"facilities": "停车场"}
		case "谁更方便":
			patch = object{"intent": "followup", "reuse": false}
			if len(req.Messages) != 4 || req.Messages[1].Content != "KTV" || req.Messages[2].Role != "assistant" || gjson.Get(last, "方案偏好.facilities").String() != "停车场" {
				t.Error("missing current chat history or preferences")
			}
		case "只看评分4.5以上的":
			patch = object{"intent": "refine", "dependsOnHistory": true, "constraints": object{"minRating": object{"value": 4.5}}}
		case "找室内羽毛球馆，兼顾换乘、球场条件，提醒提前订场。":
			patch["keyword"] = "羽毛球馆"
			patch["dependsOnHistory"] = false
			if req.Stream && (len(req.Messages) != 2 || strings.Contains(last, "停车场")) {
				t.Error("previous plan leaked into new recommendation")
			}
		case "新会话":
			if len(req.Messages) != 2 || strings.Contains(last, "停车场") || gjson.Get(last, "已有地点").Exists() {
				t.Error("new chat inherited an earlier conversation")
			}
			patch["keyword"] = "KTV"
		default:
			t.Errorf("unexpected model call %s", question)
		}
		if !req.Stream {
			_ = json.NewEncoder(w).Encode(object{"choices": []object{{"message": object{"content": encode(patch)}}}})
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"回答\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()
	if err := a.db.Model(&Setting{}).Where("id = 1").Update("data", encode(settings{URL: model.URL, Models: []string{"test"}})).Error; err != nil {
		t.Fatal(err)
	}
	waitTurn := func(question string) Event {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			e, err := a.loadEvent(1, actor{ID: 1})
			if err != nil {
				t.Fatal(err)
			}
			if n := len(e.Chats); n > 0 && e.Chats[n-1].Question == question && len(e.Chats[n-1].Followups) > 0 {
				return e
			}
			if time.Now().After(deadline) {
				t.Fatalf("followups for %q not saved: %+v", question, e.Chats)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	chat := func(plan int, question string) Event {
		t.Helper()
		result := post("/api/event/1/chat", object{"Plan": plan, "Question": question, "Model": "test", "Manual": object{}, "Options": Options{Count: 5}})
		if !strings.Contains(result, "\"done\":\"ok\"") {
			t.Fatal(result)
		}
		return waitTurn(question)
	}
	first := chat(0, "KTV")
	follow := chat(first.ActivePlan, "谁更方便")
	if follow.ActivePlan != first.ActivePlan || len(follow.Chats) != 2 || follow.Chats[1].Answer != "回答" {
		t.Fatal(follow.Chats)
	}
	sorted := chat(first.ActivePlan, "按评分排序")
	if sorted.Sort != "rating" || len(sorted.Plans) != 1 {
		t.Fatal(sorted.Plans)
	}
	next := chat(first.ActivePlan, "只看评分4.5以上的")
	if len(next.Chats) != 4 || next.ActivePlan == first.ActivePlan || next.Chats[3].Plan != next.ActivePlan {
		t.Fatal(next.Chats)
	}
	for i, source := range sorted.Chats {
		copied := next.Chats[i]
		if copied.ID == source.ID || copied.Plan != next.ActivePlan {
			t.Fatal("inherited turn must be a separate record on the new plan")
		}
		copied.ID, copied.Plan = source.ID, source.Plan
		if encode(copied) != encode(source) {
			t.Fatalf("unexpected inherited turn: %+v", copied)
		}
	}
	independent := chat(next.ActivePlan, "找室内羽毛球馆，兼顾换乘、球场条件，提醒提前订场。")
	if independent.ActivePlan == next.ActivePlan || len(independent.Chats) != 1 {
		t.Fatalf("independent search inherited discussion: %+v", independent.Chats)
	}
	restored := post("/api/event/1/plan", object{"Plan": first.ActivePlan})
	if gjson.Get(restored, "Chats.#").Int() != 3 || gjson.Get(restored, "Chats.0.question").String() != "KTV" {
		t.Error("previous discussion was not restored")
	}
	post("/api/event/1/chat", object{"Plan": 0, "NewChat": true, "Question": "新会话", "Model": "test", "Options": Options{Count: 5}})
	fresh := waitTurn("新会话")
	if len(fresh.Chats) != 1 || fresh.ActivePlan == first.ActivePlan {
		t.Fatalf("new chat: %+v", fresh.Chats)
	}
}

func TestParseQuestionsValidatesAndDeduplicates(t *testing.T) {
	msg := func(content string) *schema.Message { return schema.AssistantMessage(content, nil) }
	questions, err := parseQuestions(msg(`{"questions":["哪家更合适？"," 哪家更合适？ ","换一批","","` + strings.Repeat("问", 41) + `"]}`))
	if err != nil || len(questions) != 2 || questions[0] != "哪家更合适？" || questions[1] != "换一批" {
		t.Fatalf("questions=%v err=%v", questions, err)
	}
	limited, err := parseQuestions(msg(`{"questions":["一","二","三","四","五"]}`))
	if err != nil || len(limited) != 4 {
		t.Fatalf("limited=%v err=%v", limited, err)
	}
	for _, invalid := range []string{
		"",
		"```json\n{\"questions\":[\"A\"]}\n```",
		`{}`,
		`{"questions":"A"}`,
		`{"questions":[1]}`,
		`{"questions":[]}`,
		`{"questions":["A"],"extra":true}`,
	} {
		if _, err := parseQuestions(msg(invalid)); err == nil {
			t.Fatalf("accepted invalid questions: %q", invalid)
		}
	}
	filtered := schema.AssistantMessage(`{"questions":["A"]}`, nil)
	filtered.ResponseMeta = &schema.ResponseMeta{FinishReason: "content_filter"}
	if _, err := parseQuestions(filtered); err == nil {
		t.Fatal("accepted filtered questions")
	}
}
