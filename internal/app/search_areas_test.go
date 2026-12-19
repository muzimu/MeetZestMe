package app

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func transitRouteBody(path string, seconds int) map[string]any {
	return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
		"cost": map[string]any{"duration": strconv.Itoa(seconds)}, "distance": "10000",
		"segments": []map[string]any{{"bus": map[string]any{"buslines": []map[string]any{{"name": "测试线路", "polyline": path}}}}},
	}}}}
}

func pathRouteBody(path string, seconds int) map[string]any {
	return map[string]any{"status": "1", "route": map[string]any{"paths": []map[string]any{{
		"cost": map[string]any{"duration": strconv.Itoa(seconds)}, "distance": "10000",
		"steps": []map[string]any{{"polyline": path}},
	}}}}
}

func multiStepRouteBody(steps []map[string]any, seconds int) map[string]any {
	return map[string]any{"status": "1", "route": map[string]any{"paths": []map[string]any{{
		"cost": map[string]any{"duration": strconv.Itoa(seconds)}, "distance": "10000",
		"steps": steps,
	}}}}
}

func transitSegmentsRouteBody(seconds int, segments ...map[string]any) map[string]any {
	return map[string]any{"status": "1", "route": map[string]any{"transits": []map[string]any{{
		"cost": map[string]any{"duration": strconv.Itoa(seconds)}, "distance": "10000",
		"segments": segments,
	}}}}
}

func TestSamplePathInterpolatesByDistance(t *testing.T) {
	points := samplePath("116.000000,40.000000;116.020000,40.000000", 0.25, 0.5, 0.75)
	want := []float64{116.005, 116.010, 116.015}
	if len(points) != len(want) {
		t.Fatalf("points = %v, want %d samples", points, len(want))
	}
	for i, point := range points {
		x, _, ok := coordinates(point)
		if !ok || math.Abs(x-want[i]) > 1e-6 {
			t.Fatalf("point %d = %s, want longitude %.6f", i, point, want[i])
		}
	}
}

func TestRankedTransitStopsPrefersRailNearReference(t *testing.T) {
	stops := []transitStop{
		{Name: "公交站", Location: "116.401174,40.000000"},
		{Name: "地铁站", Location: "116.398355,40.000000", Rail: true},
	}
	ranked := rankedTransitStops(stops, "116.400000,40.000000")
	if len(ranked) != 2 || ranked[0].Name != "地铁站" {
		t.Fatalf("ranked stops = %+v, want 地铁站 first despite slightly farther", ranked)
	}
}

func TestSearchAreasChoosesTransitStationByBalancedTravelTime(t *testing.T) {
	strategy := 7
	event := Event{Guests: []Guest{
		{ID: 1, Place: Place{Location: "116.300000,40.000000", City: "110101", Mode: "transit", Strategy: &strategy}},
		{ID: 2, Place: Place{Location: "116.500000,40.000000", City: "110101", Mode: "transit", Strategy: &strategy}},
	}}
	busStep := map[string]any{
		"name": "495路", "type": "公交线路",
		"polyline":       "116.300000,40.000000;116.395000,40.000000",
		"departure_stop": map[string]any{"name": "起点站", "location": "116.300000,40.000000"},
		"arrival_stop":   map[string]any{"name": "公交终点", "location": "116.395000,40.000000"},
	}
	metroStep := map[string]any{
		"name": "地铁18号线", "type": "地铁线路",
		"polyline":       "116.395000,40.000000;116.450000,40.000000;116.500000,40.000000",
		"departure_stop": map[string]any{"name": "地铁换乘站", "location": "116.395000,40.000000"},
		"via_stops": []map[string]any{
			{"name": "靠近中点但不均衡站", "location": "116.400500,40.000000"},
			{"name": "时间均衡站", "location": "116.402500,40.000000"},
			{"name": "远端站", "location": "116.460000,40.000000"},
		},
		"arrival_stop": map[string]any{"name": "终点站", "location": "116.500000,40.000000"},
	}
	m := fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			query := r.URL.Query()
			origin, destination := query.Get("origin"), query.Get("destination")
			if destination == "116.500000,40.000000" {
				return transitSegmentsRouteBody(1800,
					map[string]any{"bus": map[string]any{"buslines": []map[string]any{busStep}}},
					map[string]any{"bus": map[string]any{"buslines": []map[string]any{metroStep}}},
				)
			}
			byDestination := map[string]map[string]int{
				"116.400500,40.000000": {"116.300000,40.000000": 600, "116.500000,40.000000": 3000},
				"116.402500,40.000000": {"116.300000,40.000000": 1500, "116.500000,40.000000": 1600},
				"116.460000,40.000000": {"116.300000,40.000000": 1800, "116.500000,40.000000": 900},
			}
			seconds := 9000
			if values, ok := byDestination[destination]; ok {
				if value, ok := values[origin]; ok {
					seconds = value
				}
			}
			return transitRouteBody("", seconds)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	center, _, _, err := m.searchAreas(context.Background(), event, Options{Traffic: true})
	if err != nil {
		t.Fatal(err)
	}
	if center != "116.402500,40.000000" {
		t.Fatalf("center = %q, want time-balanced station 116.402500 instead of closer midpoint station", center)
	}
}

