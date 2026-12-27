package planning

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

func (s *Service) ResolveBlocker(ctx context.Context, milestoneID string, actor Actor) (Milestone, error) {
	if err := validLifecycleActor(actor); err != nil {
		return Milestone{}, err
	}
	if err := required("milestone_id", milestoneID); err != nil {
		return Milestone{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Milestone{}, err
	}
	defer tx.Rollback()

	m, err := exactActiveMilestoneTx(ctx, tx, milestoneID)
	if err != nil {
		return Milestone{}, err
	}
	if m.Status != MilestoneBlocked {
		return Milestone{}, transitionError("milestone", m.ID, string(m.Status), "resolve_blocker")
	}
	now := s.now()

	blockedTasks, err := stringColumn(ctx, tx, `SELECT t.id FROM tasks t JOIN phases p ON p.id=t.phase_id WHERE p.milestone_id=? AND t.status='blocked' ORDER BY p.position,t.position,t.id`, m.ID)
	if err != nil {
		return Milestone{}, err
	}
	to := MilestoneStatus("")
	reason := ""
	if len(blockedTasks) > 0 {
		for _, taskID := range blockedTasks {
			result, updateErr := tx.ExecContext(ctx, `UPDATE tasks SET status='rework',updated_at=?,verified_at=NULL WHERE id=? AND status='blocked'`, timestamp(now), taskID)
			if updateErr != nil {
				return Milestone{}, updateErr
			}
			if updateErr = changedExactlyOnce(result, "blocked task", taskID); updateErr != nil {
				return Milestone{}, updateErr
			}
			if updateErr = journal(ctx, tx, "task", taskID, string(TaskBlocked), string(TaskRework), "resolved task blocker", &actor, now); updateErr != nil {
				return Milestone{}, updateErr
			}
		}
		blockedPhases, queryErr := stringColumn(ctx, tx, `SELECT id FROM phases WHERE milestone_id=? AND status='blocked' ORDER BY position,id`, m.ID)
		if queryErr != nil {
			return Milestone{}, queryErr
		}
		for _, phaseID := range blockedPhases {
			result, updateErr := tx.ExecContext(ctx, `UPDATE phases SET status='executing',updated_at=? WHERE id=? AND status='blocked'`, timestamp(now), phaseID)
			if updateErr != nil {
				return Milestone{}, updateErr
			}
			if updateErr = changedExactlyOnce(result, "blocked phase", phaseID); updateErr != nil {
				return Milestone{}, updateErr
			}
			if updateErr = journal(ctx, tx, "phase", phaseID, string(PhaseBlocked), string(PhaseExecuting), "resolved task blocker", &actor, now); updateErr != nil {
				return Milestone{}, updateErr
			}
		}
		to, reason = MilestoneExecuting, "resolved task blocker"
	} else {
		var validation Verdict
		validationErr := tx.QueryRowContext(ctx, `SELECT verdict FROM milestone_validations WHERE milestone_id=? AND current=1`, m.ID).Scan(&validation)
		if validationErr != nil && validationErr != sql.ErrNoRows {
			return Milestone{}, validationErr
		}
		if validationErr == nil && validation == VerdictBlocked {
			to, reason = MilestoneVerifying, "resolved validation blocker"
		} else if validationErr == nil && validation == VerdictPass {
			var latestUAT string
			uatErr := tx.QueryRowContext(ctx, `SELECT outcome FROM uat_results WHERE milestone_id=? ORDER BY rowid DESC LIMIT 1`, m.ID).Scan(&latestUAT)
			if uatErr != nil && uatErr != sql.ErrNoRows {
				return Milestone{}, uatErr
			}
			if uatErr == nil && latestUAT == "blocked" {
				to, reason = MilestoneUATPending, "resolved UAT blocker"
			}
		}
	}
	if to == "" {
		return Milestone{}, fmt.Errorf("%w: blocked cause for milestone %q is not represented", ErrConflict, m.ID)
	}
	if err = updateMilestoneStatus(ctx, tx, m.ID, MilestoneBlocked, to, reason, actor, now); err != nil {
		return Milestone{}, err
	}
	m.Status, m.UpdatedAt = to, now
	m.BacklogItemIDs, err = milestoneBacklogTx(ctx, tx, m.ID)
	if err == nil {
		err = tx.Commit()
	}
	return m, err
}

func (s *Service) CancelMilestone(ctx context.Context, milestoneID string, actor Actor) (Milestone, error) {
	if err := validActor(actor, true); err != nil {
		return Milestone{}, err
	}
	if err := required("milestone_id", milestoneID); err != nil {
		return Milestone{}, err
	}
	tx, err := begin(ctx, s.db)
	if err != nil {
		return Milestone{}, err
	}
	defer tx.Rollback()

	m, err := exactActiveMilestoneTx(ctx, tx, milestoneID)
	if err != nil {
		return Milestone{}, err
	}
	if m.Status == MilestoneDone || m.Status == MilestoneCancelled {
		return Milestone{}, transitionError("milestone", m.ID, string(m.Status), string(MilestoneCancelled))
	}
	p, err := projectTx(ctx, tx)
	if err != nil {
		return Milestone{}, err
	}
	if p.ID != m.ProjectID || p.Status != ProjectMilestoneActive {
		return Milestone{}, transitionError("project", p.ID, string(p.Status), string(ProjectReady))
	}
	m.BacklogItemIDs, err = milestoneBacklogTx(ctx, tx, m.ID)
	if err != nil {
		return Milestone{}, err
	}
	now := s.now()
	from := m.Status
	if err = updateMilestoneStatus(ctx, tx, m.ID, from, MilestoneCancelled, "active milestone cancelled", actor, now); err != nil {
		return Milestone{}, err
	}
	for _, itemID := range m.BacklogItemIDs {
		result, updateErr := tx.ExecContext(ctx, `UPDATE backlog_items SET status='ready',updated_at=? WHERE id=? AND status='committed'`, timestamp(now), itemID)
		if updateErr != nil {
			return Milestone{}, updateErr
		}
		changed, updateErr := result.RowsAffected()
		if updateErr != nil {
			return Milestone{}, updateErr
		}
		if changed == 1 {
			if updateErr = journal(ctx, tx, "backlog", itemID, string(BacklogCommitted), string(BacklogReady), "milestone cancelled", &actor, now); updateErr != nil {
				return Milestone{}, updateErr
			}
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE active_milestone SET milestone_id=NULL WHERE slot=1 AND milestone_id=?`, m.ID)
	if err != nil {
		return Milestone{}, err
	}
	if err = changedExactlyOnce(result, "active milestone", m.ID); err != nil {
		return Milestone{}, err
	}
	if err = updateProjectStatus(ctx, tx, p, ProjectReady, "active milestone cancelled", &actor, now); err != nil {
		return Milestone{}, err
	}
	if err = tx.Commit(); err != nil {
		return Milestone{}, err
	}
	m.Status, m.UpdatedAt = MilestoneCancelled, now
	return m, nil
}

func exactActiveMilestoneTx(ctx context.Context, tx *sql.Tx, milestoneID string) (Milestone, error) {
	var active sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT milestone_id FROM active_milestone WHERE slot=1`).Scan(&active); err != nil {
		return Milestone{}, err
	}
	if !active.Valid || active.String != milestoneID {
		return Milestone{}, fmt.Errorf("%w: milestone %q is not the active milestone", ErrConflict, milestoneID)
	}
	return milestoneTx(ctx, tx, milestoneID)
}

func milestoneBacklogTx(ctx context.Context, tx *sql.Tx, milestoneID string) ([]string, error) {
	return stringColumn(ctx, tx, `SELECT backlog_item_id FROM milestone_backlog_items WHERE milestone_id=? ORDER BY backlog_item_id`, milestoneID)
}

func stringColumn(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err = rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func updateMilestoneStatus(ctx context.Context, tx *sql.Tx, milestoneID string, from, to MilestoneStatus, reason string, actor Actor, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE milestones SET status=?,updated_at=? WHERE id=? AND status=?`, to, timestamp(now), milestoneID, from)
	if err != nil {
		return err
	}
	if err = changedExactlyOnce(result, "milestone", milestoneID); err != nil {
		return err
	}
	return journal(ctx, tx, "milestone", milestoneID, string(from), string(to), reason, &actor, now)
}

func changedExactlyOnce(result sql.Result, entity, objectID string) error {
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("%w: %s %q changed concurrently", ErrConflict, entity, objectID)
	}
	return nil
}
