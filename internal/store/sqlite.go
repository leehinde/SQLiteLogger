package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var ErrInvalidEvent = errors.New("invalid log event")

type Event struct {
	ID        int64           `json:"id,omitempty"`
	Timestamp time.Time       `json:"-"`
	TS        string          `json:"ts"`
	Level     string          `json:"level"`
	Source    string          `json:"source,omitempty"`
	Category  string          `json:"category,omitempty"`
	Message   string          `json:"message"`
	Context   json.RawMessage `json:"context,omitempty"`
	CreatedAt string          `json:"created_at,omitempty"`
}

type Query struct {
	From     *time.Time
	To       *time.Time
	Level    string
	Source   string
	Category string
	Limit    int
	Offset   int
}

type SQLiteStore struct {
	db *sql.DB
}

func OpenSQLite(path string, retentionDays int) (*SQLiteStore, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	store := &SQLiteStore{db: db}
	if err := store.init(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) init(ctx context.Context) error {
	statements := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA busy_timeout = 5000;",
		`CREATE TABLE IF NOT EXISTS logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts TEXT NOT NULL,
			level TEXT NOT NULL,
			source TEXT,
			category TEXT,
			message TEXT NOT NULL,
			context_json TEXT,
			created_at TEXT DEFAULT CURRENT_TIMESTAMP
		);`,
		"CREATE INDEX IF NOT EXISTS idx_logs_ts ON logs(ts);",
		"CREATE INDEX IF NOT EXISTS idx_logs_level ON logs(level);",
		"CREATE INDEX IF NOT EXISTS idx_logs_source ON logs(source);",
		"CREATE INDEX IF NOT EXISTS idx_logs_category ON logs(category);",
	}

	for _, stmt := range statements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) InsertEvents(ctx context.Context, events []Event) error {
	if len(events) == 0 {
		return fmt.Errorf("%w: no events provided", ErrInvalidEvent)
	}
	for i := range events {
		if err := NormalizeEvent(&events[i]); err != nil {
			return fmt.Errorf("event %d: %w", i, err)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO logs (ts, level, source, category, message, context_json) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, event := range events {
		contextJSON := string(event.Context)
		if len(event.Context) == 0 {
			contextJSON = "{}"
		}
		if _, err := stmt.ExecContext(ctx, event.TS, event.Level, nullIfEmpty(event.Source), nullIfEmpty(event.Category), event.Message, contextJSON); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLiteStore) QueryEvents(ctx context.Context, q Query) ([]Event, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	}
	if q.Limit > 1000 {
		q.Limit = 1000
	}
	if q.Offset < 0 {
		q.Offset = 0
	}

	clauses := []string{}
	args := []any{}
	if q.From != nil {
		clauses = append(clauses, "ts >= ?")
		args = append(args, q.From.UTC().Format(time.RFC3339Nano))
	}
	if q.To != nil {
		clauses = append(clauses, "ts <= ?")
		args = append(args, q.To.UTC().Format(time.RFC3339Nano))
	}
	if q.Level != "" {
		clauses = append(clauses, "level = ?")
		args = append(args, q.Level)
	}
	if q.Source != "" {
		clauses = append(clauses, "source = ?")
		args = append(args, q.Source)
	}
	if q.Category != "" {
		clauses = append(clauses, "category = ?")
		args = append(args, q.Category)
	}

	query := "SELECT id, ts, level, COALESCE(source, ''), COALESCE(category, ''), message, COALESCE(context_json, '{}'), created_at FROM logs"
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?"
	args = append(args, q.Limit, q.Offset)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []Event{}
	for rows.Next() {
		var event Event
		var contextJSON string
		if err := rows.Scan(&event.ID, &event.TS, &event.Level, &event.Source, &event.Category, &event.Message, &contextJSON, &event.CreatedAt); err != nil {
			return nil, err
		}
		event.Context = json.RawMessage(contextJSON)
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *SQLiteStore) CleanupRetention(ctx context.Context, days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	cutoff := time.Now().AddDate(0, 0, -days).Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, "DELETE FROM logs WHERE ts < ?", cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func NormalizeEvent(event *Event) error {
	event.TS = strings.TrimSpace(event.TS)
	event.Level = strings.TrimSpace(strings.ToLower(event.Level))
	event.Source = strings.TrimSpace(event.Source)
	event.Category = strings.TrimSpace(event.Category)
	event.Message = strings.TrimSpace(event.Message)

	if event.TS == "" {
		return fmt.Errorf("%w: ts is required", ErrInvalidEvent)
	}
	ts, err := time.Parse(time.RFC3339Nano, event.TS)
	if err != nil {
		return fmt.Errorf("%w: ts must be RFC3339/RFC3339Nano", ErrInvalidEvent)
	}
	event.Timestamp = ts
	event.TS = ts.UTC().Format(time.RFC3339Nano)

	if event.Level == "" {
		return fmt.Errorf("%w: level is required", ErrInvalidEvent)
	}
	if event.Message == "" {
		return fmt.Errorf("%w: message is required", ErrInvalidEvent)
	}
	if len(event.Context) > 0 && !json.Valid(event.Context) {
		return fmt.Errorf("%w: context must be valid JSON", ErrInvalidEvent)
	}
	return nil
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}
