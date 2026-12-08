package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

type assignment struct {
	ID         string      `json:"id"`
	Title      string      `json:"title"`
	Body       string      `json:"body"`
	Topic      string      `json:"topic"`
	Due        int64       `json:"due"`
	Created    int64       `json:"created"`
	Submission *submission `json:"submission,omitempty"`
}

type submission struct {
	ID       string `json:"id"`
	Student  string `json:"student,omitempty"`
	Answer   string `json:"answer"`
	Grade    *int   `json:"grade"`
	Feedback string `json:"feedback"`
	Source   string `json:"source"`
	Job      string `json:"job_id"`
	State    string `json:"state"`
	Created  int64  `json:"created"`
}

func (a *app) assignments(w http.ResponseWriter, r *http.Request, u identity) {
	query := `SELECT a.id,a.title,a.body,a.topic,a.due,a.created FROM assignments a WHERE a.class_id=? ORDER BY a.created DESC,a.id LIMIT 100`
	args := []any{u.ClassID}
	if u.Role == "student" {
		query = `SELECT a.id,a.title,a.body,a.topic,a.due,a.created,s.id,s.answer,s.grade,s.feedback,s.source,j.id,j.state,s.created
			FROM assignments a LEFT JOIN submissions s ON s.assignment_id=a.id AND s.student_id=?
			LEFT JOIN jobs j ON j.submission_id=s.id WHERE a.class_id=? ORDER BY a.created DESC,a.id LIMIT 100`
		args = []any{u.ID, u.ClassID}
	}
	rows, err := a.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		status(w, err)
		return
	}
	defer rows.Close()
	items := []assignment{}
	for rows.Next() {
		var x assignment
		fields := []any{&x.ID, &x.Title, &x.Body, &x.Topic, &x.Due, &x.Created}
		var id, answer, feedback, source, job, state sql.NullString
		var created sql.NullInt64
		var grade *int
		if u.Role == "student" {
			fields = append(fields, &id, &answer, &grade, &feedback, &source, &job, &state, &created)
		}
		if err = rows.Scan(fields...); err != nil {
			status(w, err)
			return
		}
		if id.Valid {
			x.Submission = &submission{ID: id.String, Answer: answer.String, Grade: grade, Feedback: feedback.String, Source: source.String, Job: job.String, State: state.String, Created: created.Int64}
		}
		items = append(items, x)
	}
	if rows.Err() != nil {
		status(w, rows.Err())
		return
	}
	ok(w, 200, items)
}

func (a *app) publish(w http.ResponseWriter, r *http.Request, u identity) {
	var req struct {
		Title  string `json:"title"`
		Body   string `json:"body"`
		Rubric string `json:"rubric"`
		Topic  string `json:"topic"`
		Due    int64  `json:"due"`
	}
	if !decode(w, r, &req) {
		return
	}
	now := time.Now().Unix()
	if !bounded(req.Title, 2, 180) || !bounded(req.Body, 5, 4000) || !bounded(req.Rubric, 1, 3000) || !bounded(req.Topic, 1, 100) || req.Due <= now || req.Due > now+2*366*86400 {
		fail(w, 400, "请填写题目、知识点、题目内容、批改要点及未来截止时间")
		return
	}
	x := assignment{ID: newID(), Title: strings.TrimSpace(req.Title), Body: strings.TrimSpace(req.Body), Topic: strings.TrimSpace(req.Topic), Due: req.Due, Created: now}
	_, err := a.db.ExecContext(r.Context(), `INSERT INTO assignments (id,class_id,title,body,rubric,topic,due,created) VALUES (?,?,?,?,?,?,?,?)`,
		x.ID, u.ClassID, x.Title, x.Body, strings.TrimSpace(req.Rubric), x.Topic, x.Due, x.Created)
	if err != nil {
		status(w, err)
		return
	}
	a.logEvent(u, "assignment.publish", x.ID, "201", time.Now())
	ok(w, 201, x)
}

