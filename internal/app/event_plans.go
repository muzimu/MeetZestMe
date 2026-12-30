package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 按参与人 ID 编码，忽略列表顺序、昵称和地点标签。沿用算路时的坐标精度和默认值。
func guestHash(guests []Guest) string {
	type origin struct {
		Location, Mode, City, POI string
		Strategy                  int
		IntercityMode             string `json:",omitempty"`
		TransferMode              string `json:",omitempty"`
	}
	crossCity := multipleCities(guests)
	origins := make(map[int]origin, len(guests))
	for _, guest := range guests {
		p := guest.Place
		if p.validate() != nil {
			origins[guest.ID] = origin{}
			continue
		}
		input := origin{Location: p.Location, Mode: p.Mode}
		if p.Mode == "transit" || p.Mode == "auto" {
			input.City, input.Strategy = p.City, *p.Strategy
			if input.Strategy == 6 {
				input.POI = p.ID
			}
			// 默认偏好省略，保持升级前已保存方案的哈希。
			if crossCity && canTakeIntercity(p) {
				prefs := guest.origin().IntercityPreferences
				if prefs.IntercityMode != "highspeed" {
					input.IntercityMode = prefs.IntercityMode
				}
				if prefs.TransferMode != "transit" {
					input.TransferMode = prefs.TransferMode
				}
			}
		}
		origins[guest.ID] = input
	}
	return digest(encode(origins))
}

// eventForUser 同时检查内部访问权和设置活动当前方案的权限。
func eventForUser(db *gorm.DB, id int, u actor, forUpdate bool) (EventRow, bool, error) {
	var event EventRow
	query := db
	if forUpdate {
		query = lock(db)
	}
	if err := query.First(&event, id).Error; err != nil {
		return event, false, err
	}
	canSet, err := eventPermissions(db, event, u)
	return event, canSet, err
}

func eventPermissions(db *gorm.DB, event EventRow, u actor) (bool, error) {
	if event.Owner == u.ID {
		return true, nil
	}
	var guests int64
	if err := db.Model(&EventGuest{}).Where("event = ? AND uid = ?", event.ID, u.ID).Count(&guests).Error; err != nil {
		return false, err
	}
	if guests == 0 && (event.Org == 0 || !u.Admin) {
		return false, gorm.ErrRecordNotFound
	}
	allowed := event.AllowGuestSetPlan == nil || *event.AllowGuestSetPlan
	return guests > 0 && allowed, nil
}

func findEventPlan(tx *gorm.DB, event, id int) (EventPlan, error) {
	var plan EventPlan
	err := tx.Where("event = ? AND id = ?", event, id).First(&plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return plan, bad("方案不存在或已失效，请刷新后重试")
	}
	return plan, err
}

func saveEventView(tx *gorm.DB, view EventViewState, sort string) error {
	if sort != "" {
		preference := PlanSort{Plan: view.Plan, UID: view.UID, Sort: sort}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "plan"}, {Name: "uid"}},
			DoUpdates: clause.AssignmentColumns([]string{"sort"}),
		}).Create(&preference).Error; err != nil {
			return err
		}
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event"}, {Name: "uid"}},
		DoUpdates: clause.AssignmentColumns([]string{"plan"}),
	}).Create(&view).Error
}

