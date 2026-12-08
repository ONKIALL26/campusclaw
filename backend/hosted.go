package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

func configureHosted(cfg *config, portText string) error {
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1024 || port > 65535 {
		return errors.New("set PORT to an unprivileged listening port")
	}
	if cfg.demo || !cfg.secure || cfg.driver != "mysql" {
		return errors.New("hosted mode requires DEMO_MODE=0, COOKIE_SECURE=1 and a persistent MySQL-compatible database")
	}
	dsn, err := mysql.ParseDSN(cfg.dsn)
	if err != nil || dsn.Net != "tcp" || dsn.TLSConfig != "true" || dsn.AllowFallbackToPlaintext {
		return errors.New("hosted mode requires a MySQL tcp DSN with certificate verification (tls=true)")
	}
	model, err := url.Parse(cfg.modelURL)
	if err != nil || model.Scheme != "https" || model.Host == "" || model.User != nil || cfg.modelName == "" || cfg.modelKey == "" {
		return errors.New("hosted mode requires an HTTPS model endpoint, model and API key")
	}
	vector, err := url.Parse(cfg.qdrant)
	if err != nil || vector.Scheme != "http" || vector.Hostname() != "127.0.0.1" || vector.Port() == "" || vector.User != nil || vector.Path != "" || vector.RawQuery != "" || vector.Fragment != "" {
		return errors.New("hosted mode requires the private loopback Qdrant service")
	}
	cfg.addr = net.JoinHostPort("0.0.0.0", strconv.Itoa(port))
	cfg.hosted = true
	return nil
}

func hostedFixtureUsers() ([]fixtureUser, error) {
	users := []fixtureUser{
		{"class-a", "高等数学 · A 班", "acceptance-teacher", "验收教师", "teacher", os.Getenv("ACCEPTANCE_TEACHER_PASSWORD")},
		{"class-a", "高等数学 · A 班", "acceptance-student", "验收学生", "student", os.Getenv("ACCEPTANCE_STUDENT_PASSWORD")},
		{"class-b", "高等数学 · B 班", "acceptance-student-b", "B 班验收学生", "student", os.Getenv("ACCEPTANCE_B_STUDENT_PASSWORD")},
	}
	seen := map[string]bool{}
	for _, user := range users {
		if len(user.password) < 24 || len(user.password) > 72 || seen[user.password] {
			return nil, errors.New("provide three different 24–72 byte acceptance passwords")
		}
		seen[user.password] = true
	}
	return users, nil
}

func (a *app) vectorReady(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.qdrant+"/readyz", nil)
	if err != nil {
		return false
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (a *app) initHosted(ctx context.Context) error {
	users, err := hostedFixtureUsers()
	if err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for !a.vectorReady(wait) {
		select {
		case <-wait.Done():
			return errors.New("private Qdrant did not become ready")
		case <-tick.C:
		}
	}
	if err := a.seedClassroom(users, true); err != nil {
		return errors.New("could not initialize acceptance data")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return errors.New("could not bind private MCP listener")
	}
	a.cfg.mcpURL = "http://" + listener.Addr().String() + "/mcp"
	server := &http.Server{Handler: a.mcpRoutes(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		defer listener.Close()
		server.Serve(listener)
	}()
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	return nil
}