type jobView struct {
	ID         string `json:"id"`
	Submission string `json:"submission_id"`
	State      string `json:"state"`
	Attempts   int    `json:"attempts"`
	Error      string `json:"error,omitempty"`
}

var errClosed = errors.New("assignment closed")

func (a *app) existingJob(ctx context.Context, u identity, assignmentID string) (jobView, error) {
	var j jobView
	err := a.db.QueryRowContext(ctx, `SELECT j.id,s.id,j.state,j.attempts,j.error FROM jobs j JOIN submissions s ON s.id=j.submission_id
		JOIN assignments x ON x.id=s.assignment_id WHERE x.id=? AND x.class_id=? AND s.student_id=?`, assignmentID, u.ClassID, u.ID).
		Scan(&j.ID, &j.Submission, &j.State, &j.Attempts, &j.Error)
	return j, err
}

func (a *app) createSubmission(ctx context.Context, u identity, assignmentID, answer string) (jobView, error) {
	if j, err := a.existingJob(ctx, u, assignmentID); !errors.Is(err, sql.ErrNoRows) {
		return j, err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return jobView{}, err
	}
	defer tx.Rollback()
	var due int64
	if err = tx.QueryRowContext(ctx, "SELECT due FROM assignments WHERE id=? AND class_id=?", assignmentID, u.ClassID).Scan(&due); err != nil {
		return jobView{}, err
	}
	now := time.Now().Unix()
	if now >= due {
		return jobView{}, errClosed
	}
	j := jobView{ID: newID(), Submission: newID(), State: "pending"}
	_, err = tx.ExecContext(ctx, `INSERT INTO submissions (id,assignment_id,student_id,answer,feedback,source,created)
		VALUES (?,?,?,?,'','',?)`, j.Submission, assignmentID, u.ID, answer, now)
	if err != nil {
		tx.Rollback()
		if prior, existingErr := a.existingJob(ctx, u, assignmentID); existingErr == nil {
			return prior, nil
		}
		return jobView{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO jobs (id,submission_id,state,attempts,available,lease,lease_until,error)
		VALUES (?,?,'pending',0,?,'',0,'')`, j.ID, j.Submission, now); err != nil {
		return jobView{}, err
	}
	return j, tx.Commit()
}

func (a *app) submit(w http.ResponseWriter, r *http.Request, u identity) {
	var req struct {
		Answer string `json:"answer"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !bounded(req.Answer, 1, 6000) {
		fail(w, 400, "作答需 1–6,000 字")
		return
	}
	j, err := a.createSubmission(r.Context(), u, r.PathValue("id"), strings.TrimSpace(req.Answer))
	if errors.Is(err, errClosed) {
		fail(w, 409, "作业已截止")
		return
	}
	if err != nil {
		status(w, err)
		return
	}
	a.logEvent(u, "assignment.submit", j.ID, "202", time.Now())
	ok(w, 202, j)
}

func (a *app) getJob(w http.ResponseWriter, r *http.Request, u identity) {
	var j jobView
	err := a.db.QueryRowContext(r.Context(), `SELECT j.id,j.submission_id,j.state,j.attempts,j.error FROM jobs j
		JOIN submissions s ON j.submission_id=s.id JOIN assignments x ON x.id=s.assignment_id
		WHERE j.id=? AND s.student_id=? AND x.class_id=?`, r.PathValue("id"), u.ID, u.ClassID).
		Scan(&j.ID, &j.Submission, &j.State, &j.Attempts, &j.Error)
	if err != nil {
		status(w, err)
		return
	}
	ok(w, 200, j)
}

func (a *app) retryJob(w http.ResponseWriter, r *http.Request, u identity) {
	result, err := a.db.ExecContext(r.Context(), `UPDATE jobs SET state='pending',attempts=0,available=?,lease='',lease_until=0,error=''
		WHERE id=? AND state='failed' AND submission_id IN (SELECT s.id FROM submissions s JOIN assignments x
		ON x.id=s.assignment_id WHERE s.student_id=? AND x.class_id=? AND s.source='')`, time.Now().Unix(), r.PathValue("id"), u.ID, u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	if count, _ := result.RowsAffected(); count != 1 {
		fail(w, 404, "未找到可重试的批改任务")
		return
	}
	a.getJob(w, r, u)
}

func (a *app) submissions(w http.ResponseWriter, r *http.Request, u identity) {
	var id string
	err := a.db.QueryRowContext(r.Context(), "SELECT id FROM assignments WHERE id=? AND class_id=?", r.PathValue("id"), u.ClassID).Scan(&id)
	if err != nil {
		status(w, err)
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT s.id,u.name,s.answer,s.grade,s.feedback,s.source,j.id,j.state,s.created
		FROM submissions s JOIN users u ON u.id=s.student_id JOIN jobs j ON j.submission_id=s.id
		WHERE s.assignment_id=? ORDER BY s.created DESC,s.id LIMIT 200`, id)
	if err != nil {
		status(w, err)
		return
	}
	defer rows.Close()
	items := []submission{}
	for rows.Next() {
		var x submission
		if err = rows.Scan(&x.ID, &x.Student, &x.Answer, &x.Grade, &x.Feedback, &x.Source, &x.Job, &x.State, &x.Created); err != nil {
			status(w, err)
			return
		}
		items = append(items, x)
	}
	if rows.Err() != nil {
		status(w, rows.Err())
		return
	}
	ok(w, 200, items)
}

func syncReview(ctx context.Context, tx *sql.Tx, id string, score int) error {
	now := time.Now().Unix()
	var found string
	err := tx.QueryRowContext(ctx, "SELECT submission_id FROM reviews WHERE submission_id=?", id).Scan(&found)
	active := 0
	if score < 80 {
		active = 1
	}
	if errors.Is(err, sql.ErrNoRows) {
		if active == 0 {
			return nil
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO reviews (submission_id,active,status,due,attempt,updated) VALUES (?,1,'suggested',0,'',?)`, id, now)
		return err
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE reviews SET status=CASE WHEN active=0 AND ?=1 THEN 'suggested' ELSE status END,
		active=?,updated=? WHERE submission_id=?`, active, active, now, id)
	return err
}

func (a *app) teacherGrade(w http.ResponseWriter, r *http.Request, u identity) {
	var req struct {
		Grade    *int   `json:"grade"`
		Feedback string `json:"feedback"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Grade == nil || *req.Grade < 0 || *req.Grade > 100 || !bounded(req.Feedback, 1, 3000) {
		fail(w, 400, "请填写 0–100 的分数和反馈")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		status(w, err)
		return
	}
	defer tx.Rollback()
	id := r.PathValue("id")
	var found string
	// The write serializes a teacher decision with the worker's conditional update.
	res, err := tx.ExecContext(ctx, `UPDATE submissions SET grade=?,feedback=?,source='teacher'
		WHERE id=? AND assignment_id IN (SELECT id FROM assignments WHERE class_id=?)`, *req.Grade, strings.TrimSpace(req.Feedback), id, u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		err = tx.QueryRowContext(ctx, `SELECT s.id FROM submissions s JOIN assignments x ON x.id=s.assignment_id WHERE s.id=? AND x.class_id=?`, id, u.ClassID).Scan(&found)
		if err != nil {
			status(w, err)
			return
		}
	}
	if err = syncReview(ctx, tx, id, *req.Grade); err != nil {
		status(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		status(w, err)
		return
	}
	a.logEvent(u, "grade.teacher", id, "ok", time.Now())
	ok(w, 200, map[string]bool{"ok": true})
}

type gradingTask struct {
	jobView
	lease, answer, title, body, rubric, student, classID string
}

func (a *app) claim(ctx context.Context) (gradingTask, error) {
	var item gradingTask
	now := time.Now().Unix()
	err := a.db.QueryRowContext(ctx, `SELECT j.id,j.submission_id,j.state,j.attempts,s.answer,x.title,x.body,x.rubric,s.student_id,x.class_id
		FROM jobs j JOIN submissions s ON s.id=j.submission_id JOIN assignments x ON s.assignment_id=x.id
		WHERE (j.state='pending' AND j.available<=?) OR (j.state='running' AND j.lease_until<=?)
		ORDER BY j.available,j.id LIMIT 1`, now, now).
		Scan(&item.ID, &item.Submission, &item.State, &item.Attempts, &item.answer, &item.title, &item.body, &item.rubric, &item.student, &item.classID)
	if err != nil {
		return item, err
	}
	item.lease = newID()
	item.Attempts++
	res, err := a.db.ExecContext(ctx, `UPDATE jobs SET state='running',attempts=attempts+1,lease=?,lease_until=?
		WHERE id=? AND ((state='pending' AND available<=?) OR (state='running' AND lease_until<=?))`, item.lease, now+100, item.ID, now, now)
	if err != nil {
		return item, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return item, sql.ErrNoRows
	}
	return item, nil
}

func (a *app) finish(ctx context.Context, item gradingTask, score int, feedback string) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE jobs SET state='succeeded',lease='',lease_until=0,error=''
		WHERE id=? AND state='running' AND lease=?`, item.ID, item.lease)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return sql.ErrNoRows
	}
	res, err = tx.ExecContext(ctx, `UPDATE submissions SET grade=?,feedback=?,source='ai' WHERE id=? AND source<>'teacher'`,
		score, feedback, item.Submission)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		if err = syncReview(ctx, tx, item.Submission, score); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *app) failJob(ctx context.Context, item gradingTask, cause error) error {
	state := "pending"
	if item.Attempts >= 3 || errors.Is(cause, errSkillOff) {
		state = "failed"
	}
	_, err := a.db.ExecContext(ctx, `UPDATE jobs SET state=?,available=?,lease='',lease_until=0,error=?
		WHERE id=? AND state='running' AND lease=?`, state, time.Now().Unix()+int64(item.Attempts*2), cause.Error(), item.ID, item.lease)
	return err
}

func (a *app) gradeTask(ctx context.Context, item gradingTask) {
	start := time.Now()
	var score int
	var feedback string
	var err error
	if item.Attempts > 3 {
		err = errors.New("批改达到重试上限")
	} else {
		score, feedback, err = a.grade(ctx, item)
	}
	state := "ok"
	if err != nil {
		state = "failed"
		if e := a.failJob(ctx, item, err); e != nil {
			log.Print("worker could not persist failure")
		}
	} else if err = a.finish(ctx, item, score, feedback); err != nil {
		state = "failed"
		if !errors.Is(err, sql.ErrNoRows) {
			log.Print("worker could not persist grade")
		}
	}
	a.logEvent(identity{ID: item.student, ClassID: item.classID}, "skill.grade", item.ID, state, start)
}

func (a *app) runWorker(ctx context.Context) {
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		item, err := a.claim(ctx)
		if err != nil {
			continue
		}
		if a.cfg.demo && a.cfg.modelURL == "" {
			timer := time.NewTimer(1300 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		a.gradeTask(ctx, item)
	}
}

func (a *app) overview(w http.ResponseWriter, r *http.Request, u identity) {
	ctx := r.Context()
	out := map[string]int{"notes": 0, "assignments": 0, "reviews": 0, "submissions": 0}
	for _, item := range []struct {
		key, query string
		args       []any
	}{
		{"notes", "SELECT COUNT(*) FROM notes WHERE class_id=?", []any{u.ClassID}},
		{"assignments", "SELECT COUNT(*) FROM assignments WHERE class_id=? AND due>?", []any{u.ClassID, time.Now().Unix()}},
		{"reviews", `SELECT COUNT(*) FROM reviews r JOIN submissions s ON s.id=r.submission_id
			JOIN assignments x ON x.id=s.assignment_id WHERE r.active=1 AND r.status<>'done' AND s.student_id=? AND x.class_id=?`, []any{u.ID, u.ClassID}},
		{"submissions", `SELECT COUNT(*) FROM submissions s JOIN assignments x ON x.id=s.assignment_id WHERE x.class_id=?`, []any{u.ClassID}},
	} {
		var n int
		if err := a.db.QueryRowContext(ctx, item.query, item.args...).Scan(&n); err != nil {
			status(w, err)
			return
		}
		out[item.key] = n
	}
	if u.Role == "student" {
		var n int
		err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM submissions s JOIN assignments x ON x.id=s.assignment_id
			WHERE x.class_id=? AND s.student_id=?`, u.ClassID, u.ID).Scan(&n)
		if err != nil {
			status(w, err)
			return
		}
		out["submissions"] = n
	}
	ok(w, 200, out)
}

func summaryFeedback(topic string) string {
	return fmt.Sprintf("回到「%s」的规则，检查推导中的每一项与系数，并写出一步推理。", topic)
}

func (a *app) listReviews(w http.ResponseWriter, r *http.Request, u identity) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT s.id,x.title,x.topic,x.body,s.feedback,r.status,r.due,r.attempt
		FROM reviews r JOIN submissions s ON s.id=r.submission_id JOIN assignments x ON x.id=s.assignment_id
		WHERE r.active=1 AND s.student_id=? AND x.class_id=? ORDER BY r.updated DESC,r.submission_id LIMIT 100`, u.ID, u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	defer rows.Close()
	type review struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Topic    string `json:"topic"`
		Body     string `json:"body"`
		Feedback string `json:"feedback"`
		Status   string `json:"status"`
		Due      int64  `json:"due"`
		Attempt  string `json:"attempt"`
	}
	items := []review{}
	for rows.Next() {
		var x review
		if err = rows.Scan(&x.ID, &x.Title, &x.Topic, &x.Body, &x.Feedback, &x.Status, &x.Due, &x.Attempt); err != nil {
			status(w, err)
			return
		}
		items = append(items, x)
	}
	if rows.Err() != nil {
		status(w, rows.Err())
		return
	}
	ok(w, 200, items)
}

func (a *app) updateReview(w http.ResponseWriter, r *http.Request, u identity) {
	var req struct {
		Status  string `json:"status"`
		Due     int64  `json:"due"`
		Attempt string `json:"attempt"`
	}
	if !decode(w, r, &req) {
		return
	}
	now := time.Now().Unix()
	var query string
	var args []any
	switch req.Status {
	case "planned":
		if req.Due < now-3600 || req.Due > now+366*86400 {
			fail(w, 400, "请选择有效复习日期")
			return
		}
		query = "UPDATE reviews SET status='planned',due=?,updated=? WHERE status IN ('suggested','planned') AND "
		args = []any{req.Due, now}
	case "done":
		if !bounded(req.Attempt, 1, 6000) {
			fail(w, 400, "请填写重新作答的内容")
			return
		}
		query = "UPDATE reviews SET status='done',attempt=?,updated=? WHERE status='planned' AND "
		args = []any{strings.TrimSpace(req.Attempt), now}
	default:
		fail(w, 400, "不支持的复习状态")
		return
	}
	query += `submission_id=? AND active=1 AND submission_id IN (SELECT s.id FROM submissions s
		JOIN assignments x ON x.id=s.assignment_id WHERE s.student_id=? AND x.class_id=?)`
	args = append(args, r.PathValue("id"), u.ID, u.ClassID)
	res, err := a.db.ExecContext(r.Context(), query, args...)
	if err != nil {
		status(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "记录不存在或已变更，请刷新")
		return
	}
	a.logEvent(u, "review."+req.Status, r.PathValue("id"), "ok", time.Now())
	ok(w, 200, map[string]bool{"ok": true})
}
