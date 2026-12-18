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
	loaded.Guests = guests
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
	if loaded.ActivePlan != loaded.Plans[0].ID || loaded.Plans[0].Title != "牛New寿喜烧" {
		t.Fatalf("active plan = %+v, want newest 牛New寿喜烧", loaded.Plans)
	}
	if loaded.Result == nil || loaded.Result.Options.Keyword != "牛New寿喜烧" {
		t.Fatalf("active result = %+v, want 牛New寿喜烧", loaded.Result)
	}
	if len(food.Candidates) != 2 || len(ktv.Candidates) != 2 {
		t.Fatalf("candidate counts = %d/%d, want 2/2", len(ktv.Candidates), len(food.Candidates))
	}

	ktvPlanID := loaded.Plans[1].ID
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

	switched.Guests = guests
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
	if err := a.db.First(&other, loaded.Plans[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	var otherResult Result
	if err := json.Unmarshal([]byte(other.Result), &otherResult); err != nil || otherResult.Options.Keyword != "牛New寿喜烧" {
		t.Fatalf("other plan was modified: %q err=%v", other.Result, err)
	}
}

func TestGuestChangeClearsSavedPlans(t *testing.T) {
	guests := planTestGuests()
	a, event := newPlanTestApp(t, guests...)
	a.maps = fakeMultiPlanMaps(guests)
	for _, user := range []User{
		{ID: 1, Username: "plan_u1", Name: "muzimu"},
		{ID: 2, Username: "plan_u2", Name: "Mia"},
	} {
		if err := a.db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, guest := range guests {
		if err := a.db.Create(&EventGuest{Event: event.ID, UID: guest.ID, Place: encode(guest.Place)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin := actor{ID: 1, Admin: true}
	if _, err := a.plan(context.Background(), admin, event, Options{Keyword: "KTV"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.plan(context.Background(), admin, loaded, Options{Keyword: "牛New寿喜烧"}); err != nil {
		t.Fatal(err)
	}

	place := guests[0].Place
	place.Location = "116.320000,40.070000"
	request := httptest.NewRequest("POST", "/api/event/1/guest", strings.NewReader(encode(object{"User": 1, "Place": place})))
	request.SetPathValue("id", "1")
	if _, err := a.guest(request, admin); err != nil {
		t.Fatal(err)
	}

	var plans int64
	if err := a.db.Model(&EventPlan{}).Where("event = ?", event.ID).Count(&plans).Error; err != nil {
		t.Fatal(err)
	}
	if plans != 0 {
		t.Fatalf("plans after guest change = %d, want 0", plans)
	}
	var row EventRow
	if err := a.db.First(&row, event.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Result != "" || row.ActivePlan != 0 {
		t.Fatalf("event after guest change = result %q active %d, want cleared", row.Result, row.ActivePlan)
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
	a, event := newPlanTestApp(t)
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
	if len(plans) != 1 || plans[0].Title != "KTV" {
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
	loaded.Guests = guests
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
