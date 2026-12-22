package app

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// Place.City 保存六位区县 adcode。同一直辖市的市辖区和县可能分属不同的前四位。
func cityKey(code string) string {
	if !adcode.MatchString(code) {
		return code
	}
	switch code[:2] {
	case "11", "12", "31", "50", "81", "82":
		return code[:2]
	}
	if code[2:4] == "90" { // 省直辖县级行政区划
		return code
	}
	return code[:4]
}

func multipleCities(guests []Guest) bool {
	var first string
	for _, guest := range guests {
		if guest.Place.Location == "" || guest.Place.City == "" {
			continue
		}
		city := cityKey(guest.Place.City)
		if first != "" && city != first {
			return true
		}
		first = city
	}
	return false
}

// 老地点只存区县编码。跨城时按出发城市补一次区号，不修改已保存的位置。
func (m *mapClient) prepareOrigins(ctx context.Context, guests []Guest) []Guest {
	if !multipleCities(guests) {
		return guests
	}
	origins := slices.Clone(guests)
	codes := make(map[string]string)
	for _, g := range origins {
		if g.Place.CityCode != "" {
			codes[cityKey(g.Place.City)] = g.Place.CityCode
		}
	}
	for i := range origins {
		p := &origins[i].Place
		if !canTakeIntercity(*p) || p.CityCode != "" {
			continue
		}
		city := cityKey(p.City)
		if _, known := codes[city]; !known {
			place, err := m.reversePlace(ctx, p.Location)
			codes[city] = ""
			if err == nil && cityKey(place.City) == city && citycode.MatchString(place.CityCode) {
				codes[city] = place.CityCode
			}
		}
		p.CityCode = codes[city]
	}
	return origins
}

func (e Event) routeDeparture(hour string) string {
	if date, _, ok := strings.Cut(e.Starts, "T"); ok && multipleCities(e.Guests) {
		return date + "T" + cmp.Or(hour, "12:00")
	}
	return hour
}

var intercityLabels = map[string]string{"highspeed": "高铁动车", "train": "普通火车", "flight": "飞机", "coach": "客车大巴"}
var transferLabels = map[string]string{"transit": "公交地铁", "taxi": "打车"}

// 活动中留空的项随个人设置变化，个人设置为空时使用系统默认值。
type IntercityPreferences struct {
	IntercityMode string `json:",omitempty" gorm:"size:16;not null;default:''"`
	TransferMode  string `json:",omitempty" gorm:"size:16;not null;default:''"`
}

func (p IntercityPreferences) withDefaults(defaults IntercityPreferences) IntercityPreferences {
	return IntercityPreferences{
		IntercityMode: cmp.Or(p.IntercityMode, defaults.IntercityMode, "highspeed"),
		TransferMode:  cmp.Or(p.TransferMode, defaults.TransferMode, "transit"),
	}
}

func (p IntercityPreferences) validate() error {
	if p.IntercityMode != "" && intercityLabels[p.IntercityMode] == "" || p.TransferMode != "" && transferLabels[p.TransferMode] == "" {
		return bad("请检查跨城交通工具和接驳方式")
	}
	return nil
}

type routeOrigin struct {
	Place
	IntercityPreferences
}

func (g Guest) origin() routeOrigin {
	return routeOrigin{g.Place, g.Intercity.withDefaults(g.defaults)}
}

var fastTrain = regexp.MustCompile(`^[GDCgdc][0-9]`)

func isCoach(typ string) bool {
	return strings.Contains(typ, "长途汽车") || strings.Contains(typ, "长途客车") || strings.Contains(typ, "大巴")
}

type intercityLeg struct {
	index                int
	mode, trip, polyline string
	departure, arrival   transitStop
	via                  []transitStop
}

func intercityStop(raw gjson.Result, fast bool) transitStop {
	// 高德的铁路起终站坐标用空格，经停站用逗号。
	location := strings.Join(strings.Fields(strings.ReplaceAll(raw.Get("location").String(), ",", " ")), ",")
	if x, y, ok := coordinates(location); ok {
		location = fmt.Sprintf("%.6f,%.6f", x, y)
	} else {
		location = ""
	}
	return transitStop{
		ID: poiText(raw, "id"), Name: poiText(raw, "name"), Location: location,
		City: raw.Get("adcode").String(), CityCode: poiText(raw, "citycode"), Rail: fast,
	}
}

