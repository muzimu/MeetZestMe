package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	placeVisibilityActivity = "activity"
	placeVisibilityOrg      = "org"
	placeVisibilityPublic   = "public"
	eventVisibilityPrivate  = "private"
	eventVisibilityPublic   = "public"
	orgInviteDirect         = "direct"
	orgInviteApproval       = "approval"
	friendRequestDirect     = "direct"
	friendRequestApproval   = "approval"
	friendshipPending       = "pending"
	friendshipAccepted      = "accepted"
	membershipMember        = "member"
	membershipAdmin         = "admin"
	membershipPending       = "pending"
	membershipInvited       = "invited"
)

type User struct {
	ID                 int                  `gorm:"primaryKey"`
	Username           string               `gorm:"size:64;not null;uniqueIndex"`
	Email              *string              `gorm:"size:128;uniqueIndex"`
	Password           string               `gorm:"type:text;not null;default:''"`
	PasswordSetupSeen  bool                 `gorm:"not null;default:false"`
	Name               string               `gorm:"type:text;not null"`
	Avatar             string               `gorm:"type:text;not null;default:''"`
	Places             string               `gorm:"type:text;not null;default:'[]'"`
	Intercity          IntercityPreferences `gorm:"embedded"`
	PlaceVisibility    string               `gorm:"size:16;not null;default:'activity'"`
	OrgInviteMode      string               `gorm:"size:16;not null;default:'direct'"`
	FriendRequestMode  string               `gorm:"size:16;not null;default:'approval'"`
	FriendPlaceVisible *bool                `gorm:"not null;default:true"`
	// 我发起的活动里，参与人能否改其他人本次位置的默认值。
	DefaultGuestEditPlaces bool `gorm:"not null;default:true"`
	// 我发起的活动里，参与人能否移除其他参与人的默认值。
	DefaultGuestRemoveGuests bool   `gorm:"not null;default:false"`
	Quota                    int    `gorm:"not null;default:3"`
	Caps                     string `gorm:"type:text;not null;default:'{}'"`
}

func parsePlaceVisibility(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case placeVisibilityActivity:
		return placeVisibilityActivity, true
	case placeVisibilityOrg:
		return placeVisibilityOrg, true
	case placeVisibilityPublic:
		return placeVisibilityPublic, true
	default:
		return "", false
	}
}

func normalizePlaceVisibility(value string) string {
	if visibility, ok := parsePlaceVisibility(value); ok {
		return visibility
	}
	return placeVisibilityActivity
}

func parseEventVisibility(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", eventVisibilityPrivate:
		return eventVisibilityPrivate, true
	case eventVisibilityPublic:
		return eventVisibilityPublic, true
	default:
		return "", false
	}
}

func normalizeEventVisibility(value string) string {
	if visibility, ok := parseEventVisibility(value); ok {
		return visibility
	}
	return eventVisibilityPrivate
}

func parseOrgInviteMode(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case orgInviteDirect:
		return orgInviteDirect, true
	case orgInviteApproval:
		return orgInviteApproval, true
	default:
		return "", false
	}
}

func normalizeOrgInviteMode(value string) string {
	if mode, ok := parseOrgInviteMode(value); ok {
		return mode
	}
	return orgInviteDirect
}

func activeMembershipRole(role string) bool {
	return role == membershipMember || role == membershipAdmin
}

func parseFriendRequestMode(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case friendRequestApproval:
		return friendRequestApproval, true
	case friendRequestDirect:
		return friendRequestDirect, true
	default:
		return "", false
	}
}

func normalizeFriendRequestMode(value string) string {
	if mode, ok := parseFriendRequestMode(value); ok {
		return mode
	}
	return friendRequestApproval
}

func boolPointer(value bool) *bool {
	return &value
}

func friendPlaceVisibleToFriends(user User) bool {
	return user.FriendPlaceVisible == nil || *user.FriendPlaceVisible
}

