package gui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gioui.org/io/key"

	"forge/internal/ferr"
	"forge/internal/graph"
	"forge/internal/help"
	"forge/internal/pack"
	"forge/internal/planning"
	"forge/internal/store"
)

func TestCommandInputUsesPackMap(t *testing.T) {
	cmd := pack.Command{Input: map[string]any{"milestone_id": "{{id}}", "args": "{{args}}"}}
	got := commandInput(cmd, "m-1 extra")
	if got["milestone_id"] != "m-1" || got["args"] != "m-1 extra" {
		t.Fatalf("got %#v", got)
	}
}

func TestCommandInputGeneric(t *testing.T) {
	got := commandInput(pack.Command{}, "bl-9")
	if got["id"] != "bl-9" {
		t.Fatalf("got %#v", got)
	}
}

func TestExpandNext(t *testing.T) {
	if expandNext("", "m-1") != "" {
		t.Fatal("empty")
	}
	if expandNext("/next {{id}}", "m-1") != "next: /next m-1" {
		t.Fatal(expandNext("/next {{id}}", "m-1"))
	}
}

func TestStateID(t *testing.T) {
	if stateID(graph.State{"milestone_id": "m-2"}) != "m-2" {
		t.Fatal("milestone")
	}
	if stateID(graph.State{"item_id": "bl-1"}) != "bl-1" {
		t.Fatal("item")
	}
}

func TestPickRuneRunsViewActionBeforeFiltering(t *testing.T) {
	a := &App{
		pickKind: pickView,
		pview: packView{spec: pack.View{Actions: []pack.Action{{
			Key: "a", Type: pack.ActionWorkflow,
		}}}},
	}

	a.onPickRune(key.Event{Name: "A", State: key.Press})

	if a.pickFilter != "" {
		t.Fatalf("action shortcut was added to filter: %q", a.pickFilter)
	}
}

func TestViewActionKeyNameRegistersYAMLShortcut(t *testing.T) {
	name, ok := viewActionKeyName("a")
	if !ok || name != "A" {
		t.Fatalf("name=%q ok=%t", name, ok)
	}
	if _, ok := viewActionKeyName("enter"); ok {
		t.Fatal("named keys are registered by the modal's standard filters")
	}
}

func TestPickRuneStillFiltersUnassignedKeys(t *testing.T) {
	a := &App{
		pickKind: pickView,
		pview: packView{spec: pack.View{Actions: []pack.Action{{
			Key: "a", Type: pack.ActionWorkflow,
		}}}},
	}

	a.onPickRune(key.Event{Name: "B", State: key.Press})

	if a.pickFilter != "b" {
		t.Fatalf("filter=%q, want b", a.pickFilter)
	}
}

func TestPackDetailEscapeReturnsToOriginatingView(t *testing.T) {
	a := &App{
		overlay:    overlayPick,
		pickKind:   pickView,
		pickFilter: "selected filter",
	}
	a.showPackDetail(help.Topic{ID: "pack-detail", Title: "Item"})

	a.onKey(key.Event{Name: key.NameEscape, State: key.Press})

	if a.overlay != overlayPick {
		t.Fatalf("overlay=%v, want pack view", a.overlay)
	}
	if a.pickKind != pickView || a.pickFilter != "selected filter" {
		t.Fatalf("pack view state changed: kind=%v filter=%q", a.pickKind, a.pickFilter)
	}
	if a.focusOwner != focusOverlay || !a.focusDirty {
		t.Fatalf("focus owner=%v dirty=%t", a.focusOwner, a.focusDirty)
	}
}

func TestRunWorkflowOperationRollsMaxTurnsIntoFreshResume(t *testing.T) {
	maxTurns := ferr.New(ferr.KindRuntime, "max_turns", "agent exceeded max turns")
	starts, resumes := 0, 0
	runID, state, err := runWorkflowOperation(func() (string, graph.State, error) {
		starts++
		return "run-1", graph.State{"window": 1}, maxTurns
	}, func(id string) (graph.State, error) {
		resumes++
		if id != "run-1" {
			t.Fatalf("resume run=%q", id)
		}
		if resumes == 1 {
			return graph.State{"window": 2}, maxTurns
		}
		return graph.State{"window": 3}, nil
	}, "", 2)
	if err != nil || runID != "run-1" || starts != 1 || resumes != 2 || state["window"] != 3 {
		t.Fatalf("run=%q state=%v starts=%d resumes=%d err=%v", runID, state, starts, resumes, err)
	}
}

