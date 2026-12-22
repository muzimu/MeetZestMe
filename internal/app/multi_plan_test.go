package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func planTestGuests() []Guest {
	return []Guest{
		{ID: 1, Name: "muzimu", Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"}},
		{ID: 2, Name: "Mia", Place: Place{ID: "g2", Name: "天鑫家园", Address: "北京市昌平区霍营东小口镇", Location: "116.375206,40.080639", City: "110114"}},
	}
}

func fakeMultiPlanMaps(guests []Guest) *mapClient {
	return fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			if r.URL.Query().Get("keywords") == "KTV" {
				return aroundBody(
					aroundPOI("ktv-1", "星汇·娱乐(回龙观店)", "116.340000,40.070000", 4.5, 0),
					aroundPOI("ktv-2", "酷秀KTV(回龙观店)", "116.350000,40.075000", 4.6, 67),
				)
			}
			return aroundBody(
				aroundPOI("food-1", "牛New寿喜烧王府井apm店", "116.411903,39.914432", 4.5, 143),
				aroundPOI("food-2", "牛New寿喜烧银泰中心店", "116.459475,39.907225", 4.6, 230),
			)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			seconds := 1600
			if r.URL.Query().Get("origin") == guests[1].Place.Location {
				seconds = 1900
			}
			return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
				"cost": map[string]any{"duration": strconv.Itoa(seconds)}, "distance": "12000",
			}}}}
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})
}

func TestPlansAreKeptAndSwitchable(t *testing.T) {
	guests := planTestGuests()
	a, event := newPlanTestApp(t, guests...)
	a.maps = fakeMultiPlanMaps(guests)
	admin := actor{ID: 1, Admin: true}

	ktv, err := a.plan(context.Background(), admin, event, Options{Keyword: "KTV"})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	food, err := a.plan(context.Background(), admin, loaded, Options{Keyword: "牛New寿喜烧"})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err = a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Plans) != 2 {
		t.Fatalf("plans = %d, want 2", len(loaded.Plans))
	}
	if loaded.CurrentPlan != ktv.planID || loaded.Plans[0].ID != ktv.planID || loaded.Plans[1].ID != food.planID {
		t.Fatalf("plans = %+v, want current KTV first, then 牛New寿喜烧", loaded.Plans)
	}
	if loaded.ActivePlan != food.planID || loaded.Plans[1].Title != "牛New寿喜烧" {
		t.Fatalf("active plan = %d, want newest 牛New寿喜烧", loaded.ActivePlan)
	}
	if loaded.Result == nil || loaded.Result.Options.Keyword != "牛New寿喜烧" {
		t.Fatalf("active result = %+v, want 牛New寿喜烧", loaded.Result)
	}
	if len(food.Candidates) != 2 || len(ktv.Candidates) != 2 {
		t.Fatalf("candidate counts = %d/%d, want 2/2", len(ktv.Candidates), len(food.Candidates))
	}

	ktvPlanID := ktv.planID
	request := httptest.NewRequest("POST", "/api/event/1/plan", strings.NewReader(encode(object{"Plan": ktvPlanID})))
	request.SetPathValue("id", "1")
	response, err := a.selectPlan(request, admin)
	if err != nil {
		t.Fatal(err)
	}
	switched := response.(Event)
	if switched.ActivePlan != ktvPlanID || switched.Result == nil || switched.Result.Options.Keyword != "KTV" {
		t.Fatalf("switched plan = %+v result=%+v, want KTV", switched.Plans, switched.Result)
	}
	if switched.Result.Candidates[0].Place.ID != ktv.Candidates[0].Place.ID {
		t.Fatalf("switched top candidate = %s, want %s", switched.Result.Candidates[0].Place.ID, ktv.Candidates[0].Place.ID)
	}
	var row EventRow
	if err := a.db.First(&row, event.ID).Error; err != nil {
		t.Fatal(err)
	}
	var mirrored Result
	if err := json.Unmarshal([]byte(row.Result), &mirrored); err != nil || mirrored.Options.Keyword != "KTV" {
		t.Fatalf("event result mirror = %q err=%v, want KTV", row.Result, err)
	}
	if row.ActivePlan != ktvPlanID {
		t.Fatalf("event active plan = %d, want %d", row.ActivePlan, ktvPlanID)
	}

	_, err = a.plan(context.Background(), admin, switched, Options{
		Keyword: "KTV", Sort: "mean", Reuse: true,
		Count: switched.Result.Options.Count, MinRating: switched.Result.Options.MinRating,
		Traffic: switched.Result.Options.Traffic, Departure: switched.Result.Options.Departure,
	})
	if err != nil {
		t.Fatal(err)
	}
	reused, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(reused.Plans) != 2 {
		t.Fatalf("plans after reuse = %d, want 2", len(reused.Plans))
	}
	if reused.ActivePlan != ktvPlanID || reused.Result.Options.Sort != "mean" {
		t.Fatalf("reused plan = %d sort=%s, want KTV updated to mean", reused.ActivePlan, reused.Result.Options.Sort)
	}
	var other EventPlan
	if err := a.db.First(&other, food.planID).Error; err != nil {
		t.Fatal(err)
	}
	var otherResult Result
	if err := json.Unmarshal([]byte(other.Result), &otherResult); err != nil || otherResult.Options.Keyword != "牛New寿喜烧" {
		t.Fatalf("other plan was modified: %q err=%v", other.Result, err)
	}
}

