package gui

import (
	"fmt"

	"forge/internal/runtime"
	"gioui.org/font"
	"gioui.org/layout"
)

func (a *App) cycleMode() {
	if a.busy || a.feedback != nil {
		a.announceWarning("Finish the current action before changing mode.")
		return
	}
	switch a.promptMode {
	case runtime.Execute:
		a.promptMode = runtime.Ask
	case runtime.Ask:
		a.promptMode = runtime.Plan
	default:
		a.promptMode = runtime.Execute
	}
	a.requestFocus(focusComposer)
}

func (a *App) modeCaption() string {
	switch a.promptMode {
	case runtime.Execute:
		return "Execute · tools by policy"
	case runtime.Plan:
		return "Plan · draft only"
	default:
		return "Ask · no tools"
	}
}

func (a *App) modeAllows(spec CommandSpec) bool {
	if a.promptMode == runtime.Execute {
		return true
	}
	if spec.Pack == nil {
		switch spec.Slash {
		case "/help", "/tools", "/copy", "/exit", "/theme", "/layout", "/reload-ui", "/settings", "/connect", "/model", "/agent", "/session", "/new", "/rename", "/pin", "/unpin", "/delete", "/cancel":
			return true
		}
	}
	a.announceWarning("Switch to Execute for " + spec.Slash)
	return false
}

// Resolve the next turn's agent instead of the session's historical model.
func (a *App) profileCaption() (string, string) {
	st := a.rt.ConnectionStatus()
	profile := ""
	if a.rt.Agents != nil {
		if ag, err := a.rt.Agents.Get(a.agent); err == nil {
			profile = ag.Model
		}
	}
	if st.Model != "" && (profile == "default" || profile == st.Connection || profile == st.Provider && st.Connection == "") {
		return inspectorText(st.Provider + " · " + st.Model), "/model"
	}
	if profile != "" && a.rt.Models != nil {
		if _, err := a.rt.Models.Get(profile); err == nil {
			return "Profile · " + inspectorText(profile), "/model"
		}
	}
	if st.Model != "" {
		return "No agent model · " + inspectorText(st.Model), "/model"
	}
	return "Disconnected · Connect", "/connect"
}

func (a *App) layoutIntent(gtx layout.Context) layout.Dimensions {
	if a.draftBtn.Clicked(gtx) && a.overlay == overlayNone {
		a.openDrafts()
	}
	label, command := a.profileCaption()
	if a.attachBtn.Clicked(gtx) && a.overlay == overlayNone {
		a.openAttachments(false)
	}
	attach := "+ Attach"
	if gtx.Constraints.Max.X < gtx.Dp(410) {
		attach = "+"
	}
	if len(a.refs) > 0 {
		attach = fmt.Sprintf("+ %d · %d B", len(a.refs), attachmentBytes(a.refs))
	}
	if a.modeBtn.Clicked(gtx) && a.overlay == overlayNone {
		a.cycleMode()
	}
	if a.profileBtn.Clicked(gtx) && a.overlay == overlayNone {
		a.command(command)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.modeBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: 2, Bottom: 2, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 12, a.pal.Accent, a.modeCaption()+" ›", font.Medium, 1)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.attachBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: 10, Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.label(gtx, 14, a.pal.Accent, attach, font.Medium, 1)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.draftBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					label := "Drafts"
					if n := len(a.drafts[ownerOf(a.sess)]); n > 0 {
						label += fmt.Sprintf(" · %d", n)
					}
					return a.label(gtx, 12, a.pal.Accent, label, font.Medium, 1)
				})
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return a.profileBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, a.pal.Secondary, label, font.Medium, 1)
			})
		}))
}
