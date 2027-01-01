package gui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"strings"
	"time"

	"forge/internal/runtime"
	"forge/internal/session"
	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/io/clipboard"
	gioevent "gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

type ExitResult struct {
	Workspace string
	SessionID string
	Err       error
}

// Run starts the Gio main loop. On desktop platforms app.Main does not return;
// onExit must perform process-level cleanup and terminate the process.
func Run(ctx context.Context, rt *runtime.Runtime, sess *session.Session, agentName string, onExit func(ExitResult)) {
	if ctx == nil {
		ctx = context.Background()
	}
	a := newApp(ctx, rt, sess, agentName)
	go func() {
		w := new(app.Window)
		w.Option(app.Title("Forge"), app.Size(unit.Dp(1120), unit.Dp(740)), app.MinSize(unit.Dp(720), unit.Dp(480)))
		a.win.Store(w)
		go func() {
			<-a.ctx.Done()
			w.Perform(system.ActionClose)
		}()
		err := a.loop(w)
		err = a.finalize(err)
		if onExit != nil {
			onExit(ExitResult{Workspace: a.nextWorkspace, SessionID: a.SessionID(), Err: err})
		}
	}()
	app.Main()
}

func (a *App) loop(w *app.Window) error {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	a.th = th
	a.useTheme(a.theme)
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			a.drain()
			gtx := app.NewContext(&ops, e)
			a.Layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (a *App) Layout(gtx layout.Context) layout.Dimensions {
	a.updatePanes(gtx)
	a.handleKeys(gtx)
	a.expireNotice(gtx.Now)
	if !a.notice.ExpiresAt.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: a.notice.ExpiresAt})
	}
	if a.busy && a.theme.Motion.Mode == "full" {
		if a.spinAt.IsZero() || gtx.Now.Sub(a.spinAt) > 90*time.Millisecond {
			a.spin++
			a.spinAt = gtx.Now
		}
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(90 * time.Millisecond)})
	}
	paint.Fill(gtx.Ops, a.pal.Bg)
	a.layoutNode(gtx, a.lay.Root)
	if a.overlay != overlayNone {
		a.layoutOverlay(gtx)
	}
	if a.clipText != "" {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(a.clipText))})
		a.clipText = ""
	}
	a.applyFocus(gtx)
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (a *App) handleKeys(gtx layout.Context) {
	defer clip.Rect(image.Rectangle{Max: gtx.Constraints.Max}).Push(gtx.Ops).Pop()
	gioevent.Op(gtx.Ops, a)
	filters := []gioevent.Filter{
		key.Filter{Name: key.NameEscape},
		key.Filter{Name: "Q", Required: key.ModShortcut},
		key.Filter{Name: "W", Required: key.ModShortcut},
		key.Filter{Name: "N", Required: key.ModShortcut},
		key.Filter{Name: "K", Required: key.ModShortcut},
		key.Filter{Name: "M", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "Y", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "D", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "C", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "J", Required: key.ModShortcut},
		key.Filter{Name: "J", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "B", Required: key.ModShortcut},
		key.Filter{Name: "O", Required: key.ModShortcut},
		key.Filter{Name: ",", Required: key.ModShortcut},
		key.Filter{Name: "I", Required: key.ModShortcut},
	}
	if a.preview != nil && a.preview.review != nil {
		for _, name := range []key.Name{key.NameUpArrow, key.NameDownArrow, key.NameLeftArrow, key.NameRightArrow} {
			filters = append(filters, key.Filter{Name: name, Required: key.ModShortcut})
		}
	}
	if a.busy {
		filters = append(filters, key.Filter{Name: "C", Required: key.ModShortcut})
	}
	if a.side != nil && a.side.answer != "" {
		filters = append(filters, key.Filter{Name: "E", Required: key.ModShortcut | key.ModShift})
	}
	switch a.overlay {
	case overlayPick:
		filters = append(filters,
			key.Filter{Name: key.NameUpArrow},
			key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEnter},
			key.Filter{Name: key.NamePageUp},
			key.Filter{Name: key.NamePageDown},
			key.Filter{Name: key.NameDeleteBackward},
		)
		if a.pickKind == pickView {
			for _, action := range a.pview.spec.Actions {
				if name, ok := viewActionKeyName(action.Key); ok {
					filters = append(filters, key.Filter{Name: name})
				}
			}
		}
	case overlayNone:
		// A key reaches the first matching filter only, so app-level filters
		// must never shadow keys the focused editor needs for itself.
		if !gtx.Focused(&a.editor) && !gtx.Focused(&a.sessionEd) {
			filters = append(filters,
				key.Filter{Name: key.NameReturn},
				key.Filter{Name: key.NameEnter},
				key.Filter{Name: key.NameDeleteBackward},
			)
			if !a.busy {
				filters = append(filters, key.Filter{Name: "C", Required: key.ModShortcut})
			}
		}
		if len(a.slashSuggestions()) > 0 {
			filters = append(filters,
				key.Filter{Name: key.NameUpArrow},
				key.Filter{Name: key.NameDownArrow},
				key.Filter{Name: key.NameTab},
				key.Filter{Name: key.NameRightArrow},
				key.Filter{Name: key.NameReturn},
				key.Filter{Name: key.NameEnter},
			)
		} else if a.editor.Text() == "" || a.histIdx >= 0 {
			filters = append(filters,
				key.Filter{Name: key.NameUpArrow},
				key.Filter{Name: key.NameDownArrow},
			)
		}
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		a.onKey(ke)
	}
	if a.overlay == overlayPick {
		for {
			ev, ok := gtx.Event(key.Filter{Focus: a})
			if !ok {
				break
			}
			ke, ok := ev.(key.Event)
			if !ok || ke.State != key.Press {
				continue
			}
			a.onPickRune(ke)
		}
	}
}

