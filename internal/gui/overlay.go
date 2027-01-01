package gui

import (
	"image"
	"strings"
	"time"

	uilayout "forge/internal/layout"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func (a *App) layoutOverlay(gtx layout.Context) {
	progress := a.motionProgress(gtx, a.overlayAt, true)
	drawer := a.overlay == overlayInspector || a.overlay == overlaySessions
	for a.scrimClick.Clicked(gtx) {
		if drawer {
			a.closeOverlay()
			return
		}
	}
	a.scrimClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = gtx.Constraints.Max
		opacity := paint.PushOpacity(gtx.Ops, progress)
		defer opacity.Pop()
		paint.FillShape(gtx.Ops, a.pal.Scrim, clip.Rect{Max: gtx.Constraints.Max}.Op())
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	if drawer {
		side, width := layout.E, gtx.Dp(420)
		if a.overlay == overlaySessions {
			side, width = layout.W, gtx.Dp(320)
		}
		side.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(min(width, gtx.Constraints.Max.X), gtx.Constraints.Max.Y))
			if a.overlay == overlaySessions {
				return a.layoutSidebar(gtx, uilayout.Node{})
			}
			return a.layoutInspectorSurface(gtx)
		})
		return
	}
	maxW := gtx.Dp(560)
	if maxW > gtx.Constraints.Max.X-gtx.Dp(48) {
		maxW = gtx.Constraints.Max.X - gtx.Dp(48)
	}
	if maxW < gtx.Dp(280) {
		maxW = gtx.Constraints.Max.X
	}
	maxH := gtx.Constraints.Max.Y * 3 / 4

	offset := op.Offset(image.Pt(0, int(float32(gtx.Dp(7))*(1-progress)))).Push(gtx.Ops)
	defer offset.Pop()
	opacity := paint.PushOpacity(gtx.Ops, progress)
	defer opacity.Pop()
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = maxW
		gtx.Constraints.Max.Y = maxH
		gtx.Constraints.Min.X = maxW
		minH := gtx.Dp(280)
		if a.overlay == overlayInput {
			minH = gtx.Dp(0)
		}
		if minH > maxH {
			minH = maxH
		}
		gtx.Constraints.Min.Y = minH
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(14), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			switch a.overlay {
			case overlayInference:
				return a.layoutInference(gtx)
			case overlayInput:
				return a.layoutInputModal(gtx)
			case overlayHelp, overlayDetail:
				return a.layoutHelpModal(gtx)

			default:
				return a.layoutPickModal(gtx)
			}
		})
		call := macro.Stop()
		radius := a.theme.Semantic.Radii.Large
		if radius <= 0 {
			radius = 14
		}
		rr := gtx.Dp(unit.Dp(radius))
		paint.FillShape(gtx.Ops, a.pal.Modal, clip.RRect{Rect: image.Rectangle{Max: dims.Size}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
		call.Add(gtx.Ops)
		return dims
	})
}

func (a *App) layoutPickModal(gtx layout.Context) layout.Dimensions {
	if a.pickKind == pickAttachment && a.pickFilter != a.attach.query {
		a.searchAttachments()
	}
	items := a.filteredPicks()
	if a.pickIdx >= len(items) {
		a.pickIdx = len(items) - 1
	}
	if a.pickIdx < 0 {
		a.pickIdx = 0
	}
	a.ensureClicks(&a.pickClicks, len(items))
	for i := range items {
		if i < len(a.pickClicks) && a.pickClicks[i].Clicked(gtx) {
			a.pickIdx = i
			a.activatePick()
		}
	}
	footer := "↑↓ move  ·  pgup/pgdn page  ·  enter  ·  esc  ·  type to filter"
	if a.pickKind == pickSwitchProject {
		footer = "↑↓ move  ·  enter to confirm  ·  esc to stay"
	}
	if a.pickKind == pickView {
		if h := actionHelp(a.pview.spec); h != "" {
			footer = h + "  ·  esc"
		}
	}
	title := a.pickTitle
	if a.pickFilter != "" {
		title += "  ·  " + a.pickFilter
	}
	var ch []layout.FlexChild
	ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return a.label(gtx, 16, a.pal.Accent, title, font.Medium, 1)
	}))
	ch = append(ch, layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout))
	ch = append(ch, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		if len(items) == 0 {
			label := "(empty)"
			if a.pickKind == pickView && a.pview.spec.Empty != "" {
				label = a.pview.spec.Empty
			}
			return a.label(gtx, 13, a.pal.Muted, label, font.Normal, 3)
		}
		return material.List(a.th, &a.pickList).Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
			return a.pickRow(gtx, items[i], i)
		})
	}))
	ch = append(ch, layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout))
	ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return a.label(gtx, 11, a.pal.Muted, footer, font.Normal, 2)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
}

