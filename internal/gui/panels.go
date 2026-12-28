package gui

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	uilayout "forge/internal/layout"
	"gioui.org/layout"
	"gioui.org/unit"
)

type paneMode int

const (
	narrow paneMode = iota
	medium
	wide
)

type panelPrefs struct {
	HideSessions   bool `yaml:"hide_sessions,omitempty"`
	HideInspector  bool `yaml:"hide_inspector,omitempty"`
	SessionWidth   int  `yaml:"session_width,omitempty"`
	InspectorWidth int  `yaml:"inspector_width,omitempty"`
}

func (a *App) paneMode(gtx layout.Context) paneMode {
	r := a.lay.Responsive
	if r.CompactBreakpoint <= 0 {
		r.CompactBreakpoint = 760
	}
	if r.WideBreakpoint <= 0 {
		r.WideBreakpoint = 1180
	}
	if gtx.Constraints.Max.X < gtx.Dp(unit.Dp(r.CompactBreakpoint)) {
		return narrow
	}
	if gtx.Constraints.Max.X < gtx.Dp(unit.Dp(r.WideBreakpoint)) {
		return medium
	}
	return wide
}

func (a *App) docked(kind string) bool {
	if kind == "sidebar" {
		return a.mode != narrow && layoutHasNode(a.lay.Root, kind)
	}
	return a.mode == wide && layoutHasNode(a.lay.Root, kind)
}

func (a *App) updatePanes(gtx layout.Context) {
	a.mode = a.paneMode(gtx)
	a.syncPreview()
	if a.overlay == overlayInspector && a.docked("inspector") && !a.panels.HideInspector ||
		a.overlay == overlaySessions && a.docked("sidebar") && !a.panels.HideSessions {
		a.closeOverlay()
	}
	if a.sessionSearch && a.overlay == overlayNone && (!a.docked("sidebar") || a.panels.HideSessions) {
		a.sessionSearch = false
		a.sessionEd.SetText("")
		a.requestFocus(focusComposer)
	}
}

func (a *App) toggleSessions() {
	if a.overlay == overlaySessions {
		a.closeOverlay()
		return
	}
	if !a.docked("sidebar") {
		a.overlay = overlaySessions
		a.overlayAt = time.Now()
		a.requestFocus(focusOverlay)
		return
	}
	a.panels.HideSessions = !a.panels.HideSessions
	a.savePanels()
	if a.panels.HideSessions {
		a.sessionSearch = false
		a.sessionEd.SetText("")
		a.requestFocus(focusComposer)
	}
}

func (a *App) toggleInspector() {
	if a.preview != nil {
		a.closePreview()
		return
	}
	if a.overlay == overlayInspector {
		a.closeOverlay()
		return
	}
	if a.docked("inspector") {
		a.plan = nil
		a.panels.HideInspector = !a.panels.HideInspector
		if a.panels.HideInspector {
			a.requestFocus(focusComposer)
		}
		a.savePanels()
		return
	}
	a.openInspector(inspectorWork)
}

func (a *App) panelWidth(n uilayout.Node) int {
	width := n.Width
	switch strings.ToLower(n.Type) {
	case "sidebar":
		if a.panels.SessionWidth > 0 {
			width = a.panels.SessionWidth
		}
	case "inspector":
		if a.panels.InspectorWidth > 0 {
			width = a.panels.InspectorWidth
		}
	}
	if n.Max > 0 {
		width = min(width, n.Max)
	}
	return max(n.Min, width)
}

func (a *App) startSettings() {
	if a.busyReject("settings") {
		return
	}
	a.openPick(pickSettings, "Settings", []pickItem{
		{ID: "theme", Title: "Theme", Desc: a.theme.ID},
		{ID: "layout", Title: "Layout", Desc: a.lay.Title()},
		{ID: "reset", Title: "Reset panels", Desc: "Restore layout widths and visibility"},
	})
}

// Only a local HEAD file is display data. Never follow a redirect to a
// separate Git directory or invoke a command from an untrusted checkout.
func readBranch(ws string) string {
	root, err := os.OpenRoot(ws)
	if err != nil {
		return ""
	}
	defer root.Close()
	const p = ".git/HEAD"
	fi, err := root.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := root.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 257))
	if err != nil || len(data) > 256 {
		return ""
	}
	name, ok := strings.CutPrefix(strings.TrimSuffix(string(data), "\n"), "ref: refs/heads/")
	if !ok || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsGraphic(r) || unicode.IsSpace(r) }) >= 0 {
		return ""
	}
	return name
}

func (a *App) chooseProject() {
	if a.busyReject("project switch") {
		return
	}
	if a.editor.Text() != "" {
		a.announceWarning("Save or clear the draft before switching projects")
		return
	}
	a.openInput(inputProjectPath, "Project folder (absolute path)", false)
}

func (a *App) confirmProject(path string) {
	if !filepath.IsAbs(path) || strings.IndexFunc(path, func(r rune) bool { return !unicode.IsGraphic(r) }) >= 0 {
		a.inputPrompt = "Enter an absolute folder path"
		return
	}
	resolved, err := filepath.EvalSymlinks(path)
	info, statErr := os.Stat(resolved)
	if err != nil || statErr != nil || !info.IsDir() || strings.IndexFunc(resolved, func(r rune) bool { return !unicode.IsGraphic(r) }) >= 0 {
		a.inputPrompt = "Choose an existing folder"
		return
	}
	a.openPick(pickSwitchProject, "Restart Forge with a new session?", []pickItem{
		{ID: "cancel", Title: "Stay here"},
		{ID: "open", Title: "Open project with default launch options", Desc: resolved},
	})
}

// Restart replaces the GUI only after runtime and log shutdown succeed.
// Pass the confirmed workspace explicitly so user defaults cannot redirect it.
func (r ExitResult) Restart() error {
	if r.Workspace == "" {
		return nil
	}
	resolved, err := filepath.EvalSymlinks(r.Workspace)
	if r.Err != nil || err != nil || resolved != r.Workspace || !filepath.IsAbs(resolved) {
		return errors.New("invalid project selection")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil || !filepath.IsAbs(exe) {
		return errors.New("cannot resolve application")
	}
	if err := os.Chdir(resolved); err != nil {
		return err
	}
	if err := os.Setenv("PWD", resolved); err != nil {
		return err
	}
	return syscall.Exec(exe, []string{exe, "--workspace", resolved}, os.Environ())
}