// applyFocus only acts on ownership changes. It does not steal focus back from
// a pointer-selected widget on every frame.
func (a *App) applyFocus(gtx layout.Context) {
	if !a.focusDirty {
		return
	}
	a.focusDirty = false
	switch a.focusOwner {
	case focusComposer:
		gtx.Execute(key.FocusCmd{Tag: &a.editor})
	case focusInput:
		gtx.Execute(key.FocusCmd{Tag: &a.secretEd})
	case focusSessionSearch:
		gtx.Execute(key.FocusCmd{Tag: &a.sessionEd})
	case focusOverlay:
		gtx.Execute(key.FocusCmd{Tag: a})
	}
}

func (a *App) onKey(ke key.Event) {
	mod := ke.Modifiers
	if ke.Name == "Y" && mod.Contain(key.ModShortcut|key.ModShift) {
		a.sideAction()
		return
	}
	if a.side != nil {
		if ke.Name == "E" && mod.Contain(key.ModShortcut|key.ModShift) {
			a.copySideFinding(a.side)
			return
		}
		if ke.Name == key.NameEscape {
			a.closeOverlay()
			return
		}
		if mod.Contain(key.ModShortcut) && ke.Name != "Q" && ke.Name != "W" {
			return
		}
	}
	if a.preview != nil && a.preview.review != nil && mod.Contain(key.ModShortcut) && a.reviewKey(ke.Name) {
		return
	}
	switch {
	case ke.Name == "Q" && mod.Contain(key.ModShortcut), ke.Name == "W" && mod.Contain(key.ModShortcut):
		a.quit()
		return
	case ke.Name == "C" && mod.Contain(key.ModShortcut|key.ModShift):
		if a.overlay == overlayNone {
			a.startCopyPick(a.blocks)
		}
		return
	case ke.Name == "C" && mod.Contain(key.ModShortcut):
		if a.cancelRun() {
			return
		}
		if t := a.lastCopyable(); t != "" {
			a.copyText(t)
		}
		return
	case ke.Name == "N" && mod.Contain(key.ModShortcut):
		a.command("/new")
		return
	case ke.Name == "M" && mod.Contain(key.ModShortcut|key.ModShift) && a.overlay == overlayNone:
		a.cycleMode()
		return
	case ke.Name == "D" && mod.Contain(key.ModShortcut|key.ModShift) && a.overlay == overlayNone:
		a.openDrafts()
		return
	case ke.Name == "K" && mod.Contain(key.ModShortcut):
		a.startCommandPick()
		return
	case ke.Name == "I" && mod.Contain(key.ModShortcut):
		if a.overlay == overlayNone || a.overlay == overlayInspector {
			a.toggleInspector()
		}
		return
	case ke.Name == "J" && mod.Contain(key.ModShortcut|key.ModShift):
		if a.overlay == overlayNone || a.overlay == overlaySessions || (a.overlay == overlayPick && a.pickKind == pickAttention) {
			a.nextAttention(time.Now())
		}
		return
	case ke.Name == "J" && mod.Contain(key.ModShortcut):
		if a.overlay == overlayNone && !a.busy && !a.hasChat() {
			a.startTaskPick()
		}
		return
	case ke.Name == "B" && mod.Contain(key.ModShortcut):
		if a.overlay == overlayNone || a.overlay == overlaySessions {
			a.toggleSessions()
		}
		return
	case ke.Name == "O" && mod.Contain(key.ModShortcut):
		if a.overlay == overlayNone {
			a.chooseProject()
		}
		return
	case ke.Name == "," && mod.Contain(key.ModShortcut):
		if a.overlay == overlayNone {
			a.startSettings()
		}
		return
	case ke.Name == key.NameEscape:
		if a.evidence != nil && a.preview == nil && (a.overlay == overlayInspector || a.overlay == overlayNone) {
			a.leaveEvidence()
			return
		}
		if a.plan != nil && a.preview == nil && (a.overlay == overlayInspector || a.overlay == overlayNone) {
			a.leavePlan()
			return
		}
		if a.preview != nil && (a.overlay == overlayInspector || a.overlay == overlayNone) {
			a.closePreview()
			return
		}
		if a.overlay != overlayNone {
			if a.overlay == overlayPick && a.pickKind == pickAttention {
				a.attentionAction("back", time.Now())
				return
			}
			if a.overlay == overlayPick && a.pickKind == pickDraftAction {
				a.closeOverlay()
				a.openDrafts()
				return
			}
			if a.overlay == overlayPick && a.pickKind == pickView && a.pview.picking {
				a.restoreHostView()
				return
			}
			if a.overlay == overlayDetail {
				a.returnToPick()
				return
			}
			if a.overlay == overlayHelp && a.helpTopic.ID != "excerpt" {
				a.startHelp("")
				return
			}
			a.closeOverlay()
			return
		}
		if a.sessionSearch {
			a.sessionSearch = false
			a.sessionEd.SetText("")
			a.requestFocus(focusComposer)
			return
		}
		if len(a.slashSuggestions()) > 0 {
			a.slashDismissed = true
			return
		}
		if a.feedback != nil {
			a.clearFeedback()
			a.announceInfo("Review references removed")
			return
		}
		if a.editor.Text() != "" {
			a.editor.SetText("")
			return
		}
	}
	if a.overlay == overlayPick {
		switch ke.Name {
		case key.NameUpArrow:
			if a.pickIdx > 0 {
				a.pickIdx--
			}
			a.scrollPickIntoView()
		case key.NameDownArrow:
			if a.pickIdx+1 < len(a.filteredPicks()) {
				a.pickIdx++
			}
			a.scrollPickIntoView()
		case key.NamePageUp:
			a.movePickPage(-1)
		case key.NamePageDown:
			a.movePickPage(1)
		case key.NameReturn, key.NameEnter:
			a.activatePick()
		case key.NameDeleteBackward:
			if a.pickFilter != "" {
				r := []rune(a.pickFilter)
				a.pickFilter = string(r[:len(r)-1])
				a.pickIdx = 0
				a.pickList.Position.First = 0
			}
		default:
			if a.pickKind == pickView && ke.Name != key.NameReturn && ke.Name != key.NameEnter {
				name := pickKeyName(ke.Name)
				if act, ok := a.pview.spec.ActionByKey(name); ok {
					a.dispatchViewAction(act)
				}
			}
		}
		return
	}
	if a.overlay != overlayNone {
		return
	}
	if a.handleSlashKey(ke.Name) {
		return
	}
	switch ke.Name {
	case key.NameUpArrow:
		if a.editor.Text() == "" || a.histIdx >= 0 {
			a.histPrev()
		}
	case key.NameDownArrow:
		if a.histIdx >= 0 {
			a.histNext()
		}
	}
}