func (a *app) loadPlans(event *Event, record EventRow, plans []EventPlan, uid int) error {
	var view EventViewState
	if err := a.db.Where("event = ? AND uid = ?", event.ID, uid).Find(&view).Error; err != nil {
		return err
	}
	var preferences []PlanSort
	if err := a.db.Joins("JOIN plans ON plans.id = plan_sorts.plan").
		Where("plans.event = ? AND plan_sorts.uid = ?", event.ID, uid).Find(&preferences).Error; err != nil {
		return err
	}
	sorts := make(map[int]string, len(preferences))
	for _, preference := range preferences {
		sorts[preference.Plan] = preference.Sort
	}
	event.Plans = make([]PlanView, 0, len(plans))
	hash := guestHash(event.Guests)
	for _, plan := range plans {
		var result Result
		err := json.Unmarshal([]byte(plan.Result), &result)
		// 老版本可能保存了仅模糊匹配到的其他品牌，读取时也过滤掉。
		if brand := searchBrand(result.Options); brand != "" {
			result.Candidates = slices.DeleteFunc(result.Candidates, func(c Candidate) bool {
				return !strings.Contains(normalizedName(c.Place.Name), brand)
			})
			result.Venues = slices.DeleteFunc(result.Venues, func(p Place) bool {
				return !strings.Contains(normalizedName(p.Name), brand)
			})
		}
		strategy := sorts[plan.ID]
		if !validSort(strategy) {
			strategy = result.Options.Sort
		}
		if !validSort(strategy) {
			strategy = defaultSort
		}
		if strategy != result.Options.Sort {
			result.sortBy(strategy)
		}
		creator := eventParticipantView{ID: plan.Creator}
		item := PlanView{
			ID: plan.ID, Title: plan.Title, Creator: creator, Options: result.Options,
			Stale: plan.GuestHash != hash,
			Count: len(result.Candidates), Created: plan.Created, Updated: plan.Updated,
		}
		if item.Count > 0 {
			item.Preview = result.Candidates[0].Place.Name
		}
		if plan.ID == event.CurrentPlan {
			event.Plans = slices.Insert(event.Plans, 0, item)
		} else {
			event.Plans = append(event.Plans, item)
		}
		// 本人选择优先，其次是活动当前方案，最后回退到最新的有效方案。
		if err == nil && (event.Result == nil || plan.ID == view.Plan ||
			plan.ID == event.CurrentPlan && event.ActivePlan != view.Plan) {
			event.ActivePlan = plan.ID
			event.Stale = item.Stale
			event.Result = &result
			event.Preferences = readPreferences(plan.Preferences)
		}
	}
	if len(plans) == 0 && record.Result != "" {
		var result Result
		if json.Unmarshal([]byte(record.Result), &result) == nil {
			event.Result = &result
		}
	}
	if event.Result != nil {
		event.Sort = event.Result.Options.Sort
	}
	if !validSort(event.Sort) {
		event.Sort = defaultSort
	}
	if event.Result != nil && event.Result.Options.Sort != event.Sort {
		event.Result.sortBy(event.Sort)
	}
	if event.ActivePlan == 0 || event.ActivePlan == view.Plan {
		return nil
	}
	// 首次查看或原方案被删除时记住回退结果，避免并发读取覆盖刚做出的选择。
	if view.Event == 0 {
		return a.transaction(func(tx *gorm.DB) error {
			// 读取方案后活动可能已被删除，写入前与删除操作串行。
			if err := lock(tx).Select("id").First(&EventRow{}, event.ID).Error; err != nil {
				return err
			}
			initial := EventViewState{Event: event.ID, UID: uid, Plan: event.ActivePlan}
			return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&initial).Error
		})
	}
	return a.db.Model(&view).Where("plan = ?", view.Plan).Update("plan", event.ActivePlan).Error
}

func (r *Result) sortBy(strategy string) {
	r.Options.Sort = strategy
	orderCandidates(r.Candidates, strategy)
	if len(r.Venues) == len(r.Candidates) {
		for i, candidate := range r.Candidates {
			r.Venues[i] = candidate.Place
		}
	}
}

func removeEventPlans(tx *gorm.DB, event int, ids []int) error {
	if err := tx.Where("plan IN ?", ids).Delete(&PlanSort{}).Error; err != nil {
		return err
	}
	if err := tx.Where("event = ? AND plan IN ?", event, ids).Delete(&ChatLog{}).Error; err != nil {
		return err
	}
	if err := tx.Where("event = ? AND id IN ?", event, ids).Delete(&EventPlan{}).Error; err != nil {
		return err
	}
	return tx.Model(&EventViewState{}).Where("event = ? AND plan IN ?", event, ids).Update("plan", 0).Error
}

func (a *app) deletePlan(r *http.Request, u actor) (any, error) {
	id := integer(r.PathValue("id"))
	planID := integer(r.PathValue("plan"))
	err := a.transaction(func(tx *gorm.DB) error {
		event, _, err := eventForUser(tx, id, u, true)
		if err != nil {
			return err
		}
		plan, err := findEventPlan(tx, id, planID)
		if err != nil {
			return err
		}
		if plan.Creator == 0 || plan.Creator != u.ID {
			return forbidden
		}
		if err := removeEventPlans(tx, id, []int{plan.ID}); err != nil {
			return err
		}
		changes := map[string]any{"revision": gorm.Expr("revision + 1")}
		if event.ActivePlan == plan.ID {
			changes["active_plan"] = 0
			changes["result"] = ""
		}
		return tx.Model(&EventRow{}).Where("id = ?", id).Updates(changes).Error
	})
	if err != nil {
		return nil, err
	}
	return a.loadEvent(id, u)
}

