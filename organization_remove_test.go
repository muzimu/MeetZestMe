package main

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

func requireRemoveMemberProblem(t *testing.T, err error, status int) {
	t.Helper()
	var issue problem
	if !errors.As(err, &issue) || issue.status != status {
		t.Fatalf("error = %v, want status %d", err, status)
	}
}

func removeTestMembershipExists(t *testing.T, a *app, orgID, uid int) bool {
	t.Helper()
	var membership Membership
	err := a.db.Where("org = ? AND uid = ?", orgID, uid).First(&membership).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false
	}
	if err != nil {
		t.Fatalf("load membership: %v", err)
	}
	return true
}

func TestOrgMemberRemovalPermissions(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "remove_owner", "Owner", placeVisibilityActivity)
	admin := createPrivacyTestUser(t, a, "remove_admin", "Admin", placeVisibilityActivity)
	peerAdmin := createPrivacyTestUser(t, a, "remove_peer_admin", "Peer Admin", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "remove_member", "Member", placeVisibilityActivity)
	pending := createPrivacyTestUser(t, a, "remove_pending", "Pending", placeVisibilityActivity)
	invited := createPrivacyTestUser(t, a, "remove_invited", "Invited", placeVisibilityActivity)

	created, err := callOrgAction(t, a, actor{ID: owner.ID}, object{"Action": "create", "Name": "Remove Permission Test"})
	if err != nil {
		t.Fatal(err)
	}
	orgID := created["org"].(int)
	for _, membership := range []Membership{
		{Org: orgID, UID: admin.ID, Role: membershipAdmin},
		{Org: orgID, UID: peerAdmin.ID, Role: membershipAdmin},
		{Org: orgID, UID: member.ID, Role: membershipMember},
		{Org: orgID, UID: pending.ID, Role: membershipPending},
		{Org: orgID, UID: invited.ID, Role: membershipInvited},
	} {
		if err := a.db.Create(&membership).Error; err != nil {
			t.Fatal(err)
		}
	}

	_, err = callOrgAction(t, a, actor{ID: member.ID}, object{
		"Action": "remove", "Org": orgID, "User": admin.ID,
	})
	requireRemoveMemberProblem(t, err, 403)

	_, err = callOrgAction(t, a, actor{ID: admin.ID}, object{
		"Action": "remove", "Org": orgID, "User": owner.ID,
	})
	requireRemoveMemberProblem(t, err, 403)
	if !removeTestMembershipExists(t, a, orgID, owner.ID) {
		t.Fatal("owner should not be removed by an organization admin")
	}

	_, err = callOrgAction(t, a, actor{ID: admin.ID}, object{
		"Action": "remove", "Org": orgID, "User": peerAdmin.ID,
	})
	requireRemoveMemberProblem(t, err, 403)
	if !removeTestMembershipExists(t, a, orgID, peerAdmin.ID) {
		t.Fatal("organization admin should not remove another organization admin")
	}

	_, err = callOrgAction(t, a, actor{ID: admin.ID}, object{
		"Action": "remove", "Org": orgID, "User": admin.ID,
	})
	requireRemoveMemberProblem(t, err, 400)
	if !removeTestMembershipExists(t, a, orgID, admin.ID) {
		t.Fatal("organization admin should not remove themselves")
	}

	for _, uid := range []int{pending.ID, invited.ID} {
		_, err = callOrgAction(t, a, actor{ID: admin.ID}, object{
			"Action": "remove", "Org": orgID, "User": uid,
		})
		requireRemoveMemberProblem(t, err, 400)
		if !removeTestMembershipExists(t, a, orgID, uid) {
			t.Fatalf("non-active membership %d should not be removed", uid)
		}
	}

	if _, err := callOrgAction(t, a, actor{ID: admin.ID}, object{
		"Action": "remove", "Org": orgID, "User": member.ID,
	}); err != nil {
		t.Fatalf("organization admin remove member: %v", err)
	}
	if removeTestMembershipExists(t, a, orgID, member.ID) {
		t.Fatal("removed member still has a membership")
	}
	if _, ok := findOrgView(orgViewsFor(t, a, actor{ID: member.ID}), orgID); ok {
		t.Fatal("removed member should no longer see the organization")
	}
	_, err = callOrgAction(t, a, actor{ID: admin.ID}, object{
		"Action": "remove", "Org": orgID, "User": member.ID,
	})
	requireRemoveMemberProblem(t, err, 400)

	if _, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "remove", "Org": orgID, "User": peerAdmin.ID,
	}); err != nil {
		t.Fatalf("owner remove peer admin: %v", err)
	}
	if removeTestMembershipExists(t, a, orgID, peerAdmin.ID) {
		t.Fatal("removed organization admin still has a membership")
	}

	_, err = callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "remove", "Org": orgID, "User": owner.ID,
	})
	requireRemoveMemberProblem(t, err, 400)
	if !removeTestMembershipExists(t, a, orgID, owner.ID) {
		t.Fatal("owner should not remove themselves")
	}

	reinvited, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "invite_user", "Org": orgID, "User": member.ID,
	})
	if err != nil || reinvited["joined"] != true {
		t.Fatalf("reinvite removed member = %+v, %v", reinvited, err)
	}
}

