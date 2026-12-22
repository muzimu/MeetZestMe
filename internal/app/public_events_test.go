package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func publicEventRequest(t *testing.T, path string, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestPublicEventVisibilityAndPrivacyBoundary(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "public-owner", "组织者林夏", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "public-member", "私密参与者周岚", placeVisibilityActivity)
	stranger := createPrivacyTestUser(t, a, "public-stranger", "路人陈墨", placeVisibilityActivity)
	org := Organization{Name: "周末同行社", Owner: owner.ID}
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

	missingContact := publicEventRequest(t, "/api/event", encode(object{
		"Org": org.ID, "Title": "公开但不完整", "Guests": []int{member.ID}, "Visibility": "public",
		"Details": "周六一起逛展", "Location": "西岸美术馆",
	}))
	if _, err := a.newEvent(missingContact, actor{ID: owner.ID}); err == nil {
		t.Fatal("public event without contact should be rejected")
	}

	created := publicEventRequest(t, "/api/event", encode(object{
		"Org": org.ID, "Title": "周六逛展搭子", "Starts": "2027-01-09T14:00",
		"Visibility": "public", "Details": "一起看摄影展，结束后可以喝咖啡。",
		"Location": "西岸美术馆一层大厅", "Contact": "微信 lxx-2027", "Guests": []int{member.ID},
	}))
	result, err := a.newEvent(created, actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	publicID := result.(int)

	privateResult, err := a.newEvent(publicEventRequest(t, "/api/event", encode(object{
		"Org": org.ID, "Title": "内部复盘聚餐", "Starts": "2027-01-10T19:00", "Guests": []int{member.ID},
	})), actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	privateID := privateResult.(int)

	events, err := a.listPublicEvents()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ID != publicID {
		t.Fatalf("public events = %+v, want only event %d", events, publicID)
	}
	if events[0].Contact != "微信 lxx-2027" || events[0].Location != "西岸美术馆一层大厅" ||
		events[0].OrganizerName != owner.Name || events[0].OrganizationName != org.Name {
		t.Fatalf("public event details incomplete: %+v", events[0])
	}
	payload, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), member.Name) || strings.Contains(string(payload), "116.397428") {
		t.Fatalf("public event leaked participant data: %s", payload)
	}
	if _, err := a.publicEvent(privateID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("private event detail error = %v, want not found", err)
	}

	outsider, err := a.state(httptest.NewRequest(http.MethodGet, "/api/state", nil), actor{ID: stranger.ID})
	if err != nil {
		t.Fatal(err)
	}
	outsiderState := outsider.(map[string]any)
	if len(outsiderState["events"].([]eventView)) != 0 {
		t.Fatal("unaffiliated user should not receive private activity list")
	}
	if public := outsiderState["public_events"].([]publicEventView); len(public) != 1 || public[0].ID != publicID {
		t.Fatalf("unaffiliated user's public feed = %+v", public)
	}
	if _, err := a.loadEvent(publicID, actor{ID: stranger.ID}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("outsider accessed internal event: %v", err)
	}

	ownerState, err := a.state(httptest.NewRequest(http.MethodGet, "/api/state", nil), actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	visibilities := map[int]string{}
	for _, item := range ownerState.(map[string]any)["events"].([]eventView) {
		visibilities[item.ID] = item.Visibility
	}
	if visibilities[publicID] != eventVisibilityPublic || visibilities[privateID] != eventVisibilityPrivate {
		t.Fatalf("owner event visibility labels = %+v", visibilities)
	}
}

func TestStateEventParticipantsMatchGuestsNotOrganizationMembers(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "event-owner", "发起人", placeVisibilityActivity)
	orgMember := createPrivacyTestUser(t, a, "org-member", "未参加活动的成员", placeVisibilityActivity)
	anotherMember := createPrivacyTestUser(t, a, "another-member", "另一位成员", placeVisibilityActivity)
	org := Organization{Name: "成员很多的组织", Owner: owner.ID}
	if err := a.db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	for _, membership := range []Membership{
		{Org: org.ID, UID: owner.ID, Role: membershipAdmin},
		{Org: org.ID, UID: orgMember.ID, Role: membershipMember},
		{Org: org.ID, UID: anotherMember.ID, Role: membershipMember},
	} {
		if err := a.db.Create(&membership).Error; err != nil {
			t.Fatal(err)
		}
	}

	result, err := a.newEvent(publicEventRequest(t, "/api/event", encode(object{
		"Org": org.ID, "Title": "单人筹备的活动",
	})), actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	eventID := result.(int)

	var event eventView
	for _, item := range statePayload(t, a, actor{ID: owner.ID})["events"].([]eventView) {
		if item.ID == eventID {
			event = item
			break
		}
	}
	if event.ID != eventID {
		t.Fatalf("owner state is missing event %d", eventID)
	}
	if event.Count != 1 || len(event.Participants) != 1 || event.Participants[0].ID != owner.ID {
		t.Fatalf("event count/participants = %d/%+v, want only organizer %d", event.Count, event.Participants, owner.ID)
	}
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"participants":[{"id":`) {
		t.Fatalf("event payload has no participants field: %s", payload)
	}
	if strings.Contains(string(payload), orgMember.Name) || strings.Contains(string(payload), anotherMember.Name) {
		t.Fatalf("event leaked unrelated organization members: %s", payload)
	}
	if events := statePayload(t, a, actor{ID: orgMember.ID})["events"].([]eventView); len(events) != 0 {
		t.Fatalf("unrelated organization member received events: %+v", events)
	}
}

func TestOrganizerCanSkipAttendance(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "host", "发起人", placeVisibilityActivity)
	first := createPrivacyTestUser(t, a, "first", "参与人甲", placeVisibilityActivity)
	second := createPrivacyTestUser(t, a, "second", "参与人乙", placeVisibilityActivity)
	makeAcceptedFriends(t, a, owner, first)
	makeAcceptedFriends(t, a, owner, second)
	host := actor{ID: owner.ID}
	create := func(body object) int {
		t.Helper()
		body["OwnerParticipates"] = false
		body["Title"] = "代大家组织聚会"
		value, err := a.newEvent(publicEventRequest(t, "/api/event", encode(body)), host)
		if err != nil {
			t.Fatal(err)
		}
		return value.(int)
	}
	pair := create(object{"Friends": []int{first.ID}})
	group := create(object{"Friends": []int{first.ID, second.ID}})
	detail, err := a.loadEvent(group, host)
	if err != nil || detail.Org == 0 || len(detail.Guests) != 2 {
		t.Fatalf("friend group = %+v, %v", detail, err)
	}
	org := create(object{"Org": detail.Org, "Guests": []int{owner.ID, first.ID, second.ID}})
	listed := statePayload(t, a, host)["events"].([]eventView)
	if len(listed) != 3 {
		t.Fatalf("organizer sees %d events, want 3", len(listed))
	}
	for _, event := range listed {
		want := 2
		if event.ID == pair {
			want = 1
		}
		if event.Count != want || len(event.Participants) != want {
			t.Fatalf("unexpected participants: %+v", event)
		}
		plan := EventPlan{Event: event.ID, Creator: owner.ID, Title: "方案", Result: encode(Result{})}
		if err := a.db.Create(&plan).Error; err != nil {
			t.Fatal(err)
		}
		for _, viewer := range append(event.Participants, eventParticipantView{ID: owner.ID}) {
			req := publicEventRequest(t, "/api/event/plan", encode(object{"Plan": plan.ID, "SetCurrent": true}))
			req.SetPathValue("id", strconv.Itoa(event.ID))
			result, err := a.selectPlan(req, actor{ID: viewer.ID})
			if err != nil {
				t.Fatalf("user %d setting plan for event %d: %v", viewer.ID, event.ID, err)
			}
			loaded := result.(Event)
			if !loaded.CanSetCurrentPlan || loaded.CurrentPlan != plan.ID || len(loaded.Guests) != want || loaded.Guests[0].ID == owner.ID {
				t.Fatalf("unexpected event after setting plan: %+v", loaded)
			}
		}
	}
	if _, err := a.loadEvent(pair, actor{ID: second.ID, Admin: true}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("outsider accessed friend event: %v", err)
	}
	req := publicEventRequest(t, "/api/event/visibility", encode(object{"Visibility": "private"}))
	req.SetPathValue("id", strconv.Itoa(pair))
	if _, err := a.updateEventVisibility(req, host); err != nil {
		t.Fatal(err)
	}
	if _, err := a.newEvent(publicEventRequest(t, "/api/event", encode(object{
		"Title": "空活动", "Org": detail.Org, "OwnerParticipates": false, "Guests": []int{owner.ID},
	})), host); err == nil {
		t.Fatal("accepted an event without participants")
	}
	restricted := create(object{"Org": detail.Org, "Guests": []int{first.ID}, "AllowGuestSetPlan": false})
	guestView, err := a.loadEvent(restricted, actor{ID: first.ID})
	if err != nil || guestView.CanSetCurrentPlan {
		t.Fatalf("explicit owner-only option ignored: %+v, %v", guestView, err)
	}
	if view, err := a.loadEvent(org, actor{ID: 999, Admin: true}); err != nil || view.CanSetCurrentPlan {
		t.Fatalf("unexpected non-participant administrator permission: %v, %v", view.CanSetCurrentPlan, err)
	}
}

func TestPublicEventUpdateAuthorizationAndHTTPRoutes(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "update-owner", "Owner", placeVisibilityActivity)
	stranger := createPrivacyTestUser(t, a, "update-stranger", "Stranger", placeVisibilityActivity)
	org := Organization{Name: "Update Org", Owner: owner.ID}
	if err := a.db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.db.Create(&Membership{Org: org.ID, UID: owner.ID, Role: membershipAdmin}).Error; err != nil {
		t.Fatal(err)
	}
	result, err := a.newEvent(publicEventRequest(t, "/api/event", encode(object{
		"Org": org.ID, "Title": "夜间骑行", "Visibility": "public", "Details": "沿江轻松骑行",
		"Location": "江边公园南门", "Contact": "13800000000",
	})), actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	id := result.(int)

	request := publicEventRequest(t, "/api/event/"+strconv.Itoa(id)+"/visibility", encode(object{
		"Visibility": "private", "Details": "", "Location": "", "Contact": "",
	}))
	request.SetPathValue("id", strconv.Itoa(id))
	if _, err := a.updateEventVisibility(request, actor{ID: stranger.ID}); err == nil {
		t.Fatal("non-owner changed event visibility")
	} else {
		var issue problem
		if !errors.As(err, &issue) || issue.status != http.StatusForbidden {
			t.Fatalf("non-owner error = %v, want forbidden", err)
		}
	}

	request = publicEventRequest(t, "/api/event/"+strconv.Itoa(id)+"/visibility", encode(object{
		"Visibility": "private", "Details": "", "Location": "", "Contact": "",
	}))
	request.SetPathValue("id", strconv.Itoa(id))
	if _, err := a.updateEventVisibility(request, actor{ID: owner.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.publicEvent(id); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("unpublished event is still public: %v", err)
	}

	request = publicEventRequest(t, "/api/event/"+strconv.Itoa(id)+"/visibility", encode(object{
		"Visibility": "public", "Details": "", "Location": "江边", "Contact": "电话 13800000000",
	}))
	request.SetPathValue("id", strconv.Itoa(id))
	if _, err := a.updateEventVisibility(request, actor{ID: owner.ID}); err == nil {
		t.Fatal("publishing without details should fail")
	}

	handler := a.serve()
	publicReq := httptest.NewRequest(http.MethodGet, "/api/public/events", nil)
	publicResp := httptest.NewRecorder()
	handler.ServeHTTP(publicResp, publicReq)
	if publicResp.Code != http.StatusOK {
		t.Fatalf("anonymous public list status = %d, body=%s", publicResp.Code, publicResp.Body.String())
	}
	privateReq := httptest.NewRequest(http.MethodGet, "/api/public/events/"+strconv.Itoa(id), nil)
	privateResp := httptest.NewRecorder()
	handler.ServeHTTP(privateResp, privateReq)
	if privateResp.Code != http.StatusNotFound {
		t.Fatalf("private public-detail status = %d, want 404", privateResp.Code)
	}
	internalReq := httptest.NewRequest(http.MethodGet, "/api/event/"+strconv.Itoa(id), nil)
	internalResp := httptest.NewRecorder()
	handler.ServeHTTP(internalResp, internalReq)
	if internalResp.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous internal event status = %d, want 401", internalResp.Code)
	}
}
