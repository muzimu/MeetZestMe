package app

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"
)

type Options struct {
	Brand              string `json:"brand,omitempty"`
	excluded           map[string]bool
	Keyword            string   `json:"keyword"`
	Keywords           []string `json:"keywords,omitempty"`
	Count              int      `json:"count,omitempty"`
	Sort               string   `json:"sort,omitempty"`
	MinRating          float64  `json:"minRating,omitempty"`
	MinRatingExclusive bool     `json:"minRatingExclusive,omitempty"`
	MinCost            float64  `json:"minCost,omitempty"`
	MinCostExclusive   bool     `json:"minCostExclusive,omitempty"`
	MaxCost            float64  `json:"maxCost,omitempty"`
	MaxCostExclusive   bool     `json:"maxCostExclusive,omitempty"`
	Traffic            bool     `json:"traffic,omitempty"`
	Departure          string   `json:"departure,omitempty"`
	Reuse              bool     `json:"reuse,omitempty"`
}
type Candidate struct {
	Place       Place
	Routes      []Route
	Missing     int
	Mean, Worst float64
	Variance    float64
}
type Result struct {
	planID     int
	Options    Options
	Center     string
	Venues     []Place
	Candidates []Candidate
}

const (
	defaultCandidateCount = 5
	defaultSort           = "mean"
	maxSearchRadius       = 50000
	maxEventPlans         = 12
	minAnchorSpacing      = 1500.0
	maxExtraAnchors       = 6
	maxTransitStations    = 6
	anchorSearchRadius    = 3000
)

func (c *Candidate) measure() {
	// Population variance over all participants, in minutes squared. Never prefer missing routes.
	var sum, squared, worst float64
	c.Missing = 0
	for _, r := range c.Routes {
		if r.Error != "" {
			c.Missing++
			continue
		}
		minutes := float64(r.Seconds) / 60
		sum += minutes
		squared += minutes * minutes
		worst = max(worst, minutes)
	}
	if c.Missing != 0 || len(c.Routes) == 0 {
		return
	}
	count := float64(len(c.Routes))
	c.Mean = sum / count
	c.Worst = worst
	c.Variance = max(0, squared/count-c.Mean*c.Mean)
}

func orderCandidates(candidates []Candidate, strategy string) {
	slices.SortFunc(candidates, func(a, b Candidate) int {
		aComplete, bComplete := a.Missing == 0, b.Missing == 0
		if aComplete != bComplete {
			if aComplete {
				return -1
			}
			return 1
		}
		if !aComplete {
			if result := cmp.Compare(b.Place.Rating, a.Place.Rating); result != 0 {
				return result
			}
			return cmp.Compare(a.Place.Name, b.Place.Name)
		}
		var result int
		switch strategy {
		case "variance":
			result = cmp.Compare(a.Variance, b.Variance)
		case "rating":
			result = cmp.Compare(b.Place.Rating, a.Place.Rating)
		case "balanced":
			result = cmp.Compare(a.Worst, b.Worst)
			if result == 0 {
				result = cmp.Compare(a.Mean, b.Mean)
			}
			if result == 0 {
				result = cmp.Compare(b.Place.Rating, a.Place.Rating)
			}
			if result == 0 {
				result = cmp.Compare(a.Variance, b.Variance)
			}
		}
		if result == 0 {
			result = cmp.Compare(a.Mean, b.Mean)
		}
		if result == 0 {
			result = cmp.Compare(b.Place.Rating, a.Place.Rating)
		}
		if result == 0 {
			result = cmp.Compare(a.Place.Name, b.Place.Name)
		}
		return result
	})
}

func placeKey(p Place) string {
	if p.ID != "" {
		return p.ID
	}
	return p.Name + "@" + p.Location
}

// relatedKeywords：品类词（如“汤泉洗浴”）限定地点类型，不再拿候选里已有的 SPA 等品类反向扩词。
func relatedKeywords(venues []Place, original string) []string {
	seen := map[string]bool{}
	if keyword := strings.TrimSpace(original); keyword != "" {
		seen[keyword] = true
	}
	_, excluded := excludedCategories(original)
	open := broadSearchKeyword(original) == ""
	var out []string
	add := func(keyword string) {
		keyword = strings.TrimSpace(keyword)
		if keyword == "" || seen[keyword] || slices.Contains(excluded, strings.ToLower(keyword)) {
			return
		}
		seen[keyword] = true
		out = append(out, keyword)
	}
	for _, venue := range venues {
		add(venue.Category)
		if open {
			add(venue.CategoryGroup)
		}
	}
	return out
}

