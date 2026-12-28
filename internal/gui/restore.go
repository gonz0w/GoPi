package gui

import (
	"context"
	"fmt"

	"gioui.org/font"
	"gioui.org/layout"
)

func (a *App) restoreControls(gtx layout.Context, p *artifactPreview) layout.Dimensions {
	r := p.review
	if r.plan == nil || a.busy || r.source {
		return layout.Dimensions{}
	}
	if !r.confirming {
		return a.button(gtx, &r.restore, btnGhost, "Restore file…", a.pal.Sidebar, a.pal.Warning)
	}
	scope := fmt.Sprintf("Undo all shown edits to %s? Restore the text before this turn. The index stays intact.", r.files[r.index].last.Path)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 12, a.pal.Warning, scope, font.Medium, 0)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &r.decline, btnGhost, "Cancel", a.pal.Sidebar, a.pal.Fg)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &r.confirm, btnSoft, "Confirm restore", a.pal.Sidebar, a.pal.Danger)
				}))
		}))
}

func (a *App) confirmRestore(p *artifactPreview) {
	r := p.review
	if a.busy || a.preview != p || !r.confirming || r.plan == nil || p.viewer != a.agent || a.cards[p.card.id] != p.card || p.card.incomplete {
		return
	}
	rt, session, plan := a.rt, a.SessionID(), r.plan
	r.plan = nil
	r.confirming = false
	ctx, cancel := context.WithCancel(p.ctx)
	a.busy, a.cancel, a.status = true, cancel, "restoring"
	a.worker(func(context.Context) {
		ok, message := rt.ConfirmRestore(ctx, p.viewer, session, plan)
		a.post(func() {
			cancel()
			a.busy, a.cancelling, a.cancel, a.status = false, false, nil, "ready"
			if ok {
				a.announceSuccess(message)
			} else {
				a.announceWarning(message)
			}
			if session != a.SessionID() || rt != a.rt {
				return
			}
			file := r.files[r.index].last
			for _, card := range a.cards {
				if card.receipt.Kind == "file" && card.receipt.Reference == file.Path && card.receipt.Workspace == file.Workspace {
					card.state = "unchecked"
					a.checkCard(card)
				}
			}
			if a.preview == p {
				if ok {
					r.setDetail(reviewDetail{notice: message})
					p.list.Position = layout.Position{}
				} else {
					a.openReview(p.card, r.index, false)
				}
			}
		})
	})
}