func TestTransitAreasIncludesReverseOnlyStation(t *testing.T) {
	const firstOrigin = "116.300000,40.000000"
	const secondOrigin = "116.500000,40.000000"
	const shared = "116.400000,40.000000"
	const reverseOnly = "116.437000,40.000000"
	firstStrategy, secondStrategy := 7, 2
	first := Place{Location: firstOrigin, Mode: "transit", City: "110101", Strategy: &firstStrategy}
	second := Place{Location: secondOrigin, Mode: "transit", City: "110101", Strategy: &secondStrategy}
	for _, failForward := range []bool{false, true} {
		calls := map[string]int{}
		client := fakeMapClient(func(request *http.Request) any {
			query := request.URL.Query()
			origin, destination := query.Get("origin"), query.Get("destination")
			calls[destination]++
			strategy := firstStrategy
			if origin == secondOrigin {
				strategy = secondStrategy
			}
			if query.Get("strategy") != strconv.Itoa(strategy) || query.Get("time") != "18:20" {
				t.Fatalf("wrong transit strategy or time: %v", query)
			}
			switch destination {
			case firstOrigin, secondOrigin:
				if failForward && destination == secondOrigin {
					return map[string]any{"status": "1", "route": map[string]any{}}
				}
				stops := []object{{"name": "共同车站", "location": shared}}
				if destination == firstOrigin {
					stops = append(stops, object{"name": "反向换乘站", "location": reverseOnly})
				}
				line := object{"type": "地铁线路", "polyline": origin + ";" + destination, "via_stops": stops}
				return transitSegmentsRouteBody(3000, object{"bus": object{"buslines": []object{line}}})
			case shared:
				if origin == firstOrigin {
					return transitRouteBody("", 10*60)
				}
				return transitRouteBody("", 45*60)
			case reverseOnly:
				return transitRouteBody("", 22*60)
			default:
				t.Fatalf("unexpected destination %s", destination)
				return nil
			}
		})
		event := Event{Guests: []Guest{{Place: first}, {Place: second}}}
		center, _, _, err := client.searchAreas(context.Background(), event, Options{Traffic: true, Departure: "18:20"})
		if err != nil || center != reverseOnly || calls[shared] != 2 || calls[reverseOnly] != 2 || calls[firstOrigin] != 1 || calls[secondOrigin] != 1 {
			t.Fatalf("forward unavailable=%v: center=%s calls=%v err=%v", failForward, center, calls, err)
		}
	}
}

func TestTransitCandidatesShareLimitBetweenDirections(t *testing.T) {
	var forward, reverse []transitStop
	for index := range 8 {
		forward = append(forward, transitStop{Location: "116.3" + strconv.Itoa(index) + ",40.0"})
		reverse = append(reverse, transitStop{Location: "116.5" + strconv.Itoa(index) + ",40.0"})
	}
	got := transitCandidates([][]transitStop{forward, reverse})
	if !slices.Equal(got, []transitStop{forward[0], reverse[0], forward[1], reverse[1], forward[2], reverse[2]}) {
		t.Fatalf("unbalanced directions: %+v", got)
	}
}