func (a *App) pickRow(gtx layout.Context, it pickItem, i int) layout.Dimensions {
	sel := i == a.pickIdx
	statusChanged := it.PreviousStatus != "" && gtx.Now.Before(it.HighlightUntil)
	if statusChanged {
		gtx.Execute(op.InvalidateCmd{At: it.HighlightUntil})
	}
	return a.pickClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			fg, sub := a.pal.Fg, a.pal.Muted
			desc := it.Desc
			if statusChanged {
				desc = it.PreviousStatus + " -> " + it.Status + "  " + it.ID
				sub = a.pal.Success
			}
			w := font.Normal
			if sel {
				fg, w = a.pal.OnSelected, font.Medium
				if !statusChanged && it.Status == "" {
					sub = mix(a.pal.OnSelected, a.pal.Selected, 0.35)
				}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 14, fg, it.Title, w, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if desc == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lines := 1
						if a.pickKind == pickSwitchProject || a.pickKind == pickAttention {
							lines = 0
						}
						return a.label(gtx, 12, sub, desc, font.Normal, lines)
					})
				}),
			)
		})
		call := macro.Stop()
		bg := a.pal.Modal
		if sel {
			bg = a.pal.Selected
		} else if a.pickClicks[i].Hovered() {
			bg = mix(a.pal.Modal, a.pal.Fg, 0.08)
		}
		if statusChanged {
			bg = mix(bg, a.pal.Success, 0.18)
		}
		rr := gtx.Dp(8)
		paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}
	})
}

func (a *App) layoutInputModal(gtx layout.Context) layout.Dimensions {
	for {
		ev, ok := a.secretEd.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			a.submitInput()
		}
	}
	title := "Connect"
	switch a.inputKind {
	case inputSide:
		title = "Side question · local only · 2 KiB"
		if a.busy {
			title = "Parent busy · press Enter when idle"
		}
	case inputQuote:
		title = "Quote an answer · current session " + a.SessionID()
	case inputDiagnostic:
		title = "Private diagnostic paste · up to 1 MiB"
	case inputProjectPath:
		title = "Open project"
	case inputViewField:
		title = a.pview.spec.Title
		if title == "" {
			title = "Add"
		}
	case inputSessionRename:
		title = "Rename session"
	case inputSessionDelete:
		title = "Delete " + a.sessionConfirm
	}
	ed := material.Editor(a.th, &a.secretEd, a.inputPrompt)
	ed.Color = a.pal.Fg
	ed.HintColor = a.pal.Muted
	ed.SelectionColor = mix(a.pal.Accent, a.pal.Bg, 0.6)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 16, a.pal.Accent, title, font.Medium, 1)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.fieldBox(gtx, a.pal.Modal, a.pal.Modal, gtx.Focused(&a.secretEd), func(gtx layout.Context) layout.Dimensions {
				if a.inputKind == inputDiagnostic || a.inputKind == inputSide {
					gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(200))
				}
				return ed.Layout(gtx)
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 11, a.pal.Muted, "enter confirm  ·  esc cancel", font.Normal, 1)
		}),
	)
}

