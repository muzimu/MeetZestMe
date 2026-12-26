package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestGuestPlaceEditPermissions(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "edit_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "edit_member", "Member", placeVisibilityActivity)
	orgID := placeTestGroup(t, a, "Edit Org", owner, member)
	event := createPlaceTestEvent(t, a, orgID, owner.ID, "Edit Places", member.ID)
	place := Place{ID: "p1", Name: "地点", Address: "上海市黄浦区", Location: "121.473701,31.230416", City: "310000"}
	post := func(path string, body object) *http.Request {
		req := httptest.NewRequest("POST", path, strings.NewReader(encode(body)))
		req.SetPathValue("id", strconv.Itoa(event.ID))
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	saveAs := func(u actor, target int) error {
		_, err := a.guest(post("/api/event/"+strconv.Itoa(event.ID)+"/guest", object{"User": target, "Place": place}), u)
		return err
	}
	toggle := func(u actor, allow bool) error {
		_, err := a.updateGuestPermissions(post("/api/event/"+strconv.Itoa(event.ID)+"/guest-edit", object{"Allow": allow}), u)
		return err
	}

	if err := saveAs(actor{ID: member.ID}, owner.ID); err != nil {
		t.Fatalf("参与人默认应能改他人位置: %v", err)
	}
	if err := saveAs(actor{ID: owner.ID}, member.ID); err != nil {
		t.Fatalf("发起人应能改他人位置: %v", err)
	}
	if err := saveAs(actor{ID: 999, Admin: true}, member.ID); err != nil {
		t.Fatalf("平台管理员应能改他人位置: %v", err)
	}
	if err := toggle(actor{ID: member.ID}, false); !errors.Is(err, forbidden) {
		t.Fatalf("非发起人切换开关 = %v, want forbidden", err)
	}
	if err := toggle(actor{ID: owner.ID}, false); err != nil {
		t.Fatalf("发起人切换开关: %v", err)
	}
	if err := saveAs(actor{ID: member.ID}, owner.ID); !errors.Is(err, forbidden) {
		t.Fatalf("开关关闭后参与人改他人位置 = %v, want forbidden", err)
	}
	if err := saveAs(actor{ID: member.ID}, member.ID); err != nil {
		t.Fatalf("开关关闭后仍应能改自己的位置: %v", err)
	}
	if err := saveAs(actor{ID: owner.ID}, member.ID); err != nil {
		t.Fatalf("开关关闭后发起人仍应能改他人位置: %v", err)
	}
	if err := saveAs(actor{ID: 999, Admin: true}, member.ID); err != nil {
		t.Fatalf("开关关闭后平台管理员仍应能改他人位置: %v", err)
	}
}

func TestGuestRemovalPermissions(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "remove_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "remove_member", "Member", placeVisibilityActivity)
	third := createPrivacyTestUser(t, a, "remove_third", "Third", placeVisibilityActivity)
	orgID := placeTestGroup(t, a, "Remove Org", owner, member)
	if err := a.db.Create(&Membership{Org: orgID, UID: third.ID, Role: membershipMember}).Error; err != nil {
		t.Fatal(err)
	}
	event := createPlaceTestEvent(t, a, orgID, owner.ID, "Remove Guests", member.ID, third.ID)
	post := func(body object) *http.Request {
		req := httptest.NewRequest("POST", "/api/event/"+strconv.Itoa(event.ID)+"/guest", strings.NewReader(encode(body)))
		req.SetPathValue("id", strconv.Itoa(event.ID))
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	remove := func(u actor, target int) error {
		_, err := a.guest(post(object{"User": target, "Remove": true}), u)
		return err
	}
	toggle := func(u actor, allow bool) error {
		_, err := a.updateGuestPermissions(post(object{"AllowRemove": allow}), u)
		return err
	}
	isBad := func(err error) bool {
		var issue problem
		return errors.As(err, &issue) && issue.status == 400
	}

	if err := remove(actor{ID: member.ID}, third.ID); !errors.Is(err, forbidden) {
		t.Fatalf("开关默认关闭时参与人移除他人 = %v, want forbidden", err)
	}
	if err := remove(actor{ID: member.ID}, member.ID); !errors.Is(err, forbidden) {
		t.Fatalf("开关默认关闭时参与人移除自己 = %v, want forbidden", err)
	}
	if err := toggle(actor{ID: member.ID}, true); !errors.Is(err, forbidden) {
		t.Fatalf("非发起人切换开关 = %v, want forbidden", err)
	}
	if err := remove(actor{ID: owner.ID}, owner.ID); !isBad(err) {
		t.Fatalf("移除发起人 = %v, want 400", err)
	}
	before, err := a.loadEvent(event.ID, actor{ID: member.ID})
	if err != nil {
		t.Fatal(err)
	}
	if before.CanRemoveGuests || !before.AllowGuestEditPlaces {
		t.Fatalf("开关开启前的权限 = %+v", before)
	}
	if err := toggle(actor{ID: owner.ID}, true); err != nil {
		t.Fatalf("发起人开启开关: %v", err)
	}
	if err := remove(actor{ID: member.ID}, owner.ID); !isBad(err) {
		t.Fatalf("开关开启后移除发起人 = %v, want 400", err)
	}
	if err := remove(actor{ID: member.ID}, third.ID); err != nil {
		t.Fatalf("开关开启后参与人移除他人: %v", err)
	}
	if _, err := a.loadEvent(event.ID, actor{ID: third.ID}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("被移除者仍能访问活动 = %v, want not found", err)
	}
	after, err := a.loadEvent(event.ID, actor{ID: member.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Guests) != 2 || after.Revision <= before.Revision || !after.CanRemoveGuests || !after.AllowGuestEditPlaces {
		t.Fatalf("移除后的活动 = %+v", after)
	}
	if err := remove(actor{ID: owner.ID}, member.ID); err != nil {
		t.Fatalf("发起人移除参与人: %v", err)
	}
	if err := remove(actor{ID: 999, Admin: true}, owner.ID); !isBad(err) {
		t.Fatalf("平台管理员移除发起人 = %v, want 400", err)
	}
}

func TestNewEventUsesOwnerGuestEditDefault(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "default_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "default_member", "Member", placeVisibilityActivity)
	orgID := placeTestGroup(t, a, "Default Org", owner, member)

	enabled := createPlaceTestEvent(t, a, orgID, owner.ID, "Enabled", member.ID)
	if enabled.AllowGuestEditPlaces == nil || !*enabled.AllowGuestEditPlaces {
		t.Fatalf("个人设置默认开启时应开启, got %v", enabled.AllowGuestEditPlaces)
	}
	if enabled.AllowGuestRemoveGuests {
		t.Fatalf("移除参与人默认应关闭, got %v", enabled.AllowGuestRemoveGuests)
	}

	req := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": owner.ID, "Name": owner.Name, "Places": []Place{}, "DefaultGuestEditPlaces": false,
		"DefaultGuestRemoveGuests": true,
	})))
	req.Header.Set("Content-Type", "application/json")
	if _, err := a.profile(req, actor{ID: owner.ID}); err != nil {
		t.Fatalf("保存个人设置: %v", err)
	}
	disabled := createPlaceTestEvent(t, a, orgID, owner.ID, "Disabled", member.ID)
	if disabled.AllowGuestEditPlaces == nil || *disabled.AllowGuestEditPlaces {
		t.Fatalf("个人设置关闭后新活动应关闭, got %v", disabled.AllowGuestEditPlaces)
	}
	if !disabled.AllowGuestRemoveGuests {
		t.Fatalf("个人设置开启后新活动应允许移除参与人, got %v", disabled.AllowGuestRemoveGuests)
	}
}
