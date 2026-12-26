package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func validPassword(s string) bool { return len(s) >= 8 && len(s) <= 72 }
func normalize(s string) string   { return strings.ToLower(strings.TrimSpace(s)) }
func clientIP(r *http.Request) string {
	if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
		return ip.String()
	}
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); forwarded != "" {
		if ip := net.ParseIP(forwarded); ip != nil {
			return ip.String()
		}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func (a *app) limit(key string, seconds, maxHits int) error {
	exceeded := false
	err := a.transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		var bucket RateLimit
		err := lock(tx).Where("k = ?", key).First(&bucket).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "k"}}, DoNothing: true}).Create(&RateLimit{Key: key, UntilTime: now + int64(seconds)}).Error; err != nil {
				return err
			}
			if err = lock(tx).Where("k = ?", key).First(&bucket).Error; err != nil {
				return err
			}
		}
		if err != nil {
			return err
		}
		if bucket.UntilTime <= now {
			bucket.UntilTime = now + int64(seconds)
			bucket.Hits = 1
		} else {
			bucket.Hits++
		}
		exceeded = bucket.Hits > maxHits
		return tx.Model(&RateLimit{}).Where("k = ?", key).Updates(map[string]any{"until_time": bucket.UntilTime, "hits": bucket.Hits}).Error
	})
	if err != nil {
		return err
	}
	if exceeded {
		return limited
	}
	return nil
}

func (a *app) sendCode(r *http.Request, _ actor) (any, error) {
	var input struct{ Email string }
	if err := decode(r, &input); err != nil {
		return nil, err
	}
	address := normalize(input.Email)
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || len(address) > 128 || !strings.Contains(strings.SplitN(address, "@", 2)[1], ".") {
		return nil, bad("请填写有效邮箱")
	}
	if err = a.limit("send:"+address, 60, 1); err != nil {
		return nil, err
	}
	if err = a.limit("mail:"+address, 3600, 5); err != nil {
		return nil, err
	}
	if err = a.limit("ip:"+clientIP(r), 3600, 30); err != nil {
		return nil, err
	}
	if err = a.limit("allmail", 3600, 200); err != nil {
		return nil, err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	hash := digest(address + code)
	cfg := a.cfg.Email
	opts := []gomail.Option{gomail.WithPort(cfg.Port), gomail.WithTimeout(12 * time.Second), gomail.WithSMTPAuth(gomail.SMTPAuthPlain), gomail.WithUsername(cfg.Username), gomail.WithPassword(cfg.Password)}
	if cfg.TLS == "ssl" {
		opts = append(opts, gomail.WithSSL())
	} else {
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	}
	client, err := gomail.NewClient(cfg.Host, opts...)
	if err != nil {
		return nil, err
	}
	msg := gomail.NewMsg()
	if err = msg.FromFormat(cfg.Name, cfg.From); err != nil {
		return nil, err
	}
	if err = msg.To(address); err != nil {
		return nil, err
	}
	msg.Subject("【碰个面】邮箱验证码")
	msg.SetBodyString(gomail.TypeTextPlain, "你的 MeetZestMe 验证码为 "+code+"，5 分钟内有效。请勿向他人透露。")
	record := EmailCode{Email: address, Hash: hash, Expires: time.Now().Unix() + 300}
	err = a.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "email"}}, DoUpdates: clause.AssignmentColumns([]string{"hash", "expires", "attempts"})}).Create(&record).Error
	if err != nil {
		return nil, err
	}
	if err = client.DialAndSendWithContext(r.Context(), msg); err != nil {
		a.db.Where("email = ? AND hash = ?", address, hash).Delete(&EmailCode{})
		return nil, problem{502, "邮件发送失败，请稍后重试"}
	}
	return true, nil
}

