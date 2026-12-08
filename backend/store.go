package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type config struct {
	addr, driver, dsn, static, mcpURL, mcpToken, qdrant, modelURL, modelKey, modelName string
	demo, secure, hosted                                                               bool
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func settings() config {
	cfg := config{
		addr: env("APP_ADDR", "127.0.0.1:8080"), driver: env("DB_DRIVER", "sqlite"),
		dsn:    env("DB_DSN", "file:var/campusclaw.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"),
		static: env("STATIC_DIR", "frontend/dist"), mcpURL: env("MCP_URL", "http://127.0.0.1:8091/mcp"),
		mcpToken: os.Getenv("MCP_TOKEN"), qdrant: strings.TrimRight(os.Getenv("QDRANT_URL"), "/"),
		modelURL: strings.TrimRight(os.Getenv("LLM_BASE_URL"), "/"), modelKey: os.Getenv("LLM_API_KEY"),
		modelName: os.Getenv("LLM_MODEL"), demo: os.Getenv("DEMO_MODE") == "1",
		secure: os.Getenv("COOKIE_SECURE") == "1",
	}
	if cfg.demo && cfg.mcpToken == "" {
		cfg.mcpToken = "local-demo-mcp-token"
	}
	return cfg
}

var schema = []string{
	`CREATE TABLE IF NOT EXISTS classes (id VARCHAR(40) PRIMARY KEY, name VARCHAR(100) NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS users (
		id VARCHAR(40) PRIMARY KEY, username VARCHAR(80) NOT NULL UNIQUE, name VARCHAR(100) NOT NULL,
		role VARCHAR(12) NOT NULL, class_id VARCHAR(40) NOT NULL, password_hash VARCHAR(100) NOT NULL,
		FOREIGN KEY (class_id) REFERENCES classes(id))`,
	`CREATE TABLE IF NOT EXISTS sessions (
		token VARCHAR(64) PRIMARY KEY, user_id VARCHAR(40) NOT NULL, expires BIGINT NOT NULL,
		FOREIGN KEY (user_id) REFERENCES users(id))`,
	`CREATE TABLE IF NOT EXISTS assistants (
		class_id VARCHAR(40) PRIMARY KEY, prompt TEXT NOT NULL, mcp_enabled INTEGER NOT NULL,
		tools VARCHAR(180) NOT NULL, FOREIGN KEY (class_id) REFERENCES classes(id))`,
	`CREATE TABLE IF NOT EXISTS skills (
		class_id VARCHAR(40) NOT NULL, name VARCHAR(32) NOT NULL, enabled INTEGER NOT NULL,
		PRIMARY KEY (class_id, name), FOREIGN KEY (class_id) REFERENCES classes(id))`,
	`CREATE TABLE IF NOT EXISTS notes (
		id VARCHAR(40) PRIMARY KEY, class_id VARCHAR(40) NOT NULL, title VARCHAR(180) NOT NULL,
		content TEXT NOT NULL, created BIGINT NOT NULL, FOREIGN KEY (class_id) REFERENCES classes(id))`,
	`CREATE TABLE IF NOT EXISTS chunks (
		id VARCHAR(40) PRIMARY KEY, note_id VARCHAR(40) NOT NULL, part INTEGER NOT NULL, content TEXT NOT NULL,
		UNIQUE (note_id, part), FOREIGN KEY (note_id) REFERENCES notes(id))`,
	`CREATE TABLE IF NOT EXISTS assignments (
		id VARCHAR(40) PRIMARY KEY, class_id VARCHAR(40) NOT NULL, title VARCHAR(180) NOT NULL,
		body TEXT NOT NULL, rubric TEXT NOT NULL, topic VARCHAR(100) NOT NULL, due BIGINT NOT NULL,
		created BIGINT NOT NULL, FOREIGN KEY (class_id) REFERENCES classes(id))`,
	`CREATE TABLE IF NOT EXISTS submissions (
		id VARCHAR(40) PRIMARY KEY, assignment_id VARCHAR(40) NOT NULL, student_id VARCHAR(40) NOT NULL,
		answer TEXT NOT NULL, grade INTEGER, feedback TEXT NOT NULL, source VARCHAR(12) NOT NULL,
		created BIGINT NOT NULL, UNIQUE (assignment_id, student_id), FOREIGN KEY (assignment_id) REFERENCES assignments(id),
		FOREIGN KEY (student_id) REFERENCES users(id))`,
	`CREATE TABLE IF NOT EXISTS jobs (
		id VARCHAR(40) PRIMARY KEY, submission_id VARCHAR(40) NOT NULL UNIQUE, state VARCHAR(12) NOT NULL,
		attempts INTEGER NOT NULL, available BIGINT NOT NULL, lease VARCHAR(40) NOT NULL,
		lease_until BIGINT NOT NULL, error VARCHAR(250) NOT NULL, FOREIGN KEY (submission_id) REFERENCES submissions(id))`,
	`CREATE TABLE IF NOT EXISTS reviews (
		submission_id VARCHAR(40) PRIMARY KEY, active INTEGER NOT NULL, status VARCHAR(16) NOT NULL,
		due BIGINT NOT NULL, attempt TEXT NOT NULL, updated BIGINT NOT NULL,
		FOREIGN KEY (submission_id) REFERENCES submissions(id))`,
	`CREATE TABLE IF NOT EXISTS audit (
		id VARCHAR(40) PRIMARY KEY, at BIGINT NOT NULL, class_id VARCHAR(40) NOT NULL, actor VARCHAR(80) NOT NULL,
		action VARCHAR(110) NOT NULL, target VARCHAR(90) NOT NULL, status VARCHAR(20) NOT NULL, elapsed BIGINT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS queue_samples (class_id VARCHAR(40) NOT NULL, bucket BIGINT NOT NULL, depth INTEGER NOT NULL,
		PRIMARY KEY (class_id, bucket), FOREIGN KEY (class_id) REFERENCES classes(id))`,
	`CREATE TABLE IF NOT EXISTS alerts (
		class_id VARCHAR(40) NOT NULL, skill VARCHAR(32) NOT NULL, at BIGINT NOT NULL,
		PRIMARY KEY (class_id, skill))`,
}

func openStore(cfg config) (*sql.DB, error) {
	var db *sql.DB
	var err error
	switch cfg.driver {
	case "sqlite":
		if err = os.MkdirAll("var", 0700); err != nil {
			return nil, err
		}
		dsn := cfg.dsn
		if !strings.Contains(dsn, "_pragma=foreign_keys") {
			sep := "?"
			if strings.Contains(dsn, "?") {
				sep = "&"
			}
			dsn += sep + "_pragma=foreign_keys(1)"
		}
		db, err = sql.Open("sqlite", dsn)
	case "mysql":
		mc, parseErr := mysql.ParseDSN(cfg.dsn)
		if parseErr != nil {
			return nil, errors.New("invalid MySQL DSN")
		}
		mc.Collation = "utf8mb4_0900_ai_ci"
		mc.Timeout, mc.ReadTimeout, mc.WriteTimeout = 5*time.Second, 8*time.Second, 8*time.Second
		connector, connectorErr := mysql.NewConnector(mc)
		err = connectorErr
		if err == nil {
			db = sql.OpenDB(connector)
		}
	default:
		return nil, errors.New("DB_DRIVER must be sqlite or mysql")
	}
	if err != nil {
		return nil, err
	}
	if cfg.driver == "sqlite" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(16)
		db.SetConnMaxLifetime(4 * time.Minute)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	for _, statement := range schema {
		if _, err = db.ExecContext(ctx, statement); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrate database: %w", err)
		}
	}
	if err = ensureIndexes(ctx, db, cfg.driver); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate indexes: %w", err)
	}
	return db, nil
}

