package gui

import (
	"context"
	"strings"
	"testing"

	"forge/internal/planning"
	"forge/internal/session"
)

type planRecorder struct{ calls []planning.RoadmapDecision }

func (r *planRecorder) ReviewRoadmap(_ context.Context, actor planning.Actor, d planning.RoadmapDecision) (planning.Roadmap, error) {
	if actor.Human && actor.SessionID != "" {
		r.calls = append(r.calls, d)
	}
	return planning.Roadmap{}, nil
}
func TestPlanReviewControls(t *testing.T) {
	a, _ := sessionTestApp(t)
	a.rt.Cfg.Runtime.Workspace = t.TempDir()
	a.sess = session.New("worker", "fake")
	recorder := &planRecorder{}
	p := projectSnapshot{reviewer: recorder, Phases: []planning.Phase{{ID: "phase", Title: "Build", MilestoneID: "m", RoadmapVersion: 4, Status: planning.PhaseSketch}}}
	p.Report.ActiveMilestone = &planning.Milestone{ID: "m", Status: planning.MilestoneRoadmapReview}
	if p.canReview() {
		t.Fatal("missing authority")
	}
	p.Report.NextAction = planning.NextAction{MilestoneID: "m", Kind: planning.ActionApproveRoadmap}
	if !p.canReview() || !strings.Contains(planLabel(p), "v4") {
		t.Fatal(p)
	}
	a.project = p
	a.projectLoaded = true
	r := newPlanReview(p)
	a.plan = r
	r.changing = true
	r.selected = 0
	r.edit.SetText("New step")
	a.leavePlan()
	a.decidePlan(r)
	if a.busy || len(recorder.calls) != 0 {
		t.Fatal("cancelled decision")
	}
	r.changing = true
	r.edit.SetText("New step")
	a.decidePlan(r)
	a.decidePlan(r)
	drainSessionWorkers(a)
	if a.busy || a.plan != nil || len(recorder.calls) != 1 || recorder.calls[0].PhaseID != "phase" || recorder.calls[0].Approve || recorder.calls[0].Version != 4 || a.project.Report.ActiveMilestone != nil {
		t.Fatal(recorder.calls)
	}
	a.project = p
	r.confirming = true
	a.decidePlan(r)
	if a.busy {
		t.Fatal("stale control")
	}
	p.Report.ActiveMilestone.Status = planning.MilestoneExecuting
	if p.canReview() {
		t.Fatal("execution is read-only")
	}
	p.Tasks = []planning.Task{{ID: "dep", Title: "Check", Status: planning.TaskBlocked}}
	if !strings.Contains(taskLabel(p, planning.Task{DependsOn: []string{"dep"}}), "Check · blocked") {
		t.Fatal("blocked dependency missing")
	}
}
