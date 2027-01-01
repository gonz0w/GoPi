package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/project"
	"forge/internal/runtime"
	"forge/internal/session"
	"gioui.org/io/key"
)

func TestDraftKeyboardSwapAndReorder(t *testing.T) {
	a := queueApp(t)
	open := func() { a.onKey(key.Event{Name: "D", Modifiers: key.ModShortcut | key.ModShift}) }
	enter := func() { a.onKey(key.Event{Name: key.NameEnter}) }
	down := func() { a.onKey(key.Event{Name: key.NameDownArrow}) }
	for _, text := range []string{"first", "/ship"} {
		a.editor.SetText(text)
		open()
		enter()
		if a.editor.Text() != "" || a.overlay != overlayNone {
			t.Fatal("stash failed")
		}
	}
	open()
	enter()
	down()
	enter()
	if a.pickIdx != 1 || a.drafts[ownerOf(a.sess)][0].text != "/ship" {
		t.Fatal("move down")
	}
	enter()
	down()
	enter()
	if a.pickIdx != 0 || a.drafts[ownerOf(a.sess)][0].text != "first" {
		t.Fatal("move up")
	}
	enter()
	a.editor.SetText("newer text")
	enter()
	if a.editor.Text() != "first" || a.drafts[ownerOf(a.sess)][0].text != "newer text" {
		t.Fatal("swap overwrote a newer draft")
	}
	a.editor.SetText("edited")
	open()
	down()
	enter()
	enter()
	if a.editor.Text() != "newer text" || a.drafts[ownerOf(a.sess)][0].text != "edited" {
		t.Fatal("edit lost")
	}
	open()
	down()
	down()
	enter()
	down()
	down()
	enter()
	if len(a.drafts[ownerOf(a.sess)]) != 1 || a.queued != nil || len(a.sess.Messages)+len(a.sess.History)+len(a.history) != 0 {
		t.Fatal("unexpected dispatch, history or discard")
	}
}

func TestDraftLimits(t *testing.T) {
	a := queueApp(t)
	for i := range maxWindowDrafts {
		if i%maxSessionDrafts == 0 {
			a.sess = session.New("worker", "model")
		}
		a.editor.SetText(strings.Repeat("x", maxDraftBytes))
		if !a.changeDraft("stash", 0) {
			t.Fatal(i)
		}
		if i%maxSessionDrafts == maxSessionDrafts-1 {
			a.editor.SetText("keep")
			if a.changeDraft("stash", 0) || a.editor.Text() != "keep" || !a.changeDraft("restore", 0) || a.drafts[ownerOf(a.sess)][0].text != "keep" {
				t.Fatal("full stash swap")
			}
		}
	}
	a.sess = session.New("worker", "model")
	a.editor.SetText("keep")
	if a.changeDraft("stash", 0) || a.editor.Text() != "keep" {
		t.Fatal("window limit")
	}
	a.drafts = nil
	large := strings.Repeat("α", maxDraftBytes/2+1)
	a.editor.SetText(large)
	if a.changeDraft("stash", 0) || a.editor.Text() != large {
		t.Fatal("byte limit")
	}
}

func TestDraftSessionOwnership(t *testing.T) {
	a := queueApp(t)
	first := a.sess
	second := session.New("worker", "model")
	a.editor.SetText("unfinished")
	a.switchSession(second)
	drainSessionWorkers(a)
	if a.editor.Text() != "" || a.changeDraft("restore", 0) {
		t.Fatal("cross-session draft")
	}
	reload := *first
	a.switchSession(&reload)
	drainSessionWorkers(a)
	defer func() { a.unsub() }()
	if a.editor.Text() != "" || !a.changeDraft("restore", 0) || a.editor.Text() != "unfinished" {
		t.Fatal("reload lost draft or restored automatically")
	}
	a.changeDraft("stash", 0)
	reload.CreatedAt = reload.CreatedAt.Add(time.Second)
	if a.changeDraft("restore", 0) {
		t.Fatal("reused ID took an old draft")
	}
	reload.CreatedAt = first.CreatedAt
	if err := a.rt.Sessions.Save(t.Context(), &reload); err != nil {
		t.Fatal(err)
	}
	a.sessionAction, a.sessionConfirm = reload.ID, sessionTitle(&reload)
	a.submitSessionDelete(a.sessionConfirm)
	drainSessionWorkers(a)
	if len(a.drafts) != 0 {
		t.Fatal("retained deleted session drafts")
	}
}