func (a *App) layoutHelpModal(gtx layout.Context) layout.Dimensions {
	t := a.helpTopic
	title := t.Title
	if title == "" {
		title = t.ID
	}
	body := material.Body1(a.th, t.Body)
	body.Color = a.pal.Fg
	body.TextSize = 13
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 16, a.pal.Accent, title, font.Medium, 1)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(a.th, &a.helpList).Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return body.Layout(gtx)
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s := a.side; s != nil && !s.pending {
				if s.answer != "" {
					if s.copyFinding.Clicked(gtx) {
						a.copySideFinding(s)
					}
					return a.button(gtx, &s.copyFinding, btnSoft, "Append to draft · Cmd/Ctrl-Shift-E", a.pal.Modal, a.pal.Accent)
				}
				if s.write.Clicked(gtx) {
					a.sideAction()
				}
				return a.button(gtx, &s.write, btnSoft, "Write question · Cmd/Ctrl-Shift-Y", a.pal.Modal, a.pal.Accent)
			}
			footer := "esc back"
			if a.side != nil {
				footer = "Esc to cancel"
			}
			return a.label(gtx, 11, a.pal.Muted, footer, font.Normal, 2)
		}),
	)
}

func (a *App) activatePick() {
	items := a.filteredPicks()
	if a.pickIdx < 0 || a.pickIdx >= len(items) {
		return
	}
	it := items[a.pickIdx]
	if a.pickKind == pickSide {
		a.openExcerptInput(it.ID)
		return
	}
	if a.pickKind == pickAttention {
		a.attentionAction(it.ID, time.Now())
		return
	}
	if a.pickKind == pickSessionAction && it.ID == "attention" {
		a.openAttention(a.sessionAction, time.Now())
		return
	}
	if a.pickKind == pickDraft || a.pickKind == pickDraftAction {
		a.pickDraftItem(it)
		return
	}
	if a.pickKind == pickAttachment {
		a.pickAttachment(it)
		return
	}
	if a.pickKind == pickCommand {
		if spec, ok := a.findCommand(it.ID); ok {
			a.closeOverlay()
			a.insertCommand(spec)
		}
		return
	}
	if a.pickKind == pickHelp && it.ID == "commands" {
		a.showHelpTopic(a.commandHelpTopic())
		return
	}
	if a.pickKind == pickView {
		if act, ok := a.pview.spec.ActionByKey("enter"); ok {
			a.dispatchViewAction(act)
			return
		}
	}
	if a.pickBlockedWhileBusy() {
		return
	}
	a.picked(it)
}

func (a *App) submitInput() {
	if a.side != nil {
		a.submitSideInput()
		return
	}
	if a.inputKind == inputSide {
		return
	}
	if a.inputKind == inputQuote || a.inputKind == inputDiagnostic {
		a.previewExcerpt(a.inputKind, a.secretEd.Text())
		return
	}
	val := strings.TrimSpace(a.secretEd.Text())
	if a.inputKind == inputViewField && a.busyReject("pack mutation") {
		return
	}
	if (a.inputKind == inputSessionRename || a.inputKind == inputSessionDelete) && a.busyReject("session action") {
		return
	}
	a.secretEd.SetText("")
	switch a.inputKind {
	case inputProjectPath:
		a.confirmProject(val)
	case inputWorkspace:
		a.workspaceInput(val)
	case inputBaseURL:
		a.flow.baseURL = val
		a.afterAuth()
	case inputCommand:
		a.flow.auth.Command = val
		a.loadModels()
	case inputViewField:
		if a.pview.formI < len(a.pview.form) {
			f := a.pview.form[a.pview.formI]
			a.pview.values[f.Name] = val
			a.pview.formI++
		}
		a.promptViewField()
	case inputSessionRename:
		a.renameSession(a.sessionAction, val)
	case inputSessionDelete:
		a.submitSessionDelete(val)
	default:
		a.flow.secret = val
		a.loadModels()
	}
}
