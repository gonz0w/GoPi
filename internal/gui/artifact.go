package gui

import (
	"context"
	"fmt"
	"image"
	"path/filepath"

	"forge/internal/event"
	"forge/internal/pack"
	"forge/internal/runtime"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
)

type artifactCard struct {
	changes                        []event.Event
	incomplete                     bool
	openBtn                        widget.Clickable
	receipt                        runtime.Artifact
	id, turn, title, state         string
	copyBtn, activityBtn, checkBtn widget.Clickable
}

func (a *App) addPackOutput(ev event.Event, data map[string]any) bool {
	name := stringValue(data, "workflow")
	if data["has_result"] != true || name == "" || ev.Source != "workflow/"+name || ev.RunID == "" {
		return false
	}
	a.recordCard(ev, runtime.Artifact{Kind: "pack result", Status: "draft", Reference: ev.RunID}, displayIdentifier(name))
	return true
}

func (a *App) addArtifact(ev event.Event) *artifactCard {
	receipt, ok := runtime.ArtifactFromEvent(ev)
	if !ok {
		return nil
	}
	title := receipt.Reference
	if receipt.Kind == "file" {
		title = filepath.Base(title)
	}
	if receipt.Kind == "verification" {
		title = fmt.Sprintf("%s · %d evidence records", title, receipt.Evidence)
	}
	if receipt.Kind == "checks" {
		if s := receipt.Checks; s != nil {
			title = checkCounts(receipt)
		} else if receipt.Evidence > 0 {
			title = fmt.Sprintf("%s · %d checks", title, receipt.Evidence)
		}
	}
	return a.recordCard(ev, receipt, title)
}

func (a *App) recordCard(ev event.Event, r runtime.Artifact, title string) *artifactCard {
	sessionID := a.SessionID()
	if sessionID == "" || ev.ID == "" || (ev.SessionID != sessionID && ev.ConversationSessionID != sessionID) {
		return nil
	}
	turn := ev.RunID
	if turn == "" {
		turn = ev.ID
	}
	if a.cards == nil {
		a.cards = map[string]*artifactCard{}
	}
	if a.cards[ev.ID] != nil {
		return nil
	}
	card := &artifactCard{id: ev.ID, receipt: r, title: title, turn: turn}
	if r.Kind == "file" {
		card.state = "unchecked"
	}
	a.cards[ev.ID] = card
	a.appendBlock(block{ID: "artifact:" + ev.ID, Kind: "artifact", Text: r.Reference, Title: title, RunID: turn, Completed: true, CompletedAt: ev.Timestamp, artifact: card})
	return card
}

func (a *App) checkCard(c *artifactCard) {
	if c.receipt.Kind != "file" || c.state == "checking" || a.cards[c.id] != c {
		return
	}
	c.state = "checking"
	a.checks = append(a.checks, c)
	a.nextCheck()
}

// Serialize reads and only publish into the card that scheduled the check.
func (a *App) nextCheck() {
	if a.checking || len(a.checks) == 0 {
		return
	}
	card := a.checks[0]
	a.checks = a.checks[1:]
	a.checking = true
	rt, viewer, receipt := a.rt, a.agent, card.receipt
	a.worker(func(ctx context.Context) {
		_, state := rt.ReadArtifact(ctx, viewer, receipt)
		a.post(func() {
			a.checking = false
			// A later explicit Open owns its own access result.
			if a.cards[card.id] == card && card.state == "checking" {
				card.state = state
			}
			a.nextCheck()
		})
	})
}

type cardPresentation struct {
	view                       pack.ArtifactView
	copyRef, activity, recheck bool
}

func (a *App) presentation(c *artifactCard) cardPresentation {
	if len(c.changes) > 0 {
		return cardPresentation{activity: true}
	}
	k := c.receipt.Kind
	if a.rt != nil {
		if v, ok := a.rt.Packs.ArtifactView(k); ok {
			return cardPresentation{view: v, copyRef: v.Allows("copy"), activity: v.Allows("activity"), recheck: k == "file" && v.Allows("recheck")}
		}
	}
	return cardPresentation{copyRef: true, activity: true, recheck: k == "file"}
}

