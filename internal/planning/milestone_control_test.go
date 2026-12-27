package planning

import (
	"context"
	"errors"
	"testing"
)

func completeSinglePhase(t *testing.T, s *Service, milestoneID string) {
	t.Helper()
	ctx := context.Background()
	phase, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: milestoneID, Tasks: oneTask("implement")})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatalf("claim=%+v err=%v", claim, err)
	}
	if _, err = s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "implemented", Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	tasks, err := s.ListTasks(ctx, phase.ID)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	if _, err = s.RecordVerification(ctx, other, VerificationInput{TaskID: tasks[0].ID, Verdict: VerdictPass, Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
}

func requireHumanError(t *testing.T, err error) {
	t.Helper()
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Field != "actor.human" {
		t.Fatalf("error=%v, want actor.human validation", err)
	}
}

func TestResolveTaskBlocker(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	phase, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("task")})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatalf("claim=%+v err=%v", claim, err)
	}
	if _, err = s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "done", Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	tasks, err := s.ListTasks(ctx, phase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordVerification(ctx, other, VerificationInput{TaskID: tasks[0].ID, Verdict: VerdictBlocked, Notes: "environment"}); err != nil {
		t.Fatal(err)
	}

	action, err := s.NextAction(ctx, agent)
	if err != nil || action.Kind != ActionResolveBlocker || action.MilestoneID != m.ID {
		t.Fatalf("blocked action=%+v err=%v", action, err)
	}
	resolved, err := s.ResolveBlocker(ctx, m.ID, agent)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != MilestoneExecuting || len(resolved.BacklogItemIDs) != 1 {
		t.Fatalf("resolved=%+v", resolved)
	}
	tasks, err = s.ListTasks(ctx, phase.ID)
	if err != nil || tasks[0].Status != TaskRework {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	phases, err := s.ListPhases(ctx, m.ID)
	if err != nil || phases[0].Status != PhaseExecuting {
		t.Fatalf("phases=%+v err=%v", phases, err)
	}
	var journals int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM transition_journal WHERE human=0 AND agent_id=? AND reason='resolved task blocker' AND ((entity_type='task' AND entity_id=?) OR (entity_type='phase' AND entity_id=?) OR (entity_type='milestone' AND entity_id=?))`, agent.AgentID, tasks[0].ID, phase.ID, m.ID).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 3 {
		t.Fatalf("resolution journals=%d, want 3", journals)
	}
}

func TestResolveValidationBlocker(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	completeSinglePhase(t, s, m.ID)
	if _, err := s.RecordMilestoneValidation(ctx, agent, MilestoneValidationInput{MilestoneID: m.ID, Verdict: VerdictBlocked, Notes: "dependency"}); err != nil {
		t.Fatal(err)
	}
	resolved, err := s.ResolveBlocker(ctx, m.ID, agent)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != MilestoneVerifying {
		t.Fatalf("status=%s, want verifying", resolved.Status)
	}
	action, err := s.NextAction(ctx, agent)
	if err != nil || action.Kind != ActionValidateMilestone {
		t.Fatalf("action=%+v err=%v", action, err)
	}
	var journals int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM transition_journal WHERE entity_type='milestone' AND entity_id=? AND from_status='blocked' AND to_status='verifying' AND human=0 AND agent_id=?`, m.ID, agent.AgentID).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 1 {
		t.Fatalf("resolution journals=%d, want 1", journals)
	}
}

