package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
)

const dimensions = 128
const collection = "campusclaw_knowledge_v1"

type note struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content,omitempty"`
	Created int64  `json:"created"`
}

type citation struct {
	ID      string `json:"note_id"`
	Chunk   string `json:"chunk_id"`
	Title   string `json:"title"`
	Part    int    `json:"part"`
	Excerpt string `json:"excerpt"`
	score   float64
}

func (a *app) listNotes(w http.ResponseWriter, r *http.Request, u identity) {
	rows, err := a.db.QueryContext(r.Context(), "SELECT id,title,created FROM notes WHERE class_id=? ORDER BY created DESC,id LIMIT 100", u.ClassID)
	if err != nil {
		status(w, err)
		return
	}
	defer rows.Close()
	notes := []note{}
	for rows.Next() {
		var n note
		if err = rows.Scan(&n.ID, &n.Title, &n.Created); err != nil {
			status(w, err)
			return
		}
		notes = append(notes, n)
	}
	if rows.Err() != nil {
		status(w, rows.Err())
		return
	}
	ok(w, 200, notes)
}

func (a *app) getNote(w http.ResponseWriter, r *http.Request, u identity) {
	start := time.Now()
	var n note
	err := a.db.QueryRowContext(r.Context(), "SELECT id,title,content,created FROM notes WHERE id=? AND class_id=?", r.PathValue("id"), u.ClassID).
		Scan(&n.ID, &n.Title, &n.Content, &n.Created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			a.logEvent(u, "note.denied", r.PathValue("id"), "404", start)
		}
		status(w, err)
		return
	}
	ok(w, 200, n)
}

type chunk struct {
	id      string
	part    int
	content string
}

func split(text string) []chunk {
	out := []chunk{}
	for _, paragraph := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		t := []rune(strings.TrimSpace(paragraph))
		for len(t) > 0 {
			length := min(len(t), 360)
			out = append(out, chunk{newID(), len(out) + 1, string(t[:length])})
			if length == len(t) {
				break
			}
			t = t[length-24:]
		}
	}
	return out
}

func (a *app) saveNote(ctx context.Context, u identity, title, text string) (note, bool, error) {
	n := note{newID(), title, text, time.Now().Unix()}
	parts := split(text)
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return n, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO notes (id,class_id,title,content,created) VALUES (?,?,?,?,?)", n.ID, u.ClassID, title, text, n.Created); err != nil {
		return n, false, err
	}
	for _, c := range parts {
		if _, err = tx.ExecContext(ctx, "INSERT INTO chunks (id,note_id,part,content) VALUES (?,?,?,?)", c.id, n.ID, c.part, c.content); err != nil {
			return n, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return n, false, err
	}
	return n, a.index(ctx, u.ClassID, title, parts), nil
}

func (a *app) createNote(w http.ResponseWriter, r *http.Request, u identity) {
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if !decode(w, r, &req) {
		return
	}
	title, content := strings.TrimSpace(req.Title), strings.TrimSpace(req.Content)
	if !bounded(title, 2, 180) || !bounded(content, 10, 10000) {
		fail(w, 400, "标题需 2–180 字，讲义正文需 10–10,000 字")
		return
	}
	n, indexed, err := a.saveNote(r.Context(), u, title, content)
	if err != nil {
		status(w, err)
		return
	}
	state := "local"
	if a.cfg.qdrant != "" {
		state = "pending"
		if indexed {
			state = "indexed"
		}
	}
	a.logEvent(u, "note.publish", n.ID, state, time.Now())
	ok(w, 201, struct {
		note
		Index string `json:"index"`
	}{n, state})
}

// Words and overlapping Han bigrams support mixed Chinese and English classroom material.
func terms(s string) map[string]float64 {
	tokens := map[string]float64{}
	var word []rune
	var previous rune
	flush := func() {
		if len(word) > 1 {
			tokens[string(word)]++
		}
		word = word[:0]
	}
	for _, ch := range strings.ToLower(s) {
		switch {
		case unicode.Is(unicode.Han, ch):
			flush()
			tokens[string(ch)] += 0.10
			if previous != 0 {
				tokens[string([]rune{previous, ch})]++
			}
			previous = ch
		case unicode.IsLetter(ch) || unicode.IsNumber(ch):
			word = append(word, ch)
			previous = 0
		default:
			flush()
			previous = 0
		}
	}
	flush()
	return tokens
}

func vector(input map[string]float64) []float64 {
	out := make([]float64, dimensions)
	for word, value := range input {
		h := fnv.New32a()
		h.Write([]byte(word))
		sum := h.Sum32()
		sign := 1.0
		if sum&256 != 0 {
			sign = -1
		}
		out[sum%dimensions] += sign * math.Log1p(value)
	}
	return out
}

func cosine(x, y []float64) float64 {
	var dot, a, b float64
	for i, v := range x {
		dot += v * y[i]
		a += v * v
		b += y[i] * y[i]
	}
	if a == 0 || b == 0 {
		return 0
	}
	return dot / math.Sqrt(a*b)
}

