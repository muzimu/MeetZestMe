package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeMapClient(handle func(*http.Request) any) *mapClient {
	return &mapClient{
		key:  "test",
		pace: rate.NewLimiter(rate.Inf, 1),
		client: http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			body, err := json.Marshal(handle(r))
			if err != nil {
				return nil, err
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(string(body))),
				Request:    r,
			}, nil
		})},
	}
}

func aroundPOI(id, name, location string, rating, cost float64) map[string]any {
	return map[string]any{
		"id": id, "name": name, "cityname": "北京市", "adname": "东城区", "address": "测试路1号",
		"location": location, "adcode": "110101",
		"business": map[string]any{"rating": rating, "cost": cost},
	}
}

func aroundPOIWithCategory(id, name, location string, rating, cost float64, category string) map[string]any {
	p := aroundPOI(id, name, location, rating, cost)
	p["type"] = "餐饮服务;餐饮相关场所;餐饮相关"
	p["business"].(map[string]any)["keytag"] = category
	return p
}

func aroundBody(pois ...map[string]any) map[string]any {
	items := make([]map[string]any, 0, len(pois))
	items = append(items, pois...)
	return map[string]any{"status": "1", "pois": items}
}

func TestNearbyExpandsRadiusUntilCount(t *testing.T) {
	var radii []int
	m := fakeMapClient(func(r *http.Request) any {
		radius, _ := strconv.Atoi(r.URL.Query().Get("radius"))
		radii = append(radii, radius)
		switch {
		case radius <= 2500:
			return aroundBody(aroundPOI("a", "牛New寿喜烧(近店)", "116.400000,39.900000", 4.5, 100))
		case radius <= 10000:
			return aroundBody(
				aroundPOI("a", "牛New寿喜烧(近店)", "116.400000,39.900000", 4.5, 100),
				aroundPOI("b", "牛New寿喜烧(低分店)", "116.410000,39.900000", 3.2, 80),
			)
		default:
			return aroundBody(
				aroundPOI("c", "牛New寿喜烧(远店)", "116.420000,39.900000", 4.6, 120),
				aroundPOI("d", "牛New寿喜烧(更远店)", "116.430000,39.900000", 4.7, 130),
			)
		}
	})

	venues, found, err := m.nearby(context.Background(), "牛New寿喜烧", "116.390000,39.900000", 2500, 4.0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !found || len(venues) != 2 || venues[0].ID != "a" || venues[1].ID != "c" {
		t.Fatalf("nearby = %+v found=%v, want IDs [a c] and found=true", venues, found)
	}
	if want := []int{2500, 5000, 10000, 20000}; !slices.Equal(radii, want) {
		t.Fatalf("radius sequence = %v, want %v", radii, want)
	}
}

func TestNearbyExpandsToFiftyKilometersWhenEmpty(t *testing.T) {
	var radii []int
	m := fakeMapClient(func(r *http.Request) any {
		radius, _ := strconv.Atoi(r.URL.Query().Get("radius"))
		radii = append(radii, radius)
		return aroundBody()
	})

	venues, found, err := m.nearby(context.Background(), "牛New寿喜烧", "116.390000,39.900000", 2500, 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if found || len(venues) != 0 {
		t.Fatalf("nearby = %+v found=%v, want empty and not found", venues, found)
	}
	if want := []int{2500, 5000, 10000, 20000, 40000, 50000}; !slices.Equal(radii, want) {
		t.Fatalf("radius sequence = %v, want %v", radii, want)
	}
}

func newPlanTestApp(t *testing.T, guests ...Guest) (*app, Event) {
	t.Helper()
	a := openPrivacyTestApp(t)
	if err := a.db.Create(&EventRow{ID: 1, Org: 1, Title: "测试活动", Owner: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for _, guest := range guests {
		user := User{ID: guest.ID, Username: "plan_u" + strconv.Itoa(guest.ID), Name: guest.Name}
		if err := a.db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
		if err := a.db.Create(&EventGuest{Event: 1, UID: guest.ID, Place: encode(guest.Place)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return a, Event{ID: 1, Org: 1, Owner: 1, Title: "测试活动", Guests: guests}
}

func TestPlanExpandsSearchToDistantStores(t *testing.T) {
	guests := []Guest{
		{ID: 1, Name: "muzimu", Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"}},
		{ID: 2, Name: "Mia", Place: Place{ID: "g2", Name: "天鑫家园", Address: "北京市昌平区霍营东小口镇", Location: "116.375206,40.080639", City: "110114"}},
	}
	a, e := newPlanTestApp(t, guests...)

	stores := []struct {
		id, name, location string
		rating, cost       float64
		minutes            [2]int
	}{
		{"100", "牛New寿喜烧(王府井apm店)", "116.411903,39.914432", 4.5, 143, [2]int{5358, 3954}},
		{"200", "牛New寿喜烧(北京银泰中心建国门外大街店)", "116.459475,39.907225", 4.6, 230, [2]int{5292, 4248}},
		{"300", "牛New寿喜烧(朝阳大悦城店)", "116.518262,39.924775", 4.5, 228, [2]int{5622, 4656}},
		{"400", "牛New寿喜烧(朝阳合生汇店)", "116.482144,39.893742", 4.5, 217, [2]int{5880, 5166}},
		{"500", "牛New寿喜烧(长楹天街店)", "116.598460,39.924989", 4.6, 183, [2]int{5982, 5016}},
	}
	durations := map[string][2]int{}
	var pois []map[string]any
	for _, store := range stores {
		pois = append(pois, aroundPOI(store.id, store.name, store.location, store.rating, store.cost))
		durations[store.location] = store.minutes
	}
	var radii []int
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			radius, _ := strconv.Atoi(r.URL.Query().Get("radius"))
			radii = append(radii, radius)
			if radius >= 40000 {
				return aroundBody(pois...)
			}
			return aroundBody()
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			query := r.URL.Query()
			minutes := durations[query.Get("destination")]
			seconds := minutes[0]
			if query.Get("origin") == guests[1].Place.Location {
				seconds = minutes[1]
			}
			return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
				"cost": map[string]any{"duration": strconv.Itoa(seconds)}, "distance": "20000",
			}}}}
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	result, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "牛New寿喜烧"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 5 {
		t.Fatalf("candidates = %d, want 5", len(result.Candidates))
	}
	if want := []int{2500, 5000, 10000, 20000, 40000}; !slices.Equal(radii, want) {
		t.Fatalf("radius sequence = %v, want %v", radii, want)
	}
	if result.Options.Sort != "mean" || result.Candidates[0].Place.Name != "牛New寿喜烧(王府井apm店)" {
		t.Fatalf("default sort = %q, top candidate = %q, want mean and 王府井apm店", result.Options.Sort, result.Candidates[0].Place.Name)
	}
	for i, candidate := range result.Candidates {
		if candidate.Missing != 0 {
			t.Fatalf("candidate %d has %d missing routes", i, candidate.Missing)
		}
	}
	var saved EventRow
	if err := a.db.First(&saved, 1).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 1 || saved.Stale || saved.Result == "" {
		t.Fatalf("saved event = revision %d stale %v result length %d", saved.Revision, saved.Stale, len(saved.Result))
	}
}

// 汤泉洗浴要能泡汤，不能退化成纯 SPA；店名带“汤泉/洗浴”的店不算 SPA。
func TestNarrowCategoryKeywordRejectsSPA(t *testing.T) {
	opts := Options{Keyword: "汤泉洗浴", MinCost: 300}
	for _, place := range []Place{
		{Name: "隐逸SPA(辉煌国际店)", Category: "SPA", CategoryGroup: "洗浴推拿场所", Cost: 397},
		{Name: "一梵FUN柔艺SPA轻奢会所", Category: "SPA", CategoryGroup: "洗浴推拿场所", Cost: 323},
		{Name: "若歌诗养生", Category: "足疗", CategoryGroup: "洗浴推拿场所", Cost: 480},
	} {
		if placeAllowed(place, opts) {
			t.Fatalf("%q allowed for keyword %q, want rejected", place.Name, opts.Keyword)
		}
	}
	for _, place := range []Place{
		{Name: "溪溪里汤泉", Category: "洗浴", CategoryGroup: "洗浴推拿场所", Cost: 309},
		{Name: "汤泉良子(电大店)", Category: "SPA", CategoryGroup: "洗浴推拿场所", Cost: 320},
		{Name: "清华池(回龙观店)", Category: "洗浴中心", CategoryGroup: "洗浴推拿场所", Cost: 320},
	} {
		if !placeAllowed(place, opts) {
			t.Fatalf("%q rejected for keyword %q, want allowed", place.Name, opts.Keyword)
		}
	}
}

func TestRelatedKeywordsSkipCategoryGroupForNarrowKeyword(t *testing.T) {
	venues := []Place{{Category: "SPA", CategoryGroup: "美容美发店"}, {Category: "洗浴", CategoryGroup: "洗浴推拿场所"}}
	if got := relatedKeywords(venues, "汤泉洗浴"); slices.Contains(got, "SPA") || slices.Contains(got, "美容美发店") {
		t.Fatalf("related keywords = %v, want no SPA or 美容美发店", got)
	}
	if got := relatedKeywords(venues, "美食"); slices.Contains(got, "美容美发店") {
		t.Fatalf("related keywords = %v, want no category group for broad keyword", got)
	}
}

func TestPlanExpandsSparseVenueSearchByCategory(t *testing.T) {
	guest := Guest{
		ID: 1, Name: "muzimu",
		Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"},
	}
	a, e := newPlanTestApp(t, guest)
	const keyword = "哈马尔罕·丝路美食清真餐厅(大钟寺店)"
	old := Place{ID: "target", Name: keyword, Address: "北京市海淀区四道口北街", Location: "116.342220,39.964169", City: "110108", Rating: 4.6, Cost: 117}
	e.Result = &Result{
		Options:    Options{Keyword: keyword, Count: 5, Sort: "balanced"},
		Venues:     []Place{old},
		Candidates: []Candidate{{Place: old}},
	}
	target := aroundPOIWithCategory("target", keyword, "116.342220,39.964169", 4.6, 117, "新疆菜")
	related := []map[string]any{
		target,
		aroundPOIWithCategory("x1", "金丝特餐厅·新疆巴州", "116.350000,39.950000", 4.8, 118, "新疆菜"),
		aroundPOIWithCategory("x2", "尤苏福新疆美食", "116.360000,39.960000", 4.5, 63, "西北菜"),
		aroundPOIWithCategory("x3", "撒拉花儿·新疆味道", "116.370000,39.970000", 4.6, 73, "新疆菜"),
		aroundPOIWithCategory("x4", "巴依老爷新疆美食", "116.380000,39.980000", 4.4, 83, "新疆菜"),
		aroundPOIWithCategory("x5", "丝路人家·清真西北菜", "116.390000,39.990000", 4.3, 56, "西北菜"),
	}
	var searched []string
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			searched = append(searched, r.URL.Query().Get("keywords"))
			if r.URL.Query().Get("keywords") == "新疆菜" {
				return aroundBody(related...)
			}
			return aroundBody(target)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
				"cost": map[string]any{"duration": "1200"}, "distance": "8000",
			}}}}
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	result, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: keyword, Count: 5, Reuse: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 5 {
		t.Fatalf("candidates = %d, want 5", len(result.Candidates))
	}
	if !slices.Contains(searched, "新疆菜") {
		t.Fatalf("searched keywords = %v, want category expansion", searched)
	}
	ids := make([]string, 0, len(result.Candidates))
	for _, candidate := range result.Candidates {
		ids = append(ids, candidate.Place.ID)
	}
	if !slices.Contains(ids, "target") {
		t.Fatalf("expanded candidates = %v, want original target retained", ids)
	}
}

