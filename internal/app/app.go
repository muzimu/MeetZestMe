package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

type config struct {
	AdminPassword string `yaml:"admin_password"`
	Database      struct {
		Driver string `yaml:"driver"`
		DSN    string `yaml:"dsn"`
	} `yaml:"database"`
	Email struct {
		Host                     string `yaml:"smtp_host"`
		Port                     int    `yaml:"smtp_port"`
		Username, Password, From string
		Name                     string `yaml:"from_name"`
		TLS                      string `yaml:"tls_mode"`
	} `yaml:"email"`
	Amap struct{ Web, JS, Security string } `yaml:"amap"`
	AI   struct{ URL, Key, Model string }   `yaml:"ai"`
}

type app struct {
	db   *gorm.DB
	cfg  config
	maps *mapClient
	// 按对话合并进行中的推荐问题生成，避免刷新补生成与后台任务重复调用模型。
	followupFlights sync.Map
}

func encode(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
func token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func digest(s string) string          { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func integer(s string) int            { n, _ := strconv.Atoi(s); return n }
func valid(s string, maxLen int) bool { return strings.TrimSpace(s) != "" && len([]rune(s)) <= maxLen }
func today() string {
	return time.Now().In(time.FixedZone("CST", 8*3600)).Format(time.DateOnly)
}

type problem struct {
	status  int
	message string
}

func (e problem) Error() string { return e.message }
func bad(message string) error  { return problem{400, message} }

var forbidden = problem{403, "没有操作权限"}
var unauthorized = problem{401, "请重新登录"}
var limited = problem{429, "请求过于频繁，请稍后再试"}

type object = map[string]any

func reply(w http.ResponseWriter, v any, err error) {
	status := 200
	if err != nil {
		var issue problem
		switch {
		case errors.As(err, &issue):
			status = issue.status
			v = object{"error": issue.message}
		case errors.Is(err, gorm.ErrRecordNotFound):
			status = 404
			v = object{"error": "记录不存在或无权访问"}
		case errors.Is(err, gorm.ErrDuplicatedKey):
			status = 400
			v = object{"error": "名称或账号已被占用"}
		default:
			log.Printf("request error: %T", err)
			status = 500
			v = object{"error": "操作失败，请稍后重试"}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return bad("请检查输入内容")
	}
	return nil
}

type actor struct {
	ID    int
	Admin bool
}
type endpoint func(*http.Request, actor) (any, error)

func bearer(r *http.Request) string {
	v, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return v
}
func (a *app) authenticate(r *http.Request) (actor, error) {
	var u actor
	var session Session
	err := a.db.Where("token = ? AND expires > ?", digest(bearer(r)), time.Now().Unix()).First(&session).Error
	if err != nil {
		return u, unauthorized
	}
	var user User
	if err = a.db.Select("id", "username").First(&user, session.UID).Error; err != nil {
		return u, unauthorized
	}
	return actor{ID: user.ID, Admin: strings.EqualFold(user.Username, "muzimu")}, nil
}
func (a *app) serve() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/public/events", func(w http.ResponseWriter, r *http.Request) {
		result, err := a.publicEvents(r, actor{})
		reply(w, result, err)
	})
	mux.HandleFunc("GET /api/public/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		result, err := a.publicEventDetail(r, actor{})
		reply(w, result, err)
	})
	for path, fn := range map[string]endpoint{
		"POST /api/code": a.sendCode, "POST /api/login": a.login, "POST /api/logout": a.logout, "POST /api/password": a.password,
		"POST /api/password/setup": a.setupPassword, "POST /api/password/setup/dismiss": a.dismissPasswordSetup,
		"GET /api/state": a.state, "POST /api/profile": a.profile, "POST /api/profile/default-place": a.defaultPlace, "POST /api/admin/user": a.createUser, "POST /api/admin/quota": a.quota,
		"POST /api/profile/avatar": a.updateAvatar,
		"POST /api/friend":         a.friend,
		"POST /api/org":            a.org, "POST /api/event": a.newEvent, "GET /api/event/{id}": a.event, "POST /api/event/{id}/guest": a.guest,
		"DELETE /api/event/{id}":             a.deleteEvent,
		"POST /api/event/{id}/visibility":    a.updateEventVisibility,
		"POST /api/event/{id}/guest-edit":    a.updateGuestPermissions,
		"POST /api/event/{id}/plan":          a.selectPlan,
		"POST /api/event/{id}/local-chat":    a.syncLocalChat,
		"POST /api/event/{id}/suggest":       a.suggestChat,
		"DELETE /api/event/{id}/plan/{plan}": a.deletePlan,
		"POST /api/event/{id}/search":        a.search, "POST /api/event/{id}/prepare": a.prepare,
		"POST /api/admin/settings": a.updateSettings, "POST /api/admin/models": a.models, "GET /api/admin/usage": a.aiUsage, "GET /api/map": a.lookup,
	} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			var u actor
			if r.URL.Path != "/api/login" && r.URL.Path != "/api/code" {
				var err error
				u, err = a.authenticate(r)
				if err != nil {
					reply(w, nil, err)
					return
				}
				if strings.HasPrefix(r.URL.Path, "/api/admin/") && !u.Admin {
					reply(w, nil, forbidden)
					return
				}
			}
			result, err := fn(r, u)
			if path == "/api/logout" && err == nil {
				http.SetCookie(w, &http.Cookie{Name: "map_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteStrictMode})
			}
			reply(w, result, err)
		})
	}
	mux.HandleFunc("POST /api/event/{id}/chat", a.chat)
	mux.Handle("POST /mcp/{id}", a.mcpHandler())
	mux.HandleFunc("GET /api/sdk", a.mapProxy)
	mux.HandleFunc("GET /api/amap/{path...}", a.mapProxy)
	mux.HandleFunc("GET /_AMapService/{path...}", a.mapProxy)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		sqlDB, err := a.db.DB()
		if err == nil {
			err = sqlDB.PingContext(r.Context())
		}
		reply(w, "ok", err)
	})
	mux.Handle("GET /", http.FileServer(http.Dir("web/dist")))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		if !strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		mux.ServeHTTP(w, r)
	})
}

// Run starts the HTTP server using config.yaml from the working directory.
func Run() error {
	// 配置优先读取工作目录下的 config.yaml，本地开发放在 deploy/ 下时回退到该路径。
	path := "config.yaml"
	if _, statErr := os.Stat(path); statErr != nil {
		path = "deploy/config.yaml"
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg config
	if err = yaml.Unmarshal(content, &cfg); err != nil {
		return errors.New("config.yaml 格式错误")
	}
	a, err := openApp(cfg)
	if err != nil {
		return err
	}
	sqlDB, err := a.db.DB()
	if err != nil {
		return err
	}
	defer func() { _ = sqlDB.Close() }()
	srv := &http.Server{Addr: ":8080", Handler: a.serve(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 5 * time.Minute, IdleTimeout: 90 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}
