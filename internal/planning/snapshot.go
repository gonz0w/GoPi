package planning

import (
	"context"
	"database/sql"
	"fmt"
)

// GraphProjectRef is a project identity without lifecycle blobs.
type GraphProjectRef struct {
	ID   string
	Name string
}

// GraphBriefRef is a brief identity. Title is not the brief body.
type GraphBriefRef struct {
	ID    string
	Title string
}

// GraphReportRef is a research-report identity without the summary body.
type GraphReportRef struct {
	ID    string
	Title string
}

// GraphMilestoneRef is a milestone identity.
type GraphMilestoneRef struct {
	ID        string
	Title     string
	ProjectID string
}

// GraphPhaseRef is a phase identity.
type GraphPhaseRef struct {
	ID          string
	Title       string
	MilestoneID string
}

// GraphTaskRef is a task identity plus dependency ids.
type GraphTaskRef struct {
	ID        string
	Title     string
	Status    string
	PhaseID   string
	DependsOn []string
}

// GraphCriterionRef is an acceptance-criterion identity. Label is the description.
type GraphCriterionRef struct {
	ID     string
	TaskID string
	Label  string
}

// GraphClaimRef is a claim identity, including settled claims.
type GraphClaimRef struct {
	ID        string
	TaskID    string
	AttemptID string
	Settled   bool
}

// GraphAttemptRef is an attempt identity.
type GraphAttemptRef struct {
	ID      string
	ClaimID string
	TaskID  string
}

// GraphEvidenceRef is evidence identity plus URI. It has no Content field.
type GraphEvidenceRef struct {
	ID          string
	TaskID      string
	AttemptID   string
	CriterionID string
	Kind        string
	URI         string
}

// GraphVerificationRef is a verification-result identity.
type GraphVerificationRef struct {
	ID     string
	TaskID string
}

// GraphJournalRef is a transition-journal row used as a decision ref.
type GraphJournalRef struct {
	EntityType string
	EntityID   string
	ToStatus   string
	Reason     string
}

// GraphSnapshot is a read-only projection of lifecycle ids, labels, and evidence URIs.
type GraphSnapshot struct {
	Project       GraphProjectRef
	Briefs        []GraphBriefRef
	Reports       []GraphReportRef
	Milestones    []GraphMilestoneRef
	Phases        []GraphPhaseRef
	Tasks         []GraphTaskRef
	Criteria      []GraphCriterionRef
	Claims        []GraphClaimRef
	Attempts      []GraphAttemptRef
	Evidence      []GraphEvidenceRef
	Verifications []GraphVerificationRef
	Journal       []GraphJournalRef
}

// GraphSnapshot returns a read-only projection of workflow.db for the project graph.
// It is not part of planning.API and never writes claims, evidence, or next-action.
func (s *Service) GraphSnapshot(ctx context.Context) (GraphSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return GraphSnapshot{}, fmt.Errorf("planning: graph snapshot: %w", err)
	}
	defer tx.Rollback()

	var snap GraphSnapshot
	scanners := []func(context.Context, *sql.Tx, *GraphSnapshot) error{
		scanGraphProject,
		scanGraphBriefs,
		scanGraphReports,
		scanGraphMilestones,
		scanGraphPhases,
		scanGraphTasks,
		scanGraphCriteria,
		scanGraphAttempts,
		scanGraphClaims,
		scanGraphEvidence,
		scanGraphVerifications,
		scanGraphJournal,
	}
	for _, scan := range scanners {
		if err = scan(ctx, tx, &snap); err != nil {
			return GraphSnapshot{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return GraphSnapshot{}, fmt.Errorf("planning: graph snapshot: %w", err)
	}
	return snap, nil
}

func scanGraphProject(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	err := tx.QueryRowContext(ctx, `SELECT id, name FROM projects WHERE singleton=1`).Scan(&snap.Project.ID, &snap.Project.Name)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("planning: graph snapshot project: %w", err)
	}
	return nil
}

func scanGraphBriefs(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM briefs ORDER BY version, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot briefs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphBriefRef
		if err = rows.Scan(&ref.ID); err != nil {
			return err
		}
		snap.Briefs = append(snap.Briefs, ref)
	}
	return rows.Err()
}

func scanGraphReports(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, scope FROM research_reports ORDER BY created_at, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot reports: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphReportRef
		if err = rows.Scan(&ref.ID, &ref.Title); err != nil {
			return err
		}
		snap.Reports = append(snap.Reports, ref)
	}
	return rows.Err()
}