type Friendship struct {
	ID        int    `gorm:"primaryKey"`
	UserA     int    `gorm:"not null;uniqueIndex:idx_friendships_pair"`
	UserB     int    `gorm:"not null;uniqueIndex:idx_friendships_pair"`
	Requester int    `gorm:"not null"`
	Status    string `gorm:"size:16;not null;default:'pending';index"`
	Created   int64  `gorm:"not null"`
	Updated   int64  `gorm:"not null"`
}

func (Friendship) TableName() string { return "friendships" }

type Session struct {
	Token   string `gorm:"primaryKey;size:64"`
	UID     int    `gorm:"not null;index"`
	Expires int64  `gorm:"not null;index"`
}

func (Session) TableName() string { return "sessions" }

type EmailCode struct {
	Email    string `gorm:"primaryKey;size:128"`
	Hash     string `gorm:"size:64;not null"`
	Expires  int64  `gorm:"not null"`
	Attempts int    `gorm:"not null;default:0"`
}

func (EmailCode) TableName() string { return "codes" }

type RateLimit struct {
	Key       string `gorm:"column:k;primaryKey;size:200"`
	UntilTime int64  `gorm:"not null"`
	Hits      int    `gorm:"not null"`
}

func (RateLimit) TableName() string { return "limits" }

type Organization struct {
	ID      int    `gorm:"primaryKey"`
	Name    string `gorm:"size:255;not null;uniqueIndex"`
	Owner   int    `gorm:"not null;index"`
	Invite  string `gorm:"size:64;index"`
	Expires int64  `gorm:"not null;default:0"`
}

func (Organization) TableName() string { return "orgs" }

type Membership struct {
	Org  int    `gorm:"primaryKey"`
	UID  int    `gorm:"primaryKey"`
	Role string `gorm:"size:16;not null"`
}

func (Membership) TableName() string { return "members" }

// 组织解散后保留原活动的访问规则。Org 为 0 专用于双人好友活动。
const dissolvedOrgID = -1

type EventRow struct {
	ID                int    `gorm:"primaryKey"`
	Org               int    `gorm:"not null;index"`
	Title             string `gorm:"type:text;not null"`
	Owner             int    `gorm:"not null"`
	Starts            string `gorm:"type:text;not null;default:''"`
	Visibility        string `gorm:"size:16;not null;default:'private'"`
	Details           string `gorm:"type:text;not null;default:''"`
	Location          string `gorm:"type:text;not null;default:''"`
	Contact           string `gorm:"type:text;not null;default:''"`
	Revision          int    `gorm:"not null;default:0"`
	GuestRevision     int    `gorm:"not null;default:0"`
	Result            string `gorm:"type:text;not null;default:''"`
	ActivePlan        int    `gorm:"not null;default:0"`
	AllowGuestSetPlan *bool  `gorm:"not null;default:true"`
	// 参与人能否改其他人本次位置；nil 视为开启。
	AllowGuestEditPlaces *bool `gorm:"not null;default:true"`
	// 参与人能否移除其他参与人。
	AllowGuestRemoveGuests bool `gorm:"not null;default:false"`
	Stale                  bool `gorm:"not null;default:false"`
}

func (EventRow) TableName() string { return "events" }

type EventPlan struct {
	Preferences string `gorm:"type:text;not null;default:'{}'" json:"-"`
	GuestHash   string `gorm:"size:64;not null;default:''" json:"-"`
	ID          int    `gorm:"primaryKey"`
	Event       int    `gorm:"not null;index"`
	Creator     int    `gorm:"not null;default:0"`
	Title       string `gorm:"type:text;not null"`
	Result      string `gorm:"type:text;not null"`
	Created     int64  `gorm:"not null"`
	Updated     int64  `gorm:"not null"`
}

func (EventPlan) TableName() string { return "plans" }

type EventViewState struct {
	Event int    `gorm:"primaryKey;autoIncrement:false"`
	UID   int    `gorm:"primaryKey;autoIncrement:false"`
	Plan  int    `gorm:"not null;default:0"`
	Sort  string `gorm:"size:16;not null;default:''"` // 仅用于迁移旧版活动级排序
}