func (a *app) verify(email, code string) error {
	matched := false
	err := a.transaction(func(tx *gorm.DB) error {
		var record EmailCode
		if err := lock(tx).Where("email = ?", email).First(&record).Error; err != nil {
			return err
		}
		if record.Attempts >= 5 || record.Expires <= time.Now().Unix() {
			return bad("验证码错误或已失效")
		}
		record.Attempts++
		if record.Hash == digest(email+code) {
			matched = true
			record.Expires = 0
		}
		return tx.Model(&EmailCode{}).Where("email = ?", email).Updates(map[string]any{"attempts": record.Attempts, "expires": record.Expires}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bad("验证码错误或已失效")
	}
	if err != nil {
		return err
	}
	if !matched {
		return bad("验证码错误或已失效")
	}
	return nil
}

func joinInvite(tx *gorm.DB, uid int, invite string) (int, error) {
	var org Organization
	err := lock(tx).Where("invite = ? AND expires > ?", digest(invite), time.Now().Unix()).First(&org).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, bad("邀请已失效，请联系组织管理员")
	}
	if err != nil {
		return 0, err
	}
	var member Membership
	err = lock(tx).Where("org = ? AND uid = ?", org.ID, uid).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return org.ID, tx.Create(&Membership{Org: org.ID, UID: uid, Role: membershipMember}).Error
	}
	if err != nil {
		return 0, err
	}
	if member.Role == membershipPending || member.Role == membershipInvited {
		return org.ID, tx.Model(&Membership{}).Where("org = ? AND uid = ?", org.ID, uid).Update("role", membershipMember).Error
	}
	return org.ID, nil
}

func (a *app) login(r *http.Request, _ actor) (any, error) {
	var in struct {
		Account, Password, Code, Invite string
		Register                        bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := a.limit("login:"+clientIP(r), 60, 30); err != nil {
		return nil, err
	}
	account := normalize(in.Account)
	if !valid(account, 128) {
		return nil, bad("请输入邮箱或用户名")
	}
	var uid, org int
	var initialHash []byte
	if in.Register && (in.Code == "" || in.Password != "" && !validPassword(in.Password)) {
		return nil, bad("请输入验证码，密码如填写需 8–72 字节")
	}
	if in.Code != "" {
		if err := a.verify(account, in.Code); err != nil {
			return nil, err
		}
		if in.Register && in.Password != "" {
			var err error
			initialHash, err = bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if err != nil {
				return nil, err
			}
		}
	} else {
		var user User
		err := a.db.Where("LOWER(username) = ? OR email = ?", account, account).First(&user).Error
		if err != nil || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(in.Password)) != nil {
			return nil, bad("账号或密码错误")
		}
		uid = user.ID
	}
	session := token()
	now := time.Now().Unix()
	err := a.transaction(func(tx *gorm.DB) error {
		if in.Code != "" {
			var user User
			err := tx.Where("email = ?", account).First(&user).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				alias := "user_" + token()[:10]
				email := account
				user = User{
					Username:           alias,
					Email:              &email,
					Name:               "朋友" + alias[5:10],
					Password:           string(initialHash),
					Places:             "[]",
					PlaceVisibility:    placeVisibilityActivity,
					OrgInviteMode:      orgInviteDirect,
					FriendRequestMode:  friendRequestApproval,
					FriendPlaceVisible: boolPointer(true),
					Caps:               "{}",
					Quota:              3,
				}
				err = tx.Create(&user).Error
			} else if err == nil && in.Register {
				return bad("邮箱已注册，请直接登录")
			}
			if err != nil {
				return err
			}
			uid = user.ID
		}
		if in.Invite != "" {
			var err error
			org, err = joinInvite(tx, uid, in.Invite)
			if err != nil {
				return err
			}
		}
		if err := tx.Where("expires <= ?", now).Delete(&Session{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires <= ?", now).Delete(&EmailCode{}).Error; err != nil {
			return err
		}
		if err := tx.Where("until_time <= ?", now).Delete(&RateLimit{}).Error; err != nil {
			return err
		}
		return tx.Create(&Session{Token: digest(session), UID: uid, Expires: now + 2592000}).Error
	})
	if err != nil {
		return nil, err
	}
	return object{"token": session, "org": org}, nil
}
func (a *app) logout(r *http.Request, _ actor) (any, error) {
	return true, a.db.Where("token = ?", digest(bearer(r))).Delete(&Session{}).Error
}
func (a *app) password(r *http.Request, u actor) (any, error) {
	var in struct{ Password, Code string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !validPassword(in.Password) {
		return nil, bad("密码需为 8–72 字节")
	}
	var user User
	if err := a.db.First(&user, u.ID).Error; err != nil {
		return nil, err
	}
	if user.Email != nil && *user.Email != "" {
		if err := a.verify(*user.Email, in.Code); err != nil {
			return nil, err
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	err = a.transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&User{}).Where("id = ?", u.ID).Update("password", string(hash)).Error; err != nil {
			return err
		}
		return tx.Where("uid = ? AND token <> ?", u.ID, digest(bearer(r))).Delete(&Session{}).Error
	})
	return true, err
}

