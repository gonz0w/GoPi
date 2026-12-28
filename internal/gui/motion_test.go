package gui

import (
	"testing"
	"time"

	uilayout "forge/internal/layout"
	"forge/internal/theme"
	"gioui.org/layout"
	"gioui.org/op"
)

func TestMotionProgressHonorsModeAndEasing(t *testing.T) {
	now := time.Unix(10, 0)
	gtx := layout.Context{Now: now, Ops: new(op.Ops)}
	a := &App{theme: theme.Theme{Motion: theme.MotionTokens{Mode: "full", FastMS: 100, NormalMS: 200, Easing: "linear"}}}
	if got := a.motionProgress(gtx, now.Add(-50*time.Millisecond), false); got < 0.49 || got > 0.51 {
		t.Fatalf("linear progress = %v", got)
	}
	a.theme.Motion.Mode = "reduced"
	if got := a.motionProgress(gtx, now, false); got != 1 {
		t.Fatalf("reduced motion progress = %v", got)
	}
}

func TestActivityFrameHonorsMotionMode(t *testing.T) {
	a := &App{spin: 1, theme: theme.Theme{Motion: theme.MotionTokens{Mode: "full"}}}
	if got := a.activityFrame(); got != spinFrames[1] {
		t.Fatalf("full motion frame = %q", got)
	}
	a.theme.Motion.Mode = "reduced"
	if got := a.activityFrame(); got != "•" {
		t.Fatalf("reduced motion frame = %q", got)
	}
}

func TestCompactLayoutHidesSecondaryPanes(t *testing.T) {
	children := []uilayout.Node{{Type: "sidebar"}, {Type: "conversation"}, {Type: "inspector"}}
	visible := visibleLayoutChildren(children, narrow, panelPrefs{})
	if len(visible) != 1 || visible[0].Type != "conversation" {
		t.Fatalf("visible children = %+v", visible)
	}
	if got := visibleLayoutChildren(children, wide, panelPrefs{}); len(got) != 3 {
		t.Fatalf("desktop children = %+v", got)
	}
}
