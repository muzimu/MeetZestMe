package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func createPlaceTestEvent(t *testing.T, a *app, org, owner int, title string, guests ...int) EventRow {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Org": org, "Title": title, "Guests": guests,
	})))
	req.Header.Set("Content-Type", "application/json")
	value, err := a.newEvent(req, actor{ID: owner})
	if err != nil {
		t.Fatalf("create event %q: %v", title, err)
	}
	var event EventRow
	if err := a.db.First(&event, value.(int)).Error; err != nil {
		t.Fatal(err)
	}
	return event
}

func loadPlaceTestGuest(t *testing.T, a *app, event, uid int) Place {
	t.Helper()
	var guest EventGuest
	if err := a.db.Where("event = ? AND uid = ?", event, uid).First(&guest).Error; err != nil {
		t.Fatalf("load guest place: %v", err)
	}
	var place Place
	if err := json.Unmarshal([]byte(guest.Place), &place); err != nil {
		t.Fatalf("decode guest place: %v", err)
	}
	return place
}

func savePlaceTestGuest(t *testing.T, a *app, event, uid int, place Place) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/event/"+strconv.Itoa(event)+"/guest", strings.NewReader(encode(object{
		"User": uid, "Place": place,
	})))
	req.SetPathValue("id", strconv.Itoa(event))
	req.Header.Set("Content-Type", "application/json")
	if _, err := a.guest(req, actor{ID: uid}); err != nil {
		t.Fatalf("save guest place: %v", err)
	}
}

func placeTestGroup(t *testing.T, a *app, name string, owner, member User) int {
	t.Helper()
	org := Organization{Name: name, Owner: owner.ID}
	if err := a.db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	for _, membership := range []Membership{
		{Org: org.ID, UID: owner.ID, Role: membershipAdmin},
		{Org: org.ID, UID: member.ID, Role: membershipMember},
	} {
		if err := a.db.Create(&membership).Error; err != nil {
			t.Fatal(err)
		}
	}
	return org.ID
}

func TestProfileDefaultPlaceBackfillsEmptyEventPlaces(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "backfill_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "backfill_member", "Member", placeVisibilityActivity)
	if err := a.db.Model(&User{}).Where("id = ?", member.ID).Update("places", "[]").Error; err != nil {
		t.Fatal(err)
	}
	orgID := placeTestGroup(t, a, "Backfill Org", owner, member)

	emptyEvent := createPlaceTestEvent(t, a, orgID, owner.ID, "Empty Place", member.ID)
	if place := loadPlaceTestGuest(t, a, emptyEvent.ID, member.ID); place.Location != "" {
		t.Fatalf("member without default should join with empty place, got %+v", place)
	}

	manualEvent := createPlaceTestEvent(t, a, orgID, owner.ID, "Manual Place", member.ID)
	manual := Place{
		ID: "manual-1", Name: "手动地点", Address: "上海市黄浦区", Location: "121.473701,31.230416", City: "310000", Label: "临时",
	}
	savePlaceTestGuest(t, a, manualEvent.ID, member.ID, manual)
	var manualRow EventRow
	if err := a.db.First(&manualRow, manualEvent.ID).Error; err != nil {
		t.Fatal(err)
	}

	home := Place{
		ID: "home-1", Name: "新默认家", Address: "北京市东城区", Location: "116.397428,39.909230", City: "110000", Label: "家", Mode: "bicycling",
	}
	req := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": member.ID, "Name": member.Name, "Places": []Place{home},
	})))
	req.Header.Set("Content-Type", "application/json")
	if _, err := a.profile(req, actor{ID: member.ID}); err != nil {
		t.Fatalf("update profile: %v", err)
	}

	var stored User
	if err := a.db.First(&stored, member.ID).Error; err != nil {
		t.Fatal(err)
	}
	if places := decodePlaces(stored.Places); len(places) != 1 || places[0].Location != home.Location {
		t.Fatalf("stored default place = %+v, want %+v", places, home)
	}

	filled := loadPlaceTestGuest(t, a, emptyEvent.ID, member.ID)
	if filled.Location != home.Location || filled.Label != "家" || filled.Mode != "bicycling" || filled.Strategy == nil || *filled.Strategy != 7 {
		t.Fatalf("empty event place = %+v, want new default", filled)
	}
	var filledRow EventRow
	if err := a.db.First(&filledRow, emptyEvent.ID).Error; err != nil {
		t.Fatal(err)
	}
	if filledRow.Revision != emptyEvent.Revision+1 || filledRow.Result != "" || filledRow.Stale {
		t.Fatalf("backfilled event row = %+v, want revision bumped and result cleared", filledRow)
	}

	kept := loadPlaceTestGuest(t, a, manualEvent.ID, member.ID)
	if kept.Location != manual.Location || kept.Label != manual.Label {
		t.Fatalf("manually set event place = %+v, want unchanged %+v", kept, manual)
	}
	var keptRow EventRow
	if err := a.db.First(&keptRow, manualEvent.ID).Error; err != nil {
		t.Fatal(err)
	}
	if keptRow.Revision != manualRow.Revision || keptRow.Result != manualRow.Result {
		t.Fatalf("manually set event row changed: %+v -> %+v", manualRow, keptRow)
	}
}