type PlanSort struct {
	Plan int    `gorm:"primaryKey;autoIncrement:false"`
	UID  int    `gorm:"primaryKey;autoIncrement:false"`
	Sort string `gorm:"size:16;not null"`
}

type EventGuest struct {
	Event     int                  `gorm:"primaryKey"`
	UID       int                  `gorm:"primaryKey"`
	Place     string               `gorm:"type:text;not null"`
	Intercity IntercityPreferences `gorm:"embedded"`
}

func (EventGuest) TableName() string { return "guests" }

type ChatLog struct {
	LocalID    string `gorm:"size:64;not null;default:''"` // 个人模型的同步标识，平台对话为空。
	Plan       int    `gorm:"not null;default:0;index"`
	Intent     string `gorm:"size:16;not null;default:''"`
	VenueOrder string `gorm:"type:text;not null;default:'[]'"`
	Followups  string `gorm:"type:text;not null;default:'[]'"`
	ID         int    `gorm:"primaryKey"`
	Event      int    `gorm:"not null;index"`
	UID        int    `gorm:"not null"`
	Question   string `gorm:"type:text;not null"`
	Answer     string `gorm:"type:text;not null"`
	Model      string `gorm:"type:text;not null"`
	Created    int64  `gorm:"not null;index"`
}

func (ChatLog) TableName() string { return "chats" }

type DailyUsage struct {
	UID   int    `gorm:"primaryKey"`
	Day   string `gorm:"primaryKey;size:10"`
	Model string `gorm:"primaryKey;size:180"`
	Count int    `gorm:"not null;default:0"`
}

func (DailyUsage) TableName() string { return "usage" }

type AIUsageLog struct {
	ID        int    `gorm:"primaryKey"`
	UID       int    `gorm:"not null;index"`
	Day       string `gorm:"size:10;not null"`
	Model     string `gorm:"size:180;not null"`
	Remaining int    `gorm:"not null"`
	Quota     int    `gorm:"not null"`
	Created   int64  `gorm:"not null;index"`
}

func (AIUsageLog) TableName() string { return "ai_usage_logs" }

type Setting struct {
	ID   int    `gorm:"primaryKey"`
	Data string `gorm:"type:text;not null"`
}

func (Setting) TableName() string { return "settings" }

var models = []any{&User{}, &Session{}, &EmailCode{}, &RateLimit{}, &Friendship{}, &Organization{}, &Membership{}, &EventRow{}, &EventPlan{}, &EventViewState{}, &PlanSort{}, &EventGuest{}, &ChatLog{}, &DailyUsage{}, &AIUsageLog{}, &Setting{}}

