package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"forge/internal/checkrun"
)

func (s *Service) PlanNextPhase(ctx context.Context, in PhasePlan) (Phase, error) {
	if err := required("milestone_id", in.MilestoneID); err != nil {
		return Phase{}, err
	}
	if len(in.Tasks) == 0 {
		return Phase{}, &ValidationError{Field: "tasks", Message: "at least one task is required"}
	}
	if id, ok, err := existingReceipt(ctx, s.db, "plan_next_phase", in.IdempotencyKey); err != nil {
		return Phase{}, err
	} else if ok {
		return s.getPhase(ctx, id)
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Phase{}, err
	}
	defer tx.Rollback()
	m, err := milestoneTx(ctx, tx, in.MilestoneID)
	if err != nil {
		return Phase{}, err
	}
	if m.Status != MilestoneReady && m.Status != MilestoneExecuting {
		return Phase{}, transitionError("milestone", m.ID, string(m.Status), string(MilestoneReady))
	}
	var phaseID string
	query := `SELECT p.id FROM phases p JOIN roadmap_versions r ON r.id=p.roadmap_id WHERE p.milestone_id=? AND r.approved_at IS NOT NULL AND p.status<>'complete' ORDER BY p.position LIMIT 1`
	if err = tx.QueryRowContext(ctx, query, m.ID).Scan(&phaseID); err == sql.ErrNoRows {
		return Phase{}, fmt.Errorf("%w: no phase remains to plan", ErrConflict)
	}
	if err != nil {
		return Phase{}, err
	}
	if in.PhaseID != "" && in.PhaseID != phaseID {
		return Phase{}, fmt.Errorf("%w: only the next phase can be planned", ErrConflict)
	}
	p, err := phaseTx(ctx, tx, phaseID)
	if err != nil {
		return Phase{}, err
	}
	if p.Status != PhaseSketch {
		return Phase{}, transitionError("phase", p.ID, string(p.Status), string(PhasePlanning))
	}
	now := s.now()
	if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='planning',updated_at=? WHERE id=? AND status='sketch'`, timestamp(now), p.ID); err != nil {
		return Phase{}, err
	}
	if err = journal(ctx, tx, "phase", p.ID, string(PhaseSketch), string(PhasePlanning), "task planning started", nil, now); err != nil {
		return Phase{}, err
	}
	taskIDs := make([]string, len(in.Tasks))
	for i := range taskIDs {
		taskIDs[i] = newID("task")
	}
	for i, planned := range in.Tasks {
		if err = required("tasks.title", planned.Title); err != nil {
			return Phase{}, err
		}
		if len(planned.AcceptanceCriteria) == 0 {
			return Phase{}, &ValidationError{Field: "acceptance_criteria", Message: "each task requires at least one criterion"}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO tasks(id,phase_id,title,description,status,position,created_at,updated_at) VALUES(?,?,?,?,'pending',?,?,?)`, taskIDs[i], p.ID, strings.TrimSpace(planned.Title), planned.Description, i+1, timestamp(now), timestamp(now)); err != nil {
			return Phase{}, err
		}
		seen := map[int]bool{}
		for _, position := range planned.DependsOnPositions {
			if position < 1 || position > i || seen[position] {
				return Phase{}, &ValidationError{Field: "depends_on_positions", Message: "dependencies must uniquely reference an earlier task"}
			}
			seen[position] = true
			if _, err = tx.ExecContext(ctx, `INSERT INTO task_dependencies(task_id,depends_on_task_id) VALUES(?,?)`, taskIDs[i], taskIDs[position-1]); err != nil {
				return Phase{}, err
			}
		}
		for j, criterion := range planned.AcceptanceCriteria {
			if err = required("acceptance_criteria", criterion); err != nil {
				return Phase{}, err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO acceptance_criteria(id,task_id,description,position) VALUES(?,?,?,?)`, newID("criterion"), taskIDs[i], strings.TrimSpace(criterion), j+1); err != nil {
				return Phase{}, err
			}
		}
		for j, check := range planned.Checks {
			if err = required("checks.name", check.Name); err != nil {
				return Phase{}, err
			}
			if len(check.Command) == 0 {
				return Phase{}, &ValidationError{Field: "checks.command", Message: "must not be empty"}
			}
			if check.Coverage != nil {
				return Phase{}, &ValidationError{Field: "checks.coverage", Message: "only catalog checks support coverage"}
			}
			if len(check.Hosts) != 0 {
				return Phase{}, &ValidationError{Field: "checks.hosts", Message: "only catalog checks support hosts"}
			}
			raw, encErr := encodeJSON(check.Command)
			if encErr != nil {
				return Phase{}, encErr
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO task_checks(id,task_id,name,command_json,position) VALUES(?,?,?,?,?)`, newID("check"), taskIDs[i], strings.TrimSpace(check.Name), raw, j+1); err != nil {
				return Phase{}, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='ready',updated_at=? WHERE id=? AND status='planning'`, timestamp(now), p.ID); err != nil {
		return Phase{}, err
	}
	if err = journal(ctx, tx, "phase", p.ID, string(PhasePlanning), string(PhaseReady), "next phase task-planned", nil, now); err == nil {
		err = receipt(ctx, tx, "plan_next_phase", in.IdempotencyKey, p.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	p.Status, p.UpdatedAt = PhaseReady, now
	return p, err
}

func (s *Service) getPhase(ctx context.Context, id string) (Phase, error) {
	p, err := scanPhase(s.db.QueryRowContext(ctx, `SELECT id,milestone_id,roadmap_version,title,description,status,position,created_at,updated_at FROM phases WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return p, notFound("phase", id)
	}
	return p, err
}
func phaseTx(ctx context.Context, tx *sql.Tx, id string) (Phase, error) {
	p, err := scanPhase(tx.QueryRowContext(ctx, `SELECT id,milestone_id,roadmap_version,title,description,status,position,created_at,updated_at FROM phases WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return p, notFound("phase", id)
	}
	return p, err
}

func (s *Service) ClaimNextTask(ctx context.Context, actor Actor) (*ClaimedTask, error) {
	if err := validActor(actor, false); err != nil {
		return nil, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if existing, err := ownedClaimTx(ctx, tx, actor); err != nil {
		return nil, err
	} else if existing != nil {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return existing, nil
	}
	var taskID string
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM tasks t JOIN phases p ON p.id=t.phase_id JOIN active_milestone a ON a.milestone_id=p.milestone_id JOIN milestones m ON m.id=a.milestone_id WHERE p.status IN ('ready','executing','verifying') AND m.status IN ('ready','executing') AND t.status IN ('pending','rework') AND NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN tasks dep ON dep.id=d.depends_on_task_id WHERE d.task_id=t.id AND dep.status<>'verified') ORDER BY p.position,t.position,t.id LIMIT 1`).Scan(&taskID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	task, err := taskTx(ctx, tx, taskID)
	if err != nil {
		return nil, err
	}
	from := task.Status
	now := s.now()
	claim := Claim{ID: newID("claim"), TaskID: task.ID, AttemptID: newID("attempt"), Actor: actor, ClaimedAt: now}
	attempt := Attempt{ID: claim.AttemptID, TaskID: task.ID, ClaimID: claim.ID, Actor: actor, CreatedAt: now}
	if _, err = tx.ExecContext(ctx, `INSERT INTO attempts(id,task_id,claim_id,run_id,session_id,agent_id,created_at) VALUES(?,?,?,?,?,?,?)`, attempt.ID, task.ID, claim.ID, actor.RunID, actor.SessionID, actor.AgentID, timestamp(now)); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO claims(id,task_id,attempt_id,run_id,session_id,agent_id,claimed_at) VALUES(?,?,?,?,?,?,?)`, claim.ID, task.ID, attempt.ID, actor.RunID, actor.SessionID, actor.AgentID, timestamp(now)); err != nil {
		return nil, fmt.Errorf("%w: task was claimed concurrently", ErrConflict)
	}
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='claimed',updated_at=? WHERE id=? AND status=?`, timestamp(now), task.ID, from)
	if err != nil {
		return nil, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return nil, fmt.Errorf("%w: task changed while claiming", ErrConflict)
	}
	if err = journal(ctx, tx, "task", task.ID, string(from), string(TaskClaimed), "task claimed", &actor, now); err != nil {
		return nil, err
	}
	var phaseStatus PhaseStatus
	if err = tx.QueryRowContext(ctx, `SELECT status FROM phases WHERE id=?`, task.PhaseID).Scan(&phaseStatus); err != nil {
		return nil, err
	}
	if phaseStatus == PhaseReady {
		if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='executing',updated_at=? WHERE id=? AND status='ready'`, timestamp(now), task.PhaseID); err != nil {
			return nil, err
		}
		if err = journal(ctx, tx, "phase", task.PhaseID, string(PhaseReady), string(PhaseExecuting), "first task claimed", &actor, now); err != nil {
			return nil, err
		}
	}
	var milestoneID string
	if err = tx.QueryRowContext(ctx, `SELECT milestone_id FROM phases WHERE id=?`, task.PhaseID).Scan(&milestoneID); err != nil {
		return nil, err
	}
	var milestoneStatus MilestoneStatus
	if err = tx.QueryRowContext(ctx, `SELECT status FROM milestones WHERE id=?`, milestoneID).Scan(&milestoneStatus); err != nil {
		return nil, err
	}
	if milestoneStatus == MilestoneReady {
		if _, err = tx.ExecContext(ctx, `UPDATE milestones SET status='executing',updated_at=? WHERE id=? AND status='ready'`, timestamp(now), milestoneID); err != nil {
			return nil, err
		}
		if err = journal(ctx, tx, "milestone", milestoneID, string(MilestoneReady), string(MilestoneExecuting), "task execution started", &actor, now); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	task.Status, task.UpdatedAt = TaskClaimed, now
	return &ClaimedTask{Task: task, Claim: claim, Attempt: attempt}, nil
}

func (s *Service) ListOpenClaims(ctx context.Context) ([]Claim, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,task_id,attempt_id,run_id,session_id,agent_id,claimed_at FROM claims WHERE settled_at IS NULL ORDER BY claimed_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var claims []Claim
	for rows.Next() {
		var claim Claim
		var claimedAt string
		if err := rows.Scan(&claim.ID, &claim.TaskID, &claim.AttemptID, &claim.Actor.RunID, &claim.Actor.SessionID, &claim.Actor.AgentID, &claimedAt); err != nil {
			return nil, err
		}
		claim.ClaimedAt, err = parseTimestamp(claimedAt)
		if err != nil {
			return nil, err
		}
		claims = append(claims, claim)
	}
	return claims, rows.Err()
}

// ReleaseClaim closes an orphaned claim without representing its attempt as
// implemented. Only a human actor may return the task to its pre-claim state.
func (s *Service) ReleaseClaim(ctx context.Context, claimID string, actor Actor) error {
	if err := validActor(actor, true); err != nil {
		return err
	}
	if err := required("claim_id", claimID); err != nil {
		return err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var taskID string
	err = tx.QueryRowContext(ctx, `SELECT task_id FROM claims WHERE id=? AND settled_at IS NULL`, claimID).Scan(&taskID)
	if err == sql.ErrNoRows {
		return fmt.Errorf("%w: claim is missing or settled", ErrConflict)
	}
	if err != nil {
		return err
	}
	var restore TaskStatus
	err = tx.QueryRowContext(ctx, `SELECT from_status FROM transition_journal WHERE entity_type='task' AND entity_id=? AND to_status='claimed' ORDER BY id DESC LIMIT 1`, taskID).Scan(&restore)
	if err == sql.ErrNoRows {
		restore = TaskPending
	} else if err != nil {
		return err
	}
	if restore != TaskPending && restore != TaskRework {
		return fmt.Errorf("%w: task %q has invalid pre-claim status %q", ErrConflict, taskID, restore)
	}
	now := s.now()
	result, err := tx.ExecContext(ctx, `UPDATE claims SET settled_at=? WHERE id=? AND settled_at IS NULL`, timestamp(now), claimID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return fmt.Errorf("%w: claim changed while releasing", ErrConflict)
	}
	result, err = tx.ExecContext(ctx, `UPDATE tasks SET status=?,updated_at=? WHERE id=? AND status='claimed'`, restore, timestamp(now), taskID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return fmt.Errorf("%w: claimed task changed while releasing", ErrConflict)
	}
	if err = journal(ctx, tx, "task", taskID, string(TaskClaimed), string(restore), "orphaned claim released", &actor, now); err != nil {
		return err
	}
	return tx.Commit()
}

func ownedClaimTx(ctx context.Context, tx *sql.Tx, actor Actor) (*ClaimedTask, error) {
	var c Claim
	var claimed string
	err := tx.QueryRowContext(ctx, `SELECT id,task_id,attempt_id,claimed_at FROM claims WHERE run_id=? AND session_id=? AND agent_id=? AND settled_at IS NULL ORDER BY claimed_at,id LIMIT 1`, actor.RunID, actor.SessionID, actor.AgentID).Scan(&c.ID, &c.TaskID, &c.AttemptID, &claimed)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.Actor = actor
	c.ClaimedAt, err = parseTimestamp(claimed)
	if err != nil {
		return nil, err
	}
	task, err := taskTx(ctx, tx, c.TaskID)
	if err != nil {
		return nil, err
	}
	attempt := Attempt{ID: c.AttemptID, TaskID: c.TaskID, ClaimID: c.ID, Actor: actor, CreatedAt: c.ClaimedAt}
	return &ClaimedTask{Task: task, Claim: c, Attempt: attempt}, nil
}

// BeginLoop consumes the attempt before any model request. An interrupted
// effect cannot safely be repeated from the preceding graph checkpoint.
func (s *Service) BeginLoop(ctx context.Context, actor Actor, attemptID string) (*ClaimedTask, error) {
	if err := validActor(actor, false); err != nil {
		return nil, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	claim, err := ownedClaimTx(ctx, tx, actor)
	if err != nil {
		return nil, err
	}
	if claim == nil || claim.Attempt.ID != attemptID {
		return nil, fmt.Errorf("%w: attempt is not owned", ErrConflict)
	}
	if err := receipt(ctx, tx, "begin_loop", attemptID, attemptID, s.now()); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return claim, nil
}

// Check the persisted task and trusted catalog in the settlement transaction.
// Never run commands here or infer a pass from the caller's evidence text.
func (s *Service) validateSettlement(ctx context.Context, tx *sql.Tx, attempt Attempt, evidence []Evidence) error {
	task := Task{ID: attempt.TaskID}
	if err := loadTaskChecks(ctx, tx, &task); err != nil {
		return err
	}
	checks, err := checkrun.Required(s.produce, task.Checks, task.ID)
	if err != nil {
		return err
	}
	_, started, err := existingReceipt(ctx, tx, "begin_loop", attempt.ID)
	if err != nil {
		return err
	}
	// A manual attempt with no named checks retains its existing evidence path.
	// A reserved loop cannot switch to that path after interruption.
	invalid := &ValidationError{Field: "evidence", Message: "required checks must pass in the current attempt loop"}
	if started != (len(checks) > 0) {
		return invalid
	}
	pending := make(map[string]PlannedCheck, len(checks))
	for _, check := range checks {
		pending[check.Name] = check
	}
	for _, ev := range evidence {
		if ev.AttemptID != "" && ev.AttemptID != attempt.ID {
			return invalid
		}
		// Match the kind that insertAttemptEvidence will persist.
		if strings.TrimSpace(ev.Kind) != "check" {
			continue
		}
		if ev.Pass == nil {
			return invalid
		}
		name := ev.Pass.Name()
		check, ok := pending[name]
		if !ok || !ev.Pass.Matches(attempt.ID, check, ev.Content, ev.URI) {
			return invalid
		}
		delete(pending, name)
	}
	if len(pending) != 0 {
		return invalid
	}
	return nil
}

func (s *Service) SettleAttempt(ctx context.Context, actor Actor, in AttemptSettlement) (Attempt, error) {
	if err := validActor(actor, false); err != nil {
		return Attempt{}, err
	}
	if err := required("attempt_id", in.AttemptID); err != nil {
		return Attempt{}, err
	}
	if err := required("summary", in.Summary); err != nil {
		return Attempt{}, err
	}
	if len(in.Evidence) == 0 {
		return Attempt{}, &ValidationError{Field: "evidence", Message: "at least one evidence record is required"}
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Attempt{}, err
	}
	defer tx.Rollback()
	var attempt Attempt
	var created string
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.task_id,a.claim_id,a.run_id,a.session_id,a.agent_id,a.created_at FROM attempts a JOIN claims c ON c.id=a.claim_id WHERE a.id=? AND c.settled_at IS NULL`, in.AttemptID).Scan(&attempt.ID, &attempt.TaskID, &attempt.ClaimID, &attempt.Actor.RunID, &attempt.Actor.SessionID, &attempt.Actor.AgentID, &created)
	if err == sql.ErrNoRows {
		return Attempt{}, fmt.Errorf("%w: attempt is missing or settled", ErrConflict)
	}
	if err != nil {
		return Attempt{}, err
	}
	if attempt.Actor.RunID != actor.RunID || attempt.Actor.SessionID != actor.SessionID || attempt.Actor.AgentID != actor.AgentID {
		return Attempt{}, fmt.Errorf("%w: settlement actor does not own claim", ErrConflict)
	}
	attempt.CreatedAt, err = parseTimestamp(created)
	if err != nil {
		return Attempt{}, err
	}
	if err = s.validateSettlement(ctx, tx, attempt, in.Evidence); err != nil {
		return Attempt{}, err
	}
	now := s.now()
	for _, evidence := range in.Evidence {
		if err = insertAttemptEvidence(ctx, tx, attempt, evidence, now); err != nil {
			return Attempt{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO attempt_settlements(attempt_id,summary,settled_at) VALUES(?,?,?)`, attempt.ID, strings.TrimSpace(in.Summary), timestamp(now)); err != nil {
		return Attempt{}, fmt.Errorf("%w: attempt already settled", ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE claims SET settled_at=? WHERE id=? AND settled_at IS NULL`, timestamp(now), attempt.ClaimID); err != nil {
		return Attempt{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='implemented',updated_at=? WHERE id=? AND status='claimed'`, timestamp(now), attempt.TaskID)
	if err != nil {
		return Attempt{}, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return Attempt{}, fmt.Errorf("%w: claimed task changed before settlement", ErrConflict)
	}
	if err = journal(ctx, tx, "task", attempt.TaskID, string(TaskClaimed), string(TaskImplemented), "attempt settled with evidence", &actor, now); err == nil {
		err = receipt(ctx, tx, "settle_attempt", in.IdempotencyKey, attempt.ID, now)
	}
	if err == nil {
		var phaseID string
		var unfinished int
		if err = tx.QueryRowContext(ctx, `SELECT phase_id FROM tasks WHERE id=?`, attempt.TaskID).Scan(&phaseID); err == nil {
			err = tx.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE phase_id=? AND status NOT IN ('implemented','verified')`, phaseID).Scan(&unfinished)
		}
		if err == nil && unfinished == 0 {
			var phaseStatus PhaseStatus
			if err = tx.QueryRowContext(ctx, `SELECT status FROM phases WHERE id=?`, phaseID).Scan(&phaseStatus); err == nil && phaseStatus != PhaseVerifying {
				_, err = tx.ExecContext(ctx, `UPDATE phases SET status='verifying',updated_at=? WHERE id=?`, timestamp(now), phaseID)
				if err == nil {
					err = journal(ctx, tx, "phase", phaseID, string(phaseStatus), string(PhaseVerifying), "all task attempts settled", &actor, now)
				}
			}
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	attempt.Settlement = &AttemptSettlementRecord{Summary: strings.TrimSpace(in.Summary), SettledAt: now}
	return attempt, err
}

func (s *Service) BlockAttempt(ctx context.Context, actor Actor, in AttemptBlock) (Attempt, error) {
	if err := validActor(actor, false); err != nil {
		return Attempt{}, err
	}
	if err := required("attempt_id", in.AttemptID); err != nil {
		return Attempt{}, err
	}
	if err := required("summary", in.Summary); err != nil {
		return Attempt{}, err
	}
	if len(in.Evidence) == 0 {
		return Attempt{}, &ValidationError{Field: "evidence", Message: "at least one evidence record is required"}
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Attempt{}, err
	}
	defer tx.Rollback()
	var attempt Attempt
	var created string
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.task_id,a.claim_id,a.run_id,a.session_id,a.agent_id,a.created_at FROM attempts a JOIN claims c ON c.id=a.claim_id WHERE a.id=? AND c.settled_at IS NULL`, in.AttemptID).Scan(&attempt.ID, &attempt.TaskID, &attempt.ClaimID, &attempt.Actor.RunID, &attempt.Actor.SessionID, &attempt.Actor.AgentID, &created)
	if err == sql.ErrNoRows {
		return Attempt{}, fmt.Errorf("%w: attempt is missing or settled", ErrConflict)
	}
	if err != nil {
		return Attempt{}, err
	}
	if attempt.Actor.RunID != actor.RunID || attempt.Actor.SessionID != actor.SessionID || attempt.Actor.AgentID != actor.AgentID {
		return Attempt{}, fmt.Errorf("%w: settlement actor does not own claim", ErrConflict)
	}
	attempt.CreatedAt, err = parseTimestamp(created)
	if err != nil {
		return Attempt{}, err
	}
	now := s.now()
	for _, evidence := range in.Evidence {
		if err = insertAttemptEvidence(ctx, tx, attempt, evidence, now); err != nil {
			return Attempt{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO attempt_settlements(attempt_id,summary,settled_at) VALUES(?,?,?)`, attempt.ID, strings.TrimSpace(in.Summary), timestamp(now)); err != nil {
		return Attempt{}, fmt.Errorf("%w: attempt already settled", ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE claims SET settled_at=? WHERE id=? AND settled_at IS NULL`, timestamp(now), attempt.ClaimID); err != nil {
		return Attempt{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status='blocked',updated_at=? WHERE id=? AND status='claimed'`, timestamp(now), attempt.TaskID)
	if err != nil {
		return Attempt{}, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return Attempt{}, fmt.Errorf("%w: claimed task changed before block", ErrConflict)
	}
	if err = journal(ctx, tx, "task", attempt.TaskID, string(TaskClaimed), string(TaskBlocked), strings.TrimSpace(in.Summary), &actor, now); err != nil {
		return Attempt{}, err
	}
	var phaseID string
	if err = tx.QueryRowContext(ctx, `SELECT phase_id FROM tasks WHERE id=?`, attempt.TaskID).Scan(&phaseID); err != nil {
		return Attempt{}, err
	}
	if err = blockPhaseAndMilestone(ctx, tx, phaseID, actor, now, strings.TrimSpace(in.Summary)); err != nil {
		return Attempt{}, err
	}
	if err = receipt(ctx, tx, "block_attempt", in.IdempotencyKey, attempt.ID, now); err != nil {
		return Attempt{}, err
	}
	if err = tx.Commit(); err != nil {
		return Attempt{}, err
	}
	attempt.Settlement = &AttemptSettlementRecord{Summary: strings.TrimSpace(in.Summary), SettledAt: now}
	return attempt, nil
}

func blockPhaseAndMilestone(ctx context.Context, tx *sql.Tx, phaseID string, actor Actor, now time.Time, reason string) error {
	p, err := phaseTx(ctx, tx, phaseID)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='blocked',updated_at=? WHERE id=?`, timestamp(now), p.ID); err != nil {
		return err
	}
	if p.Status != PhaseBlocked {
		if err = journal(ctx, tx, "phase", p.ID, string(p.Status), string(PhaseBlocked), reason, &actor, now); err != nil {
			return err
		}
	}
	var milestoneStatus MilestoneStatus
	if err = tx.QueryRowContext(ctx, `SELECT status FROM milestones WHERE id=?`, p.MilestoneID).Scan(&milestoneStatus); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE milestones SET status='blocked',updated_at=? WHERE id=?`, timestamp(now), p.MilestoneID); err != nil {
		return err
	}
	if milestoneStatus != MilestoneBlocked {
		return journal(ctx, tx, "milestone", p.MilestoneID, string(milestoneStatus), string(MilestoneBlocked), reason, &actor, now)
	}
	return nil
}

func insertAttemptEvidence(ctx context.Context, tx *sql.Tx, attempt Attempt, e Evidence, now time.Time) error {
	if err := required("evidence.kind", e.Kind); err != nil {
		return err
	}
	if err := required("evidence.content", e.Content); err != nil {
		return err
	}
	if e.TaskID != "" && e.TaskID != attempt.TaskID {
		return &ValidationError{Field: "evidence.task_id", Message: "does not match attempt task"}
	}
	if e.AcceptanceCriterionID != "" {
		var taskID string
		err := tx.QueryRowContext(ctx, `SELECT task_id FROM acceptance_criteria WHERE id=?`, e.AcceptanceCriterionID).Scan(&taskID)
		if err == sql.ErrNoRows {
			return notFound("acceptance criterion", e.AcceptanceCriterionID)
		}
		if err != nil {
			return err
		}
		if taskID != attempt.TaskID {
			return &ValidationError{Field: "evidence.acceptance_criterion_id", Message: "belongs to a different task"}
		}
	}
	var criterion any
	if e.AcceptanceCriterionID != "" {
		criterion = e.AcceptanceCriterionID
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO evidence(id,task_id,attempt_id,acceptance_criterion_id,kind,content,uri,created_at) VALUES(?,?,?,?,?,?,?,?)`, newID("evidence"), attempt.TaskID, attempt.ID, criterion, strings.TrimSpace(e.Kind), strings.TrimSpace(e.Content), e.URI, timestamp(now))
	return err
}

func (s *Service) RecordVerification(ctx context.Context, actor Actor, in VerificationInput) (VerificationResult, error) {
	if err := validActor(actor, false); err != nil {
		return VerificationResult{}, err
	}
	if err := required("task_id", in.TaskID); err != nil {
		return VerificationResult{}, err
	}
	if !validVerdict(in.Verdict) {
		return VerificationResult{}, &ValidationError{Field: "verdict", Message: "must be pass, fail, or blocked"}
	}
	if in.Verdict == VerdictPass && len(in.Evidence) == 0 {
		return VerificationResult{}, &ValidationError{Field: "evidence", Message: "passing verification requires evidence"}
	}
	raw, err := encodeJSON(in.Evidence)
	if err != nil {
		return VerificationResult{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return VerificationResult{}, err
	}
	defer tx.Rollback()
	task, err := taskTx(ctx, tx, in.TaskID)
	if err != nil {
		return VerificationResult{}, err
	}
	if task.Status != TaskImplemented {
		return VerificationResult{}, transitionError("task", task.ID, string(task.Status), string(TaskVerified))
	}
	now := s.now()
	result := VerificationResult{ID: newID("verification"), TaskID: task.ID, Actor: actor, Verdict: in.Verdict, Notes: in.Notes, Evidence: in.Evidence, CreatedAt: now}
	if _, err = tx.ExecContext(ctx, `INSERT INTO verification_results(id,task_id,run_id,session_id,agent_id,verdict,notes,evidence_json,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, result.ID, task.ID, actor.RunID, actor.SessionID, actor.AgentID, in.Verdict, in.Notes, raw, timestamp(now)); err != nil {
		return VerificationResult{}, err
	}
	to := TaskVerified
	if in.Verdict == VerdictFail {
		to = TaskRework
	} else if in.Verdict == VerdictBlocked {
		to = TaskBlocked
	}
	var verified any
	if to == TaskVerified {
		verified = timestamp(now)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE tasks SET status=?,updated_at=?,verified_at=? WHERE id=? AND status='implemented'`, to, timestamp(now), verified, task.ID); err != nil {
		return VerificationResult{}, err
	}
	if err = journal(ctx, tx, "task", task.ID, string(TaskImplemented), string(to), "verification "+string(in.Verdict), &actor, now); err != nil {
		return VerificationResult{}, err
	}
	if err = advanceAfterVerification(ctx, tx, task.PhaseID, in.Verdict, actor, now); err == nil {
		err = receipt(ctx, tx, "record_verification", in.IdempotencyKey, result.ID, now)
	}
	if err == nil {
		err = tx.Commit()
	}
	return result, err
}

func advanceAfterVerification(ctx context.Context, tx *sql.Tx, phaseID string, verdict Verdict, actor Actor, now time.Time) error {
	p, err := phaseTx(ctx, tx, phaseID)
	if err != nil {
		return err
	}
	if verdict == VerdictBlocked {
		if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='blocked',updated_at=? WHERE id=?`, timestamp(now), p.ID); err != nil {
			return err
		}
		if p.Status != PhaseBlocked {
			if err = journal(ctx, tx, "phase", p.ID, string(p.Status), string(PhaseBlocked), "task verification blocked", &actor, now); err != nil {
				return err
			}
		}
		var milestoneStatus MilestoneStatus
		if err = tx.QueryRowContext(ctx, `SELECT status FROM milestones WHERE id=?`, p.MilestoneID).Scan(&milestoneStatus); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE milestones SET status='blocked',updated_at=? WHERE id=?`, timestamp(now), p.MilestoneID); err != nil {
			return err
		}
		if milestoneStatus != MilestoneBlocked {
			return journal(ctx, tx, "milestone", p.MilestoneID, string(milestoneStatus), string(MilestoneBlocked), "phase blocked", &actor, now)
		}
		return nil
	}
	if verdict == VerdictFail {
		if p.Status != PhaseExecuting {
			if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='executing',updated_at=? WHERE id=?`, timestamp(now), p.ID); err != nil {
				return err
			}
			return journal(ctx, tx, "phase", p.ID, string(p.Status), string(PhaseExecuting), "verification requires rework", &actor, now)
		}
		return nil
	}
	var remaining int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE phase_id=? AND status<>'verified'`, p.ID).Scan(&remaining); err != nil {
		return err
	}
	if remaining > 0 {
		var implemented int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE phase_id=? AND status='implemented'`, p.ID).Scan(&implemented); err != nil {
			return err
		}
		if implemented > 0 && p.Status != PhaseVerifying {
			if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='verifying',updated_at=? WHERE id=?`, timestamp(now), p.ID); err != nil {
				return err
			}
			return journal(ctx, tx, "phase", p.ID, string(p.Status), string(PhaseVerifying), "implementation awaiting verification", &actor, now)
		}
		return nil
	}
	if _, err = tx.ExecContext(ctx, `UPDATE phases SET status='complete',updated_at=? WHERE id=?`, timestamp(now), p.ID); err != nil {
		return err
	}
	if err = journal(ctx, tx, "phase", p.ID, string(p.Status), string(PhaseComplete), "all tasks verified", &actor, now); err != nil {
		return err
	}
	var next int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM phases WHERE milestone_id=? AND roadmap_version=? AND position>?`, p.MilestoneID, p.RoadmapVersion, p.Position).Scan(&next); err != nil {
		return err
	}
	var current MilestoneStatus
	if err = tx.QueryRowContext(ctx, `SELECT status FROM milestones WHERE id=?`, p.MilestoneID).Scan(&current); err != nil {
		return err
	}
	if next > 0 {
		return nil
	}
	to := MilestoneVerifying
	if current != to {
		if _, err = tx.ExecContext(ctx, `UPDATE milestones SET status=?,updated_at=? WHERE id=?`, to, timestamp(now), p.MilestoneID); err != nil {
			return err
		}
		return journal(ctx, tx, "milestone", p.MilestoneID, string(current), string(to), "phase completed", &actor, now)
	}
	return nil
}