func readIntercityLeg(segment gjson.Result) (intercityLeg, bool) {
	raw := segment.Get("railway")
	mode := "train"
	if !raw.IsObject() || raw.Raw == "{}" {
		raw = segment.Get("airplane")
		if !raw.IsObject() {
			raw = segment.Get("flight")
		}
		mode = "flight"
		if !raw.IsObject() {
			raw = segment.Get("bus.buslines.0")
			if !isCoach(poiText(raw, "type")) {
				return intercityLeg{}, false
			}
			mode = "coach"
		}
	}
	name, _, _ := strings.Cut(poiText(raw, "name"), "(")
	trip := cmp.Or(poiText(raw, "trip"), poiText(raw, "flight_no"), name)
	typ := poiText(raw, "type")
	seat := raw.Get("spaces.0.code").String()
	switch {
	case strings.Contains(typ, "轮船"), strings.Contains(typ, "客轮"):
		return intercityLeg{}, false
	case strings.Contains(typ, "飞机"), strings.Contains(typ, "航空"), strings.Contains(typ, "航班"), seat == "30", seat == "31":
		mode = "flight"
	case isCoach(typ), seat == "22", seat == "23":
		mode = "coach"
	case mode == "train" && (strings.Contains(typ, "高铁") || strings.Contains(typ, "动车") || fastTrain.MatchString(trip)):
		mode = "highspeed"
	}
	fast := mode == "highspeed"
	leg := intercityLeg{
		mode: mode, trip: trip, polyline: line(raw),
		departure: intercityStop(raw.Get("departure_stop"), fast),
		arrival:   intercityStop(raw.Get("arrival_stop"), fast),
	}
	via := raw.Get("via_stops")
	if !via.Exists() {
		via = raw.Get("via_stop")
	}
	for _, point := range via.Array() {
		if stop := intercityStop(point, fast); stop.Location != "" {
			leg.via = append(leg.via, stop)
		}
	}
	return leg, trip != "" || leg.departure.Name != "" || leg.arrival.Location != "" || len(leg.via) > 0
}

func (leg intercityLeg) label() string {
	label := strings.TrimSpace(intercityLabels[leg.mode] + " " + leg.trip)
	if leg.departure.Name != "" && leg.arrival.Name != "" {
		label += "（" + leg.departure.Name + "→" + leg.arrival.Name + "）"
	}
	return label
}

func (leg intercityLeg) path() string {
	if leg.polyline != "" && leg.polyline != "[]" {
		return leg.polyline
	}
	var points []string
	if leg.departure.Location != "" {
		points = append(points, leg.departure.Location)
	}
	for _, stop := range leg.via {
		points = append(points, stop.Location)
	}
	if leg.arrival.Location != "" {
		points = append(points, leg.arrival.Location)
	}
	return strings.Join(points, ";")
}

type transitOption struct {
	item                         gjson.Result
	legs                         []intercityLeg
	matchesMode, matchesTransfer bool
}

func (option transitOption) priority() int {
	score := 0
	if option.matchesMode {
		score += 2
	}
	if option.matchesTransfer {
		score++
	}
	return score
}

func hasTaxi(taxi gjson.Result) bool {
	return taxi.Get("drivetime").Int() > 0 || taxi.Get("distance").Int() > 0 || duration(taxi) > 0
}

// V5 未提供跨城工具和接驳方式的独立开关。在完整行程间择优，不拼接不同方案的分段和用时。
func transitOptions(raw gjson.Result, from routeOrigin, crossCity bool) []transitOption {
	var options []transitOption
	for _, item := range raw.Array() {
		if duration(item) <= 0 {
			continue
		}
		option := transitOption{item: item}
		if !crossCity {
			return []transitOption{option}
		}
		var taxi, bus bool
		for i, segment := range item.Get("segments").Array() {
			taxi = taxi || hasTaxi(segment.Get("taxi"))
			if leg, ok := readIntercityLeg(segment); ok {
				leg.index = i
				option.legs = append(option.legs, leg)
				option.matchesMode = option.matchesMode || leg.mode == cmp.Or(from.IntercityMode, "highspeed")
			} else if segment.Get("bus.buslines.0").Exists() {
				bus = true
			}
		}
		// 直接进出站、仅步行的行程无需额外接驳。
		option.matchesTransfer = !taxi
		if from.TransferMode == "taxi" {
			option.matchesTransfer = taxi || !bus
		}
		options = append(options, option)
	}
	slices.SortStableFunc(options, func(a, b transitOption) int {
		if result := cmp.Compare(b.priority(), a.priority()); result != 0 {
			return result
		}
		// 同等偏好下，少换乘、少步行等明确策略沿用高德排序。
		if from.Strategy != nil && *from.Strategy >= 1 && *from.Strategy <= 5 {
			return 0
		}
		return cmp.Compare(duration(a.item), duration(b.item))
	})
	return options
}