func TestResolveUATBlocker(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	completeSinglePhase(t, s, m.ID)
	now := s.now()
	raw, err := encodeJSON(evidence())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `INSERT INTO milestone_validations(id,milestone_id,run_id,session_id,agent_id,verdict,notes,evidence_json,current,created_at) VALUES(?,?,?,?,?,'pass','legacy',?,1,?)`, newID("validation"), m.ID, agent.RunID, agent.SessionID, agent.AgentID, raw, timestamp(now)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE milestones SET status='uat_pending',updated_at=? WHERE id=?`, timestamp(now), m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordUAT(ctx, UATResult{MilestoneID: m.ID, Actor: human, Outcome: "blocked", Notes: "waiting"}); err != nil {
		t.Fatal(err)
	}
	resolved, err := s.ResolveBlocker(ctx, m.ID, agent)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != MilestoneUATPending {
		t.Fatalf("status=%s, want uat_pending", resolved.Status)
	}
	action, err := s.NextAction(ctx, agent)
	if err != nil || action.Kind != ActionValidateMilestone {
		t.Fatalf("action=%+v err=%v", action, err)
	}
}

func TestResolveBlockerRequiresExactActiveRepresentedBlock(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	if _, err := s.ResolveBlocker(ctx, "not-"+m.ID, human); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong milestone resolution: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE milestones SET status='blocked' WHERE id=?`, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBlocker(ctx, m.ID, human); !errors.Is(err, ErrConflict) {
		t.Fatalf("unrepresented blocker resolution: %v", err)
	}
	active, err := s.ActiveMilestone(ctx)
	if err != nil || active == nil || active.ID != m.ID || active.Status != MilestoneBlocked {
		t.Fatalf("active=%+v err=%v", active, err)
	}
	action, err := s.NextAction(ctx, agent)
	if err != nil || action.Kind != ActionResolveBlocker {
		t.Fatalf("action=%+v err=%v", action, err)
	}
}

func TestCancelMilestoneScopeAndHumanActor(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	p, items := readyProject(t, s, "One", "Two", "Unrelated")
	proposal, err := s.ProposeMilestone(ctx, MilestoneProposal{Title: "Release", DoneWhen: "done", BacklogItemIDs: []string{items[0].ID, items[1].ID}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.ConfirmMilestone(ctx, proposal.ID, human)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE backlog_items SET status='deferred' WHERE id=?`, items[2].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelMilestone(ctx, m.ID, agent); err == nil {
		t.Fatal("non-human cancelled milestone")
	} else {
		requireHumanError(t, err)
	}
	if _, err = s.CancelMilestone(ctx, "not-"+m.ID, human); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong active milestone cancellation: %v", err)
	}
	cancelled, err := s.CancelMilestone(ctx, m.ID, human)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != MilestoneCancelled || len(cancelled.BacklogItemIDs) != 2 {
		t.Fatalf("cancelled=%+v", cancelled)
	}
	active, err := s.ActiveMilestone(ctx)
	if err != nil || active != nil {
		t.Fatalf("active=%+v err=%v", active, err)
	}
	project, err := s.GetProject(ctx)
	if err != nil || project.Status != ProjectReady {
		t.Fatalf("project=%+v err=%v", project, err)
	}
	backlog, err := s.ListBacklog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if backlog[0].Status != BacklogReady || backlog[1].Status != BacklogReady || backlog[2].Status != BacklogDeferred {
		t.Fatalf("backlog=%+v", backlog)
	}
	var journals int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM transition_journal WHERE human=1 AND agent_id=? AND ((entity_type='milestone' AND entity_id=? AND to_status='cancelled') OR (entity_type='backlog' AND entity_id IN (?,?) AND from_status='committed' AND to_status='ready') OR (entity_type='project' AND entity_id=? AND from_status='milestone_active' AND to_status='ready'))`, human.AgentID, m.ID, items[0].ID, items[1].ID, p.ID).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 4 {
		t.Fatalf("cancellation journals=%d, want 4", journals)
	}
}

func TestCancelMilestoneRollsBackAtomically(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER fail_cancel_project_journal BEFORE INSERT ON transition_journal WHEN NEW.entity_type='project' AND NEW.reason='active milestone cancelled' BEGIN SELECT RAISE(ABORT, 'injected cancellation failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelMilestone(ctx, m.ID, human); err == nil {
		t.Fatal("cancellation succeeded despite injected journal failure")
	}
	active, err := s.ActiveMilestone(ctx)
	if err != nil || active == nil || active.ID != m.ID || active.Status != MilestoneReady {
		t.Fatalf("active after rollback=%+v err=%v", active, err)
	}
	project, err := s.GetProject(ctx)
	if err != nil || project.Status != ProjectMilestoneActive {
		t.Fatalf("project after rollback=%+v err=%v", project, err)
	}
	backlog, err := s.ListBacklog(ctx)
	if err != nil || backlog[0].Status != BacklogCommitted {
		t.Fatalf("backlog after rollback=%+v err=%v", backlog, err)
	}
	var journals int
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM transition_journal WHERE (entity_type='milestone' AND entity_id=? AND to_status='cancelled') OR reason='milestone cancelled'`, m.ID).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 0 {
		t.Fatalf("partial cancellation journals=%d", journals)
	}
}
