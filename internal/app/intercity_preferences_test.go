package app

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestGuestIntercityPreferences(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "member", "Member", placeVisibilityActivity)
	org := placeTestGroup(t, a, "Travel", owner, member)
	event := createPlaceTestEvent(t, a, org, owner.ID, "跨城", member.ID)
	local := createPlaceTestEvent(t, a, org, owner.ID, "同城", member.ID)
	who := actor{ID: member.ID}
	load := func(id int) Event {
		t.Helper()
		e, err := a.loadEvent(id, who)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	updateProfile := func(prefs IntercityPreferences) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
			"ID": member.ID, "Name": member.Name, "Places": decodePlaces(member.Places), "Intercity": prefs,
		})))
		if _, err := a.profile(r, who); err != nil {
			t.Fatal(err)
		}
	}
	shanghai := Place{Name: "上海", Location: "121.47,31.23", City: "310101"}
	save := func(prefs IntercityPreferences) {
		t.Helper()
		r := httptest.NewRequest("POST", "/", strings.NewReader(encode(object{
			"User": member.ID, "Place": shanghai, "Intercity": prefs,
		})))
		r.SetPathValue("id", strconv.Itoa(event.ID))
		if _, err := a.guest(r, who); err != nil {
			t.Fatal(err)
		}
	}
	savePlaceTestGuest(t, a, event.ID, member.ID, shanghai)
	before, sameCity := load(event.ID), load(local.ID)
	initial := IntercityPreferences{IntercityMode: "flight", TransferMode: "taxi"}
	updateProfile(initial)
	inherited := load(event.ID)
	if got := inherited.Guests[1].origin().IntercityPreferences; got != initial {
		t.Fatalf("inherited preferences = %+v", got)
	}
	if inherited.Revision == before.Revision || guestHash(inherited.Guests) == guestHash(before.Guests) {
		t.Fatal("changed preferences must invalidate cross-city plans")
	}
	if guestHash(load(local.ID).Guests) != guestHash(sameCity.Guests) {
		t.Fatal("local plan invalidated by cross-city settings")
	}
	save(IntercityPreferences{IntercityMode: "train"})
	overridden := load(event.ID)
	updateProfile(IntercityPreferences{IntercityMode: "coach", TransferMode: "taxi"})
	if guestHash(load(event.ID).Guests) != guestHash(overridden.Guests) {
		t.Fatal("overridden preference should not invalidate the plan")
	}
	latest := IntercityPreferences{IntercityMode: "coach", TransferMode: "transit"}
	updateProfile(latest)
	shanghai.Location = "121.5,31.2"
	savePlaceTestGuest(t, a, event.ID, member.ID, shanghai)
	got := load(event.ID).Guests[1].origin()
	if got.IntercityMode != "train" || got.TransferMode != "transit" {
		t.Fatalf("changing location lost override or froze transfer: %+v", got)
	}
	if got := load(local.ID).Guests[1].origin().IntercityPreferences; got != latest {
		t.Fatalf("override leaked to another event: %+v", got)
	}
	save(IntercityPreferences{})
	if got := load(event.ID).Guests[1].origin().IntercityPreferences; got != latest {
		t.Fatalf("reset failed: %+v", got)
	}
}

func TestMigrateIntercityPreferences(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "traveler", "Traveler", placeVisibilityActivity)
	legacy := object{"Name": "家", "IntercityMode": "flight", "TransferMode": "taxi"}
	other := object{"Name": "公司", "IntercityMode": "train", "TransferMode": "taxi"}
	if err := a.db.Model(&user).Update("places", encode([]object{legacy, other})).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.db.Create(&EventGuest{Event: 1, UID: user.ID, Place: encode(other)}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := backfillIntercityPreferences(a.db); err != nil {
			t.Fatal(err)
		}
	}
	var stored User
	if err := a.db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Intercity.IntercityMode != "flight" || stored.Intercity.TransferMode != "taxi" || strings.Contains(stored.Places, "IntercityMode") {
		t.Fatalf("migrated profile: %+v %s", stored.Intercity, stored.Places)
	}
	var guest EventGuest
	if err := a.db.First(&guest).Error; err != nil {
		t.Fatal(err)
	}
	if guest.Intercity != (IntercityPreferences{IntercityMode: "train"}) || strings.Contains(guest.Place, "TransferMode") || !strings.Contains(guest.Place, "公司") {
		t.Fatalf("migrated guest: %+v", guest)
	}
}
