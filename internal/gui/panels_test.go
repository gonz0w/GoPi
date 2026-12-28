package gui

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	uilayout "forge/internal/layout"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
)

func panelContext(width, scale int) layout.Context {
	return layout.Context{Metric: unit.Metric{PxPerDp: float32(scale)}, Constraints: layout.Exact(image.Pt(width*scale, 640*scale))}
}

func TestResponsiveCatalog(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "custom.yaml"), []byte(`id: custom
responsive: {compact_breakpoint: 805, wide_breakpoint: 1360}
root:
  type: row
  children:
    - {type: conversation, grow: 1}
    - {type: inspector, width: 270}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := uilayout.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id, limits := range map[string][2]int{"codex": {760, 1180}, "wide": {780, 1280}, "zen": {680, 1080}, "compact": {700, 1100}, "custom": {805, 1360}} {
		l, err := cat.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		a := App{lay: l}
		for _, scale := range []int{1, 2, 3} {
			for width, want := range map[int]paneMode{limits[0] - 1: narrow, limits[0]: medium, limits[1] - 1: medium, limits[1]: wide} {
				a.updatePanes(panelContext(width, scale))
				both := id == "codex" || id == "wide"
				if a.mode != want || a.docked("sidebar") != (both && want != narrow) || a.docked("inspector") != ((both || id == "custom") && want == wide) {
					t.Errorf("%s %d at %dx: mode %d", id, width, scale, a.mode)
				}
			}
		}
	}
}

func TestDrawerFocusAndPreferences(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cat, err := uilayout.Load()
	if err != nil {
		t.Fatal(err)
	}
	l, err := cat.Get("codex")
	if err != nil {
		t.Fatal(err)
	}
	a := App{lay: l}
	shortcut := func(n key.Name) { a.onKey(key.Event{Name: n, Modifiers: key.ModShortcut}) }
	a.updatePanes(panelContext(759, 2))
	shortcut("B")
	if a.overlay != overlaySessions || a.focusOwner != focusOverlay {
		t.Fatal("missing drawer")
	}
	a.sessionSearch = true
	a.sessionEd.SetText("query")
	a.updatePanes(panelContext(760, 2))
	if a.overlay != overlayNone || a.focusOwner != focusComposer || a.sessionSearch || a.sessionEd.Text() != "" {
		t.Fatal("stale search after resize")
	}
	shortcut("I")
	if a.overlay != overlayInspector {
		t.Fatal("expected on-demand inspector")
	}
	a.onKey(key.Event{Name: key.NameEscape})
	if a.overlay != overlayNone || a.focusOwner != focusComposer {
		t.Fatal("escape lost focus")
	}
	a.updatePanes(panelContext(1180, 1))
	saveUIPref("dark", "codex")
	a.panels.SessionWidth = 440
	a.panels.InspectorWidth = 360
	shortcut("I")
	shortcut("B")
	saveUIPref("light", "")
	if p := loadPanels(); p != a.panels || !p.HideInspector || !p.HideSessions {
		t.Fatalf("restart: %+v", p)
	}
	path, doc, err := preferences()
	if err != nil {
		t.Fatal(err)
	}
	ui := doc["ui"].(map[string]any)
	if ui["theme"] != "light" || ui["layout"] != "codex" {
		t.Fatal(ui)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("unexpected preference mode")
	}
	if a.panelWidth(uilayout.Node{Type: "sidebar", Max: 400}) != 400 || a.panelWidth(uilayout.Node{Type: "inspector", Min: 380}) != 380 {
		t.Fatal("layout bounds ignored")
	}
	shortcut(",")
	a.pickIdx = 2
	a.activatePick()
	if a.panels != (panelPrefs{}) || loadPanels() != a.panels {
		t.Fatal("reset failed")
	}
	if err := os.WriteFile(path, []byte("ui: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if updatePreferences(func(map[string]any) {}) == nil {
		t.Fatal("overwrote invalid preferences")
	}
}

func TestProjectSelection(t *testing.T) {
	dir := t.TempDir()
	git := filepath.Join(dir, ".git")
	if err := os.Mkdir(git, 0o755); err != nil {
		t.Fatal(err)
	}
	head := filepath.Join(git, "HEAD")
	if err := os.WriteFile(head, []byte("ref: refs/heads/feature/sample\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if readBranch(dir) != "feature/sample" {
		t.Fatal("missing branch")
	}
	if err := os.WriteFile(head, []byte("detached\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if readBranch(dir) != "" {
		t.Fatal("detached HEAD")
	}
	a := App{cancelAll: func() {}}
	a.editor.SetText("draft")
	a.chooseProject()
	if a.overlay != overlayNone {
		t.Fatal("draft lost")
	}
	a.editor.SetText("")
	a.chooseProject()
	a.confirmProject(head)
	if a.overlay != overlayInput {
		t.Fatal("accepted file")
	}
	a.confirmProject(dir)
	a.pickFilter = "open"
	a.activatePick()
	if a.nextWorkspace != "" || a.quitting.Load() {
		t.Fatal("implicit restart")
	}
	a.confirmProject(dir)
	a.pickIdx = 1
	a.activatePick()
	want, err := filepath.EvalSymlinks(dir)
	if err != nil || a.nextWorkspace != want || !a.quitting.Load() {
		t.Fatal("missing confirmed restart")
	}
	if (ExitResult{Workspace: "."}).Restart() == nil {
		t.Fatal("accepted relative directory")
	}
}

func TestPanelClampRestoresPreferredWidth(t *testing.T) {
	a := App{panels: panelPrefs{SessionWidth: 440}}
	n := uilayout.Node{Type: "sidebar", Width: 252, Min: 180, Max: 440}
	for _, tc := range []struct{ width, want int }{{760, 395}, {1120, 440}, {350, 0}, {1180, 440}} {
		if got := a.panelPixels(panelContext(tc.width, 2), n); got != 2*tc.want {
			t.Errorf("width %d: %d px", tc.width, got)
		}
	}
}