func qdrantID(s string) string {
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

func (a *app) vectorRequest(ctx context.Context, method, path string, body any, out any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(ctx, method, a.cfg.qdrant+"/collections/"+collection+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return resp.StatusCode, errors.New("vector store request failed")
	}
	if out != nil {
		return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
	}
	return resp.StatusCode, nil
}

func (a *app) index(ctx context.Context, classID, title string, parts []chunk) bool {
	if a.cfg.qdrant == "" {
		return false
	}
	code, err := a.vectorRequest(ctx, "GET", "", nil, nil)
	if code == 404 {
		code, err = a.vectorRequest(ctx, "PUT", "", map[string]any{"vectors": map[string]any{"size": dimensions, "distance": "Cosine"}}, nil)
		if code == 409 {
			err = nil
		}
	}
	if err != nil {
		return false
	}
	points := []map[string]any{}
	for _, part := range parts {
		v := vector(terms(title + " " + part.content))
		nonzero := false
		for _, value := range v {
			if value != 0 {
				nonzero = true
				break
			}
		}
		if nonzero {
			points = append(points, map[string]any{"id": qdrantID(part.id), "vector": v, "payload": map[string]string{"class_id": classID, "chunk_id": part.id}})
		}
	}
	if len(points) == 0 {
		return true
	}
	_, err = a.vectorRequest(ctx, "PUT", "/points?wait=true", map[string]any{"points": points}, nil)
	return err == nil
}

func (a *app) vectorSearch(ctx context.Context, classID string, embedding []float64) map[string]float64 {
	scores := map[string]float64{}
	if a.cfg.qdrant == "" {
		return scores
	}
	var response struct {
		Result struct {
			Points []struct {
				Score   float64
				Payload struct {
					Chunk string `json:"chunk_id"`
				}
			}
		}
	}
	body := map[string]any{"query": embedding, "limit": 15, "with_payload": true,
		"filter": map[string]any{"must": []any{map[string]any{"key": "class_id", "match": map[string]string{"value": classID}}}}}
	if _, err := a.vectorRequest(ctx, "POST", "/points/query", body, &response); err == nil {
		for _, p := range response.Result.Points {
			scores[p.Payload.Chunk] = p.Score
		}
	}
	return scores
}

func (a *app) retrieve(ctx context.Context, classID, query string, hybrid bool) ([]citation, error) {
	q := terms(query)
	results := []citation{}
	if len(q) == 0 {
		return results, nil
	}
	qVector := vector(q)
	scores := map[string]float64{}
	if hybrid {
		scores = a.vectorSearch(ctx, classID, qVector)
	}
	rows, err := a.db.QueryContext(ctx, `SELECT n.id,n.title,c.id,c.part,c.content FROM notes n JOIN chunks c ON c.note_id=n.id
		WHERE n.class_id=? ORDER BY n.created DESC,n.id,c.part LIMIT 1000`, classID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c citation
		if err = rows.Scan(&c.ID, &c.Title, &c.Chunk, &c.Part, &c.Excerpt); err != nil {
			return nil, err
		}
		t := terms(c.Title + " " + c.Excerpt)
		lexical, strong := 0.0, 0
		for key, qw := range q {
			if count := t[key]; count > 0 {
				lexical += math.Min(1, qw) * math.Min(1, count)
				if len([]rune(key)) > 1 {
					strong++
				}
			}
		}
		if strong == 0 {
			continue
		}
		c.score = lexical
		if hybrid {
			v, found := scores[c.Chunk]
			if !found {
				v = cosine(qVector, vector(t))
			}
			c.score += 2.3 * math.Max(v, 0)
		}
		results = append(results, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].score > results[j].score })
	if hybrid && len(results) > 0 {
		top := results[0].score
		for len(results) > 1 && results[len(results)-1].score < top*0.48 {
			results = results[:len(results)-1]
		}
	}
	return results[:min(4, len(results))], nil
}

func (a *app) search(w http.ResponseWriter, r *http.Request, u identity) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !bounded(q, 2, 240) {
		fail(w, 400, "请输入 2–240 字的检索词")
		return
	}
	hits, err := a.retrieve(r.Context(), u.ClassID, q, true)
	if err != nil {
		status(w, err)
		return
	}
	ok(w, 200, hits)
}

func (a *app) reindex(ctx context.Context) {
	if a.cfg.qdrant == "" {
		return
	}
	rows, err := a.db.QueryContext(ctx, `SELECT n.class_id,n.title,n.id,c.id,c.part,c.content FROM notes n
		JOIN chunks c ON n.id=c.note_id ORDER BY n.id,c.part`)
	if err != nil {
		return
	}
	type batch struct {
		classID, title string
		parts          []chunk
	}
	batches := map[string]*batch{}
	for rows.Next() {
		var classID, title, id string
		var c chunk
		if rows.Scan(&classID, &title, &id, &c.id, &c.part, &c.content) != nil {
			continue
		}
		if batches[id] == nil {
			batches[id] = &batch{classID: classID, title: title}
		}
		batches[id].parts = append(batches[id].parts, c)
	}
	rows.Close()
	for _, b := range batches {
		if !a.index(ctx, b.classID, b.title, b.parts) {
			return
		}
	}
}
