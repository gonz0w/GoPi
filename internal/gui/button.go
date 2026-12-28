package gui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type buttonVariant int

type iconButtonKind uint8

const (
	btnGhost buttonVariant = iota
	btnSoft
	btnPrimary
)

const (
	iconCopy iconButtonKind = iota
	iconMoreVertical
	iconFile
	iconReport
	iconList
)

// button lays out a clickable pill. base is the surface the button sits on,
// tint is its brand color (zero for the variant default).
func (a *App) button(gtx layout.Context, click *widget.Clickable, v buttonVariant, text string, base, tint color.NRGBA) layout.Dimensions {
	if tint == (color.NRGBA{}) {
		if v == btnGhost {
			tint = a.pal.Fg
		} else {
			tint = a.pal.Accent
		}
	}
	state := 0
	if click.Pressed() {
		state = 2
	} else if click.Hovered() {
		state = 1
	}
	height, hpad, radius := unit.Dp(32), unit.Dp(10), unit.Dp(8)
	var bg color.NRGBA
	switch v {
	case btnGhost:
		switch state {
		case 2:
			bg = mix(base, tint, 0.16)
		case 1:
			bg = mix(base, tint, 0.11)
		default:
			bg = mix(base, tint, 0.06)
		}
	case btnSoft:
		height, hpad, radius = unit.Dp(34), unit.Dp(12), unit.Dp(9)
		switch state {
		case 2:
			bg = mix(base, tint, 0.28)
		case 1:
			bg = mix(base, tint, 0.20)
		default:
			bg = mix(base, tint, 0.13)
		}
	default:
		height, hpad, radius = unit.Dp(36), unit.Dp(14), unit.Dp(10)
		switch state {
		case 2:
			bg = mix(tint, a.pal.Bg, 0.22)
		case 1:
			bg = mix(tint, a.pal.Fg, 0.10)
		default:
			bg = tint
		}
	}
	textCol := tint
	switch v {
	case btnGhost:
		textCol = mix(tint, base, 0.2)
	case btnPrimary:
		if tint == a.pal.Accent {
			textCol = a.pal.OnAccent
		} else {
			textCol = hex(0xF5F7FAff)
		}
	}
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(height)
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: hpad, Right: hpad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 12, text)
				l.Color = textCol
				l.Font.Weight = font.Medium
				l.MaxLines = 1
				l.Truncator = "…"
				return l.Layout(gtx)
			})
		})
		call := macro.Stop()
		rr := gtx.Dp(radius)
		paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: image.Rectangle{Max: dims.Size}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
		call.Add(gtx.Ops)
		return dims
	})
}

// iconButton keeps a comfortable hit target without adding a pill behind the glyph.
func (a *App) iconButton(gtx layout.Context, click *widget.Clickable, kind iconButtonKind, tint color.NRGBA) layout.Dimensions {
	if tint == (color.NRGBA{}) {
		tint = a.pal.Muted
	}
	if click.Pressed() {
		tint = mix(tint, a.pal.Fg, 0.4)
	} else if click.Hovered() {
		tint = mix(tint, a.pal.Fg, 0.25)
	}
	size := gtx.Dp(28)
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if size > gtx.Constraints.Max.X {
			size = gtx.Constraints.Max.X
		}
		if size > gtx.Constraints.Max.Y {
			size = gtx.Constraints.Max.Y
		}
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			glyphSize := gtx.Dp(16)
			if glyphSize > size {
				glyphSize = size
			}
			gtx.Constraints.Min = image.Pt(glyphSize, glyphSize)
			gtx.Constraints.Max = image.Pt(glyphSize, glyphSize)
			drawIconButtonGlyph(gtx, kind, tint, glyphSize)
			return layout.Dimensions{Size: image.Pt(glyphSize, glyphSize)}
		})
	})
}

func drawIconButtonGlyph(gtx layout.Context, kind iconButtonKind, tint color.NRGBA, size int) {
	stroke := gtx.Dp(1)
	if stroke < 1 {
		stroke = 1
	}
	scale := func(value float32) int { return int(float32(size) * value) }
	fillRect := func(x, y, width, height int) {
		paint.FillShape(gtx.Ops, tint, clip.Rect{Min: image.Pt(x, y), Max: image.Pt(x+width, y+height)}.Op())
	}
	switch kind {
	case iconReport, iconFile, iconList:
		if kind != iconList {
			fillRect(stroke, 0, size-2*stroke, stroke)
			fillRect(stroke, size-stroke, size-2*stroke, stroke)
			fillRect(stroke, 0, stroke, size)
			fillRect(size-2*stroke, 0, stroke, size)
		}
		if kind != iconFile {
			for _, y := range []float32{0.25, 0.5, 0.75} {
				fillRect(scale(0.25), scale(y), scale(0.5), stroke)
				if kind == iconList {
					fillRect(0, scale(y), stroke, stroke)
				}
			}
		}
	case iconMoreVertical:
		diameter := scale(0.18)
		if diameter < 2 {
			diameter = 2
		}
		x := (size - diameter) / 2
		for _, center := range []float32{0.2, 0.5, 0.8} {
			y := scale(center) - diameter/2
			paint.FillShape(gtx.Ops, tint, clip.Ellipse(image.Rect(x, y, x+diameter, y+diameter)).Op(gtx.Ops))
		}
	default:
		backX, backY := scale(0.08), scale(0.04)
		backW, backH := scale(0.58), scale(0.62)
		frontX, frontY := scale(0.34), scale(0.32)
		frontW, frontH := scale(0.58), scale(0.64)
		fillRect(backX, backY, backW, stroke)
		fillRect(backX, backY, stroke, backH)
		fillRect(backX+backW-stroke, backY, stroke, frontY-backY)
		fillRect(backX, backY+backH-stroke, frontX-backX, stroke)
		fillRect(frontX, frontY, frontW, stroke)
		fillRect(frontX, frontY+frontH-stroke, frontW, stroke)
		fillRect(frontX, frontY, stroke, frontH)
		fillRect(frontX+frontW-stroke, frontY, stroke, frontH)
	}
}
