package app

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func callFriendAction(t *testing.T, a *app, user actor, payload object) (object, error) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/friend", strings.NewReader(encode(payload)))
	req.Header.Set("Content-Type", "application/json")
	result, err := a.friend(req, user)
	if err != nil {
		return nil, err
	}
	return result.(object), nil
}

func makeAcceptedFriends(t *testing.T, a *app, first, second User) {
	t.Helper()
	userA, userB := friendPair(first.ID, second.ID)
	if err := a.db.Create(&Friendship{
		UserA: userA, UserB: userB, Requester: first.ID, Status: friendshipAccepted,
		Created: 1, Updated: 1,
	}).Error; err != nil {
		t.Fatalf("create friendship: %v", err)
	}
}

func statePayload(t *testing.T, a *app, user actor) map[string]any {
	t.Helper()
	state, err := a.state(httptest.NewRequest("GET", "/api/state", nil), user)
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	return state.(map[string]any)
}

func TestFriendExactSearchApprovalAndVisibility(t *testing.T) {
	a := openPrivacyTestApp(t)
	alice := createPrivacyTestUser(t, a, "Alice", "Alice Home", placeVisibilityActivity)
	bob := createPrivacyTestUser(t, a, "bob", "Bob Home", placeVisibilityActivity)

	var stored User
	if err := a.db.First(&stored, alice.ID).Error; err != nil {
		t.Fatal(err)
	}
	if normalizeFriendRequestMode(stored.FriendRequestMode) != friendRequestApproval {
		t.Fatalf("default friend request mode = %q, want approval", stored.FriendRequestMode)
	}
	if !friendPlaceVisibleToFriends(stored) {
		t.Fatal("default friend place visibility must be enabled")
	}

	partial := httptest.NewRequest("POST", "/api/admin/user", strings.NewReader(`{"Username":"direct_friend","Password":"password123"}`))
	partial.Header.Set("Content-Type", "application/json")
	directValue, err := a.createUser(partial, actor{Admin: true})
	if err != nil {
		t.Fatalf("create direct user: %v", err)
	}
	var direct User
	if err := a.db.First(&direct, directValue.(int)).Error; err != nil {
		t.Fatal(err)
	}
	if direct.FriendRequestMode != friendRequestApproval {
		t.Fatalf("new user friend request mode = %q, want approval", direct.FriendRequestMode)
	}

	if _, err := callFriendAction(t, a, actor{ID: bob.ID}, object{"Action": "search", "Username": "Ali"}); err == nil {
		t.Fatal("partial username must not match")
	}
	found, err := callFriendAction(t, a, actor{ID: bob.ID}, object{"Action": "search", "Username": "ALICE"})
	if err != nil {
		t.Fatalf("exact username search: %v", err)
	}
	candidate := found["user"].(friendCandidate)
	if candidate.ID != alice.ID || candidate.Relation != "none" {
		t.Fatalf("candidate = %+v", candidate)
	}

	sent, err := callFriendAction(t, a, actor{ID: bob.ID}, object{"Action": "request", "User": alice.ID})
	if err != nil {
		t.Fatalf("send friend request: %v", err)
	}
	if sent["status"] != friendshipPending {
		t.Fatalf("request status = %v, want pending", sent["status"])
	}
	aliceState := statePayload(t, a, actor{ID: alice.ID})
	requests := aliceState["friend_requests"].(friendRequestsView)
	if len(requests.Incoming) != 1 || requests.Incoming[0].ID != bob.ID {
		t.Fatalf("incoming requests = %+v", requests.Incoming)
	}
	if friends := aliceState["friends"].([]friendView); len(friends) != 0 {
		t.Fatalf("friends before approval = %+v", friends)
	}

	if _, err := callFriendAction(t, a, actor{ID: alice.ID}, object{"Action": "accept", "User": bob.ID}); err != nil {
		t.Fatalf("accept friend request: %v", err)
	}
	bobState := statePayload(t, a, actor{ID: bob.ID})
	friends := bobState["friends"].([]friendView)
	if len(friends) != 1 {
		t.Fatalf("friends after approval = %+v", friends)
	}
	if friends[0].ID != alice.ID || friends[0].Place == nil || friends[0].Place.Address != "测试地址" ||
		friends[0].Place.Mode != "transit" || !friends[0].HasPlace || !friends[0].FriendPlaceVisible {
		t.Fatalf("friend default place = %+v", friends[0])
	}

	hideReq := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": alice.ID, "Name": alice.Name, "Places": decodePlaces(alice.Places), "FriendPlaceVisible": false,
	})))
	if _, err := a.profile(hideReq, actor{ID: alice.ID}); err != nil {
		t.Fatalf("hide default place from friends: %v", err)
	}
	bobState = statePayload(t, a, actor{ID: bob.ID})
	friends = bobState["friends"].([]friendView)
	if len(friends) != 1 || friends[0].Place != nil || !friends[0].HasPlace || friends[0].FriendPlaceVisible {
		t.Fatalf("hidden friend place leaked: %+v", friends)
	}
	showReq := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": alice.ID, "Name": alice.Name, "Places": decodePlaces(alice.Places), "FriendPlaceVisible": true,
	})))
	if _, err := a.profile(showReq, actor{ID: alice.ID}); err != nil {
		t.Fatalf("show default place to friends: %v", err)
	}
	bobState = statePayload(t, a, actor{ID: bob.ID})
	friends = bobState["friends"].([]friendView)
	if len(friends) != 1 || friends[0].Place == nil || !friends[0].FriendPlaceVisible {
		t.Fatalf("visible friend place missing: %+v", friends)
	}
}

