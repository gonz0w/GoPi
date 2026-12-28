package gui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"forge/internal/event"
	"forge/internal/runtime"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type reviewFile struct {
	events      []event.Event
	first, last runtime.Change
	choose      widget.Clickable
}
type turnReview struct {
	plan                      *runtime.RestorePlan
	restore, confirm, decline widget.Clickable
	confirming                bool
	lineButtons               map[diffPosition]*widget.Clickable
	files                     []*reviewFile
	index                     int
	tree                      widget.List
	detail                    reviewDetail
	copy, mode                widget.Clickable
	source, copying           bool
	toggles                   []widget.Clickable
	folded                    []bool
	rows                      []reviewLine
}
type reviewLine struct {
	pos    diffPosition
	text   string
	toggle int
}

func (a *App) addChange(ev event.Event) {
	c, ok := runtime.ChangeFromEvent(ev)
	if !ok || a.SessionID() == "" || (ev.SessionID != a.SessionID() && ev.ConversationSessionID != a.SessionID()) {
		return
	}
	id := "review:" + ev.RunID
	card := a.cards[id]
	if card == nil {
		entry := ev
		entry.ID = id
		card = a.recordCard(entry, runtime.Artifact{Kind: "review", Status: "Recorded", Reference: ev.RunID}, "Turn changes")
		if card == nil {
			return
		}
	}
	for _, old := range card.changes {
		if old.ID == ev.ID {
			return
		}
	}
	if a.preview != nil && a.preview.card == card {
		a.closePreview()
	}
	if len(card.changes) >= 128 {
		card.incomplete = true
	} else {
		card.changes = append(card.changes, ev)
	}
	if c.Kind == "summary" {
		card.incomplete = true
	}
	if card.incomplete {
		card.receipt.Status = "Incomplete evidence"
	} else {
		card.receipt.Status = fmt.Sprintf("%d file records", len(card.changes))
		if len(card.changes) == 1 {
			card.receipt.Status = "1 file record"
		}
	}
}

func reviewFiles(events []event.Event) []*reviewFile {
	byPath := map[string]*reviewFile{}
	var files []*reviewFile
	for _, ev := range events {
		c, ok := runtime.ChangeFromEvent(ev)
		if !ok || c.Kind == "summary" {
			continue
		}
		f := byPath[c.Path]
		if f == nil {
			f = &reviewFile{first: c}
			byPath[c.Path] = f
			files = append(files, f)
		}
		f.events = append(f.events, ev)
		f.last = c
	}
	slices.SortFunc(files, func(a, b *reviewFile) int { return strings.Compare(a.last.Path, b.last.Path) })
	return files
}

func (a *App) openReview(c *artifactCard, index int, copying bool) {
	if c == nil || a.cards[c.id] != c {
		return
	}
	files := reviewFiles(c.changes)
	if index < 0 || index >= max(1, len(files)) {
		return
	}
	a.releasePreview()
	ctx, cancel := context.WithCancel(a.ctx)
	r := &turnReview{files: files, index: index, copying: copying}
	r.tree.Axis = layout.Vertical
	r.tree.Position.First = index
	r.detail.notice = "Checking access…"
	p := &artifactPreview{card: c, viewer: a.agent, ctx: ctx, cancel: cancel, review: r}
	p.list.Axis = layout.Vertical
	a.preview = p
	a.syncPreview()
	a.nextPreview()
}