func (a *App) onPickRune(ke key.Event) {
	if a.pickKind == pickSwitchProject {
		return
	}
	switch ke.Name {
	case key.NameEscape, key.NameReturn, key.NameEnter, key.NameUpArrow, key.NameDownArrow, key.NameDeleteBackward, key.NamePageUp, key.NamePageDown:
		return
	}
	if ke.Modifiers.Contain(key.ModShortcut) || ke.Modifiers.Contain(key.ModCtrl) || ke.Modifiers.Contain(key.ModAlt) {
		return
	}
	if a.pickKind == pickView {
		if act, ok := a.pview.spec.ActionByKey(pickKeyName(ke.Name)); ok {
			a.dispatchViewAction(act)
			return
		}
	}
	if ke.Name == key.NameSpace {
		a.pickFilter += " "
		a.pickIdx = 0
		a.pickList.Position.First = 0
		a.pickList.Position.Offset = 0
		return
	}
	if len(ke.Name) == 1 {
		if a.pickKind == pickAttachment && ke.Modifiers.Contain(key.ModShift) {
			a.pickFilter += string(ke.Name)
		} else {
			a.pickFilter += stringsToLowerKeep(string(ke.Name))
		}
		a.pickIdx = 0
		a.pickList.Position.First = 0
		a.pickList.Position.Offset = 0
	}
}

func stringsToLowerKeep(s string) string {
	if s == " " {
		return " "
	}
	if len(s) == 1 && s[0] >= 'A' && s[0] <= 'Z' {
		return string(s[0] + 32)
	}
	return s
}

