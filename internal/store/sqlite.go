package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/session"
	_ "modernc.org/sqlite"
)

type SQLite struct {
	db *sql.DB
}

func Open(path string) (*SQLite, error) {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}
	if err := secureStoreParent(path); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	if err := secureSQLiteFiles(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	s := &SQLite{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := secureSQLiteFiles(path); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func secureStoreParent(path string) error {
	parent := filepath.Dir(path)
	info, err := os.Stat(parent)
	if err != nil {
		return err
	}
	if info.Mode().Perm() == 0o700 {
		return nil
	}

	// Avoid changing a shared custom directory. Empty directories, Forge's
	// standard directory, and directories containing only this SQLite store are
	// safe to tighten, including stores created by older versions.
	if filepath.Base(parent) == ".forge" {
		return os.Chmod(parent, 0o700)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	base := filepath.Base(path)
	for _, entry := range entries {
		switch entry.Name() {
		case base, base + "-wal", base + "-shm", base + "-journal":
		default:
			return nil
		}
	}
	return os.Chmod(parent, 0o700)
}

func secureSQLiteFiles(path string) error {
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(name, 0o600); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (s *SQLite) SaveSession(ctx context.Context, sess *session.Session) error {
	usage, err := json.Marshal(sess.Usage)
	if err != nil {
		return fmt.Errorf("encode session usage: %w", err)
	}
	meta, err := json.Marshal(sess.Metadata)
	if err != nil {
		return fmt.Errorf("encode session metadata: %w", err)
	}
	hist, err := json.Marshal(sess.History)
	if err != nil {
		return fmt.Errorf("encode session history: %w", err)
	}
	if sess.History == nil {
		hist = []byte("[]")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
INSERT INTO sessions(id, parent_session_id, title, pinned_at, created_at, updated_at, agent, model, token_usage, metadata, history)
VALUES(?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
	parent_session_id=excluded.parent_session_id,
	title=excluded.title,
	pinned_at=excluded.pinned_at,
	updated_at=excluded.updated_at,
	agent=excluded.agent,
	model=excluded.model,
	token_usage=excluded.token_usage,
	metadata=excluded.metadata,
		history=excluded.history
`, sess.ID, sess.ParentSessionID, sess.Title, nullableTime(sess.PinnedAt), sess.CreatedAt.Format(time.RFC3339Nano), sess.UpdatedAt.Format(time.RFC3339Nano),
		sess.Agent, sess.Model, string(usage), string(meta), string(hist))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE session_id=?`, sess.ID); err != nil {
		return err
	}
	for i, m := range sess.Messages {
		payload, err := json.Marshal(m)
		if err != nil {
			return fmt.Errorf("encode session message %d: %w", i, err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO messages(session_id, idx, role, content, payload) VALUES(?,?,?,?,?)
`, sess.ID, i, m.Role, m.Content, string(payload)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLite) LoadSession(ctx context.Context, id string) (*session.Session, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, COALESCE(parent_session_id, ''), title, pinned_at, created_at, updated_at, agent, model, token_usage, metadata, history FROM sessions WHERE id=?
`, id)
	sess, err := scanSession(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.loadMessages(ctx, sess); err != nil {
		return nil, err
	}
	return sess, nil
}

func (s *SQLite) LatestSession(ctx context.Context) (*session.Session, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, COALESCE(parent_session_id, ''), title, pinned_at, created_at, updated_at, agent, model, token_usage, metadata, history
FROM sessions WHERE parent_session_id IS NULL OR parent_session_id='' ORDER BY updated_at DESC, id ASC LIMIT 1
`)
	sess, err := scanSession(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.loadMessages(ctx, sess); err != nil {
		return nil, err
	}
	return sess, nil
}

func (s *SQLite) ListSessions(ctx context.Context, limit int) ([]*session.Session, error) {
	q := `
SELECT id, COALESCE(parent_session_id, ''), title, pinned_at, created_at, updated_at, agent, model, token_usage, metadata, history,
	COALESCE((SELECT content FROM messages WHERE session_id=sessions.id AND role='user' AND IFNULL(content,'') != '' ORDER BY idx LIMIT 1), '')
FROM sessions WHERE parent_session_id IS NULL OR parent_session_id='' ORDER BY pinned_at DESC, updated_at DESC, id ASC`
	var (
		rows *sql.Rows
		err  error
	)
	if limit > 0 {
		rows, err = s.db.QueryContext(ctx, q+` LIMIT ?`, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, q)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*session.Session
	for rows.Next() {
		sess, err := scanListedSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *SQLite) DeleteSession(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
WITH RECURSIVE descendants(id) AS (
	SELECT id FROM sessions WHERE id=?
	UNION ALL
	SELECT s.id FROM sessions s JOIN descendants d ON s.parent_session_id=d.id
)
SELECT id FROM descendants
`, id)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, sid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, sid := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE session_id=?`, sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM events
			WHERE (session_id=? AND COALESCE(conversation_session_id, '')='') OR conversation_session_id=?`, sid, sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE run_id IN (SELECT id FROM runs WHERE session_id=?)`, sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM runs WHERE session_id=?`, sid); err != nil {
			return err
		}
	}
	for i := len(ids) - 1; i >= 0; i-- {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id=?`, ids[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLite) PruneSessions(ctx context.Context, keep int, protect string, held ...string) error {
	if keep < 0 {
		keep = 0
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT s.id, s.pinned_at IS NOT NULL,
	EXISTS(SELECT 1 FROM messages m WHERE m.session_id=s.id AND m.role='user' AND IFNULL(m.content,'') != '')
FROM sessions s WHERE s.parent_session_id IS NULL OR s.parent_session_id=''
ORDER BY s.pinned_at DESC, s.updated_at DESC, s.id ASC
`)
	if err != nil {
		return err
	}
	type row struct {
		id     string
		pinned bool
		has    bool
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.pinned, &r.has); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	kept := 0
	for _, r := range all {
		if r.pinned || slices.Contains(held, r.id) {
			continue
		}
		if r.id == protect {
			if r.has {
				kept++
			}
			continue
		}
		if !r.has {
			if err := s.DeleteSession(ctx, r.id); err != nil {
				return err
			}
			continue
		}
		if kept < keep {
			kept++
			continue
		}
		if err := s.DeleteSession(ctx, r.id); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) loadMessages(ctx context.Context, sess *session.Session) error {
	rows, err := s.db.QueryContext(ctx, `
SELECT payload FROM messages WHERE session_id=? ORDER BY idx
`, sess.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return err
		}
		var m model.Message
		if err := json.Unmarshal([]byte(payload), &m); err != nil {
			return err
		}
		sess.Messages = append(sess.Messages, m)
	}
	return rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSession(row rowScanner) (*session.Session, error) {
	var (
		sess                          session.Session
		created, updated, usage, meta string
		pinned, history               sql.NullString
	)
	if err := row.Scan(&sess.ID, &sess.ParentSessionID, &sess.Title, &pinned, &created, &updated, &sess.Agent, &sess.Model, &usage, &meta, &history); err != nil {
		return nil, err
	}
	if err := decodeSession(&sess, pinned, created, updated, usage, meta, history); err != nil {
		return nil, err
	}
	return &sess, nil
}

func scanListedSession(row rowScanner) (*session.Session, error) {
	var (
		sess                          session.Session
		created, updated, usage, meta string
		pinned, history               sql.NullString
		preview                       string
	)
	if err := row.Scan(&sess.ID, &sess.ParentSessionID, &sess.Title, &pinned, &created, &updated, &sess.Agent, &sess.Model, &usage, &meta, &history, &preview); err != nil {
		return nil, err
	}
	if err := decodeSession(&sess, pinned, created, updated, usage, meta, history); err != nil {
		return nil, err
	}
	sess.Preview = preview
	return &sess, nil
}

func decodeSession(sess *session.Session, pinned sql.NullString, created, updated, usage, meta string, history sql.NullString) error {
	sess.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	sess.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	if pinned.Valid && pinned.String != "" {
		value, err := time.Parse(time.RFC3339Nano, pinned.String)
		if err != nil {
			return fmt.Errorf("decode session %q pinned_at: %w", sess.ID, err)
		}
		sess.PinnedAt = &value
	}
	if err := json.Unmarshal([]byte(usage), &sess.Usage); err != nil {
		return fmt.Errorf("decode session %q usage: %w", sess.ID, err)
	}
	if err := json.Unmarshal([]byte(meta), &sess.Metadata); err != nil {
		return fmt.Errorf("decode session %q metadata: %w", sess.ID, err)
	}
	if sess.Metadata == nil {
		sess.Metadata = map[string]string{}
	}
	if history.Valid && history.String != "" && history.String != "null" {
		if err := json.Unmarshal([]byte(history.String), &sess.History); err != nil {
			return fmt.Errorf("decode session %q history: %w", sess.ID, err)
		}
	}
	return nil
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.Format(time.RFC3339Nano)
}

func (s *SQLite) SaveRun(ctx context.Context, r Run) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO runs(id, session_id, parent_run_id, kind, name, status, graph_path, graph_hash, input_json, created_at, updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
	status=excluded.status,
	updated_at=excluded.updated_at
`, r.ID, r.SessionID, r.ParentRunID, r.Kind, r.Name, r.Status, r.GraphPath, r.GraphHash, string(r.InputJSON),
		r.CreatedAt.Format(time.RFC3339Nano), r.UpdatedAt.Format(time.RFC3339Nano))
	return err
}

func (s *SQLite) LoadRun(ctx context.Context, id string) (*Run, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, session_id, parent_run_id, kind, name, status, graph_path, COALESCE(graph_hash, ''), input_json, created_at, updated_at
FROM runs WHERE id=?
`, id)
	var r Run
	var created, updated, input string
	if err := row.Scan(&r.ID, &r.SessionID, &r.ParentRunID, &r.Kind, &r.Name, &r.Status, &r.GraphPath, &r.GraphHash, &input, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	r.InputJSON = []byte(input)
	r.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return &r, nil
}

func (s *SQLite) SaveEvent(ctx context.Context, e event.Event) error {
	_, err := s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO events(id, run_id, parent_run_id, session_id, conversation_session_id, sequence, timestamp, event_type, source, payload_json)
SELECT ?,?,?,?,?,?,?,?,?,?
WHERE EXISTS (SELECT 1 FROM sessions WHERE id=CASE WHEN ?='' THEN ? ELSE ? END)
`, e.ID, e.RunID, e.ParentRunID, e.SessionID, e.ConversationSessionID, e.Sequence, e.Timestamp.Format(time.RFC3339Nano), e.Type, e.Source, string(e.Data),
		e.ConversationSessionID, e.SessionID, e.ConversationSessionID)
	return err
}

func (s *SQLite) ListEvents(ctx context.Context, runID string) ([]event.Event, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, run_id, COALESCE(parent_run_id, ''), session_id, COALESCE(conversation_session_id, ''), sequence, timestamp, event_type, source, payload_json
FROM events WHERE run_id=? ORDER BY sequence
`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []event.Event
	for rows.Next() {
		var e event.Event
		var ts, payload string
		if err := rows.Scan(&e.ID, &e.RunID, &e.ParentRunID, &e.SessionID, &e.ConversationSessionID, &e.Sequence, &ts, &e.Type, &e.Source, &payload); err != nil {
			return nil, err
		}
		e.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		e.Data = json.RawMessage(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *SQLite) ListConversationEvents(ctx context.Context, sessionID string) ([]event.Event, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, run_id, COALESCE(parent_run_id, ''), session_id, COALESCE(conversation_session_id, ''), sequence, timestamp, event_type, source, payload_json
FROM events WHERE session_id=? OR conversation_session_id=? ORDER BY timestamp, sequence
`, sessionID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanConversationEvents(rows)
}

func scanConversationEvents(rows *sql.Rows) ([]event.Event, error) {
	var out []event.Event
	for rows.Next() {
		var ev event.Event
		var timestamp, payload string
		if err := rows.Scan(&ev.ID, &ev.RunID, &ev.ParentRunID, &ev.SessionID, &ev.ConversationSessionID, &ev.Sequence, &timestamp, &ev.Type, &ev.Source, &payload); err != nil {
			return nil, err
		}
		ev.Timestamp, _ = time.Parse(time.RFC3339Nano, timestamp)
		ev.Data = json.RawMessage(payload)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *SQLite) SaveCheckpoint(ctx context.Context, c Checkpoint) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO checkpoints(id, run_id, node_id, sequence, state_json, created_at)
VALUES(?,?,?,?,?,?)
`, c.ID, c.RunID, c.NodeID, c.Sequence, string(c.StateJSON), c.CreatedAt.Format(time.RFC3339Nano))
	return err
}

func (s *SQLite) LatestCheckpoint(ctx context.Context, runID string) (*Checkpoint, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, run_id, node_id, sequence, state_json, created_at
FROM checkpoints WHERE run_id=? ORDER BY sequence DESC LIMIT 1
`, runID)
	var c Checkpoint
	var state, created string
	if err := row.Scan(&c.ID, &c.RunID, &c.NodeID, &c.Sequence, &state, &created); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	c.StateJSON = []byte(state)
	c.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return &c, nil
}

func (s *SQLite) Close() error { return s.db.Close() }
