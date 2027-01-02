package planning

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"forge/internal/checkrun"
	"forge/internal/tool"
)

type settlementRuntime struct {
	tool.Runtime
	exit int
}

func (settlementRuntime) Workspace() string         { return "." }
func (settlementRuntime) AllowCommand(string) error { return nil }
func (settlementRuntime) AllowNetwork(string) error { return nil }
func (rt settlementRuntime) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{ExitCode: rt.exit}, nil
}

func TestPlanRejectsTaskCheckHosts(t *testing.T) {
	ctx := t.Context()
	s := openTestService(t)
	_, items := readyProject(t, s, "Feature")
	m, phases := activeWithRoadmap(t, s, items, 1)
	unit := PlannedCheck{Name: "unit", Command: []string{"go", "test"}}
	withHost := unit
	withHost.Hosts = []string{"example.org"}
	plan := PhasePlan{MilestoneID: m.ID, Tasks: oneTask("task"), IdempotencyKey: "plan"}
	for _, checks := range [][]PlannedCheck{{withHost}, {unit, withHost}} {
		plan.Tasks[0].Checks = checks
		var invalid *ValidationError
		if _, err := s.PlanNextPhase(ctx, plan); !errors.As(err, &invalid) || invalid.Field != "checks.hosts" {
			t.Fatalf("expected task host rejection, got %v", err)
		}
		if tasks, err := s.ListTasks(ctx, phases[0].ID); err != nil || len(tasks) != 0 {
			t.Fatalf("rejected plan left tasks: %+v err=%v", tasks, err)
		}
	}
	plan.Tasks[0].Checks = []PlannedCheck{unit}
	if _, err := s.PlanNextPhase(ctx, plan); err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil || len(claim.Task.Checks) != 1 || claim.Task.Checks[0].Name != unit.Name {
		t.Fatalf("corrected plan claim=%+v err=%v", claim, err)
	}
}

func TestManualSettlementRejectsUnverifiedChecks(t *testing.T) {
	ctx := t.Context()
	s := openTestService(t)
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	if _, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: oneTask("task")}); err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatalf("claim=%+v err=%v", claim, err)
	}
	in := AttemptSettlement{AttemptID: claim.Attempt.ID, Summary: "done"}
	for _, kind := range []string{"check", "\tcheck "} {
		in.Evidence = []Evidence{{Kind: kind, Content: "unverified"}}
		var invalid *ValidationError
		if _, err := s.SettleAttempt(ctx, agent, in); !errors.As(err, &invalid) {
			t.Fatalf("kind %q: %v", kind, err)
		}
	}
	in.Evidence = evidence()
	if _, err := s.SettleAttempt(ctx, agent, in); err != nil {
		t.Fatal(err)
	}
}

func TestSettlementChecksCurrentAttempt(t *testing.T) {
	ctx := t.Context()
	lint := PlannedCheck{Name: "lint", Command: []string{"go", "vet"}, Hosts: []string{"example.org"}}
	unit := PlannedCheck{Name: "unit", Command: []string{"go", "test"}}
	s, err := OpenWithChecks(filepath.Join(t.TempDir(), "workflow.db"), []PlannedCheck{lint})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, items := readyProject(t, s, "Feature")
	m, _ := activeWithRoadmap(t, s, items, 1)
	tasks := oneTask("task")
	tasks[0].Checks = []PlannedCheck{unit}
	phase, err := s.PlanNextPhase(ctx, PhasePlan{MilestoneID: m.ID, Tasks: tasks})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimNextTask(ctx, agent)
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	id := claim.Attempt.ID
	if _, err = s.BeginLoop(ctx, agent, id); err != nil {
		t.Fatal(err)
	}
	run := func(attempt string, def PlannedCheck, exit int) Evidence {
		r := checkrun.Run(ctx, settlementRuntime{exit: exit}, attempt, def)
		return Evidence{Kind: "check", Content: r.Content, URI: r.URI, Pass: r.Pass}
	}
	a, b := run(id, lint, 0), run(id, unit, 0)
	raw, err := json.Marshal([]Evidence{a, b})
	if err != nil {
		t.Fatal(err)
	}
	var replay []Evidence
	if err = json.Unmarshal(raw, &replay); err != nil {
		t.Fatal(err)
	}
	changed := b
	changed.Content = "unit exit 1"
	stale := b
	stale.AttemptID = "older"
	wrongKind := b
	wrongKind.Kind = "snippet"
	settle := func(actor Actor, ev []Evidence) error {
		_, err := s.SettleAttempt(ctx, actor, AttemptSettlement{AttemptID: id, Summary: "done", Evidence: ev, IdempotencyKey: "finish"})
		return err
	}
	if err := settle(other, []Evidence{a, b}); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong owner: %v", err)
	}
	for name, ev := range map[string][]Evidence{
		"missing catalog":    {b},
		"missing task":       {a},
		"duplicate":          {a, a},
		"failed":             {a, run(id, unit, 1)},
		"skipped":            {a, run(id, PlannedCheck{Name: "unit"}, 0)},
		"stale pass":         {a, run("older", unit, 0)},
		"stale evidence":     {a, stale},
		"changed command":    {a, run(id, PlannedCheck{Name: "unit", Command: lint.Command}, 0)},
		"changed hosts":      {run(id, PlannedCheck{Name: "lint", Command: lint.Command}, 0), b},
		"edited":             {a, changed},
		"wrong kind":         {a, wrongKind},
		"padded extra check": {a, b, {Kind: " \tcheck\n", Content: "unverified"}},
		"serialized":         replay,
	} {
		t.Run(name, func(t *testing.T) {
			var invalid *ValidationError
			if err := settle(agent, ev); !errors.As(err, &invalid) {
				t.Fatalf("settled or unexpected error: %v", err)
			}
		})
	}
	current, err := s.ListTasks(ctx, phase.ID)
	if err != nil || len(current) != 1 || current[0].Status != TaskClaimed || len(current[0].Evidence) != 0 {
		t.Fatalf("tasks=%+v err=%v", current, err)
	}
	phases, err := s.ListPhases(ctx, m.ID)
	if err != nil || len(phases) != 1 || phases[0].Status != PhaseExecuting {
		t.Fatalf("phases=%+v err=%v", phases, err)
	}
	if err := settle(agent, []Evidence{b, a, {Kind: "snippet", Content: "main.go"}}); err != nil {
		t.Fatal(err)
	}
	current, err = s.ListTasks(ctx, phase.ID)
	if err != nil || len(current) != 1 || current[0].Status != TaskImplemented || len(current[0].Evidence) != 3 {
		t.Fatalf("tasks=%+v err=%v", current, err)
	}
	for _, e := range current[0].Evidence {
		if e.Pass != nil || e.AttemptID != id {
			t.Fatalf("unexpected stored evidence: %+v", e)
		}
	}
}