func taskTx(ctx context.Context, tx *sql.Tx, id string) (Task, error) {
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT id,phase_id,title,description,status,position,created_at,updated_at,verified_at FROM tasks WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return task, notFound("task", id)
	}
	if err == nil {
		err = loadTaskDetails(ctx, tx, &task)
	}
	return task, err
}
func scanTask(row rowScanner) (Task, error) {
	var t Task
	var created, updated string
	var verified sql.NullString
	if err := row.Scan(&t.ID, &t.PhaseID, &t.Title, &t.Description, &t.Status, &t.Position, &created, &updated, &verified); err != nil {
		return t, err
	}
	var err error
	t.CreatedAt, err = parseTimestamp(created)
	if err == nil {
		t.UpdatedAt, err = parseTimestamp(updated)
	}
	if err == nil && verified.Valid {
		v, e := parseTimestamp(verified.String)
		t.CompletedAt = &v
		err = e
	}
	return t, err
}

func (s *Service) ListTasks(ctx context.Context, phaseID string) ([]Task, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id,phase_id,title,description,status,position,created_at,updated_at,verified_at FROM tasks WHERE phase_id=? ORDER BY position,id`, phaseID)
	if err != nil {
		return nil, err
	}
	out := []Task{}
	for rows.Next() {
		task, e := scanTask(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		out = append(out, task)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		if err = loadTaskDetails(ctx, tx, &out[i]); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func loadTaskChecks(ctx context.Context, tx *sql.Tx, t *Task) error {
	rows, err := tx.QueryContext(ctx, `SELECT name,command_json FROM task_checks WHERE task_id=? ORDER BY position,id`, t.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var check PlannedCheck
		var commandJSON string
		if err = rows.Scan(&check.Name, &commandJSON); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(commandJSON), &check.Command); err != nil {
			rows.Close()
			return fmt.Errorf("planning: decode task check command: %w", err)
		}
		t.Checks = append(t.Checks, check)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return rows.Close()
}

func loadTaskDetails(ctx context.Context, tx *sql.Tx, t *Task) error {
	rows, err := tx.QueryContext(ctx, `SELECT depends_on_task_id FROM task_dependencies WHERE task_id=? ORDER BY depends_on_task_id`, t.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		t.DependsOn = append(t.DependsOn, id)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,task_id,description,position FROM acceptance_criteria WHERE task_id=? ORDER BY position,id`, t.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c AcceptanceCriterion
		if err = rows.Scan(&c.ID, &c.TaskID, &c.Description, &c.Position); err != nil {
			rows.Close()
			return err
		}
		t.AcceptanceCriteria = append(t.AcceptanceCriteria, c)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = loadTaskChecks(ctx, tx, t); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,task_id,COALESCE(attempt_id,''),COALESCE(acceptance_criterion_id,''),kind,content,uri,created_at FROM evidence WHERE task_id=? ORDER BY created_at,id`, t.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e Evidence
		var created string
		if err = rows.Scan(&e.ID, &e.TaskID, &e.AttemptID, &e.AcceptanceCriterionID, &e.Kind, &e.Content, &e.URI, &created); err != nil {
			return err
		}
		e.CreatedAt, err = parseTimestamp(created)
		if err != nil {
			return err
		}
		t.Evidence = append(t.Evidence, e)
	}
	return rows.Err()
}

func (s *Service) NextReadyTask(ctx context.Context, milestoneID string) (*Task, error) {
	query := `SELECT t.id FROM tasks t JOIN phases p ON p.id=t.phase_id JOIN active_milestone a ON a.milestone_id=p.milestone_id WHERE t.status IN ('pending','rework') AND p.status IN ('ready','executing') AND NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN tasks dep ON dep.id=d.depends_on_task_id WHERE d.task_id=t.id AND dep.status<>'verified')`
	args := []any{}
	if milestoneID != "" {
		query += ` AND p.milestone_id=?`
		args = append(args, milestoneID)
	}
	query += ` ORDER BY p.position,t.position,t.id LIMIT 1`
	var id string
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	task, e := taskTx(ctx, tx, id)
	if e == nil {
		e = tx.Commit()
	}
	return &task, e
}

// ContextTasks returns small, current task descriptions without commands or evidence.
func (s *Service) ContextTasks(ctx context.Context, query, id string) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,title,status,updated_at,substr(description,1,4097) FROM tasks WHERE (?='' OR id=?) AND instr(lower(title),lower(?))>0 ORDER BY updated_at DESC,id LIMIT 8`, id, id, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		var task Task
		var updated string
		if err := rows.Scan(&task.ID, &task.Title, &task.Status, &updated, &task.Description); err != nil {
			return nil, err
		}
		task.UpdatedAt, err = parseTimestamp(updated)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
