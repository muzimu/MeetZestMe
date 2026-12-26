package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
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
		_, err := a.updateGuestEditPlaces(post("/api/event/"+strconv.Itoa(event.ID)+"/guest-edit", object{"Allow": allow}), u)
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

func TestNewEventUsesOwnerGuestEditDefault(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "default_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "default_member", "Member", placeVisibilityActivity)
	orgID := placeTestGroup(t, a, "Default Org", owner, member)

	enabled := createPlaceTestEvent(t, a, orgID, owner.ID, "Enabled", member.ID)
	if enabled.AllowGuestEditPlaces == nil || !*enabled.AllowGuestEditPlaces {
		t.Fatalf("个人设置默认开启时应开启, got %v", enabled.AllowGuestEditPlaces)
	}

	req := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": owner.ID, "Name": owner.Name, "Places": []Place{}, "DefaultGuestEditPlaces": false,
	})))
	req.Header.Set("Content-Type", "application/json")
	if _, err := a.profile(req, actor{ID: owner.ID}); err != nil {
		t.Fatalf("保存个人设置: %v", err)
	}
	disabled := createPlaceTestEvent(t, a, orgID, owner.ID, "Disabled", member.ID)
	if disabled.AllowGuestEditPlaces == nil || *disabled.AllowGuestEditPlaces {
		t.Fatalf("个人设置关闭后新活动应关闭, got %v", disabled.AllowGuestEditPlaces)
	}
}