// excludedCategories 返回品类词要求命中的词和排除的放松类品类词。
func excludedCategories(keyword string) (want, exclude []string) {
	keyword = strings.ToLower(keyword)
	for _, word := range []string{"汤泉", "洗浴", "泡汤", "温泉", "桑拿"} {
		if strings.Contains(keyword, word) {
			want = append(want, word)
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	return want, []string{"spa", "足疗", "足浴", "推拿", "按摩", "采耳", "汗蒸", "养生", "理疗"}
}

// blockedCategory：店名带汤泉/洗浴的不按名字排除，避免“洗浴推拿场所”里的“推拿”误伤洗浴店。
func blockedCategory(p Place, excluded []string) bool {
	name := strings.ToLower(p.Name)
	if strings.Contains(name, "汤泉") || strings.Contains(name, "洗浴") {
		return false
	}
	text := name + "|" + strings.ToLower(p.Category)
	return slices.ContainsFunc(excluded, func(word string) bool { return strings.Contains(text, word) })
}

func normalizedName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			r -= 0xfee0
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// 兼容手动搜索和旧方案中的中英混排品牌，例如“牛New”。KTV 等品类仍按高德分类匹配。
func searchBrand(opts Options) string {
	keyword := normalizedName(opts.Keyword)
	if brand := normalizedName(opts.Brand); brand != "" && strings.Contains(keyword, brand) {
		return brand
	}
	han, letters := false, 0
	for _, r := range keyword {
		if unicode.Is(unicode.Han, r) {
			han = true
		}
		if r >= 'a' && r <= 'z' {
			letters++
		}
	}
	if han && letters >= 2 && !strings.Contains(keyword, "ktv") && !strings.Contains(keyword, "spa") {
		return keyword
	}
	return ""
}

func placeAllowed(p Place, opts Options) bool {
	if brand := searchBrand(opts); brand != "" && !strings.Contains(normalizedName(p.Name), brand) {
		return false
	}
	if wanted, excluded := excludedCategories(opts.Keyword); wanted != nil {
		text := strings.ToLower(strings.Join([]string{p.Name, p.Category, p.CategoryGroup}, "|"))
		if !slices.ContainsFunc(wanted, func(word string) bool { return strings.Contains(text, word) }) ||
			blockedCategory(p, excluded) {
			return false
		}
	}
	if opts.excluded != nil && opts.excluded[placeKey(p)] {
		return false
	}
	if opts.MinRating > 0 && (p.Rating <= 0 || !meetsMinimum(p.Rating, opts.MinRating, opts.MinRatingExclusive)) {
		return false
	}
	if opts.MinCost <= 0 && opts.MaxCost <= 0 {
		return true
	}
	if p.Cost <= 0 {
		return false
	}
	return (opts.MinCost <= 0 || meetsMinimum(p.Cost, opts.MinCost, opts.MinCostExclusive)) &&
		(opts.MaxCost <= 0 || meetsMaximum(p.Cost, opts.MaxCost, opts.MaxCostExclusive))
}

func meetsMinimum(value, limit float64, exclusive bool) bool {
	return value > limit || !exclusive && value == limit
}

func meetsMaximum(value, limit float64, exclusive bool) bool {
	return value < limit || !exclusive && value == limit
}

func mergeVenues(current, incoming []Place, opts Options, limit int) ([]Place, int) {
	out := slices.Clone(current)
	seen := make(map[string]bool, len(out)+len(incoming))
	for _, venue := range out {
		seen[placeKey(venue)] = true
	}
	added := 0
	for _, venue := range incoming {
		if len(out) >= limit {
			break
		}
		key := placeKey(venue)
		if seen[key] || !placeAllowed(venue, opts) {
			continue
		}
		seen[key] = true
		out = append(out, venue)
		added++
	}
	return out, added
}

func candidatePoolLimit(count int) int {
	extra := min(5, max(2, (count+1)/2))
	return min(25, count+extra)
}

func regionalPool(regions [][]Place, opts Options) []Place {
	queues := slices.Clone(regions)
	seen := make(map[string]bool)
	limit := candidatePoolLimit(opts.Count)
	pool := make([]Place, 0, limit)
	for len(pool) < limit {
		var round []Place
		for index, queue := range queues {
			for len(queue) > 0 {
				venue := queue[0]
				queue = queue[1:]
				key := placeKey(venue)
				if seen[key] || !placeAllowed(venue, opts) {
					continue
				}
				seen[key] = true
				round = append(round, venue)
				break
			}
			queues[index] = queue
		}
		if len(round) == 0 {
			break
		}
		if len(pool) == 0 {
			limit = max(limit, len(round))
		}
		if remaining := limit - len(pool); len(round) > remaining {
			slices.SortFunc(round, func(left, right Place) int {
				if result := cmp.Compare(right.Rating, left.Rating); result != 0 {
					return result
				}
				return cmp.Compare(placeKey(left), placeKey(right))
			})
			round = round[:remaining]
		}
		pool = append(pool, round...)
	}
	return pool
}

func validSort(strategy string) bool {
	return slices.Contains([]string{"balanced", "mean", "variance", "rating"}, strategy)
}

func validateOptions(opts *Options, e Event) error {
	if opts.Count == 0 {
		opts.Count = defaultCandidateCount
	}
	if opts.Sort == "" {
		opts.Sort = defaultSort
	}
	if opts.Count < 1 || opts.Count > 20 || opts.MinRating < 0 || opts.MinRating > 5 ||
		opts.MinRatingExclusive && opts.MinRating <= 0 || opts.MinRatingExclusive && opts.MinRating >= 5 ||
		opts.MinCost < 0 || opts.MaxCost < 0 || opts.MinCost > 100000 || opts.MaxCost > 100000 ||
		opts.MinCostExclusive && opts.MinCost <= 0 || opts.MaxCostExclusive && opts.MaxCost <= 0 ||
		opts.MaxCost > 0 && opts.MinCost > opts.MaxCost ||
		opts.MinCost > 0 && opts.MinCost == opts.MaxCost && (opts.MinCostExclusive || opts.MaxCostExclusive) ||
		!validSort(opts.Sort) {
		return bad("请检查候选数、评分、人均预算或排序方式")
	}
	if opts.Departure != "" {
		if _, err := time.Parse("15:04", opts.Departure); err != nil {
			return bad("请检查出发时间")
		}
	}
	if len(e.Guests) == 0 {
		return bad("请先添加参与人")
	}
	for i, g := range e.Guests {
		if err := e.Guests[i].Place.validate(); err != nil {
			return bad(g.Name + " 尚未选择本次出发位置")
		}
	}
	return nil
}

type routeCorridor struct {
	mode, path string
	stops      []transitStop
}

func modeConstraint(mode string) int {
	switch mode {
	case "walking":
		return 0
	case "transit":
		return 1
	case "bicycling":
		return 2
	case "auto":
		return 3
	default:
		return 4
	}
}

func addAnchor(points []string, point string) []string {
	x, y, ok := coordinates(point)
	if !ok {
		return points
	}
	for _, existing := range points {
		ex, ey, _ := coordinates(existing)
		if distance(x, y, ex, ey) < minAnchorSpacing {
			return points
		}
	}
	return append(points, fmt.Sprintf("%.6f,%.6f", x, y))
}

func samplePath(path string, fractions ...float64) []string {
	type pathPoint struct {
		x, y, distance float64
	}
	var points []pathPoint
	for _, raw := range strings.Split(path, ";") {
		x, y, ok := coordinates(strings.TrimSpace(raw))
		if !ok {
			continue
		}
		point := pathPoint{x: x, y: y}
		if len(points) > 0 {
			last := points[len(points)-1]
			point.distance = last.distance + distance(last.x, last.y, x, y)
		}
		points = append(points, point)
	}
	if len(points) < 2 || points[len(points)-1].distance <= 0 {
		return nil
	}
	total := points[len(points)-1].distance
	var out []string
	for _, fraction := range fractions {
		target := min(1, max(0, fraction)) * total
		index := 1
		for index < len(points)-1 && points[index].distance < target {
			index++
		}
		start, end := points[index-1], points[index]
		span := end.distance - start.distance
		ratio := 0.0
		if span > 0 {
			ratio = (target - start.distance) / span
		}
		x := start.x + (end.x-start.x)*ratio
		y := start.y + (end.y-start.y)*ratio
		out = append(out, fmt.Sprintf("%.6f,%.6f", x, y))
	}
	return out
}

func appendCorridorSamples(chosen []string, corridors []routeCorridor, fractions []float64) []string {
	for _, fraction := range fractions {
		for _, corridor := range corridors {
			if len(chosen)-1 >= maxExtraAnchors {
				return chosen
			}
			for _, point := range samplePath(corridor.path, fraction) {
				chosen = addAnchor(chosen, point)
			}
		}
	}
	return chosen
}

func middlePoint(path string) string {
	if path == "" {
		return ""
	}
	if points := samplePath(path, 0.5); len(points) == 1 {
		return points[0]
	}
	return halfPath(path)
}

func locationDistance(left, right string) float64 {
	ax, ay, ok := coordinates(left)
	if !ok {
		return -1
	}
	bx, by, ok := coordinates(right)
	if !ok {
		return -1
	}
	return distance(ax, ay, bx, by)
}

func railTransitLine(lineType, name string) bool {
	text := strings.TrimSpace(lineType)
	if text == "" {
		text = name
	}
	for _, word := range []string{"地铁", "轨道", "轻轨", "磁浮"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

func rankedTransitStops(stops []transitStop, reference string) []transitStop {
	type scoredStop struct {
		stop  transitStop
		score float64
	}
	seen := map[string]bool{}
	var ranked []scoredStop
	for _, stop := range stops {
		key := stop.Name + "@" + stop.Location
		if seen[key] {
			continue
		}
		seen[key] = true
		meters := locationDistance(stop.Location, reference)
		if meters < 0 {
			continue
		}
		score := meters
		if stop.Rail {
			score *= 0.6
		}
		ranked = append(ranked, scoredStop{stop: stop, score: score})
	}
	slices.SortStableFunc(ranked, func(a, b scoredStop) int {
		if result := cmp.Compare(a.score, b.score); result != 0 {
			return result
		}
		if a.stop.Rail != b.stop.Rail {
			if a.stop.Rail {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.stop.Name, b.stop.Name)
	})
	out := make([]transitStop, len(ranked))
	for i, item := range ranked {
		out[i] = item.stop
	}
	return out
}

func appendTransitStopAnchors(chosen []string, corridors []routeCorridor, reference string) []string {
	for _, corridor := range corridors {
		if corridor.mode != "transit" || len(corridor.stops) == 0 {
			continue
		}
		if len(chosen)-1 >= maxExtraAnchors {
			break
		}
		if stops := rankedTransitStops(corridor.stops, reference); len(stops) > 0 {
			chosen = addAnchor(chosen, stops[0].Location)
		}
	}
	return chosen
}

type transitStationChoice struct {
	stop               transitStop
	secondsA, secondsB int
	score              float64
}

func transitCandidates(directions [][]transitStop) []transitStop {
	var candidates []transitStop
	for len(candidates) < maxTransitStations {
		before := len(candidates)
		for index, stops := range directions {
			for len(stops) > 0 && len(candidates) < maxTransitStations {
				stop := stops[0]
				stops = stops[1:]
				if slices.ContainsFunc(candidates, func(other transitStop) bool {
					if stop.Location == other.Location || stop.ID != "" && stop.ID == other.ID {
						return true
					}
					return stop.Name != "" && stop.Name == other.Name && stop.Rail == other.Rail && locationDistance(stop.Location, other.Location) < 100
				}) {
					continue
				}
				candidates = append(candidates, stop)
				break
			}
			directions[index] = stops
		}
		if len(candidates) == before {
			break
		}
	}
	return candidates
}

func (m *mapClient) balancedTransitStops(ctx context.Context, first, second routeOrigin, candidates []transitStop, departure string) []string {
	city := first.City
	if city == "" {
		city = second.City
	}
	var choices []transitStationChoice
	for _, stop := range candidates {
		if ctx.Err() != nil {
			break
		}
		to := Place{ID: stop.ID, Name: stop.Name, Location: stop.Location, City: city}
		if cityKey(first.City) != cityKey(second.City) {
			area, err := m.reversePlace(ctx, stop.Location)
			if err != nil || !adcode.MatchString(area.City) {
				continue
			}
			to.City, to.CityCode = area.City, area.CityCode
		}
		fromA := m.route(ctx, first, to, "transit", departure)
		fromB := m.route(ctx, second, to, "transit", departure)
		if fromA.Error != "" || fromB.Error != "" {
			continue
		}
		mean := float64(fromA.Seconds+fromB.Seconds) / 2
		score := mean + math.Abs(float64(fromA.Seconds-fromB.Seconds))
		choices = append(choices, transitStationChoice{
			stop: stop, secondsA: fromA.Seconds, secondsB: fromB.Seconds, score: score,
		})
	}
	if len(choices) == 0 {
		return nil
	}
	slices.SortStableFunc(choices, func(left, right transitStationChoice) int {
		if result := cmp.Compare(left.score, right.score); result != 0 {
			return result
		}
		if result := cmp.Compare(max(left.secondsA, left.secondsB), max(right.secondsA, right.secondsB)); result != 0 {
			return result
		}
		if left.stop.Rail != right.stop.Rail {
			if left.stop.Rail {
				return -1
			}
			return 1
		}
		return cmp.Compare(left.stop.Name, right.stop.Name)
	})
	out := []string{choices[0].stop.Location}
	if len(choices) > 1 {
		out = append(out, choices[1].stop.Location)
	}
	return out
}

func (m *mapClient) transitAreas(ctx context.Context, first, second routeOrigin, center, departure string) (string, []string) {
	var directions [][]transitStop
	var corridors []routeCorridor
	var middles []string
	for _, pair := range [][2]routeOrigin{{first, second}, {second, first}} {
		route := m.route(ctx, pair[0], pair[1].Place, "transit", departure)
		if route.Error != "" {
			continue
		}
		reference := middlePoint(route.Path)
		if reference == "" {
			reference = center
		} else {
			middles = append(middles, reference)
			corridors = append(corridors, routeCorridor{mode: "transit", path: route.Path})
		}
		directions = append(directions, rankedTransitStops(route.stops, reference))
	}
	stations := m.balancedTransitStops(ctx, first, second, transitCandidates(directions), departure)
	var chosen []string
	for _, point := range append(stations, middles...) {
		chosen = addAnchor(chosen, point)
	}
	if len(chosen) == 0 {
		return "", nil
	}
	chosen = appendCorridorSamples(chosen, corridors, []float64{0.25, 0.75})
	return chosen[0], extraAnchors(chosen)
}

func pathLength(path string) float64 {
	var total, lastX, lastY float64
	have := false
	for _, raw := range strings.Split(path, ";") {
		x, y, ok := coordinates(strings.TrimSpace(raw))
		if !ok {
			continue
		}
		if have {
			total += distance(lastX, lastY, x, y)
		}
		lastX, lastY, have = x, y, true
	}
	return total
}

func isHighwayRoad(road, instruction string) bool {
	if strings.Contains(road, "辅路") {
		return false
	}
	text := road + " " + instruction
	for _, word := range []string{"高速", "高架", "快速路", "立交", "匝道", "隧道", "大桥", "收费站"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

func legIsHighway(legs []routeLeg, index int) bool {
	leg := legs[index]
	if isHighwayRoad(leg.road, leg.instruction) {
		return true
	}
	if strings.TrimSpace(leg.road) != "" || strings.Contains(leg.instruction, "路") {
		return false
	}
	for _, offset := range []int{-1, 1} {
		neighbor := index + offset
		if neighbor >= 0 && neighbor < len(legs) && isHighwayRoad(legs[neighbor].road, legs[neighbor].instruction) {
			return true
		}
	}
	return false
}

func drivingAnchor(route Route, middle string) (string, bool) {
	if len(route.legs) == 0 || middle == "" {
		return middle, false
	}
	lengths := make([]float64, len(route.legs))
	total := 0.0
	for i, leg := range route.legs {
		lengths[i] = pathLength(leg.path)
		total += lengths[i]
	}
	if total <= 0 {
		return middle, false
	}
	target := total / 2
	cumulative := 0.0
	halfIndex := -1
	for i, length := range lengths {
		if length <= 0 {
			continue
		}
		if target <= cumulative+length {
			halfIndex = i
			break
		}
		cumulative += length
	}
	if halfIndex < 0 || !legIsHighway(route.legs, halfIndex) {
		return middle, false
	}
	bestIndex, bestGap, bestStart := -1, 0.0, 0.0
	start := 0.0
	for i, leg := range route.legs {
		length := lengths[i]
		if length > 0 && strings.TrimSpace(leg.road) != "" && !legIsHighway(route.legs, i) {
			end := start + length
			gap := 0.0
			switch {
			case target < start:
				gap = start - target
			case target > end:
				gap = target - end
			}
			if bestIndex < 0 || gap < bestGap {
				bestIndex, bestGap, bestStart = i, gap, start
			}
		}
		start += length
	}
	if bestIndex < 0 {
		return middle, false
	}
	local := min(1, max(0, (target-bestStart)/lengths[bestIndex]))
	if points := samplePath(route.legs[bestIndex].path, local); len(points) == 1 {
		return points[0], true
	}
	return middle, false
}

func extraAnchors(chosen []string) []string {
	if len(chosen) <= 1 {
		return nil
	}
	return slices.Clone(chosen[1:])
}

type searchRegion struct {
	center  string
	radius  int
	anchors []string
	hubs    []Candidate
}

func (m *mapClient) searchAreas(ctx context.Context, e Event, opts Options) (string, int, []string, error) {
	opts.Departure = e.routeDeparture(opts.Departure)
	region, err := m.searchRegion(ctx, e, opts)
	return region.center, region.radius, region.anchors, err
}

func (m *mapClient) searchRegion(ctx context.Context, e Event, opts Options) (searchRegion, error) {
	var lng, lat float64
	for _, g := range e.Guests {
		x, y, _ := coordinates(g.Place.Location)
		lng += x
		lat += y
	}
	count := float64(len(e.Guests))
	lng /= count
	lat /= count
	center := fmt.Sprintf("%.6f,%.6f", lng, lat)
	var radius float64
	for _, g := range e.Guests {
		x, y, _ := coordinates(g.Place.Location)
		radius = max(radius, distance(x, y, lng, lat))
	}
	meters := int(min(25000, max(2500, radius*.75)))
	region := searchRegion{center: center, radius: meters}
	if !opts.Traffic || count == 1 {
		return region, nil
	}
	if hubs, crossCity := m.intercityAreas(ctx, e, center, opts.Departure); crossCity {
		if ctx.Err() != nil {
			return searchRegion{}, bad("路线计算超时，请减少候选数重试")
		}
		// 没有可核验的枢纽时保留地理中心，避免从两端的市内接驳折线取样。
		if len(hubs) > 0 {
			region.center, region.radius, region.hubs = hubs[0].Place.Location, 2500, hubs
			for _, hub := range hubs[1:] {
				region.anchors = append(region.anchors, hub.Place.Location)
			}
		}
		return region, nil
	}
	a, b := e.Guests[0].origin(), e.Guests[1].origin()
	if count == 2 {
		if a.Mode == "transit" && b.Mode == "transit" {
			if primary, anchors := m.transitAreas(ctx, a, b, center, opts.Departure); primary != "" {
				return searchRegion{center: primary, radius: meters, anchors: anchors}, nil
			}
		} else if a.Mode == b.Mode {
			route := m.route(ctx, a, b.Place, a.Mode, opts.Departure)
			if middle := middlePoint(route.Path); middle != "" {
				corridor := routeCorridor{mode: a.Mode, path: route.Path, stops: route.stops}
				primary := middle
				if a.Mode == "driving" {
					if anchor, adjusted := drivingAnchor(route, middle); anchor != "" && adjusted {
						chosen := addAnchor(nil, anchor)
						chosen = addAnchor(chosen, middle)
						chosen = appendCorridorSamples(chosen, []routeCorridor{corridor}, []float64{0.25, 0.75})
						return searchRegion{center: anchor, radius: meters, anchors: extraAnchors(chosen)}, nil
					}
				}
				chosen := addAnchor(nil, primary)
				chosen = appendCorridorSamples(chosen, []routeCorridor{corridor}, []float64{0.25, 0.75})
				return searchRegion{center: primary, radius: meters, anchors: extraAnchors(chosen)}, nil
			}
		} else {
			var corridors []routeCorridor
			for i, guest := range e.Guests {
				other := e.Guests[1-i].Place
				if route := m.route(ctx, guest.origin(), other, guest.Place.Mode, opts.Departure); route.Path != "" {
					corridors = append(corridors, routeCorridor{mode: guest.Place.Mode, path: route.Path, stops: route.stops})
				}
			}
			if len(corridors) > 0 {
				slices.SortStableFunc(corridors, func(left, right routeCorridor) int {
					return cmp.Compare(modeConstraint(left.mode), modeConstraint(right.mode))
				})
				chosen := addAnchor(nil, center)
				chosen = appendCorridorSamples(chosen, corridors, []float64{0.5, 0.25, 0.75})
				chosen = appendTransitStopAnchors(chosen, corridors, center)
				return searchRegion{center: center, radius: meters, anchors: extraAnchors(chosen)}, nil
			}
		}
	}

	var weightedX, weightedY, total float64
	var corridors []routeCorridor
	to := Place{Location: center, City: a.City}
	if multipleCities(e.Guests) && slices.ContainsFunc(e.Guests, func(g Guest) bool { return canTakeIntercity(g.Place) }) {
		if area, err := m.reversePlace(ctx, center); err == nil && adcode.MatchString(area.City) {
			to.City, to.CityCode = area.City, area.CityCode
		}
	}
	for _, g := range e.Guests {
		route := m.route(ctx, g.origin(), to, g.Place.Mode, opts.Departure)
		if route.Error != "" {
			continue
		}
		if route.Path != "" {
			corridors = append(corridors, routeCorridor{mode: g.Place.Mode, path: route.Path, stops: route.stops})
		}
		x, y, _ := coordinates(g.Place.Location)
		weight := float64(max(60, route.Seconds))
		weightedX += weight * x
		weightedY += weight * y
		total += weight
	}
	primary := center
	if total > 0 {
		primary = fmt.Sprintf("%.6f,%.6f", weightedX/total, weightedY/total)
	}
	slices.SortStableFunc(corridors, func(left, right routeCorridor) int {
		return cmp.Compare(modeConstraint(left.mode), modeConstraint(right.mode))
	})
	chosen := addAnchor(nil, primary)
	chosen = addAnchor(chosen, center)
	chosen = appendCorridorSamples(chosen, corridors, []float64{0.65, 0.8, 0.5})
	chosen = appendTransitStopAnchors(chosen, corridors, center)
	return searchRegion{center: primary, radius: meters, anchors: extraAnchors(chosen)}, nil
}

func (m *mapClient) midpoint(ctx context.Context, e Event, opts Options) (string, int, error) {
	center, radius, _, err := m.searchAreas(ctx, e, opts)
	return center, radius, err
}

func (m *mapClient) nearbyFiltered(ctx context.Context, keyword, center string, radius int, opts Options, count int) ([]Place, bool, error) {
	var picked []Place
	seen := map[string]bool{}
	found := false
	for {
		venues, err := m.placesPages(ctx, keyword, center, radius, 3)
		if err != nil {
			if len(picked) > 0 {
				return picked, found, nil
			}
			return nil, found, err
		}
		for _, p := range venues {
			key := p.ID
			if key == "" {
				key = p.Name + "@" + p.Location
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			found = true
			if !placeAllowed(p, opts) {
				continue
			}
			picked = append(picked, p)
			if len(picked) >= count {
				return picked, found, nil
			}
		}
		if radius >= maxSearchRadius {
			return picked, found, nil
		}
		radius = min(maxSearchRadius, radius*2)
	}
}

// “云南菜或者江西菜”这类二选一关键词拆成多个品类词，逐个搜索再合并，不改变“点名地点”的回答意图。
func splitChoiceKeywords(keyword string) []string {
	parts := strings.Split(strings.NewReplacer("或者", "或", "还是", "或", "、", "或").Replace(keyword), "或")
	if len(parts) < 2 || len(parts) > 5 {
		return nil
	}
	for i, part := range parts {
		if parts[i] = strings.TrimSpace(part); len([]rune(parts[i])) < 2 {
			return nil
		}
	}
	return parts
}

// 点名的多个地点各搜一次，再轮流取候选，让每个关键词都有机会进入前排。
func (m *mapClient) namedVenues(ctx context.Context, center string, radius int, opts Options) ([]Place, bool) {
	var queues [][]Place
	found := false
	for _, keyword := range opts.Keywords {
		scoped := opts
		scoped.Keyword, scoped.Brand = keyword, ""
		venues, hit, err := m.nearbyFiltered(ctx, keyword, center, radius, scoped, candidatePoolLimit(opts.Count))
		if err != nil {
			log.Printf("named search keyword=%q failed: %v", keyword, err)
			continue
		}
		found = found || hit
		queues = append(queues, venues)
	}
	return regionalPool(queues, opts), found
}

// 每个点名关键词至少保留一个名称匹配的候选在前排，其余保持排序结果。
func keepNamedFirst(candidates []Candidate, keywords []string) []Candidate {
	var named, rest []Candidate
	taken := map[string]bool{}
	for _, keyword := range keywords {
		name := normalizedName(keyword)
		if name == "" {
			continue
		}
		for _, candidate := range candidates {
			key := placeKey(candidate.Place)
			if !taken[key] && strings.Contains(normalizedName(candidate.Place.Name), name) {
				taken[key] = true
				named = append(named, candidate)
				break
			}
		}
	}
	for _, candidate := range candidates {
		if !taken[placeKey(candidate.Place)] {
			rest = append(rest, candidate)
		}
	}
	return append(named, rest...)
}

func (m *mapClient) nearby(ctx context.Context, keyword, center string, radius int, minRating float64, count int) ([]Place, bool, error) {
	return m.nearbyFiltered(ctx, keyword, center, radius, Options{Keyword: keyword, MinRating: minRating}, count)
}

func (a *app) plan(ctx context.Context, u actor, e Event, opts Options) (*Result, error) {
	// 手动搜索独立建方案，只有从对话发起的搜索才继承讨论。
	e.Chats = nil
	return a.planWithQuestion(ctx, u, e, opts, nil)
}

func (a *app) planWithQuestion(ctx context.Context, u actor, e Event, opts Options, first *ChatLog) (*Result, error) {
	if err := validateOptions(&opts, e); err != nil {
		return nil, err
	}
	if err := a.limit(fmt.Sprintf("plan:%d", u.ID), 60, 12); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 210*time.Second)
	defer cancel()
	result := &Result{Options: opts}
	departure := e.routeDeparture(opts.Departure)
	if opts.Reuse && !e.Stale && e.Result != nil && sameReuseOptions(opts, e.Result.Options) &&
		len(e.Result.Candidates) > 0 && (e.ActivePlan > 0 || len(e.Result.Candidates) >= opts.Count) {
		result.planID = e.ActivePlan
		result.Center = e.Result.Center
		result.Venues = slices.Clone(e.Result.Venues)
		result.Candidates = slices.Clone(e.Result.Candidates)
		// 复用旧方案时补算之前缺失的路线，避免一次限流失败后一直显示“不可用”。
		var retries errgroup.Group
		retries.SetLimit(6)
		for i := range result.Candidates {
			candidate := &result.Candidates[i]
			candidate.Routes = slices.Clone(candidate.Routes)
			for j := range candidate.Routes {
				route := &candidate.Routes[j]
				if route.Error == "" {
					continue
				}
				index := slices.IndexFunc(e.Guests, func(g Guest) bool { return g.ID == route.User })
				if index < 0 {
					continue
				}
				guest := e.Guests[index]
				retries.Go(func() error {
					next := a.maps.route(ctx, guest.origin(), candidate.Place, guest.Place.Mode, departure)
					next.User = guest.ID
					*route = next
					return nil
				})
			}
		}
		if err := retries.Wait(); err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, bad("路线计算超时，请减少候选数重试")
		}
		repaired := false
		for i := range result.Candidates {
			candidate := &result.Candidates[i]
			candidate.measure()
			if candidate.Missing < e.Result.Candidates[i].Missing {
				repaired = true
			}
		}
		result.sortBy(opts.Sort)
		if err := a.saveReusedPlan(e, u.ID, result, repaired); err != nil {
			return nil, err
		}
		return result, nil
	}
	var region searchRegion
	e.Guests = a.maps.prepareOrigins(ctx, e.Guests)
	if opts.Reuse && !e.Stale && e.Result != nil && searchBrand(opts) == "" &&
		(!opts.Traffic || opts.Departure == e.Result.Options.Departure) &&
		opts.Keyword == e.Result.Options.Keyword && opts.MinRating == e.Result.Options.MinRating &&
		opts.MinRatingExclusive == e.Result.Options.MinRatingExclusive &&
		opts.MinCost == e.Result.Options.MinCost && opts.MaxCost == e.Result.Options.MaxCost &&
		opts.MinCostExclusive == e.Result.Options.MinCostExclusive &&
		opts.MaxCostExclusive == e.Result.Options.MaxCostExclusive &&
		opts.Traffic == e.Result.Options.Traffic && len(e.Result.Venues) >= opts.Count {
		result.Center = e.Result.Center
		result.Venues = slices.Clone(e.Result.Venues[:opts.Count])
	} else {
		var err error
		region, err = a.maps.searchRegion(ctx, e, Options{Traffic: opts.Traffic, Departure: departure})
		if err != nil {
			return nil, err
		}
		center, radius, anchors := region.center, region.radius, region.anchors
		result.Center = center
		var venues []Place
		var found bool
		if len(opts.Keywords) > 0 {
			venues, found = a.maps.namedVenues(ctx, center, radius, opts)
		} else if choices := splitChoiceKeywords(opts.Keyword); len(choices) > 1 {
			scoped := opts
			scoped.Keywords = choices
			venues, found = a.maps.namedVenues(ctx, center, radius, scoped)
		} else {
			venues, found, err = a.maps.nearbyFiltered(ctx, opts.Keyword, center, radius, opts, opts.Count)
			if err != nil {
				return nil, err
			}
		}
		result.Venues = venues
		log.Printf("plan event=%d keyword=%q requested=%d primary=%d anchors=%d", e.ID, opts.Keyword, opts.Count, len(result.Venues), len(anchors))
		areaKeyword := opts.Keyword
		if len(result.Venues) > 0 && len(result.Venues) < opts.Count && searchBrand(opts) == "" && len(opts.Keywords) == 0 {
			for _, keyword := range relatedKeywords(result.Venues, opts.Keyword) {
				if len(result.Venues) >= opts.Count {
					break
				}
				related, _, err := a.maps.nearbyFiltered(ctx, keyword, center, radius, opts, min(25, opts.Count+len(result.Venues)))
				if err != nil {
					log.Printf("plan expansion event=%d keyword=%q failed: %v", e.ID, keyword, err)
					continue
				}
				areaKeyword = keyword
				var added int
				result.Venues, added = mergeVenues(result.Venues, related, opts, opts.Count)
				log.Printf("plan expansion event=%d keyword=%q via=%q added=%d total=%d", e.ID, opts.Keyword, keyword, added, len(result.Venues))
			}
		}
		if opts.Traffic && len(anchors) > 0 && len(opts.Keywords) == 0 {
			regions := [][]Place{result.Venues}
			searchKeyword := areaKeyword
			pages := 1
			if wanted, _ := excludedCategories(opts.Keyword); wanted != nil {
				searchKeyword = "洗浴"
				pages = 3
			}
			for _, anchor := range anchors {
				venues, err := a.maps.placesPages(ctx, searchKeyword, anchor, anchorSearchRadius, pages)
				if err != nil {
					log.Printf("plan anchor search event=%d keyword=%q failed: %v", e.ID, searchKeyword, err)
					continue
				}
				if len(venues) > 0 {
					found = true
					regions = append(regions, venues)
				}
			}
			result.Venues = regionalPool(regions, opts)
			log.Printf("plan regional search event=%d regions=%d pool=%d", e.ID, len(regions), len(result.Venues))
		}
		if len(result.Venues) == 0 {
			if len(opts.Keywords) > 0 {
				return nil, bad("50 公里内没有找到点名的地点，试试其他店名")
			}
			if len(opts.excluded) > 0 {
				return nil, bad("没有找到符合条件的新地点，试试放宽筛选或换个关键词")
			}
			if !found {
				return nil, bad(fmt.Sprintf("50 公里内没有找到「%s」，试试其他关键词", opts.Keyword))
			}
			if searchBrand(opts) != "" && opts.MinRating == 0 && opts.MinCost == 0 && opts.MaxCost == 0 {
				return nil, bad(fmt.Sprintf("50 公里内没有找到名称匹配「%s」的地点，试试其他关键词", opts.Keyword))
			}
			if opts.MinCost > 0 || opts.MaxCost > 0 {
				return nil, bad("50 公里内没有符合预算和评分条件的地点，试试调整人均预算或评分要求")
			}
			return nil, bad("50 公里内没有符合条件的地点，试试其他关键词或降低评分要求")
		}
	}
	if len(result.Venues) == 0 {
		return nil, bad("附近没有符合条件的地点，试试其他关键词或降低评分要求")
	}
	var jobs errgroup.Group
	jobs.SetLimit(6)
	result.Candidates = make([]Candidate, len(result.Venues))
	for i, p := range result.Venues {
		c := &result.Candidates[i]
		c.Place = p
		c.Routes = make([]Route, len(e.Guests))
		hub := region.nearestHub(p)
		for j, g := range e.Guests {
			if ctx.Err() != nil {
				return nil, bad("路线计算超时，请减少候选数重试")
			}
			jobs.Go(func() error {
				r := a.maps.venueRoute(ctx, g.origin(), p, departure, hub, j)
				r.User = g.ID
				c.Routes[j] = r
				return nil
			})
		}
	}
	if err := jobs.Wait(); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, bad("路线计算超时，请减少候选数重试")
	}
	for i := range result.Candidates {
		result.Candidates[i].measure()
	}
	orderCandidates(result.Candidates, result.Options.Sort)
	result.Candidates = keepNamedFirst(result.Candidates, opts.Keywords)
	if len(result.Candidates) > opts.Count {
		result.Candidates = result.Candidates[:opts.Count]
	}
	result.Venues = make([]Place, len(result.Candidates))
	for i := range result.Candidates {
		result.Venues[i] = result.Candidates[i].Place
	}
	if err := a.saveNewPlan(e, u.ID, result, first); err != nil {
		return nil, err
	}
	return result, nil
}
func (a *app) search(r *http.Request, u actor) (any, error) {
	var opts Options
	if err := decode(r, &opts); err != nil {
		return nil, err
	}
	e, err := a.loadEvent(integer(r.PathValue("id")), u)
	if err != nil {
		return nil, err
	}
	if _, err := a.plan(r.Context(), u, e, opts); err != nil {
		return nil, err
	}
	return a.loadEvent(e.ID, u)
}