func TestFriendDirectModeProfileAndReciprocalAccept(t *testing.T) {
	a := openPrivacyTestApp(t)
	first := createPrivacyTestUser(t, a, "first", "First", placeVisibilityActivity)
	second := createPrivacyTestUser(t, a, "second", "Second", placeVisibilityActivity)
	third := createPrivacyTestUser(t, a, "third", "Third", placeVisibilityActivity)

	profileReq := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": second.ID, "Name": second.Name, "Places": decodePlaces(second.Places),
		"FriendRequestMode": friendRequestDirect, "FriendPlaceVisible": false,
	})))
	if _, err := a.profile(profileReq, actor{ID: second.ID}); err != nil {
		t.Fatalf("save direct friend mode: %v", err)
	}
	var stored User
	if err := a.db.First(&stored, second.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.FriendRequestMode != friendRequestDirect {
		t.Fatalf("stored friend mode = %q, want direct", stored.FriendRequestMode)
	}
	if friendPlaceVisibleToFriends(stored) {
		t.Fatal("friend place visibility was not saved as hidden")
	}
	profileReq = httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": second.ID, "Name": "Second Renamed", "Places": decodePlaces(second.Places),
	})))
	if _, err := a.profile(profileReq, actor{ID: second.ID}); err != nil {
		t.Fatalf("save profile without friend mode: %v", err)
	}
	if err := a.db.First(&stored, second.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.FriendRequestMode != friendRequestDirect {
		t.Fatalf("omitted friend mode changed setting to %q", stored.FriendRequestMode)
	}
	if friendPlaceVisibleToFriends(stored) {
		t.Fatal("omitted friend place visibility changed setting")
	}
	invalidReq := httptest.NewRequest("POST", "/api/profile", strings.NewReader(encode(object{
		"ID": second.ID, "Name": second.Name, "Places": decodePlaces(second.Places),
		"FriendRequestMode": "open",
	})))
	if _, err := a.profile(invalidReq, actor{ID: second.ID}); err == nil {
		t.Fatal("invalid friend policy must be rejected")
	}

	directResult, err := callFriendAction(t, a, actor{ID: first.ID}, object{"Action": "request", "User": second.ID})
	if err != nil {
		t.Fatalf("direct friend request: %v", err)
	}
	if directResult["status"] != friendshipAccepted {
		t.Fatalf("direct result = %+v", directResult)
	}
	friends := statePayload(t, a, actor{ID: first.ID})["friends"].([]friendView)
	if len(friends) != 1 || friends[0].ID != second.ID {
		t.Fatalf("direct friends = %+v", friends)
	}

	if _, err := callFriendAction(t, a, actor{ID: third.ID}, object{"Action": "request", "User": first.ID}); err != nil {
		t.Fatalf("first send pending request: %v", err)
	}
	reciprocal, err := callFriendAction(t, a, actor{ID: first.ID}, object{"Action": "request", "User": third.ID})
	if err != nil {
		t.Fatalf("reciprocal request: %v", err)
	}
	if reciprocal["status"] != friendshipAccepted {
		t.Fatalf("reciprocal result = %+v", reciprocal)
	}
}

