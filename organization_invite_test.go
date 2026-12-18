package main

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func callOrgAction(t *testing.T, a *app, user actor, payload object) (object, error) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/org", strings.NewReader(encode(payload)))
	req.Header.Set("Content-Type", "application/json")
	result, err := a.org(req, user)
	if err != nil {
		return nil, err
	}
	return result.(object), nil
}

func orgViewsFor(t *testing.T, a *app, user actor) []orgView {
	t.Helper()
	state, err := a.state(httptest.NewRequest("GET", "/api/state", nil), user)
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	return state.(map[string]any)["orgs"].([]orgView)
}

func findOrgView(orgs []orgView, id int) (orgView, bool) {
	for _, org := range orgs {
		if org.ID == id {
			return org, true
		}
	}
	return orgView{}, false
}

func hasMember(org orgView, uid int) bool {
	for _, member := range org.Members {
		if member.ID == uid {
			return true
		}
	}
	return false
}

func TestUsernameInviteAndPrivacyMode(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "invite_owner", "Owner", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "invite_member", "Member", placeVisibilityActivity)

	created, err := callOrgAction(t, a, actor{ID: owner.ID}, object{"Action": "create", "Name": "Invite Test"})
	if err != nil {
		t.Fatal(err)
	}
	orgID := created["org"].(int)
	if err := a.db.Create(&Membership{Org: orgID, UID: member.ID, Role: membershipMember}).Error; err != nil {
		t.Fatal(err)
	}

	createReq := httptest.NewRequest("POST", "/api/admin/user", strings.NewReader(`{"Username":"newdirect","Password":"password123"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createdValue, err := a.createUser(createReq, actor{Admin: true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	directID := createdValue.(int)
	var direct User
	if err := a.db.First(&direct, directID).Error; err != nil {
		t.Fatal(err)
	}
	if direct.OrgInviteMode != orgInviteDirect {
		t.Fatalf("new user org invite mode = %q, want %q", direct.OrgInviteMode, orgInviteDirect)
	}

	found, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "find_user", "Org": orgID, "Username": "Direct",
	})
	if err != nil {
		t.Fatalf("find user: %v", err)
	}
	options := found["users"].([]orgUserOption)
	if len(options) != 1 {
		t.Fatalf("found users = %+v, want 1", options)
	}
	option := options[0]
	if option.ID != directID || option.Username != "newdirect" || option.Status != "" {
		t.Fatalf("found user = %+v", option)
	}

	_, err = callOrgAction(t, a, actor{ID: member.ID}, object{
		"Action": "find_user", "Org": orgID, "Username": "newdirect",
	})
	var issue problem
	if !errors.As(err, &issue) || issue.status != 403 {
		t.Fatalf("ordinary member find error = %v, want 403", err)
	}

	invited, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "invite_user", "Org": orgID, "User": option.ID,
	})
	if err != nil {
		t.Fatalf("direct invite: %v", err)
	}
	if invited["joined"] != true || invited["status"] != membershipMember {
		t.Fatalf("direct invite result = %+v", invited)
	}
	var membership Membership
	if err := a.db.Where("org = ? AND uid = ?", orgID, directID).First(&membership).Error; err != nil {
		t.Fatal(err)
	}
	if membership.Role != membershipMember {
		t.Fatalf("direct invitation role = %q, want member", membership.Role)
	}
	if _, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "invite_user", "Org": orgID, "User": option.ID,
	}); err == nil {
		t.Fatal("duplicate invitation should fail")
	}

	approval := createPrivacyTestUser(t, a, "manual_user", "Manual", placeVisibilityActivity)
	updateMode := func(body object) error {
		req := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(body)))
		req.Header.Set("Content-Type", "application/json")
		_, err := a.profile(req, actor{ID: approval.ID})
		return err
	}
	if err := updateMode(object{
		"ID": approval.ID, "Name": approval.Name, "Places": []Place{}, "OrgInviteMode": orgInviteApproval,
	}); err != nil {
		t.Fatalf("save invite mode: %v", err)
	}
	var stored User
	if err := a.db.First(&stored, approval.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.OrgInviteMode != orgInviteApproval {
		t.Fatalf("saved invite mode = %q, want approval", stored.OrgInviteMode)
	}
	if err := updateMode(object{"ID": approval.ID, "Name": approval.Name, "Places": []Place{}}); err != nil {
		t.Fatal(err)
	}
	if err := a.db.First(&stored, approval.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.OrgInviteMode != orgInviteApproval {
		t.Fatalf("omitted invite mode changed setting to %q", stored.OrgInviteMode)
	}
	if err := updateMode(object{
		"ID": approval.ID, "Name": approval.Name, "Places": []Place{}, "OrgInviteMode": "open",
	}); err == nil || !errors.As(err, &issue) || issue.status != 400 {
		t.Fatalf("invalid invite mode error = %v, want 400", err)
	}

	invited, err = callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "invite_user", "Org": orgID, "Username": approval.Username,
	})
	if err != nil {
		t.Fatalf("approval invite: %v", err)
	}
	if invited["joined"] != false || invited["status"] != membershipInvited {
		t.Fatalf("approval invite result = %+v", invited)
	}

	ownerOrg, ok := findOrgView(orgViewsFor(t, a, actor{ID: owner.ID}), orgID)
	if !ok {
		t.Fatal("owner should see organization")
	}
	var ownerSawInvite bool
	for _, item := range ownerOrg.Members {
		if item.ID == approval.ID {
			ownerSawInvite = item.Role == membershipInvited && item.Username == approval.Username
		}
	}
	if !ownerSawInvite {
		t.Fatalf("org admin should see pending invitation: %+v", ownerOrg.Members)
	}

	memberOrg, ok := findOrgView(orgViewsFor(t, a, actor{ID: member.ID}), orgID)
	if !ok || hasMember(memberOrg, approval.ID) {
		t.Fatalf("ordinary member saw pending invitation: %+v", memberOrg.Members)
	}

	approvalOrgs := orgViewsFor(t, a, actor{ID: approval.ID})
	approvalOrg, ok := findOrgView(approvalOrgs, orgID)
	if !ok || approvalOrg.Role != membershipInvited || len(approvalOrg.Members) != 0 {
		t.Fatalf("invitee organization view = %+v, want invited with no members", approvalOrg)
	}

	eventReq := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Org": orgID, "Title": "Invite Boundary", "Guests": []int{approval.ID},
	})))
	eventReq.Header.Set("Content-Type", "application/json")
	if _, err := a.newEvent(eventReq, actor{ID: owner.ID}); err == nil {
		t.Fatal("invited non-member should not be added to an event")
	}

	if _, err := callOrgAction(t, a, actor{ID: approval.ID}, object{
		"Action": "accept_invite", "Org": orgID,
	}); err != nil {
		t.Fatalf("accept invitation: %v", err)
	}
	approvalOrg, ok = findOrgView(orgViewsFor(t, a, actor{ID: approval.ID}), orgID)
	if !ok || approvalOrg.Role != membershipMember || !hasMember(approvalOrg, owner.ID) {
		t.Fatalf("accepted invitation view = %+v", approvalOrg)
	}

	decliner := createPrivacyTestUser(t, a, "invite_decliner", "Decliner", placeVisibilityActivity)
	if err := a.db.Model(&User{}).Where("id = ?", decliner.ID).Update("org_invite_mode", orgInviteApproval).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "invite_user", "Org": orgID, "User": decliner.ID,
	}); err != nil {
		t.Fatalf("invite decliner: %v", err)
	}
	if _, err := callOrgAction(t, a, actor{ID: decliner.ID}, object{
		"Action": "decline_invite", "Org": orgID,
	}); err != nil {
		t.Fatalf("decline invitation: %v", err)
	}
	if err := a.db.Where("org = ? AND uid = ?", orgID, decliner.ID).First(&Membership{}).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("declined invitation still exists: %v", err)
	}

	cancelled := createPrivacyTestUser(t, a, "invite_cancelled", "Cancelled", placeVisibilityActivity)
	if err := a.db.Model(&User{}).Where("id = ?", cancelled.ID).Update("org_invite_mode", orgInviteApproval).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "invite_user", "Org": orgID, "User": cancelled.ID,
	}); err != nil {
		t.Fatalf("invite cancelled user: %v", err)
	}
	if _, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "cancel_invite", "Org": orgID, "User": cancelled.ID,
	}); err != nil {
		t.Fatalf("cancel invitation: %v", err)
	}
	if err := a.db.Where("org = ? AND uid = ?", orgID, cancelled.ID).First(&Membership{}).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cancelled invitation still exists: %v", err)
	}
}

func TestFindUserFuzzySearchOrderAndWildcards(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "search_owner", "Owner", placeVisibilityActivity)
	for _, username := range []string{"alice", "alice_two", "my_alice_one", "bob_control"} {
		createPrivacyTestUser(t, a, username, username, placeVisibilityActivity)
	}
	created, err := callOrgAction(t, a, actor{ID: owner.ID}, object{"Action": "create", "Name": "Search Test"})
	if err != nil {
		t.Fatal(err)
	}
	orgID := created["org"].(int)

	result, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "find_user", "Org": orgID, "Username": "ALICE",
	})
	if err != nil {
		t.Fatalf("fuzzy search: %v", err)
	}
	users := result["users"].([]orgUserOption)
	want := []string{"alice", "alice_two", "my_alice_one"}
	if len(users) != len(want) {
		t.Fatalf("fuzzy matches = %+v, want %v", users, want)
	}
	for i, username := range want {
		if users[i].Username != username {
			t.Fatalf("match[%d] = %q, want %q", i, users[i].Username, username)
		}
	}

	result, err = callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "find_user", "Org": orgID, "Username": "%",
	})
	if err != nil {
		t.Fatalf("wildcard search: %v", err)
	}
	if got := result["users"].([]orgUserOption); len(got) != 0 {
		t.Fatalf("literal wildcard matched users: %+v", got)
	}

	for i := range 14 {
		createPrivacyTestUser(t, a, fmt.Sprintf("match_%02d", i), "Match", placeVisibilityActivity)
	}
	result, err = callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "find_user", "Org": orgID, "Username": "match_",
	})
	if err != nil {
		t.Fatalf("limited search: %v", err)
	}
	if got := result["users"].([]orgUserOption); len(got) != 12 {
		t.Fatalf("limited results = %d, want 12", len(got))
	}
}

func TestInviteLinkActivatesPendingAndInvitedUsers(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "link_owner", "Owner", placeVisibilityActivity)
	pending := createPrivacyTestUser(t, a, "link_pending", "Pending", placeVisibilityActivity)
	invited := createPrivacyTestUser(t, a, "link_invited", "Invited", placeVisibilityActivity)

	created, err := callOrgAction(t, a, actor{ID: owner.ID}, object{"Action": "create", "Name": "Link Test"})
	if err != nil {
		t.Fatal(err)
	}
	orgID := created["org"].(int)
	link, err := callOrgAction(t, a, actor{ID: owner.ID}, object{"Action": "invite", "Org": orgID})
	if err != nil {
		t.Fatal(err)
	}
	code := link["invite"].(string)
	if err := a.db.Create(&Membership{Org: orgID, UID: pending.ID, Role: membershipPending}).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.db.Create(&Membership{Org: orgID, UID: invited.ID, Role: membershipInvited}).Error; err != nil {
		t.Fatal(err)
	}

	for _, uid := range []int{pending.ID, invited.ID} {
		if _, err := callOrgAction(t, a, actor{ID: uid}, object{"Action": "join", "Invite": code}); err != nil {
			t.Fatalf("join invite link for user %d: %v", uid, err)
		}
		var membership Membership
		if err := a.db.Where("org = ? AND uid = ?", orgID, uid).First(&membership).Error; err != nil {
			t.Fatal(err)
		}
		if membership.Role != membershipMember {
			t.Fatalf("joined membership role for user %d = %q, want member", uid, membership.Role)
		}
	}
}
