package planning

import (
	"context"
	"errors"
	"testing"
)

func oneTask(title string) []PlannedTask {
	return []PlannedTask{{Title: title, AcceptanceCriteria: []string{"works"}}}
}
func evidence() []Evidence { return []Evidence{{Kind: "test", Content: "passed"}} }

func TestHumanCanReleaseOrphanedClaimForFreshAttempt(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	phase, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("recover")})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claimed == nil {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if err := s.ReleaseClaim(ctx, claimed.Claim.ID, agent); err == nil {
		t.Fatal("non-human actor released a claim")
	}
	human := Actor{AgentID: "local-user", Human: true}
	if err := s.ReleaseClaim(ctx, claimed.Claim.ID, human); err != nil {
		t.Fatal(err)
	}
	open, err := s.ListOpenClaims(ctx)
	if err != nil || len(open) != 0 {
		t.Fatalf("open claims=%+v err=%v", open, err)
	}
	tasks, err := s.ListTasks(ctx, phase.ID)
	if err != nil || len(tasks) != 1 || tasks[0].Status != TaskPending {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	if _, err := s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claimed.Attempt.ID, Summary: "late", Evidence: evidence()}); !errors.Is(err, ErrConflict) {
		t.Fatalf("released attempt settled: %v", err)
	}
	fresh, err := s.ClaimNextTask(ctx, other)
	if err != nil || fresh == nil || fresh.Attempt.ID == claimed.Attempt.ID {
		t.Fatalf("fresh claim=%+v err=%v", fresh, err)
	}
}

