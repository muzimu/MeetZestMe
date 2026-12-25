package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"golang.org/x/time/rate"
)

type Place struct {
	CityCode                                       string `json:"CityCode,omitempty"`
	BusinessArea                                   string `json:"BusinessArea,omitempty"`
	Features                                       string `json:"Features,omitempty"`
	OpenHours                                      string `json:"OpenHours,omitempty"`
	Floor                                          string `json:"Floor,omitempty"`
	Facilities                                     string `json:"Facilities,omitempty"`
	ID, Name, Address, Location, City, Label, Mode string
	Strategy                                       *int
	Rating, Cost                                   float64
	Category, CategoryGroup                        string
}

var adcode = regexp.MustCompile(`^\d{6}$`)
var citycode = regexp.MustCompile(`^0[0-9]{2,3}$`)

var genericPOICategories = map[string]bool{
	"其他": true, "其它": true, "地名地址信息": true, "道路附属设施": true,
	"交通设施服务": true, "通行设施": true, "生活服务": true, "商务住宅": true,
	"公司企业": true, "政府机构及社会团体": true, "体育休闲服务": true,
	"餐饮服务": true, "餐饮相关场所": true, "餐饮相关": true,
}

func poiCategoryParts(raw string) []string {
	var out []string
	for _, group := range strings.Split(raw, "|") {
		parts := strings.FieldsFunc(group, func(r rune) bool {
			return r == ',' || r == '，' || r == ';' || r == '；' || r == '、'
		})
		for i := len(parts) - 1; i >= 0; i-- {
			part := strings.TrimSpace(parts[i])
			if !valid(part, 24) || genericPOICategories[part] || slices.Contains(out, part) {
				continue
			}
			out = append(out, part)
		}
	}
	return out
}

func poiCategories(p gjson.Result) (string, string) {
	var categories []string
	for _, raw := range []string{
		p.Get("business.keytag").String(),
		p.Get("business.rectag").String(),
		p.Get("type").String(),
	} {
		for _, part := range poiCategoryParts(raw) {
			if !slices.Contains(categories, part) {
				categories = append(categories, part)
			}
		}
	}
	if len(categories) == 0 {
		return "", ""
	}
	if len(categories) == 1 {
		return categories[0], ""
	}
	return categories[0], categories[1]
}

func coordinates(s string) (float64, float64, bool) {
	a, b, _ := strings.Cut(s, ",")
	lng, e1 := strconv.ParseFloat(a, 64)
	lat, e2 := strconv.ParseFloat(b, 64)
	return lng, lat, e1 == nil && e2 == nil && lng >= 70 && lng <= 140 && lat >= 3 && lat <= 56
}
func (p *Place) validate() error {
	lng, lat, ok := coordinates(p.Location)
	if !ok || !adcode.MatchString(p.City) || !valid(p.Name, 160) || len(p.Label) > 72 || len(p.Address) > 1000 || len(p.ID) > 100 {
		return bad("请从高德搜索结果或地图中选择位置")
	}
	p.Location = fmt.Sprintf("%.6f,%.6f", lng, lat)
	if !citycode.MatchString(p.CityCode) {
		p.CityCode = ""
	}
	if p.Mode == "" {
		p.Mode = "transit"
	}
	if !slices.Contains([]string{"transit", "driving", "walking", "bicycling", "auto"}, p.Mode) {
		return bad("无效的出行方式")
	}
	if p.Strategy == nil {
		v := 7
		p.Strategy = &v
	}
	if *p.Strategy < 0 || *p.Strategy > 8 || *p.Strategy == 6 && p.ID == "" {
		return bad("请检查公交策略，地铁图需要从搜索结果选点")
	}
	return nil
}

const (
	// 高德个人认证开发者基础 LBS 服务免费配额为 3 QPS，整个后端的 Web 服务请求共享这个令牌桶。
	amapFreeQPS     = 3
	amapMaxAttempts = 5
	amapRetryDelay  = time.Second
)

type mapClient struct {
	key     string
	client  http.Client
	pace    *rate.Limiter
	mu      sync.Mutex
	hold    time.Time
	backoff time.Duration
}

func newMapClient(key string) *mapClient {
	return &mapClient{key: key, client: http.Client{Timeout: 12 * time.Second}, pace: rate.NewLimiter(amapFreeQPS, 1)}
}

