package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type userView struct {
	ID                       int                  `json:"id"`
	Name                     string               `json:"name"`
	Username                 string               `json:"username"`
	Avatar                   string               `json:"avatar"`
	Email                    string               `json:"email"`
	Places                   []Place              `json:"places"`
	Intercity                IntercityPreferences `json:"intercity"`
	PlaceVisibility          string               `json:"place_visibility"`
	OrgInviteMode            string               `json:"org_invite_mode"`
	FriendRequestMode        string               `json:"friend_request_mode"`
	FriendPlaceVisible       bool                 `json:"friend_place_visible"`
	DefaultGuestEditPlaces   bool                 `json:"default_guest_edit_places"`
	DefaultGuestRemoveGuests bool                 `json:"default_guest_remove_guests"`
	Quota                    int                  `json:"quota"`
	Caps                     map[string]int       `json:"caps"`
	Usage                    map[string]int       `json:"usage"`
}
type memberView struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Username        string `json:"username"`
	Avatar          string `json:"avatar"`
	Role            string `json:"role"`
	Place           *Place `json:"place,omitempty"`
	HasPlace        bool   `json:"has_place"`
	PlaceVisibility string `json:"place_visibility,omitempty"`
}
type orgUserOption struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Avatar   string `json:"avatar"`
	Status   string `json:"status"`
}
type publicPlaceView struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Place  Place  `json:"place"`
}
type orgView struct {
	ID      int          `json:"id"`
	Name    string       `json:"name"`
	Owner   int          `json:"owner"`
	Role    string       `json:"role"`
	Members []memberView `json:"members"`
}
type eventParticipantView struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}
type eventView struct {
	ID           int                    `json:"id"`
	Org          int                    `json:"org"`
	Title        string                 `json:"title"`
	Owner        int                    `json:"owner"`
	Starts       string                 `json:"starts"`
	Visibility   string                 `json:"visibility"`
	Count        int                    `json:"count"`
	Participants []eventParticipantView `json:"participants"`
}
type publicEventView struct {
	ID               int    `json:"id"`
	Title            string `json:"title"`
	Starts           string `json:"starts"`
	Location         string `json:"location"`
	Details          string `json:"details"`
	Contact          string `json:"contact"`
	OrganizerName    string `json:"organizer_name"`
	OrganizationName string `json:"organization_name"`
}

func decodePlaces(raw string) []Place {
	places := []Place{}
	_ = json.Unmarshal([]byte(raw), &places)
	if places == nil {
		places = []Place{}
	}
	return places
}
func decodeCaps(raw string) map[string]int {
	caps := map[string]int{}
	_ = json.Unmarshal([]byte(raw), &caps)
	return caps
}

func normalizeEventPresentation(visibility, details, location, contact string) (string, string, string, string, error) {
	normalized, ok := parseEventVisibility(visibility)
	if !ok {
		return "", "", "", "", bad("活动公开范围无效")
	}
	details = strings.TrimSpace(details)
	location = strings.TrimSpace(location)
	contact = strings.TrimSpace(contact)
	if len([]rune(details)) > 2000 {
		return "", "", "", "", bad("活动详情限 2000 字")
	}
	if len([]rune(location)) > 120 {
		return "", "", "", "", bad("活动地点限 120 字")
	}
	if len([]rune(contact)) > 120 {
		return "", "", "", "", bad("联系方式限 120 字")
	}
	if normalized == eventVisibilityPublic {
		if details == "" {
			return "", "", "", "", bad("公开活动请填写活动详情")
		}
		if location == "" {
			return "", "", "", "", bad("公开活动请填写活动地点")
		}
		if contact == "" {
			return "", "", "", "", bad("公开活动请填写组织者联系方式")
		}
	}
	return normalized, details, location, contact, nil
}

func (a *app) publicEventViews(records []EventRow) ([]publicEventView, error) {
	views := make([]publicEventView, 0, len(records))
	if len(records) == 0 {
		return views, nil
	}
	ownerIDs := make([]int, 0, len(records))
	orgIDs := make([]int, 0, len(records))
	seenOwners := map[int]bool{}
	seenOrgs := map[int]bool{}
	for _, record := range records {
		if !seenOwners[record.Owner] {
			seenOwners[record.Owner] = true
			ownerIDs = append(ownerIDs, record.Owner)
		}
		if record.Org > 0 && !seenOrgs[record.Org] {
			seenOrgs[record.Org] = true
			orgIDs = append(orgIDs, record.Org)
		}
	}
	var users []User
	if err := a.db.Select("id", "name").Where("id IN ?", ownerIDs).Find(&users).Error; err != nil {
		return nil, err
	}
	userNames := make(map[int]string, len(users))
	for _, user := range users {
		userNames[user.ID] = user.Name
	}
	var orgs []Organization
	if err := a.db.Select("id", "name").Where("id IN ?", orgIDs).Find(&orgs).Error; err != nil {
		return nil, err
	}
	orgNames := map[int]string{dissolvedOrgID: "原组织已解散"}
	for _, org := range orgs {
		orgNames[org.ID] = org.Name
	}
	for _, record := range records {
		views = append(views, publicEventView{
			ID:               record.ID,
			Title:            record.Title,
			Starts:           record.Starts,
			Location:         record.Location,
			Details:          record.Details,
			Contact:          record.Contact,
			OrganizerName:    userNames[record.Owner],
			OrganizationName: orgNames[record.Org],
		})
	}
	return views, nil
}

func (a *app) listPublicEvents() ([]publicEventView, error) {
	var records []EventRow
	if err := a.db.Where("visibility = ?", eventVisibilityPublic).Order("id DESC").Find(&records).Error; err != nil {
		return nil, err
	}
	return a.publicEventViews(records)
}

