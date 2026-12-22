package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	row := summary(result.Candidates)[0]
	if row["特色标签"] != "日式火锅" || row["关联设施"] != "商场停车场" || row["楼层"] != "3F" {
		t.Errorf("wrong POI data: %v", row)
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
	_, post := chatTestApp(t)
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
	if refreshed := call("find_venues", object{"plan": plan, "keyword": "KTV", "refresh": true}); !strings.Contains(refreshed, "新地点") {
		t.Fatal(refreshed)
	}
}

func TestPlatformChatSwitchesWithPlan(t *testing.T) {
	a, post := chatTestApp(t)
	if err := a.db.Model(&User{}).Where("id = 1").Update("quota", 4).Error; err != nil {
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
		case "自助餐":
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
	chat := func(plan int, question string) Event {
		t.Helper()
		result := post("/api/event/1/chat", object{"Plan": plan, "Question": question, "Model": "test", "Manual": object{}, "Options": Options{Count: 5}})
		if !strings.Contains(result, "\"done\":\"ok\"") {
			t.Fatal(result)
		}
		e, err := a.loadEvent(1, actor{ID: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(e.Chats) == 0 || e.Chats[len(e.Chats)-1].Question != question {
			t.Fatalf("unexpected chats: %+v", e.Chats)
		}
		return e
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
	next := chat(first.ActivePlan, "自助餐")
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
	restored := post("/api/event/1/plan", object{"Plan": first.ActivePlan})
	if gjson.Get(restored, "Chats.#").Int() != 3 || gjson.Get(restored, "Chats.0.question").String() != "KTV" {
		t.Error("previous discussion was not restored")
	}
	post("/api/event/1/chat", object{"Plan": 0, "NewChat": true, "Question": "新会话", "Model": "test", "Options": Options{Count: 5}})
	fresh, err := a.loadEvent(1, actor{ID: 1})
	if err != nil || len(fresh.Chats) != 1 || fresh.Chats[0].Question != "新会话" || fresh.ActivePlan == first.ActivePlan {
		t.Fatalf("new chat: %+v, err=%v", fresh.Chats, err)
	}
}