func ensureIndexes(ctx context.Context, db *sql.DB, driver string) error {
	// Add indexes independently so databases created before the index migration still upgrade.
	for _, index := range []struct{ name, table, columns string }{
		{"notes_class_created", "notes", "class_id,created DESC,id"},
		{"audit_class_at", "audit", "class_id,at DESC,id"},
		{"jobs_state_available", "jobs", "state,available,id"},
	} {
		prefix := "CREATE INDEX "
		columns := index.columns
		if driver == "sqlite" {
			prefix += "IF NOT EXISTS "
		} else {
			// TiDB supports reverse index scans but does not support descending index definitions.
			columns = strings.ReplaceAll(columns, " DESC", "")
			var count int
			err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name=? AND index_name=?", index.table, index.name).Scan(&count)
			if err != nil {
				return err
			}
			if count > 0 {
				continue
			}
		}
		if _, err := db.ExecContext(ctx, prefix+index.name+" ON "+index.table+" ("+columns+")"); err != nil {
			var existing *mysql.MySQLError
			if !errors.As(err, &existing) || existing.Number != 1061 {
				return err
			}
		}
	}
	return nil
}

func newID() string {
	data := make([]byte, 16)
	rand.Read(data)
	return hex.EncodeToString(data)
}

func digest(s string) string {
	hash := sha256.Sum256([]byte(s))
	return hex.EncodeToString(hash[:])
}

const (
	guideSkill  = "guide"
	gradeSkill  = "grade"
	reviewSkill = "review"
)

type identity struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	ClassID   string `json:"class_id"`
	ClassName string `json:"class_name"`
}

func provision(db *sql.DB, classID, className, user, displayName, role, password string) error {
	if !slug.MatchString(classID) || !slug.MatchString(user) || len(className) == 0 || len([]rune(className)) > 100 ||
		len(displayName) == 0 || len([]rune(displayName)) > 100 || (role != "teacher" && role != "student") ||
		len(password) < 12 || len(password) > 72 {
		return errors.New("invalid user, role, class or password (12–72 bytes)")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var found string
	if err = tx.QueryRow("SELECT id FROM classes WHERE id=?", classID).Scan(&found); errors.Is(err, sql.ErrNoRows) {
		_, err = tx.Exec("INSERT INTO classes (id,name) VALUES (?,?)", classID, className)
	}
	if err != nil {
		return err
	}
	if err = tx.QueryRow("SELECT class_id FROM assistants WHERE class_id=?", classID).Scan(&found); errors.Is(err, sql.ErrNoRows) {
		_, err = tx.Exec("INSERT INTO assistants (class_id,prompt,mcp_enabled,tools) VALUES (?,?,0,'')", classID, "用循序渐进的提示引导学生，始终以本班讲义为依据。")
		if err == nil {
			for _, skill := range []string{guideSkill, gradeSkill, reviewSkill} {
				if _, err = tx.Exec("INSERT INTO skills (class_id,name,enabled) VALUES (?,?,1)", classID, skill); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO users (id,username,name,role,class_id,password_hash) VALUES (?,?,?,?,?,?)", newID(), user, displayName, role, classID, hash); err != nil {
		return err
	}
	return tx.Commit()
}