func TestDraftAttachmentRequiresFreshPermission(t *testing.T) {
	for _, tc := range []string{"changed", "denied"} {
		t.Run(tc, func(t *testing.T) {
			a, _ := artifactFixture(t, "file.txt", []byte("original"))
			a.rt.Models = model.NewRegistry()
			a.rt.Models.Register("", excerptModel{&model.Fake{}})
			ref, err := a.rt.PinAttachment(t.Context(), a.agent, runtime.Attachment{Kind: "file", Path: "file.txt", Label: "file.txt"})
			if err != nil {
				t.Fatal(err)
			}
			a.refs = []runtime.Attachment{ref}
			a.editor.SetText("inspect")
			if !a.changeDraft("stash", 0) || len(a.refs) != 0 {
				t.Fatal("stash")
			}
			if tc == "changed" {
				if err := os.WriteFile(filepath.Join(a.rt.Cfg.Runtime.Workspace, "file.txt"), []byte("different"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				p := a.rt.Cfg.Policies["reader"]
				p.Filesystem.Read = nil
				a.rt.Cfg.Policies["reader"] = p
			}
			if !a.changeDraft("restore", 0) || len(a.refs) != 1 || a.refs[0] != ref {
				t.Fatal("lost pinned reference")
			}
			a.submitEditor()
			drainSessionWorkers(a)
			if !strings.Contains(a.notice.Text, tc) || a.editor.Text() != "inspect" || len(a.refs) != 1 || len(a.sess.Messages) > 0 {
				t.Fatal(a.notice.Text)
			}
		})
	}
}

func TestDraftsNeverDrain(t *testing.T) {
	a := queueApp(t)
	a.submit("start")
	ticket := a.turn
	for _, text := range []string{"/ship", "stashed"} {
		a.editor.SetText(text)
		if !a.changeDraft("stash", 0) {
			t.Fatal("stash during run")
		}
	}
	a.editor.SetText("armed")
	a.queuePrompt()
	a.editor.SetText("newer")
	drainSessionWorkers(a)
	a.finishTurn(ticket, false, false)
	a.rt.Models.Register("model", &model.Fake{})
	a.apply(event.New(event.WorkflowCompleted, "workflow/build", "replay", a.SessionID(), nil))
	drainSessionWorkers(a)
	if len(a.sess.Messages) != 4 || a.sess.Messages[2].Content != "armed" || len(a.drafts[ownerOf(a.sess)]) != 2 || a.editor.Text() != "newer" {
		t.Fatal("replayed or lost draft")
	}
	restarted := queueApp(t)
	restarted.sess = a.sess
	if restarted.changeDraft("restore", 0) {
		t.Fatal("draft survived restart")
	}
}

func TestDraftsDuringApproval(t *testing.T) {
	a := queueApp(t)
	ctx := t.Context()
	if err := project.Init(a.rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	svc, err := a.rt.PlanningService(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.rt.Planning.Close()
	if _, err = svc.StartProject(ctx, planning.StartProjectInput{Name: "example"}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveBrief(ctx, planning.BriefInput{Body: "Review this brief"}); err != nil {
		t.Fatal(err)
	}
	owner := a.beginTurn()
	a.busy = true
	a.editor.SetText("later")
	a.changeDraft("stash", 0)
	a.editor.SetText("queued")
	a.queuePrompt()
	a.busy = false
	a.finishTurn(owner, false, false)
	drainSessionWorkers(a)
	if a.queued == nil || a.queued.paused != "Project decision pending" || len(a.sess.Messages) != 0 || !a.changeDraft("restore", 0) || a.editor.Text() != "later" {
		t.Fatal("approval wait changed draft or sent follow-up")
	}
}

func TestRestoredDraftQueueExclusions(t *testing.T) {
	a := queueApp(t)
	a.busy = true
	owner := a.beginTurn()
	for _, draft := range []composerDraft{
		{text: "/ship"},
		{text: "inspect", refs: []runtime.Attachment{{Kind: "file", Path: "source.go"}}},
	} {
		a.setDraft(draft)
		if !a.changeDraft("stash", 0) || !a.changeDraft("restore", 0) {
			t.Fatal("round trip")
		}
		a.queuePrompt()
		if a.queued != nil || a.editor.Text() != draft.text || len(a.refs) != len(draft.refs) {
			t.Fatal("armed a command or attachment")
		}
	}
	a.busy = false
	a.finishTurn(owner, false, false)
	if len(a.sess.Messages) != 0 {
		t.Fatal("unexpected send")
	}
}

func TestDraftSurvivesFollowupPause(t *testing.T) {
	for _, stop := range []bool{true, false} {
		a := queueApp(t)
		a.busy = true
		owner := a.beginTurn()
		a.editor.SetText("queued")
		a.queuePrompt()
		a.editor.SetText("saved")
		a.changeDraft("stash", 0)
		a.editor.SetText("newer")
		if !stop {
			a.rt.Models.Register("model", &model.Fake{})
		}
		a.busy = false
		a.finishTurn(owner, false, stop)
		a.finishTurn(owner, false, false)
		drainSessionWorkers(a)
		if a.queued == nil || a.queued.paused == "" || a.editor.Text() != "newer" || a.drafts[ownerOf(a.sess)][0].text != "saved" || len(a.sess.Messages) != 0 {
			t.Fatal("pause lost draft or sent follow-up")
		}
	}
}

func TestNewSessionKeepsUnsentDrafts(t *testing.T) {
	a := queueApp(t)
	defer func() {
		if a.unsub != nil {
			a.unsub()
		}
	}()
	first := a.SessionID()
	a.editor.SetText("unfinished")
	for range 2 {
		a.newSessionAsync()
		drainSessionWorkers(a)
		stored, err := a.rt.LoadSession(t.Context(), first)
		if err != nil {
			t.Fatal("pruned draft owner", err)
		}
		if len(stored.Messages)+len(stored.History) != 0 || stored.PinnedAt != nil {
			t.Fatal("persisted draft or pin")
		}
	}
	a.loadSessionID(first)
	drainSessionWorkers(a)
	if !a.changeDraft("restore", 0) || a.editor.Text() != "unfinished" {
		t.Fatal("lost unsent draft")
	}
}
