package gui

import (
	"math"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

func (a *App) motionProgress(gtx layout.Context, started time.Time, normal bool) float32 {
	if started.IsZero() || a.theme.Motion.Mode != "full" {
		return 1
	}
	millis := a.theme.Motion.FastMS
	if normal {
		millis = a.theme.Motion.NormalMS
	}
	if millis <= 0 {
		return 1
	}
	duration := time.Duration(millis) * time.Millisecond
	progress := float64(gtx.Now.Sub(started)) / float64(duration)
	if progress >= 1 {
		return 1
	}
	if progress < 0 {
		progress = 0
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second / 60)})
	switch a.theme.Motion.Easing {
	case "ease-in":
		progress *= progress
	case "ease-in-out":
		progress = progress * progress * (3 - 2*progress)
	case "linear":
	default:
		progress = 1 - math.Pow(1-progress, 3)
	}
	return float32(progress)
}