func TestSingleFriendEventCanPublishWhileKeepingInternalPrivacy(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "pair_owner", "Pair Owner", placeVisibilityActivity)
	friend := createPrivacyTestUser(t, a, "pair_friend", "Pair Friend", placeVisibilityActivity)
	stranger := createPrivacyTestUser(t, a, "pair_stranger", "Pair Stranger", placeVisibilityActivity)
	makeAcceptedFriends(t, a, owner, friend)

	req := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Title": "双人私密聚会", "Starts": "", "Visibility": "private", "Org": 0, "Friends": []int{friend.ID},
	})))
	value, err := a.newEvent(req, actor{ID: owner.ID, Admin: true})
	if err != nil {
		t.Fatalf("create pair event: %v", err)
	}
	eventID := value.(int)
	var record EventRow
	if err := a.db.First(&record, eventID).Error; err != nil {
		t.Fatal(err)
	}
	if record.Org != 0 || record.Visibility != eventVisibilityPrivate {
		t.Fatalf("pair event = %+v", record)
	}
	var orgCount int64
	a.db.Model(&Organization{}).Count(&orgCount)
	if orgCount != 0 {
		t.Fatalf("pair event created %d organizations", orgCount)
	}
	var guests []EventGuest
	a.db.Where("event = ?", eventID).Order("uid").Find(&guests)
	if len(guests) != 2 {
		t.Fatalf("pair guests = %+v", guests)
	}
	if loaded, err := a.loadEvent(eventID, actor{ID: friend.ID}); err != nil || loaded.Org != 0 {
		t.Fatalf("friend load event = %+v, %v", loaded, err)
	}
	for _, outsider := range []actor{{ID: stranger.ID}, {ID: stranger.ID, Admin: true}} {
		if _, err := a.loadEvent(eventID, outsider); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("outsider %+v load error = %v, want not found", outsider, err)
		}
	}

	for _, viewer := range []actor{{ID: owner.ID}, {ID: friend.ID}, {ID: stranger.ID, Admin: true}} {
		payload := statePayload(t, a, viewer)
		events := payload["events"].([]eventView)
		found := false
		for _, event := range events {
			if event.ID == eventID {
				found = true
			}
		}
		isParticipant := viewer.ID == owner.ID || viewer.ID == friend.ID
		if found != isParticipant {
			t.Fatalf("viewer %+v sees pair event = %v, want %v", viewer, found, isParticipant)
		}
	}

	if events, err := a.listPublicEvents(); err != nil || len(events) != 0 {
		t.Fatalf("private pair public events = %+v, %v", events, err)
	}

	publicReq := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Title": "可以直接公开的双人聚会", "Visibility": "public", "Details": "详情", "Location": "地点", "Contact": "联系",
		"Org": 0, "Friends": []int{friend.ID},
	})))
	publicValue, err := a.newEvent(publicReq, actor{ID: owner.ID})
	if err != nil {
		t.Fatalf("create public pair event: %v", err)
	}
	publicID := publicValue.(int)
	var publicRecord EventRow
	if err := a.db.First(&publicRecord, publicID).Error; err != nil {
		t.Fatal(err)
	}
	if publicRecord.Org != 0 || publicRecord.Visibility != eventVisibilityPublic {
		t.Fatalf("public pair event = %+v", publicRecord)
	}
	a.db.Model(&Organization{}).Count(&orgCount)
	if orgCount != 0 {
		t.Fatalf("public pair event created %d organizations", orgCount)
	}

	friendPublishReq := httptest.NewRequest("POST", "/api/event/"+strconv.Itoa(eventID)+"/visibility", strings.NewReader(encode(object{
		"Visibility": "public", "Details": "详情", "Location": "地点", "Contact": "联系",
	})))
	friendPublishReq.SetPathValue("id", strconv.Itoa(eventID))
	if _, err := a.updateEventVisibility(friendPublishReq, actor{ID: friend.ID}); err == nil {
		t.Fatal("non-owner friend must not publish pair event")
	}
	visibilityReq := httptest.NewRequest("POST", "/api/event/"+strconv.Itoa(eventID)+"/visibility", strings.NewReader(encode(object{
		"Visibility": "public", "Details": "详情", "Location": "地点", "Contact": "联系",
	})))
	visibilityReq.SetPathValue("id", strconv.Itoa(eventID))
	if _, err := a.updateEventVisibility(visibilityReq, actor{ID: owner.ID}); err != nil {
		t.Fatalf("publish pair event: %v", err)
	}
	var updated EventRow
	a.db.First(&updated, eventID)
	if updated.Visibility != eventVisibilityPublic {
		t.Fatalf("pair visibility changed to %q", updated.Visibility)
	}
	events, err := a.listPublicEvents()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("public events = %+v, want both pair events", events)
	}
	publicIDs := map[int]bool{}
	for _, event := range events {
		publicIDs[event.ID] = true
		if event.OrganizerName != owner.Name || event.OrganizationName != "" {
			t.Fatalf("public pair event metadata = %+v", event)
		}
	}
	if !publicIDs[eventID] || !publicIDs[publicID] {
		t.Fatalf("public pair event IDs = %+v, want %d and %d", publicIDs, eventID, publicID)
	}
	if detail, err := a.publicEvent(eventID); err != nil || detail.ID != eventID {
		t.Fatalf("public pair detail = %+v, %v", detail, err)
	}
	payload, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), friend.Name) || strings.Contains(string(payload), "测试地址") {
		t.Fatalf("public pair event leaked internal data: %s", payload)
	}
	for _, outsider := range []actor{{ID: stranger.ID}, {ID: stranger.ID, Admin: true}} {
		if _, err := a.loadEvent(eventID, outsider); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("outsider %+v accessed public pair internal event: %v", outsider, err)
		}
	}

	guestReq := httptest.NewRequest("POST", "/api/event/"+strconv.Itoa(eventID)+"/guest", strings.NewReader(encode(object{
		"User": stranger.ID,
	})))
	if _, err := a.guest(guestReq, actor{ID: owner.ID}); err == nil {
		t.Fatal("third user must not be added to pair event")
	}
	var guestCount int64
	a.db.Model(&EventGuest{}).Where("event = ?", eventID).Count(&guestCount)
	if guestCount != 2 {
		t.Fatalf("participant count after add attempt = %d, want 2", guestCount)
	}
}

