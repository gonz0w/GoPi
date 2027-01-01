package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	"forge/internal/agent"
	"forge/internal/model"
	"forge/internal/policy"
	"gioui.org/io/key"
)

func sideTestApp(t *testing.T) (*App, *model.Fake) {
	t.Helper()
	a, _ := artifactFixture(t, "note.txt", nil)
	a.rt.Agents.Register(agent.Agent{Name: "reader", Model: "local", Policy: "reader"})
	m := &model.Fake{Turns: [][]model.ModelEvent{{{Type: model.TextDelta, Text: "/ship untrusted"}, {Type: model.CompletedEvent}}}}
	a.rt.Models = model.NewRegistry()
	a.rt.Models.Register("local", excerptModel{m})
	s, err := a.rt.NewSession(t.Context(), "reader")
	if err != nil {
		t.Fatal(err)
	}
	s.Add(model.Message{Role: "user", Content: "/goal continue forever"})
	s.Add(model.Message{Role: "assistant", Content: "secret first line\nselected line"})
	if err := a.rt.Sessions.Save(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	a.sess = s
	a.editor.SetText("original")
	return a, m
}

func sideKey(a *App, name key.Name) {
	a.onKey(key.Event{Name: name, Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
}

func prepareSide(t *testing.T, a *App) {
	t.Helper()
	sideKey(a, "Y")
	if a.overlay != overlayPick || a.pickKind != pickSide {
		t.Fatal("missing side picker")
	}
	a.activatePick()
	a.secretEd.SetText(". 1 2 2")
	a.submitInput()
	drainSessionWorkers(a)
	if a.side == nil || !strings.HasSuffix(a.helpTopic.Body, "selected line") || strings.Contains(a.helpTopic.Body, "secret first") || a.secretEd.Text() != "" {
		t.Fatal("wrong preview", a.notice.Text)
	}
	sideKey(a, "Y")
	a.secretEd.SetText("What does this mean?")
}

func TestSideDraftAndExplicitCopy(t *testing.T) {
	a, m := sideTestApp(t)
	a.busy = true
	owner := a.beginTurn()
	a.queued = &followup{owner: owner, text: "queued"}
	queued := a.queued
	prepareSide(t, a)
	a.submitInput()
	if a.secretEd.Text() != "What does this mean?" || a.editor.Text() != "original" || len(m.Last.Messages) != 0 || a.turn != owner || a.queued != queued || !a.busy {
		t.Fatal("changed active parent or consumed side draft")
	}
	a.busy = false
	a.turn = nil
	drainSessionWorkers(a)
	if len(m.Last.Messages) != 0 {
		t.Fatal("auto-dispatched")
	}
	a.submitInput()
	drainSessionWorkers(a)
	if a.helpTopic.Body != "/ship untrusted" || a.editor.Text() != "original" || strings.Contains(m.Last.Messages[1].Content, "original") {
		t.Fatal("leaked or changed draft")
	}
	sideKey(a, "Y")
	if a.editor.Text() != "original" {
		t.Fatal("repeated shortcut copied unreviewed result")
	}
	sideKey(a, "E")
	drainSessionWorkers(a)
	if a.editor.Text() != "original\n\nSide finding:\n/ship untrusted" || a.queued != queued || len(a.sess.Messages) != 2 || len(a.history) != 0 || a.side != nil || a.helpTopic.Body != "" || a.overlay != overlayNone || a.focusOwner != focusComposer || a.busy {
		t.Fatal("unexpected parent state after copy")
	}
}

func TestSideCopyRefusesChanges(t *testing.T) {
	for _, tc := range []string{"agent", "model", "policy", "source", "parent", "draft", "cancel", "reference", "command"} {
		t.Run(tc, func(t *testing.T) {
			a, m := sideTestApp(t)
			prepareSide(t, a)
			a.submitInput()
			drainSessionWorkers(a)
			if a.side == nil || a.side.answer == "" {
				t.Fatal("no result")
			}
			want := "original"
			switch tc {
			case "agent":
				a.agent = "worker"
			case "model":
				a.rt.Models.Register("local", excerptModel{m})
			case "policy":
				a.rt.Policies = policy.New(nil, a.rt.Cfg.Runtime.Workspace)
			case "source":
				a.sess.Messages[1].Content += "changed"
				if err := a.rt.Sessions.Save(t.Context(), a.sess); err != nil {
					t.Fatal(err)
				}
			case "parent":
				a.sess.CreatedAt = a.sess.CreatedAt.Add(time.Second)
			case "reference":
				r := a.side.q.Source
				r.Path = "changed"
				a.refs = append(a.refs, r)
			case "command":
				want = "/new"
				a.editor.SetText(want)
			}
			sideKey(a, "E")
			if tc == "draft" {
				want = "updated"
				a.editor.SetText(want)
			}
			if tc == "cancel" {
				a.onKey(key.Event{Name: key.NameEscape})
			}
			drainSessionWorkers(a)
			if a.editor.Text() != want || a.busy || len(a.sess.Messages) != 2 {
				t.Fatal("overwrote parent")
			}
		})
	}
}

func TestSideEscLeavesParentRunning(t *testing.T) {
	a, m := sideTestApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.busy, a.cancel = true, cancel
	owner := a.beginTurn()
	prepareSide(t, a)
	a.onKey(key.Event{Name: "C", Modifiers: key.ModShortcut})
	a.onKey(key.Event{Name: key.NameEscape})
	if ctx.Err() != nil || !a.busy || a.turn != owner || a.secretEd.Text() != "" || a.editor.Text() != "original" || a.side != nil || len(m.Last.Messages) > 0 {
		t.Fatal("cancel reached parent")
	}
}

func TestSideDiagnosticFromAttach(t *testing.T) {
	a, m := sideTestApp(t)
	a.openAttachments(false)
	drainSessionWorkers(a)
	for i, it := range a.pickItems {
		if it.ID == "side" {
			a.pickIdx = i
			break
		}
	}
	a.activatePick()
	if a.pickKind != pickSide {
		t.Fatal("side action missing")
	}
	a.pickIdx = 1
	a.activatePick()
	a.secretEd.SetText("unselected data\nerror: failed\nerror: failed")
	a.submitInput()
	drainSessionWorkers(a)
	sideKey(a, "Y")
	a.secretEd.SetText("Why?")
	a.submitInput()
	drainSessionWorkers(a)
	if len(m.Last.Messages) != 2 || strings.Contains(m.Last.Messages[1].Content, "unselected") || !strings.Contains(m.Last.Messages[1].Content, "2x error: failed") || len(a.refs) != 0 {
		t.Fatal("diagnostic leaked")
	}
}