func TestPlatformAdminRemovesAnyOrgMember(t *testing.T) {
	a := openPrivacyTestApp(t)
	platform := createPrivacyTestUser(t, a, "remove_platform", "Platform", placeVisibilityActivity)
	ownerA := createPrivacyTestUser(t, a, "remove_owner_a", "Owner A", placeVisibilityActivity)
	adminA := createPrivacyTestUser(t, a, "remove_admin_a", "Admin A", placeVisibilityActivity)
	memberB := createPrivacyTestUser(t, a, "remove_member_b", "Member B", placeVisibilityActivity)
	ownerB := createPrivacyTestUser(t, a, "remove_owner_b", "Owner B", placeVisibilityActivity)

	createdA, err := callOrgAction(t, a, actor{ID: ownerA.ID}, object{"Action": "create", "Name": "Platform Remove A"})
	if err != nil {
		t.Fatal(err)
	}
	orgA := createdA["org"].(int)
	if err := a.db.Create(&Membership{Org: orgA, UID: adminA.ID, Role: membershipAdmin}).Error; err != nil {
		t.Fatal(err)
	}
	createdB, err := callOrgAction(t, a, actor{ID: ownerB.ID}, object{"Action": "create", "Name": "Platform Remove B"})
	if err != nil {
		t.Fatal(err)
	}
	orgB := createdB["org"].(int)
	if err := a.db.Create(&Membership{Org: orgB, UID: memberB.ID, Role: membershipMember}).Error; err != nil {
		t.Fatal(err)
	}

	platformActor := actor{ID: platform.ID, Admin: true}
	for _, target := range []struct {
		org int
		uid int
	}{
		{orgA, ownerA.ID},
		{orgA, adminA.ID},
		{orgB, ownerB.ID},
		{orgB, memberB.ID},
	} {
		if _, err := callOrgAction(t, a, platformActor, object{
			"Action": "remove", "Org": target.org, "User": target.uid,
		}); err != nil {
			t.Fatalf("platform admin remove org %d user %d: %v", target.org, target.uid, err)
		}
		if removeTestMembershipExists(t, a, target.org, target.uid) {
			t.Fatalf("platform-removed membership org %d user %d still exists", target.org, target.uid)
		}
	}

	if _, ok := findOrgView(orgViewsFor(t, a, actor{ID: ownerA.ID}), orgA); ok {
		t.Fatal("removed owner should no longer see the organization")
	}
	if _, ok := findOrgView(orgViewsFor(t, a, actor{ID: ownerB.ID}), orgB); ok {
		t.Fatal("removed owner B should no longer see the organization")
	}
	platformOrgs := orgViewsFor(t, a, platformActor)
	if _, ok := findOrgView(platformOrgs, orgA); !ok {
		t.Fatal("organization A should remain after removing its members")
	}
	if _, ok := findOrgView(platformOrgs, orgB); !ok {
		t.Fatal("organization B should remain after removing its members")
	}
}
