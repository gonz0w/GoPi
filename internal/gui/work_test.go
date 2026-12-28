package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/project"
	"forge/internal/session"
	"gioui.org/io/key"
)

func TestWorkInspectorReplay(t *testing.T) {
	a, _ := sessionTestApp(t)
	a.sess = session.New("worker", "fake")
	a.hydrate()
	a.add("user", "Fix parser password=private-sample")
	a.busy = true
	ev := func(kind, run, actor, call string) event.Event {
		return event.New(kind, "tool/files.read", run, a.SessionID(), map[string]any{"agent": actor, "tool": "files.read", "call_id": call, "reason": "password=private-sample", "duration_ms": 14})
	}
	events := []event.Event{ev(event.ToolStarted, "one", "reader", "a"), ev(event.ToolStarted, "one", "writer", "b"), ev(event.ToolStarted, "parallel", "writer", "c"), ev(event.ToolStarted, "one", "reader", "d"), ev(event.PolicyDenied, "one", "reader", "a"), ev(event.ToolFailed, "one", "reader", "a"), ev(event.ModelRetry, "parallel", "writer", "")}
	for _, e := range events {
		a.apply(e)
	}
	rows := a.activityRows()
	if len(rows) != 7 || rows[1].item.CallID != "a" || rows[2].item.CallID != "d" || rows[3].item.Actor != "writer" || rows[4].runID != "parallel" {
		t.Fatal(rows)
	}
	if item := rows[1].item; item.Status != "failed" || item.Duration == 0 || len(item.Events) != 3 || strings.Contains(fmt.Sprint(item), "private-sample") {
		t.Fatal(item)
	}
	a.project.Report.NextAction.Kind = planning.ActionApproveBrief
	a.project.Tasks = []planning.Task{{Title: "Parser", Status: planning.TaskBlocked}}
	work := fmt.Sprint(a.workRows())
	if !strings.Contains(work, "approve brief") || !strings.Contains(work, "blocked") || !strings.Contains(work, "failed") || strings.Contains(work, "private-sample") {
		t.Fatal(work)
	}
	a.activities = a.hydrateActivityEvents(events)
	if a.activityByCall("c").Status != "last seen running" {
		t.Fatal(a.activities)
	}
	a.apply(ev(event.ToolCompleted, "parallel", "writer", "c"))
	if !a.activityByCall("c").Completed {
		t.Fatal("missed resumed completion")
	}
	a.sess = session.New("worker", "fake")
	a.hydrate()
	a.apply(events[0])
	if a.inspectorTab != inspectorWork || len(a.activities) != 0 || strings.Contains(fmt.Sprint(a.workRows()), "Parser") {
		t.Fatal("stale session")
	}
	a.openInspector(inspectorWork)
	a.onKey(key.Event{Name: key.NameEscape})
	if a.focusOwner != focusComposer {
		t.Fatal("focus")
	}
	history := hydrateActivities([]model.Message{{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "a", Arguments: []byte(`{"text":"private-sample"}`)}}}, {Role: "tool", ToolCallID: "a", Content: "password=private-sample"}})
	if strings.Contains(fmt.Sprint(history), "private-sample") {
		t.Fatal(history)
	}
}

func TestInspectorProjectRefresh(t *testing.T) {
	a, _ := sessionTestApp(t)
	a.sess = session.New("worker", "fake")
	ws := t.TempDir()
	a.rt.Cfg.Runtime.Workspace = ws
	if err := project.Init(ws); err != nil {
		t.Fatal(err)
	}
	a.refreshProjectAsync()
	drainSessionWorkers(a)
	if !a.projectLoaded || len(a.project.rows) != 1 {
		t.Fatal(a.project)
	}
	if _, err := os.Stat(filepath.Join(project.Dir(ws), "workflow.db")); !os.IsNotExist(err) {
		t.Fatal("created lifecycle store")
	}
	svc, err := a.rt.PlanningService(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer a.rt.Planning.Close()
	if _, err = svc.StartProject(t.Context(), planning.StartProjectInput{Name: "Fixture"}); err != nil {
		t.Fatal(err)
	}
	a.refreshProjectAsync()
	a.invalidateProject()
	drainSessionWorkers(a)
	if a.projectLoaded || a.project.Report.Project != nil {
		t.Fatal("accepted stale refresh")
	}
	a.refreshProjectAsync()
	drainSessionWorkers(a)
	if !a.projectLoaded || a.project.Report.Project == nil || a.project.Report.Project.Name != "Fixture" {
		t.Fatal(a.projectErr)
	}
	p := a.project
	p.Graph.Tasks = []planning.GraphTaskRef{{ID: "t", Title: "write", Status: "blocked", DependsOn: []string{"dependency"}}}
	p.Graph.Criteria = []planning.GraphCriterionRef{{TaskID: "t", Label: "must pass"}}
	p.Graph.Evidence = []planning.GraphEvidenceRef{{TaskID: "t", ID: "proof", URI: "file://private-sample"}}
	p.Graph.Journal = []planning.GraphJournalRef{{Reason: "password=private-sample"}}
	rows := fmt.Sprint(p.projectRows())
	if !strings.Contains(rows, "dependency") || !strings.Contains(rows, "must pass") || !strings.Contains(rows, "proof") || strings.Contains(rows, "private-sample") {
		t.Fatal(rows)
	}
	a.invalidateProject()
	a.finishProject(a.projectEpoch, a.SessionID(), p, errors.New("private-sample"))
	if a.projectLoaded || a.project.Report.Project != nil || strings.Contains(a.projectErr, "private-sample") {
		t.Fatal(a.projectErr)
	}
}
