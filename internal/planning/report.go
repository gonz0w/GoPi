package planning

import (
	"context"
	"database/sql"
	"fmt"
)

func (s *Service) Summary(ctx context.Context) (Summary, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Summary{}, err
	}
	defer tx.Rollback()
	summary := Summary{Backlog: map[BacklogStatus]int{}, Milestones: map[MilestoneStatus]int{}, Phases: map[PhaseStatus]int{}, Tasks: map[TaskStatus]int{}}
	for _, v := range []BacklogStatus{BacklogDraft, BacklogReady, BacklogCommitted, BacklogDelivered, BacklogDeferred, BacklogRejected} {
		summary.Backlog[v] = 0
	}
	for _, v := range []MilestoneStatus{MilestoneResearchPending, MilestoneResearching, MilestoneRoadmapReview, MilestoneReady, MilestoneExecuting, MilestoneVerifying, MilestoneUATPending, MilestoneDone, MilestoneBlocked, MilestoneCancelled} {
		summary.Milestones[v] = 0
	}
	for _, v := range []PhaseStatus{PhaseSketch, PhasePlanning, PhaseReady, PhaseExecuting, PhaseVerifying, PhaseComplete, PhaseBlocked} {
		summary.Phases[v] = 0
	}
	for _, v := range []TaskStatus{TaskPending, TaskClaimed, TaskImplemented, TaskVerified, TaskRework, TaskBlocked} {
		summary.Tasks[v] = 0
	}
	if err = countStatuses(ctx, tx, "backlog_items", func(v string, n int) { summary.Backlog[BacklogStatus(v)] = n }); err != nil {
		return Summary{}, err
	}
	if err = countStatuses(ctx, tx, "milestones", func(v string, n int) { summary.Milestones[MilestoneStatus(v)] = n }); err != nil {
		return Summary{}, err
	}
	if err = countStatuses(ctx, tx, "phases", func(v string, n int) { summary.Phases[PhaseStatus(v)] = n }); err != nil {
		return Summary{}, err
	}
	if err = countStatuses(ctx, tx, "tasks", func(v string, n int) { summary.Tasks[TaskStatus(v)] = n }); err != nil {
		return Summary{}, err
	}
	if err = tx.Commit(); err != nil {
		return Summary{}, err
	}
	return summary, nil
}
func countStatuses(ctx context.Context, tx *sql.Tx, table string, add func(string, int)) error {
	rows, err := tx.QueryContext(ctx, `SELECT status,count(*) FROM `+table+` GROUP BY status`)
	if err != nil {
		return fmt.Errorf("planning: summarize %s: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err = rows.Scan(&status, &count); err != nil {
			return err
		}
		add(status, count)
	}
	return rows.Err()
}
func (s *Service) Status(ctx context.Context) (StatusReport, error) {
	summary, err := s.Summary(ctx)
	if err != nil {
		return StatusReport{}, err
	}
	report := StatusReport{Summary: summary, GeneratedAt: s.now()}
	p, err := s.GetProject(ctx)
	if err == nil {
		report.Project = &p
	} else if !IsNotFound(err) {
		return StatusReport{}, err
	}
	m, err := s.ActiveMilestone(ctx)
	if err != nil {
		return StatusReport{}, err
	}
	report.ActiveMilestone = m
	report.OpenClaims, err = s.ListOpenClaims(ctx)
	if err != nil {
		return StatusReport{}, err
	}
	report.NextAction, err = s.NextAction(ctx, Actor{})
	if err != nil {
		return StatusReport{}, err
	}
	return report, nil
}