func TestPlanReportsFiftyKilometerSearchWhenEmpty(t *testing.T) {
	a, e := newPlanTestApp(t, Guest{
		ID: 1, Name: "muzimu",
		Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"},
	})
	var radii []int
	a.maps = fakeMapClient(func(r *http.Request) any {
		radius, _ := strconv.Atoi(r.URL.Query().Get("radius"))
		radii = append(radii, radius)
		return aroundBody()
	})

	_, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "牛New寿喜烧"})
	var issue problem
	if !errors.As(err, &issue) || issue.message != "50 公里内没有找到「牛New寿喜烧」，试试其他关键词" {
		t.Fatalf("plan error = %v", err)
	}
	if want := []int{2500, 5000, 10000, 20000, 40000, 50000}; !slices.Equal(radii, want) {
		t.Fatalf("radius sequence = %v, want %v", radii, want)
	}
}

func TestNearbyReadsLaterPagesForSparseCategory(t *testing.T) {
	var pages []string
	m := fakeMapClient(func(r *http.Request) any {
		page := r.URL.Query().Get("page_num")
		pages = append(pages, page)
		// 高德单页 25 条：第一页塞满 SPA，真汤泉落在第二页。
		if page == "1" {
			pois := make([]map[string]any, 25)
			for i := range pois {
				pois[i] = aroundPOIWithCategory(strconv.Itoa(i), "隐逸SPA", "116.400000,39.900000", 4.8, 397, "SPA")
			}
			return aroundBody(pois...)
		}
		return aroundBody(aroundPOIWithCategory("x", "溪溪里汤泉", "116.410000,39.900000", 4.6, 309, "洗浴"))
	})

	venues, _, err := m.nearbyFiltered(context.Background(), "汤泉洗浴", "116.390000,39.900000", 2500, Options{Keyword: "汤泉洗浴", MinCost: 300}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(venues) != 1 || venues[0].Name != "溪溪里汤泉" {
		t.Fatalf("venues = %+v, want only 溪溪里汤泉 from page 2", venues)
	}
	if len(pages) < 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("pages = %v, want first radius to read page 1 then 2", pages)
	}
}

