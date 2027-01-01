package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/session"
)

func TestMemoryAndSQLite(t *testing.T) {
	ctx := context.Background()
	stores := []Store{NewMemory()}
	sql, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	stores = append(stores, sql)
	for _, st := range stores {
		s := session.New("default", "coding")
		s.Add(model.Message{Role: "user", Content: "hi"})
		s.Add(model.Message{Role: "assistant", Content: "answer", Reasoning: "because"})
		if err := st.SaveSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		got, err := st.LoadSession(ctx, s.ID)
		if err != nil || got == nil || len(got.Messages) != 2 || got.Messages[1].Reasoning != "because" {
			t.Fatalf("load session: %v %+v", err, got)
		}
		ev := event.New(event.AgentStarted, "agent/default", "run1", s.ID, map[string]any{"a": 1})
		ev.Sequence = 1
		ev.ParentRunID = "parent1"
		ev.ConversationSessionID = s.ID
		if err := st.SaveEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
		events, err := st.ListEvents(ctx, "run1")
		if err != nil || len(events) != 1 || events[0].ParentRunID != "parent1" || events[0].ConversationSessionID != s.ID {
			t.Fatalf("events: %v %d", err, len(events))
		}
		if err := st.SaveCheckpoint(ctx, Checkpoint{
			ID: "c1", RunID: "run1", NodeID: "n", Sequence: 1, StateJSON: []byte(`{"ok":true}`), CreatedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		ck, err := st.LatestCheckpoint(ctx, "run1")
		if err != nil || ck == nil || ck.NodeID != "n" {
			t.Fatalf("ckpt: %v %+v", err, ck)
		}
	}
}

func TestHistoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	sql, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	for _, st := range []Store{NewMemory(), sql} {
		s := session.New("default", "coding")
		s.History = []string{"/help", "hello", "again"}
		s.Add(model.Message{Role: "user", Content: "hello"})
		if err := st.SaveSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		got, err := st.LoadSession(ctx, s.ID)
		if err != nil || got == nil {
			t.Fatalf("load: %v", err)
		}
		if len(got.History) != 3 || got.History[0] != "/help" || got.History[2] != "again" {
			t.Fatalf("history: %#v", got.History)
		}
	}
}

func TestProjectedEventsSurviveChildCleanupAndFollowParentDeletion(t *testing.T) {
	ctx := context.Background()
	sqlite, err := Open(filepath.Join(t.TempDir(), "projected.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlite.Close()
	for _, st := range []Store{NewMemory(), sqlite} {
		parent := session.New("default", "fake")
		child := session.NewChild(parent.ID, "worker", "fake")
		if err := st.SaveSession(ctx, parent); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveSession(ctx, child); err != nil {
			t.Fatal(err)
		}
		ev := event.ToConversation(event.New(event.ToolStarted, "tool/read", "run", child.ID, nil), parent.ID)
		ev.Sequence = 1
		if err := st.SaveEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteSession(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
		events, err := st.ListConversationEvents(ctx, parent.ID)
		if err != nil || len(events) != 1 || events[0].ConversationSessionID != parent.ID {
			t.Fatalf("projected event after child cleanup: events=%+v err=%v", events, err)
		}
		if err := st.DeleteSession(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		late := event.ToConversation(event.New(event.ToolCompleted, "tool/read", "late-run", child.ID, nil), parent.ID)
		late.Sequence = 2
		if err := st.SaveEvent(ctx, late); err != nil {
			t.Fatal(err)
		}
		events, err = st.ListConversationEvents(ctx, parent.ID)
		if err != nil || len(events) != 0 {
			t.Fatalf("projected event survived parent deletion: events=%+v err=%v", events, err)
		}
	}
}

func TestPruneSessions(t *testing.T) {
	ctx := context.Background()
	sql, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	for _, st := range []Store{NewMemory(), sql} {
		var ids []string
		base := time.Now().UTC().Add(-time.Hour)
		for i := 0; i < 8; i++ {
			s := session.New("default", "coding")
			s.Add(model.Message{Role: "user", Content: "m"})
			s.UpdatedAt = base.Add(time.Duration(i) * time.Second)
			if err := st.SaveSession(ctx, s); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, s.ID)
		}
		empty := session.New("default", "coding")
		empty.UpdatedAt = base.Add(20 * time.Second)
		if err := st.SaveSession(ctx, empty); err != nil {
			t.Fatal(err)
		}
		protect := ids[0]
		if err := st.PruneSessions(ctx, 3, protect, empty.ID, ids[1]); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{empty.ID, ids[1]} {
			if s, err := st.LoadSession(ctx, id); err != nil || s == nil || s.PinnedAt != nil {
				t.Fatal("temporary protection lost a draft owner or created a pin")
			}
		}
		if err := st.PruneSessions(ctx, 3, protect); err != nil {
			t.Fatal(err)
		}
		list, err := st.ListSessions(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		kept := map[string]bool{}
		for _, s := range list {
			kept[s.ID] = true
		}
		if kept[empty.ID] {
			t.Fatal("empty session should be pruned")
		}
		if !kept[protect] {
			t.Fatal("protected session should remain")
		}
		if !kept[ids[7]] || !kept[ids[6]] {
			t.Fatal("newest conversations should remain")
		}
		if kept[ids[1]] {
			t.Fatal("old conversation should be pruned")
		}
		if len(list) > 4 {
			t.Fatalf("too many kept: %d", len(list))
		}
	}
}

func TestSessionListOrdering(t *testing.T) {
	ctx := context.Background()
	sqlStore, err := Open(filepath.Join(t.TempDir(), "ordering.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlStore.Close()

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, st := range []Store{NewMemory(), sqlStore} {
		pinnedOld := base.Add(time.Minute)
		pinnedNew := base.Add(2 * time.Minute)
		sessions := []*session.Session{
			{ID: "unpinned-b", CreatedAt: base, UpdatedAt: base.Add(4 * time.Minute), Metadata: map[string]string{}},
			{ID: "pinned-old", PinnedAt: &pinnedOld, CreatedAt: base, UpdatedAt: base.Add(10 * time.Minute), Metadata: map[string]string{}},
			{ID: "unpinned-a", CreatedAt: base, UpdatedAt: base.Add(4 * time.Minute), Metadata: map[string]string{}},
			{ID: "pinned-new", PinnedAt: &pinnedNew, CreatedAt: base, UpdatedAt: base, Metadata: map[string]string{}},
			{ID: "unpinned-new", CreatedAt: base, UpdatedAt: base.Add(5 * time.Minute), Metadata: map[string]string{}},
			{ID: "child", ParentSessionID: "pinned-new", CreatedAt: base, UpdatedAt: base.Add(time.Hour), Metadata: map[string]string{}},
		}
		for _, sess := range sessions {
			if err := st.SaveSession(ctx, sess); err != nil {
				t.Fatal(err)
			}
		}
		listed, err := st.ListSessions(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"pinned-new", "pinned-old", "unpinned-new", "unpinned-a", "unpinned-b"}
		if got := sessionIDs(listed); !reflect.DeepEqual(got, want) {
			t.Fatalf("ordered IDs = %v, want %v", got, want)
		}
		limited, err := st.ListSessions(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		if got := sessionIDs(limited); !reflect.DeepEqual(got, want[:2]) {
			t.Fatalf("limited IDs = %v, want %v", got, want[:2])
		}
	}
}

func TestPinnedSessionsSurvivePruningBeyondRetention(t *testing.T) {
	ctx := context.Background()
	sqlStore, err := Open(filepath.Join(t.TempDir(), "pinned-prune.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlStore.Close()

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, st := range []Store{NewMemory(), sqlStore} {
		pinTime := base
		pinnedEmpty := &session.Session{ID: "pinned-empty", PinnedAt: &pinTime, CreatedAt: base, UpdatedAt: base, Metadata: map[string]string{}}
		pinnedConversation := &session.Session{ID: "pinned-conversation", PinnedAt: &pinTime, CreatedAt: base, UpdatedAt: base, Metadata: map[string]string{}}
		pinnedConversation.Add(model.Message{Role: "user", Content: "keep pinned"})
		pinnedConversation.UpdatedAt = base
		newest := &session.Session{ID: "newest", CreatedAt: base, Metadata: map[string]string{}}
		newest.Add(model.Message{Role: "user", Content: "keep newest"})
		newest.UpdatedAt = base.Add(3 * time.Minute)
		old := &session.Session{ID: "old", CreatedAt: base, Metadata: map[string]string{}}
		old.Add(model.Message{Role: "user", Content: "prune old"})
		old.UpdatedAt = base.Add(time.Minute)
		for _, sess := range []*session.Session{pinnedEmpty, pinnedConversation, newest, old} {
			if err := st.SaveSession(ctx, sess); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.PruneSessions(ctx, 1, ""); err != nil {
			t.Fatal(err)
		}
		listed, err := st.ListSessions(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"pinned-conversation", "pinned-empty", "newest"}
		if got := sessionIDs(listed); !reflect.DeepEqual(got, want) {
			t.Fatalf("IDs after prune = %v, want %v", got, want)
		}
		if loaded, err := st.LoadSession(ctx, "old"); err != nil || loaded != nil {
			t.Fatalf("old session after prune = %+v, err=%v", loaded, err)
		}
	}
}

func sessionIDs(sessions []*session.Session) []string {
	ids := make([]string, len(sessions))
	for i, sess := range sessions {
		ids[i] = sess.ID
	}
	return ids
}

func TestDeleteSession(t *testing.T) {
	ctx := context.Background()
	sql, err := Open(filepath.Join(t.TempDir(), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	s := session.New("default", "coding")
	s.Add(model.Message{Role: "user", Content: "hi"})
	if err := sql.SaveSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := sql.DeleteSession(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	got, err := sql.LoadSession(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("deleted session still present: %+v", got)
	}
}

func TestChildSessionsAreHiddenAndDeletedWithParent(t *testing.T) {
	ctx := context.Background()
	sqlStore, err := Open(filepath.Join(t.TempDir(), "children.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlStore.Close()
	for _, st := range []Store{NewMemory(), sqlStore} {
		parent := session.New("default", "coding")
		parent.Add(model.Message{Role: "user", Content: "root"})
		child := session.NewChild(parent.ID, "worker", "coding")
		child.Add(model.Message{Role: "user", Content: "work"})
		grandchild := session.NewChild(child.ID, "worker", "coding")
		grandchild.Usage = model.Usage{InputTokens: 10, OutputTokens: 2, CachedInputTokens: 4}
		for _, sess := range []*session.Session{parent, child, grandchild} {
			if err := st.SaveSession(ctx, sess); err != nil {
				t.Fatal(err)
			}
		}
		gotChild, err := st.LoadSession(ctx, child.ID)
		if err != nil || gotChild == nil || gotChild.ParentSessionID != parent.ID {
			t.Fatalf("child round trip=%+v err=%v", gotChild, err)
		}
		gotGrandchild, err := st.LoadSession(ctx, grandchild.ID)
		if err != nil || gotGrandchild == nil || gotGrandchild.Usage.CachedInputTokens != 4 {
			t.Fatalf("usage round trip=%+v err=%v", gotGrandchild, err)
		}
		listed, err := st.ListSessions(ctx, 0)
		if err != nil || len(listed) != 1 || listed[0].ID != parent.ID {
			t.Fatalf("root sessions=%+v err=%v", listed, err)
		}
		if err := st.DeleteSession(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{parent.ID, child.ID, grandchild.ID} {
			loaded, err := st.LoadSession(ctx, id)
			if err != nil || loaded != nil {
				t.Fatalf("session %s survived recursive delete: %+v err=%v", id, loaded, err)
			}
		}
	}
}

func TestSQLiteMigratesLegacyDataAndReopensIdempotently(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`
CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	agent TEXT,
	model TEXT,
	token_usage TEXT,
	metadata TEXT
);
CREATE TABLE messages (
	session_id TEXT NOT NULL,
	idx INTEGER NOT NULL,
	role TEXT NOT NULL,
	content TEXT,
	payload TEXT,
	PRIMARY KEY (session_id, idx)
);
CREATE TABLE runs (
	id TEXT PRIMARY KEY,
	session_id TEXT,
	parent_run_id TEXT,
	kind TEXT,
	name TEXT,
	status TEXT,
	graph_path TEXT,
	input_json TEXT,
	created_at TEXT,
	updated_at TEXT
);
INSERT INTO sessions(id, created_at, updated_at, agent, model, token_usage, metadata)
VALUES('legacy-session', '2026-01-02T03:04:05Z', '2026-01-02T03:04:06Z', 'agent', 'model', '{}', '{"origin":"legacy"}');
INSERT INTO messages(session_id, idx, role, content, payload)
VALUES('legacy-session', 0, 'user', 'legacy message', '{"Role":"user","Content":"legacy message"}');
INSERT INTO runs(id, session_id, parent_run_id, kind, name, status, graph_path, input_json, created_at, updated_at)
VALUES('legacy-run', 'legacy-session', '', 'graph', 'legacy', 'complete', 'graph.yaml', '{"input":true}', '2026-01-02T03:04:05Z', '2026-01-02T03:04:06Z');
`); err != nil {
		_ = legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	assertLegacyData(t, ctx, st)
	var sessionColumns, orderingIndexes int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name IN ('title', 'pinned_at')`).Scan(&sessionColumns); err != nil {
		t.Fatal(err)
	}
	if sessionColumns != 2 {
		t.Fatalf("v2 session columns = %d, want 2", sessionColumns)
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_sessions_root_order'`).Scan(&orderingIndexes); err != nil {
		t.Fatal(err)
	}
	if orderingIndexes != 1 {
		t.Fatalf("v2 ordering indexes = %d, want 1", orderingIndexes)
	}
	migrated, err := st.LoadSession(ctx, "legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	if migrated.Title != "" || migrated.PinnedAt != nil {
		t.Fatalf("legacy v2 defaults = title %q pinned %v", migrated.Title, migrated.PinnedAt)
	}
	pinnedAt := time.Date(2026, 1, 3, 4, 5, 6, 7, time.UTC)
	migrated.Title = "Migrated title"
	migrated.PinnedAt = &pinnedAt
	if err := st.SaveSession(ctx, migrated); err != nil {
		t.Fatal(err)
	}
	var count, version int
	if err := st.db.QueryRow(`SELECT COUNT(*), MAX(version) FROM schema_migrations`).Scan(&count, &version); err != nil {
		t.Fatal(err)
	}
	if count != len(sqliteMigrations) || version != sqliteMigrations[len(sqliteMigrations)-1].version {
		t.Fatalf("migration records = %d at version %d", count, version)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	assertLegacyData(t, ctx, st)
	migrated, err = st.LoadSession(ctx, "legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	if migrated.Title != "Migrated title" || migrated.PinnedAt == nil || !migrated.PinnedAt.Equal(pinnedAt) {
		t.Fatalf("v2 fields after reopen = %+v", migrated)
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(sqliteMigrations) {
		t.Fatalf("reopen recorded %d migrations, want %d", count, len(sqliteMigrations))
	}
}

func assertLegacyData(t *testing.T, ctx context.Context, st *SQLite) {
	t.Helper()
	sess, err := st.LoadSession(ctx, "legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	if sess == nil || sess.Metadata["origin"] != "legacy" || len(sess.Messages) != 1 || sess.Messages[0].Content != "legacy message" {
		t.Fatalf("legacy session did not survive migration: %+v", sess)
	}
	run, err := st.LoadRun(ctx, "legacy-run")
	if err != nil {
		t.Fatal(err)
	}
	if run == nil || run.SessionID != sess.ID || run.GraphPath != "graph.yaml" || run.GraphHash != "" {
		t.Fatalf("legacy run did not survive migration: %+v", run)
	}
}

func TestSQLiteRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newer.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	newer := sqliteMigrations[len(sqliteMigrations)-1].version + 1
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	); INSERT INTO schema_migrations(version, name, applied_at) VALUES(?, 'future', '2026-01-02T03:04:05Z')`, newer); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if st != nil {
		_ = st.Close()
		t.Fatal("Open returned a store for a newer schema")
	}
	if err == nil || !strings.Contains(err.Error(), "newer than supported") {
		t.Fatalf("Open error = %v, want newer schema rejection", err)
	}
}

func TestSQLiteVersionThreeRepairsPreviouslyVersionedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "version-two.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL);
INSERT INTO schema_migrations(version, name, applied_at) VALUES(1, 'legacy schema', '2026-01-01T00:00:00Z');
INSERT INTO schema_migrations(version, name, applied_at) VALUES(2, 'session titles and pins', '2026-01-01T00:00:01Z');
CREATE TABLE events (id TEXT PRIMARY KEY, run_id TEXT, session_id TEXT, sequence INTEGER, timestamp TEXT, event_type TEXT, source TEXT, payload_json TEXT);
CREATE TABLE runs (id TEXT PRIMARY KEY, session_id TEXT);
`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for table, columns := range map[string][]string{
		"events": {"parent_run_id", "conversation_session_id"},
		"runs":   {"graph_hash"},
	} {
		rows, err := st.db.Query(`PRAGMA table_info(` + table + `)`)
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]bool{}
		for rows.Next() {
			var cid, notNull, primaryKey int
			var name, columnType string
			var defaultValue any
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				_ = rows.Close()
				t.Fatal(err)
			}
			found[name] = true
		}
		_ = rows.Close()
		for _, column := range columns {
			if !found[column] {
				t.Fatalf("migration 3 did not add %s.%s", table, column)
			}
		}
	}
}

func TestSQLiteMigratesAndPersistsEventParentRunID(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "events.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE events (
		id TEXT PRIMARY KEY,
		run_id TEXT,
		session_id TEXT,
		sequence INTEGER,
		timestamp TEXT,
		event_type TEXT,
		source TEXT,
		payload_json TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	legacySession := session.New("default", "fake")
	legacySession.ID = "session"
	if err := st.SaveSession(ctx, legacySession); err != nil {
		t.Fatal(err)
	}
	ev := event.New(event.GraphStarted, "graph/child", "child", "session", nil)
	ev.ParentRunID = "parent"
	if err := st.SaveEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	events, err := st.ListEvents(ctx, "child")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ParentRunID != "parent" {
		t.Fatalf("parent run ID did not round trip: %+v", events)
	}
}

func TestSQLitePermissions(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "store")
	path := filepath.Join(parent, "forge.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	assertMode(t, parent, 0o700)
	assertMode(t, path, 0o600)
	assertMode(t, path+"-wal", 0o600)
	assertMode(t, path+"-shm", 0o600)
}

func TestSQLiteHardensExistingStorePermissions(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "store")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "forge.db")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	assertMode(t, parent, 0o700)
	assertMode(t, path, 0o600)
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %#o, want %#o", path, got, want)
	}
}

func TestMemorySessionDeepCopy(t *testing.T) {
	ctx := context.Background()
	st := NewMemory()
	s := session.New("agent", "model")
	pinnedAt := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	s.PinnedAt = &pinnedAt
	s.Metadata["key"] = "saved"
	s.History = []string{"saved"}
	s.Messages = []model.Message{{
		Role: "assistant",
		ToolCalls: []model.ToolCall{{
			ID: "call", Name: "saved", Arguments: json.RawMessage(`{"saved":true}`),
		}},
	}}
	if err := st.SaveSession(ctx, s); err != nil {
		t.Fatal(err)
	}

	s.Metadata["key"] = "original-mutated"
	s.PinnedAt = nil
	s.History[0] = "original-mutated"
	s.Messages[0].ToolCalls[0].Name = "original-mutated"
	s.Messages[0].ToolCalls[0].Arguments[2] = 'X'
	loaded, err := st.LoadSession(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertSavedSession(t, loaded)

	loaded.Metadata["key"] = "loaded-mutated"
	*loaded.PinnedAt = loaded.PinnedAt.Add(time.Hour)
	loaded.History[0] = "loaded-mutated"
	loaded.Messages[0].ToolCalls[0].Name = "loaded-mutated"
	loaded.Messages[0].ToolCalls[0].Arguments[2] = 'Y'
	reloaded, err := st.LoadSession(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertSavedSession(t, reloaded)
}

func assertSavedSession(t *testing.T, s *session.Session) {
	t.Helper()
	if s.Metadata["key"] != "saved" || s.History[0] != "saved" || s.Messages[0].ToolCalls[0].Name != "saved" {
		t.Fatalf("session contains aliased data: %+v", s)
	}
	if got := string(s.Messages[0].ToolCalls[0].Arguments); got != `{"saved":true}` {
		t.Fatalf("tool arguments contain aliased data: %s", got)
	}
	wantPinned := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	if s.PinnedAt == nil || !s.PinnedAt.Equal(wantPinned) {
		t.Fatalf("pinned timestamp contains aliased data: %v", s.PinnedAt)
	}
}

func TestSQLiteReturnsCorruptSessionJSON(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "corrupt.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := session.New("agent", "model")
	if err := st.SaveSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE sessions SET metadata = '{' WHERE id = ?`, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadSession(ctx, s.ID); err == nil {
		t.Fatal("LoadSession accepted corrupt metadata JSON")
	}
}

func TestRecentSessionEvents(t *testing.T) {
	ctx := t.Context()
	db, err := Open(filepath.Join(t.TempDir(), "recent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, st := range []Store{NewMemory(), db} {
		root, child := session.New("default", "model"), session.New("worker", "model")
		child.ParentSessionID = root.ID
		for _, s := range []*session.Session{root, child} {
			if err := st.SaveSession(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
		start := event.New(event.AgentStarted, "agent/default", "run", root.ID, nil)
		retry := event.New(event.ModelRetry, "agent/default", "run", root.ID, strings.Repeat("a", 4097))
		denied := event.ToConversation(event.NewChild(event.PolicyDenied, "tool/test", "child", "run", child.ID, nil), root.ID)
		for _, ev := range []event.Event{start, retry, denied, event.New(event.AgentCompleted, "agent/default", "run", root.ID, nil)} {
			if err := st.SaveEvent(ctx, ev); err != nil {
				t.Fatal(err)
			}
		}
		types := []string{event.AgentStarted, event.ModelRetry, event.PolicyDenied}
		got, err := st.RecentSessionEvents(ctx, types, 2)
		if err != nil || len(got) != 2 || got[0].ID != retry.ID || len(got[0].Data) != 0 || got[1].ID != denied.ID {
			t.Fatalf("%T replay %v %+v", st, err, got)
		}
		if err := st.DeleteSession(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
		got, err = st.RecentSessionEvents(ctx, types, 3)
		if err != nil || len(got) != 2 || got[0].ID != start.ID || got[1].ID != retry.ID {
			t.Fatalf("%T after removal %v %+v", st, err, got)
		}
	}
}
