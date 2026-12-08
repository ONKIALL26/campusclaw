package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHostedConfiguration(t *testing.T) {
	valid := config{
		driver: "mysql", dsn: "fixture@tcp(db.example.test:4000)/campusclaw?tls=true",
		secure: true, qdrant: "http://127.0.0.1:6333", modelURL: "https://model.example.test/v1",
		modelName: "fixture", modelKey: "fixture",
	}
	value := valid
	if err := configureHosted(&value, "10000"); err != nil || !value.hosted || value.addr != "0.0.0.0:10000" {
		t.Fatalf("invalid hosted config: %v", err)
	}
	for _, test := range []struct {
		name string
		edit func(*config)
	}{
		{"demo", func(c *config) { c.demo = true }},
		{"insecure cookie", func(c *config) { c.secure = false }},
		{"ephemeral database", func(c *config) { c.driver = "sqlite" }},
		{"unencrypted database", func(c *config) { c.dsn = strings.ReplaceAll(c.dsn, "tls=true", "tls=false") }},
		{"unverified database", func(c *config) { c.dsn = strings.ReplaceAll(c.dsn, "tls=true", "tls=skip-verify") }},
		{"public vector port", func(c *config) { c.qdrant = "http://0.0.0.0:6333" }},
		{"unencrypted model", func(c *config) { c.modelURL = "http://model.example.test/v1" }},
		{"missing model secret", func(c *config) { c.modelKey = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := valid
			test.edit(&input)
			if err := configureHosted(&input, "10000"); err == nil {
				t.Fatal("incomplete or insecure configuration accepted")
			}
		})
	}
}

func TestHostedFixtureAndPrivateMCP(t *testing.T) {
	passwords := map[string]string{
		"ACCEPTANCE_TEACHER_PASSWORD": newID(), "ACCEPTANCE_STUDENT_PASSWORD": newID(),
		"ACCEPTANCE_B_STUDENT_PASSWORD": newID(),
	}
	for key, password := range passwords {
		t.Setenv(key, password)
	}
	vector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer vector.Close()
	cfg := config{driver: "sqlite", dsn: "file:" + filepath.Join(t.TempDir(), "hosted.db"), qdrant: vector.URL,
		secure: true, hosted: true, mcpToken: newID(), static: t.TempDir()}
	db, err := openStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := app{db: db, cfg: cfg, client: &http.Client{Timeout: time.Second}, limiter: newLoginLimits()}
	if err := a.initHosted(t.Context()); err != nil {
		t.Fatal(err)
	}
	web := a.routes()
	assertCode(t, request(t, web, "GET", "/healthz", "", nil), 200)
	assertCode(t, request(t, web, "POST", "/api/login", "", map[string]string{"username": "teacher", "password": "CampusDemo26!"}), 401)
	assertCode(t, request(t, web, "GET", "/mcp", "", nil), 404)
	teacher := request(t, web, "POST", "/api/login", "", map[string]string{"username": "acceptance-teacher", "password": passwords["ACCEPTANCE_TEACHER_PASSWORD"]})
	assertCode(t, teacher, 200)
	if !strings.Contains(teacher.header.Get("Set-Cookie"), "; Secure") {
		t.Fatal("secure cookie missing")
	}
	identity := unpack[struct{ Token string }](t, teacher)
	tools := request(t, web, "GET", "/api/mcp/tools", identity.Token, nil)
	assertCode(t, tools, 200)
	if len(unpack[[]toolInfo](t, tools)) != 2 {
		t.Fatal("cannot discover both private tools")
	}
	other := request(t, web, "POST", "/api/login", "", map[string]string{"username": "acceptance-student-b", "password": passwords["ACCEPTANCE_B_STUDENT_PASSWORD"]})
	assertCode(t, other, 200)
	otherIdentity := unpack[struct{ Token string }](t, other)
	assertCode(t, request(t, web, "GET", "/api/notes/"+sampleNote, otherIdentity.Token, nil), 404)
}