func (option transitOption) preferenceNote(from routeOrigin) string {
	if len(option.legs) == 0 {
		return ""
	}
	var missing []string
	if !option.matchesMode {
		missing = append(missing, intercityLabels[cmp.Or(from.IntercityMode, "highspeed")])
	}
	if !option.matchesTransfer {
		missing = append(missing, transferLabels[cmp.Or(from.TransferMode, "transit")]+"接驳")
	}
	if len(missing) == 0 {
		return ""
	}
	return "本路线未匹配" + strings.Join(missing, "、") + "偏好"
}

func canTakeIntercity(p Place) bool {
	return (p.Mode == "" || p.Mode == "transit" || p.Mode == "auto") && (p.Strategy == nil || *p.Strategy != 6)
}

// 每个出发城市只派一个代表发现线路。最远两城先双向查，再连接靠近全员中心的城市，
// 最多查六个方向。选站和最终到店算路仍然逐人进行。
func intercityPairs(guests []Guest, center string) [][2]routeOrigin {
	var cities []routeOrigin
	indices := make(map[string]int)
	for _, guest := range guests {
		p := guest.origin()
		key := cityKey(p.City)
		i, found := indices[key]
		if !found {
			indices[key] = len(cities)
			cities = append(cities, p)
		} else if canTakeIntercity(p.Place) && !canTakeIntercity(cities[i].Place) {
			cities[i] = p
		}
	}
	if len(cities) < 2 || !slices.ContainsFunc(cities, func(p routeOrigin) bool { return canTakeIntercity(p.Place) }) {
		return nil
	}
	slices.SortStableFunc(cities, func(a, b routeOrigin) int {
		return cmp.Compare(locationDistance(b.Location, center), locationDistance(a.Location, center))
	})
	var first, second routeOrigin
	var span float64
	for i, a := range cities {
		for _, b := range cities[i+1:] {
			if meters := locationDistance(a.Location, b.Location); meters > span {
				first, second, span = a, b, meters
			}
		}
	}
	var pairs [][2]routeOrigin
	connect := func(a, b routeOrigin) {
		if a.Location == b.Location {
			return
		}
		for _, pair := range [][2]routeOrigin{{a, b}, {b, a}} {
			if len(pairs) < 6 && canTakeIntercity(pair[0].Place) && !slices.Contains(pairs, pair) {
				pairs = append(pairs, pair)
			}
		}
	}
	connect(first, second)
	central := cities[len(cities)-1]
	for _, city := range cities {
		connect(city, central)
	}
	return pairs
}

// 线路途经站和换乘站优先，始发终到站留作直达车、航班或经停数据缺失时的备选。
type intercityHubs struct {
	directions       [][]transitStop
	terminals        []transitStop
	rail, air, coach bool
}

func (h *intercityHubs) addDirection(routes []transitOption, center string) {
	var preferred, other []transitStop
	for _, route := range routes {
		var stops []transitStop
		for i, leg := range route.legs {
			switch leg.mode {
			case "flight":
				h.air = true
			case "coach":
				h.coach = true
			default:
				h.rail = true
			}
			if i == 0 {
				h.terminals = append(h.terminals, leg.departure)
			} else {
				stops = append(stops, route.legs[i-1].arrival, leg.departure)
			}
			stops = append(stops, leg.via...)
			if i == len(route.legs)-1 {
				h.terminals = append(h.terminals, leg.arrival)
			}
		}
		if route.matchesMode {
			preferred = append(preferred, stops...)
		} else {
			other = append(other, stops...)
		}
	}
	ranked := append(rankedTransitStops(preferred, center), rankedTransitStops(other, center)...)
	if len(ranked) > 0 {
		h.directions = append(h.directions, ranked)
	}
}