func TestSortFollowsPlanAndViewer(t *testing.T) {
	a, post := chatTestApp(t)
	result := Result{
		Options: Options{Keyword: "美食", Sort: "balanced"},
		Candidates: []Candidate{
			{Place: Place{Name: "近", Rating: 4}, Mean: 10, Worst: 12},
			{Place: Place{Name: "口碑好", Rating: 5}, Mean: 18, Worst: 20},
		},
	}
	for _, id := range []int{1, 2} {
		if err := a.db.Create(&EventPlan{ID: id, Event: 1, Creator: 1, Result: encode(result)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := a.db.Create(&EventViewState{Event: 1, UID: 1, Plan: 1, Sort: "rating"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := backfillPlanSorts(a.db); err != nil {
		t.Fatal(err)
	}
	check := func(uid, plan int, sort, top string) {
		t.Helper()
		e, err := a.loadEvent(1, actor{ID: uid})
		if err != nil {
			t.Fatal(err)
		}
		if e.ActivePlan != plan || e.Sort != sort || e.Result.Options.Sort != sort || e.Result.Candidates[0].Place.Name != top {
			t.Fatalf("user %d got plan %d, sort %s, candidates %+v", uid, e.ActivePlan, e.Sort, e.Result.Candidates)
		}
		for _, item := range e.Plans {
			if item.ID == plan && (item.Preview != top || item.Options.Sort != sort) {
				t.Fatalf("preview differs from sorted results: %+v", item)
			}
		}
	}
	check(1, 1, "rating", "口碑好")
	post("/api/event/1/plan", object{"Plan": 2})
	check(1, 2, "balanced", "近")
	post("/api/event/1/plan", object{"Sort": "mean"})
	post("/api/event/1/plan", object{"Plan": 1})
	check(1, 1, "rating", "口碑好")
	post("/api/event/1/plan", object{"Plan": 2, "Sort": "rating"})
	check(1, 2, "rating", "口碑好")
	check(2, 2, "balanced", "近")
	post("/api/event/1/plan", object{"Plan": 2, "Sort": "mean"})
	post("/api/event/1/plan", object{"Plan": 1})
	check(1, 1, "rating", "口碑好")
	post("/api/event/1/plan", object{"Plan": 2})
	check(1, 2, "mean", "近")
}

func TestPlanOrderWhenSettingCurrent(t *testing.T) {
	a, event := newPlanTestApp(t, planTestGuests()...)
	owner := actor{ID: event.Owner}
	for i, created := range []int64{30, 10, 20, 30} {
		plan := EventPlan{ID: i + 1, Event: event.ID, Result: encode(Result{}), Created: created}
		if err := a.db.Create(&plan).Error; err != nil {
			t.Fatal(err)
		}
	}
	checkOrder := func(e Event, want ...int) {
		t.Helper()
		if len(e.Plans) != len(want) {
			t.Fatalf("got %d plans, want %d", len(e.Plans), len(want))
		}
		for i, id := range want {
			if e.Plans[i].ID != id {
				t.Fatalf("plan at index %d = %d, want %d", i, e.Plans[i].ID, id)
			}
		}
	}
	loaded, err := a.loadEvent(event.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	checkOrder(loaded, 4, 1, 3, 2)
	setCurrent := func(id int) Event {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/event/1/plan", strings.NewReader(encode(object{"Plan": id, "SetCurrent": true})))
		req.SetPathValue("id", "1")
		response, err := a.selectPlan(req, owner)
		if err != nil {
			t.Fatal(err)
		}
		return response.(Event)
	}
	checkOrder(setCurrent(2), 2, 4, 1, 3)
	checkOrder(setCurrent(3), 3, 4, 1, 2)
}

func TestGuestChangesMarkPlansStaleIndependently(t *testing.T) {
	guests := planTestGuests()
	a, event := newPlanTestApp(t, guests...)
	a.maps = fakeMultiPlanMaps(guests)
	admin := actor{ID: 1, Admin: true}
	load := func() Event {
		t.Helper()
		e, err := a.loadEvent(event.ID, admin)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	chat := ChatLog{Event: event.ID, UID: admin.ID, Question: "KTV"}
	first, err := a.planWithQuestion(t.Context(), admin, event, Options{Keyword: "KTV"}, &chat)
	if err != nil {
		t.Fatal(err)
	}
	place := guests[1].Place
	place.Mode = "driving"
	savePlaceTestGuest(t, a, event.ID, 2, place)
	changed := load()
	if !changed.Stale || len(changed.Plans) != 1 || !changed.Plans[0].Stale || changed.Result == nil || len(changed.Chats) != 1 {
		t.Fatalf("mode change lost the plan or chat, or did not mark it stale: %+v", changed)
	}
	savePlaceTestGuest(t, a, event.ID, 2, guests[1].Place)
	if restored := load(); restored.Stale || restored.Plans[0].Stale {
		t.Fatal("restoring the travel mode did not restore the plan")
	}

	place = guests[0].Place
	place.Location = "116.320000,40.070000"
	savePlaceTestGuest(t, a, event.ID, 1, place)
	options := first.Options
	options.Reuse = true
	second, err := a.plan(t.Context(), admin, load(), options)
	if err != nil {
		t.Fatal(err)
	}
	latest := load()
	if len(latest.Plans) != 2 || latest.Stale || !latest.Plans[0].Stale || latest.Plans[1].Stale || latest.CurrentPlan != first.planID {
		t.Fatalf("new location should produce a separate fresh plan: %+v", latest)
	}

	place = guests[0].Place
	place.Label = "改名后的家"
	savePlaceTestGuest(t, a, event.ID, 1, place)
	restored := load()
	if restored.ActivePlan != second.planID || !restored.Stale || restored.Plans[0].Stale || !restored.Plans[1].Stale {
		t.Fatalf("restoring location should reverse stale flags and keep selection: %+v", restored)
	}
	request := httptest.NewRequest("POST", "/api/event/1/plan", strings.NewReader(encode(object{"Plan": first.planID})))
	request.SetPathValue("id", "1")
	response, err := a.selectPlan(request, admin)
	if err != nil {
		t.Fatal(err)
	}
	if switched := response.(Event); switched.Stale || len(switched.Chats) != 1 || switched.Chats[0].ID != chat.ID {
		t.Fatalf("switching to restored plan should recover its chat: %+v", switched)
	}
}

func TestGuestHashUsesRouteInputs(t *testing.T) {
	guests := planTestGuests()
	want := guestHash(guests)
	reordered := []Guest{guests[1], guests[0]}
	reordered[0].Place.Location += "0"
	reordered[0].Place.Mode = "transit"
	if guestHash(reordered) != want {
		t.Fatal("order, default mode and coordinate formatting should not affect plans")
	}
	if guestHash(append(guests, Guest{ID: 3})) == want {
		t.Fatal("adding a participant must affect plans even before choosing a location")
	}
	strategy := 0
	guests[1].Place.Strategy = &strategy
	if guestHash(guests) == want {
		t.Fatal("transit strategy should affect plans")
	}
}

func TestPlanKeepsOnlyRecentPlans(t *testing.T) {
	guests := planTestGuests()
	a, event := newPlanTestApp(t, guests...)
	a.maps = fakeMultiPlanMaps(guests)
	oldest := time.Now().Unix() - 1000
	var oldestID int
	for i := range maxEventPlans {
		plan := EventPlan{Event: event.ID, Title: fmt.Sprintf("旧方案%d", i), Result: encode(Result{}), Created: oldest + int64(i), Updated: oldest + int64(i)}
		if err := a.db.Create(&plan).Error; err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldestID = plan.ID
		}
	}
	if _, err := a.plan(context.Background(), actor{ID: 1}, event, Options{Keyword: "KTV"}); err != nil {
		t.Fatal(err)
	}
	var plans []EventPlan
	if err := a.db.Where("event = ?", event.ID).Order("created ASC, id ASC").Find(&plans).Error; err != nil {
		t.Fatal(err)
	}
	if len(plans) != maxEventPlans {
		t.Fatalf("plans = %d, want %d", len(plans), maxEventPlans)
	}
	for _, plan := range plans {
		if plan.ID == oldestID {
			t.Fatal("oldest plan was not pruned")
		}
	}
	var row EventRow
	if err := a.db.First(&row, event.ID).Error; err != nil {
		t.Fatal(err)
	}
	var active EventPlan
	if err := a.db.First(&active, row.ActivePlan).Error; err != nil {
		t.Fatal(err)
	}
	if active.Title != "KTV" {
		t.Fatalf("active plan title = %q, want KTV", active.Title)
	}
}

func TestBackfillEventPlansMigratesLegacyResult(t *testing.T) {
	a, event := newPlanTestApp(t, planTestGuests()...)
	legacy := Result{Options: Options{Keyword: "KTV", Count: 5, Sort: "balanced"}, Candidates: []Candidate{{Place: Place{ID: "ktv-1", Name: "旧方案"}}}}
	if err := a.db.Model(&EventRow{}).Where("id = ?", event.ID).Update("result", encode(legacy)).Error; err != nil {
		t.Fatal(err)
	}
	if err := backfillEventPlans(a.db); err != nil {
		t.Fatal(err)
	}
	if err := backfillEventPlans(a.db); err != nil {
		t.Fatal(err)
	}
	var plans []EventPlan
	if err := a.db.Where("event = ?", event.ID).Find(&plans).Error; err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Title != "KTV" || plans[0].GuestHash != guestHash(event.Guests) {
		t.Fatalf("backfilled plans = %+v, want one KTV plan", plans)
	}
	var row EventRow
	if err := a.db.First(&row, event.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.ActivePlan != plans[0].ID {
		t.Fatalf("active plan = %d, want %d", row.ActivePlan, plans[0].ID)
	}
	loaded, err := a.loadEvent(event.ID, actor{ID: 1, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Plans) != 1 || loaded.ActivePlan != plans[0].ID || loaded.Result == nil || loaded.Result.Options.Keyword != "KTV" {
		t.Fatalf("loaded event = plans %+v active %d result %+v", loaded.Plans, loaded.ActivePlan, loaded.Result)
	}
	place := event.Guests[0].Place
	place.Mode = "walking"
	savePlaceTestGuest(t, a, event.ID, 1, place)
	if err := backfillEventPlans(a.db); err != nil {
		t.Fatal(err)
	}
	changed, err := a.loadEvent(event.ID, actor{ID: 1})
	if err != nil || !changed.Stale {
		t.Fatalf("repeated migration should preserve original trip inputs: stale=%v err=%v", changed.Stale, err)
	}
}

func TestReuseRetriesMissingRoutes(t *testing.T) {
	guests := planTestGuests()
	a, event := newPlanTestApp(t, guests...)
	var failing atomic.Bool
	failing.Store(true)
	a.maps = fakeMapClient(func(r *http.Request) any {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v5/place/around"):
			return aroundBody(aroundPOI("ktv-1", "星汇·娱乐(回龙观店)", "116.340000,40.070000", 4.5, 0))
		case strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated"):
			if failing.Load() {
				return throttledBody("10021", "CUQPS_HAS_EXCEEDED_THE_LIMIT")
			}
			return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
				"cost": map[string]any{"duration": "1200"}, "distance": "8000",
			}}}}
		default:
			return map[string]any{"status": "0", "info": "unexpected path"}
		}
	})
	a.maps.backoff = time.Millisecond
	admin := actor{ID: 1, Admin: true}

	first, err := a.plan(context.Background(), admin, event, Options{Keyword: "KTV"})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Candidates) != 1 || first.Candidates[0].Missing != len(guests) {
		t.Fatalf("first plan = %+v, want %d missing routes", first.Candidates, len(guests))
	}
	if got := first.Candidates[0].Routes[0].Error; got != "高德服务繁忙，请稍后重试" {
		t.Fatalf("first route error = %q, want busy message", got)
	}

	loaded, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	failing.Store(false)
	retried, err := a.plan(context.Background(), admin, loaded, Options{
		Keyword: "KTV", Sort: "mean", Reuse: true,
		Count: loaded.Result.Options.Count, MinRating: loaded.Result.Options.MinRating,
		Traffic: loaded.Result.Options.Traffic, Departure: loaded.Result.Options.Departure,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(retried.Candidates) != 1 || retried.Candidates[0].Missing != 0 {
		t.Fatalf("retried plan = %+v, want all routes recovered", retried.Candidates)
	}
	for i, route := range retried.Candidates[0].Routes {
		if route.Error != "" || route.Seconds != 1200 || route.User != guests[i].ID {
			t.Fatalf("route %d = %+v, want 1200s for guest %d", i, route, guests[i].ID)
		}
	}
	if retried.Candidates[0].Mean != 20 {
		t.Fatalf("mean = %v, want 20", retried.Candidates[0].Mean)
	}
}
