package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

type Options struct {
	Keyword   string  `json:"keyword"`
	Count     int     `json:"count,omitempty"`
	Sort      string  `json:"sort,omitempty"`
	MinRating float64 `json:"minRating,omitempty"`
	Traffic   bool    `json:"traffic,omitempty"`
	Departure string  `json:"departure,omitempty"`
	Reuse     bool    `json:"reuse,omitempty"`
}
type Candidate struct {
	Place                 Place
	Routes                []Route
	Missing               int
	Mean, Variance, Score float64
}
type Result struct {
	Options    Options
	Center     string
	Venues     []Place
	Candidates []Candidate
}

const (
	maxSearchRadius = 50000
	maxEventPlans   = 12
)

func (c *Candidate) measure() {
	// Population variance over all participants, in minutes squared. Never prefer missing routes.
	var sum, squared float64
	c.Missing = 0
	for _, r := range c.Routes {
		if r.Error != "" {
			c.Missing++
			continue
		}
		minutes := float64(r.Seconds) / 60
		sum += minutes
		squared += minutes * minutes
	}
	if c.Missing != 0 || len(c.Routes) == 0 {
		return
	}
	count := float64(len(c.Routes))
	c.Mean = sum / count
	c.Variance = max(0, squared/count-c.Mean*c.Mean)
	c.Score = c.Mean + math.Sqrt(c.Variance) - 2*c.Place.Rating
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
		case "mean":
			result = cmp.Compare(a.Mean, b.Mean)
		case "variance":
			result = cmp.Compare(a.Variance, b.Variance)
		case "rating":
			result = cmp.Compare(b.Place.Rating, a.Place.Rating)
		default:
			result = cmp.Compare(a.Score, b.Score)
		}
		if result == 0 {
			result = cmp.Compare(a.Mean, b.Mean)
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

func relatedKeywords(venues []Place, original string) []string {
	seen := map[string]bool{}
	if keyword := strings.TrimSpace(original); keyword != "" {
		seen[keyword] = true
	}
	var out []string
	add := func(keyword string) {
		keyword = strings.TrimSpace(keyword)
		if keyword == "" || seen[keyword] {
			return
		}
		seen[keyword] = true
		out = append(out, keyword)
	}
	for _, venue := range venues {
		add(venue.Category)
		add(venue.CategoryGroup)
	}
	return out
}

func mergeVenues(current, incoming []Place, minRating float64, limit int) ([]Place, int) {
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
		if seen[key] || venue.Rating < minRating {
			continue
		}
		seen[key] = true
		out = append(out, venue)
		added++
	}
	return out, added
}

