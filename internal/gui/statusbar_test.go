package gui

import (
	"testing"
	"time"

	"forge/internal/config"
	uilayout "forge/internal/layout"
	forgeruntime "forge/internal/runtime"
	"forge/internal/theme"
	"forge/internal/uiyaml"
)

func TestResolveStatusBarUsesConfiguredLanesAndDynamicStyles(t *testing.T) {
	bar := uiyaml.DefaultStatusBar()
	vars := map[string]any{
		"model":        "gpt-test",
		"agent":        "developer",
		"tokens":       "42",
		"status":       "ready",
		"status_style": "meta",
		"notice": map[string]any{
			"text":  "Theme: Midnight",
			"style": "notice_success",
		},
	}
	view := resolveStatusBar(bar, vars, false)
	if view.fontSize != 12 || view.padding != 16 || len(view.left) != 3 || len(view.center) != 1 || len(view.right) != 1 {
		t.Fatalf("view=%+v", view)
	}
	if view.center[0].text != "Theme: Midnight" || view.center[0].style != "notice_success" {
		t.Fatalf("center=%+v", view.center)
	}
	compact := resolveStatusBar(bar, vars, true)
	if len(compact.left) != 1 || compact.left[0].text != "gpt-test" {
		t.Fatalf("compact=%+v", compact)
	}
}

func TestResolveStatusBarHonorsExplicitEmptyReplacement(t *testing.T) {
	view := resolveStatusBar(uiyaml.StatusBar{Replace: true, SepSet: true}, map[string]any{}, false)
	if len(view.left)+len(view.center)+len(view.right) != 0 || view.sep != "" {
		t.Fatalf("view=%+v", view)
	}
}

func TestStatusLaneGeometryCentersWithinAssignedNode(t *testing.T) {
	geometry := placeStatusLanes(1000, 100, 200, 220, 12)
	if geometry.centerX != 400 || geometry.rightX != 780 || geometry.centerWidth != 200 {
		t.Fatalf("geometry=%+v", geometry)
	}
	constrained := placeStatusLanes(1000, 100, 700, 220, 12)
	if constrained.centerWidth != 536 || constrained.centerX != 232 {
		t.Fatalf("constrained=%+v", constrained)
	}
}

func TestStatusNoticeToneAndExpiry(t *testing.T) {
	a := &App{}
	a.announceSuccess("Saved")
	if a.notice.Text != "Saved" || a.notice.Tone != noticeSuccess || a.notice.ExpiresAt.IsZero() {
		t.Fatalf("notice=%+v", a.notice)
	}
	a.expireNotice(a.notice.ExpiresAt.Add(-time.Nanosecond))
	if a.notice.Text == "" {
		t.Fatal("notice expired early")
	}
	a.expireNotice(a.notice.ExpiresAt)
	if a.notice != (statusNotice{}) {
		t.Fatalf("notice not cleared: %+v", a.notice)
	}
}

func TestThemeAndLayoutChangesUseStatusWithoutTranscriptNoise(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	themes, err := theme.Load()
	if err != nil {
		t.Fatal(err)
	}
	layouts, err := uilayout.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{
		rt:     &forgeruntime.Runtime{Cfg: config.Defaults()},
		themes: themes,
		lays:   layouts,
		theme:  theme.Theme{ID: "default"},
		lay:    uilayout.Layout{ID: "codex"},
	}
	a.applyTheme("midnight")
	if len(a.blocks) != 0 || a.notice.Tone != noticeSuccess || a.theme.ID != "midnight" {
		t.Fatalf("theme state: blocks=%+v notice=%+v theme=%q", a.blocks, a.notice, a.theme.ID)
	}
	a.applyLayout("compact")
	if len(a.blocks) != 0 || a.notice.Tone != noticeSuccess || a.lay.ID != "compact" {
		t.Fatalf("layout state: blocks=%+v notice=%+v layout=%q", a.blocks, a.notice, a.lay.ID)
	}
}