func (a *app) saveReusedPlan(e Event, uid int, result *Result, repaired bool) error {
	if e.ActivePlan == 0 {
		return a.saveNewPlan(e, uid, result, nil)
	}
	return a.transaction(func(tx *gorm.DB) error {
		var record EventRow
		if err := lock(tx).Select("id", "active_plan", "guest_revision").First(&record, e.ID).Error; err != nil {
			return err
		}
		if record.GuestRevision != e.guestRevision {
			return bad("活动已更新，请刷新后重试")
		}
		plan, err := findEventPlan(tx, e.ID, e.ActivePlan)
		if err != nil {
			return err
		}
		if err := saveEventView(tx, EventViewState{Event: e.ID, UID: uid, Plan: plan.ID}, result.Options.Sort); err != nil {
			return err
		}
		if !repaired {
			return nil
		}
		// 只合并补算成功的路线，保留原始排序和其他参与者并发补齐的路线。
		var shared Result
		if err := json.Unmarshal([]byte(plan.Result), &shared); err != nil {
			return err
		}
		routes := make(map[string][]Route, len(result.Candidates))
		for _, candidate := range result.Candidates {
			routes[placeKey(candidate.Place)] = candidate.Routes
		}
		for i := range shared.Candidates {
			candidate := &shared.Candidates[i]
			for j, next := range routes[placeKey(candidate.Place)] {
				if next.Error == "" && candidate.Routes[j].Error != "" {
					candidate.Routes[j] = next
				}
			}
			candidate.measure()
		}
		shared.sortBy(shared.Options.Sort)
		encoded := encode(shared)
		if err := tx.Model(&plan).Updates(map[string]any{"result": encoded, "updated": time.Now().Unix()}).Error; err != nil {
			return err
		}
		changes := map[string]any{"revision": gorm.Expr("revision + 1")}
		if record.ActivePlan == plan.ID {
			changes["result"] = encoded
		}
		return tx.Model(&record).Updates(changes).Error
	})
}

func (a *app) saveNewPlan(e Event, uid int, result *Result, first *ChatLog) error {
	title := strings.TrimSpace(result.Options.Keyword)
	if title == "" {
		title = "未命名方案"
	}
	now := time.Now().Unix()
	plan := EventPlan{
		Event: e.ID, Creator: uid, Title: title, Result: encode(result),
		GuestHash: guestHash(e.Guests), Created: now, Updated: now,
	}
	if first != nil {
		plan.Preferences = encode(e.Preferences)
	}
	return a.transaction(func(tx *gorm.DB) error {
		// 同时发起的搜索可以各自保存，只有参与人或出发地变化才使在途计算失效。
		var record EventRow
		if err := lock(tx).Select("id", "active_plan", "guest_revision", "owner").First(&record, e.ID).Error; err != nil {
			return err
		}
		if record.GuestRevision != e.guestRevision {
			return bad("活动已更新，请刷新后重试")
		}
		if err := tx.Create(&plan).Error; err != nil {
			return err
		}
		result.planID = plan.ID
		// 仅复制本轮提问前已看到的消息，在保存首条提问和清理旧方案之前完成。
		if len(e.Chats) > 0 && e.ActivePlan > 0 {
			lastID := e.Chats[len(e.Chats)-1].ID
			if err := tx.Exec(`INSERT INTO chats (event, plan, uid, question, answer, model, created, intent, venue_order, followups, local_id)
				SELECT event, ?, uid, question, answer, model, created, intent, venue_order, followups, local_id FROM chats
				WHERE event = ? AND plan = ? AND id <= ? ORDER BY id`, plan.ID, e.ID, e.ActivePlan, lastID).Error; err != nil {
				return err
			}
		}
		if first != nil {
			first.Plan = plan.ID
			if err := tx.Create(first).Error; err != nil {
				return err
			}
		}
		changes := map[string]any{"revision": gorm.Expr("revision + 1"), "stale": false}
		if record.ActivePlan == 0 && (record.Owner == uid || e.CanSetCurrentPlan) {
			record.ActivePlan = plan.ID
			changes["active_plan"] = plan.ID
			changes["result"] = plan.Result
		}
		if err := tx.Model(&EventRow{}).Where("id = ?", e.ID).Updates(changes).Error; err != nil {
			return err
		}
		if err := saveEventView(tx, EventViewState{Event: e.ID, UID: uid, Plan: plan.ID}, ""); err != nil {
			return err
		}
		// 始终保留活动当前方案，其余名额按生成时间保留。
		limit := maxEventPlans
		if record.ActivePlan != 0 {
			limit--
		}
		var ids []int
		if err := tx.Model(&EventPlan{}).Where("event = ? AND id <> ?", e.ID, record.ActivePlan).
			Order("created DESC, id DESC").Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > limit {
			return removeEventPlans(tx, e.ID, ids[limit:])
		}
		return nil
	})
}