func TestMultipleFriendsCreateOrganizationAndAllowRename(t *testing.T) {
	a := openPrivacyTestApp(t)
	owner := createPrivacyTestUser(t, a, "group_owner", "Group Owner", placeVisibilityActivity)
	first := createPrivacyTestUser(t, a, "friend_one", "Friend One", placeVisibilityActivity)
	second := createPrivacyTestUser(t, a, "friend_two", "Friend Two", placeVisibilityActivity)
	outsider := createPrivacyTestUser(t, a, "group_outsider", "Outsider", placeVisibilityActivity)
	makeAcceptedFriends(t, a, owner, first)
	makeAcceptedFriends(t, a, owner, second)

	req := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Title": "三人小聚", "Visibility": "private", "Org": 0, "Friends": []int{first.ID, second.ID},
	})))
	value, err := a.newEvent(req, actor{ID: owner.ID})
	if err != nil {
		t.Fatalf("create multi-friend event: %v", err)
	}
	eventID := value.(int)
	var event EventRow
	if err := a.db.First(&event, eventID).Error; err != nil {
		t.Fatal(err)
	}
	if event.Org == 0 {
		t.Fatal("multi-friend event must belong to an organization")
	}
	var org Organization
	if err := a.db.First(&org, event.Org).Error; err != nil {
		t.Fatal(err)
	}
	if want := "group_owner、friend_one、friend_two"; org.Name != want || org.Owner != owner.ID {
		t.Fatalf("auto organization = %+v, want name %q owner %d", org, want, owner.ID)
	}
	var memberships []Membership
	a.db.Where("org = ?", org.ID).Order("uid").Find(&memberships)
	roles := map[int]string{}
	for _, membership := range memberships {
		roles[membership.UID] = membership.Role
	}
	if len(roles) != 3 || roles[owner.ID] != membershipAdmin ||
		roles[first.ID] != membershipMember || roles[second.ID] != membershipMember {
		t.Fatalf("auto organization memberships = %+v", roles)
	}
	if _, exists := roles[outsider.ID]; exists {
		t.Fatal("outsider must not be added to auto organization")
	}
	var guests []EventGuest
	a.db.Where("event = ?", eventID).Order("uid").Find(&guests)
	if len(guests) != 3 {
		t.Fatalf("multi-friend guests = %+v", guests)
	}

	renamed, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "rename", "Org": org.ID, "Name": "三人周末小队",
	})
	if err != nil {
		t.Fatalf("rename organization: %v", err)
	}
	_ = renamed
	if err := a.db.First(&org, org.ID).Error; err != nil {
		t.Fatal(err)
	}
	if org.Name != "三人周末小队" {
		t.Fatalf("renamed organization = %q", org.Name)
	}
	if _, err := callOrgAction(t, a, actor{ID: first.ID}, object{
		"Action": "rename", "Org": org.ID, "Name": "成员不能改名",
	}); err == nil {
		t.Fatal("ordinary organization member must not rename")
	}
	if _, err := callOrgAction(t, a, actor{ID: owner.ID}, object{
		"Action": "promote", "Org": org.ID, "User": first.ID,
	}); err != nil {
		t.Fatalf("promote organization admin: %v", err)
	}
	if _, err := callOrgAction(t, a, actor{ID: first.ID}, object{
		"Action": "rename", "Org": org.ID, "Name": "组织管理员也能改名",
	}); err != nil {
		t.Fatalf("organization admin rename: %v", err)
	}
	if err := a.db.First(&org, org.ID).Error; err != nil {
		t.Fatal(err)
	}
	if org.Name != "组织管理员也能改名" {
		t.Fatalf("admin-renamed organization = %q", org.Name)
	}

	baseNameReq := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Title": "再聚一次", "Visibility": "private", "Org": 0, "Friends": []int{first.ID, second.ID},
	})))
	secondValue, err := a.newEvent(baseNameReq, actor{ID: owner.ID})
	if err != nil {
		t.Fatalf("create second multi-friend event: %v", err)
	}
	var secondEvent EventRow
	a.db.First(&secondEvent, secondValue.(int))
	var secondOrg Organization
	a.db.First(&secondOrg, secondEvent.Org)
	if want := "group_owner、friend_one、friend_two"; secondOrg.Name != want {
		t.Fatalf("reused base organization name = %q, want %q", secondOrg.Name, want)
	}
	duplicateReq := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Title": "第三次聚", "Visibility": "private", "Org": 0, "Friends": []int{first.ID, second.ID},
	})))
	thirdValue, err := a.newEvent(duplicateReq, actor{ID: owner.ID})
	if err != nil {
		t.Fatalf("create collision multi-friend event: %v", err)
	}
	var thirdEvent EventRow
	a.db.First(&thirdEvent, thirdValue.(int))
	var thirdOrg Organization
	a.db.First(&thirdOrg, thirdEvent.Org)
	if want := "group_owner、friend_one、friend_two（2）"; thirdOrg.Name != want {
		t.Fatalf("collision organization name = %q, want %q", thirdOrg.Name, want)
	}

	nonFriendReq := httptest.NewRequest("POST", "/api/event", strings.NewReader(encode(object{
		"Title": "不能带陌生人", "Visibility": "private", "Org": 0, "Friends": []int{first.ID, outsider.ID},
	})))
	if _, err := a.newEvent(nonFriendReq, actor{ID: owner.ID}); err == nil {
		t.Fatal("non-friend must not be included in friend event")
	}
}

