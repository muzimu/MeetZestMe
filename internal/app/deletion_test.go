package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestDeleteOrganizationPreservesEvents(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := actor{ID: createPrivacyTestUser(t, a, "owner", "创建者", placeVisibilityActivity).ID}
	host := actor{ID: createPrivacyTestUser(t, a, "host", "发起人", placeVisibilityActivity).ID}
	created, err := callOrgAction(t, a, owner, object{"Action": "create", "Name": "读书会"})
	if err != nil {
		t.Fatal(err)
	}
	id := created["org"].(int)
	for _, member := range []Membership{
		{Org: id, UID: host.ID, Role: membershipAdmin},
		{Org: id, UID: 10, Role: membershipPending},
		{Org: id, UID: 11, Role: membershipInvited},
	} {
		if err := a.db.Create(&member).Error; err != nil {
			t.Fatal(err)
		}
	}
	result, err := a.newEvent(publicEventRequest(t, "/api/event", encode(object{
		"Org": id, "Title": "周末读书", "Guests": []int{owner.ID}, "OwnerParticipates": false,
	})), host)
	if err != nil {
		t.Fatal(err)
	}
	eventID := result.(int)
	remove := object{"Action": "delete", "Org": id}
	if _, err := callOrgAction(t, a, host, remove); !errors.Is(err, forbidden) {
		t.Fatalf("organization admin delete = %v, want forbidden", err)
	}
	publish := func(who actor) error {
		req := publicEventRequest(t, "/api/event/visibility", encode(object{
			"Visibility": "public", "Details": "交流读书心得", "Location": "图书馆", "Contact": "前台",
		}))
		req.SetPathValue("id", strconv.Itoa(eventID))
		_, err := a.updateEventVisibility(req, who)
		return err
	}
	if err := publish(owner); !errors.Is(err, forbidden) {
		t.Fatalf("participant/organization owner publish = %v, want forbidden", err)
	}
	admin := actor{ID: 20, Admin: true}
	if err := publish(admin); err != nil {
		t.Fatal(err)
	}
	if _, err := callOrgAction(t, a, owner, remove); err != nil {
		t.Fatal(err)
	}
	if err := a.db.First(&Organization{}, id).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted org lookup = %v", err)
	}
	var count int64
	if err := a.db.Model(&Membership{}).Where("org = ?", id).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("remaining memberships = %d, err = %v", count, err)
	}
	for _, viewer := range []actor{host, owner, admin} {
		event, err := a.loadEvent(eventID, viewer)
		if err != nil || event.Org != dissolvedOrgID || len(event.Guests) != 1 {
			t.Fatalf("viewer %d got org %d, guests %d, err %v", viewer.ID, event.Org, len(event.Guests), err)
		}
	}
	if view, err := a.publicEvent(eventID); err != nil || view.OrganizationName != "原组织已解散" {
		t.Fatalf("public event = %+v, err = %v", view, err)
	}
}

func TestDeleteEventRemovesOnlyItsOwnRecords(t *testing.T) {
	a := openPrivacyTestApp(t)
	host := createPrivacyTestUser(t, a, "host", "发起人", placeVisibilityActivity)
	guest := createPrivacyTestUser(t, a, "guest", "参与人", placeVisibilityActivity)
	for _, user := range []User{host, guest} {
		if err := a.db.Create(&Session{Token: digest(user.Username), UID: user.ID, Expires: time.Now().Unix() + 60}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int{1, 2} {
		for _, row := range []any{
			&EventRow{ID: id, Title: "好友聚会", Owner: host.ID, Visibility: eventVisibilityPublic},
			&EventGuest{Event: id, UID: guest.ID, Place: "{}"},
			&EventPlan{ID: id + 10, Event: id, Title: "午餐", Result: "{}"},
			&PlanSort{Plan: id + 10, UID: guest.ID, Sort: defaultSort},
			&EventViewState{Event: id, UID: guest.ID, Plan: id + 10},
			&ChatLog{Event: id, Plan: id + 10, UID: guest.ID},
			&ChatLog{Event: id, UID: host.ID},
		} {
			if err := a.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	handler := a.serve()
	for _, tc := range []struct {
		user User
		want int
	}{{guest, http.StatusForbidden}, {host, http.StatusOK}, {host, http.StatusNotFound}} {
		req := httptest.NewRequest(http.MethodDelete, "/api/event/1", nil)
		req.Header.Set("Authorization", "Bearer "+tc.user.Username)
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != tc.want {
			t.Fatalf("delete as %s = %d, want %d: %s", tc.user.Username, resp.Code, tc.want, resp.Body.String())
		}
	}
	if events, err := a.listPublicEvents(); err != nil || len(events) != 1 || events[0].ID != 2 {
		t.Fatalf("public events = %+v, err = %v", events, err)
	}
	for _, model := range []any{&EventGuest{}, &EventPlan{}, &EventViewState{}, &ChatLog{}} {
		var ids []int
		if err := a.db.Model(model).Pluck("event", &ids).Error; err != nil || len(ids) == 0 {
			t.Fatalf("remaining %T records = %v, err = %v", model, ids, err)
		}
		for _, id := range ids {
			if id != 2 {
				t.Fatalf("unexpected %T record for event %d", model, id)
			}
		}
	}
	var sorts []PlanSort
	if err := a.db.Find(&sorts).Error; err != nil || len(sorts) != 1 || sorts[0].Plan != 12 {
		t.Fatalf("remaining sorts = %+v, err = %v", sorts, err)
	}
}
