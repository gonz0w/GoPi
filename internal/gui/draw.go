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
	children := visibleLayoutChildren(n.Children, a.mode, a.panels)
	if len(children) == 0 {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
	var flexChildren []layout.FlexChild
	for i := range children {
		ch := children[i]
		idx := i
		leading := axis == layout.Horizontal && ch.Split && idx > 0 && strings.EqualFold(ch.Type, "inspector")
		if leading {
			flexChildren = append(flexChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.layoutSplit(gtx, axis, ch, true) }))
		}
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
		if ch.Split && !leading && idx+1 < len(children) {
			flexChildren = append(flexChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.layoutSplit(gtx, axis, ch, false)
			}))
		}
	}
	return layout.Flex{Axis: axis}.Layout(gtx, flexChildren...)
}

func visibleLayoutChildren(children []uilayout.Node, mode paneMode, p panelPrefs) []uilayout.Node {
	var visible []uilayout.Node
	for i, child := range children {
		kind := strings.ToLower(child.Type)
		if kind == "sidebar" && (mode == narrow || p.HideSessions) || kind == "inspector" && (mode != wide || p.HideInspector) {
			if visible == nil {
				visible = append(make([]uilayout.Node, 0, len(children)), children[:i]...)
			}
			continue
		}
		if visible != nil {
			visible = append(visible, child)
		}
	}
	if visible == nil {
		return children
	}
	return visible
}

func (a *App) panelPixels(gtx layout.Context, n uilayout.Node) int {
	// Reserve a usable composer and the splitter in the remaining row.
	available := max(0, gtx.Constraints.Max.X-gtx.Dp(360+5))
	return min(gtx.Dp(unit.Dp(a.panelWidth(n))), available)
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
		if strings.EqualFold(n.Type, "sidebar") || strings.EqualFold(n.Type, "inspector") {
			w = a.panelPixels(gtx, n)
		}
		w = min(gtx.Constraints.Max.X, w)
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

func (a *App) layoutSplit(gtx layout.Context, parent layout.Axis, n uilayout.Node, reverse bool) layout.Dimensions {
	id := n.ID
	if id == "" {
		id = n.Type
	}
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
		ev, ok := gtx.Event(pointer.Filter{Target: sp, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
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
			delta := int(gtx.Metric.PxToDp(int(cur - sp.last)))
			if reverse {
				delta = -delta
			}
			if parent == layout.Horizontal && (strings.EqualFold(n.Type, "sidebar") || strings.EqualFold(n.Type, "inspector")) {
				width := max(1, min(4096, a.panelWidth(n)+delta))
				if n.Max > 0 {
					width = min(width, n.Max)
				}
				width = max(width, n.Min)
				if strings.EqualFold(n.Type, "sidebar") {
					a.panels.SessionWidth = width
				} else {
					a.panels.InspectorWidth = width
				}
			} else {
				a.splits[id] += delta
				sp.last = cur
			}
		case pointer.Release, pointer.Cancel:
			if sp.dragging && (strings.EqualFold(n.Type, "sidebar") || strings.EqualFold(n.Type, "inspector")) {
				a.savePanels()
			}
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