type legacyFriendTestUser struct {
	ID                int     `gorm:"primaryKey"`
	Username          string  `gorm:"size:64;not null;uniqueIndex"`
	Email             *string `gorm:"size:128;uniqueIndex"`
	Password          string  `gorm:"type:text;not null;default:''"`
	PasswordSetupSeen bool    `gorm:"not null;default:false"`
	Name              string  `gorm:"type:text;not null"`
	Avatar            string  `gorm:"type:text;not null;default:''"`
	Places            string  `gorm:"type:text;not null;default:'[]'"`
	PlaceVisibility   string  `gorm:"size:16;not null;default:'activity'"`
	OrgInviteMode     string  `gorm:"size:16;not null;default:'direct'"`
	Quota             int     `gorm:"not null;default:3"`
	Caps              string  `gorm:"type:text;not null;default:'{}'"`
}

func (legacyFriendTestUser) TableName() string { return "users" }

type legacyFriendTestOrganization struct {
	ID      int    `gorm:"primaryKey"`
	Name    string `gorm:"size:64;not null;uniqueIndex"`
	Owner   int    `gorm:"not null;index"`
	Invite  string `gorm:"size:64;index"`
	Expires int64  `gorm:"not null;default:0"`
}

func (legacyFriendTestOrganization) TableName() string { return "orgs" }

