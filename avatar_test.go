package main

import (
	"encoding/json"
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

func TestParseAvatarSeedsFromJSONAndList(t *testing.T) {
	jsonContent := "```json\n" + encode(object{"seeds": []string{"暖阳", "星夜", "薄荷", "暖阳"}}) + "\n```"
	seeds := parseAvatarSeeds(jsonContent)
	if len(seeds) != 3 || seeds[0] != "暖阳" || seeds[1] != "星夜" || seeds[2] != "薄荷" {
		t.Fatalf("seeds from JSON = %#v", seeds)
	}

	prose := "1. 海边散步\n- 咖啡香气\n• 森林薄荷"
	seeds = parseAvatarSeeds(prose)
	if len(seeds) != 3 || seeds[0] != "海边散步" || seeds[1] != "咖啡香气" || seeds[2] != "森林薄荷" {
		t.Fatalf("seeds from list = %#v", seeds)
	}

	if seeds := parseAvatarSeeds("抱歉，这次没有生成。"); len(seeds) != 0 {
		t.Fatalf("plain prose should not become seeds: %#v", seeds)
	}
	longSeed := strings.Repeat("长", maxAvatarSeedRunes+10)
	seeds = parseAvatarSeeds(encode(object{"seeds": []string{longSeed}}))
	if len(seeds) != 1 || []rune(seeds[0])[0] != '长' || len([]rune(seeds[0])) != maxAvatarSeedRunes {
		t.Fatalf("long seed was not bounded: %#v", seeds)
	}
}

func updateAvatarTestSettings(t *testing.T, a *app, upstream string) {
	t.Helper()
	data := encode(settings{
		URL:     upstream,
		Key:     "avatar-test-key",
		Model:   "deepseek-flash",
		Models:  []string{"deepseek-flash"},
		Prompts: map[string]string{},
	})
	if err := a.db.Model(&Setting{}).Where("id = ?", 1).Update("data", data).Error; err != nil {
		t.Fatalf("update settings: %v", err)
	}
}

func TestGenerateAvatarUsesPlatformAPIAndChargesQuota(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "avatar_gen", "头像用户", placeVisibilityActivity)
	var called bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("upstream path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer avatar-test-key" {
			t.Errorf("upstream auth = %q", r.Header.Get("Authorization"))
		}
		var payload struct {
			Model    string
			Stream   bool
			Messages []struct {
				Role    string
				Content string
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode upstream payload: %v", err)
		}
		if payload.Model != "deepseek-flash" || payload.Stream {
			t.Errorf("upstream model/stream = %q/%v", payload.Model, payload.Stream)
		}
		if len(payload.Messages) != 2 || !strings.Contains(payload.Messages[0].Content, "DiceBear Adventurer") ||
			!strings.Contains(payload.Messages[1].Content, "头像用户") {
			t.Errorf("upstream messages = %+v", payload.Messages)
		}
		content := encode(object{"seeds": []string{"暖阳小满", "海盐小满"}})
		response := encode(object{"choices": []object{{"message": object{"role": "assistant", "content": content}}}})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	defer upstream.Close()
	updateAvatarTestSettings(t, a, upstream.URL)

	req := httptest.NewRequest(http.MethodPost, "/api/profile/avatar/generate", strings.NewReader(`{}`))
	raw, err := a.generateAvatar(req, actor{ID: user.ID})
	if err != nil {
		t.Fatalf("generateAvatar: %v", err)
	}
	if !called {
		t.Fatal("upstream API was not called")
	}
	payload := raw.(map[string]any)
	seeds := payload["seeds"].([]string)
	if len(seeds) != 2 || seeds[0] != "暖阳小满" || seeds[1] != "海盐小满" || payload["style"] != "adventurer" {
		t.Fatalf("generated seeds = %#v", payload)
	}
	var logs []AIUsageLog
	if err := a.db.Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].UID != user.ID || logs[0].Remaining != 2 || logs[0].Quota != 3 || logs[0].Model != "deepseek-flash" {
		t.Fatalf("usage logs = %+v", logs)
	}
	var usages []DailyUsage
	if err := a.db.Find(&usages).Error; err != nil {
		t.Fatal(err)
	}
	if len(usages) != 1 || usages[0].Count != 1 {
		t.Fatalf("daily usage = %+v", usages)
	}
}

func TestGenerateAvatarRefundsWhenModelReturnsNoSeeds(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "avatar_fail", "失败用户", placeVisibilityActivity)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := "抱歉，这次没有生成。"
		_, _ = w.Write([]byte(encode(object{"choices": []object{{"message": object{"role": "assistant", "content": content}}}})))
	}))
	defer upstream.Close()
	updateAvatarTestSettings(t, a, upstream.URL)

	req := httptest.NewRequest(http.MethodPost, "/api/profile/avatar/generate", strings.NewReader(`{}`))
	if _, err := a.generateAvatar(req, actor{ID: user.ID}); err == nil {
		t.Fatal("expected error when model returns no seeds")
	}
	var logCount int64
	if err := a.db.Model(&AIUsageLog{}).Count(&logCount).Error; err != nil {
		t.Fatal(err)
	}
	var usages []DailyUsage
	if err := a.db.Find(&usages).Error; err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, item := range usages {
		used += item.Count
	}
	if logCount != 0 || used != 0 {
		t.Fatalf("failed generation left usage: logs=%d used=%d", logCount, used)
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
