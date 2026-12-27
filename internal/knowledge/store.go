package knowledge

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"forge/internal/ferr"
	"forge/internal/project"
	_ "modernc.org/sqlite"
)

const knowledgeSchemaVersion = 1

type Store struct {
	db     *sql.DB
	path   string
	mu     sync.Mutex
	closed bool
}

func DefaultPath(workspace string) string {
	return filepath.Join(project.Dir(workspace), "knowledge.db")
}

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, ferr.Config("knowledge", "path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("knowledge: resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, fmt.Errorf("knowledge: create database directory: %w", err)
	}
	s, err := openAt(abs)
	if err != nil {
		return nil, err
	}
	version, err := s.userVersion(context.Background())
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	if version != 0 && version != knowledgeSchemaVersion {
		_ = s.Close()
		_ = os.Remove(abs)
		_ = os.Remove(abs + "-wal")
		_ = os.Remove(abs + "-shm")
		s, err = openAt(abs)
		if err != nil {
			return nil, err
		}
	}
	if err := s.migrate(context.Background()); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := os.Chmod(abs, 0o600); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("knowledge: secure database: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(abs + suffix); err == nil {
			_ = os.Chmod(abs+suffix, 0o600)
		}
	}
	return s, nil
}

func openAt(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("knowledge: open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	return &Store{db: db, path: path}, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) userVersion(ctx context.Context) (int, error) {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("knowledge: read user_version: %w", err)
	}
	return version, nil
}

func (s *Store) migrate(ctx context.Context) error {
	statements := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
		`CREATE TABLE IF NOT EXISTS nodes (
			id TEXT PRIMARY KEY,
			type TEXT NOT NULL,
			label TEXT NOT NULL,
			attrs TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE TABLE IF NOT EXISTS triples (
			id TEXT PRIMARY KEY,
			s TEXT NOT NULL REFERENCES nodes(id),
			p TEXT NOT NULL,
			o TEXT NOT NULL REFERENCES nodes(id),
			provenance TEXT NOT NULL DEFAULT '[]'
		)`,
		"CREATE INDEX IF NOT EXISTS triples_s ON triples(s, p)",
		"CREATE INDEX IF NOT EXISTS triples_o ON triples(o, p)",
		"CREATE INDEX IF NOT EXISTS triples_p ON triples(p)",
		"CREATE VIRTUAL TABLE IF NOT EXISTS node_fts USING fts5(id UNINDEXED, label)",
		"CREATE TABLE IF NOT EXISTS graph_features (name TEXT PRIMARY KEY)",
		fmt.Sprintf("PRAGMA user_version=%d", knowledgeSchemaVersion),
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("knowledge: migrate: %w", err)
		}
	}
	return nil
}

func (s *Store) putNode(ctx context.Context, typ, id, label string) error {
	if !AllowedType(typ) {
		return nil
	}
	if label == "" {
		label = id
	}
	nid := NodeID(typ, id)
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO nodes(id, type, label, attrs) VALUES(?,?,?,'{}')`, nid, typ, label); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM node_fts WHERE id=?`, nid); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO node_fts(id, label) VALUES(?,?)`, nid, label)
	return err
}

func (s *Store) putTriple(ctx context.Context, subj, pred, obj string) error {
	if !AllowedPredicate(pred) {
		return nil
	}
	tid := TripleID(subj, pred, obj)
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO triples(id, s, p, o, provenance) VALUES(?,?,?,?,'[]')`, tid, subj, pred, obj)
	return err
}

// NeedsRebuild also covers graphs populated before syntax evidence existed.
// Incremental updates alone cannot certify unchanged files.
func (s *Store) NeedsRebuild(ctx context.Context) (bool, error) {
	var needed bool
	err := s.db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM graph_features WHERE name='syntax-v1') OR NOT EXISTS(SELECT 1 FROM triples)").Scan(&needed)
	return needed, err
}