func TestPlanReportsRatingFilterWithinFiftyKilometers(t *testing.T) {
	a, e := newPlanTestApp(t, Guest{
		ID: 1, Name: "muzimu",
		Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"},
	})
	var radii []int
	a.maps = fakeMapClient(func(r *http.Request) any {
		radius, _ := strconv.Atoi(r.URL.Query().Get("radius"))
		radii = append(radii, radius)
		return aroundBody(aroundPOI("a", "牛New寿喜烧(评分不足)", "116.400000,39.900000", 4.0, 100))
	})

	_, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "牛New寿喜烧", MinRating: 4.8})
	var issue problem
	if !errors.As(err, &issue) || issue.message != "50 公里内没有符合条件的地点，试试其他关键词或降低评分要求" {
		t.Fatalf("plan error = %v", err)
	}
	if want := []int{2500, 5000, 10000, 20000, 40000, 50000}; !slices.Equal(radii, want) {
		t.Fatalf("radius sequence = %v, want %v", radii, want)
	}
}

func TestPlanEnforcesPerCapitaBudgetAndExcludesUnknownCost(t *testing.T) {
	a, e := newPlanTestApp(t, Guest{
		ID: 1, Name: "muzimu",
		Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"},
	})
	venues := []map[string]any{
		aroundPOI("above", "超预算", "116.311000,40.062000", 4.8, 125),
		aroundPOI("upper", "预算上限内", "116.312000,40.062000", 4.5, 120),
		aroundPOI("middle", "预算中间", "116.313000,40.062000", 4.4, 88),
		aroundPOI("below", "低于预算", "116.314000,40.062000", 4.3, 59),
		aroundPOI("unknown", "价格未知", "116.315000,40.062000", 4.9, 0),
	}
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			return aroundBody(venues...)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return transitRouteBody("116.310794,40.062454;116.312000,40.062000", 1200)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	result, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "美食", Count: 5, MinCost: 60, MaxCost: 120})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2 in-budget venues", len(result.Candidates))
	}
	for _, candidate := range result.Candidates {
		if candidate.Place.Cost < 60 || candidate.Place.Cost > 120 {
			t.Fatalf("candidate %q cost %.0f is outside 60-120", candidate.Place.Name, candidate.Place.Cost)
		}
	}
}