func (m *mapClient) nearbyHubs(ctx context.Context, center string, air bool) []transitStop {
	keyword, category := "高铁站", "150200"
	if air {
		keyword, category = "机场", "150100"
	}
	res, err := m.get(ctx, "v5/place/around", url.Values{
		"keywords": {keyword}, "types": {category}, "location": {center},
		"radius": {"50000"}, "sortrule": {"weight"}, "page_size": {"25"},
	})
	if err != nil {
		return nil
	}
	var hubs []transitStop
	for _, poi := range res.Get("pois").Array() {
		// 同一大类还会返回货运站、检票口、候车室等子地点。
		code := poi.Get("typecode").String()
		if code != category && !(air && code == "150104") {
			continue
		}
		stop := intercityStop(poi, false)
		if stop.Location == "" || strings.Contains(stop.Name, "暂停营业") || strings.Contains(stop.Name, "建设中") {
			continue
		}
		hubs = append(hubs, stop)
		if len(hubs) == 2 {
			break
		}
	}
	return hubs
}

func (m *mapClient) intercityAreas(ctx context.Context, e Event, center, departure string) ([]Candidate, bool) {
	pairs := intercityPairs(e.Guests, center)
	if len(pairs) == 0 {
		return nil, false
	}
	var hubs intercityHubs
	var span float64
	for _, pair := range pairs {
		span = max(span, locationDistance(pair[0].Location, pair[1].Location))
		routes, err := m.transitRoutes(ctx, pair[0], pair[1].Place, departure)
		if err == nil {
			hubs.addDirection(routes, center)
		}
	}
	// 近距离跨界通勤仍可按普通公交沿线选点。距离只决定补搜哪些枢纽，不推算用时。
	if !hubs.rail && !hubs.air && !hubs.coach && span < 80000 {
		return nil, false
	}
	if len(hubs.directions) == 0 || len(pairs) > 2 {
		hubs.directions = append(hubs.directions, m.nearbyHubs(ctx, center, false))
	}
	if len(e.Guests) > 2 {
		// 多人可能直接在其中一位的城市集合，同城出发者同样按实际到站时间参与比较。
		hubs.directions = append(hubs.directions, rankedTransitStops(hubs.terminals, center))
	}
	if hubs.air || span >= 1200000 || slices.ContainsFunc(e.Guests, func(g Guest) bool { return canTakeIntercity(g.Place) && g.origin().IntercityMode == "flight" }) {
		hubs.directions = append(hubs.directions, m.nearbyHubs(ctx, center, true))
	}
	stops := transitCandidates(hubs.directions)
	if len(stops) == 0 {
		stops = transitCandidates([][]transitStop{rankedTransitStops(hubs.terminals, center)})
	}
	choices := m.measureHubs(ctx, e.Guests, stops, center, departure)
	log.Printf("plan intercity event=%d directions=%d rail=%t air=%t coach=%t shortlisted=%d reachable=%d", e.ID, len(pairs), hubs.rail, hubs.air, hubs.coach, len(stops), len(choices))
	choices = choices[:min(3, len(choices))]
	for _, choice := range choices {
		log.Printf("plan hub event=%d station=%q city=%s worst=%.1f mean=%.1f", e.ID, choice.Place.Name, cityKey(choice.Place.City), choice.Worst, choice.Mean)
	}
	return choices, true
}

