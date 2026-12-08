package main

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type limitWindow struct {
	until time.Time
	count int
}
type loginLimits struct {
	mu      sync.Mutex
	clients map[string]limitWindow
	cleanup time.Time
}

func newLoginLimits() *loginLimits { return &loginLimits{clients: map[string]limitWindow{}} }
func (l *loginLimits) take(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.After(l.cleanup) {
		for host, window := range l.clients {
			if now.After(window.until) {
				delete(l.clients, host)
			}
		}
		l.cleanup = now.Add(time.Minute)
	}
	window := l.clients[host]
	if now.After(window.until) {
		window = limitWindow{until: now.Add(time.Minute)}
	}
	if window.count >= 30 || len(l.clients) > 2000 {
		return false
	}
	window.count++
	l.clients[host] = window
	return true
}

type event struct {
	At      int64  `json:"at"`
	Actor   string `json:"actor"`
	ClassID string `json:"class_id"`
	Action  string `json:"action"`
	Target  string `json:"target"`
	Status  string `json:"status"`
	Elapsed int64  `json:"elapsed_ms"`
}

func (a *app) logEvent(u identity, action, target, state string, start time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	target = string([]rune(target)[:min(90, len([]rune(target)))])
	a.db.ExecContext(ctx, "INSERT INTO audit (id,at,class_id,actor,action,target,status,elapsed) VALUES (?,?,?,?,?,?,?,?)",
		newID(), time.Now().Unix(), u.ClassID, u.ID, action, target, state, time.Since(start).Milliseconds())
}