func scanGraphMilestones(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, project_id FROM milestones ORDER BY position, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot milestones: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphMilestoneRef
		if err = rows.Scan(&ref.ID, &ref.Title, &ref.ProjectID); err != nil {
			return err
		}
		snap.Milestones = append(snap.Milestones, ref)
	}
	return rows.Err()
}

func scanGraphPhases(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, milestone_id FROM phases ORDER BY position, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot phases: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphPhaseRef
		if err = rows.Scan(&ref.ID, &ref.Title, &ref.MilestoneID); err != nil {
			return err
		}
		snap.Phases = append(snap.Phases, ref)
	}
	return rows.Err()
}

func scanGraphTasks(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, status, phase_id FROM tasks ORDER BY position, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot tasks: %w", err)
	}
	byID := map[string]int{}
	for rows.Next() {
		var ref GraphTaskRef
		if err = rows.Scan(&ref.ID, &ref.Title, &ref.Status, &ref.PhaseID); err != nil {
			rows.Close()
			return err
		}
		byID[ref.ID] = len(snap.Tasks)
		snap.Tasks = append(snap.Tasks, ref)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	depRows, err := tx.QueryContext(ctx, `SELECT task_id, depends_on_task_id FROM task_dependencies ORDER BY task_id, depends_on_task_id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot task dependencies: %w", err)
	}
	defer depRows.Close()
	for depRows.Next() {
		var taskID, depID string
		if err = depRows.Scan(&taskID, &depID); err != nil {
			return err
		}
		i, ok := byID[taskID]
		if !ok {
			continue
		}
		snap.Tasks[i].DependsOn = append(snap.Tasks[i].DependsOn, depID)
	}
	return depRows.Err()
}

func scanGraphCriteria(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, task_id, description FROM acceptance_criteria ORDER BY position, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot criteria: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphCriterionRef
		if err = rows.Scan(&ref.ID, &ref.TaskID, &ref.Label); err != nil {
			return err
		}
		snap.Criteria = append(snap.Criteria, ref)
	}
	return rows.Err()
}

func scanGraphAttempts(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, claim_id, task_id FROM attempts ORDER BY created_at, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot attempts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphAttemptRef
		if err = rows.Scan(&ref.ID, &ref.ClaimID, &ref.TaskID); err != nil {
			return err
		}
		snap.Attempts = append(snap.Attempts, ref)
	}
	return rows.Err()
}

func scanGraphClaims(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, task_id, attempt_id, settled_at FROM claims ORDER BY claimed_at, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot claims: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphClaimRef
		var settledAt sql.NullString
		if err = rows.Scan(&ref.ID, &ref.TaskID, &ref.AttemptID, &settledAt); err != nil {
			return err
		}
		ref.Settled = settledAt.Valid
		snap.Claims = append(snap.Claims, ref)
	}
	return rows.Err()
}

func scanGraphEvidence(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, task_id, COALESCE(attempt_id,''), COALESCE(acceptance_criterion_id,''), kind, COALESCE(uri,'') FROM evidence ORDER BY created_at, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot evidence: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphEvidenceRef
		if err = rows.Scan(&ref.ID, &ref.TaskID, &ref.AttemptID, &ref.CriterionID, &ref.Kind, &ref.URI); err != nil {
			return err
		}
		snap.Evidence = append(snap.Evidence, ref)
	}
	return rows.Err()
}

func scanGraphVerifications(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, task_id FROM verification_results ORDER BY created_at, id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot verifications: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphVerificationRef
		if err = rows.Scan(&ref.ID, &ref.TaskID); err != nil {
			return err
		}
		snap.Verifications = append(snap.Verifications, ref)
	}
	return rows.Err()
}

func scanGraphJournal(ctx context.Context, tx *sql.Tx, snap *GraphSnapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT entity_type, entity_id, to_status, reason FROM transition_journal ORDER BY id`)
	if err != nil {
		return fmt.Errorf("planning: graph snapshot journal: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref GraphJournalRef
		if err = rows.Scan(&ref.EntityType, &ref.EntityID, &ref.ToStatus, &ref.Reason); err != nil {
			return err
		}
		snap.Journal = append(snap.Journal, ref)
	}
	return rows.Err()
}
