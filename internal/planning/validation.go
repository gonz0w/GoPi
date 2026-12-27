package planning

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (s *Service) RecordMilestoneValidation(ctx context.Context, actor Actor, in MilestoneValidationInput) (MilestoneValidation, error) {
	if err := validActor(actor, false); err != nil {
		return MilestoneValidation{}, err
	}
	if err := required("milestone_id", in.MilestoneID); err != nil {
		return MilestoneValidation{}, err
	}
	if !validVerdict(in.Verdict) {
		return MilestoneValidation{}, &ValidationError{Field: "verdict", Message: "must be pass, fail, or blocked"}
	}
	if in.Verdict == VerdictPass && len(in.Evidence) == 0 {
		return MilestoneValidation{}, &ValidationError{Field: "evidence", Message: "passing validation requires evidence"}
	}
	if id, ok, err := existingReceipt(ctx, s.db, "record_milestone_validation", in.IdempotencyKey); err != nil {
		return MilestoneValidation{}, err
	} else if ok {
		return s.getValidation(ctx, id)
	}
	raw, err := encodeJSON(in.Evidence)
	if err != nil {
		return MilestoneValidation{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return MilestoneValidation{}, err
	}
	defer tx.Rollback()
	m, err := milestoneTx(ctx, tx, in.MilestoneID)
	if err != nil {
		return MilestoneValidation{}, err
	}
	if m.Status != MilestoneVerifying && m.Status != MilestoneBlocked && m.Status != MilestoneUATPending {
		return MilestoneValidation{}, transitionError("milestone", m.ID, string(m.Status), string(MilestoneVerifying))
	}
	var incomplete int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM phases p JOIN roadmap_versions r ON r.id=p.roadmap_id WHERE p.milestone_id=? AND r.approved_at IS NOT NULL AND p.status<>'complete'`, m.ID).Scan(&incomplete); err != nil {
		return MilestoneValidation{}, err
	}
	if incomplete != 0 {
		return MilestoneValidation{}, fmt.Errorf("%w: all phases must be complete", ErrConflict)
	}
	now := s.now()
	if _, err = tx.ExecContext(ctx, `UPDATE milestone_validations SET current=0 WHERE milestone_id=? AND current=1`, m.ID); err != nil {
		return MilestoneValidation{}, err
	}
	validation := MilestoneValidation{ID: newID("validation"), MilestoneID: m.ID, Actor: actor, Verdict: in.Verdict, Notes: in.Notes, Current: true, CreatedAt: now}
	if _, err = tx.ExecContext(ctx, `INSERT INTO milestone_validations(id,milestone_id,run_id,session_id,agent_id,verdict,notes,evidence_json,current,created_at) VALUES(?,?,?,?,?,?,?,?,1,?)`, validation.ID, m.ID, actor.RunID, actor.SessionID, actor.AgentID, in.Verdict, in.Notes, raw, timestamp(now)); err != nil {
		return MilestoneValidation{}, err
	}
	to := MilestoneVerifying
	if in.Verdict == VerdictBlocked {
		to = MilestoneBlocked
	}
	if in.Verdict == VerdictPass {
		if err = closeMilestone(ctx, tx, m, actor, now); err != nil {
			return MilestoneValidation{}, err
		}
	} else if m.Status != to {
		if _, err = tx.ExecContext(ctx, `UPDATE milestones SET status=?,updated_at=? WHERE id=? AND status=?`, to, timestamp(now), m.ID, m.Status); err != nil {
			return MilestoneValidation{}, err
		}
		if err = journal(ctx, tx, "milestone", m.ID, string(m.Status), string(to), "milestone validation "+string(in.Verdict), &actor, now); err != nil {
			return MilestoneValidation{}, err
		}
	}
	if err = receipt(ctx, tx, "record_milestone_validation", in.IdempotencyKey, validation.ID, now); err == nil {
		err = tx.Commit()
	}
	return validation, err
}

func (s *Service) getValidation(ctx context.Context, id string) (MilestoneValidation, error) {
	var v MilestoneValidation
	var created string
	var human int
	err := s.db.QueryRowContext(ctx, `SELECT id,milestone_id,run_id,session_id,agent_id,verdict,notes,current,created_at FROM milestone_validations WHERE id=?`, id).Scan(&v.ID, &v.MilestoneID, &v.Actor.RunID, &v.Actor.SessionID, &v.Actor.AgentID, &v.Verdict, &v.Notes, &v.Current, &created)
	_ = human
	if err != nil {
		return v, err
	}
	v.CreatedAt, err = parseTimestamp(created)
	return v, err
}

func (s *Service) RecordUAT(ctx context.Context, result UATResult) (UATResult, error) {
	if err := validActor(result.Actor, true); err != nil {
		return UATResult{}, err
	}
	if result.Outcome != "accepted" && result.Outcome != "rejected" && result.Outcome != "blocked" {
		return UATResult{}, &ValidationError{Field: "outcome", Message: "must be accepted, rejected, or blocked"}
	}
	if err := required("notes", result.Notes); err != nil {
		return UATResult{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return UATResult{}, err
	}
	defer tx.Rollback()
	if result.MilestoneID == "" {
		if err = tx.QueryRowContext(ctx, `SELECT milestone_id FROM active_milestone WHERE slot=1 AND milestone_id IS NOT NULL`).Scan(&result.MilestoneID); err == sql.ErrNoRows {
			return UATResult{}, fmt.Errorf("%w: no active milestone", ErrConflict)
		}
		if err != nil {
			return UATResult{}, err
		}
	}
	m, err := milestoneTx(ctx, tx, result.MilestoneID)
	if err != nil {
		return UATResult{}, err
	}
	if m.Status != MilestoneUATPending && m.Status != MilestoneBlocked {
		return UATResult{}, transitionError("milestone", m.ID, string(m.Status), string(MilestoneUATPending))
	}
	now := s.now()
	result.ID = newID("uat")
	result.Notes = strings.TrimSpace(result.Notes)
	result.CreatedAt = now
	if _, err = tx.ExecContext(ctx, `INSERT INTO uat_results(id,milestone_id,session_id,human_id,outcome,notes,created_at) VALUES(?,?,?,?,?,?,?)`, result.ID, m.ID, result.Actor.SessionID, result.Actor.AgentID, result.Outcome, result.Notes, timestamp(now)); err != nil {
		return UATResult{}, err
	}
	if result.Outcome == "blocked" && m.Status != MilestoneBlocked {
		if _, err = tx.ExecContext(ctx, `UPDATE milestones SET status='blocked',updated_at=? WHERE id=?`, timestamp(now), m.ID); err != nil {
			return UATResult{}, err
		}
		if err = journal(ctx, tx, "milestone", m.ID, string(m.Status), string(MilestoneBlocked), "human UAT blocked", &result.Actor, now); err != nil {
			return UATResult{}, err
		}
	}
	if result.Outcome == "accepted" {
		if err = closeMilestone(ctx, tx, m, result.Actor, now); err != nil {
			return UATResult{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return UATResult{}, err
	}
	return result, nil
}

func closeMilestone(ctx context.Context, tx *sql.Tx, m Milestone, actor Actor, now time.Time) error {
	var incomplete int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM phases p JOIN roadmap_versions r ON r.id=p.roadmap_id WHERE p.milestone_id=? AND r.approved_at IS NOT NULL AND p.status<>'complete'`, m.ID).Scan(&incomplete); err != nil {
		return err
	}
	if incomplete != 0 {
		return fmt.Errorf("%w: all phases must be complete before acceptance", ErrConflict)
	}
	var verdict Verdict
	if err := tx.QueryRowContext(ctx, `SELECT verdict FROM milestone_validations WHERE milestone_id=? AND current=1`, m.ID).Scan(&verdict); err == sql.ErrNoRows {
		return fmt.Errorf("%w: a current passing milestone validation is required", ErrConflict)
	} else if err != nil {
		return err
	}
	if verdict != VerdictPass {
		return fmt.Errorf("%w: current milestone validation is %s", ErrConflict, verdict)
	}
	result, err := tx.ExecContext(ctx, `UPDATE milestones SET status='done',updated_at=? WHERE id=? AND status IN ('verifying','uat_pending','blocked')`, timestamp(now), m.ID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("%w: milestone changed during validation", ErrConflict)
	}
	if err = journal(ctx, tx, "milestone", m.ID, string(m.Status), string(MilestoneDone), "milestone validation passed", &actor, now); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT backlog_item_id FROM milestone_backlog_items WHERE milestone_id=? ORDER BY backlog_item_id`, m.ID)
	if err != nil {
		return err
	}
	var itemIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		itemIDs = append(itemIDs, id)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, id := range itemIDs {
		result, err = tx.ExecContext(ctx, `UPDATE backlog_items SET status='delivered',updated_at=? WHERE id=? AND status='committed'`, timestamp(now), id)
		if err != nil {
			return err
		}
		n, _ = result.RowsAffected()
		if n != 1 {
			return fmt.Errorf("%w: linked backlog item %q is not committed", ErrConflict, id)
		}
		if err = journal(ctx, tx, "backlog", id, string(BacklogCommitted), string(BacklogDelivered), "milestone validated", &actor, now); err != nil {
			return err
		}
	}
	result, err = tx.ExecContext(ctx, `UPDATE active_milestone SET milestone_id=NULL WHERE slot=1 AND milestone_id=?`, m.ID)
	if err != nil {
		return err
	}
	n, _ = result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("%w: milestone is no longer active", ErrConflict)
	}
	p, err := projectTx(ctx, tx)
	if err != nil {
		return err
	}
	if p.Status != ProjectMilestoneActive {
		return transitionError("project", p.ID, string(p.Status), string(ProjectReady))
	}
	var remaining int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM backlog_items WHERE project_id=? AND status IN ('draft','ready','committed')`, p.ID).Scan(&remaining); err != nil {
		return err
	}
	to := ProjectReady
	reason := "active milestone validated"
	if remaining == 0 {
		to = ProjectComplete
		reason = "all project work validated"
	}
	return updateProjectStatus(ctx, tx, p, to, reason, &actor, now)
}

func (s *Service) ListUAT(ctx context.Context, milestoneID string) ([]UATResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,milestone_id,session_id,human_id,outcome,notes,created_at FROM uat_results WHERE milestone_id=? ORDER BY rowid`, milestoneID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UATResult{}
	for rows.Next() {
		var r UATResult
		var created string
		if err = rows.Scan(&r.ID, &r.MilestoneID, &r.Actor.SessionID, &r.Actor.AgentID, &r.Outcome, &r.Notes, &created); err != nil {
			return nil, err
		}
		r.Actor.Human = true
		r.CreatedAt, err = parseTimestamp(created)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
