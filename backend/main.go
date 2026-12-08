package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type app struct {
	db      *sql.DB
	cfg     config
	client  *http.Client
	limiter *loginLimits
}

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,39}$`)

func main() {
	cfg := settings()
	mode := "app"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	if mode == "health" {
		client := http.Client{Timeout: 2 * time.Second}
		resp, err := client.Get("http://127.0.0.1:" + env("HEALTH_PORT", "8080") + "/healthz")
		if err != nil {
			os.Exit(1)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	if mode == "hosted" {
		if err := configureHosted(&cfg, os.Getenv("PORT")); err != nil {
			log.Fatal(err)
		}
	}
	if cfg.demo && cfg.secure {
		log.Fatal("disable DEMO_MODE before enabling public deployment")
	}
	if !cfg.demo && len(cfg.mcpToken) < 24 {
		log.Fatal("MCP_TOKEN must contain at least 24 characters")
	}
	if (cfg.modelKey != "" || cfg.modelName != "" || cfg.modelURL != "") && (cfg.modelKey == "" || cfg.modelName == "" || cfg.modelURL == "") {
		log.Fatal("set LLM_BASE_URL, LLM_API_KEY and LLM_MODEL together")
	}
	db, err := openStore(cfg)
	if err != nil {
		log.Fatal("database unavailable; verify DB_DRIVER and DB_DSN")
	}
	defer db.Close()
	a := &app{db: db, cfg: cfg, client: &http.Client{Timeout: 23 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, limiter: newLoginLimits()}
	if mode == "add-user" {
		if len(os.Args) != 7 {
			log.Fatal("usage: add-user CLASS_ID CLASS_NAME USER DISPLAY_NAME ROLE; set ACCOUNT_PASSWORD")
		}
		if err := provision(db, os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6], os.Getenv("ACCOUNT_PASSWORD")); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Account created.")
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	var handler http.Handler
	switch mode {
	case "app", "hosted":
		if cfg.demo {
			if err := a.seed(); err != nil {
				log.Fatal(err)
			}
		}
		if cfg.hosted {
			if err := a.initHosted(ctx); err != nil {
				log.Fatal(err)
			}
		}
		go a.runWorker(ctx)
		go a.maintain(ctx)
		handler = a.routes()
	case "mcp":
		handler = a.mcpRoutes()
	default:
		log.Fatal("expected app, hosted, mcp, health or add-user")
	}
	server := &http.Server{Addr: cfg.addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	log.Printf("CampusClaw %s on %s", mode, cfg.addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func ok(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(data)
}

func fail(w http.ResponseWriter, code int, message string) {
	ok(w, code, map[string]string{"error": message})
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(w, 415, "请使用 application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "请求字段或格式有误")
		return false
	}
	return true
}

func bounded(value string, min, max int) bool {
	n := len([]rune(strings.TrimSpace(value)))
	return n >= min && n <= max
}

func status(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "未找到本班可访问的记录")
		return
	}
	fail(w, 500, "服务暂不可用，请重试")
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if a.db.PingContext(ctx) != nil {
		fail(w, 503, "数据库尚未就绪")
		return
	}
	if a.cfg.hosted && !a.vectorReady(ctx) {
		fail(w, 503, "向量服务尚未就绪")
		return
	}
	ok(w, 200, map[string]bool{"ready": true})
}

func sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		return err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.EqualFold(u.Host, r.Host)
	}
	return true
}

func (a *app) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", a.health)
	m.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) { ok(w, 200, map[string]bool{"demo": a.cfg.demo}) })
	m.HandleFunc("POST /api/login", a.login)
	m.HandleFunc("POST /api/logout", a.required("", a.logout))
	m.HandleFunc("GET /api/me", a.required("", func(w http.ResponseWriter, r *http.Request, u identity) { ok(w, 200, u) }))
	m.HandleFunc("GET /api/overview", a.required("", a.overview))
	m.HandleFunc("GET /api/notes", a.required("", a.listNotes))
	m.HandleFunc("POST /api/notes", a.required("teacher", a.createNote))
	m.HandleFunc("GET /api/notes/{id}", a.required("", a.getNote))
	m.HandleFunc("GET /api/search", a.required("", a.search))
	m.HandleFunc("GET /api/assignments", a.required("", a.assignments))
	m.HandleFunc("POST /api/assignments", a.required("teacher", a.publish))
	m.HandleFunc("POST /api/assignments/{id}/submit", a.required("student", a.submit))
	m.HandleFunc("GET /api/assignments/{id}/submissions", a.required("teacher", a.submissions))
	m.HandleFunc("PATCH /api/submissions/{id}/grade", a.required("teacher", a.teacherGrade))
	m.HandleFunc("GET /api/jobs/{id}", a.required("student", a.getJob))
	m.HandleFunc("POST /api/jobs/{id}/retry", a.required("student", a.retryJob))
	m.HandleFunc("GET /api/reviews", a.required("student", a.listReviews))
	m.HandleFunc("PATCH /api/reviews/{id}", a.required("student", a.updateReview))
	m.HandleFunc("POST /api/ask", a.required("student", a.ask))
	m.HandleFunc("GET /api/assistant", a.required("teacher", a.assistant))
	m.HandleFunc("PUT /api/assistant", a.required("teacher", a.configure))
	m.HandleFunc("GET /api/mcp/tools", a.required("teacher", a.discover))
	m.HandleFunc("GET /api/audit", a.required("teacher", a.auditList))
	m.HandleFunc("GET /api/metrics", a.required("teacher", a.metrics))
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "接口不存在") })
	m.Handle("/", http.FileServer(http.Dir(a.cfg.static)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method != "GET" && r.Method != "HEAD" && !sameOrigin(r) {
				fail(w, 403, "拒绝跨站请求")
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}

func token(r *http.Request) string {
	if t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); t != "" && t != r.Header.Get("Authorization") {
		return t
	}
	if c, err := r.Cookie("cc_session"); err == nil {
		return c.Value
	}
	return ""
}

func (a *app) required(role string, next func(http.ResponseWriter, *http.Request, identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		t := token(r)
		if len(t) != 64 {
			fail(w, 401, "请先登录")
			return
		}
		var u identity
		err := a.db.QueryRowContext(r.Context(), `SELECT u.id,u.username,u.name,u.role,u.class_id,c.name FROM sessions s
			JOIN users u ON u.id=s.user_id JOIN classes c ON c.id=u.class_id WHERE s.token=? AND s.expires>?`, digest(t), time.Now().Unix()).
			Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.ClassID, &u.ClassName)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 401, "登录已过期")
			return
		}
		if err != nil {
			status(w, err)
			return
		}
		if role != "" && u.Role != role {
			a.logEvent(u, "permission.denied", r.URL.Path, "403", start)
			fail(w, 403, "当前角色无权操作")
			return
		}
		// Measure all authorized API requests, preserving the actual status even for streamed replies.
		rec := &responseStatus{ResponseWriter: w, code: 200}
		next(rec, r, u)
		if r.URL.Path != "/api/audit" && r.URL.Path != "/api/metrics" {
			a.logEvent(u, "http."+r.Method, normalizeRoute(r.URL.Path), strconv.Itoa(rec.code), start)
		}
	}
}

type responseStatus struct {
	http.ResponseWriter
	code int
}

func (w *responseStatus) WriteHeader(status int) {
	w.code = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseStatus) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func normalizeRoute(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if len(part) == 32 && slug.MatchString(part) {
			parts[i] = "{id}"
		}
	}
	return strings.Join(parts, "/")
}

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("campusclaw-unused-constant"), bcrypt.DefaultCost)

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	username := strings.ToLower(strings.TrimSpace(req.Username))
	if !slug.MatchString(username) || len(req.Password) > 72 {
		fail(w, 401, "账号或密码有误")
		return
	}
	if !a.limiter.take(r.RemoteAddr) {
		fail(w, 429, "登录尝试过多，请稍后重试")
		return
	}
	var u identity
	hash := string(dummyHash)
	err := a.db.QueryRowContext(r.Context(), `SELECT u.id,u.username,u.name,u.role,u.class_id,c.name,u.password_hash
		FROM users u JOIN classes c ON c.id=u.class_id WHERE u.username=?`, username).
		Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.ClassID, &u.ClassName, &hash)
	matched := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) == nil
	if !matched || err != nil {
		fail(w, 401, "账号或密码有误")
		return
	}
	key := newID() + newID()
	exp := time.Now().Add(12 * time.Hour)
	if _, err = a.db.ExecContext(r.Context(), "INSERT INTO sessions (token,user_id,expires) VALUES (?,?,?)", digest(key), u.ID, exp.Unix()); err != nil {
		status(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "cc_session", Value: key, Path: "/", HttpOnly: true, Secure: a.cfg.secure, SameSite: http.SameSiteStrictMode, Expires: exp})
	a.logEvent(u, "login", u.ID, "ok", time.Now())
	ok(w, 200, struct {
		identity
		Token string `json:"token,omitempty"`
	}{identity: u, Token: apiToken(r, key)})
}

func apiToken(r *http.Request, key string) string {
	if r.Header.Get("X-CampusClaw-Client") == "cli" {
		return key
	}
	return ""
}

func (a *app) logout(w http.ResponseWriter, r *http.Request, u identity) {
	if _, err := a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=?", digest(token(r))); err != nil {
		status(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "cc_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.cfg.secure, SameSite: http.SameSiteStrictMode})
	ok(w, 200, map[string]bool{"ok": true})
}