func TestDefaultPlaceEndpointPromotesPlaceAndBackfillsEvents(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "default_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "default_member", "Member", placeVisibilityActivity)
	if err := a.db.Model(&User{}).Where("id = ?", member.ID).Update("places", "[]").Error; err != nil {
		t.Fatal(err)
	}
	orgID := placeTestGroup(t, a, "Default Org", owner, member)

	current := createPlaceTestEvent(t, a, orgID, owner.ID, "Current Event", member.ID)
	other := createPlaceTestEvent(t, a, orgID, owner.ID, "Other Event", member.ID)
	if place := loadPlaceTestGuest(t, a, other.ID, member.ID); place.Location != "" {
		t.Fatalf("other event place should start empty, got %+v", place)
	}

	chosen := Place{
		ID: "chosen-1", Name: "活动地点", Address: "北京市朝阳区", Location: "116.486409,39.921489", City: "110000", Label: "公司", Mode: "walking",
	}
	savePlaceTestGuest(t, a, current.ID, member.ID, chosen)
	var currentRow EventRow
	if err := a.db.First(&currentRow, current.ID).Error; err != nil {
		t.Fatal(err)
	}

	callDefaultPlace := func(body object) error {
		req := httptest.NewRequest("POST", "/api/profile/default-place", strings.NewReader(encode(body)))
		req.Header.Set("Content-Type", "application/json")
		_, err := a.defaultPlace(req, actor{ID: member.ID})
		return err
	}
	if err := callDefaultPlace(object{"Place": chosen}); err != nil {
		t.Fatalf("set default place: %v", err)
	}

	var stored User
	if err := a.db.First(&stored, member.ID).Error; err != nil {
		t.Fatal(err)
	}
	if places := decodePlaces(stored.Places); len(places) != 1 || places[0].Location != chosen.Location || places[0].Mode != "walking" {
		t.Fatalf("default places = %+v, want chosen place first", places)
	}
	backfilled := loadPlaceTestGuest(t, a, other.ID, member.ID)
	if backfilled.Location != chosen.Location || backfilled.Label != "公司" || backfilled.Mode != "walking" {
		t.Fatalf("backfilled event place = %+v, want chosen place", backfilled)
	}
	var otherRow EventRow
	if err := a.db.First(&otherRow, other.ID).Error; err != nil {
		t.Fatal(err)
	}
	if otherRow.Revision != other.Revision+1 {
		t.Fatalf("other event revision = %d, want %d", otherRow.Revision, other.Revision+1)
	}
	var untouched EventRow
	if err := a.db.First(&untouched, current.ID).Error; err != nil {
		t.Fatal(err)
	}
	if untouched.Revision != currentRow.Revision {
		t.Fatalf("current event should keep its manually set place, revision %d -> %d", currentRow.Revision, untouched.Revision)
	}

	next := Place{
		ID: "next-1", Name: "新的默认", Address: "北京市海淀区", Location: "116.310003,39.991957", City: "110000", Label: "家", Mode: "driving",
	}
	if err := callDefaultPlace(object{"Place": next}); err != nil {
		t.Fatalf("set second default place: %v", err)
	}
	if err := a.db.First(&stored, member.ID).Error; err != nil {
		t.Fatal(err)
	}
	places := decodePlaces(stored.Places)
	if len(places) != 2 || places[0].Location != next.Location || places[1].Location != chosen.Location {
		t.Fatalf("places after second default = %+v, want [next, chosen]", places)
	}
	if place := loadPlaceTestGuest(t, a, other.ID, member.ID); place.Location != chosen.Location {
		t.Fatalf("existing event place overwritten: %+v", place)
	}

	if err := callDefaultPlace(object{"Place": chosen}); err != nil {
		t.Fatalf("promote existing place: %v", err)
	}
	if err := a.db.First(&stored, member.ID).Error; err != nil {
		t.Fatal(err)
	}
	places = decodePlaces(stored.Places)
	if len(places) != 2 || places[0].Location != chosen.Location || places[1].Location != next.Location {
		t.Fatalf("places after re-promote = %+v, want deduplicated [chosen, next]", places)
	}

	for _, existing := range []Place{
		{Name: "二", Location: "116.400001,39.900001", City: "110000"},
		{Name: "三", Location: "116.400002,39.900002", City: "110000"},
		{Name: "四", Location: "116.400003,39.900003", City: "110000"},
	} {
		if err := callDefaultPlace(object{"Place": existing}); err != nil {
			t.Fatalf("fill places: %v", err)
		}
	}
	if err := callDefaultPlace(object{"Place": next}); err != nil {
		t.Fatalf("promote with full list: %v", err)
	}
	if err := a.db.First(&stored, member.ID).Error; err != nil {
		t.Fatal(err)
	}
	places = decodePlaces(stored.Places)
	if len(places) != 5 || places[0].Location != next.Location {
		t.Fatalf("places capped at 5 with new default first, got %+v", places)
	}

	var issue problem
	if err := callDefaultPlace(object{"Place": nil}); !errors.As(err, &issue) || issue.status != 400 {
		t.Fatalf("nil place error = %v, want 400", err)
	}
	if err := callDefaultPlace(object{"Place": Place{Name: "坏地点", Location: "1,2", City: "110000"}}); !errors.As(err, &issue) || issue.status != 400 {
		t.Fatalf("invalid place error = %v, want 400", err)
	}
}

func TestDefaultPlaceDeduplicatesLegacyLocationFormat(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "legacy_place", "Legacy", placeVisibilityActivity)
	place := Place{ID: "legacy-1", Name: "Legacy", Address: "测试地址", Location: "116.397428,39.909230", City: "110000", Label: "Legacy", Mode: "transit"}
	req := httptest.NewRequest("POST", "/api/profile/default-place", strings.NewReader(encode(object{"Place": place})))
	req.Header.Set("Content-Type", "application/json")
	if _, err := a.defaultPlace(req, actor{ID: user.ID}); err != nil {
		t.Fatalf("set default place: %v", err)
	}
	var stored User
	if err := a.db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if places := decodePlaces(stored.Places); len(places) != 1 || places[0].Location != place.Location {
		t.Fatalf("legacy location should be replaced instead of duplicated, got %+v", places)
	}
}