// wait 先等全局冷却结束，再从令牌桶取令牌，保证整个后端请求高德的节奏不超过免费额度。
func (m *mapClient) wait(ctx context.Context) error {
	for {
		m.mu.Lock()
		wait := time.Until(m.hold)
		m.mu.Unlock()
		if wait > 0 {
			if err := sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		if err := m.pace.Wait(ctx); err != nil {
			return err
		}
		m.mu.Lock()
		holding := time.Now().Before(m.hold)
		m.mu.Unlock()
		if !holding {
			return nil
		}
	}
}

// cooldown 在触发高德限流时让所有并发请求一起暂停，避免各自重试继续撞 QPS。
func (m *mapClient) cooldown(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if until := time.Now().Add(d); until.After(m.hold) {
		m.hold = until
	}
}

func (m *mapClient) retryDelay(attempt int) time.Duration {
	base := m.backoff
	if base <= 0 {
		base = amapRetryDelay
	}
	return base << attempt
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func amapThrottled(code int64) bool {
	switch code {
	case 10014, 10015, 10016, 10019, 10020, 10021, 10029:
		return true
	default:
		return false
	}
}

// get 是所有后端高德 Web 服务请求的入口：统一限流，失败按指数退避重试。
func (m *mapClient) get(ctx context.Context, path string, params url.Values) (gjson.Result, error) {
	params.Set("key", m.key)
	for attempt := range amapMaxAttempts {
		if err := m.wait(ctx); err != nil {
			return gjson.Result{}, err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "https://restapi.amap.com/"+path+"?"+params.Encode(), nil)
		if err != nil {
			return gjson.Result{}, bad("高德请求参数错误")
		}
		res, err := m.client.Do(req)
		var data []byte
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(res.Body, 5<<20))
			_ = res.Body.Close()
		}
		var throttled int64
		if err == nil {
			parsed := gjson.ParseBytes(data)
			if parsed.Get("status").String() == "1" {
				return parsed, nil
			}
			code := parsed.Get("infocode").Int()
			// 10044 日调用量超限、10003 日配额超限等不可重试错误直接返回。
			if code != 0 && !amapThrottled(code) {
				log.Printf("amap %s error: infocode=%d info=%s", path, code, parsed.Get("info").String())
				return gjson.Result{}, bad(fmt.Sprintf("高德服务错误 %d", code))
			}
			if amapThrottled(code) {
				throttled = code
			}
		}
		if attempt == amapMaxAttempts-1 {
			break
		}
		delay := m.retryDelay(attempt)
		if throttled != 0 {
			log.Printf("amap %s throttled: infocode=%d retry %d/%d in %v", path, throttled, attempt+1, amapMaxAttempts-1, delay)
			m.cooldown(delay)
		}
		if err := sleep(ctx, delay); err != nil {
			return gjson.Result{}, err
		}
	}
	log.Printf("amap %s failed after %d attempts", path, amapMaxAttempts)
	return gjson.Result{}, problem{502, "高德暂时繁忙，请稍后重试"}
}

// 高德的可选字段有时返回空数组。只保留实际提供的短文本。
func poiText(p gjson.Result, field string) string {
	v := p.Get(field)
	if v.Type != gjson.String {
		return ""
	}
	text := strings.TrimSpace(v.String())
	if len([]rune(text)) > 200 {
		return ""
	}
	return text
}

func poiFacilities(p gjson.Result) string {
	var facilities []string
	for _, child := range p.Get("children").Array() {
		name := poiText(child, "name")
		for _, feature := range []string{"停车场", "停车库", "充电站", "充电桩", "卫生间", "洗手间", "无障碍", "母婴室", "电梯"} {
			if strings.Contains(name, feature) && !slices.Contains(facilities, name) {
				facilities = append(facilities, name)
				break
			}
		}
		if len(facilities) == 4 {
			break
		}
	}
	return strings.Join(facilities, "、")
}

func (m *mapClient) places(ctx context.Context, q, center string, radius int) ([]Place, error) {
	return m.placesPages(ctx, q, center, radius, 1)
}

