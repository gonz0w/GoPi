package gui

import (
	"image"
	"image/color"
	"strings"

	uilayout "forge/internal/layout"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

type splitter struct {
	dragging bool
	last     float32
}

func (a *App) layoutNode(gtx layout.Context, n uilayout.Node) layout.Dimensions {
	switch strings.ToLower(n.Type) {
	case "column":
		return a.layoutFlex(gtx, layout.Vertical, n)
	case "row":
		return a.layoutFlex(gtx, layout.Horizontal, n)
	case "header":
		return a.layoutHeader(gtx, n)
	case "sidebar":
		return a.layoutSidebar(gtx, n)
	case "conversation":
		return a.layoutConversation(gtx)
	case "composer":
		return a.layoutComposer(gtx, n)
	case "statusbar":
		return a.layoutStatusBar(gtx, n)
	case "inspector":
		return a.layoutInspector(gtx, n)
	case "spacer":
		return layout.Dimensions{Size: gtx.Constraints.Min}
	default:
		return a.layoutConversation(gtx)
	}
}

func (a *App) layoutFlex(gtx layout.Context, axis layout.Axis, n uilayout.Node) layout.Dimensions {
	children := visibleLayoutChildren(n.Children, a.compact(gtx))
	if len(children) == 0 {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
	var flexChildren []layout.FlexChild
	for i := range children {
		ch := children[i]
		idx := i
		weight := ch.Grow
		if weight > 0 {
			flexChildren = append(flexChildren, layout.Flexed(weight, func(gtx layout.Context) layout.Dimensions {
				return a.layoutSized(gtx, axis, ch, false)
			}))
			continue
		}
		flexChildren = append(flexChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutSized(gtx, axis, children[idx], true)
		}))
		if ch.Split && idx+1 < len(children) {
			id := ch.ID
			if id == "" {
				id = ch.Type
			}
			flexChildren = append(flexChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.layoutSplit(gtx, axis, id)
			}))
		}
	}
	return layout.Flex{Axis: axis}.Layout(gtx, flexChildren...)
}

func visibleLayoutChildren(children []uilayout.Node, compact bool) []uilayout.Node {
	if !compact {
		return children
	}
	visible := make([]uilayout.Node, 0, len(children))
	for _, child := range children {
		switch strings.ToLower(child.Type) {
		case "sidebar", "inspector":
			continue
		default:
			visible = append(visible, child)
		}
	}
	return visible
}

func (a *App) compact(gtx layout.Context) bool {
	breakpoint := a.lay.Responsive.CompactBreakpoint
	if breakpoint <= 0 {
		breakpoint = 760
	}
	return gtx.Constraints.Max.X < gtx.Dp(unit.Dp(breakpoint))
}

func (a *App) layoutSized(gtx layout.Context, axis layout.Axis, n uilayout.Node, rigid bool) layout.Dimensions {
	id := n.ID
	if id == "" {
		id = n.Type
	}
	off := a.splits[id]
	if axis == layout.Horizontal && n.Width > 0 {
		w := gtx.Dp(unit.Dp(n.Width + off))
		if n.Min > 0 && w < gtx.Dp(unit.Dp(n.Min)) {
			w = gtx.Dp(unit.Dp(n.Min))
		}
		if n.Max > 0 && w > gtx.Dp(unit.Dp(n.Max)) {
			w = gtx.Dp(unit.Dp(n.Max))
		}
		gtx.Constraints.Min.X = w
		gtx.Constraints.Max.X = w
	}
	if axis == layout.Vertical && n.Height > 0 {
		h := gtx.Dp(unit.Dp(n.Height))
		gtx.Constraints.Min.Y = h
		gtx.Constraints.Max.Y = h
	}
	return a.layoutNode(gtx, n)
}

func (a *App) layoutSplit(gtx layout.Context, parent layout.Axis, id string) layout.Dimensions {
	sp := a.splitDrag[id]
	if sp == nil {
		sp = &splitter{}
		a.splitDrag[id] = sp
	}
	size := gtx.Dp(5)
	var dims layout.Dimensions
	if parent == layout.Horizontal {
		dims = layout.Dimensions{Size: image.Pt(size, gtx.Constraints.Max.Y)}
	} else {
		dims = layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, size)}
	}
	rect := image.Rectangle{Max: dims.Size}
	paint.FillShape(gtx.Ops, a.pal.Divider, clip.Rect(rect).Op())
	defer clip.Rect(rect).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, sp)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: sp, Kinds: pointer.Press | pointer.Drag | pointer.Release})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			sp.dragging = true
			sp.last = pe.Position.X
			if parent == layout.Vertical {
				sp.last = pe.Position.Y
			}
			gtx.Execute(pointer.GrabCmd{Tag: sp, ID: pe.PointerID})
		case pointer.Drag:
			if !sp.dragging {
				continue
			}
			cur := pe.Position.X
			if parent == layout.Vertical {
				cur = pe.Position.Y
			}
			a.splits[id] += int((cur - sp.last) / gtx.Metric.PxPerDp)
			sp.last = cur
		case pointer.Release, pointer.Cancel:
			sp.dragging = false
		}
	}
	if parent == layout.Horizontal {
		pointer.CursorColResize.Add(gtx.Ops)
	} else {
		pointer.CursorRowResize.Add(gtx.Ops)
	}
	return dims
}

func (a *App) fill(gtx layout.Context, col color.NRGBA) {
	paint.FillShape(gtx.Ops, col, clip.Rect{Max: gtx.Constraints.Max}.Op())
}

func (a *App) roundFill(gtx layout.Context, col color.NRGBA, rr int) {
	r := image.Rectangle{Max: gtx.Constraints.Max}
	paint.FillShape(gtx.Ops, col, clip.RRect{Rect: r, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
}

func (a *App) paintSurface(gtx layout.Context, size image.Point, bg, border color.NRGBA, radius unit.Dp) {
	rr := gtx.Dp(radius)
	rect := image.Rectangle{Max: size}
	if border.A == 0 {
		paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: rect, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
		return
	}
	paint.FillShape(gtx.Ops, border, clip.RRect{Rect: rect, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
	b := gtx.Dp(1)
	inner := image.Rectangle{Min: image.Pt(b, b), Max: image.Pt(size.X-b, size.Y-b)}
	if inner.Dx() <= 0 || inner.Dy() <= 0 {
		return
	}
	ri := rr - b
	if ri < 0 {
		ri = 0
	}
	paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: inner, NE: ri, NW: ri, SE: ri, SW: ri}.Op(gtx.Ops))
}

func (a *App) label(gtx layout.Context, sz unit.Sp, col color.NRGBA, txt string, weight font.Weight, maxLines int) layout.Dimensions {
	if a.th == nil {
		return layout.Dimensions{}
	}
	l := material.Label(a.th, sz, txt)
	l.Color = col
	l.Font.Weight = weight
	l.MaxLines = maxLines
	if maxLines == 1 {
		l.MaxLines = 1
	}
	return l.Layout(gtx)
}

func (a *App) hLine(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(1)
	paint.FillShape(gtx.Ops, a.pal.Divider, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func (a *App) vLine(gtx layout.Context) layout.Dimensions {
	w := gtx.Dp(1)
	paint.FillShape(gtx.Ops, a.pal.Divider, clip.Rect{Max: image.Pt(w, gtx.Constraints.Max.Y)}.Op())
	return layout.Dimensions{Size: image.Pt(w, gtx.Constraints.Max.Y)}
}
