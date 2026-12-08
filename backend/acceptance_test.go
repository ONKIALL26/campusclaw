package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func setup(t *testing.T) *app {
	t.Helper()
	cfg := config{driver: "sqlite", dsn: "file:" + filepath.Join(t.TempDir(), "test.db") + "?_pragma=busy_timeout(5000)", demo: true, mcpToken: "integration-token"}
	db, err := openStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := &app{db: db, cfg: cfg, client: &http.Client{Timeout: 5 * time.Second}, limiter: newLoginLimits()}
	if err = a.seed(); err != nil {
		t.Fatal(err)
	}
	return a
}

type result struct {
	code   int
	body   []byte
	header http.Header
}

func request(t *testing.T, m http.Handler, method, path, key string, payload any) result {
	t.Helper()
	var body []byte
	if payload != nil {
		body, _ = json.Marshal(payload)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	if payload != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	r.Header.Set("X-CampusClaw-Client", "cli")
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return result{w.Code, w.Body.Bytes(), w.Header()}
}
func assertCode(t *testing.T, r result, want int) {
	t.Helper()
	if r.code != want {
		t.Fatalf("HTTP %d want %d: %s", r.code, want, r.body)
	}
}
func unpack[T any](t *testing.T, r result) T {
	t.Helper()
	var data T
	if err := json.Unmarshal(r.body, &data); err != nil {
		t.Fatalf("decode: %v: %s", err, r.body)
	}
	return data
}
func signIn(t *testing.T, m http.Handler, username string) (string, identity) {
	t.Helper()
	r := request(t, m, "POST", "/api/login", "", map[string]string{"username": username, "password": "CampusDemo26!"})
	assertCode(t, r, 200)
	x := unpack[struct {
		identity
		Token string
	}](t, r)
	if len(x.Token) != 64 {
		t.Fatalf("unexpected token length: %d", len(x.Token))
	}
	return x.Token, x.identity
}

func TestKnowledgeAndSession(t *testing.T) {
	a := setup(t)
	m := a.routes()
	teacher, _ := signIn(t, m, "teacher")
	student, _ := signIn(t, m, "student")
	other, _ := signIn(t, m, "student-b")
	publish := request(t, m, "POST", "/api/notes", teacher, map[string]string{"title": "泰勒公式补充笔记", "content": "泰勒公式用函数在展开点的各阶导数写出局部多项式。余项描述近似的误差。"})
	assertCode(t, publish, 201)
	n := unpack[note](t, publish)
	assertCode(t, request(t, m, "POST", "/api/notes", student, map[string]string{"title": "禁止", "content": "禁止"}), 403)
	assertCode(t, request(t, m, "GET", "/api/notes/"+n.ID, "", nil), 401)
	assertCode(t, request(t, m, "GET", "/api/notes/"+n.ID, other, nil), 404)
	okResult := request(t, m, "GET", "/api/notes/"+n.ID, student, nil)
	assertCode(t, okResult, 200)
	if unpack[note](t, okResult).Title != n.Title {
		t.Fatal("wrong class note response")
	}
	hits := request(t, m, "GET", "/api/search?q=%E6%B3%B0%E5%8B%92%E5%85%AC%E5%BC%8F", student, nil)
	if len(unpack[[]citation](t, hits)) == 0 {
		t.Fatal("expected a same-class citation")
	}
	hits = request(t, m, "GET", "/api/search?q=%E6%B3%B0%E5%8B%92%E5%85%AC%E5%BC%8F", other, nil)
	if len(unpack[[]citation](t, hits)) != 0 {
		t.Fatal("cross-class search disclosed a source")
	}
	assertCode(t, request(t, m, "POST", "/api/logout", student, nil), 200)
	assertCode(t, request(t, m, "GET", "/api/me", student, nil), 401)
}

func TestConcurrentIdempotency(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	const count = 20
	ids := make(chan string, count)
	var group sync.WaitGroup
	for range count {
		group.Go(func() {
			r := request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, map[string]string{"answer": "尝试逐项求导"})
			if r.code != 202 {
				t.Errorf("submission returned %d %s", r.code, r.body)
				return
			}
			var j jobView
			if json.Unmarshal(r.body, &j) != nil {
				t.Error("invalid response")
				return
			}
			ids <- j.ID
		})
	}
	group.Wait()
	close(ids)
	first := ""
	got := 0
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Errorf("different job IDs: %s and %s", first, id)
		}
		got++
	}
	if got != count {
		t.Fatalf("accepted %d of %d submissions", got, count)
	}
	for _, table := range []string{"submissions", "jobs"} {
		var n int
		if err := a.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s has %d rows: %v", table, n, err)
		}
	}
}