func (m *mapClient) measureHubs(ctx context.Context, guests []Guest, stops []transitStop, center, departure string) []Candidate {
	// 直达高铁可能没有经停站。到初选站的行程里，还能发现中途高铁站和同城的其他到达站。
	requests := len(guests)
	for _, g := range guests {
		if g.Place.Mode == "auto" {
			requests += 3
		}
	}
	limit := min(maxTransitStations+3, max(2, 36/requests))
	var tried []string
	var choices []Candidate
	var extra []transitStop
	for len(tried) < limit && ctx.Err() == nil {
		if len(stops) == 0 {
			if len(extra) == 0 {
				break
			}
			stops, extra = rankedTransitStops(extra, center), nil
			continue
		}
		stop := stops[0]
		stops = stops[1:]
		next := addAnchor(tried, stop.Location)
		if len(next) == len(tried) {
			continue
		}
		tried = next
		to := Place{ID: stop.ID, Name: stop.Name, Location: stop.Location, City: stop.City, CityCode: stop.CityCode}
		if !adcode.MatchString(to.City) {
			// 经停站通常缺行政区。用站点本身的区划算路，不能借用第一位成员的城市。
			place, err := m.reversePlace(ctx, stop.Location)
			if err != nil || !adcode.MatchString(place.City) {
				continue
			}
			to.City, to.CityCode = place.City, place.CityCode
		}
		choice := Candidate{Place: to}
		for _, guest := range guests {
			route := m.route(ctx, guest.origin(), to, guest.Place.Mode, departure)
			if route.Error != "" {
				break
			}
			choice.Routes = append(choice.Routes, route)
			if meters := locationDistance(route.arrival.Location, to.Location); meters >= minAnchorSpacing && meters <= 40000 {
				extra = append(extra, route.arrival)
			}
			for _, via := range route.via {
				if via.Rail {
					extra = append(extra, via)
				}
			}
		}
		if len(choice.Routes) == len(guests) {
			choice.measure()
			choices = append(choices, choice)
		}
	}
	orderCandidates(choices, "balanced")
	if len(guests) == 2 {
		// 两人总体标准差的两倍即用时差，与市内公交选站的目标一致。
		slices.SortStableFunc(choices, func(a, b Candidate) int {
			return cmp.Compare(a.Mean+2*math.Sqrt(a.Variance), b.Mean+2*math.Sqrt(b.Variance))
		})
	}
	return choices
}

func (region searchRegion) nearestHub(venue Place) *Candidate {
	var nearest *Candidate
	limit := 10000.0
	for i := range region.hubs {
		hub := &region.hubs[i]
		if cityKey(hub.Place.City) != cityKey(venue.City) {
			continue
		}
		meters := locationDistance(hub.Place.Location, venue.Location)
		if meters >= 0 && meters <= limit {
			nearest, limit = hub, meters
		}
	}
	return nearest
}

func betterRoute(next, direct Route, mode string) bool {
	if direct.Error != "" {
		return true
	}
	if mode == "transit" && next.priority != direct.priority {
		return next.priority > direct.priority
	}
	return next.Seconds < direct.Seconds
}

// 把终点从车站移到附近店铺后，高德有时只返回慢车。用已算好的完整到站行程，
// 从同一站点按抵达时间补算末段，再与直接到店的方案比较。
func (m *mapClient) venueRoute(ctx context.Context, from routeOrigin, venue Place, departure string, hub *Candidate, guest int) Route {
	direct := m.route(ctx, from, venue, from.Mode, departure)
	if hub == nil || ctx.Err() != nil {
		return direct
	}
	via := hub.Routes[guest]
	if via.Intercity == "" || !betterRoute(via, direct, from.Mode) {
		return direct
	}
	station := hub.Place
	station.Strategy = from.Strategy
	meters := locationDistance(station.Location, venue.Location)
	mode := "transit"
	if from.TransferMode == "taxi" {
		mode = "driving"
	} else if meters <= 1200 {
		mode = "walking"
	}
	layout := "15:04"
	if strings.Contains(departure, "T") {
		layout = "2006-01-02T15:04"
	}
	start, _ := time.Parse(layout, cmp.Or(departure, "12:00"))
	arrival := start.Add(time.Duration(via.Seconds) * time.Second).Format(layout)
	last := m.route(ctx, routeOrigin{Place: station}, venue, mode, arrival)
	if last.Error != "" {
		return direct
	}
	via.Seconds += last.Seconds
	via.Meters += last.Meters
	if !betterRoute(via, direct, from.Mode) {
		return direct
	}
	label := last.Summary
	switch mode {
	case "walking":
		label = fmt.Sprintf("步行%d分钟", (last.Seconds+30)/60)
	case "driving":
		label = fmt.Sprintf("打车约%d分钟（按驾车估算）", (last.Seconds+30)/60)
	}
	via.Summary += " → 从" + station.Name + "出发 → " + cmp.Or(label, "公交地铁")
	via.Path = strings.Trim(via.Path+";"+last.Path, ";")
	return via
}
