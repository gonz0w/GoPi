package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forge/internal/checkrun"
	"forge/internal/id"
	_ "modernc.org/sqlite"
)

type Service struct {
	produce []PlannedCheck
	db      *sql.DB
	now     func() time.Time
}

var _ API = (*Service)(nil)
var _ DirectiveEngine = (*Service)(nil)

func Open(path string) (*Service, error) {
	return OpenWithChecks(path, nil)
}

// OpenWithChecks fixes the trusted produce catalog for this service lifetime.
func OpenWithChecks(path string, produce []PlannedCheck) (*Service, error) {
	checks, err := checkrun.Union(produce, nil)
	if err != nil {
		return nil, err
	}
	if err := required("path", path); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("planning: resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, fmt.Errorf("planning: create database directory: %w", err)
	}
	query := url.Values{}
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "foreign_keys(ON)")
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_txlock", "immediate")
	dsn := (&url.URL{Scheme: "file", Path: abs, RawQuery: query.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("planning: open database: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	s := &Service{produce: checks, db: db, now: func() time.Time { return time.Now().UTC() }}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := verifyPragmas(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := os.Chmod(abs, 0o600); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("planning: secure database: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(abs + suffix); err == nil {
			_ = os.Chmod(abs+suffix, 0o600)
		}
	}
	return s, nil
}

func verifyPragmas(db *sql.DB) error {
	var foreignKeys, busy int
	var mode string
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		return err
	}
	if err := db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil {
		return err
	}
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		return err
	}
	if foreignKeys != 1 || busy < 5000 || strings.ToLower(mode) != "wal" {
		return fmt.Errorf("planning: unsafe SQLite pragmas: foreign_keys=%d busy_timeout=%d journal_mode=%s", foreignKeys, busy, mode)
	}
	return nil
}

func (s *Service) Close() error { return s.db.Close() }

type rowScanner interface{ Scan(...any) error }

func begin(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("planning: begin transaction: %w", err)
	}
	return tx, nil
}

func newID(prefix string) string                 { return prefix + "-" + id.NewLong() + id.NewLong() }
func timestamp(t time.Time) string               { return t.UTC().Format(time.RFC3339Nano) }
func parseTimestamp(v string) (time.Time, error) { return time.Parse(time.RFC3339Nano, v) }
func notFound(entity, objectID string) error {
	return fmt.Errorf("%w: %s %q", ErrNotFound, entity, objectID)
}
func transitionError(entity, objectID, from, to string) error {
	return fmt.Errorf("%w: %s %q cannot transition from %q to %q", ErrInvalidTransition, entity, objectID, from, to)
}

func validActor(actor Actor, human bool) error {
	if actor.Human != human {
		return &ValidationError{Field: "actor.human", Message: fmt.Sprintf("must be %t", human)}
	}
	if err := required("actor.agent_id", actor.AgentID); err != nil {
		return err
	}
	if !human {
		if err := required("actor.run_id", actor.RunID); err != nil {
			return err
		}
		if err := required("actor.session_id", actor.SessionID); err != nil {
			return err
		}
	}
	return nil
}

func validLifecycleActor(actor Actor) error {
	return validActor(actor, actor.Human)
}

func validVerdict(v Verdict) bool { return v == VerdictPass || v == VerdictFail || v == VerdictBlocked }

func journal(ctx context.Context, tx *sql.Tx, entity, objectID, from, to, reason string, actor *Actor, now time.Time) error {
	var runID, sessionID, agentID any
	var human any
	if actor != nil {
		runID, sessionID, agentID, human = actor.RunID, actor.SessionID, actor.AgentID, actor.Human
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO transition_journal
        (entity_type,entity_id,from_status,to_status,reason,run_id,session_id,agent_id,human,created_at)
        VALUES(?,?,?,?,?,?,?,?,?,?)`, entity, objectID, from, to, reason, runID, sessionID, agentID, human, timestamp(now))
	return err
}

func receipt(ctx context.Context, tx *sql.Tx, operation, key, resultID string, now time.Time) error {
	if key == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO idempotency_receipts(operation,idempotency_key,result_id,created_at) VALUES(?,?,?,?)`, operation, key, resultID, timestamp(now))
	if err != nil {
		return fmt.Errorf("%w: idempotency key already used for %s", ErrConflict, operation)
	}
	return nil
}

func existingReceipt(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, operation, key string) (string, bool, error) {
	if key == "" {
		return "", false, nil
	}
	var resultID string
	err := db.QueryRowContext(ctx, `SELECT result_id FROM idempotency_receipts WHERE operation=? AND idempotency_key=?`, operation, key).Scan(&resultID)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return resultID, err == nil, err
}

func encodeJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("planning: encode JSON: %w", err)
	}
	return string(raw), nil
}

func projectTx(ctx context.Context, tx *sql.Tx) (Project, error) {
	var p Project
	var created, updated string
	err := tx.QueryRowContext(ctx, `SELECT id,name,status,profile,created_at,updated_at FROM projects WHERE singleton=1`).Scan(
		&p.ID, &p.Name, &p.Status, &p.Profile, &created, &updated)
	if err == sql.ErrNoRows {
		return Project{}, notFound("project", "singleton")
	}
	if err != nil {
		return Project{}, err
	}
	p.CreatedAt, err = parseTimestamp(created)
	if err == nil {
		p.UpdatedAt, err = parseTimestamp(updated)
	}
	return p, err
}

func projectDB(ctx context.Context, db *sql.DB) (Project, error) {
	var p Project
	var created, updated string
	err := db.QueryRowContext(ctx, `SELECT id,name,status,profile,created_at,updated_at FROM projects WHERE singleton=1`).Scan(
		&p.ID, &p.Name, &p.Status, &p.Profile, &created, &updated)
	if err == sql.ErrNoRows {
		return Project{}, notFound("project", "singleton")
	}
	if err != nil {
		return Project{}, err
	}
	p.CreatedAt, err = parseTimestamp(created)
	if err == nil {
		p.UpdatedAt, err = parseTimestamp(updated)
	}
	return p, err
}

func updateProjectStatus(ctx context.Context, tx *sql.Tx, project Project, to ProjectStatus, reason string, actor *Actor, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE projects SET status=?,updated_at=? WHERE id=? AND status=?`, to, timestamp(now), project.ID, project.Status)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return transitionError("project", project.ID, string(project.Status), string(to))
	}
	return journal(ctx, tx, "project", project.ID, string(project.Status), string(to), reason, actor, now)
}

func rowsAffected(result sql.Result, entity, objectID string) error {
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound(entity, objectID)
	}
	return nil
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func isConstraint(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "constraint") || errors.Is(err, sql.ErrNoRows))
}
