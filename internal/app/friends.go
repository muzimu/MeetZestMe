package app

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

type friendView struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	Username           string `json:"username"`
	Avatar             string `json:"avatar"`
	Place              *Place `json:"place,omitempty"`
	HasPlace           bool   `json:"has_place"`
	FriendPlaceVisible bool   `json:"friend_place_visible"`
}

type friendRequestView struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Avatar   string `json:"avatar"`
	Created  int64  `json:"created"`
}

type friendRequestsView struct {
	Incoming []friendRequestView `json:"incoming"`
	Outgoing []friendRequestView `json:"outgoing"`
}

type friendCandidate struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Avatar   string `json:"avatar"`
	Relation string `json:"relation"`
}

func friendPair(first, second int) (int, int) {
	if first < second {
		return first, second
	}
	return second, first
}

func friendshipBetween(tx *gorm.DB, first, second int) (Friendship, error) {
	userA, userB := friendPair(first, second)
	var friendship Friendship
	err := tx.Where("user_a = ? AND user_b = ?", userA, userB).First(&friendship).Error
	return friendship, err
}

func friendshipRelation(tx *gorm.DB, viewer, target int) (string, error) {
	if viewer == target {
		return "self", nil
	}
	friendship, err := friendshipBetween(tx, viewer, target)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "none", nil
	}
	if err != nil {
		return "", err
	}
	if friendship.Status == friendshipAccepted {
		return "friend", nil
	}
	if friendship.Requester == viewer {
		return "outgoing", nil
	}
	return "incoming", nil
}

func (a *app) friendState(uid int) ([]friendView, friendRequestsView, error) {
	friends := []friendView{}
	requests := friendRequestsView{Incoming: []friendRequestView{}, Outgoing: []friendRequestView{}}
	var friendships []Friendship
	if err := a.db.Where("(user_a = ? OR user_b = ?) AND status = ?", uid, uid, friendshipAccepted).
		Order("updated DESC, id DESC").
		Find(&friendships).Error; err != nil {
		return nil, requests, err
	}
	friendIDSet := map[int]bool{}
	friendIDs := []int{}
	for _, friendship := range friendships {
		other := friendship.UserB
		if other == uid {
			other = friendship.UserA
		}
		if friendIDSet[other] {
			continue
		}
		friendIDSet[other] = true
		friendIDs = append(friendIDs, other)
	}
	if len(friendIDs) > 0 {
		var users []User
		if err := a.db.Select("id", "name", "username", "avatar", "places", "friend_place_visible").
			Where("id IN ?", friendIDs).
			Find(&users).Error; err != nil {
			return nil, requests, err
		}
		usersByID := make(map[int]User, len(users))
		for _, user := range users {
			usersByID[user.ID] = user
		}
		for _, id := range friendIDs {
			user, ok := usersByID[id]
			if !ok {
				continue
			}
			places := decodePlaces(user.Places)
			view := friendView{
				ID: user.ID, Name: user.Name, Username: user.Username, Avatar: user.Avatar,
				HasPlace: len(places) > 0, FriendPlaceVisible: friendPlaceVisibleToFriends(user),
			}
			if len(places) > 0 && friendPlaceVisibleToFriends(user) {
				place := places[0]
				view.Place = &place
			}
			friends = append(friends, view)
		}
	}

	var pending []Friendship
	if err := a.db.Where("(user_a = ? OR user_b = ?) AND status = ?", uid, uid, friendshipPending).
		Order("created DESC, id DESC").
		Find(&pending).Error; err != nil {
		return nil, requests, err
	}
	requestIDs := []int{}
	seenRequests := map[int]bool{}
	for _, friendship := range pending {
		other := friendship.UserB
		if other == uid {
			other = friendship.UserA
		}
		if !seenRequests[other] {
			seenRequests[other] = true
			requestIDs = append(requestIDs, other)
		}
	}
	if len(requestIDs) > 0 {
		var users []User
		if err := a.db.Select("id", "name", "username", "avatar").Where("id IN ?", requestIDs).Find(&users).Error; err != nil {
			return nil, requests, err
		}
		usersByID := make(map[int]User, len(users))
		for _, user := range users {
			usersByID[user.ID] = user
		}
		for _, friendship := range pending {
			other := friendship.UserB
			if other == uid {
				other = friendship.UserA
			}
			user, ok := usersByID[other]
			if !ok {
				continue
			}
			item := friendRequestView{
				ID: user.ID, Name: user.Name, Username: user.Username, Avatar: user.Avatar, Created: friendship.Created,
			}
			if friendship.Requester == uid {
				requests.Outgoing = append(requests.Outgoing, item)
			} else {
				requests.Incoming = append(requests.Incoming, item)
			}
		}
	}
	return friends, requests, nil
}

