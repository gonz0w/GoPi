package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"forge/internal/event"
	"forge/internal/runtime"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type diffPosition struct {
	Hunk string `json:"hunk"`
	Side string `json:"side"`
	Line int    `json:"line"`
}

func (h patchHunk) reviewLines() []reviewLine {
	old, next := h.oldStart, h.newStart
	var lines []reviewLine
	for _, text := range h.lines {
		row := reviewLine{text: text, toggle: -1}
		switch text[0] {
		case '-':
			row.pos = diffPosition{h.header, "old", old}
			old++
		case '+', ' ':
			row.pos = diffPosition{h.header, "new", next}
			next++
			if text[0] == ' ' {
				old++
			}
		}
		lines = append(lines, row)
	}
	return lines
}

type feedbackRef struct {
	diffPosition
	Path     string `json:"path"`
	Revision string `json:"sha256"`
	Before   string `json:"prior_sha256,omitempty"`
	events   []event.Event
	card     *artifactCard
	count    int
}
type feedbackDraft struct {
	refs            []feedbackRef
	viewer, session string
	selected        int
	cancel          context.CancelFunc
}

func (a *App) clearFeedback() {
	if d := a.feedback; d != nil && d.cancel != nil {
		d.cancel()
	}
	a.feedback = nil
}

func (a *App) removeFeedback(i int) {
	d := a.feedback
	a.clearFeedback()
	if len(d.refs) > 1 {
		d.refs = slices.Delete(d.refs, i, i+1)
		d.selected = min(i, len(d.refs)-1)
		d.cancel = nil
		a.feedback = d
	}
}

func (a *App) feedbackIndex(c *artifactCard, path string, pos diffPosition) int {
	if a.feedback != nil {
		for i, ref := range a.feedback.refs {
			if ref.card == c && ref.Path == path && ref.diffPosition == pos {
				return i
			}
		}
	}
	return -1
}

func (a *App) toggleFeedback(p *artifactPreview, pos diffPosition) {
	if len(a.refs) > 0 {
		a.announceWarning("Remove chat attachments before selecting lines.")
		return
	}
	r := p.review
	if a.preview != p || r.detail.patch == "" || r.source || pos.Line <= 0 {
		return
	}
	f := r.files[r.index]
	if i := a.feedbackIndex(p.card, f.last.Path, pos); i >= 0 {
		a.removeFeedback(i)
		return
	}
	d := a.feedback
	if d == nil {
		d = &feedbackDraft{viewer: p.viewer, session: a.SessionID()}
	}
	if d.viewer != p.viewer || d.session != a.SessionID() || d.cancel != nil || len(d.refs) >= 4 {
		a.announceWarning("Remove pending feedback before adding more lines")
		return
	}
	d.refs = append(d.refs, feedbackRef{diffPosition: pos, Path: f.last.Path, Revision: f.last.After, Before: f.first.Before, events: f.events, card: p.card, count: len(p.card.changes)})
	d.selected = len(d.refs) - 1
	a.feedback = d
	a.announceInfo("Line attached. Add your comment in chat.")
}

func (a *App) layoutDiffLine(gtx layout.Context, p *artifactPreview, row reviewLine, label material.LabelStyle) layout.Dimensions {
	r := p.review
	b := r.lineButtons[row.pos]
	if b == nil {
		b = new(widget.Clickable)
		r.lineButtons[row.pos] = b
	}
	if b.Clicked(gtx) {
		a.toggleFeedback(p, row.pos)
	}
	selected := a.feedbackIndex(p.card, r.files[r.index].last.Path, row.pos) >= 0
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				num := fmt.Sprint(row.pos.Line)
				col := a.pal.Muted
				if selected {
					num = "✓" + num
					col = a.pal.Accent
				}
				return layout.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Dp(38)
					return a.label(gtx, 11, col, num, font.Medium, 1)
				})
			}),
			layout.Flexed(1, label.Layout))
	})
}

