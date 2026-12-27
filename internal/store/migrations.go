package store

import (
	"database/sql"
	"fmt"
	"time"
)

type sqliteMigration struct {
	version int
	name    string
	apply   func(*sql.Tx) error
}

var sqliteMigrations = []sqliteMigration{
	{version: 1, name: "legacy schema", apply: migrateLegacySchema},
	{version: 2, name: "session titles and pins", apply: migrateSessionTitlesAndPins},
	{version: 3, name: "event projection metadata", apply: migrateEventProjectionMetadata},
}

func (s *SQLite) migrate() error {
	if err := s.createMigrationsTable(); err != nil {
		return err
	}

	var current int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	latest := sqliteMigrations[len(sqliteMigrations)-1].version
	if current > latest {
		return fmt.Errorf("store: schema version %d is newer than supported %d", current, latest)
	}

	for _, migration := range sqliteMigrations {
		if migration.version <= current {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("store: begin migration %d: %w", migration.version, err)
		}
		if err = migration.apply(tx); err == nil {
			_, err = tx.Exec(`INSERT INTO schema_migrations(version, name, applied_at) VALUES(?, ?, ?)`,
				migration.version, migration.name, time.Now().UTC().Format(time.RFC3339Nano))
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %d (%s): %w", migration.version, migration.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: commit migration %d: %w", migration.version, err)
		}
	}
	return nil
}

func (s *SQLite) createMigrationsTable() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin migrations table setup: %w", err)
	}
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("store: create migrations table: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit migrations table setup: %w", err)
	}
	return nil
}

func migrateLegacySchema(tx *sql.Tx) error {
	if _, err := tx.Exec(`
CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	parent_session_id TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	agent TEXT,
	model TEXT,
	token_usage TEXT,
	metadata TEXT,
	history TEXT
);
CREATE TABLE IF NOT EXISTS messages (
	session_id TEXT NOT NULL,
	idx INTEGER NOT NULL,
	role TEXT NOT NULL,
	content TEXT,
	payload TEXT,
	PRIMARY KEY (session_id, idx)
);
CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY,
	session_id TEXT,
	parent_run_id TEXT,
	kind TEXT,
	name TEXT,
	status TEXT,
	graph_path TEXT,
	graph_hash TEXT,
	input_json TEXT,
	created_at TEXT,
	updated_at TEXT
);
CREATE TABLE IF NOT EXISTS events (
	id TEXT PRIMARY KEY,
	run_id TEXT,
	parent_run_id TEXT,
	session_id TEXT,
	conversation_session_id TEXT,
	sequence INTEGER,
	timestamp TEXT,
	event_type TEXT,
	source TEXT,
	payload_json TEXT
);
CREATE TABLE IF NOT EXISTS checkpoints (
	id TEXT PRIMARY KEY,
	run_id TEXT,
	node_id TEXT,
	sequence INTEGER,
	state_json TEXT,
	created_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_events_run ON events(run_id, sequence);
CREATE INDEX IF NOT EXISTS idx_checkpoints_run ON checkpoints(run_id, sequence);
CREATE INDEX IF NOT EXISTS idx_sessions_updated ON sessions(updated_at);
`); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "sessions", "history", "TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "sessions", "parent_session_id", "TEXT"); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_sessions_parent ON sessions(parent_session_id)`); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "events", "parent_run_id", "TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "events", "conversation_session_id", "TEXT"); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_events_conversation ON events(conversation_session_id, sequence)`); err != nil {
		return err
	}
	return addColumnIfMissing(tx, "runs", "graph_hash", "TEXT")
}

func migrateSessionTitlesAndPins(tx *sql.Tx) error {
	if err := addColumnIfMissing(tx, "sessions", "title", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "sessions", "pinned_at", "TEXT"); err != nil {
		return err
	}
	_, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_sessions_root_order
		ON sessions(pinned_at DESC, updated_at DESC, id ASC)
		WHERE parent_session_id IS NULL OR parent_session_id=''`)
	return err
}

func migrateEventProjectionMetadata(tx *sql.Tx) error {
	if err := addColumnIfMissing(tx, "events", "parent_run_id", "TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "events", "conversation_session_id", "TEXT"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "runs", "graph_hash", "TEXT"); err != nil {
		return err
	}
	_, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_events_conversation_time ON events(conversation_session_id, timestamp, sequence)`)
	return err
}

func addColumnIfMissing(tx *sql.Tx, table, column, definition string) error {
	rows, err := tx.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var (
			cid, notNull, primaryKey int
			name, columnType         string
			defaultValue             any
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = tx.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
}