func resolveFriendTarget(tx *gorm.DB, userID int, username string) (User, error) {
	var target User
	var err error
	if userID > 0 {
		err = tx.First(&target, userID).Error
	} else {
		username = strings.TrimSpace(username)
		if !valid(username, 64) {
			return target, bad("请输入对方的用户名")
		}
		err = tx.Where("LOWER(username) = ?", strings.ToLower(username)).First(&target).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return target, bad("没有找到这个用户")
	}
	return target, err
}

func (a *app) friend(r *http.Request, u actor) (any, error) {
	var in struct {
		Action, Username string
		User             int
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch in.Action {
	case "search":
		username := strings.TrimSpace(in.Username)
		if !valid(username, 64) {
			return nil, bad("请输入完整的用户名")
		}
		var target User
		err := a.db.Select("id", "name", "username", "avatar").
			Where("LOWER(username) = ?", strings.ToLower(username)).
			First(&target).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, bad("没有找到这个用户")
		}
		if err != nil {
			return nil, err
		}
		relation, err := friendshipRelation(a.db, u.ID, target.ID)
		if err != nil {
			return nil, err
		}
		return object{"user": friendCandidate{
			ID: target.ID, Name: target.Name, Username: target.Username, Avatar: target.Avatar, Relation: relation,
		}}, nil
	}

	out := object{}
	err := a.transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		switch in.Action {
		case "request":
			target, err := resolveFriendTarget(tx, in.User, in.Username)
			if err != nil {
				return err
			}
			if target.ID == u.ID {
				return bad("不能添加自己为好友")
			}
			userA, userB := friendPair(u.ID, target.ID)
			existing, err := friendshipBetween(lock(tx), u.ID, target.ID)
			switch {
			case err == nil && existing.Status == friendshipAccepted:
				return bad("你们已经是好友")
			case err == nil && existing.Requester == u.ID:
				return bad("好友申请已发送，等待对方确认")
			case err == nil && existing.Status == friendshipPending:
				result := tx.Model(&Friendship{}).Where("id = ? AND status = ?", existing.ID, friendshipPending).
					Updates(map[string]any{"status": friendshipAccepted, "updated": now})
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					return bad("好友关系已发生变化，请刷新后重试")
				}
				out["status"] = friendshipAccepted
				out["user"] = target.ID
				out["name"] = target.Name
				return nil
			case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
				return err
			}
			status := normalizeFriendRequestMode(target.FriendRequestMode)
			if status == friendRequestDirect {
				status = friendshipAccepted
			} else {
				status = friendshipPending
			}
			friendship := Friendship{
				UserA: userA, UserB: userB, Requester: u.ID, Status: status, Created: now, Updated: now,
			}
			if err := tx.Create(&friendship).Error; err != nil {
				if errors.Is(err, gorm.ErrDuplicatedKey) {
					return bad("好友关系已发生变化，请刷新后重试")
				}
				return err
			}
			out["status"] = status
			out["user"] = target.ID
			out["name"] = target.Name
			return nil
		case "accept", "reject":
			requester, err := resolveFriendTarget(tx, in.User, "")
			if err != nil {
				return err
			}
			if requester.ID == u.ID {
				return bad("好友申请已失效")
			}
			friendship, err := friendshipBetween(lock(tx), u.ID, requester.ID)
			if errors.Is(err, gorm.ErrRecordNotFound) ||
				err == nil && (friendship.Status != friendshipPending || friendship.Requester != requester.ID) {
				return bad("好友申请已失效")
			}
			if err != nil {
				return err
			}
			if in.Action == "reject" {
				result := tx.Where("id = ? AND status = ?", friendship.ID, friendshipPending).Delete(&Friendship{})
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					return bad("好友申请已失效")
				}
				out["status"] = "rejected"
				return nil
			}
			result := tx.Model(&Friendship{}).Where("id = ? AND status = ?", friendship.ID, friendshipPending).
				Updates(map[string]any{"status": friendshipAccepted, "updated": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return bad("好友申请已失效")
			}
			out["status"] = friendshipAccepted
			out["user"] = requester.ID
			out["name"] = requester.Name
			return nil
		case "cancel":
			target, err := resolveFriendTarget(tx, in.User, in.Username)
			if err != nil {
				return err
			}
			userA, userB := friendPair(u.ID, target.ID)
			result := tx.Where(
				"user_a = ? AND user_b = ? AND requester = ? AND status = ?",
				userA, userB, u.ID, friendshipPending,
			).Delete(&Friendship{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return bad("好友申请已失效")
			}
			out["status"] = "cancelled"
			return nil
		case "remove":
			target, err := resolveFriendTarget(tx, in.User, in.Username)
			if err != nil {
				return err
			}
			userA, userB := friendPair(u.ID, target.ID)
			result := tx.Where("user_a = ? AND user_b = ? AND status = ?", userA, userB, friendshipAccepted).
				Delete(&Friendship{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return bad("你们还不是好友")
			}
			out["status"] = "removed"
			return nil
		default:
			return bad("无效操作")
		}
	})
	return out, err
}
