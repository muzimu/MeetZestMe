package main

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func openPrivacyTestApp(t *testing.T) *app {
	t.Helper()
	db, err := openDB(config{
		Database: struct {
			Driver string `yaml:"driver"`
			DSN    string `yaml:"dsn"`
		}{
			Driver: "sqlite",
			DSN:    filepath.Join(t.TempDir(), "privacy.db"),
		},
	})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Create(&Setting{
		ID:   1,
		Data: encode(settings{Models: []string{"deepseek-flash"}, Prompts: map[string]string{}}),
	}).Error; err != nil {
		t.Fatal(err)
	}
	return &app{db: db}
}

func createPrivacyTestUser(t *testing.T, a *app, username, label, visibility string) User {
	t.Helper()
	place := Place{
		ID:       "test-" + username,
		Name:     label,
		Address:  "测试地址",
		Location: "116.397428,39.90923",
		City:     "110000",
		Label:    label,
		Mode:     "transit",
	}
	user := User{
		Username:        username,
		Name:            label,
		Places:          encode([]Place{place}),
		PlaceVisibility: visibility,
		OrgInviteMode:   orgInviteDirect,
		Quota:           3,
		Caps:            "{}",
	}
	if err := a.db.Create(&user).Error; err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	return user
}

func TestPlaceVisibilityScopes(t *testing.T) {
	a := openPrivacyTestApp(t)
	viewer := createPrivacyTestUser(t, a, "viewer", "Viewer Home", placeVisibilityActivity)
	activityOnly := createPrivacyTestUser(t, a, "activity", "Activity Home", placeVisibilityActivity)
	orgVisible := createPrivacyTestUser(t, a, "org", "Org Home", placeVisibilityOrg)
	publicUser := createPrivacyTestUser(t, a, "public", "Public Home", placeVisibilityPublic)
	stranger := createPrivacyTestUser(t, a, "stranger", "Stranger Home", placeVisibilityPublic)

	org := Organization{Name: "Privacy Test Org", Owner: viewer.ID}
	if err := a.db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	for _, membership := range []Membership{
		{Org: org.ID, UID: viewer.ID, Role: "admin"},
		{Org: org.ID, UID: activityOnly.ID, Role: "member"},
		{Org: org.ID, UID: orgVisible.ID, Role: "member"},
		{Org: org.ID, UID: publicUser.ID, Role: "member"},
	} {
		if err := a.db.Create(&membership).Error; err != nil {
			t.Fatal(err)
		}
	}

	state, err := a.state(httptest.NewRequest("GET", "/api/state", nil), actor{ID: viewer.ID})
	if err != nil {
		t.Fatal(err)
	}
	payload := state.(map[string]any)
	orgViews := payload["orgs"].([]orgView)
	if len(orgViews) != 1 {
		t.Fatalf("orgs = %d, want 1", len(orgViews))
	}
	members := map[int]memberView{}
	for _, member := range orgViews[0].Members {
		members[member.ID] = member
	}
	if member := members[viewer.ID]; member.Place == nil || member.Place.Label != "Viewer Home" {
		t.Fatalf("self place should be visible, got %+v", member)
	}
	if member := members[activityOnly.ID]; member.Place != nil || !member.HasPlace || member.PlaceVisibility != placeVisibilityActivity {
		t.Fatalf("activity-only place leaked to org admin: %+v", member)
	}
	if member := members[orgVisible.ID]; member.Place == nil || member.Place.Label != "Org Home" {
		t.Fatalf("organization-visible place hidden from org member: %+v", member)
	}
	if member := members[publicUser.ID]; member.Place == nil || member.Place.Label != "Public Home" {
		t.Fatalf("public place hidden from org member: %+v", member)
	}

	publicPlaces := payload["public_places"].([]publicPlaceView)
	publicIDs := map[int]bool{}
	for _, item := range publicPlaces {
		publicIDs[item.ID] = true
	}
	if !publicIDs[publicUser.ID] || !publicIDs[stranger.ID] {
		t.Fatalf("public places = %+v, want both public users", publicPlaces)
	}
	if publicIDs[viewer.ID] || publicIDs[activityOnly.ID] || publicIDs[orgVisible.ID] {
		t.Fatalf("non-public user exposed in public places: %+v", publicPlaces)
	}

	outsiderState, err := a.state(httptest.NewRequest("GET", "/api/state", nil), actor{ID: stranger.ID})
	if err != nil {
		t.Fatal(err)
	}
	outsiderPayload := outsiderState.(map[string]any)
	if len(outsiderPayload["orgs"].([]orgView)) != 0 {
		t.Fatal("outsider should not see another organization's members")
	}
	outsiderPublic := outsiderPayload["public_places"].([]publicPlaceView)
	if len(outsiderPublic) != 2 {
		t.Fatalf("outsider public places = %d, want 2", len(outsiderPublic))
	}

	adminState, err := a.state(httptest.NewRequest("GET", "/api/state", nil), actor{ID: viewer.ID, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	adminPayload := adminState.(map[string]any)
	adminUsers := adminPayload["users"].([]userView)
	adminPlaces := map[int]string{}
	for _, user := range adminUsers {
		if len(user.Places) > 0 {
			adminPlaces[user.ID] = user.Places[0].Label
		}
	}
	if adminPlaces[activityOnly.ID] != "Activity Home" {
		t.Fatalf("platform admin should see every user's place: %+v", adminPlaces)
	}
}

func TestProfilePlaceVisibility(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "profile", "Profile Home", placeVisibilityActivity)

	update := func(body string) error {
		req := httptest.NewRequest("POST", "/api/profile", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		_, err := a.profile(req, actor{ID: user.ID})
		return err
	}
	if err := update(fmt.Sprintf(`{"ID":%d,"Name":"Profile Home","Places":[],"PlaceVisibility":"org"}`, user.ID)); err != nil {
		t.Fatal(err)
	}
	var stored User
	if err := a.db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.PlaceVisibility != placeVisibilityOrg {
		t.Fatalf("visibility = %q, want org", stored.PlaceVisibility)
	}

	if err := update(fmt.Sprintf(`{"ID":%d,"Name":"Profile Home","Places":[]}`, user.ID)); err != nil {
		t.Fatal(err)
	}
	if err := a.db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.PlaceVisibility != placeVisibilityOrg {
		t.Fatalf("omitted visibility changed setting to %q", stored.PlaceVisibility)
	}

	err := update(fmt.Sprintf(`{"ID":%d,"Name":"Profile Home","Places":[],"PlaceVisibility":"everyone"}`, user.ID))
	var issue problem
	if !errors.As(err, &issue) || issue.status != 400 {
		t.Fatalf("invalid visibility error = %v, want 400", err)
	}
}