func (a *app) setupPassword(r *http.Request, u actor) (any, error) {
	var in struct{ Password string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !validPassword(in.Password) {
		return nil, bad("密码需为 8–72 字节")
	}
	var user User
	if err := a.db.First(&user, u.ID).Error; err != nil {
		return nil, err
	}
	if user.Password != "" {
		return nil, bad("账号已设置密码，请通过修改密码流程更新")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	err = a.transaction(func(tx *gorm.DB) error {
		result := tx.Model(&User{}).Where("id = ? AND password = ''", u.ID).Updates(map[string]any{
			"password":            string(hash),
			"password_setup_seen": true,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return bad("账号已设置密码，请通过修改密码流程更新")
		}
		return tx.Where("uid = ? AND token <> ?", u.ID, digest(bearer(r))).Delete(&Session{}).Error
	})
	if err != nil {
		return nil, err
	}
	return true, nil
}

func (a *app) dismissPasswordSetup(r *http.Request, u actor) (any, error) {
	var in struct{}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	err := a.db.Model(&User{}).Where("id = ? AND password = ''", u.ID).Update("password_setup_seen", true).Error
	return true, err
}

var usernameRE = regexp.MustCompile(`^[a-zA-Z0-9_\p{Han}.-]{2,32}$`)

func (a *app) createUser(r *http.Request, _ actor) (any, error) {
	var in struct{ Username, Password string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	in.Username = strings.TrimSpace(in.Username)
	if !usernameRE.MatchString(in.Username) || !validPassword(in.Password) {
		return nil, bad("用户名需 2–32 个中文、字母、数字或 _.-，密码需 8–72 字节")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	user := User{
		Username:           in.Username,
		Name:               in.Username,
		Password:           string(hash),
		Places:             "[]",
		PlaceVisibility:    placeVisibilityActivity,
		OrgInviteMode:      orgInviteDirect,
		FriendRequestMode:  friendRequestApproval,
		FriendPlaceVisible: boolPointer(true),
		Caps:               "{}",
		Quota:              3,
	}
	err = a.transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&User{}).Where("LOWER(username) = ?", strings.ToLower(user.Username)).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return bad("用户名已被占用")
		}
		if err := tx.Create(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return bad("用户名已被占用")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return user.ID, nil
}
func (a *app) profile(r *http.Request, u actor) (any, error) {
	var in struct {
		ID                       int
		Name                     string
		Places                   []Place
		Intercity                *IntercityPreferences
		PlaceVisibility          *string
		OrgInviteMode            *string
		FriendRequestMode        *string
		FriendPlaceVisible       *bool
		DefaultGuestEditPlaces   *bool
		DefaultGuestRemoveGuests *bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if u.ID != in.ID && !u.Admin {
		return nil, forbidden
	}
	if !valid(in.Name, 32) || len(in.Places) > 5 {
		return nil, bad("昵称限 32 个字，最多保存 5 个位置")
	}
	if in.Places == nil {
		in.Places = []Place{}
	}
	for i := range in.Places {
		if err := in.Places[i].validate(); err != nil {
			return nil, err
		}
	}
	updates := map[string]any{"name": strings.TrimSpace(in.Name), "places": encode(in.Places)}
	if in.Intercity != nil {
		if err := in.Intercity.validate(); err != nil {
			return nil, err
		}
		updates["intercity_mode"] = in.Intercity.IntercityMode
		updates["transfer_mode"] = in.Intercity.TransferMode
	}
	if in.PlaceVisibility != nil {
		visibility, ok := parsePlaceVisibility(*in.PlaceVisibility)
		if !ok {
			return nil, bad("无效的位置可见范围")
		}
		updates["place_visibility"] = visibility
	}
	if in.OrgInviteMode != nil {
		mode, ok := parseOrgInviteMode(*in.OrgInviteMode)
		if !ok {
			return nil, bad("无效的组织邀请模式")
		}
		updates["org_invite_mode"] = mode
	}
	if in.FriendRequestMode != nil {
		mode, ok := parseFriendRequestMode(*in.FriendRequestMode)
		if !ok {
			return nil, bad("无效的好友申请策略")
		}
		updates["friend_request_mode"] = mode
	}
	if in.FriendPlaceVisible != nil {
		updates["friend_place_visible"] = *in.FriendPlaceVisible
	}
	if in.DefaultGuestEditPlaces != nil {
		updates["default_guest_edit_places"] = *in.DefaultGuestEditPlaces
	}
	if in.DefaultGuestRemoveGuests != nil {
		updates["default_guest_remove_guests"] = *in.DefaultGuestRemoveGuests
	}
	err := a.transaction(func(tx *gorm.DB) error {
		var previous User
		if in.Intercity != nil {
			if err := lock(tx).Select("intercity_mode", "transfer_mode").First(&previous, in.ID).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&User{}).Where("id = ?", in.ID).Updates(updates).Error; err != nil {
			return err
		}
		return syncGuestDefaults(tx, in.ID, in.Places, previous.Intercity, in.Intercity)
	})
	return true, err
}
func (a *app) defaultPlace(r *http.Request, u actor) (any, error) {
	var in struct {
		Place *Place
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Place == nil {
		return nil, bad("请从高德搜索结果或地图中选择位置")
	}
	if err := in.Place.validate(); err != nil {
		return nil, err
	}
	place := *in.Place
	err := a.transaction(func(tx *gorm.DB) error {
		var user User
		if err := lock(tx).Select("id", "places").First(&user, u.ID).Error; err != nil {
			return err
		}
		places := []Place{place}
		for _, existing := range decodePlaces(user.Places) {
			if sameLocation(existing.Location, place.Location) {
				continue
			}
			places = append(places, existing)
		}
		if len(places) > 5 {
			places = places[:5]
		}
		if err := tx.Model(&User{}).Where("id = ?", u.ID).Update("places", encode(places)).Error; err != nil {
			return err
		}
		return syncGuestDefaults(tx, u.ID, places, user.Intercity, nil)
	})
	return true, err
}
func (a *app) quota(r *http.Request, _ actor) (any, error) {
	var in struct {
		ID    int
		Quota int
		Caps  map[string]int
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Quota < 0 || in.Quota > 100000 || len(in.Caps) > 200 {
		return nil, bad("额度超出范围")
	}
	for k, v := range in.Caps {
		if !valid(k, 180) || v < 0 || v > 100000 {
			return nil, bad("请检查模型额度")
		}
	}
	if in.Caps == nil {
		in.Caps = map[string]int{}
	}
	return true, a.db.Model(&User{}).Where("id = ?", in.ID).Updates(map[string]any{"quota": in.Quota, "caps": encode(in.Caps)}).Error
}