func (a *app) publicEvent(id int) (publicEventView, error) {
	var record EventRow
	if err := a.db.Where("id = ? AND visibility = ?", id, eventVisibilityPublic).First(&record).Error; err != nil {
		return publicEventView{}, err
	}
	views, err := a.publicEventViews([]EventRow{record})
	if err != nil {
		return publicEventView{}, err
	}
	return views[0], nil
}

func (a *app) publicEvents(_ *http.Request, _ actor) (any, error) {
	return a.listPublicEvents()
}

func (a *app) publicEventDetail(r *http.Request, _ actor) (any, error) {
	return a.publicEvent(integer(r.PathValue("id")))
}

func (a *app) eventParticipants(eventID int) ([]eventParticipantView, error) {
	participants := []eventParticipantView{}
	err := a.db.Table("users").
		Select("users.id, users.name, users.avatar").
		Joins("JOIN guests ON guests.uid = users.id").
		Where("guests.event = ?", eventID).
		Order("guests.uid").
		Scan(&participants).Error
	return participants, err
}

func (a *app) state(_ *http.Request, u actor) (any, error) {
	users := []userView{}
	query := a.db.Order("id")
	if !u.Admin {
		query = query.Where("id = ?", u.ID)
	}
	var records []User
	if err := query.Find(&records).Error; err != nil {
		return nil, err
	}
	day := today()
	needsPasswordSetup := false
	for _, user := range records {
		email := ""
		if user.Email != nil {
			email = *user.Email
		}
		if user.ID == u.ID {
			needsPasswordSetup = email != "" && user.Password == "" && !user.PasswordSetupSeen
		}
		view := userView{
			ID:                       user.ID,
			Name:                     user.Name,
			Username:                 user.Username,
			Avatar:                   user.Avatar,
			Email:                    email,
			Places:                   decodePlaces(user.Places),
			Intercity:                user.Intercity.withDefaults(IntercityPreferences{}),
			PlaceVisibility:          normalizePlaceVisibility(user.PlaceVisibility),
			OrgInviteMode:            normalizeOrgInviteMode(user.OrgInviteMode),
			FriendRequestMode:        normalizeFriendRequestMode(user.FriendRequestMode),
			FriendPlaceVisible:       friendPlaceVisibleToFriends(user),
			DefaultGuestEditPlaces:   user.DefaultGuestEditPlaces,
			DefaultGuestRemoveGuests: user.DefaultGuestRemoveGuests,
			Quota:                    user.Quota,
			Caps:                     decodeCaps(user.Caps),
			Usage:                    map[string]int{},
		}
		var usages []DailyUsage
		a.db.Where("uid = ? AND day = ?", user.ID, day).Find(&usages)
		for _, item := range usages {
			view.Usage[item.Model] = item.Count
		}
		users = append(users, view)
	}
	orgs := []Organization{}
	if err := a.db.Order("id").Find(&orgs).Error; err != nil {
		return nil, err
	}
	orgViews := []orgView{}
	for _, org := range orgs {
		var mine Membership
		err := a.db.Where("org = ? AND uid = ?", org.ID, u.ID).First(&mine).Error
		role := mine.Role
		if !u.Admin && errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if u.Admin {
			role = membershipAdmin
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		view := orgView{ID: org.ID, Name: org.Name, Owner: org.Owner, Role: role, Members: []memberView{}}
		var members []Membership
		a.db.Where("org = ?", org.ID).Order("uid").Find(&members)
		for _, member := range members {
			if !u.Admin && (role == membershipPending || role == membershipInvited) {
				continue
			}
			if !activeMembershipRole(member.Role) && !u.Admin && role != membershipAdmin {
				continue
			}
			var user User
			if a.db.Select("id", "name", "username", "avatar", "places", "place_visibility").First(&user, member.UID).Error != nil {
				continue
			}
			item := memberView{ID: user.ID, Name: user.Name, Username: user.Username, Avatar: user.Avatar, Role: member.Role}
			if activeMembershipRole(member.Role) {
				places := decodePlaces(user.Places)
				item.HasPlace = len(places) > 0
				item.PlaceVisibility = normalizePlaceVisibility(user.PlaceVisibility)
				if item.HasPlace && (u.Admin || user.ID == u.ID || item.PlaceVisibility == placeVisibilityOrg || item.PlaceVisibility == placeVisibilityPublic) {
					place := places[0]
					item.Place = &place
				}
			}
			view.Members = append(view.Members, item)
		}
		orgViews = append(orgViews, view)
	}
	publicPlaces := []publicPlaceView{}
	var publicUsers []User
	if err := a.db.Select("id", "name", "avatar", "places", "place_visibility").
		Where("place_visibility = ?", placeVisibilityPublic).
		Order("id").
		Find(&publicUsers).Error; err != nil {
		return nil, err
	}
	for _, user := range publicUsers {
		places := decodePlaces(user.Places)
		if len(places) > 0 {
			publicPlaces = append(publicPlaces, publicPlaceView{ID: user.ID, Name: user.Name, Avatar: user.Avatar, Place: places[0]})
		}
	}
	var events []EventRow
	if err := a.db.Order("id DESC").Find(&events).Error; err != nil {
		return nil, err
	}
	eventViews := []eventView{}
	for _, event := range events {
		participants, err := a.eventParticipants(event.ID)
		if err != nil {
			return nil, err
		}
		participating := slices.ContainsFunc(participants, func(p eventParticipantView) bool { return p.ID == u.ID })
		if event.Owner != u.ID && !participating && (event.Org == 0 || !u.Admin) {
			continue
		}
		eventViews = append(eventViews, eventView{
			ID: event.ID, Org: event.Org, Title: event.Title, Owner: event.Owner, Starts: event.Starts,
			Visibility: normalizeEventVisibility(event.Visibility), Count: len(participants), Participants: participants,
		})
	}
	publicEvents, err := a.listPublicEvents()
	if err != nil {
		return nil, err
	}
	friends, friendRequests, err := a.friendState(u.ID)
	if err != nil {
		return nil, err
	}
	settings, err := a.settings()
	if err != nil {
		return nil, err
	}
	settings.Key = ""
	if !u.Admin {
		settings.URL = ""
	}
	return object{
		"uid":                  u.ID,
		"admin":                u.Admin,
		"needs_password_setup": needsPasswordSetup,
		"users":                users,
		"orgs":                 orgViews,
		"events":               eventViews,
		"public_events":        publicEvents,
		"public_places":        publicPlaces,
		"friends":              friends,
		"friend_requests":      friendRequests,
		"ai":                   settings,
	}, nil
}

func (a *app) org(r *http.Request, u actor) (any, error) {
	var in struct {
		Action, Name, Invite, Username string
		Org, User                      int
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	out := object{}
	err := a.transaction(func(tx *gorm.DB) error {
		switch in.Action {
		case "create":
			name := strings.TrimSpace(in.Name)
			if !valid(name, 40) {
				return bad("组织名限 1–40 个字")
			}
			org := Organization{Name: name, Owner: u.ID}
			if err := tx.Create(&org).Error; err != nil {
				if errors.Is(err, gorm.ErrDuplicatedKey) {
					return bad("组织名已被占用")
				}
				return err
			}
			out["org"] = org.ID
			return tx.Create(&Membership{Org: org.ID, UID: u.ID, Role: membershipAdmin}).Error
		case "join":
			id, err := joinInvite(tx, u.ID, in.Invite)
			out["org"] = id
			return err
		case "apply":
			var org Organization
			err := lock(tx).Where("id = ? OR name = ?", in.Org, strings.TrimSpace(in.Name)).Order("id DESC").First(&org).Error
			if err != nil {
				return err
			}
			var member Membership
			err = tx.Where("org = ? AND uid = ?", org.ID, u.ID).First(&member).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				err = tx.Create(&Membership{Org: org.ID, UID: u.ID, Role: membershipPending}).Error
			} else if err == nil && member.Role == membershipInvited {
				err = tx.Model(&Membership{}).Where("org = ? AND uid = ?", org.ID, u.ID).Update("role", membershipMember).Error
			}
			out["org"] = org.ID
			return err
		case "accept_invite":
			result := tx.Model(&Membership{}).
				Where("org = ? AND uid = ? AND role = ?", in.Org, u.ID, membershipInvited).
				Update("role", membershipMember)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return bad("邀请已失效")
			}
			out["org"] = in.Org
			return nil
		case "decline_invite":
			result := tx.Where("org = ? AND uid = ? AND role = ?", in.Org, u.ID, membershipInvited).Delete(&Membership{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return bad("邀请已失效")
			}
			return nil
		}
		var org Organization
		if err := lock(tx).First(&org, in.Org).Error; err != nil {
			return err
		}
		if in.Action == "delete" {
			if org.Owner != u.ID && !u.Admin {
				return forbidden
			}
			if err := tx.Model(&EventRow{}).Where("org = ?", org.ID).Updates(map[string]any{
				"org": dissolvedOrgID, "revision": gorm.Expr("revision + 1"),
			}).Error; err != nil {
				return err
			}
			if err := tx.Where("org = ?", org.ID).Delete(&Membership{}).Error; err != nil {
				return err
			}
			return tx.Where("id = ?", org.ID).Delete(&Organization{}).Error
		}
		var membership Membership
		err := tx.Where("org = ? AND uid = ?", in.Org, u.ID).First(&membership).Error
		manager := u.Admin || err == nil && membership.Role == membershipAdmin
		if !manager {
			return forbidden
		}
		switch in.Action {
		case "rename":
			name := strings.TrimSpace(in.Name)
			if !valid(name, 40) {
				return bad("组织名限 1–40 个字")
			}
			if err := tx.Model(&Organization{}).Where("id = ?", in.Org).Update("name", name).Error; err != nil {
				if errors.Is(err, gorm.ErrDuplicatedKey) {
					return bad("组织名已被占用")
				}
				return err
			}
			return nil
		case "invite":
			code := token()
			out["invite"] = code
			out["expires"] = time.Now().Add(7 * 24 * time.Hour).Unix()
			return tx.Model(&Organization{}).Where("id = ?", in.Org).Updates(map[string]any{"invite": digest(code), "expires": time.Now().Unix() + 604800}).Error
		case "find_user":
			username := strings.TrimSpace(in.Username)
			if !valid(username, 64) {
				return bad("请输入用户名关键字")
			}
			term := strings.ToLower(username)
			escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
			like := "%" + escaped + "%"
			var targets []User
			err := tx.Select("id", "name", "username", "avatar").
				Where(`LOWER(username) LIKE ? ESCAPE '\' OR LOWER(name) LIKE ? ESCAPE '\'`, like, like).
				Order(clause.Expr{
					SQL: `CASE
						WHEN LOWER(username) = ? THEN 0
						WHEN LOWER(name) = ? THEN 0
						WHEN LOWER(username) LIKE ? ESCAPE '\' THEN 1
						WHEN LOWER(name) LIKE ? ESCAPE '\' THEN 1
						ELSE 2 END`,
					Vars:               []any{term, term, escaped + "%", escaped + "%"},
					WithoutParentheses: true,
				}).
				Order("username").
				Limit(12).
				Find(&targets).Error
			if err != nil {
				return err
			}
			ids := make([]int, 0, len(targets))
			for _, target := range targets {
				ids = append(ids, target.ID)
			}
			statuses := map[int]string{}
			if len(ids) > 0 {
				var memberships []Membership
				if err := tx.Where("org = ? AND uid IN ?", in.Org, ids).Find(&memberships).Error; err != nil {
					return err
				}
				for _, existing := range memberships {
					if activeMembershipRole(existing.Role) {
						statuses[existing.UID] = membershipMember
					} else {
						statuses[existing.UID] = existing.Role
					}
				}
			}
			users := make([]orgUserOption, 0, len(targets))
			for _, target := range targets {
				users = append(users, orgUserOption{
					ID:       target.ID,
					Name:     target.Name,
					Username: target.Username,
					Avatar:   target.Avatar,
					Status:   statuses[target.ID],
				})
			}
			out["users"] = users
			return nil
		case "invite_user":
			var target User
			var err error
			if in.User > 0 {
				err = lock(tx).Select("id", "name", "org_invite_mode").First(&target, in.User).Error
			} else {
				username := strings.TrimSpace(in.Username)
				if !valid(username, 64) {
					return bad("请选择要邀请的用户")
				}
				term := strings.ToLower(username)
				err = lock(tx).Select("id", "name", "org_invite_mode").
					Where("LOWER(username) = ? OR LOWER(name) = ?", term, term).
					Order(clause.Expr{
						SQL:                `CASE WHEN LOWER(username) = ? THEN 0 ELSE 1 END`,
						Vars:               []any{term},
						WithoutParentheses: true,
					}).
					First(&target).Error
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return bad("没有找到这个用户")
			}
			if err != nil {
				return err
			}
			var existing Membership
			err = lock(tx).Where("org = ? AND uid = ?", in.Org, target.ID).First(&existing).Error
			if err == nil {
				switch {
				case activeMembershipRole(existing.Role):
					return bad("该用户已在组织中")
				case existing.Role == membershipPending:
					return bad("该用户已提交加入申请，请在加入申请中处理")
				case existing.Role == membershipInvited:
					return bad("已向该用户发出邀请，等待对方确认")
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			role := membershipMember
			joined := true
			if normalizeOrgInviteMode(target.OrgInviteMode) == orgInviteApproval {
				role = membershipInvited
				joined = false
			}
			if err := tx.Create(&Membership{Org: in.Org, UID: target.ID, Role: role}).Error; err != nil {
				if errors.Is(err, gorm.ErrDuplicatedKey) {
					return bad("该用户已有组织关系，请刷新后重试")
				}
				return err
			}
			out["user"] = target.ID
			out["name"] = target.Name
			out["status"] = role
			out["joined"] = joined
			return nil
		case "approve":
			return tx.Model(&Membership{}).Where("org = ? AND uid = ? AND role = ?", in.Org, in.User, membershipPending).Update("role", membershipMember).Error
		case "reject":
			return tx.Where("org = ? AND uid = ? AND role = ?", in.Org, in.User, membershipPending).Delete(&Membership{}).Error
		case "cancel_invite":
			return tx.Where("org = ? AND uid = ? AND role = ?", in.Org, in.User, membershipInvited).Delete(&Membership{}).Error
		case "promote", "demote":
			if !u.Admin && (org.Owner != u.ID || org.Owner == in.User) {
				return forbidden
			}
			role := membershipAdmin
			if in.Action == "demote" {
				role = membershipMember
			}
			return tx.Model(&Membership{}).
				Where("org = ? AND uid = ? AND role IN ?", in.Org, in.User, []string{membershipMember, membershipAdmin}).
				Update("role", role).Error
		case "remove":
			var target Membership
			err := lock(tx).Where("org = ? AND uid = ?", in.Org, in.User).First(&target).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return bad("该用户不是组织成员")
			}
			if err != nil {
				return err
			}
			if !activeMembershipRole(target.Role) {
				return bad("该用户不是组织成员")
			}
			if !u.Admin {
				if target.UID == u.ID {
					return bad("不能移除自己")
				}
				if target.UID == org.Owner || (org.Owner != u.ID && target.Role == membershipAdmin) {
					return forbidden
				}
			}
			result := tx.Where("org = ? AND uid = ? AND role IN ?", in.Org, in.User, []string{membershipMember, membershipAdmin}).
				Delete(&Membership{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return bad("该用户不是组织成员")
			}
			return nil
		default:
			return bad("无效操作")
		}
	})
	return out, err
}

func insertGuest(tx *gorm.DB, event, uid int) error {
	var user User
	if err := tx.Select("id", "places").First(&user, uid).Error; err != nil {
		return err
	}
	place := Place{Mode: "transit"}
	if places := decodePlaces(user.Places); len(places) > 0 {
		place = places[0]
	}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&EventGuest{Event: event, UID: uid, Place: encode(place)})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return bad("参与人必须是组织成员，且不能重复添加")
	}
	return nil
}

func addGuest(tx *gorm.DB, event, org, uid int) error {
	var membership Membership
	err := tx.Where("org = ? AND uid = ? AND role IN ?", org, uid, []string{membershipMember, membershipAdmin}).First(&membership).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bad("参与人必须是组织成员，且不能重复添加")
	}
	if err != nil {
		return err
	}
	return insertGuest(tx, event, uid)
}