func (a *App) cardHeading(gtx layout.Context, v pack.ArtifactView) layout.Dimensions {
	if v.Title == "" {
		return layout.Dimensions{}
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			kind := iconReport
			switch v.Icon {
			case "file":
				kind = iconFile
			case "list":
				kind = iconList
			}
			size := gtx.Dp(14)
			drawIconButtonGlyph(gtx, kind, a.pal.Accent, size)
			return layout.Dimensions{Size: image.Pt(size+gtx.Dp(6), size)}
		}), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 13, a.pal.Fg, v.Title, font.Medium, 2) }))
}

func (a *App) layoutArtifact(gtx layout.Context, c *artifactCard) layout.Dimensions {
	r := c.receipt
	p := a.presentation(c)
	if c.openBtn.Clicked(gtx) && a.cards[c.id] == c {
		if p.view.Viewer == "activity" {
			a.openInspectorForRun(c.turn)
		} else if len(c.changes) > 0 {
			a.openReview(c, 0, false)
		} else if r.Kind != "file" {
			a.openEvidence(c)
		} else {
			a.openPreview(c)
		}
	}
	if c.copyBtn.Clicked(gtx) && p.copyRef && a.cards[c.id] == c {
		a.copyText(r.Reference)
	}
	if c.activityBtn.Clicked(gtx) && p.activity && a.cards[c.id] == c {
		a.openInspectorForRun(c.turn)
	}
	if c.checkBtn.Clicked(gtx) && p.recheck && a.cards[c.id] == c {
		if a.preview != nil && a.preview.card == c {
			a.openPreview(c)
		} else {
			a.checkCard(c)
		}
	}
	status := r.Status
	col := a.statusColor(status)
	if status == "awaiting approval" {
		col = a.pal.Warning
	}
	if c.state != "" {
		status += " · " + c.state
		if c.state != "checking" && c.state != "matches recorded digest" {
			col = a.pal.Warning
		}
	}
	return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		macro := op.Record(gtx.Ops)
		dims := layout.UniformInset(14).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.cardHeading(gtx, p.view) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 11, a.pal.Muted, r.Kind+" · "+shortRunID(c.turn), font.Medium, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 15, a.pal.Fg, c.title, font.Medium, 2) })
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if r.Kind != "file" || r.Reference == c.title {
						return layout.Dimensions{}
					}
					return a.label(gtx, 12, a.pal.Secondary, r.Reference, font.Normal, 2)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 12, col, status, font.Medium, 2) }),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if len(c.changes) > 0 {
								return a.button(gtx, &c.openBtn, btnSoft, "Review changes", a.pal.Card, a.pal.Accent)
							}
							if p.view.Viewer == "activity" {
								return a.button(gtx, &c.openBtn, btnSoft, "Activity", a.pal.Card, a.pal.Accent)
							}
							if r.Kind != "file" {
								return a.button(gtx, &c.openBtn, btnSoft, "Details", a.pal.Card, a.pal.Accent)
							}
							return a.button(gtx, &c.openBtn, btnSoft, "Open", a.pal.Card, a.pal.Accent)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !p.copyRef {
								return layout.Dimensions{}
							}
							return a.button(gtx, &c.copyBtn, btnGhost, "Copy", a.pal.Card, a.pal.Fg)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !p.activity {
								return layout.Dimensions{}
							}
							return a.button(gtx, &c.activityBtn, btnGhost, "Activity", a.pal.Card, a.pal.Accent)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !p.recheck {
								return layout.Dimensions{}
							}
							return a.button(gtx, &c.checkBtn, btnGhost, "Recheck", a.pal.Card, a.pal.Accent)
						}),
					)
				}),
			)
		})
		call := macro.Stop()
		a.paintSurface(gtx, dims.Size, a.pal.Card, a.pal.Divider, 8)
		call.Add(gtx.Ops)
		return dims
	})
}
