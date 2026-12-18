package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func newAuthTestApp(t *testing.T) *app {
	t.Helper()
	var cfg config
	cfg.Database.Driver = "sqlite"
	cfg.Database.DSN = filepath.Join(t.TempDir(), "auth.db")
	db, err := openDB(cfg)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Create(&Setting{ID: 1, Data: encode(initialSettings(cfg))}).Error; err != nil {
		t.Fatalf("create settings: %v", err)
	}
	return &app{db: db, cfg: cfg}
}

func authJSONRequest(t *testing.T, path, token string, payload any) *http.Request {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(encode(payload)))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	return request
}

func seedEmailCode(t *testing.T, a *app, email, code string) {
	t.Helper()
	record := EmailCode{Email: email, Hash: digest(email + code), Expires: time.Now().Unix() + 300}
	if err := a.db.Create(&record).Error; err != nil {
		t.Fatalf("create email code: %v", err)
	}
}

func loginWithCode(t *testing.T, a *app, email, code string) (string, User) {
	t.Helper()
	seedEmailCode(t, a, email, code)
	result, err := a.login(authJSONRequest(t, "/api/login", "", object{"Account": email, "Code": code}), actor{})
	if err != nil {
		t.Fatalf("code login: %v", err)
	}
	token := result.(object)["token"].(string)
	var user User
	if err := a.db.Where("email = ?", email).First(&user).Error; err != nil {
		t.Fatalf("load user: %v", err)
	}
	return token, user
}

func stateNeedsPasswordSetup(t *testing.T, a *app, uid int) bool {
	t.Helper()
	result, err := a.state(httptest.NewRequest(http.MethodGet, "/api/state", nil), actor{ID: uid})
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	return result.(object)["needs_password_setup"].(bool)
}

func TestCodeLoginCreatesAccountAndSetsPasswordOnce(t *testing.T) {
	a := newAuthTestApp(t)
	const email = "new@example.com"
	token, user := loginWithCode(t, a, email, "123456")
	if user.Password != "" || user.PasswordSetupSeen {
		t.Fatalf("new passwordless account = password %q, setup seen %v", user.Password, user.PasswordSetupSeen)
	}
	if !stateNeedsPasswordSetup(t, a, user.ID) {
		t.Fatal("first entry should require password setup")
	}
	other := Session{Token: digest("other-session"), UID: user.ID, Expires: time.Now().Unix() + 3600}
	if err := a.db.Create(&other).Error; err != nil {
		t.Fatalf("create other session: %v", err)
	}
	request := authJSONRequest(t, "/api/password/setup", token, object{"Password": "new-password"})
	if _, err := a.setupPassword(request, actor{ID: user.ID}); err != nil {
		t.Fatalf("setup password: %v", err)
	}
	var updated User
	if err := a.db.First(&updated, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(updated.Password), []byte("new-password")) != nil {
		t.Fatal("password hash was not updated")
	}
	if !updated.PasswordSetupSeen {
		t.Fatal("setup prompt should be marked as seen")
	}
	if stateNeedsPasswordSetup(t, a, user.ID) {
		t.Fatal("password setup should not be required again")
	}
	var sessions int64
	if err := a.db.Model(&Session{}).Where("uid = ?", user.ID).Count(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	if sessions != 1 {
		t.Fatalf("sessions after setup = %d, want only current session", sessions)
	}
	request = authJSONRequest(t, "/api/password/setup", token, object{"Password": "another-password"})
	if _, err := a.setupPassword(request, actor{ID: user.ID}); err == nil {
		t.Fatal("setup endpoint should not replace an existing password")
	} else {
		var issue problem
		if !errors.As(err, &issue) || issue.status != http.StatusBadRequest {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestDismissPasswordSetupOnlyPromptsOnFirstEntry(t *testing.T) {
	a := newAuthTestApp(t)
	const email = "later@example.com"
	token, user := loginWithCode(t, a, email, "123456")
	if !stateNeedsPasswordSetup(t, a, user.ID) {
		t.Fatal("first entry should require password setup")
	}
	request := authJSONRequest(t, "/api/password/setup/dismiss", token, object{})
	if _, err := a.dismissPasswordSetup(request, actor{ID: user.ID}); err != nil {
		t.Fatalf("dismiss password setup: %v", err)
	}
	var updated User
	if err := a.db.First(&updated, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.Password != "" || !updated.PasswordSetupSeen {
		t.Fatalf("dismissed account = password %q, setup seen %v", updated.Password, updated.PasswordSetupSeen)
	}
	if stateNeedsPasswordSetup(t, a, user.ID) {
		t.Fatal("dismissed prompt should not remain pending")
	}
	loginWithCode(t, a, email, "654321")
	if stateNeedsPasswordSetup(t, a, user.ID) {
		t.Fatal("second entry should not show the prompt again")
	}
}

func TestCodeLoginKeepsExistingPasswordAndSkipsSetupPrompt(t *testing.T) {
	a := newAuthTestApp(t)
	const email = "existing@example.com"
	hash, err := bcrypt.GenerateFromPassword([]byte("existing-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	address := email
	user := User{
		Username:        "existing",
		Email:           &address,
		Password:        string(hash),
		Name:            "Existing",
		Places:          "[]",
		PlaceVisibility: placeVisibilityActivity,
		OrgInviteMode:   orgInviteDirect,
		Caps:            "{}",
		Quota:           3,
	}
	if err := a.db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	_, loggedIn := loginWithCode(t, a, email, "123456")
	if stateNeedsPasswordSetup(t, a, loggedIn.ID) {
		t.Fatal("account with a password should not be prompted")
	}
	var updated User
	if err := a.db.First(&updated, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(updated.Password), []byte("existing-password")) != nil {
		t.Fatal("code login changed the existing password")
	}
}