func sameLocation(a, b string) bool {
	x1, y1, ok1 := coordinates(a)
	x2, y2, ok2 := coordinates(b)
	return ok1 && ok2 && x1 == x2 && y1 == y2
}

// 仅补全空位置。跨城偏好在读取活动时合并，这里通知继承了变更项的活动。
func syncGuestDefaults(tx *gorm.DB, uid int, places []Place, previous IntercityPreferences, next *IntercityPreferences) error {
	if len(places) == 0 && (next == nil || previous == *next) {
		return nil
	}
	var guests []EventGuest
	if err := lock(tx).Where("uid = ?", uid).Find(&guests).Error; err != nil {
		return err
	}
	eventIDs := []int{}
	for _, guest := range guests {
		var current Place
		if err := json.Unmarshal([]byte(guest.Place), &current); err != nil {
			current = Place{}
		}
		if _, _, ok := coordinates(current.Location); ok || len(places) == 0 {
			if next != nil && canTakeIntercity(current) && guest.Intercity.withDefaults(previous) != guest.Intercity.withDefaults(*next) {
				eventIDs = append(eventIDs, guest.Event)
			}
			continue
		}
		result := tx.Model(&EventGuest{}).Where("event = ? AND uid = ?", guest.Event, uid).Update("place", encode(places[0]))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected > 0 {
			eventIDs = append(eventIDs, guest.Event)
		}
	}
	return bumpGuestRevision(tx, eventIDs...)
}

