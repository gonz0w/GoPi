package planning

import (
	"context"
	"errors"
	"testing"
)

func TestBlockAttemptFromClaimed(t *testing.T) {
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
	if _, err = s.BlockAttempt(ctx, agent, AttemptBlock{
		AttemptID: claim.Attempt.ID,
		Summary:   "named checks missing",
		Evidence:  []Evidence{{Kind: "check", Content: "named checks missing"}},
	}); err != nil {
		t.Fatal(err)
	}
	tasks, err := s.ListTasks(ctx, phase.ID)
	if err != nil || len(tasks) != 1 || tasks[0].Status != TaskBlocked {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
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
	if _, err := s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "late", Evidence: evidence()}); !errors.Is(err, ErrConflict) {
		t.Fatalf("blocked attempt settled: %v", err)
	}
}

func TestBeginLoopRejectsReplay(t *testing.T) {
	s := openTestService(t)
	ctx := t.Context()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	if _, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("task")}); err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	other := agent
	other.SessionID += "other"
	if _, err := s.BeginLoop(ctx, other, claim.Attempt.ID); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.BeginLoop(ctx, agent, claim.Attempt.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginLoop(ctx, agent, claim.Attempt.ID); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.SettleAttempt(ctx, agent, AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "manual", Evidence: evidence()}); err == nil {
		t.Fatal("reserved loop settled without named checks")
	}
}
