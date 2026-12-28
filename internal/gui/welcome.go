package gui

import (
	"path/filepath"
	"strings"

	"forge/internal/session"

	"gioui.org/font"
	"gioui.org/layout"
)

const (
	startConnect = iota
	startInit
	startResume
	startExplain
	startPlan
	startReview
	startFix
)

var taskStarts = [...]pickItem{
	{ID: "connect", Title: "Connect model", Desc: "Choose a provider and model"},
	{ID: "init", Title: "Initialize project", Desc: "Create .forge in this folder"},
	{ID: "resume", Title: "Continue previous task", Desc: "Choose a saved session to open here"},
	{ID: "explain", Title: "Explain code", Desc: "Explain how this code works and point to the relevant files. Start with "},
	{ID: "plan", Title: "Plan a feature", Desc: "Plan the following feature. Include tests and tradeoffs. Wait for my approval before editing.\n\n"},
	{ID: "review", Title: "Review changes", Desc: "Review the current changes for correctness, regressions and missing tests. Report findings with file references."},
	{ID: "fix", Title: "Fix a bug", Desc: "Reproduce this bug, add a regression test and fix it.\n\nExpected behavior: \nActual behavior: "},
}

func (a *App) resumable(s *session.Session) bool {
	return s != nil && s.ParentSessionID == "" && s.ID != "" && (a.sess == nil || s.ID != a.sess.ID) && (strings.TrimSpace(s.Title) != "" || strings.TrimSpace(s.FirstUser()) != "")
}

func (a *App) startChoices(connected bool) ([]int, string) {
	var choices []int
	hint := "Choose a starter or write your own prompt."
	if !connected {
		choices = append(choices, startConnect)
		hint = "Connect a model to send prompts. You can draft one now."
	} else if !a.ui.initialized {
		choices = append(choices, startInit)
		hint = "Create .forge in this folder to enable project workflows."
	}
	for _, s := range a.sessions {
		if a.resumable(s) {
			choices = append(choices, startResume)
			break
		}
	}
	if len(choices) == 0 {
		hint = "No saved tasks yet. Write a prompt to begin."
	}
	return choices, hint
}

func (a *App) startTaskPick() {
	choices, _ := a.startChoices(a.rt.ConnectionStatus().Model != "")
	var items []pickItem
	for _, i := range append(choices, startExplain, startPlan, startReview, startFix) {
		items = append(items, taskStarts[i])
	}
	a.openPick(pickStart, "Start a task", items)
}

func (a *App) startTaskAction(id string) {
	if a.busy || a.hasChat() {
		return
	}
	switch id {
	case "connect":
		a.command("/connect")
	case "init":
		if !a.ui.initialized && a.rt.ConnectionStatus().Model != "" {
			a.command("/init")
		}
	case "resume":
		if a.editor.Text() != "" {
			a.announceWarning("Clear the draft before opening a saved task")
			return
		}
		var items []pickItem
		for _, s := range a.sessions {
			if a.resumable(s) {
				items = append(items, pickItem{ID: s.ID, Title: sessionTitle(s), Desc: sessionTime(s).Format("Jan 2, 2006 15:04") + " · " + s.Agent})
			}
		}
		if len(items) > 0 {
			a.openPick(pickSession, "Open a saved task in "+filepath.Base(a.rt.Cfg.Runtime.Workspace), items)
		}
	default:
		for _, item := range taskStarts[startExplain:] {
			if item.ID != id {
				continue
			}
			if a.editor.Text() != "" {
				a.announceWarning("Clear the draft before choosing a starter")
				a.requestFocus(focusComposer)
				return
			}
			a.editor.SetText(item.Desc)
			end := len([]rune(item.Desc))
			a.editor.SetCaret(end, end)
			a.histIdx = -1
			a.requestFocus(focusComposer)
			return
		}
	}
}

func (a *App) layoutWelcome(gtx layout.Context) layout.Dimensions {
	choices, hint := a.startChoices(a.rt.ConnectionStatus().Model != "")
	for _, i := range append(choices, startExplain, startPlan, startReview, startFix) {
		if a.startButtons[i].Clicked(gtx) {
			a.startTaskAction(taskStarts[i].ID)
		}
	}
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(500))
		return layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			button := func(i int, variant buttonVariant) layout.Widget {
				return func(gtx layout.Context) layout.Dimensions {
					return a.button(gtx, &a.startButtons[i], variant, taskStarts[i].Title, a.pal.Bg, a.pal.Accent)
				}
			}
			row := func(i int) layout.Widget {
				return func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx, layout.Flexed(1, button(i, btnSoft)), layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Flexed(1, button(i+1, btnSoft)))
				}
			}
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 21, a.pal.Fg, "Start a task", font.Bold, 1)
				}),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.label(gtx, 13, a.pal.Muted, hint, font.Normal, 2) }),
			}
			for j, i := range choices {
				variant := btnPrimary
				if j > 0 {
					variant = btnGhost
				}
				children = append(children, layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(button(i, variant)))
			}
			children = append(children, layout.Rigid(layout.Spacer{Height: 16}.Layout), layout.Rigid(row(startExplain)), layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(row(startReview)), layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 11, a.pal.Muted, "Edit before sending   ·   / commands and packs", font.Normal, 2)
				}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}
