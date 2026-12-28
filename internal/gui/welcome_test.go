package gui

import (
	"slices"
	"testing"
	"time"

	"forge/internal/session"
	"gioui.org/io/key"
)

func TestStartChoices(t *testing.T) {
	a, _ := sessionTestApp(t)
	a.sess = &session.Session{ID: "active", Title: "Active"}
	a.sessions = []*session.Session{a.sess, {ID: "child", ParentSessionID: "active", Title: "Subtask"}, {ID: "empty"}}
	check := func(connected bool, want ...int) {
		t.Helper()
		got, hint := a.startChoices(connected)
		if !slices.Equal(got, want) || hint == "" {
			t.Fatalf("choices %v, hint %q, want %v", got, hint, want)
		}
	}
	check(false, startConnect)
	check(true, startInit)
	a.ui.initialized = true
	check(true)
	a.sessions = append(a.sessions, &session.Session{ID: "previous", Preview: "Explain the project"})
	check(true, startResume)
	check(false, startConnect, startResume)
}

func TestStarterKeyboardDoesNotSubmit(t *testing.T) {
	a, _ := sessionTestApp(t)
	for _, item := range taskStarts[startExplain:] {
		a.editor.SetText("")
		a.onKey(key.Event{Name: "J", Modifiers: key.ModShortcut})
		if a.pickKind != pickStart || a.focusOwner != focusOverlay {
			t.Fatal("keyboard chooser")
		}
		for i := 0; i < len(a.pickItems) && a.pickItems[a.pickIdx].ID != item.ID; i++ {
			a.onKey(key.Event{Name: key.NameDownArrow})
		}
		a.onKey(key.Event{Name: key.NameReturn})
		if a.editor.Text() != item.Desc || a.focusOwner != focusComposer || a.busy || len(a.blocks) != 0 || a.overlay != overlayNone {
			t.Fatal(item.ID)
		}
		a.startTaskAction("explain")
		a.startTaskAction("resume")
		if a.editor.Text() != item.Desc || a.overlay != overlayNone {
			t.Fatal("draft overwritten")
		}
	}
}

func TestContinueRequiresChoice(t *testing.T) {
	a, st := sessionTestApp(t)
	a.rt.Cfg.Runtime.Workspace = t.TempDir()
	a.sess = timedSession("current", time.Now())
	prev := timedSession("previous", time.Now().Add(-time.Hour))
	prev.Title = "Task"
	if err := st.SaveSession(t.Context(), prev); err != nil {
		t.Fatal(err)
	}
	a.sessions = []*session.Session{a.sess, prev}
	a.startTaskAction("resume")
	if a.pickKind != pickSession || len(a.pickItems) != 1 || a.sess.ID != "current" {
		t.Fatal("missing explicit choice")
	}
	a.activatePick()
	drainSessionWorkers(a)
	if a.unsub != nil {
		defer a.unsub()
	}
	if a.sess.ID != "previous" || a.busy || a.overlay != overlayNone {
		t.Fatal("failed to resume")
	}
}

func TestSessionDateGroups(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 30, 0, 0, time.Local)
	s := timedSession("s", now)
	if sessionGroup(s, now) != "Today" {
		t.Fatal("today")
	}
	s.UpdatedAt = time.Time{}
	s.CreatedAt = now.Add(-time.Hour)
	if sessionGroup(s, now) != "Yesterday" {
		t.Fatal("year boundary")
	}
	s.CreatedAt = now.AddDate(0, 0, -2)
	if sessionGroup(s, now) != "Dec 30, 2025" {
		t.Fatal("older date")
	}
	s.PinnedAt = &now
	if sessionGroup(s, now) != "Pinned" {
		t.Fatal("pin precedence")
	}
	a := App{sessions: []*session.Session{s}}
	a.sessionEd.SetText("unmatched")
	if len(a.visibleSessions()) != 0 {
		t.Fatal("unexpected search match")
	}
	a.sessionEd.SetText("")
	if len(a.visibleSessions()) != 1 {
		t.Fatal("empty search")
	}
}
