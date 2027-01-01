package gui

import (
	"context"
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"forge/internal/event"
	uilayout "forge/internal/layout"
	"forge/internal/runtime"
	"forge/internal/session"

	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

func TestAttentionReplayAndDisconnect(t *testing.T) {
	a, st := sessionTestApp(t)
	s := timedSession("parent", time.Now())
	if err := st.SaveSession(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	start := event.New(event.AgentStarted, "agent/worker", "run", s.ID, nil)
	if err := st.SaveEvent(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, _ := a.attention.status(s.ID, time.Now().Add(48*time.Hour))
		if got.state != want {
			t.Fatalf("want %s, got %+v", want, got)
		}
	}
	drain := func() {
		t.Helper()
		select {
		case job := <-a.jobs:
			job()
		case <-time.After(3 * time.Second):
			t.Fatal("no activity update")
		}
	}
	check(unknown)
	a.watchActivity()
	defer func() { a.cancelAll(); a.attention.unsubscribe(); a.workers.Wait() }()
	drain()
	check(stale)
	for _, step := range []struct {
		typ, state string
		data       any
	}{
		{event.ModelRetry, waiting, nil},
		{event.ModelReqCompleted, running, nil},
		{event.ErrorEvent, failure, map[string]string{"error": context.Canceled.Error()}},
		{event.AgentStarted, running, nil},
		{event.AgentCompleted, unread, map[string]string{"status": "complete"}},
	} {
		ev := event.New(step.typ, "agent/worker", "run", s.ID, step.data)
		a.rt.Events.Publish(ev)
		drain()
		check(step.state)
		if step.typ == event.ErrorEvent && a.attention.rows[s.ID].shown.reason != "Run interrupted" {
			t.Fatal("missing interruption")
		}
	}
	a.rt.Events.Publish(start)
	drain()
	check(unread)
	a.readCompletion(s.ID)
	check(complete)
	a.attention.unsubscribe()
	drain()
	check(disconnected)
}

func TestAttentionChildFocusAndCleanup(t *testing.T) {
	a, _ := sessionTestApp(t)
	now := time.Now()
	a.sess = timedSession("current", now)
	parent := timedSession("parent", now)
	parent.PinnedAt = &now
	a.sessions = []*session.Session{parent, a.sess}
	a.sessionSearch = true
	a.sessionEd.SetText("par")
	a.editor.SetText("unsent")
	a.overlay = overlaySessions
	a.requestFocus(focusSessionSearch)
	record := func(ev event.Event) {
		root, o := observeActivity(a.rt, ev, false)
		a.recordObservation(root, o, true)
	}
	child := event.ToConversation(event.New(event.PolicyDenied, "tool/private", "deadbeef", "child", map[string]string{"prompt": "private draft"}), parent.ID)
	record(child)
	record(event.New(event.ErrorEvent, "graph/test", "graph", parent.ID, nil))
	a.onKey(key.Event{Name: "J", Modifiers: key.ModShortcut | key.ModShift})
	if a.attention.cursor != parent.ID || a.pickKind != pickAttention || a.focusOwner != focusOverlay || a.pickItems[0].Title != "Child · Blocked" || !strings.Contains(a.pickItems[0].Desc, "Tool access denied") || !strings.Contains(a.pickItems[0].Desc, "deadbeef") || strings.Contains(fmt.Sprint(a.pickItems), "private") {
		t.Fatalf("detail %+v", a.pickItems)
	}
	a.onKey(key.Event{Name: key.NameEscape})
	if a.focusOwner != focusSessionSearch || a.overlay != overlaySessions || !a.sessionSearch || a.sessionEd.Text() != "par" || a.editor.Text() != "unsent" || a.SessionID() != "current" || a.sessions[0] != parent || parent.PinnedAt == nil {
		t.Fatal("attention changed the user's context")
	}
	done := event.New(event.GraphCompleted, "graph/test", "graph", parent.ID, nil)
	done.Timestamp = now.Add(time.Second)
	record(done)
	record(child)
	row := a.attention.rows[parent.ID]
	if len(row.children) != 0 || row.shown.state != unread {
		t.Fatalf("removed child returned: %+v", row)
	}
}

func TestAttentionSnoozeAndReceipts(t *testing.T) {
	a, fixture := artifactFixture(t, "file.txt", nil)
	r, _ := runtime.ArtifactFromEvent(fixture)
	r.Kind, r.Status, r.Digest = "validation", "awaiting approval", ""
	now := time.Now()
	id := a.SessionID()
	a.sessions = []*session.Session{a.sess}
	record := func(ev event.Event) {
		root, o := observeActivity(a.rt, ev, false)
		a.recordObservation(root, o, true)
	}
	wake := event.New(event.ArtifactRecorded, "runtime/artifact", "turn", id, r)
	wake.Timestamp = now.Add(time.Second)
	retry := event.New(event.ModelRetry, "agent/worker", "turn", id, nil)
	retry.Timestamp = now.Add(-time.Second)
	record(retry)
	a.nextAttention(now)
	a.attentionAction("snooze", now)
	row := a.attention.rows[id]
	record(retry)
	if !row.until.Equal(now.Add(snoozeDuration)) {
		t.Fatal("duplicate woke session")
	}
	if o, until := a.attention.status(id, row.until); !until.IsZero() || o.state != waiting {
		t.Fatal("expiry changed run state")
	}
	foreign := wake
	foreign.Source = "other"
	record(foreign)
	if row.until.IsZero() {
		t.Fatal("accepted foreign source")
	}
	record(wake)
	if !row.until.IsZero() || row.shown.state != decision {
		t.Fatalf("decision: %+v", row)
	}
	a.openAttention(id, wake.Timestamp)
	failed := event.New(event.AgentCompleted, "agent/worker", "turn", id, map[string]string{"status": "failed"})
	failed.Timestamp = now.Add(2 * time.Second)
	record(failed)
	a.attentionAction("snooze", failed.Timestamp)
	if !row.until.IsZero() || row.shown.state != failure {
		t.Fatal("stale action hid failure")
	}
	a.openAttention(id, failed.Timestamp)
	a.attentionAction("snooze", failed.Timestamp)
	if row.until.IsZero() {
		t.Fatal("missing snooze")
	}
	failed.ID = "second"
	failed.Timestamp = now.Add(3 * time.Second)
	record(failed)
	if !row.until.IsZero() {
		t.Fatal("failure did not wake")
	}
}

func BenchmarkAttentionSidebar(b *testing.B) {
	for _, active := range []bool{false, true} {
		b.Run(fmt.Sprintf("activity=%t", active), func(b *testing.B) {
			a := &App{th: material.NewTheme()}
			a.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
			a.sessList.Axis = layout.Vertical
			now := time.Now()
			for i := range 2000 {
				id := fmt.Sprintf("session-%04d", i)
				s := timedSession(id, now)
				s.Title = id
				a.sessions = append(a.sessions, s)
				if active {
					a.recordObservation(id, observation{id: id, at: now, child: "worker", state: blocked}, true)
				}
			}
			var ops op.Ops
			var router input.Router
			frame := func() {
				ops.Reset()
				a.layoutSidebar(layout.Context{Ops: &ops, Source: router.Source(), Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(320, 640))}, uilayout.Node{})
				router.Frame(&ops)
			}
			frame()
			b.ReportAllocs()
			for b.Loop() {
				frame()
			}
		})
	}
}

func TestAttentionPendingValidationReplay(t *testing.T) {
	a, fixture := artifactFixture(t, "report.md", nil)
	r, _ := runtime.ArtifactFromEvent(fixture)
	r.Kind, r.Status, r.Digest = "validation", "awaiting approval", ""
	for _, history := range []bool{false, true} {
		for _, progress := range []string{event.ModelReqCompleted, event.ModelRetry} {
			var row sessionActivity
			for i, ev := range []event.Event{
				event.New(event.ArtifactRecorded, "runtime/artifact", "turn", a.SessionID(), r),
				event.New(progress, "model/local", "turn", a.SessionID(), nil),
				event.New(event.AgentCompleted, "agent/reader", "turn", a.SessionID(), map[string]string{"status": "complete"}),
				event.New(event.ErrorEvent, "agent/reader", "turn", a.SessionID(), nil),
			} {
				ev.Timestamp = fixture.Timestamp.Add(time.Duration(i) * time.Second)
				_, o := observeActivity(a.rt, ev, history)
				row.update(o, false)
				want := decision
				if ev.Type == event.ErrorEvent {
					want = failure
				}
				if row.shown.state != want {
					t.Errorf("history=%t progress=%s after %s got %s, want %s", history, progress, ev.Type, row.shown.state, want)
				}
			}
		}
	}
}

func TestAttentionGraphCleanupScope(t *testing.T) {
	child := observation{id: "child", child: "worker", parent: "A", state: failure, seq: 1}
	done := observation{id: "done", kind: event.GraphCompleted, run: "B", state: complete, seq: 2}
	for _, events := range [][]observation{{child, done}, {done, child}} {
		var row sessionActivity
		for _, o := range events {
			row.update(o, false)
		}
		if row.shown != child {
			t.Errorf("graph B hid graph A failure after %v", events)
		}
	}
}