// 版本号用于通知其他成员和拦截在途计算，已保存方案是否过期由出行信息决定。
func bumpGuestRevision(tx *gorm.DB, eventIDs ...int) error {
	if len(eventIDs) == 0 {
		return nil
	}
	return tx.Model(&EventRow{}).Where("id IN ?", eventIDs).Updates(map[string]any{
		"revision": gorm.Expr("revision + 1"), "guest_revision": gorm.Expr("guest_revision + 1"),
	}).Error
}

func friendEventParticipants(tx *gorm.DB, owner int, requested []int) ([]User, error) {
	seen := map[int]bool{owner: true}
	friendIDs := make([]int, 0, len(requested))
	for _, id := range requested {
		if seen[id] {
			continue
		}
		seen[id] = true
		friendIDs = append(friendIDs, id)
	}
	if len(friendIDs) == 0 {
		return nil, bad("请至少选择一位好友")
	}
	for _, id := range friendIDs {
		friendship, err := friendshipBetween(lock(tx), owner, id)
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && friendship.Status != friendshipAccepted {
			return nil, bad("只能选择已经成为好友的用户")
		}
		if err != nil {
			return nil, err
		}
	}
	ids := append([]int{owner}, friendIDs...)
	var users []User
	if err := tx.Select("id", "name", "username", "places").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	usersByID := make(map[int]User, len(users))
	for _, user := range users {
		usersByID[user.ID] = user
	}
	ordered := make([]User, 0, len(ids))
	for _, id := range ids {
		user, ok := usersByID[id]
		if !ok {
			return nil, bad("所选好友不存在或已失效")
		}
		ordered = append(ordered, user)
	}
	return ordered, nil
}