// placesPages 取前 page 页 POI；高德单页 25 条，放大半径后命中常散落在后续页。
func (m *mapClient) placesPages(ctx context.Context, q, center string, radius, pages int) ([]Place, error) {
	if !valid(q, 80) {
		return nil, bad("请填写地点关键词")
	}
	params := url.Values{"keywords": {q}, "page_size": {"25"}, "show_fields": {"business"}}
	path := "v5/place/text"
	if center != "" {
		if _, _, ok := coordinates(center); !ok {
			return nil, bad("坐标无效")
		}
		path = "v5/place/around"
		params.Set("show_fields", "business,indoor,children")
		params.Set("location", center)
		params.Set("radius", strconv.Itoa(radius))
		params.Set("sortrule", "weight")
	}
	out := []Place{}
	for page := 1; page <= max(1, pages); page++ {
		params.Set("page_num", strconv.Itoa(page))
		data, err := m.get(ctx, path, params)
		if err != nil {
			return nil, err
		}
		pois := data.Get("pois").Array()
		for _, p := range pois {
			category, group := poiCategories(p)
			x := Place{
				ID: p.Get("id").String(), Name: p.Get("name").String(), Location: p.Get("location").String(), City: p.Get("adcode").String(),
				CityCode: p.Get("citycode").String(),
				Address:  p.Get("cityname").String() + p.Get("adname").String() + p.Get("address").String(),
				Rating:   p.Get("business.rating").Float(), Cost: p.Get("business.cost").Float(), Category: category, CategoryGroup: group,
				BusinessArea: poiText(p, "business.business_area"), Features: poiText(p, "business.tag"),
				OpenHours: poiText(p, "business.opentime_week"), Floor: poiText(p, "indoor.truefloor"), Facilities: poiFacilities(p),
			}
			if x.validate() == nil {
				out = append(out, x)
			}
		}
		if len(pois) < 25 {
			break
		}
	}
	return out, nil
}
func (a *app) lookup(r *http.Request, u actor) (any, error) {
	if err := a.limit(fmt.Sprintf("lookup:%d", u.ID), 60, 90); err != nil {
		return nil, err
	}
	q := r.URL.Query()
	point := q.Get("point")
	if point == "" {
		return a.maps.places(r.Context(), q.Get("q"), q.Get("center"), 1200)
	}
	if _, _, ok := coordinates(point); !ok {
		return nil, bad("请在国内选择地点")
	}
	p, err := a.maps.reversePlace(r.Context(), point)
	if err != nil {
		return nil, err
	}
	return p, p.validate()
}