func TestRunWorkflowOperationBoundsFreshContextRollovers(t *testing.T) {
	maxTurns := ferr.New(ferr.KindRuntime, "max_turns", "agent exceeded max turns")
	resumes := 0
	_, _, err := runWorkflowOperation(func() (string, graph.State, error) {
		return "run-1", nil, maxTurns
	}, func(string) (graph.State, error) {
		resumes++
		return nil, maxTurns
	}, "", 3)
	if !isMaxTurns(err) || resumes != 3 {
		t.Fatalf("resumes=%d err=%v", resumes, err)
	}
}

func TestRunWorkflowOperationResumesSafeRetryableFailure(t *testing.T) {
	transient := ferr.Provider("stream_idle", "model stream inactive")
	transient.Retryable = true
	transient.Meta = map[string]any{"safe_to_resume": true}
	resumes := 0
	runID, state, err := runWorkflowOperation(func() (string, graph.State, error) {
		return "run-1", graph.State{"window": 1}, transient
	}, func(id string) (graph.State, error) {
		resumes++
		return graph.State{"window": 2}, nil
	}, "", 2)
	if err != nil || runID != "run-1" || resumes != 1 || state["window"] != 2 {
		t.Fatalf("run=%q state=%v resumes=%d err=%v", runID, state, resumes, err)
	}
}

func TestRunWorkflowOperationDoesNotResumeUnsafeRetryableFailure(t *testing.T) {
	transient := ferr.Provider("stream_idle", "model stream inactive")
	transient.Retryable = true
	resumes := 0
	_, _, err := runWorkflowOperation(func() (string, graph.State, error) {
		return "run-1", nil, transient
	}, func(string) (graph.State, error) {
		resumes++
		return nil, nil
	}, "", 2)
	if !errors.Is(err, transient) || resumes != 0 {
		t.Fatalf("resumes=%d err=%v", resumes, err)
	}
}

func TestResumableClaimRunIDFindsOwningGraph(t *testing.T) {
	service := &planningStub{openClaims: []planning.Claim{{
		ID: "claim-1", Actor: planning.Actor{RunID: "run-1", SessionID: "session-1", AgentID: "executor"},
	}}}
	runID, err := resumableClaimRunID(context.Background(), service, func(_ context.Context, id string) (*store.Run, error) {
		return &store.Run{ID: id, Kind: "graph", Status: "error"}, nil
	}, planning.Actor{AgentID: "local-user", Human: true})
	if err != nil || runID != "run-1" {
		t.Fatalf("run=%q err=%v", runID, err)
	}
}

func TestResumableClaimRunIDReleasesTerminalNonGraphOwner(t *testing.T) {
	service := &planningStub{openClaims: []planning.Claim{{
		ID: "claim-1", Actor: planning.Actor{RunID: "run-1", SessionID: "session-1", AgentID: "default"},
	}}}
	runID, err := resumableClaimRunID(context.Background(), service, func(context.Context, string) (*store.Run, error) {
		return &store.Run{ID: "run-1", Kind: "agent", Status: "error"}, nil
	}, planning.Actor{AgentID: "local-user", Human: true})
	if err != nil || runID != "" || service.releasedClaimID != "claim-1" || !service.releasedClaimActor.Human {
		t.Fatalf("run=%q released=%q actor=%+v err=%v", runID, service.releasedClaimID, service.releasedClaimActor, err)
	}
}

func TestResumableClaimRunIDRejectsRunningNonGraphOwner(t *testing.T) {
	service := &planningStub{openClaims: []planning.Claim{{
		ID: "claim-1", Actor: planning.Actor{RunID: "run-1", SessionID: "session-1", AgentID: "default"},
	}}}
	_, err := resumableClaimRunID(context.Background(), service, func(context.Context, string) (*store.Run, error) {
		return &store.Run{ID: "run-1", Kind: "agent", Status: "running"}, nil
	}, planning.Actor{AgentID: "local-user", Human: true})
	if err == nil || !strings.Contains(err.Error(), "not owned by a resumable workflow") || service.releasedClaimID != "" {
		t.Fatalf("released=%q err=%v", service.releasedClaimID, err)
	}
}