func (a *App) loadReview(p *artifactPreview) {
	r := p.review
	if len(r.files) == 0 {
		r.detail.notice = "No file evidence available. The operation may have failed or access was limited."
		return
	}
	f := r.files[r.index]
	a.previewLoading = true
	rt := a.rt
	incomplete := p.card.incomplete
	session := a.SessionID()
	a.worker(func(context.Context) {
		before, after, state := rt.ReadTurnChange(p.ctx, p.viewer, f.events)
		d := reviewDetail{notice: changeNotice(state)}
		var plan *runtime.RestorePlan
		if state == "available" && p.ctx.Err() == nil {
			d = unifiedReview(f.last.Path, before, after, f.first.Kind == "addition")
			if !incomplete && len(f.events) == 1 && d.patch != "" {
				plan = rt.PrepareRestore(p.ctx, p.viewer, session, f.events[0])
			}
			if incomplete {
				d.notice = "Incomplete turn. Showing recorded edits only. " + d.notice
				d.patch = ""
			}
		}
		a.post(func() {
			a.previewLoading = false
			if a.preview != p {
				a.nextPreview()
				return
			}
			if p.ctx.Err() != nil || p.viewer != a.agent || a.cards[p.card.id] != p.card {
				a.closePreview()
				return
			}
			r.plan = plan
			r.setDetail(d)
			if r.copying && d.patch != "" {
				a.clipText = d.patch
				a.announceSuccess("Patch copied")
			}
			r.copying = false
		})
	})
}

func changeNotice(state string) string {
	switch state {
	case "uncertain":
		return "Workspace change. Ownership is uncertain. No turn patch."
	case "binary":
		return "Binary content has no text diff."
	case "redacted":
		return "Sensitive content withheld."
	case "partial commit":
		return "Only part of the operation completed. Patch unavailable."
	case "too large":
		return "File exceeds the review limit. No partial patch."
	case "baseline expired":
		return "Prior text expired or the app restarted. Patch unavailable."
	case "incomplete":
		return "Too many writes for one review."
	case "changed", "missing", "inaccessible":
		return previewNotice(state)
	default:
		return "Change details unavailable."
	}
}

func (r *turnReview) setDetail(d reviewDetail) {
	r.lineButtons = make(map[diffPosition]*widget.Clickable)
	r.detail = d
	r.toggles = make([]widget.Clickable, len(d.hunks))
	r.folded = make([]bool, len(d.hunks))
	r.rebuild()
}
func (r *turnReview) rebuild() {
	r.rows = nil
	if r.source {
		for _, s := range r.detail.source {
			r.rows = append(r.rows, reviewLine{text: strings.TrimSuffix(s, "\n"), toggle: -1})
		}
		return
	}
	for i, h := range r.detail.hunks {
		r.rows = append(r.rows, reviewLine{text: h.header, toggle: i})
		if !r.folded[i] {
			r.rows = append(r.rows, h.reviewLines()...)
		}
	}
}
func (a *App) reviewKey(k key.Name) bool {
	p := a.preview
	r := p.review
	switch k {
	case key.NameUpArrow:
		a.openReview(p.card, r.index-1, false)
	case key.NameDownArrow:
		a.openReview(p.card, r.index+1, false)
	case key.NameRightArrow, key.NameLeftArrow:
		if r.confirming {
			return true
		}
		if r.detail.source != nil {
			r.source = k == key.NameRightArrow
			r.rebuild()
			p.list.Position = layout.Position{}
		}
	default:
		return false
	}
	return true
}

