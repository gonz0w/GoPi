package gui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/event"
	forgeruntime "forge/internal/runtime"
	"forge/internal/session"
	"forge/internal/store"
	"gioui.org/io/key"
)

func TestSessionTitlePrefersTitleThenFirstUser(t *testing.T) {
	s := session.New("worker", "model")
	s.Preview = "first prompt"
	if got := sessionTitle(s); got != "first prompt" {
		t.Fatalf("fallback title = %q", got)
	}
	s.Title = "  Named session  "
	if got := sessionTitle(s); got != "Named session" {
		t.Fatalf("typed title = %q", got)
	}
	s.Title, s.Preview = "", ""
	if got := sessionTitle(s); got != "New session" {
		t.Fatalf("empty title = %q", got)
	}
}

func TestFilterSessionsSearchesFieldsWithoutReordering(t *testing.T) {
	first := &session.Session{ID: "id-one", Title: "Release notes", Preview: "fix parser", Agent: "builder"}
	second := &session.Session{ID: "id-two", Title: "Review", Preview: "check auth", Agent: "auditor"}
	source := []*session.Session{first, second}
	tests := []struct {
		query string
		want  *session.Session
	}{
		{"release", first},
		{"parser", first},
		{"id-two", second},
		{"auditor", second},
	}
	for _, test := range tests {
		got := filterSessions(source, test.query)
		if len(got) != 1 || got[0] != test.want {
			t.Errorf("filterSessions(%q) = %#v", test.query, got)
		}
	}
	all := filterSessions(source, "")
	if len(all) != 2 || all[0] != first || all[1] != second || source[0] != first || source[1] != second {
		t.Fatalf("source order changed: source=%p,%p filtered=%p,%p", source[0], source[1], all[0], all[1])
	}
}

func TestSessionSearchEscapeClearsAndReturnsComposerFocus(t *testing.T) {
	a := &App{sessionSearch: true, focusOwner: focusSessionSearch}
	a.sessionEd.SetText("release")
	a.onKey(key.Event{Name: key.NameEscape, State: key.Press})
	if a.sessionSearch || a.sessionEd.Text() != "" || a.focusOwner != focusComposer || !a.focusDirty {
		t.Fatalf("search escape state: open=%v text=%q focus=%v dirty=%v", a.sessionSearch, a.sessionEd.Text(), a.focusOwner, a.focusDirty)
	}
}

func TestSessionCommandsRespectBusyGuard(t *testing.T) {
	a := &App{busy: true, sess: &session.Session{ID: "active"}}
	for _, command := range []string{"/rename blocked", "/pin", "/unpin", "/delete"} {
		if a.command(command) {
			t.Errorf("%s bypassed busy guard", command)
		}
	}
	if a.overlay != overlayNone || a.sess.Title != "" || a.sess.PinnedAt != nil {
		t.Fatalf("busy commands mutated state: %+v", a.sess)
	}
}

func TestDeleteRequiresMatchingSessionName(t *testing.T) {
	a := &App{
		sess:           &session.Session{ID: "active", Title: "Important"},
		overlay:        overlayInput,
		sessionAction:  "active",
		sessionConfirm: "Important",
	}
	a.submitSessionDelete("important")
	if a.overlay != overlayNone {
		t.Fatal("failed confirmation did not close")
	}
	if len(a.blocks) != 0 || !strings.Contains(a.notice.Text, "did not match") || a.notice.Tone != noticeWarning {
		t.Fatalf("failed confirmation feedback: blocks=%+v notice=%+v", a.blocks, a.notice)
	}
}