func pickKeyName(name key.Name) string {
	switch name {
	case key.NameReturn, key.NameEnter:
		return "enter"
	case key.NameEscape:
		return "esc"
	case key.NameDeleteBackward:
		return "backspace"
	default:
		s := string(name)
		if len(s) == 1 {
			c := s[0]
			if c >= 'A' && c <= 'Z' {
				return string(c + 32)
			}
			return s
		}
		return s
	}
}

func viewActionKeyName(actionKey string) (key.Name, bool) {
	actionKey = strings.TrimSpace(actionKey)
	if len(actionKey) != 1 {
		return "", false
	}
	return key.Name(strings.ToUpper(actionKey)), true
}

func (a *App) histPrev() {
	if len(a.history) == 0 {
		return
	}
	if a.histIdx < 0 {
		a.histDraft = a.editor.Text()
		a.histIdx = len(a.history) - 1
	} else if a.histIdx > 0 {
		a.histIdx--
	}
	a.editor.SetText(a.history[a.histIdx])
}

func (a *App) histNext() {
	if a.histIdx < 0 {
		return
	}
	if a.histIdx+1 >= len(a.history) {
		a.histIdx = -1
		a.editor.SetText(a.histDraft)
		a.histDraft = ""
		return
	}
	a.histIdx++
	a.editor.SetText(a.history[a.histIdx])
}

func (a *App) handleSlashKey(name key.Name) bool {
	items := a.slashSuggestions()
	if len(items) == 0 {
		return false
	}
	if a.slashIdx >= len(items) {
		a.slashIdx = len(items) - 1
	}
	switch name {
	case key.NameUpArrow:
		if a.slashIdx > 0 {
			a.slashIdx--
		}
	case key.NameDownArrow:
		if a.slashIdx+1 < len(items) {
			a.slashIdx++
		}
	case key.NameTab, key.NameRightArrow:
		a.insertCommand(items[a.slashIdx])
	case key.NameReturn, key.NameEnter:
		current := strings.TrimSpace(a.editor.Text())
		if strings.EqualFold(current, items[a.slashIdx].Slash) {
			a.slashDismissed = true
			a.submitEditor()
		} else {
			a.insertCommand(items[a.slashIdx])
		}
	default:
		return false
	}
	return true
}

func (a *App) movePickPage(direction int) {
	items := a.filteredPicks()
	if len(items) == 0 {
		return
	}
	step := a.pickList.Position.Count - 1
	if step < 1 {
		step = 8
	}
	a.pickIdx += direction * step
	if a.pickIdx < 0 {
		a.pickIdx = 0
	}
	if a.pickIdx >= len(items) {
		a.pickIdx = len(items) - 1
	}
	a.scrollPickIntoView()
}

func (a *App) scrollPickIntoView() {
	pos := &a.pickList.Position
	if a.pickIdx < pos.First {
		pos.First = a.pickIdx
		pos.Offset = 0
	} else if pos.Count > 0 && a.pickIdx >= pos.First+pos.Count {
		pos.First = a.pickIdx - pos.Count + 1
		pos.Offset = 0
	}
}

func (a *App) cancelRun() bool {
	if a.busy && a.cancel != nil {
		a.cancel()
		a.cancel = nil
		a.cancelling = true
		a.status = "stopping"
		a.announceWarning("Run cancelled")
		return true
	}
	return false
}

func (a *App) quit() {
	if !a.quitting.CompareAndSwap(false, true) {
		return
	}
	if a.cancel != nil {
		a.cancel()
	}
	a.cancelAll()
	if w := a.win.Load(); w != nil {
		w.Perform(system.ActionClose)
	}
}

func (a *App) finalize(loopErr error) error {
	a.quitting.Store(true)
	if a.cancel != nil {
		a.cancel()
	}
	a.cancelAll()
	if a.unsub != nil {
		a.unsub()
		a.unsub = nil
	}
	if a.attention.unsubscribe != nil {
		a.attention.unsubscribe()
	}

	workersDone := make(chan struct{})
	go func() {
		a.workers.Wait()
		close(workersDone)
	}()
	var workerErr error
	select {
	case <-workersDone:
	case <-time.After(3 * time.Second):
		workerErr = fmt.Errorf("timed out waiting for GUI workers")
	}
	a.drain()

	var saveErr error
	if a.sess != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		saveErr = a.rt.Sessions.Save(ctx, a.sess)
		cancel()
	}
	a.win.Store(nil)
	return errors.Join(loopErr, workerErr, saveErr)
}

func (a *App) copyText(s string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	a.clipText = s
	a.announceSuccess("Copied")
}

func (a *App) copySelection(key, selected string) {
	if a.selectionCopy == nil {
		a.selectionCopy = map[string]string{}
	}
	if a.selectionCopy[key] == selected {
		return
	}
	a.selectionCopy[key] = selected
	if strings.TrimSpace(selected) != "" {
		a.clipText = selected
	}
}
