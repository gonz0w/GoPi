package gui

import (
	"context"
	"strings"
	"unicode/utf8"

	"forge/internal/runtime"
	"forge/internal/session"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
)

// Each completion owns one ticket. Event replay cannot complete a ticket.
type turnTicket struct {
	rt      *runtime.Runtime
	sess    *session.Session
	viewer  string
	mode    runtime.PromptMode
	version uint64
}
type followup struct {
	owner         *turnTicket
	text, paused  string
	edit, discard widget.Clickable
}

func (a *App) beginTurn() *turnTicket {
	t := &turnTicket{rt: a.rt, sess: a.sess, viewer: a.agent, mode: a.promptMode}
	if a.rt != nil && a.rt.Models != nil {
		t.version = a.rt.Models.Revision()
	}
	a.turn = t
	return t
}

func (a *App) queuePrompt() {
	text := strings.TrimSpace(a.editor.Text())
	if !a.busy || a.cancelling || a.turn == nil || a.turn.sess == nil || a.turn.sess != a.sess || a.queued != nil {
		a.announceWarning("Cannot queue another follow-up. Edit or cancel the pending one.")
		return
	}
	if text == "" || strings.HasPrefix(text, "/") || a.feedback != nil || len(a.refs) > 0 {
		a.announceWarning("Queue a plain chat message without commands or attachments.")
		return
	}
	a.queued = &followup{owner: a.turn, text: text}
	a.editor.SetText("")
	a.histIdx = -1
	a.requestFocus(focusComposer)
}

func (a *App) editFollowup(q *followup) {
	if q != a.queued || a.sess == nil || ownerOf(a.sess) != ownerOf(q.owner.sess) || a.rt != q.owner.rt {
		return
	}
	if a.editor.Text() != "" || a.feedback != nil || len(a.refs) > 0 {
		a.announceWarning("Clear the current draft before editing the follow-up.")
		return
	}
	a.queued = nil
	a.histIdx = -1
	a.editor.SetText(q.text)
	end := utf8.RuneCountInString(q.text)
	a.editor.SetCaret(end, end)
	a.requestFocus(focusComposer)
}

func (a *App) finishTurn(t *turnTicket, failed, stopped bool) {
	if t == nil || a.turn != t {
		return
	}
	a.turn = nil
	q := a.queued
	if q == nil || q.owner != t || q.paused != "" {
		return
	}
	switch {
	case stopped:
		q.paused = "Run stopped"
	case failed:
		q.paused = "Run failed"
	case a.sess != t.sess || a.rt != t.rt:
		q.paused = "Session changed"
	case a.agent != t.viewer || a.promptMode != t.mode:
		q.paused = "Agent or mode changed"
	case a.rt.Models == nil || a.rt.Models.Revision() != t.version:
		q.paused = "Model changed"
	default:
		ctx, cancel := context.WithCancel(a.ctx)
		a.busy, a.cancel, a.status = true, cancel, "checking follow-up"
		a.worker(func(context.Context) {
			prepared, reason := t.rt.CheckFollowup(ctx, t.sess, t.viewer, q.text, t.version)
			a.post(func() {
				stopped := ctx.Err() != nil || a.cancelling
				a.busy, a.cancel, a.cancelling, a.status = false, nil, false, "ready"
				if a.queued != q {
					cancel()
					a.reloadSessionsAsync()
					return
				}
				switch {
				case stopped:
					q.paused = "Run stopped"
				case reason != "":
					q.paused = reason
				case a.sess != t.sess || a.rt != t.rt || a.agent != t.viewer || a.promptMode != t.mode || a.rt.Models.Revision() != t.version:
					q.paused = "Session, agent or model changed"
				default:
					a.queued = nil
					a.recordInput(q.text)
					a.submitContext(prepared, cancel, q.text)
					return
				}
				cancel()
				a.reloadSessionsAsync()
			})
		})
	}
}

func (a *App) layoutFollowup(gtx layout.Context) layout.Dimensions {
	q := a.queued
	if q == nil {
		return layout.Dimensions{}
	}
	same := q.owner.rt == a.rt && ownerOf(q.owner.sess) == ownerOf(a.sess)
	if q.discard.Clicked(gtx) {
		a.queued = nil
		return layout.Dimensions{}
	}
	if q.edit.Clicked(gtx) {
		a.editFollowup(q)
	}
	label, body := "Queued", inspectorText(q.text)
	if q.paused != "" {
		label = "Paused · " + q.paused + " · Edit to resend"
	}
	if !same {
		label = "Paused · return to the original session"
		body = ""
	}
	return layout.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, a.pal.Accent, label, font.Medium, 2)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 13, a.pal.Fg, body, font.Normal, 2) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !same {
							return layout.Dimensions{}
						}
						return a.button(gtx, &q.edit, btnGhost, "Edit", a.pal.Bg, a.pal.Accent)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &q.discard, btnGhost, "Cancel", a.pal.Bg, a.pal.Fg)
					}))
			}))
	})
}