func readEvents(rows *sql.Rows) ([]event, error) {
	defer rows.Close()
	items := []event{}
	for rows.Next() {
		var x event
		if err := rows.Scan(&x.At, &x.Actor, &x.ClassID, &x.Action, &x.Target, &x.Status, &x.Elapsed); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}

func (a *app) auditList(w http.ResponseWriter, r *http.Request, u identity) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT at,actor,class_id,action,target,status,elapsed FROM audit WHERE class_id=?
		ORDER BY at DESC,id DESC LIMIT 120`, u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	items, err := readEvents(rows)
	if err != nil {
		status(w, err)
		return
	}
	ok(w, 200, items)
}

type skillMetric struct {
	Skill          string `json:"skill"`
	Total          int    `json:"total"`
	Errors         int    `json:"errors"`
	Buckets        []int  `json:"buckets"`
	FailureBuckets []int  `json:"failure_buckets"`
}
type noticeView struct {
	Skill string `json:"skill"`
	At    int64  `json:"at"`
}
type topicView struct {
	Topic string `json:"topic"`
	Count int    `json:"count"`
}
type metricView struct {
	Skills         []skillMetric `json:"skills"`
	P95            int64         `json:"p95_ms"`
	Queue          int           `json:"queue"`
	Alerts         []noticeView  `json:"alerts"`
	Topics         []topicView   `json:"topics"`
	LatencyBuckets []int64       `json:"latency_buckets"`
	QueueBuckets   []int         `json:"queue_buckets"`
}

func (a *app) metrics(w http.ResponseWriter, r *http.Request, u identity) {
	ctx := r.Context()
	now := time.Now().Unix()
	rows, err := a.db.QueryContext(ctx, `SELECT at,actor,class_id,action,target,status,elapsed FROM audit
		WHERE class_id=? AND at>=? ORDER BY at DESC,id DESC LIMIT 5000`, u.ClassID, now-3600)
	if err != nil {
		status(w, err)
		return
	}
	entries, err := readEvents(rows)
	if err != nil {
		status(w, err)
		return
	}
	out := metricView{
		Skills: []skillMetric{}, Alerts: []noticeView{}, Topics: []topicView{},
		LatencyBuckets: make([]int64, 12), QueueBuckets: make([]int, 12),
	}
	for _, name := range []string{guideSkill, gradeSkill, reviewSkill} {
		out.Skills = append(out.Skills, skillMetric{Skill: name, Buckets: make([]int, 12), FailureBuckets: make([]int, 12)})
	}
	latencies := []int64{}
	latencyBuckets := make([][]int64, 12)
	for _, e := range entries {
		bucket := min(11, max(0, 11-int(now/300-e.At/300)))
		if strings.HasPrefix(e.Action, "http.") {
			latencies = append(latencies, e.Elapsed)
			latencyBuckets[bucket] = append(latencyBuckets[bucket], e.Elapsed)
		}
		for i, skill := range out.Skills {
			if e.Action != "skill."+skill.Skill {
				continue
			}
			out.Skills[i].Total++
			if e.Status == "failed" || e.Status == "disabled" {
				out.Skills[i].Errors++
				out.Skills[i].FailureBuckets[bucket]++
			}
			out.Skills[i].Buckets[bucket]++
		}
	}
	out.P95 = percentile95(latencies)
	for i, bucket := range latencyBuckets {
		out.LatencyBuckets[i] = percentile95(bucket)
	}
	err = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs j JOIN submissions s ON s.id=j.submission_id
		JOIN assignments x ON x.id=s.assignment_id WHERE x.class_id=? AND j.state IN ('pending','running')`, u.ClassID).Scan(&out.Queue)
	if err != nil {
		status(w, err)
		return
	}
	samples, err := a.db.QueryContext(ctx, "SELECT bucket,depth FROM queue_samples WHERE class_id=? AND bucket>=? AND bucket<=?", u.ClassID, now/300-11, now/300)
	if err != nil {
		status(w, err)
		return
	}
	for samples.Next() {
		var bucket int64
		var depth int
		if err = samples.Scan(&bucket, &depth); err != nil {
			samples.Close()
			status(w, err)
			return
		}
		out.QueueBuckets[11-int(now/300-bucket)] = depth
	}
	err = samples.Err()
	samples.Close()
	if err != nil {
		status(w, err)
		return
	}
	out.QueueBuckets[11] = out.Queue
	alerts, err := a.db.QueryContext(ctx, "SELECT skill,at FROM alerts WHERE class_id=? ORDER BY at DESC", u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	for alerts.Next() {
		var n noticeView
		if err = alerts.Scan(&n.Skill, &n.At); err != nil {
			alerts.Close()
			status(w, err)
			return
		}
		out.Alerts = append(out.Alerts, n)
	}
	err = alerts.Err()
	alerts.Close()
	if err != nil {
		status(w, err)
		return
	}
	topics, err := a.db.QueryContext(ctx, `SELECT x.topic,COUNT(*) FROM reviews r JOIN submissions s ON s.id=r.submission_id
		JOIN assignments x ON x.id=s.assignment_id WHERE x.class_id=? AND r.active=1 GROUP BY x.topic
		ORDER BY COUNT(*) DESC,x.topic LIMIT 8`, u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	defer topics.Close()
	for topics.Next() {
		var t topicView
		if err = topics.Scan(&t.Topic, &t.Count); err != nil {
			status(w, err)
			return
		}
		out.Topics = append(out.Topics, t)
	}
	if topics.Err() != nil {
		status(w, topics.Err())
		return
	}
	ok(w, 200, out)
}

func (a *app) evaluateAlerts(ctx context.Context, now time.Time) {
	rows, err := a.db.QueryContext(ctx, `SELECT class_id,action,COUNT(*),SUM(CASE WHEN status IN ('failed','disabled') THEN 1 ELSE 0 END)
		FROM audit WHERE at>=? AND action IN ('skill.guide','skill.grade','skill.review') GROUP BY class_id,action`, now.Add(-5*time.Minute).Unix())
	if err != nil {
		return
	}
	type trigger struct{ classID, skill string }
	triggers := []trigger{}
	for rows.Next() {
		var t trigger
		var total, failures int
		if rows.Scan(&t.classID, &t.skill, &total, &failures) == nil && failures >= 3 && failures*2 >= total {
			t.skill = strings.TrimPrefix(t.skill, "skill.")
			triggers = append(triggers, t)
		}
	}
	rows.Close()
	for _, t := range triggers {
		result, err := a.db.ExecContext(ctx, "UPDATE alerts SET at=? WHERE class_id=? AND skill=? AND at<?", now.Unix(), t.classID, t.skill, now.Add(-5*time.Minute).Unix())
		if err != nil {
			continue
		}
		if n, _ := result.RowsAffected(); n == 0 {
			// A duplicate means the alert is still within its five-minute quiet period.
			a.db.ExecContext(ctx, "INSERT INTO alerts (class_id,skill,at) VALUES (?,?,?)", t.classID, t.skill, now.Unix())
		}
	}
}

func percentile95(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values[(95*len(values)+99)/100-1]
}

func (a *app) captureQueue(ctx context.Context, now time.Time) {
	rows, err := a.db.QueryContext(ctx, `SELECT class_id, COUNT(*) FROM jobs j JOIN submissions s ON s.id=j.submission_id
		JOIN assignments x ON x.id=s.assignment_id WHERE j.state IN ('pending','running') GROUP BY class_id`)
	if err != nil {
		return
	}
	depths := map[string]int{}
	for rows.Next() {
		var classID string
		var depth int
		if rows.Scan(&classID, &depth) == nil {
			depths[classID] = depth
		}
	}
	rows.Close()
	classes, err := a.db.QueryContext(ctx, "SELECT id FROM classes")
	if err != nil {
		return
	}
	ids := []string{}
	for classes.Next() {
		var id string
		if classes.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	classes.Close()
	for _, id := range ids {
		bucket := now.Unix() / 300
		result, err := a.db.ExecContext(ctx, "UPDATE queue_samples SET depth=? WHERE class_id=? AND bucket=?", depths[id], id, bucket)
		if err != nil {
			continue
		}
		if n, _ := result.RowsAffected(); n == 0 {
			a.db.ExecContext(ctx, "INSERT INTO queue_samples (class_id,bucket,depth) VALUES (?,?,?)", id, bucket, depths[id])
		}
	}
	a.db.ExecContext(ctx, "DELETE FROM queue_samples WHERE bucket<?", now.Unix()/300-24)
}

func (a *app) maintain(ctx context.Context) {
	a.reindex(ctx)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	lastMaintenance := time.Now()
	lastQueue := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			a.evaluateAlerts(ctx, now)
			if now.Sub(lastQueue) >= time.Minute {
				a.captureQueue(ctx, now)
				lastQueue = now
			}
			if now.Sub(lastMaintenance) < 5*time.Minute {
				continue
			}
			a.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires<=?", now.Unix())
			a.reindex(ctx)
			lastMaintenance = now
		}
	}
}