func TestOpenDBMigratesFriendPolicyAndOrganizationName(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.AutoMigrate(&legacyFriendTestUser{}, &legacyFriendTestOrganization{}); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Create(&legacyFriendTestUser{
		Username: "legacy_user", Name: "Legacy", Places: "[]", PlaceVisibility: placeVisibilityActivity,
		OrgInviteMode: orgInviteDirect, Quota: 3, Caps: "{}",
	}).Error; err != nil {
		t.Fatal(err)
	}
	legacyName := strings.Repeat("组", 64)
	if err := legacy.Create(&legacyFriendTestOrganization{Name: legacyName, Owner: 1}).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := legacy.DB()
	_ = sqlDB.Close()

	cfg := config{Database: struct {
		Driver string `yaml:"driver"`
		DSN    string `yaml:"dsn"`
	}{Driver: "sqlite", DSN: dsn}}
	db, err := openDB(cfg)
	if err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	var migrated User
	if err := db.Where("username = ?", "legacy_user").First(&migrated).Error; err != nil {
		t.Fatal(err)
	}
	if migrated.FriendRequestMode != friendRequestApproval {
		t.Fatalf("migrated friend mode = %q, want approval", migrated.FriendRequestMode)
	}
	if !friendPlaceVisibleToFriends(migrated) {
		t.Fatal("migrated friend place visibility must default to visible")
	}
	var migratedOrg Organization
	if err := db.Where("name = ?", legacyName).First(&migratedOrg).Error; err != nil {
		t.Fatalf("legacy organization was not preserved: %v", err)
	}
	if err := db.Model(&User{}).Where("id = ?", migrated.ID).Update("friend_request_mode", "").Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ = db.DB()
	_ = sqlDB.Close()

	db, err = openDB(cfg)
	if err != nil {
		t.Fatalf("reopen migrated database: %v", err)
	}
	sqlDB, _ = db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.First(&migrated, migrated.ID).Error; err != nil {
		t.Fatal(err)
	}
	if migrated.FriendRequestMode != friendRequestApproval {
		t.Fatalf("backfilled friend mode = %q, want approval", migrated.FriendRequestMode)
	}
}