func (a *App) layoutFeedback(gtx layout.Context) layout.Dimensions {
	d := a.feedback
	if a.feedbackRemove.Clicked(gtx) {
		a.removeFeedback(d.selected)
		return layout.Dimensions{}
	}
	if a.feedbackNext.Clicked(gtx) {
		d.selected = (d.selected + 1) % len(d.refs)
	}
	ref := d.refs[d.selected]
	title := fmt.Sprintf("%d/%d · %s · %s %d · %.8s", d.selected+1, len(d.refs), ref.Path, ref.Side, ref.Line, ref.Revision)
	if d.cancel != nil {
		title = "Checking feedback…"
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 12, a.pal.Accent, title, font.Medium, 2)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(d.refs) == 1 {
				return layout.Dimensions{}
			}
			return a.button(gtx, &a.feedbackNext, btnGhost, "Next", a.pal.Bg, a.pal.Fg)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.button(gtx, &a.feedbackRemove, btnGhost, "Remove", a.pal.Bg, a.pal.Fg)
		}))
}

// Only coordinates cross into the prompt. Neither source nor the prior sample
// is an instruction. Reconstruct the same hunk under current permissions.
func feedbackPrompt(ctx context.Context, rt *runtime.Runtime, viewer, text string, refs []feedbackRef) (string, string) {
	for _, ref := range refs {
		before, after, state := rt.ReadTurnChange(ctx, viewer, ref.events)
		if state != "available" {
			return "", changeNotice(state)
		}
		first, _ := runtime.ChangeFromEvent(ref.events[0])
		last, _ := runtime.ChangeFromEvent(ref.events[len(ref.events)-1])
		valid := false
		if last.Path == ref.Path && last.After == ref.Revision && first.Before == ref.Before {
			for _, h := range unifiedReview(ref.Path, before, after, first.Kind == "addition").hunks {
				if h.header != ref.Hunk {
					continue
				}
				for _, line := range h.reviewLines() {
					if line.pos == ref.diffPosition {
						valid = true
						break
					}
				}
			}
		}
		if !valid {
			return "", "Review line changed. Select it again."
		}
	}
	raw, err := json.Marshal(refs)
	if err != nil || len(raw) > 4096 {
		return "", "Feedback references exceed 4 KiB. Remove a line."
	}
	return text + "\n\nReview references (file data)\n" + string(raw), ""
}

func (a *App) currentFeedback(d *feedbackDraft) bool {
	if a.feedback != d || d.session != a.SessionID() || d.viewer != a.agent {
		return false
	}
	for _, ref := range d.refs {
		if a.cards[ref.card.id] != ref.card || ref.card.incomplete || len(ref.card.changes) != ref.count {
			return false
		}
	}
	return true
}

func (a *App) sendFeedback(text string) {
	d := a.feedback
	if d.cancel != nil || a.busyReject("feedback") {
		return
	}
	if text == "" || len(text) > 4096 || strings.HasPrefix(text, "/") {
		a.announceWarning("Enter a comment up to 4 KiB or remove feedback before a command")
		return
	}
	if !a.currentFeedback(d) {
		a.announceWarning("Review changed. Remove stale references and select again.")
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	d.cancel = cancel
	rt, viewer, refs := a.rt, a.agent, slices.Clone(d.refs)
	a.worker(func(context.Context) {
		prompt, warning := feedbackPrompt(ctx, rt, viewer, text, refs)
		a.post(func() {
			if ctx.Err() != nil || a.feedback != d {
				return
			}
			cancel()
			d.cancel = nil
			if warning != "" {
				a.announceWarning(warning)
				return
			}
			if !a.currentFeedback(d) || a.rt != rt || a.busy || strings.TrimSpace(a.editor.Text()) != text {
				a.announceWarning("Review or draft changed. Check before sending.")
				return
			}
			a.recordInput(text)
			if a.submit(prompt) {
				a.editor.SetText("")
				a.clearFeedback()
			}
		})
	})
}