func createFriendOrganization(tx *gorm.DB, owner int, participants []User) (Organization, error) {
	usernames := make([]string, 0, len(participants))
	for _, participant := range participants {
		usernames = append(usernames, participant.Username)
	}
	base := []rune(strings.Join(usernames, "、"))
	if len(base) == 0 || len(base) > 255 {
		return Organization{}, bad("一起发起的好友较多，自动组织名超过 255 字，请减少选择的好友")
	}
	for suffix := 1; suffix <= 9999; suffix++ {
		name := string(base)
		if suffix > 1 {
			marker := []rune(fmt.Sprintf("（%d）", suffix))
			if len(marker) >= 255 {
				return Organization{}, bad("无法生成可用的组织名")
			}
			prefix := base
			if len(prefix)+len(marker) > 255 {
				prefix = prefix[:255-len(marker)]
			}
			name = string(prefix) + string(marker)
		}
		org := Organization{Name: name, Owner: owner}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&org)
		if result.Error != nil {
			return Organization{}, result.Error
		}
		if result.RowsAffected == 1 {
			return org, nil
		}
	}
	return Organization{}, bad("同名组织过多，请先修改已有组织名")
}

func (a *app) newEvent(r *http.Request, u actor) (any, error) {
	var in struct {
		Org               int
		Title, Starts     string
		Visibility        string
		Details, Location string
		Contact           string
		Guests            []int
		Friends           []int
		OwnerParticipates *bool
		AllowGuestSetPlan *bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !valid(in.Title, 60) {
		return nil, bad("请填写活动名称，限 60 字")
	}
	if in.Starts != "" {
		if _, err := time.Parse("2006-01-02T15:04", in.Starts); err != nil {
			return nil, bad("请检查活动时间")
		}
	}
	visibility, details, location, contact, err := normalizeEventPresentation(in.Visibility, in.Details, in.Location, in.Contact)
	if err != nil {
		return nil, err
	}
	// 旧客户端未传此字段时，发起人仍默认参加。
	includeOwner := in.OwnerParticipates == nil || *in.OwnerParticipates
	var owner User
	if err := a.db.Select("default_guest_edit_places", "default_guest_remove_guests").First(&owner, u.ID).Error; err != nil {
		return 0, err
	}
	event := EventRow{
		Org: in.Org, Title: strings.TrimSpace(in.Title), Owner: u.ID, Starts: in.Starts,
		Visibility: visibility, Details: details, Location: location, Contact: contact,
		AllowGuestSetPlan:      in.AllowGuestSetPlan,
		AllowGuestEditPlaces:   &owner.DefaultGuestEditPlaces,
		AllowGuestRemoveGuests: owner.DefaultGuestRemoveGuests,
	}
	err = a.transaction(func(tx *gorm.DB) error {
		if in.Org == 0 {
			requestedFriends := in.Friends
			if len(requestedFriends) == 0 {
				requestedFriends = in.Guests
			}
			participants, err := friendEventParticipants(tx, u.ID, requestedFriends)
			if err != nil {
				return err
			}
			if len(participants) > 2 {
				org, err := createFriendOrganization(tx, u.ID, participants)
				if err != nil {
					return err
				}
				event.Org = org.ID
				if err := tx.Create(&Membership{Org: org.ID, UID: u.ID, Role: membershipAdmin}).Error; err != nil {
					return err
				}
				for _, participant := range participants[1:] {
					if err := tx.Create(&Membership{Org: org.ID, UID: participant.ID, Role: membershipMember}).Error; err != nil {
						return err
					}
				}
			}
			if err := tx.Create(&event).Error; err != nil {
				return err
			}
			for _, participant := range participants {
				if participant.ID == u.ID && !includeOwner {
					continue
				}
				if err := insertGuest(tx, event.ID, participant.ID); err != nil {
					return err
				}
			}
			return nil
		}
		var org Organization
		if err := lock(tx).First(&org, in.Org).Error; err != nil {
			return err
		}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
		var member Membership
		err := tx.Where("org = ? AND uid = ? AND role IN ?", in.Org, u.ID, []string{membershipMember, membershipAdmin}).First(&member).Error
		memberExists := err == nil
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if !memberExists && !u.Admin {
			return forbidden
		}
		guests := slices.DeleteFunc(in.Guests, func(id int) bool { return id == u.ID })
		if memberExists && includeOwner {
			guests = append(guests, u.ID)
		}
		if len(guests) == 0 {
			return bad("请至少选择一位参与人")
		}
		for _, uid := range guests {
			if err := addGuest(tx, event.ID, in.Org, uid); err != nil {
				return err
			}
		}
		return nil
	})
	return event.ID, err
}

func (a *app) deleteEvent(r *http.Request, u actor) (any, error) {
	id := integer(r.PathValue("id"))
	err := a.transaction(func(tx *gorm.DB) error {
		event, _, err := eventForUser(tx, id, u, true)
		if err != nil {
			return err
		}
		if event.Owner != u.ID {
			return forbidden
		}
		plans := tx.Model(&EventPlan{}).Select("id").Where("event = ?", id)
		if err := tx.Where("plan IN (?)", plans).Delete(&PlanSort{}).Error; err != nil {
			return err
		}
		for _, model := range []any{&ChatLog{}, &EventViewState{}, &EventPlan{}, &EventGuest{}} {
			if err := tx.Where("event = ?", id).Delete(model).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ?", id).Delete(&EventRow{}).Error
	})
	return true, err
}

func (a *app) updateEventVisibility(r *http.Request, u actor) (any, error) {
	var in struct {
		Visibility        string
		Details, Location string
		Contact           string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	visibility, details, location, contact, err := normalizeEventPresentation(in.Visibility, in.Details, in.Location, in.Contact)
	if err != nil {
		return nil, err
	}
	var record EventRow
	if err := a.db.First(&record, integer(r.PathValue("id"))).Error; err != nil {
		return nil, err
	}
	if record.Owner != u.ID {
		if record.Org == 0 {
			if _, err := eventPermissions(a.db, record, u); err != nil {
				return nil, err
			}
		}
		if record.Org == 0 || !u.Admin {
			return nil, forbidden
		}
	}
	if err := a.db.Model(&record).Updates(map[string]any{
		"revision":   gorm.Expr("revision + 1"),
		"visibility": visibility,
		"details":    details,
		"location":   location,
		"contact":    contact,
	}).Error; err != nil {
		return nil, err
	}
	return true, nil
}

type Guest struct {
	ID        int
	Name      string
	Avatar    string
	Place     Place
	Intercity IntercityPreferences
	defaults  IntercityPreferences
}

type guestWithDefaults struct {
	EventGuest
	Defaults IntercityPreferences `gorm:"embedded;embeddedPrefix:default_"`
}

func guestsWithDefaults(db *gorm.DB) *gorm.DB {
	return db.Table("guests").
		Select("guests.*, users.intercity_mode AS default_intercity_mode, users.transfer_mode AS default_transfer_mode").
		Joins("LEFT JOIN users ON users.id = guests.uid")
}

func loadEventGuests(db *gorm.DB, id int) ([]Guest, error) {
	var rows []guestWithDefaults
	if err := guestsWithDefaults(db).Where("guests.event = ?", id).Order("guests.uid").Scan(&rows).Error; err != nil {
		return nil, err
	}
	guests := make([]Guest, len(rows))
	for i, row := range rows {
		guests[i] = Guest{ID: row.UID, Intercity: row.Intercity, defaults: row.Defaults}
		_ = json.Unmarshal([]byte(row.Place), &guests[i].Place)
	}
	return guests, nil
}

type ChatView struct {
	Local      bool     `json:"local,omitempty"`
	LocalID    string   `json:"localId,omitempty"`
	Plan       int      `json:"plan"`
	Intent     string   `json:"intent,omitempty"`
	VenueOrder []string `json:"venueOrder,omitempty"`
	Followups  []string `json:"followups,omitempty"`
	ID         int      `json:"id"`
	UID        int      `json:"uid"`
	Avatar     string   `json:"avatar"`
	Name       string   `json:"name"`
	Question   string   `json:"question"`
	Answer     string   `json:"answer"`
	Model      string   `json:"model"`
	Time       int64    `json:"time"`
}
type PlanView struct {
	ID      int                  `json:"ID"`
	Stale   bool                 `json:"Stale"`
	Creator eventParticipantView `json:"Creator"`
	Options Options              `json:"Options"`
	Preview string               `json:"Preview"`
	Title   string               `json:"Title"`
	Count   int                  `json:"Count"`
	Created int64                `json:"Created"`
	Updated int64                `json:"Updated"`
}
type Event struct {
	Preferences            map[string]string `json:"Preferences,omitempty"`
	guestRevision          int
	ID                     int        `json:"ID"`
	Org                    int        `json:"Org"`
	Owner                  int        `json:"Owner"`
	Revision               int        `json:"Revision"`
	Title                  string     `json:"Title"`
	Starts                 string     `json:"Starts"`
	Visibility             string     `json:"Visibility"`
	Details                string     `json:"Details"`
	Location               string     `json:"Location"`
	Contact                string     `json:"Contact"`
	Guests                 []Guest    `json:"Guests"`
	Result                 *Result    `json:"Result"`
	ActivePlan             int        `json:"ActivePlan"` // 本人正在查看的方案
	Sort                   string     `json:"Sort"`
	CurrentPlan            int        `json:"CurrentPlan"` // 活动共同选定的方案
	CanSetCurrentPlan      bool       `json:"CanSetCurrentPlan"`
	AllowGuestEditPlaces   bool       `json:"AllowGuestEditPlaces"`
	CanEditOthersPlaces    bool       `json:"CanEditOthersPlaces"`
	AllowGuestRemoveGuests bool       `json:"AllowGuestRemoveGuests"`
	CanRemoveGuests        bool       `json:"CanRemoveGuests"`
	Plans                  []PlanView `json:"Plans"`
	Stale                  bool       `json:"Stale"`
	Chats                  []ChatView `json:"Chats"`
}

func (a *app) loadEvent(id int, u actor) (Event, error) {
	record, canSet, err := eventForUser(a.db, id, u, false)
	if err != nil {
		return Event{}, err
	}
	event := Event{
		ID: record.ID, Org: record.Org, Owner: record.Owner, Revision: record.Revision, Title: record.Title,
		Starts: record.Starts, Visibility: normalizeEventVisibility(record.Visibility), Details: record.Details,
		Location: record.Location, Contact: record.Contact, Stale: record.Stale,
		guestRevision: record.GuestRevision, CurrentPlan: record.ActivePlan, CanSetCurrentPlan: canSet,
		AllowGuestEditPlaces:   record.AllowGuestEditPlaces == nil || *record.AllowGuestEditPlaces,
		AllowGuestRemoveGuests: record.AllowGuestRemoveGuests,
	}
	canEditOthers, err := canEditOthersPlaces(a.db, record, u)
	if err != nil {
		return event, err
	}
	event.CanEditOthersPlaces = canEditOthers
	canRemove, err := canRemoveGuests(a.db, record, u)
	if err != nil {
		return event, err
	}
	event.CanRemoveGuests = canRemove
	var plans []EventPlan
	if err := a.db.Where("event = ?", id).Order("created DESC, id DESC").Find(&plans).Error; err != nil {
		return event, err
	}
	event.Guests, err = loadEventGuests(a.db, id)
	if err != nil {
		return event, err
	}
	if err := a.loadPlans(&event, record, plans, u.ID); err != nil {
		return event, err
	}
	var chats []ChatLog
	if event.ActivePlan > 0 {
		if err := a.db.Where("event = ? AND plan = ?", id, event.ActivePlan).Order("id DESC").Find(&chats).Error; err != nil {
			return event, err
		}
	}

	// 方案和讨论也可能来自未列入参与人名单的组织活动管理员。
	ids := make([]int, 0, len(event.Guests)+len(plans)+len(chats))
	for _, guest := range event.Guests {
		ids = append(ids, guest.ID)
	}
	for _, plan := range plans {
		ids = append(ids, plan.Creator)
	}
	for _, chat := range chats {
		ids = append(ids, chat.UID)
	}
	var users []eventParticipantView
	if err := a.db.Model(&User{}).Select("id", "name", "avatar").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return event, err
	}
	people := make(map[int]eventParticipantView, len(users))
	for _, user := range users {
		people[user.ID] = user
	}
	for i, guest := range event.Guests {
		user, ok := people[guest.ID]
		if !ok {
			return event, gorm.ErrRecordNotFound
		}
		event.Guests[i].Name = user.Name
		event.Guests[i].Avatar = user.Avatar
	}
	for i, plan := range event.Plans {
		if creator, ok := people[plan.Creator.ID]; ok {
			event.Plans[i].Creator = creator
		}
	}
	event.Chats = chatViews(chats, people)
	return event, nil
}

func chatViews(chats []ChatLog, people map[int]eventParticipantView) []ChatView {
	views := make([]ChatView, 0, len(chats))
	for _, chat := range slices.Backward(chats) {
		user := people[chat.UID]
		var order, followups []string
		_ = json.Unmarshal([]byte(chat.VenueOrder), &order)
		_ = json.Unmarshal([]byte(chat.Followups), &followups)
		views = append(views, ChatView{
			Local: chat.LocalID != "", LocalID: chat.LocalID,
			ID: chat.ID, UID: chat.UID, Name: user.Name, Avatar: user.Avatar, Plan: chat.Plan,
			Intent: chat.Intent, VenueOrder: order, Followups: followups,
			Question: chat.Question, Answer: chat.Answer, Model: chat.Model, Time: chat.Created,
		})
	}
	return views
}

func (a *app) event(r *http.Request, u actor) (any, error) {
	id := integer(r.PathValue("id"))
	if since := r.URL.Query().Get("revision"); since != "" {
		var record EventRow
		if err := a.db.Select("id", "org", "owner", "revision").First(&record, id).Error; err != nil {
			return nil, err
		}
		if record.Revision == integer(since) {
			_, err := eventPermissions(a.db, record, u)
			return nil, err
		}
	}
	return a.loadEvent(id, u)
}
func (a *app) selectPlan(r *http.Request, u actor) (any, error) {
	var in struct {
		Plan       int
		Sort       string
		SetCurrent bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Sort != "" && !validSort(in.Sort) {
		return nil, bad("排序方式无效")
	}
	if in.Plan < 0 || in.Plan == 0 && (in.Sort == "" || in.SetCurrent) {
		return nil, bad("请选择方案")
	}
	id := integer(r.PathValue("id"))
	// 兼容只提交排序的旧客户端。
	if in.Plan == 0 {
		event, err := a.loadEvent(id, u)
		if err != nil {
			return nil, err
		}
		in.Plan = event.ActivePlan
	}
	err := a.transaction(func(tx *gorm.DB) error {
		_, canSet, err := eventForUser(tx, id, u, true)
		if err != nil {
			return err
		}
		if in.SetCurrent && !canSet {
			return forbidden
		}
		plan, err := findEventPlan(tx, id, in.Plan)
		if err != nil {
			return err
		}
		if in.SetCurrent {
			return tx.Model(&EventRow{}).Where("id = ?", id).Updates(map[string]any{
				"active_plan": plan.ID, "result": plan.Result, "revision": gorm.Expr("revision + 1"),
			}).Error
		}
		return saveEventView(tx, EventViewState{Event: id, UID: u.ID, Plan: in.Plan}, in.Sort)
	})
	if err != nil {
		return nil, err
	}
	return a.loadEvent(id, u)
}
func (a *app) guest(r *http.Request, u actor) (any, error) {
	var in struct {
		User      int
		Place     *Place
		Intercity *IntercityPreferences
		Remove    bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return true, a.transaction(func(tx *gorm.DB) error {
		event, _, err := eventForUser(tx, integer(r.PathValue("id")), u, true)
		if err != nil {
			return err
		}
		if in.Remove {
			allowed, err := canRemoveGuests(tx, event, u)
			if err != nil {
				return err
			}
			if !allowed {
				return forbidden
			}
			// 发起人不是参与人身份，移除后仍能访问活动却不再计入出发位置。
			if in.User == event.Owner {
				return bad("不能移除活动发起人")
			}
			result := tx.Where("event = ? AND uid = ?", event.ID, in.User).Delete(&EventGuest{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			return bumpGuestRevision(tx, event.ID)
		}
		if in.Place == nil {
			if event.Org <= 0 || (!u.Admin && event.Owner != u.ID) {
				return forbidden
			}
			if err := addGuest(tx, event.ID, event.Org, in.User); err != nil {
				return err
			}
		} else {
			if u.ID != in.User {
				allowed, err := canEditOthersPlaces(tx, event, u)
				if err != nil {
					return err
				}
				if !allowed {
					return forbidden
				}
			}
			if err := in.Place.validate(); err != nil {
				return err
			}
			updates := map[string]any{"place": encode(in.Place)}
			if in.Intercity != nil {
				if err := in.Intercity.validate(); err != nil {
					return err
				}
				updates["intercity_mode"] = in.Intercity.IntercityMode
				updates["transfer_mode"] = in.Intercity.TransferMode
			}
			result := tx.Model(&EventGuest{}).Where("event = ? AND uid = ?", event.ID, in.User).Updates(updates)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		return bumpGuestRevision(tx, event.ID)
	})
}

// 改其他人本次位置、移除参与人：平台管理员与发起人始终可以，其余参与人看发起人开关。
func canActOnOtherGuests(db *gorm.DB, event EventRow, u actor, allowed bool) (bool, error) {
	if u.Admin || event.Owner == u.ID {
		return true, nil
	}
	if !allowed {
		return false, nil
	}
	var guests int64
	if err := db.Model(&EventGuest{}).Where("event = ? AND uid = ?", event.ID, u.ID).Count(&guests).Error; err != nil {
		return false, err
	}
	return guests > 0, nil
}

func canEditOthersPlaces(db *gorm.DB, event EventRow, u actor) (bool, error) {
	return canActOnOtherGuests(db, event, u, event.AllowGuestEditPlaces == nil || *event.AllowGuestEditPlaces)
}

func canRemoveGuests(db *gorm.DB, event EventRow, u actor) (bool, error) {
	return canActOnOtherGuests(db, event, u, event.AllowGuestRemoveGuests)
}

// 兼容只提交 Allow 的旧客户端，未提交的开关保持原值。
func (a *app) updateGuestPermissions(r *http.Request, u actor) (any, error) {
	var in struct {
		Allow       *bool
		AllowRemove *bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	var record EventRow
	if err := a.db.First(&record, integer(r.PathValue("id"))).Error; err != nil {
		return nil, err
	}
	if record.Owner != u.ID {
		return nil, forbidden
	}
	updates := map[string]any{"revision": gorm.Expr("revision + 1")}
	if in.Allow != nil {
		updates["allow_guest_edit_places"] = *in.Allow
	}
	if in.AllowRemove != nil {
		updates["allow_guest_remove_guests"] = *in.AllowRemove
	}
	if err := a.db.Model(&record).Updates(updates).Error; err != nil {
		return nil, err
	}
	return true, nil
}