func TestTransactionRollsBack(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	if _, err := a.db.Exec(`CREATE TRIGGER simulate_job_failure BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	payload := map[string]string{"answer": "检查事务失败后的状态"}
	assertCode(t, request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, payload), 500)
	for _, table := range []string{"submissions", "jobs"} {
		var n int
		if err := a.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("rollback left %d in %s: %v", n, table, err)
		}
	}
	if _, err := a.db.Exec("DROP TRIGGER simulate_job_failure"); err != nil {
		t.Fatal(err)
	}
	assertCode(t, request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, payload), 202)
}

func TestGradeLifecycleAndTeacherPriority(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	teacher, _ := signIn(t, m, "teacher")
	other, _ := signIn(t, m, "student-b")
	sub := request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, map[string]string{"answer": "x 的平方"})
	assertCode(t, sub, 202)
	j := unpack[jobView](t, sub)
	assertCode(t, request(t, m, "GET", "/api/jobs/"+j.ID, other, nil), 404)
	ctx := context.Background()
	item, err := a.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	running := unpack[jobView](t, request(t, m, "GET", "/api/jobs/"+j.ID, student, nil))
	if running.State != "running" {
		t.Fatal(running)
	}
	assertCode(t, request(t, m, "PATCH", "/api/submissions/"+j.Submission+"/grade", teacher, map[string]any{"grade": 67, "feedback": "逐项核对系数"}), 200)
	if err = a.finish(ctx, item, 99, "旧模型响应"); err != nil {
		t.Fatal(err)
	}
	graded := unpack[[]assignment](t, request(t, m, "GET", "/api/assignments", student, nil))[0].Submission
	if graded.Grade == nil || *graded.Grade != 67 || graded.Source != "teacher" || graded.State != "succeeded" {
		t.Fatal(graded)
	}
	if err = a.finish(ctx, item, 99, "重复模型响应"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale lease handling: %v", err)
	}
	assertCode(t, request(t, m, "PATCH", "/api/reviews/"+j.Submission, student, map[string]any{"status": "planned", "due": time.Now().Add(12 * time.Hour).Unix(), "attempt": ""}), 200)
	assertCode(t, request(t, m, "PATCH", "/api/reviews/"+j.Submission, student, map[string]any{"status": "done", "due": 0, "attempt": "按原指数调整系数"}), 200)
	if !strings.Contains(string(request(t, m, "GET", "/api/reviews", student, nil).body), "按原指数调整系数") {
		t.Fatal("second attempt missing")
	}
	assertCode(t, request(t, m, "PATCH", "/api/submissions/"+j.Submission+"/grade", teacher, map[string]any{"grade": 92, "feedback": "复核后通过"}), 200)
	if got := strings.TrimSpace(string(request(t, m, "GET", "/api/reviews", student, nil).body)); got != "[]" {
		t.Fatalf("obsolete review still visible: %s", got)
	}
}

func TestMCPAndStreaming(t *testing.T) {
	a := setup(t)
	mcp := httptest.NewServer(a.mcpRoutes())
	defer mcp.Close()
	a.cfg.mcpURL = mcp.URL + "/mcp"
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("model configuration not applied")
		}
		raw, _ := io.ReadAll(r.Body)
		if !bytes.Contains(raw, []byte("幂函数")) || !bytes.Contains(raw, []byte("stream")) {
			t.Error("grounding context missing")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"先圈出指数\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()
	a.cfg.modelURL, a.cfg.modelKey, a.cfg.modelName = model.URL, "test-token", "test-model"
	m := a.routes()
	teacher, _ := signIn(t, m, "teacher")
	student, _ := signIn(t, m, "student")
	result := request(t, m, "GET", "/api/mcp/tools", teacher, nil)
	assertCode(t, result, 200)
	if len(unpack[[]toolInfo](t, result)) != 2 {
		t.Fatal("MCP discovery should return two tools")
	}
	_, _ = signIn(t, m, "teacher-b")
	settings := assistantConfig{"先分析步骤", true, []string{hintTool, reviewTool}, map[string]bool{guideSkill: true, gradeSkill: true, reviewSkill: true}}
	assertCode(t, request(t, m, "PUT", "/api/assistant", teacher, settings), 200)
	assertCode(t, request(t, m, "GET", "/api/mcp/tools", student, nil), 403)
	assertCode(t, request(t, a.mcpRoutes(), "POST", "/mcp", "", map[string]string{"jsonrpc": "2.0", "method": "tools/list"}), 401)
	answer := request(t, m, "POST", "/api/ask", student, map[string]string{"question": "幂函数求导", "skill": "guide", "review_id": ""})
	assertCode(t, answer, 200)
	for _, value := range []string{"导数与求导法则", "先圈出指数", `"type":"done"`, "可以从本班讲义"} {
		if !strings.Contains(string(answer.body), value) {
			t.Fatalf("stream missing %s: %s", value, answer.body)
		}
	}
	miss := request(t, m, "POST", "/api/ask", student, map[string]string{"question": "量子色动力学", "skill": "guide", "review_id": ""})
	if !strings.Contains(string(miss.body), "没有足够依据") {
		t.Fatal(string(miss.body))
	}
}

func TestSkillFailureAlert(t *testing.T) {
	a := setup(t)
	m := a.routes()
	teacher, _ := signIn(t, m, "teacher")
	student, _ := signIn(t, m, "student")
	settings := assistantConfig{"引导学生", false, []string{}, map[string]bool{guideSkill: false, gradeSkill: true, reviewSkill: true}}
	assertCode(t, request(t, m, "PUT", "/api/assistant", teacher, settings), 200)
	for range 3 {
		assertCode(t, request(t, m, "POST", "/api/ask", student, map[string]string{"question": "幂函数求导", "skill": "guide", "review_id": ""}), 409)
	}
	now := time.Now()
	a.evaluateAlerts(context.Background(), now)
	a.evaluateAlerts(context.Background(), now.Add(time.Second))
	metrics := unpack[metricView](t, request(t, m, "GET", "/api/metrics", teacher, nil))
	if len(metrics.Alerts) != 1 || metrics.Alerts[0].Skill != "guide" || metrics.Skills[0].Errors != 3 {
		t.Fatalf("alert metrics: %+v", metrics)
	}
}

func TestSecurityBoundary(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	teacherB, _ := signIn(t, m, "teacher-b")
	studentB, _ := signIn(t, m, "student-b")
	assertCode(t, request(t, m, "GET", "/api/notes/"+sampleNote, studentB, nil), 404)
	assertCode(t, request(t, m, "POST", "/api/notes", student, map[string]string{"title": "test", "content": "test"}), 403)
	assertCode(t, request(t, m, "GET", "/api/audit", student, nil), 403)
	assertCode(t, request(t, m, "GET", "/api/assignments/"+sampleAssignment+"/submissions", teacherB, nil), 404)
	assertCode(t, request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", studentB, map[string]string{"answer": "跨班作答"}), 404)
	assertCode(t, request(t, m, "GET", "/api/search?q=%27+OR+1%3D1", studentB, nil), 200)
	r := httptest.NewRequest("POST", "https://campus.local/api/logout", nil)
	r.Header.Set("Origin", "https://different.local")
	r.Header.Set("Authorization", "Bearer "+student)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross-site request yielded %d", w.Code)
	}
	cookies := request(t, m, "POST", "/api/login", "", map[string]string{"username": "student-b", "password": "CampusDemo26!"}).header.Get("Set-Cookie")
	if !strings.Contains(cookies, "HttpOnly") || !strings.Contains(cookies, "SameSite=Strict") {
		t.Fatal(cookies)
	}
	for _, r := range unpack[[]event](t, request(t, m, "GET", "/api/audit", teacherB, nil)) {
		if r.ClassID != "class-b" {
			t.Fatal("cross-class audit")
		}
	}
}

func TestNoRawTeacherRubric(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	teacher, _ := signIn(t, m, "teacher")
	now := time.Now().Add(time.Hour).Unix()
	r := request(t, m, "POST", "/api/assignments", teacher, map[string]any{"title": "字段隐私测试", "body": "请先写出你的推导步骤", "rubric": "Private rubric 958116", "topic": "测试", "due": now})
	assertCode(t, r, 201)
	assertCode(t, request(t, m, "POST", "/api/assignments", teacher, map[string]any{"title": "a", "due": now}), 400)
	feed := request(t, m, "GET", "/api/assignments", student, nil)
	if strings.Contains(string(feed.body), "Private rubric") {
		t.Fatal("private rubric disclosed")
	}
}

func TestMySQLQdrantIntegration(t *testing.T) {
	dsn, qdrant := os.Getenv("TEST_MYSQL_DSN"), os.Getenv("TEST_QDRANT_URL")
	if dsn == "" || qdrant == "" {
		t.Skip("requires dedicated disposable MySQL and Qdrant services")
	}
	cfg := config{driver: "mysql", dsn: dsn, qdrant: qdrant, demo: true, mcpToken: "integration-token"}
	db, err := openStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &app{db: db, cfg: cfg, client: &http.Client{Timeout: 5 * time.Second}, limiter: newLoginLimits()}
	if err = a.seed(); err != nil {
		t.Fatal(err)
	}
	m := a.routes()
	teacher, _ := signIn(t, m, "teacher")
	student, _ := signIn(t, m, "student")
	other, _ := signIn(t, m, "student-b")
	r := request(t, m, "POST", "/api/notes", teacher, map[string]string{"title": "共轭矩阵专用手册", "content": "共轭矩阵在复数向量空间中用于推导矩阵的特征值。"})
	assertCode(t, r, 201)
	if !bytes.Contains(r.body, []byte(`"index":"indexed"`)) {
		t.Fatal(string(r.body))
	}
	q := vector(terms("共轭矩阵"))
	if got := a.vectorSearch(context.Background(), "class-a", q); len(got) == 0 {
		t.Fatal("Qdrant search returned no indexed points")
	}
	if got := a.vectorSearch(context.Background(), "class-b", q); len(got) != 0 {
		t.Fatal("Qdrant search bypassed class scope")
	}
	n := unpack[note](t, r)
	assertCode(t, request(t, m, "GET", "/api/notes/"+n.ID, other, nil), 404)
	job := unpack[jobView](t, request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, map[string]string{"answer": "写出了大部分过程"}))
	if job.ID == "" {
		t.Fatal("missing MySQL job")
	}
	item, err := a.claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = a.finish(context.Background(), item, 68, "复习求导法则"); err != nil {
		t.Fatal(err)
	}
	if state := unpack[jobView](t, request(t, m, "GET", "/api/jobs/"+job.ID, student, nil)).State; state != "succeeded" {
		t.Fatal(state)
	}
}

func TestMCPFailureKeepsGrounding(t *testing.T) {
	a := setup(t)
	m := a.routes()
	u, _ := signIn(t, m, "student")
	// Reproduce a registered tool service that stopped after the teacher saved the binding.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer broken.Close()
	a.cfg.mcpURL = broken.URL + "/mcp"
	if _, err := a.db.Exec("UPDATE assistants SET mcp_enabled=1,tools=? WHERE class_id='class-a'", hintTool); err != nil {
		t.Fatal(err)
	}
	r := request(t, m, "POST", "/api/ask", u, map[string]string{"question": "幂函数求导", "skill": "guide", "review_id": ""})
	assertCode(t, r, 200)
	for _, expected := range []string{"学情工具暂时不可用", "导数与求导法则", `"type":"done"`} {
		if !strings.Contains(string(r.body), expected) {
			t.Fatalf("degraded answer missing %q: %s", expected, r.body)
		}
	}
}

func TestRetryThenManualGradePreservesSubmission(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	teacher, _ := signIn(t, m, "teacher")
	r := request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, map[string]string{"answer": "按项展开后求导"})
	j := unpack[jobView](t, r)
	ctx := context.Background()
	for attempt := 1; attempt <= 3; attempt++ {
		item, err := a.claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if item.Attempts != attempt {
			t.Fatalf("attempt %d, want %d", item.Attempts, attempt)
		}
		if err = a.failJob(ctx, item, errModel); err != nil {
			t.Fatal(err)
		}
		if _, err = a.db.Exec("UPDATE jobs SET available=0 WHERE id=?", j.ID); err != nil {
			t.Fatal(err)
		}
	}
	last := unpack[jobView](t, request(t, m, "GET", "/api/jobs/"+j.ID, student, nil))
	if last.State != "failed" || last.Attempts != 3 {
		t.Fatal(last)
	}
	assertCode(t, request(t, m, "POST", "/api/jobs/"+j.ID+"/retry", student, nil), 200)
	assertCode(t, request(t, m, "PATCH", "/api/submissions/"+j.Submission+"/grade", teacher, map[string]any{"grade": 90, "feedback": "人工复核"}), 200)
	feed := unpack[[]assignment](t, request(t, m, "GET", "/api/assignments", student, nil))
	if feed[0].Submission.Answer != "按项展开后求导" || feed[0].Submission.Source != "teacher" {
		t.Fatal(feed[0].Submission)
	}
}

func TestRetrievalEvidence(t *testing.T) {
	a := setup(t)
	payload, err := os.ReadFile("../apitest/cases/retrieval_samples.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Question string
		Note     string
	}
	if err = json.Unmarshal(payload, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 20 {
		t.Fatal("at least 20 planned scenarios")
	}
	ctx := context.Background()
	for _, hybrid := range []bool{false, true} {
		hit, rankOne, matched, noSource := 0, 0, 0, 0
		for _, example := range cases {
			found, err := a.retrieve(ctx, "class-a", example.Question, hybrid)
			if err != nil {
				t.Fatal(err)
			}
			if example.Note == "" {
				if len(found) == 0 {
					noSource++
				}
				continue
			}
			for _, ref := range found {
				if ref.ID == "class-b-paper" {
					t.Fatal("foreign citation")
				}
				if ref.ID != example.Note {
					continue
				}
				hit++
				var original string
				if err = a.db.QueryRow("SELECT content FROM notes WHERE id=?", ref.ID).Scan(&original); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(original, ref.Excerpt) {
					matched++
				}
				break
			}
			if len(found) > 0 && found[0].ID == example.Note {
				rankOne++
			}
		}
		t.Logf("hybrid=%t hit=%d/17 rank_one=%d/17 excerpt_match=%d/%d no_source=%d/3", hybrid, hit, rankOne, matched, hit, noSource)
		if hybrid && (hit < 15 || matched != hit || noSource != 3) {
			t.Fatalf("retrieval below threshold: hit=%d match=%d no_source=%d", hit, matched, noSource)
		}
	}
}

func TestInterruptedModelStream(t *testing.T) {
	stream := strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"部分回答\"}}]}\n")
	received := 0
	err := readModelStream(stream, func(string) error { received++; return nil })
	if !errors.Is(err, errModel) || received != 1 {
		t.Fatalf("expected an explicit stream interruption after one chunk: %d %v", received, err)
	}
}

func TestQueueSampling(t *testing.T) {
	a := setup(t)
	m := a.routes()
	student, _ := signIn(t, m, "student")
	teacher, _ := signIn(t, m, "teacher")
	other, _ := signIn(t, m, "teacher-b")
	assertCode(t, request(t, m, "POST", "/api/assignments/"+sampleAssignment+"/submit", student, map[string]string{"answer": "逐项求导"}), 202)
	a.captureQueue(context.Background(), time.Now().Add(-6*time.Minute))
	metersA := unpack[metricView](t, request(t, m, "GET", "/api/metrics", teacher, nil))
	metersB := unpack[metricView](t, request(t, m, "GET", "/api/metrics", other, nil))
	if metersA.Queue != 1 || metersA.QueueBuckets[9]+metersA.QueueBuckets[10] != 1 || metersB.Queue != 0 || metersB.QueueBuckets[9]+metersB.QueueBuckets[10] != 0 {
		t.Fatalf("queue visibility: %+v, %+v", metersA.QueueBuckets, metersB.QueueBuckets)
	}
}