func TestSearchAreasAvoidsHighwayAtDrivingMidpoint(t *testing.T) {
	strategy := 7
	event := Event{Guests: []Guest{
		{ID: 1, Place: Place{Location: "116.300000,40.000000", City: "110101", Mode: "driving", Strategy: &strategy}},
		{ID: 2, Place: Place{Location: "116.500000,40.000000", City: "110101", Mode: "driving", Strategy: &strategy}},
	}}
	m := fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/direction/driving") {
			return multiStepRouteBody([]map[string]any{
				{"road_name": "上地东路", "instruction": "沿上地东路向东行驶", "polyline": "116.300000,40.000000;116.340000,40.000000"},
				{"road_name": "京藏高速", "instruction": "沿京藏高速向东行驶", "polyline": "116.340000,40.000000;116.440000,40.000000"},
				{"road_name": "信息路", "instruction": "沿信息路向东行驶", "polyline": "116.440000,40.000000;116.500000,40.000000"},
			}, 1200)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	center, _, anchors, err := m.searchAreas(context.Background(), event, Options{Traffic: true})
	if err != nil {
		t.Fatal(err)
	}
	if center != "116.440000,40.000000" {
		t.Fatalf("center = %q, want nearest surface-road exit 116.440000", center)
	}
	if len(anchors) == 0 {
		t.Fatal("anchors = empty, want raw midpoint and corridor fallback")
	}
}

func TestSearchAreasUsesBothMixedModeCorridors(t *testing.T) {
	strategy := 7
	event := Event{Guests: []Guest{
		{ID: 1, Place: Place{Location: "116.300000,40.000000", City: "110101", Mode: "transit", Strategy: &strategy}},
		{ID: 2, Place: Place{Location: "116.500000,40.000000", City: "110101", Mode: "bicycling", Strategy: &strategy}},
	}}
	transitPath := "116.300000,40.000000;116.350000,40.000000;116.400000,40.000000;116.450000,40.000000;116.500000,40.000000"
	bicyclePath := "116.500000,40.000000;116.450000,40.000000;116.400000,40.000000;116.350000,40.000000;116.300000,40.000000"
	m := fakeMapClient(func(r *http.Request) any {
		if strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated") {
			return transitRouteBody(transitPath, 1800)
		}
		if strings.HasSuffix(r.URL.Path, "/v5/direction/bicycling") {
			return pathRouteBody(bicyclePath, 2400)
		}
		return map[string]any{"status": "0", "info": "unexpected path"}
	})

	center, _, anchors, err := m.searchAreas(context.Background(), event, Options{Traffic: true})
	if err != nil {
		t.Fatal(err)
	}
	if center != "116.400000,40.000000" {
		t.Fatalf("center = %q, want geographic centroid", center)
	}
	if len(anchors) != 2 || anchors[0] != "116.350000,40.000000" || anchors[1] != "116.450000,40.000000" {
		t.Fatalf("anchors = %v, want both sides of mixed-mode corridors", anchors)
	}
}

func TestRegionalPoolSharesQuotaAfterFilteringAndDeduplication(t *testing.T) {
	venue := func(id string) Place { return Place{ID: id, Cost: 80, Rating: 4.6} }
	regions := [][]Place{
		{venue("center"), venue("center2"), venue("center3"), venue("center4")},
		{venue("center"), {ID: "over", Cost: 125, Rating: 4.6}, venue("first"), venue("first2"), venue("first3")},
		{{ID: "low", Cost: 80, Rating: 4.2}, venue("last")},
		nil,
	}
	opts := Options{Count: 3, MinCost: 60, MaxCost: 120, MinRating: 4.5}
	pool := regionalPool(regions, opts)
	want := []Place{venue("center"), venue("first"), venue("last"), venue("center2"), venue("first2")}
	if !slices.Equal(pool, want) {
		t.Fatalf("regional pool = %+v, want %+v", pool, want)
	}
	regions = [][]Place{{venue("A")}, {venue("B")}, {venue("C")}, {venue("D")}, {venue("E")}, {venue("F")}, {venue("G")}}
	if got := len(regionalPool(regions, opts)); got != len(regions) {
		t.Fatalf("first round = %d, want one venue from each of %d regions", got, len(regions))
	}
}