func openDB(cfg config) (*gorm.DB, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Database.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	gormLogger := logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{
		SlowThreshold:             2 * time.Second,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
		Colorful:                  false,
	})
	gormConfig := &gorm.Config{Logger: gormLogger, TranslateError: true}
	var db *gorm.DB
	var err error
	switch driver {
	case "sqlite", "sqlite3":
		dsn := cfg.Database.DSN
		if dsn == "" {
			dsn = "data/meet.db"
			if err := os.MkdirAll("data", 0700); err != nil {
				return nil, err
			}
		}
		db, err = gorm.Open(sqlite.Open(dsn), gormConfig)
		if err == nil {
			sqlDB, sqlErr := db.DB()
			if sqlErr == nil {
				// ponytail: SQLite uses one connection to serialize quota reservations. Use PostgreSQL for concurrent production load.
				sqlDB.SetMaxOpenConns(1)
			}
		}
	case "postgres", "postgresql", "pg", "pgx":
		if strings.TrimSpace(cfg.Database.DSN) == "" {
			return nil, errors.New("database.dsn is required for PostgreSQL")
		}
		db, err = gorm.Open(postgres.Open(cfg.Database.DSN), gormConfig)
		if err == nil {
			sqlDB, sqlErr := db.DB()
			if sqlErr == nil {
				sqlDB.SetMaxOpenConns(25)
				sqlDB.SetMaxIdleConns(5)
				sqlDB.SetConnMaxLifetime(30 * time.Minute)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported database.driver %q", cfg.Database.Driver)
	}
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(models...); err != nil {
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	if err := backfillIntercityPreferences(db); err != nil {
		return nil, fmt.Errorf("backfill intercity preferences: %w", err)
	}
	if err := backfillEventPlans(db); err != nil {
		return nil, fmt.Errorf("backfill event plans: %w", err)
	}
	if err := backfillPlanSorts(db); err != nil {
		return nil, fmt.Errorf("backfill plan sorts: %w", err)
	}
	if err := db.Exec(
		"UPDATE users SET place_visibility = ? WHERE place_visibility IS NULL OR place_visibility NOT IN (?, ?, ?)",
		placeVisibilityActivity,
		placeVisibilityActivity,
		placeVisibilityOrg,
		placeVisibilityPublic,
	).Error; err != nil {
		return nil, fmt.Errorf("backfill place visibility: %w", err)
	}
	if err := db.Exec(
		"UPDATE users SET org_invite_mode = ? WHERE org_invite_mode IS NULL OR org_invite_mode NOT IN (?, ?)",
		orgInviteDirect,
		orgInviteDirect,
		orgInviteApproval,
	).Error; err != nil {
		return nil, fmt.Errorf("backfill organization invite mode: %w", err)
	}
	if err := db.Exec(
		"UPDATE users SET friend_request_mode = ? WHERE friend_request_mode IS NULL OR friend_request_mode NOT IN (?, ?)",
		friendRequestApproval,
		friendRequestApproval,
		friendRequestDirect,
	).Error; err != nil {
		return nil, fmt.Errorf("backfill friend request mode: %w", err)
	}
	if err := db.Exec("UPDATE users SET friend_place_visible = TRUE WHERE friend_place_visible IS NULL").Error; err != nil {
		return nil, fmt.Errorf("backfill friend place visibility: %w", err)
	}
	if err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_lower ON users (LOWER(username))").Error; err != nil {
		return nil, fmt.Errorf("create case-insensitive username index: %w", err)
	}
	return db, nil
}

// 旧活动会复制默认地点的偏好，仅把与个人默认不同的已选项视为本次修改。
func backfillIntercityPreferences(db *gorm.DB) error {
	const mode, transfer = `%"IntercityMode"%`, `%"TransferMode"%`
	return db.Transaction(func(tx *gorm.DB) error {
		var users []User
		if err := tx.Select("id", "places").Where("places LIKE ? OR places LIKE ?", mode, transfer).Find(&users).Error; err != nil {
			return err
		}
		for _, user := range users {
			var legacy []IntercityPreferences
			if err := json.Unmarshal([]byte(user.Places), &legacy); err != nil || len(legacy) == 0 {
				continue
			}
			var places []Place
			if err := json.Unmarshal([]byte(user.Places), &places); err != nil {
				continue
			}
			if err := tx.Model(&user).Updates(map[string]any{
				"places": encode(places), "intercity_mode": legacy[0].IntercityMode, "transfer_mode": legacy[0].TransferMode,
			}).Error; err != nil {
				return err
			}
		}
		var guests []guestWithDefaults
		if err := guestsWithDefaults(tx).Where("guests.place LIKE ? OR guests.place LIKE ?", mode, transfer).Scan(&guests).Error; err != nil {
			return err
		}
		for _, guest := range guests {
			var legacy struct {
				Place
				IntercityPreferences
			}
			if err := json.Unmarshal([]byte(guest.Place), &legacy); err != nil {
				continue
			}
			defaults := guest.Defaults.withDefaults(IntercityPreferences{})
			if legacy.IntercityMode == defaults.IntercityMode {
				legacy.IntercityMode = ""
			}
			if legacy.TransferMode == defaults.TransferMode {
				legacy.TransferMode = ""
			}
			if err := tx.Model(&EventGuest{}).Where("event = ? AND uid = ?", guest.Event, guest.UID).Updates(map[string]any{
				"place": encode(legacy.Place), "intercity_mode": legacy.IntercityMode, "transfer_mode": legacy.TransferMode,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// backfillEventPlans 把升级前只保存了一份 Result 的活动迁移为可切换的方案。
func backfillEventPlans(db *gorm.DB) error {
	var events []EventRow
	if err := db.Where("result <> ''").Find(&events).Error; err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, event := range events {
		var count int64
		if err := db.Model(&EventPlan{}).Where("event = ?", event.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		var result Result
		if err := json.Unmarshal([]byte(event.Result), &result); err != nil {
			continue
		}
		title := strings.TrimSpace(result.Options.Keyword)
		if title == "" {
			title = "历史方案"
		}
		plan := EventPlan{Event: event.ID, Title: title, Result: event.Result, Created: now, Updated: now}
		if err := db.Create(&plan).Error; err != nil {
			return err
		}
		if err := db.Model(&EventRow{}).Where("id = ?", event.ID).Update("active_plan", plan.ID).Error; err != nil {
			return err
		}
	}
	// 旧版在出行信息变化时会清空方案，因此留存的方案可用升级时的信息补齐。
	missing := db.Model(&EventPlan{}).Select("event").Where("guest_hash = ''")
	var pending []EventRow
	if err := db.Select("id", "stale").Where("id IN (?)", missing).Find(&pending).Error; err != nil {
		return err
	}
	for _, event := range pending {
		guests, err := loadEventGuests(db, event.ID)
		if err != nil {
			return err
		}
		hash := guestHash(guests)
		if event.Stale {
			hash = "unknown" // 更早版本已标过期的方案无法还原原始出发地。
		}
		if err := db.Model(&EventPlan{}).Where("event = ? AND guest_hash = ''", event.ID).Update("guest_hash", hash).Error; err != nil {
			return err
		}
	}
	return nil
}

func backfillPlanSorts(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO plan_sorts (plan, uid, sort)
			SELECT v.plan, v.uid, v.sort FROM event_view_states v
			JOIN plans p ON p.id = v.plan AND p.event = v.event
			WHERE v.sort <> '' ON CONFLICT (plan, uid) DO NOTHING`).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE event_view_states SET sort = '' WHERE sort <> ''").Error
	})
}

func seed(db *gorm.DB, cfg config) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var admin User
		err := tx.Where("LOWER(username) = ?", "muzimu").First(&admin).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if !validPassword(cfg.AdminPassword) {
				return errors.New("请在 config.yaml 中设置 8–72 字节的 admin_password")
			}
			hash, hashErr := bcrypt.GenerateFromPassword([]byte(cfg.AdminPassword), bcrypt.DefaultCost)
			if hashErr != nil {
				return hashErr
			}
			admin = User{
				Username:           "muzimu",
				Name:               "muzimu",
				Password:           string(hash),
				Places:             "[]",
				PlaceVisibility:    placeVisibilityActivity,
				OrgInviteMode:      orgInviteDirect,
				FriendRequestMode:  friendRequestApproval,
				FriendPlaceVisible: boolPointer(true),
				Caps:               "{}",
				Quota:              3,
			}
			if err = tx.Create(&admin).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var setting Setting
		err = tx.First(&setting, 1).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Create(&Setting{ID: 1, Data: encode(initialSettings(cfg))}).Error
		}
		return err
	})
}

func openApp(cfg config) (*app, error) {
	db, err := openDB(cfg)
	if err != nil {
		return nil, err
	}
	if err = seed(db, cfg); err != nil {
		return nil, err
	}
	return &app{db: db, cfg: cfg, maps: newMapClient(cfg.Amap.Web)}, nil
}

func (a *app) transaction(fn func(*gorm.DB) error) error {
	return a.db.Transaction(fn)
}

func lock(tx *gorm.DB) *gorm.DB {
	if tx.Name() == "postgres" {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}