func TestPlanEnforcesMinRatingAndExcludesUnknownRating(t *testing.T) {
	a, e := newPlanTestApp(t, Guest{
		ID: 1, Name: "muzimu",
		Place: Place{ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号", Location: "116.310794,40.062454", City: "110114"},
	})
	venues := []map[string]any{
		aroundPOI("top", "高分店", "116.311000,40.062000", 4.8, 100),
		aroundPOI("edge", "刚好达标", "116.312000,40.062000", 4.5, 90),
		aroundPOI("low", "评分不足", "116.313000,40.062000", 4.4, 80),
		aroundPOI("unknown", "评分未知", "116.314000,40.062000", 0, 70),
	}
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			return aroundBody(venues...)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return transitRouteBody("116.310794,40.062454;116.312000,40.062000", 1200)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	result, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "美食", Count: 5, MinRating: 4.5})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2 rating-qualified venues", len(result.Candidates))
	}
	for _, candidate := range result.Candidates {
		if candidate.Place.Rating < 4.5 {
			t.Fatalf("candidate %q rating %.1f is below 4.5", candidate.Place.Name, candidate.Place.Rating)
		}
	}
}

func TestReuseDoesNotBypassBudgetOrRating(t *testing.T) {
	guests := []Guest{{ID: 1, Name: "muzimu", Place: Place{
		ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号",
		Location: "116.310794,40.062454", City: "110114",
	}}}
	a, event := newPlanTestApp(t, guests...)
	overBudget := aroundPOI("over", "超预算高分店", "116.311000,40.062000", 4.8, 125)
	lowRating := aroundPOI("low", "预算内低分店", "116.312000,40.062000", 4.2, 88)
	qualified := aroundPOI("ok", "预算评分都达标", "116.313000,40.062000", 4.6, 90)
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			return aroundBody(overBudget, lowRating, qualified)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return transitRouteBody("116.310794,40.062454;116.313000,40.062000", 1200)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})
	admin := actor{ID: 1, Admin: true}

	if _, err := a.plan(context.Background(), admin, event, Options{Keyword: "美食", Count: 2}); err != nil {
		t.Fatal(err)
	}
	loaded, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Result == nil || len(loaded.Result.Candidates) < 2 {
		t.Fatalf("initial result = %+v, want at least 2 candidates", loaded.Result)
	}
	filtered, err := a.plan(context.Background(), admin, loaded, Options{
		Keyword: "美食", Count: 2, Reuse: true, MinCost: 60, MaxCost: 120, MinRating: 4.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Candidates) != 1 || filtered.Candidates[0].Place.ID != "ok" {
		t.Fatalf("filtered reuse candidates = %+v, want only qualified venue", filtered.Candidates)
	}
	if filtered.Options.MinCost != 60 || filtered.Options.MaxCost != 120 || filtered.Options.MinRating != 4.5 {
		t.Fatalf("filtered options = %+v", filtered.Options)
	}

	reloaded, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	legacy := reloaded
	legacy.Result = &Result{
		Options: Options{Keyword: "美食", Count: 2, Sort: "balanced"},
		Venues:  []Place{{ID: "over", Name: "超预算高分店", Rating: 4.8, Cost: 125}, {ID: "low", Name: "预算内低分店", Rating: 4.2, Cost: 88}},
	}
	legacyResult, err := a.plan(context.Background(), admin, legacy, Options{
		Keyword: "美食", Count: 2, Reuse: true, MinCost: 60, MaxCost: 120, MinRating: 4.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(legacyResult.Candidates) != 1 || legacyResult.Candidates[0].Place.ID != "ok" {
		t.Fatalf("legacy venues reuse candidates = %+v, want refreshed qualified venue", legacyResult.Candidates)
	}
}

func TestPlanEnforcesExclusiveBoundsAndDoesNotReuseUnfilteredCandidates(t *testing.T) {
	guests := []Guest{{ID: 1, Name: "muzimu", Place: Place{
		ID: "g1", Name: "回龙观村中区", Address: "北京市昌平区龙域中路9号",
		Location: "116.310794,40.062454", City: "110114",
	}}}
	a, event := newPlanTestApp(t, guests...)
	venues := []map[string]any{
		aroundPOI("edge-cost", "刚好120元", "116.311000,40.062000", 4.8, 120),
		aroundPOI("edge-rating", "刚好4.5分", "116.312000,40.062000", 4.5, 110),
		aroundPOI("inside", "严格范围内", "116.313000,40.062000", 4.6, 119),
	}
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			return aroundBody(venues...)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return transitRouteBody("116.310794,40.062454;116.313000,40.062000", 1200)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})
	admin := actor{ID: 1, Admin: true}
	initial, err := a.plan(context.Background(), admin, event, Options{Keyword: "美食", Count: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(initial.Candidates) != 3 {
		t.Fatalf("initial candidates = %d, want 3", len(initial.Candidates))
	}
	loaded, err := a.loadEvent(event.ID, admin)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := a.plan(context.Background(), admin, loaded, Options{
		Keyword: "美食", Count: 3, Reuse: true,
		MinRating: 4.5, MinRatingExclusive: true,
		MaxCost: 120, MaxCostExclusive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Candidates) != 1 || filtered.Candidates[0].Place.ID != "inside" {
		t.Fatalf("filtered candidates = %+v, want only strictly in-range venue", filtered.Candidates)
	}
	if !filtered.Options.MinRatingExclusive || !filtered.Options.MaxCostExclusive {
		t.Fatalf("stored options = %+v, want exclusive flags retained", filtered.Options)
	}
}

func TestPlanSearchesChoiceCategories(t *testing.T) {
	guests := planTestGuests()
	a, e := newPlanTestApp(t, guests...)
	var searched []string
	a.maps = fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/place/around") {
			keyword := r.URL.Query().Get("keywords")
			searched = append(searched, keyword)
			switch keyword {
			case "云南菜":
				return aroundBody(aroundPOI("yn-1", "滇香云南菜", "116.340000,40.070000", 4.5, 80))
			case "江西菜":
				return aroundBody(aroundPOI("jx-1", "赣味江西菜", "116.350000,40.075000", 4.3, 60))
			}
			return aroundBody()
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
				"cost": map[string]any{"duration": "1600"}, "distance": "12000",
			}}}}
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	result, err := a.plan(context.Background(), actor{ID: 1}, e, Options{Keyword: "云南菜或者江西菜"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(searched, "云南菜") || !slices.Contains(searched, "江西菜") || slices.Contains(searched, "云南菜或者江西菜") {
		t.Fatalf("searched keywords = %v, want 云南菜 and 江西菜", searched)
	}
	if len(result.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(result.Candidates))
	}
	ids := []string{result.Candidates[0].Place.ID, result.Candidates[1].Place.ID}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"jx-1", "yn-1"}) {
		t.Fatalf("candidate IDs = %v, want [jx-1 yn-1]", ids)
	}
}

func TestSplitChoiceKeywords(t *testing.T) {
	for keyword, want := range map[string][]string{
		"云南菜或者江西菜": {"云南菜", "江西菜"},
		"云南菜或江西菜":  {"云南菜", "江西菜"},
		"云南菜、江西菜":  {"云南菜", "江西菜"},
		"云南菜还是江西菜": {"云南菜", "江西菜"},
		"牛New寿喜烧":  nil,
		"汤泉/洗浴":    nil,
	} {
		if got := splitChoiceKeywords(keyword); !slices.Equal(got, want) {
			t.Fatalf("splitChoiceKeywords(%q) = %v, want %v", keyword, got, want)
		}
	}
}