func TestPlanEvaluatesMultiAnchorPoolAndReturnsRequestedCount(t *testing.T) {
	const center = "116.400000,40.000000"
	const fastLocation = "116.451000,40.001000"
	guests := []Guest{
		{ID: 1, Name: "公交成员", Place: Place{ID: "g1", Name: "公交起点", Location: "116.300000,40.000000", City: "110101", Mode: "transit"}},
		{ID: 2, Name: "骑行成员", Place: Place{ID: "g2", Name: "骑行起点", Location: "116.500000,40.000000", City: "110101", Mode: "bicycling"}},
	}
	a, event := newPlanTestApp(t, guests...)
	transitPath := "116.300000,40.000000;116.350000,40.000000;116.400000,40.000000;116.450000,40.000000;116.500000,40.000000"
	bicyclePath := "116.500000,40.000000;116.450000,40.000000;116.400000,40.000000;116.350000,40.000000;116.300000,40.000000"
	baseline := []map[string]any{
		aroundPOI("base-1", "中心慢店一", "116.401000,40.000000", 4.8, 80),
		aroundPOI("base-2", "中心慢店二", "116.402000,40.000000", 4.7, 90),
		aroundPOI("base-3", "中心慢店三", "116.403000,40.000000", 4.6, 100),
	}
	var anchorSearches int
	a.maps = fakeMapClient(func(r *http.Request) any {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v5/direction/transit/integrated"):
			return transitRouteBody(transitPath, int(durationForPlanTest(r.URL.Query().Get("destination"))))
		case strings.HasSuffix(r.URL.Path, "/v5/direction/bicycling"):
			return pathRouteBody(bicyclePath, int(durationForPlanTest(r.URL.Query().Get("destination"))))
		case strings.HasSuffix(r.URL.Path, "/v5/place/around"):
			query := r.URL.Query()
			if query.Get("location") == center {
				return aroundBody(baseline...)
			}
			anchorSearches++
			if query.Get("location") == "116.350000,40.000000" {
				return aroundBody(
					aroundPOI("early-1", "沿线慢店一", "116.351000,40.000000", 4.9, 80),
					aroundPOI("early-2", "沿线慢店二", "116.352000,40.000000", 4.9, 80),
					aroundPOI("early-3", "沿线慢店三", "116.353000,40.000000", 4.9, 80),
				)
			}
			return aroundBody(aroundPOI("fast-1", "路线走廊快店", fastLocation, 3.5, 50))
		default:
			return map[string]any{"status": "0", "info": "unexpected path"}
		}
	})

	result, err := a.plan(context.Background(), actor{ID: 1}, event, Options{Keyword: "餐厅", Count: 3, Traffic: true})
	if err != nil {
		t.Fatal(err)
	}
	if anchorSearches != 2 {
		t.Fatalf("anchor searches = %d, want both corridors", anchorSearches)
	}
	if len(result.Candidates) != 3 {
		t.Fatalf("candidates = %d, want requested count 3", len(result.Candidates))
	}
	if result.Candidates[0].Place.Name != "路线走廊快店" {
		t.Fatalf("top candidate = %q, want 路线走廊快店", result.Candidates[0].Place.Name)
	}
	if result.Candidates[0].Worst > 16 {
		t.Fatalf("top candidate worst = %.1f, want faster than baseline", result.Candidates[0].Worst)
	}
	if len(result.Venues) != len(result.Candidates) {
		t.Fatalf("saved venues = %d, candidates = %d", len(result.Venues), len(result.Candidates))
	}
}

func durationForPlanTest(destination string) float64 {
	if destination == "116.451000,40.001000" {
		return 15 * 60
	}
	return 60 * 60
}
