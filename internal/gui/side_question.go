package gui

import (
	"context"
	"slices"
	"strings"
	"time"

	"forge/internal/help"
	"forge/internal/runtime"

	"gioui.org/widget"
)

// A dialog owns its own cancellation and never takes the parent's turn ticket.
type sideDialog struct {
	rt                 *runtime.Runtime
	q                  runtime.SideQuestion
	ctx                context.Context
	cancel             context.CancelFunc
	pending            bool
	answer             string
	write, copyFinding widget.Clickable
}

func (a *App) sideCurrent(s *sideDialog) bool {
	if s != a.side || s.ctx.Err() != nil {
		return false
	}
	owner := draftOwner{s.q.ParentID, s.q.CreatedAt.UTC()}
	if a.rt != s.rt || ownerOf(a.sess) != owner || a.agent != s.q.Viewer ||
		a.rt.Models == nil || a.rt.Models.Revision() != s.q.ModelRevision {
		a.closeOverlay()
		a.announceWarning("Parent or model changed. Start a new side question.")
		return false
	}
	return true
}

func (a *App) sidePage(title, body string) {
	a.helpList.Position.First = 0
	a.helpList.Position.Offset = 0
	a.showHelpTopic(help.Topic{ID: "side", Title: title, Body: body})
}

func (a *App) sideAction() {
	s := a.side
	if s == nil {
		if a.overlay != overlayNone {
			return
		}
		if a.rt == nil || a.rt.Models == nil || a.SessionID() == "" || a.feedback != nil || (a.busy && a.turn == nil) {
			a.announceWarning("Side questions require an open chat and local model. Finish pending changes first.")
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		q := runtime.SideQuestion{
			Viewer: a.agent, ParentID: a.SessionID(), CreatedAt: a.sess.CreatedAt,
			ModelRevision: a.rt.Models.Revision(),
		}
		a.side = &sideDialog{rt: a.rt, ctx: ctx, cancel: cancel, q: q}
		a.openPick(pickSide, "Read-only side question", []pickItem{
			{ID: "quote", Title: "Select an answer passage", Desc: "Current session or exact session ID"},
			{ID: "paste", Title: "Preview a diagnostic", Desc: "Only the excerpt goes to the local model"},
		})
		return
	}
	if !a.sideCurrent(s) || s.pending || a.overlay != overlayHelp || s.answer != "" {
		return
	}
	a.secretEd = widget.Editor{Submit: true}
	a.openInput(inputSide, "Ask once about the selected excerpt", false)
	a.secretEd.SetText(s.q.Text)
}

func (a *App) submitSideInput() {
	s := a.side
	if s == nil || !a.sideCurrent(s) || s.pending {
		return
	}
	kind, raw := a.inputKind, a.secretEd.Text()
	if kind == inputSide {
		if a.busy {
			return
		}
		s.q.Text = raw
	} else if kind != inputQuote && kind != inputDiagnostic {
		return
	}
	a.secretEd = widget.Editor{SingleLine: true, Submit: true}
	s.pending = true
	q := s.q
	if kind == inputSide {
		a.sidePage("Side question", "Waiting for one local answer. Esc cancels only this question.")
	} else {
		a.sidePage("Side question", "Checking local context…")
	}
	a.worker(func(context.Context) {
		if kind == inputSide {
			answer, err := s.rt.AskSide(s.ctx, q)
			a.post(func() {
				if !a.sideCurrent(s) {
					return
				}
				s.pending = false
				if err != nil {
					a.sidePage("Question not answered", err.Error())
					return
				}
				s.answer = answer
				a.sidePage("Review finding · draft unchanged", answer)
			})
			return
		}
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		ref, body, err := previewSource(ctx, s.rt, q.Viewer, q.ParentID, kind, raw)
		a.post(func() {
			if !a.sideCurrent(s) {
				return
			}
			if err != nil {
				a.closeOverlay()
				a.announceWarning(err.Error())
				return
			}
			s.pending = false
			s.q.Source = ref
			a.sidePage("Review the selected excerpt", body)
		})
	})
}

func (a *App) copySideFinding(s *sideDialog) {
	if !a.sideCurrent(s) || a.overlay != overlayHelp || s.pending || s.answer == "" {
		return
	}
	draft := a.currentDraft()
	if a.busy || a.feedback != nil || strings.HasPrefix(strings.TrimSpace(draft.text), "/") {
		a.sidePage("Finish the parent run or command first", s.answer)
		return
	}
	text := draft.text
	if text != "" {
		text += "\n\n"
	}
	text += "Side finding:\n" + s.answer
	if len(text) > maxDraftBytes {
		a.sidePage("Draft would exceed 16 KiB", s.answer)
		return
	}
	s.pending = true
	q := s.q
	a.worker(func(context.Context) {
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		err := s.rt.CheckSideCopy(ctx, q, text, draft.refs)
		a.post(func() {
			if !a.sideCurrent(s) {
				return
			}
			if err != nil || a.busy || a.feedback != nil || a.editor.Text() != draft.text || !slices.Equal(a.refs, draft.refs) {
				a.closeOverlay()
				a.announceWarning("Cannot copy. Check the draft, budget and source access.")
				return
			}
			a.closeOverlay()
			a.setDraft(composerDraft{text: text, refs: draft.refs})
		})
	})
}