func (m *mapClient) reversePlace(ctx context.Context, point string) (Place, error) {
	res, err := m.get(ctx, "v3/geocode/regeo", url.Values{"location": {point}})
	if err != nil {
		return Place{}, err
	}
	return Place{
		Location: point, Name: res.Get("regeocode.formatted_address").String(),
		City:     res.Get("regeocode.addressComponent.adcode").String(),
		CityCode: poiText(res, "regeocode.addressComponent.citycode"),
	}, nil
}
func (a *app) mapProxy(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/sdk" {
		if bearer(r) == "" {
			if cookie, err := r.Cookie("map_session"); err == nil {
				r.Header.Set("Authorization", "Bearer "+cookie.Value)
			}
		}
		if _, err := a.authenticate(r); err != nil {
			reply(w, nil, err)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "map_session", Value: bearer(r), Path: "/", HttpOnly: true, Secure: r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
	} else {
		cookie, err := r.Cookie("map_session")
		if err != nil {
			reply(w, nil, unauthorized)
			return
		}
		r.Header.Set("Authorization", "Bearer "+cookie.Value)
		u, err := a.authenticate(r)
		if err != nil {
			reply(w, nil, err)
			return
		}
		if err = a.limit(fmt.Sprintf("sdk:%d", u.ID), 60, 180); err != nil {
			reply(w, nil, err)
			return
		}
	}
	params := r.URL.Query()
	host := "restapi.amap.com"
	path := ""
	switch {
	case r.URL.Path == "/api/sdk":
		host = "webapi.amap.com"
		path = "/maps"
		params = url.Values{"v": {"2.0"}, "key": {a.cfg.Amap.JS}}
	default:
		if rest, ok := strings.CutPrefix(r.URL.Path, "/_AMapService/"); ok {
			path = "/" + rest
		} else if rest, ok := strings.CutPrefix(r.URL.Path, "/api/amap/"); ok {
			path = "/" + rest
		}
		if strings.HasPrefix(path, "/v4/map/styles") {
			host = "webapi.amap.com"
		} else if !strings.HasPrefix(path, "/v3/") && !strings.HasPrefix(path, "/v4/") && !strings.HasPrefix(path, "/v5/") {
			http.NotFound(w, r)
			return
		}
		params.Set("key", a.cfg.Amap.JS)
		params.Set("jscode", a.cfg.Amap.Security)
	}
	target := url.URL{Scheme: "https", Host: host, Path: path, RawQuery: params.Encode()}
	req, err := http.NewRequestWithContext(r.Context(), "GET", target.String(), nil)
	if err != nil {
		reply(w, nil, bad("地图请求无效"))
		return
	}
	req.Header.Set("Referer", r.Referer())
	resp, err := a.maps.client.Do(req)
	if err != nil {
		reply(w, nil, problem{502, "地图加载失败"})
		return
	}
	defer func() { _ = resp.Body.Close() }()
	contentType := resp.Header.Get("Content-Type")
	if path == "/v3/log/init" {
		contentType = "application/javascript; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

type Route struct {
	User                 int
	Mode                 string
	Seconds              int
	Meters               int
	Summary, Path, Error string
	Intercity            string `json:"Intercity,omitempty"`
	PreferenceNote       string `json:"PreferenceNote,omitempty"`
	legs                 []routeLeg
	stops                []transitStop
	via                  []transitStop
	arrival              transitStop
	priority             int
}

type routeLeg struct {
	path, road, instruction string
}

type transitStop struct {
	ID, Name, Location, City, CityCode string
	Rail                               bool
}

func line(p gjson.Result) string {
	if v := p.Get("polyline.polyline"); v.Exists() {
		return v.String()
	}
	return p.Get("polyline").String()
}
func duration(p gjson.Result) int {
	if v := p.Get("cost.duration"); v.Exists() {
		return int(v.Int())
	}
	return int(p.Get("duration").Int())
}

func (m *mapClient) transitRoutes(ctx context.Context, from routeOrigin, to Place, departure string) ([]transitOption, error) {
	strategy := 7
	if from.Strategy != nil {
		strategy = *from.Strategy
	}
	// 旧地点只有区县 adcode。新版地点优先用高德的城市区号，另传起终点行政区。
	city1, city2 := cmp.Or(from.CityCode, from.City), cmp.Or(to.CityCode, to.City)
	crossCity := cityKey(from.City) != cityKey(to.City)
	if !crossCity {
		city1 = cmp.Or(from.CityCode, to.CityCode, from.City)
		city2 = city1
	}
	params := url.Values{
		"origin": {from.Location}, "destination": {to.Location}, "show_fields": {"cost,polyline"},
		"city1": {city1}, "city2": {city2}, "ad1": {from.City}, "ad2": {to.City},
		"strategy": {strconv.Itoa(strategy)}, "time": {cmp.Or(departure, "12:00")}, "AlternativeRoute": {"1"},
	}
	if date, hour, ok := strings.Cut(departure, "T"); ok {
		params.Set("date", date)
		params.Set("time", hour)
	}
	if strategy == 6 {
		params.Set("originpoi", from.ID)
		params.Set("destinationpoi", to.ID)
	} else if crossCity {
		// 高德的首条跨城方案可能是普客，后面才有高铁。经停站需显式请求。
		params.Set("AlternativeRoute", "10")
		params.Set("extensions", "all")
	}
	res, err := m.get(ctx, "v5/direction/transit/integrated", params)
	if err != nil {
		return nil, err
	}
	return transitOptions(res.Get("route.transits"), from, crossCity && strategy != 6), nil
}

func (m *mapClient) route(ctx context.Context, from routeOrigin, to Place, mode, departure string) Route {
	if mode == "auto" {
		best := Route{Mode: mode, Error: "暂无可用路线"}
		for _, option := range []string{"transit", "driving", "walking", "bicycling"} {
			r := m.route(ctx, from, to, option, departure)
			if r.Error == "" && (best.Error != "" || r.Seconds < best.Seconds) {
				best = r
			}
		}
		return best
	}
	r := Route{Mode: mode}
	if from.Location == to.Location {
		return r
	}
	var item gjson.Result
	var legs []intercityLeg
	var err error
	if mode == "transit" {
		if from.Strategy != nil && *from.Strategy == 6 && (from.ID == "" || to.ID == "") {
			r.Error = "地铁图需要起终点 POI"
			return r
		}
		var routes []transitOption
		routes, err = m.transitRoutes(ctx, from, to, departure)
		if len(routes) > 0 {
			item, legs = routes[0].item, routes[0].legs
			r.priority = routes[0].priority()
			r.PreferenceNote = routes[0].preferenceNote(from)
		}
	} else {
		params := url.Values{"origin": {from.Location}, "destination": {to.Location}, "show_fields": {"cost,polyline"}}
		var res gjson.Result
		res, err = m.get(ctx, "v5/direction/"+mode, params)
		item = res.Get("route.paths.0")
	}
	if err != nil {
		var issue problem
		if errors.As(err, &issue) && issue.status == http.StatusBadGateway {
			r.Error = "高德服务繁忙，请稍后重试"
		} else {
			r.Error = "高德路线暂不可用"
		}
		return r
	}
	if !item.Exists() || duration(item) <= 0 {
		r.Error = "暂无该方式路线"
		return r
	}
	r.Seconds = duration(item)
	r.Meters = int(item.Get("distance").Int())
	var paths, names, intercity []string
	addSteps := func(steps gjson.Result) {
		for _, step := range steps.Array() {
			if s := line(step); s != "" {
				paths = append(paths, s)
				if mode == "driving" {
					r.legs = append(r.legs, routeLeg{
						path:        s,
						road:        step.Get("road_name").String(),
						instruction: step.Get("instruction").String(),
					})
				}
			}
		}
	}
	addSteps(item.Get("steps"))
	for index, seg := range item.Get("segments").Array() {
		walk := seg.Get("walking")
		addSteps(walk.Get("steps"))
		if sec := duration(walk); sec >= 60 {
			names = append(names, fmt.Sprintf("步行%d分钟", (sec+30)/60))
		}
		if taxi := seg.Get("taxi"); hasTaxi(taxi) {
			names = append(names, "打车")
			if path := line(taxi); path != "" {
				paths = append(paths, path)
			}
		}
		if len(legs) > 0 && legs[0].index == index {
			leg := legs[0]
			legs = legs[1:]
			label := leg.label()
			names = append(names, label)
			intercity = append(intercity, label)
			r.arrival = leg.arrival
			r.via = append(r.via, leg.via...)
			if path := leg.path(); path != "" {
				paths = append(paths, path)
			}
			continue
		}
		bus := seg.Get("bus.buslines.0")
		if bus.Exists() {
			names = append(names, bus.Get("name").String())
			if s := line(bus); s != "" {
				paths = append(paths, s)
			}
			rail := railTransitLine(bus.Get("type").String(), bus.Get("name").String())
			addStop := func(stop gjson.Result) {
				location := stop.Get("location").String()
				if _, _, ok := coordinates(location); ok {
					r.stops = append(r.stops, transitStop{
						ID:       stop.Get("id").String(),
						Name:     stop.Get("name").String(),
						Location: location,
						Rail:     rail,
					})
				}
			}
			addStop(bus.Get("departure_stop"))
			for _, stop := range bus.Get("via_stops").Array() {
				addStop(stop)
			}
			addStop(bus.Get("arrival_stop"))
		}
	}
	r.Intercity = strings.Join(intercity, " → ")
	r.Summary = strings.Join(names, " → ")
	r.Path = strings.Join(paths, ";")
	return r
}
func distance(x, y, x2, y2 float64) float64 {
	return math.Hypot((x2-x)*math.Cos((y+y2)*math.Pi/360), y2-y) * 111320
}
func halfPath(path string) string {
	points := strings.Split(path, ";")
	distances := make([]float64, len(points))
	var lastX, lastY float64
	for i, p := range points {
		x, y, ok := coordinates(p)
		if !ok {
			return ""
		}
		if i > 0 {
			distances[i] = distances[i-1] + distance(lastX, lastY, x, y)
		}
		lastX, lastY = x, y
	}
	index, _ := slices.BinarySearch(distances, distances[len(points)-1]/2)
	return points[index]
}