func validateOptions(opts *Options, e Event) error {
	if opts.Count == 0 {
		opts.Count = 5
	}
	if opts.Sort == "" {
		opts.Sort = "balanced"
	}
	if opts.Count < 1 || opts.Count > 20 || opts.MinRating < 0 || opts.MinRating > 5 || !slices.Contains([]string{"balanced", "mean", "variance", "rating"}, opts.Sort) {
		return bad("请检查候选数、评分或排序方式")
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

func (m *mapClient) midpoint(ctx context.Context, e Event, opts Options) (string, int, error) {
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
	if !opts.Traffic || count == 1 {
		return center, meters, nil
	}
	a, b := e.Guests[0].Place, e.Guests[1].Place
	if count == 2 && a.Mode == b.Mode && (a.Mode == "transit" || a.Mode == "driving") {
		path := m.route(ctx, a, b, a.Mode, opts.Departure).Path
		if middle := halfPath(path); middle != "" {
			return middle, meters, nil
		}
	}
	// For mixed modes or groups, shift the center toward members with longer trips.
	var weightedX, weightedY, total float64
	for _, g := range e.Guests {
		to := Place{Location: center, City: a.City}
		route := m.route(ctx, g.Place, to, g.Place.Mode, opts.Departure)
		if route.Error != "" {
			return "", 0, bad("无法计算交通中点，请改用地理中点")
		}
		x, y, _ := coordinates(g.Place.Location)
		weight := float64(max(60, route.Seconds))
		weightedX += weight * x
		weightedY += weight * y
		total += weight
	}
	return fmt.Sprintf("%.6f,%.6f", weightedX/total, weightedY/total), meters, nil
}

func (m *mapClient) nearby(ctx context.Context, keyword, center string, radius int, minRating float64, count int) ([]Place, bool, error) {
	var picked []Place
	seen := map[string]bool{}
	found := false
	for {
		venues, err := m.places(ctx, keyword, center, radius)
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
			if p.Rating < minRating {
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
		radius = min(maxSearchRadius, radius*4)
	}
}

func (a *app) plan(ctx context.Context, u actor, e Event, opts Options) (*Result, error) {
	if err := validateOptions(&opts, e); err != nil {
		return nil, err
	}
	if err := a.limit(fmt.Sprintf("plan:%d", u.ID), 60, 12); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 210*time.Second)
	defer cancel()
	result := &Result{Options: opts}
	reuse := opts.Reuse && e.Result != nil
	save := func() (*Result, error) {
		encoded := encode(result)
		now := time.Now().Unix()
		err := a.transaction(func(tx *gorm.DB) error {
			planID := 0
			if reuse && e.ActivePlan > 0 {
				var plan EventPlan
				err := tx.Where("id = ? AND event = ?", e.ActivePlan, e.ID).First(&plan).Error
				if err == nil {
					if err := tx.Model(&EventPlan{}).Where("id = ?", plan.ID).Updates(map[string]any{"result": encoded, "updated": now}).Error; err != nil {
						return err
					}
					planID = plan.ID
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
			if planID == 0 {
				title := strings.TrimSpace(result.Options.Keyword)
				if title == "" {
					title = "未命名方案"
				}
				plan := EventPlan{Event: e.ID, Title: title, Result: encoded, Created: now, Updated: now}
				if err := tx.Create(&plan).Error; err != nil {
					return err
				}
				planID = plan.ID
			}
			update := tx.Model(&EventRow{}).Where("id = ? AND revision = ?", e.ID, e.Revision).Updates(map[string]any{
				"result": encoded, "active_plan": planID, "stale": false, "revision": gorm.Expr("revision + 1"),
			})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected == 0 {
				return bad("活动已更新，请刷新后重试")
			}
			var ids []int
			if err := tx.Model(&EventPlan{}).Where("event = ?", e.ID).Order("created ASC, id ASC").Pluck("id", &ids).Error; err != nil {
				return err
			}
			if len(ids) > maxEventPlans {
				drop := ids[:len(ids)-maxEventPlans]
				prune := drop[:0]
				for _, id := range drop {
					if id != planID {
						prune = append(prune, id)
					}
				}
				if len(prune) > 0 {
					if err := tx.Where("id IN ?", prune).Delete(&EventPlan{}).Error; err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	if opts.Reuse && e.Result != nil && len(e.Result.Candidates) > 0 &&
		len(e.Result.Candidates) >= opts.Count &&
		opts.Count == e.Result.Options.Count && opts.MinRating == e.Result.Options.MinRating &&
		opts.Departure == e.Result.Options.Departure && opts.Traffic == e.Result.Options.Traffic &&
		opts.Keyword == e.Result.Options.Keyword {
		result.Center = e.Result.Center
		result.Venues = slices.Clone(e.Result.Venues)
		result.Candidates = slices.Clone(e.Result.Candidates)
		// 复用旧方案时补算之前缺失的路线，避免一次限流失败后一直显示“不可用”。
		var retries errgroup.Group
		retries.SetLimit(6)
		for i := range result.Candidates {
			candidate := &result.Candidates[i]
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
					next := a.maps.route(ctx, guest.Place, candidate.Place, guest.Place.Mode, opts.Departure)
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
		for i := range result.Candidates {
			result.Candidates[i].measure()
		}
		orderCandidates(result.Candidates, opts.Sort)
		return save()
	}
	if opts.Reuse && e.Result != nil &&
		opts.Keyword == e.Result.Options.Keyword && opts.MinRating == e.Result.Options.MinRating &&
		opts.Traffic == e.Result.Options.Traffic && len(e.Result.Venues) >= opts.Count {
		result.Center = e.Result.Center
		result.Venues = slices.Clone(e.Result.Venues[:opts.Count])
	} else {
		center, radius, err := a.maps.midpoint(ctx, e, opts)
		if err != nil {
			return nil, err
		}
		result.Center = center
		venues, found, err := a.maps.nearby(ctx, opts.Keyword, center, radius, opts.MinRating, opts.Count)
		if err != nil {
			return nil, err
		}
		result.Venues = venues
		if len(result.Venues) == 0 {
			if !found {
				return nil, bad(fmt.Sprintf("50 公里内没有找到「%s」，试试其他关键词", opts.Keyword))
			}
			return nil, bad("50 公里内没有符合条件的地点，试试其他关键词或降低评分要求")
		}
		log.Printf("plan event=%d keyword=%q requested=%d primary=%d", e.ID, opts.Keyword, opts.Count, len(result.Venues))
		if len(result.Venues) < opts.Count {
			for _, keyword := range relatedKeywords(result.Venues, opts.Keyword) {
				if len(result.Venues) >= opts.Count {
					break
				}
				related, _, err := a.maps.nearby(ctx, keyword, center, radius, opts.MinRating, min(25, opts.Count+len(result.Venues)))
				if err != nil {
					log.Printf("plan expansion event=%d keyword=%q failed: %v", e.ID, keyword, err)
					continue
				}
				var added int
				result.Venues, added = mergeVenues(result.Venues, related, opts.MinRating, opts.Count)
				log.Printf("plan expansion event=%d keyword=%q via=%q added=%d total=%d", e.ID, opts.Keyword, keyword, added, len(result.Venues))
			}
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
		for j, g := range e.Guests {
			if ctx.Err() != nil {
				return nil, bad("路线计算超时，请减少候选数重试")
			}
			jobs.Go(func() error {
				r := a.maps.route(ctx, g.Place, p, g.Place.Mode, opts.Departure)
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
	return save()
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