func TestSessionMutationCommandsRefreshActiveSession(t *testing.T) {
	a, st := sessionTestApp(t)
	active := &session.Session{ID: "active", Agent: "worker", Title: "Old", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := st.SaveSession(context.Background(), active); err != nil {
		t.Fatal(err)
	}
	a.sess = active
	a.sessions = []*session.Session{active}

	if !a.command(`/rename "New title"`) {
		t.Fatal("rename command was not handled")
	}
	drainSessionWorkers(a)
	if a.sess.Title != "New title" || len(a.sessions) != 1 || a.sessions[0].Title != "New title" {
		t.Fatalf("rename did not refresh active/list state: active=%+v list=%+v", a.sess, a.sessions)
	}

	if !a.command("/pin") {
		t.Fatal("pin command was not handled")
	}
	drainSessionWorkers(a)
	if a.sess.PinnedAt == nil || a.sessions[0].PinnedAt == nil {
		t.Fatalf("pin did not refresh active/list state: active=%+v list=%+v", a.sess, a.sessions)
	}

	if !a.command("/unpin") {
		t.Fatal("unpin command was not handled")
	}
	drainSessionWorkers(a)
	if a.sess.PinnedAt != nil || a.sessions[0].PinnedAt != nil {
		t.Fatalf("unpin did not refresh active/list state: active=%+v list=%+v", a.sess, a.sessions)
	}

	if !a.command("/delete") || a.overlay != overlayInput || a.inputKind != inputSessionDelete {
		t.Fatalf("delete command did not request confirmation: overlay=%v input=%v", a.overlay, a.inputKind)
	}
}

func TestActiveDeleteLoadsFirstRemainingOrCreatesSession(t *testing.T) {
	t.Run("first remaining", func(t *testing.T) {
		a, st := sessionTestApp(t)
		active := timedSession("active", time.Unix(30, 0))
		first := timedSession("first", time.Unix(20, 0))
		second := timedSession("second", time.Unix(10, 0))
		for _, s := range []*session.Session{active, second, first} {
			if err := st.SaveSession(context.Background(), s); err != nil {
				t.Fatal(err)
			}
		}
		a.sess = active
		a.sessions = []*session.Session{active, first, second}
		a.sessionAction, a.sessionConfirm = active.ID, sessionTitle(active)
		a.submitSessionDelete(a.sessionConfirm)
		drainSessionWorkers(a)
		if a.SessionID() != first.ID {
			t.Fatalf("active delete loaded %q, want first remaining %q", a.SessionID(), first.ID)
		}
	})

	t.Run("create when empty", func(t *testing.T) {
		a, st := sessionTestApp(t)
		active := timedSession("only", time.Unix(10, 0))
		if err := st.SaveSession(context.Background(), active); err != nil {
			t.Fatal(err)
		}
		a.sess = active
		a.sessions = []*session.Session{active}
		a.sessionAction, a.sessionConfirm = active.ID, sessionTitle(active)
		a.submitSessionDelete(a.sessionConfirm)
		drainSessionWorkers(a)
		if a.SessionID() == "" || a.SessionID() == active.ID || len(a.sessions) != 1 {
			t.Fatalf("active delete replacement = %q, sessions=%d", a.SessionID(), len(a.sessions))
		}
	})
}

func TestSidebarHasNoFrameDrivenSessionReload(t *testing.T) {
	source, err := os.ReadFile("chrome.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if strings.Contains(text, "reloadSessionsSoft") || strings.Contains(text, "reloadSessions()") {
		t.Fatal("sidebar rendering contains a synchronous or frame-driven session reload")
	}
}

func sessionTestApp(t *testing.T) (*App, *store.Memory) {
	t.Helper()
	st := store.NewMemory()
	agents := agent.NewRegistry()
	agents.Register(agent.Agent{Name: "worker", Model: "model"})
	rt := &forgeruntime.Runtime{
		Cfg:      config.Defaults(),
		Events:   event.NewBus(),
		Store:    st,
		Sessions: session.NewManager(st),
		Agents:   agents,
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &App{rt: rt, agent: "worker", ctx: ctx, cancelAll: cancel, jobs: make(chan func(), 32)}, st
}

func timedSession(id string, updated time.Time) *session.Session {
	return &session.Session{ID: id, Agent: "worker", CreatedAt: updated, UpdatedAt: updated}
}

func drainSessionWorkers(a *App) {
	for i := 0; i < 4; i++ {
		a.workers.Wait()
		a.drain()
	}
}
