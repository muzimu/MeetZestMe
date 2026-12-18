package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSanitizeAvatarSVGKeepsSafeShapes(t *testing.T) {
	input := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64">
		<defs>
			<linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
				<stop offset="0%" stop-color="#f00"/>
				<stop offset="100%" stop-color="#00f"/>
			</linearGradient>
			<clipPath id="c"><circle cx="32" cy="32" r="32"/></clipPath>
		</defs>
		<g clip-path="url(#c)">
			<rect width="64" height="64" fill="url(#g)"/>
			<path d="M10 10h20v20H10z" fill="#fff" opacity="0.8"/>
		</g>
	</svg>`
	output, ok := sanitizeAvatarSVG(input)
	if !ok {
		t.Fatal("expected sanitizeAvatarSVG to accept a safe SVG")
	}
	for _, want := range []string{
		`xmlns="http://www.w3.org/2000/svg"`,
		`viewBox="0 0 64 64"`,
		`width="120"`,
		`height="120"`,
		`linearGradient`,
		`clipPath`,
		`url(#g)`,
		`url(#c)`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("sanitized SVG missing %q:\n%s", want, output)
		}
	}
}

func TestSanitizeAvatarSVGStripsDangerousContent(t *testing.T) {
	input := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120" onload="alert(1)">
		<script>alert(2)</script>
		<a href="javascript:alert(3)"><circle cx="60" cy="60" r="50" fill="url(https://evil.example/x)" onclick="alert(4)"/></a>
		<foreignObject><div>bad</div></foreignObject>
		<image href="https://evil.example/a.png"/>
		<rect width="10" height="10" style="background:url(javascript:alert(5))" fill="red"/>
	</svg>`
	output, ok := sanitizeAvatarSVG(input)
	if !ok {
		t.Fatal("expected sanitizer to return a safe SVG")
	}
	for _, blocked := range []string{"script", "alert", "onload", "onclick", "javascript", "evil.example", "foreignObject", "image"} {
		if strings.Contains(output, blocked) {
			t.Fatalf("sanitized SVG still contains %q:\n%s", blocked, output)
		}
	}
	if !strings.Contains(output, `fill="red"`) {
		t.Fatalf("expected safe rect to remain:\n%s", output)
	}
}

func TestSanitizeAvatarSVGRejectsInvalidXML(t *testing.T) {
	for _, input := range []string{
		"",
		"<svg><circle></svg>",
		"<div><svg></svg></div>",
		"<svg>" + strings.Repeat("<g>", 40) + strings.Repeat("</g>", 40) + "</svg>",
	} {
		if output, ok := sanitizeAvatarSVG(input); ok {
			t.Fatalf("expected rejection for %q, got %s", input, output)
		}
	}
}

func TestUpdateAvatarStoresSanitizedSVGAndClears(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "avatar_save", "保存用户", placeVisibilityActivity)
	svg := `<svg viewBox="0 0 120 120" onload="alert(1)"><script>alert(2)</script><circle cx="60" cy="60" r="50" fill="#f2a98f"/></svg>`
	req := httptest.NewRequest(http.MethodPost, "/api/profile/avatar", strings.NewReader(encode(object{"Avatar": svg})))
	raw, err := a.updateAvatar(req, actor{ID: user.ID})
	if err != nil {
		t.Fatalf("updateAvatar: %v", err)
	}
	storedAvatar := raw.(map[string]any)["avatar"].(string)
	if !strings.Contains(storedAvatar, "<circle") || strings.Contains(storedAvatar, "script") || strings.Contains(storedAvatar, "onload") {
		t.Fatalf("stored avatar = %s", storedAvatar)
	}
	var stored User
	if err := a.db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Avatar != storedAvatar {
		t.Fatalf("db avatar does not match response")
	}

	invalid := httptest.NewRequest(http.MethodPost, "/api/profile/avatar", strings.NewReader(encode(object{"Avatar": "<svg><circle>"})))
	if _, err := a.updateAvatar(invalid, actor{ID: user.ID}); err == nil {
		t.Fatal("expected invalid SVG to be rejected")
	} else {
		var issue problem
		if !errors.As(err, &issue) || issue.status != http.StatusBadRequest {
			t.Fatalf("invalid SVG error = %v", err)
		}
	}

	clear := httptest.NewRequest(http.MethodPost, "/api/profile/avatar", strings.NewReader(encode(object{"Avatar": ""})))
	if _, err := a.updateAvatar(clear, actor{ID: user.ID}); err != nil {
		t.Fatalf("clear avatar: %v", err)
	}
	if err := a.db.First(&stored, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Avatar != "" {
		t.Fatalf("avatar after clear = %q", stored.Avatar)
	}
}

func TestAvatarIsExposedInStateMembersPublicPlacesAndGuests(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "avatar_owner", "Owner", placeVisibilityPublic)
	member := createPrivacyTestUser(t, a, "avatar_member", "Member", placeVisibilityActivity)
	ownerAvatar, ok := sanitizeAvatarSVG(`<svg viewBox="0 0 120 120"><circle cx="60" cy="60" r="50" fill="#f00"/></svg>`)
	if !ok {
		t.Fatal("prepare owner avatar")
	}
	memberAvatar, ok := sanitizeAvatarSVG(`<svg viewBox="0 0 120 120"><rect width="120" height="120" fill="#0f0"/></svg>`)
	if !ok {
		t.Fatal("prepare member avatar")
	}
	if err := a.db.Model(&User{}).Where("id = ?", owner.ID).Update("avatar", ownerAvatar).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.db.Model(&User{}).Where("id = ?", member.ID).Update("avatar", memberAvatar).Error; err != nil {
		t.Fatal(err)
	}

	org := Organization{Name: "Avatar Org", Owner: owner.ID}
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
	event := EventRow{Org: org.ID, Title: "Avatar Event", Owner: owner.ID}
	if err := a.db.Create(&event).Error; err != nil {
		t.Fatal(err)
	}
	place := Place{ID: "p", Name: "Place", Address: "Addr", Location: "116.397428,39.90923", City: "110000", Mode: "transit"}
	for _, uid := range []int{owner.ID, member.ID} {
		if err := a.db.Create(&EventGuest{Event: event.ID, UID: uid, Place: encode(place)}).Error; err != nil {
			t.Fatal(err)
		}
	}

	state, err := a.state(httptest.NewRequest(http.MethodGet, "/api/state", nil), actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	payload := state.(map[string]any)
	users := payload["users"].([]userView)
	if len(users) != 1 || users[0].Avatar != ownerAvatar {
		t.Fatalf("state users avatar = %+v", users)
	}
	orgs := payload["orgs"].([]orgView)
	if len(orgs) != 1 || len(orgs[0].Members) != 2 {
		t.Fatalf("state orgs = %+v", orgs)
	}
	memberAvatars := map[int]string{}
	for _, item := range orgs[0].Members {
		memberAvatars[item.ID] = item.Avatar
	}
	if memberAvatars[owner.ID] != ownerAvatar || memberAvatars[member.ID] != memberAvatar {
		t.Fatalf("member avatars = %+v", memberAvatars)
	}
	publicPlaces := payload["public_places"].([]publicPlaceView)
	if len(publicPlaces) != 1 || publicPlaces[0].Avatar != ownerAvatar {
		t.Fatalf("public places = %+v", publicPlaces)
	}

	loaded, err := a.loadEvent(event.ID, actor{ID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	guestAvatars := map[int]string{}
	for _, guest := range loaded.Guests {
		guestAvatars[guest.ID] = guest.Avatar
	}
	if guestAvatars[owner.ID] != ownerAvatar || guestAvatars[member.ID] != memberAvatar {
		t.Fatalf("guest avatars = %+v", guestAvatars)
	}
}
