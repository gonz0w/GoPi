package gui

import (
	"forge/internal/agent"
	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/policy"
	"forge/internal/session"
	"forge/internal/tool"
	"forge/internal/tool/files"
	"strings"
	"testing"
)

func queueApp(t *testing.T) *App {
	a, _ := sessionTestApp(t)
	a.rt.Cfg.Runtime.Workspace = t.TempDir()
	a.rt.Agents.Register(agent.Agent{Name: "worker", Model: "model", MaxTurns: 2})
	a.rt.Tools = tool.NewRegistry()
	a.rt.Models = model.NewRegistry()
	a.rt.Models.Register("model", &model.Fake{Handler: func(model.Request) []model.ModelEvent {
		return []model.ModelEvent{{Type: model.TextDelta, Text: "ok"}, {Type: model.CompletedEvent}}
	}})
	a.sess = session.New("worker", "model")
	return a
}

func TestFollowupOnce(t *testing.T) {
	a := queueApp(t)
	a.submit("first")
	owner := a.turn
	a.editor.SetText("next")
	a.submitEditor()
	a.editor.SetText("third")
	a.submitEditor()
	if a.queued == nil || a.queued.text != "next" || a.editor.Text() != "third" {
		t.Fatal("rapid submission changed queued text")
	}
	drainSessionWorkers(a)
	a.finishTurn(owner, false, false)
	for range 2 {
		a.apply(event.New(event.WorkflowCompleted, "workflow/build", "old", a.SessionID(), nil))
	}
	drainSessionWorkers(a)
	if a.busy || a.queued != nil || a.turn != nil || len(a.sess.Messages) != 4 || a.sess.Messages[2].Content != "next" || a.editor.Text() != "third" {
		t.Fatalf("session=%v queued=%v", a.sess.Messages, a.queued)
	}
}

func TestFollowupPauseAndEdit(t *testing.T) {
	for _, reason := range []string{"stopped", "failed", "Session", "Model", "permission", "budget", "discard"} {
		t.Run(reason, func(t *testing.T) {
			a := queueApp(t)
			ticket := a.beginTurn()
			a.busy = true
			a.editor.SetText("review")
			a.queuePrompt()
			q := a.queued
			a.busy = false
			switch reason {
			case "Session":
				a.sess = session.New("worker", "model")
			case "Model":
				a.rt.Models.Register("model", &model.Fake{})
			case "permission":
				a.rt.Tools = tool.NewRegistry()
				files.Register(a.rt.Tools, files.Options{})
				a.rt.Policies = policy.New(nil, a.rt.Cfg.Runtime.Workspace)
				a.rt.Agents.Register(agent.Agent{Name: "worker", Policy: "denied", Model: "model", Tools: []string{"files.read"}})
			case "budget":
				a.rt.Cfg.Runtime.Context.MaxTokens = 1
			case "discard":
				a.queued = nil
			}
			a.finishTurn(ticket, reason == "failed", reason == "stopped")
			drainSessionWorkers(a)
			if a.busy || len(a.sess.Messages) != 0 {
				t.Fatal("unexpected dispatch")
			}
			if reason == "discard" {
				if a.queued != nil {
					t.Fatal("discarded queue returned")
				}
				return
			}
			if a.queued != q || !strings.Contains(q.paused, reason) {
				t.Fatal(q.paused)
			}
			if reason == "Session" {
				a.editFollowup(q)
				if a.editor.Text() != "" {
					t.Fatal("wrong session")
				}
				a.sess = ticket.sess
			}
			a.editFollowup(q)
			if a.queued != nil || a.editor.Text() != "review" {
				t.Fatal("edit lost")
			}
		})
	}
}

func TestFollowupStop(t *testing.T) {
	a := queueApp(t)
	a.submit("first")
	a.editor.SetText("next")
	a.queuePrompt()
	a.cancelRun()
	drainSessionWorkers(a)
	if a.queued == nil || a.queued.paused != "Run stopped" || a.busy {
		t.Fatal("stop did not pause queue")
	}
}
