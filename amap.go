package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"golang.org/x/time/rate"
)

type Place struct {
	ID, Name, Address, Location, City, Label, Mode string
	Strategy                                       *int
	Rating, Cost                                   float64
}

var adcode = regexp.MustCompile(`^\d{6}$`)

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

type mapClient struct {
	key    string
	client http.Client
	pace   *rate.Limiter
}

func newMapClient(key string) *mapClient {
	return &mapClient{key: key, client: http.Client{Timeout: 12 * time.Second}, pace: rate.NewLimiter(5, 2)}
}
func (m *mapClient) get(ctx context.Context, path string, params url.Values) (gjson.Result, error) {
	params.Set("key", m.key)
	for attempt := range 3 {
		if err := m.pace.Wait(ctx); err != nil {
			return gjson.Result{}, err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "https://restapi.amap.com/"+path+"?"+params.Encode(), nil)
		if err != nil {
			return gjson.Result{}, bad("高德请求参数错误")
		}
		res, err := m.client.Do(req)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, 5<<20))
		_ = res.Body.Close()
		if err != nil {
			continue
		}
		parsed := gjson.ParseBytes(data)
		if parsed.Get("status").String() == "1" {
			return parsed, nil
		}
		code := parsed.Get("infocode").Int()
		if code != 10021 && code != 10020 && code != 10004 && code != 10044 && code != 10019 && code != 0 {
			return gjson.Result{}, bad(fmt.Sprintf("高德服务错误 %d", code))
		}
		select {
		case <-ctx.Done():
			return gjson.Result{}, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 450 * time.Millisecond):
		}
	}
	return gjson.Result{}, problem{502, "高德暂时繁忙，请稍后重试"}
}
func (m *mapClient) places(ctx context.Context, q, center string, radius int) ([]Place, error) {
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
		params.Set("location", center)
		params.Set("radius", strconv.Itoa(radius))
		params.Set("sortrule", "weight")
	}
	data, err := m.get(ctx, path, params)
	if err != nil {
		return nil, err
	}
	out := []Place{}
	for _, p := range data.Get("pois").Array() {
		x := Place{ID: p.Get("id").String(), Name: p.Get("name").String(), Address: p.Get("cityname").String() + p.Get("adname").String() + p.Get("address").String(), Location: p.Get("location").String(), City: p.Get("adcode").String(), Rating: p.Get("business.rating").Float(), Cost: p.Get("business.cost").Float()}
		if x.validate() == nil {
			out = append(out, x)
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
	res, err := a.maps.get(r.Context(), "v3/geocode/regeo", url.Values{"location": {point}})
	if err != nil {
		return nil, err
	}
	p := Place{Location: point, Name: res.Get("regeocode.formatted_address").String(), City: res.Get("regeocode.addressComponent.adcode").String()}
	return p, p.validate()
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
func (m *mapClient) route(ctx context.Context, from, to Place, mode, departure string) Route {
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
	params := url.Values{"origin": {from.Location}, "destination": {to.Location}, "show_fields": {"cost,polyline"}}
	path := "v5/direction/" + mode
	key := "route.paths.0"
	if mode == "transit" {
		path += "/integrated"
		key = "route.transits.0"
		params.Set("city1", from.City)
		params.Set("city2", to.City)
		params.Set("strategy", strconv.Itoa(*from.Strategy))
		params.Set("AlternativeRoute", "1")
		if *from.Strategy == 6 {
			if from.ID == "" || to.ID == "" {
				r.Error = "地铁图需要起终点 POI"
				return r
			}
			params.Set("originpoi", from.ID)
			params.Set("destinationpoi", to.ID)
		}
		if departure == "" {
			departure = "12:00"
		}
		params.Set("time", departure)
	}
	res, err := m.get(ctx, path, params)
	if err != nil {
		r.Error = "高德路线暂不可用"
		return r
	}
	item := res.Get(key)
	if !item.Exists() || duration(item) == 0 {
		r.Error = "暂无该方式路线"
		return r
	}
	r.Seconds = duration(item)
	r.Meters = int(item.Get("distance").Int())
	var paths, names []string
	addSteps := func(steps gjson.Result) {
		for _, step := range steps.Array() {
			if s := line(step); s != "" {
				paths = append(paths, s)
			}
		}
	}
	addSteps(item.Get("steps"))
	for _, seg := range item.Get("segments").Array() {
		walk := seg.Get("walking")
		addSteps(walk.Get("steps"))
		if sec := duration(walk); sec >= 60 {
			names = append(names, fmt.Sprintf("步行%d分钟", (sec+30)/60))
		}
		bus := seg.Get("bus.buslines.0")
		if bus.Exists() {
			names = append(names, bus.Get("name").String())
			if s := line(bus); s != "" {
				paths = append(paths, s)
			}
		}
	}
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