func TestProgressivePlanningClaimsVerificationAndCloseout(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, phases := activeWithRoadmap(t, s, items, 2)
	if _, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, PhaseID: phases[1].ID, Tasks: oneTask("too early")}); !errors.Is(err, ErrConflict) {
		t.Fatalf("planned later phase: %v", err)
	}
	first, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("implement")})
	if err != nil {
		t.Fatal(err)
	}
	listed, err := s.ListPhases(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if listed[0].Status != PhaseReady || listed[1].Status != PhaseSketch {
		t.Fatalf("phases=%+v", listed)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatalf("claim=%+v err=%v", claim, err)
	}
	openClaims, err := s.ListOpenClaims(ctx)
	if err != nil || len(openClaims) != 1 || openClaims[0].Actor.RunID != agent.RunID {
		t.Fatalf("open claims=%+v err=%v", openClaims, err)
	}
	status, err := s.Status(ctx)
	if err != nil || len(status.OpenClaims) != 1 {
		t.Fatalf("status open claims=%+v err=%v", status.OpenClaims, err)
	}
	if _, err = s.SettleAttempt(ctx, other, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "wrong", Evidence: evidence()}); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong owner settlement: %v", err)
	}
	if _, err = s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "implemented", Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	if openClaims, err = s.ListOpenClaims(ctx); err != nil || len(openClaims) != 0 {
		t.Fatalf("settled open claims=%+v err=%v", openClaims, err)
	}
	tasks, err := s.ListTasks(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tasks[0].Status != TaskImplemented {
		t.Fatalf("settlement completed task: %s", tasks[0].Status)
	}
	listed, _ = s.ListPhases(ctx, m.ID)
	if listed[0].Status != PhaseVerifying {
		t.Fatalf("settled phase status=%s, want verifying", listed[0].Status)
	}
	if _, err = s.RecordMilestoneValidation(ctx, agent, MilestoneValidationInput{MilestoneID: m.ID, Verdict: VerdictPass, Evidence: evidence()}); err == nil {
		t.Fatal("validation succeeded before verification")
	}
	if _, err = s.RecordVerification(ctx, agent, VerificationInput{TaskID: tasks[0].ID, Verdict: VerdictPass, Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	listed, _ = s.ListPhases(ctx, m.ID)
	if listed[0].Status != PhaseComplete || listed[1].Status != PhaseSketch {
		t.Fatalf("phase progression=%+v", listed)
	}
	second, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("finish")})
	if err != nil {
		t.Fatal(err)
	}
	claim, err = s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatalf("second claim=%+v err=%v", claim, err)
	}
	if _, err = s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "implemented", Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	tasks, _ = s.ListTasks(ctx, second.ID)
	if _, err = s.RecordVerification(ctx, other, VerificationInput{TaskID: tasks[0].ID, Verdict: VerdictPass, Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordMilestoneValidation(ctx, agent, MilestoneValidationInput{MilestoneID: m.ID, Verdict: VerdictFail, Notes: "retry"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordMilestoneValidation(ctx, agent, MilestoneValidationInput{MilestoneID: m.ID, Verdict: VerdictPass, Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	active, err := s.ActiveMilestone(ctx)
	if err != nil || active != nil {
		t.Fatalf("active after close=%+v err=%v", active, err)
	}
	p, err := s.GetProject(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != ProjectComplete {
		t.Fatalf("project=%s", p.Status)
	}
	backlog, err := s.ListBacklog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if backlog[0].Status != BacklogDelivered {
		t.Fatalf("backlog=%s", backlog[0].Status)
	}
	milestones, _ := s.ListMilestones(ctx)
	if milestones[0].Status != MilestoneDone {
		t.Fatalf("milestone=%s", milestones[0].Status)
	}
}

func TestPlanRollbackAndUniqueUnsettledClaim(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, phases := activeWithRoadmap(t, s, items, 1)
	_, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: []PlannedTask{{Title: "bad", DependsOnPositions: []int{1}, AcceptanceCriteria: []string{"x"}}}})
	if err == nil {
		t.Fatal("invalid dependency accepted")
	}
	tasks, err := s.ListTasks(ctx, phases[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 0 {
		t.Fatalf("partial tasks=%+v", tasks)
	}
	listed, _ := s.ListPhases(ctx, m.ID)
	if listed[0].Status != PhaseSketch {
		t.Fatalf("phase rollback status=%s", listed[0].Status)
	}
	phase, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("good")})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.ClaimNextTask(ctx, agent)
	if err != nil || first == nil {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	again, err := s.ClaimNextTask(ctx, agent)
	if err != nil || again == nil || again.Claim.ID != first.Claim.ID {
		t.Fatalf("idempotent owned claim=%+v err=%v", again, err)
	}
	otherClaim, err := s.ClaimNextTask(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if otherClaim != nil {
		t.Fatalf("second unsettled claim=%+v", otherClaim)
	}
	tasks, _ = s.ListTasks(ctx, phase.ID)
	if tasks[0].Status != TaskClaimed {
		t.Fatalf("status=%s", tasks[0].Status)
	}
}

func TestBlockedWorkRemainsActive(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	phase, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("task")})
	if err != nil {
		t.Fatal(err)
	}
	claim, _ := s.ClaimNextTask(ctx, agent)
	if _, err = s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "done", Evidence: evidence()}); err != nil {
		t.Fatal(err)
	}
	tasks, _ := s.ListTasks(ctx, phase.ID)
	if _, err = s.RecordVerification(ctx, other, VerificationInput{TaskID: tasks[0].ID, Verdict: VerdictBlocked, Notes: "environment"}); err != nil {
		t.Fatal(err)
	}
	active, err := s.ActiveMilestone(ctx)
	if err != nil || active == nil || active.Status != MilestoneBlocked {
		t.Fatalf("active=%+v err=%v", active, err)
	}
	action, err := s.NextAction(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	if action.Kind != ActionResolveBlocker {
		t.Fatalf("action=%+v", action)
	}
}

func TestNextActionRouting(t *testing.T) {
	s := openTestService(t)
	ctx := context.Background()
	action, err := s.NextAction(ctx, agent)
	if err != nil || action.Kind != ActionStartProject {
		t.Fatalf("action=%+v err=%v", action, err)
	}
	if _, err = s.StartProject(ctx, StartProjectInput{Name: "P"}); err != nil {
		t.Fatal(err)
	}
	action, _ = s.NextAction(ctx, agent)
	if action.Kind != ActionSaveBrief {
		t.Fatalf("interview action=%+v", action)
	}
	if _, err = s.SaveBrief(ctx, BriefInput{Body: "brief"}); err != nil {
		t.Fatal(err)
	}
	action, _ = s.NextAction(ctx, agent)
	if action.Kind != ActionApproveBrief {
		t.Fatalf("brief action=%+v", action)
	}
	if _, err = s.ApproveBrief(ctx, human); err != nil {
		t.Fatal(err)
	}
	action, _ = s.NextAction(ctx, agent)
	if action.Kind != ActionRecordProjectResearch {
		t.Fatalf("research action=%+v", action)
	}
}

func TestContextTasksRechecksState(t *testing.T) {
	s := openTestService(t)
	ctx := t.Context()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	if _, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("Recover")}); err != nil {
		t.Fatal(err)
	}
	initial, err := s.ContextTasks(ctx, "rec", "")
	if err != nil || len(initial) != 1 {
		t.Fatal(initial, err)
	}
	if _, err := s.ClaimNextTask(ctx, agent); err != nil {
		t.Fatal(err)
	}
	next, err := s.ContextTasks(ctx, "", initial[0].ID)
	if err != nil || len(next) != 1 || next[0].Status == initial[0].Status {
		t.Fatal(next, err)
	}
}