func (a *App) layoutReview(gtx layout.Context, p *artifactPreview) layout.Dimensions {
	r := p.review
	if r.plan != nil && !a.busy && r.restore.Clicked(gtx) {
		r.confirming = true
		r.source = false
		clear(r.folded)
		r.rebuild()
		p.list.Position = layout.Position{}
	}
	if r.confirming && r.decline.Clicked(gtx) {
		r.confirming = false
	}
	if r.confirming && r.confirm.Clicked(gtx) {
		a.confirmRestore(p)
		return layout.Dimensions{}
	}
	if r.copy.Clicked(gtx) && r.detail.patch != "" {
		a.openReview(p.card, r.index, true)
		return layout.Dimensions{}
	}
	if r.mode.Clicked(gtx) {
		r.source = !r.source
		r.rebuild()
		p.list.Position = layout.Position{}
	}
	for i := range r.toggles {
		if r.toggles[i].Clicked(gtx) {
			r.folded[i] = !r.folded[i]
			r.rebuild()
		}
	}
	return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 14, a.pal.Fg, shortRunID(p.card.turn), font.Medium, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &p.close, btnGhost, "Close", a.pal.Sidebar, a.pal.Accent)
					}))
			}),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y/3, gtx.Dp(140))
				return material.List(a.th, &r.tree).Layout(gtx, len(r.files), func(gtx layout.Context, i int) layout.Dimensions {
					f := r.files[i]
					if f.choose.Clicked(gtx) {
						a.openReview(p.card, i, false)
					}
					return f.choose.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						dir, name := filepath.Split(f.last.Path)
						prefix := ""
						if dir != "" {
							prefix = "    "
							if i == 0 || filepath.Dir(r.files[i-1].last.Path) != filepath.Dir(f.last.Path) {
								prefix = dir + "\n    "
							}
						}
						col := a.pal.Secondary
						if i == r.index {
							col = a.pal.Accent
							name = "› " + name
						}
						return layout.UniformInset(4).Layout(gtx, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 13, col, prefix+name, font.Medium, 3) })
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(r.files) == 0 {
					return layout.Dimensions{}
				}
				f := r.files[r.index]
				kind := "Turn · " + f.first.Kind
				if f.last.After == "" {
					kind = "Workspace · " + f.last.Kind
				}
				if f.last.From != "" {
					kind += " from " + f.last.From
				}
				return a.label(gtx, 11, a.pal.Secondary, fmt.Sprintf("%s · Git [%s] → [%s]", kind, f.first.Prior, f.last.Current), font.Normal, 3)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if r.confirming {
					return layout.Dimensions{}
				}
				if r.detail.patch != "" && !r.source {
					return a.label(gtx, 11, a.pal.Secondary, "Select lines to attach feedback", font.Normal, 1)
				}
				if r.detail.notice == "" {
					return layout.Dimensions{}
				}
				return a.label(gtx, 12, a.pal.Secondary, r.detail.notice, font.Normal, 5)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if r.confirming {
					return layout.Dimensions{}
				}
				if r.detail.source == nil {
					return layout.Dimensions{}
				}
				label := "Source"
				if r.source {
					label = "Diff"
				}
				return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if len(r.detail.hunks) == 0 {
								return layout.Dimensions{}
							}
							return a.label(gtx, 13, a.pal.Fg, fmt.Sprintf("+%d −%d", r.detail.added, r.detail.removed), font.Medium, 2)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return a.button(gtx, &r.mode, btnGhost, label, a.pal.Sidebar, a.pal.Fg)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if r.detail.patch == "" {
								return layout.Dimensions{}
							}
							return a.button(gtx, &r.copy, btnSoft, "Copy patch", a.pal.Sidebar, a.pal.Accent)
						}))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.restoreControls(gtx, p) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return material.List(a.th, &p.list).Layout(gtx, len(r.rows), func(gtx layout.Context, i int) layout.Dimensions {
					row := r.rows[i]
					if row.toggle >= 0 {
						mark := "− "
						if r.folded[row.toggle] {
							mark = "+ "
						}
						return a.button(gtx, &r.toggles[row.toggle], btnGhost, mark+row.text, a.pal.Sidebar, a.pal.Accent)
					}
					col := a.pal.Fg
					if !r.source && strings.HasPrefix(row.text, "+") {
						col = a.pal.Success
					}
					if !r.source && strings.HasPrefix(row.text, "-") {
						col = a.pal.Danger
					}
					label := material.Body1(a.th, row.text)
					label.Color, label.TextSize, label.Font.Typeface = col, 13, "Go Mono"
					gtx.Constraints.Min.Y = gtx.Dp(18)
					if row.pos.Line > 0 && r.detail.patch != "" && !r.confirming {
						return a.layoutDiffLine(gtx, p, row, label)
					}
					return label.Layout(gtx)
				})
			}))
	})
}
