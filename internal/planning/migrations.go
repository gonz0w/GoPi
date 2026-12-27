package planning

import (
	"context"
	"database/sql"
	"fmt"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{version: 1, name: "lifecycle authority", sql: `
CREATE TABLE projects (
    id TEXT PRIMARY KEY,
    singleton INTEGER NOT NULL DEFAULT 1 UNIQUE CHECK (singleton = 1),
    name TEXT NOT NULL CHECK (length(trim(name)) > 0),
    profile TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('interviewing','brief_review','project_research','backlog_review','ready','milestone_active','project_complete')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE questions (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    prompt TEXT NOT NULL CHECK (length(trim(prompt)) > 0),
    position INTEGER NOT NULL CHECK (position > 0),
    answer TEXT,
    answered_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(project_id, position)
);

CREATE TABLE briefs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    body TEXT NOT NULL CHECK (length(trim(body)) > 0),
    version INTEGER NOT NULL CHECK (version > 0),
    approved_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(project_id, version)
);

CREATE TABLE research_reports (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    milestone_id TEXT,
    scope TEXT NOT NULL CHECK (length(trim(scope)) > 0),
    summary TEXT NOT NULL CHECK (length(trim(summary)) > 0),
    sources_json TEXT NOT NULL,
    complete INTEGER NOT NULL CHECK (complete IN (0,1)),
    created_at TEXT NOT NULL
);

CREATE TABLE backlog_batches (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('draft','ready')),
    approved_run_id TEXT,
    approved_session_id TEXT,
    approved_agent_id TEXT,
    approved_human INTEGER,
    created_at TEXT NOT NULL,
    approved_at TEXT
);

CREATE TABLE backlog_items (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    batch_id TEXT REFERENCES backlog_batches(id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    notes TEXT NOT NULL DEFAULT '',
    area TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('draft','ready','committed','delivered','deferred','rejected')),
    position INTEGER NOT NULL CHECK (position > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX backlog_order_idx ON backlog_items(position, id);

CREATE TABLE milestone_proposals (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    description TEXT NOT NULL DEFAULT '',
    done_when TEXT NOT NULL CHECK (length(trim(done_when)) > 0),
    backlog_item_ids_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    confirmed_at TEXT,
    superseded_at TEXT,
    confirmed_run_id TEXT,
    confirmed_session_id TEXT,
    confirmed_agent_id TEXT,
    confirmed_human INTEGER CHECK (confirmed_human IN (0,1)),
    CHECK ((confirmed_at IS NULL AND confirmed_run_id IS NULL AND confirmed_session_id IS NULL AND confirmed_agent_id IS NULL AND confirmed_human IS NULL)
        OR (confirmed_at IS NOT NULL AND confirmed_run_id IS NOT NULL AND confirmed_session_id IS NOT NULL AND confirmed_agent_id IS NOT NULL AND confirmed_human = 1))
);
CREATE UNIQUE INDEX one_current_milestone_proposal ON milestone_proposals(project_id)
    WHERE confirmed_at IS NULL AND superseded_at IS NULL;

CREATE TABLE milestones (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    description TEXT NOT NULL DEFAULT '',
    done_when TEXT NOT NULL CHECK (length(trim(done_when)) > 0),
    status TEXT NOT NULL CHECK (status IN ('research_pending','researching','roadmap_review','ready','executing','verifying','uat_pending','done','blocked','cancelled')),
    position INTEGER NOT NULL CHECK (position > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE milestone_backlog_items (
    milestone_id TEXT NOT NULL REFERENCES milestones(id) ON DELETE RESTRICT,
    backlog_item_id TEXT NOT NULL UNIQUE REFERENCES backlog_items(id) ON DELETE RESTRICT,
    PRIMARY KEY(milestone_id, backlog_item_id)
);

CREATE TABLE active_milestone (
    slot INTEGER PRIMARY KEY CHECK (slot = 1),
    milestone_id TEXT UNIQUE REFERENCES milestones(id) ON DELETE RESTRICT
);
INSERT INTO active_milestone(slot, milestone_id) VALUES(1, NULL);

CREATE TABLE roadmap_versions (
    id TEXT PRIMARY KEY,
    milestone_id TEXT NOT NULL REFERENCES milestones(id) ON DELETE CASCADE,
    version INTEGER NOT NULL CHECK (version > 0),
    created_at TEXT NOT NULL,
    approved_at TEXT,
    UNIQUE(milestone_id, version)
);

CREATE TABLE phases (
    id TEXT PRIMARY KEY,
    milestone_id TEXT NOT NULL REFERENCES milestones(id) ON DELETE CASCADE,
    roadmap_id TEXT NOT NULL REFERENCES roadmap_versions(id) ON DELETE CASCADE,
    roadmap_version INTEGER NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('sketch','planning','ready','executing','verifying','complete','blocked')),
    position INTEGER NOT NULL CHECK (position > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(roadmap_id, position)
);
CREATE INDEX phases_order_idx ON phases(milestone_id, roadmap_version DESC, position, id);

CREATE TABLE tasks (
    id TEXT PRIMARY KEY,
    phase_id TEXT NOT NULL REFERENCES phases(id) ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('pending','claimed','implemented','verified','rework','blocked')),
    position INTEGER NOT NULL CHECK (position > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    verified_at TEXT,
    UNIQUE(phase_id, position)
);

CREATE TABLE task_dependencies (
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    depends_on_task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    PRIMARY KEY(task_id, depends_on_task_id),
    CHECK(task_id <> depends_on_task_id)
);

CREATE TABLE acceptance_criteria (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    description TEXT NOT NULL CHECK (length(trim(description)) > 0),
    position INTEGER NOT NULL CHECK (position > 0),
    UNIQUE(task_id, position)
);

CREATE TABLE attempts (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    claim_id TEXT NOT NULL UNIQUE,
    run_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE claims (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    attempt_id TEXT NOT NULL UNIQUE REFERENCES attempts(id) DEFERRABLE INITIALLY DEFERRED,
    run_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    claimed_at TEXT NOT NULL,
    settled_at TEXT
);
CREATE UNIQUE INDEX one_unsettled_claim_per_task ON claims(task_id) WHERE settled_at IS NULL;

CREATE TABLE attempt_settlements (
    attempt_id TEXT PRIMARY KEY REFERENCES attempts(id) ON DELETE RESTRICT,
    summary TEXT NOT NULL CHECK (length(trim(summary)) > 0),
    settled_at TEXT NOT NULL
);

CREATE TABLE evidence (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    attempt_id TEXT REFERENCES attempts(id) ON DELETE RESTRICT,
    acceptance_criterion_id TEXT REFERENCES acceptance_criteria(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL CHECK (length(trim(kind)) > 0),
    content TEXT NOT NULL CHECK (length(trim(content)) > 0),
    uri TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE verification_results (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    run_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    verdict TEXT NOT NULL CHECK (verdict IN ('pass','fail','blocked')),
    notes TEXT NOT NULL DEFAULT '',
    evidence_json TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE milestone_validations (
    id TEXT PRIMARY KEY,
    milestone_id TEXT NOT NULL REFERENCES milestones(id) ON DELETE RESTRICT,
    run_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    verdict TEXT NOT NULL CHECK (verdict IN ('pass','fail','blocked')),
    notes TEXT NOT NULL DEFAULT '',
    evidence_json TEXT NOT NULL,
    current INTEGER NOT NULL CHECK (current IN (0,1)),
    created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX current_milestone_validation ON milestone_validations(milestone_id) WHERE current = 1;

CREATE TABLE uat_results (
    id TEXT PRIMARY KEY,
    milestone_id TEXT NOT NULL REFERENCES milestones(id) ON DELETE RESTRICT,
    session_id TEXT NOT NULL,
    human_id TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('accepted','rejected','blocked')),
    notes TEXT NOT NULL CHECK (length(trim(notes)) > 0),
    created_at TEXT NOT NULL
);
CREATE INDEX uat_latest_idx ON uat_results(milestone_id, created_at DESC, id DESC);

CREATE TABLE transition_journal (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    from_status TEXT NOT NULL,
    to_status TEXT NOT NULL,
    reason TEXT NOT NULL,
    run_id TEXT,
    session_id TEXT,
    agent_id TEXT,
    human INTEGER,
    created_at TEXT NOT NULL
);

CREATE TABLE idempotency_receipts (
    operation TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    result_id TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY(operation, idempotency_key)
);

CREATE TRIGGER attempts_immutable_update BEFORE UPDATE ON attempts BEGIN
    SELECT RAISE(ABORT, 'attempts are immutable');
END;
CREATE TRIGGER attempts_immutable_delete BEFORE DELETE ON attempts BEGIN
    SELECT RAISE(ABORT, 'attempts are immutable');
END;
CREATE TRIGGER settlements_immutable_update BEFORE UPDATE ON attempt_settlements BEGIN
    SELECT RAISE(ABORT, 'attempt settlements are immutable');
END;
CREATE TRIGGER verification_immutable_update BEFORE UPDATE ON verification_results BEGIN
    SELECT RAISE(ABORT, 'verification results are immutable');
END;
CREATE TRIGGER uat_immutable_update BEFORE UPDATE ON uat_results BEGIN
    SELECT RAISE(ABORT, 'UAT results are immutable');
END;
CREATE TRIGGER journal_immutable_update BEFORE UPDATE ON transition_journal BEGIN
    SELECT RAISE(ABORT, 'transition journal is immutable');
END;
CREATE TRIGGER journal_immutable_delete BEFORE DELETE ON transition_journal BEGIN
    SELECT RAISE(ABORT, 'transition journal is immutable');
END;
	`},
	{version: 2, name: "agent milestone confirmation", sql: `
DROP INDEX one_current_milestone_proposal;
ALTER TABLE milestone_proposals RENAME TO milestone_proposals_v1;
CREATE TABLE milestone_proposals (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    description TEXT NOT NULL DEFAULT '',
    done_when TEXT NOT NULL CHECK (length(trim(done_when)) > 0),
    backlog_item_ids_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    confirmed_at TEXT,
    superseded_at TEXT,
    confirmed_run_id TEXT,
    confirmed_session_id TEXT,
    confirmed_agent_id TEXT,
    confirmed_human INTEGER CHECK (confirmed_human IN (0,1)),
    CHECK ((confirmed_at IS NULL AND confirmed_run_id IS NULL AND confirmed_session_id IS NULL AND confirmed_agent_id IS NULL AND confirmed_human IS NULL)
        OR (confirmed_at IS NOT NULL AND confirmed_run_id IS NOT NULL AND confirmed_session_id IS NOT NULL AND confirmed_agent_id IS NOT NULL AND confirmed_human IN (0,1)))
);
INSERT INTO milestone_proposals SELECT * FROM milestone_proposals_v1;
DROP TABLE milestone_proposals_v1;
CREATE UNIQUE INDEX one_current_milestone_proposal ON milestone_proposals(project_id)
    WHERE confirmed_at IS NULL AND superseded_at IS NULL;
`},
	{version: 3, name: "task named checks", sql: `
CREATE TABLE task_checks (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (length(trim(name)) > 0),
    command_json TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position > 0),
    UNIQUE(task_id, position)
);
`},
}

func (s *Service) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
        version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("planning: create migrations table: %w", err)
	}
	var current int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("planning: read schema version: %w", err)
	}
	if current > len(migrations) {
		return fmt.Errorf("planning: schema version %d is newer than supported %d", current, len(migrations))
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{})
		if err != nil {
			return fmt.Errorf("planning: begin migration %d: %w", m.version, err)
		}
		if _, err = tx.ExecContext(ctx, m.sql); err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)`, m.version, m.name, timestamp(s.now()))
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("planning: migration %d (%s): %w", m.version, m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("planning: commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
