package knowledge

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenSQLiteSecurity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "knowledge.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	var fk, busy, version int
	var mode string
	if err = s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if fk != 1 || busy != 5000 || !strings.EqualFold(mode, "wal") || version != 1 {
		t.Fatalf("fk=%d busy=%d mode=%s user_version=%d", fk, busy, mode, version)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}

func TestSchemaRecreate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "knowledge.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`PRAGMA user_version=99`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		if strings.Contains(err.Error(), "unsupported code index schema version") {
			t.Fatalf("schema recreate refused: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	var version int
	if err = s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Fatalf("user_version=%d, want 1", version)
	}
	code, life := goldenSources()
	if err := s.Rebuild(context.Background(), code, life); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Path(context.Background(), NodeID("claim", goldenClaimID), NodeID("file", goldenFile), 4); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownPredicateDropped(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := s.putNode(ctx, "task", "a", "a"); err != nil {
		t.Fatal(err)
	}
	if err := s.putNode(ctx, "task", "b", "b"); err != nil {
		t.Fatal(err)
	}
	before, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.putTriple(ctx, NodeID("task", "a"), "not_a_real_pred", NodeID("task", "b")); err != nil {
		t.Fatal(err)
	}
	after, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Triples != before.Triples {
		t.Fatalf("triples=%d, want %d", after.Triples, before.Triples)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM triples WHERE p=?`, "not_a_real_pred").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("unknown predicate rows=%d, want 0", n)
	}
}

func TestPutNodeDoesNotDuplicateFTS(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := s.putNode(ctx, "task", "a", "a"); err != nil {
		t.Fatal(err)
	}
	if err := s.putNode(ctx, "task", "a", "a"); err != nil {
		t.Fatal(err)
	}
	id := NodeID("task", "a")
	var fts, nodes int
	if err := s.db.QueryRow(`SELECT count(*) FROM node_fts WHERE id=?`, id).Scan(&fts); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, id).Scan(&nodes); err != nil {
		t.Fatal(err)
	}
	if fts != 1 || nodes != 1 {
		t.Fatalf("fts=%d nodes=%d, want 1 and 1", fts, nodes)
	}
}

func TestSuggestionsAmbiguousSymbol(t *testing.T) {
	ws := t.TempDir()
	s, err := Open(DefaultPath(ws))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, id := range []string{"a.go#Run@1", "b.go#Run@3"} {
		if err := s.putNode(t.Context(), "symbol", id, "Run"); err != nil {
			t.Fatal(err)
		}
	}
	out, err := Suggestions(t.Context(), ws, "run")
	if err != nil || len(out) != 2 || out[0].ID == out[1].ID {
		t.Fatal(out, err)
	}
}
