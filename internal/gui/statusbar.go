package gui

import (
	"strings"

	"forge/internal/tpl"
	"forge/internal/uiyaml"
)

type statusText struct {
	text  string
	style string
}

type statusBarView struct {
	fontSize int
	padding  int
	sep      string
	left     []statusText
	center   []statusText
	right    []statusText
}

func resolveStatusBar(bar uiyaml.StatusBar, vars map[string]any, compact bool) statusBarView {
	if len(bar.Segments) == 0 && !bar.Replace {
		bar = uiyaml.DefaultStatusBar()
	}
	view := statusBarView{fontSize: bar.FontSize, padding: bar.Padding, sep: bar.Sep}
	if view.fontSize <= 0 && !bar.FontSizeSet {
		view.fontSize = 12
	}
	if view.padding <= 0 && !bar.PaddingSet {
		view.padding = 16
	}
	if view.sep == "" && !bar.SepSet {
		view.sep = "·"
	}
	for _, segment := range bar.Segments {
		if compact && segment.HideOnCompact {
			continue
		}
		text := strings.TrimSpace(tpl.Expand(segment.Text, vars))
		if text == "" {
			continue
		}
		item := statusText{text: text, style: strings.TrimSpace(tpl.Expand(segment.Style, vars))}
		switch {
		case segment.Center():
			view.center = append(view.center, item)
		case segment.Right():
			view.right = append(view.right, item)
		default:
			view.left = append(view.left, item)
		}
	}
	return view
}

type statusGeometry struct {
	leftX, centerX, rightX int
	centerWidth            int
}

func placeStatusLanes(width, leftWidth, centerWidth, rightWidth, gap int) statusGeometry {
	if width < 0 {
		width = 0
	}
	if gap < 0 {
		gap = 0
	}
	side := max(leftWidth, rightWidth)
	available := width - 2*side
	if centerWidth > 0 {
		available -= 2 * gap
	}
	if available < 0 {
		available = 0
	}
	if centerWidth > available {
		centerWidth = available
	}
	return statusGeometry{
		centerX:     (width - centerWidth) / 2,
		rightX:      max(0, width-rightWidth),
		centerWidth: centerWidth,
	}
}

func (a *App) statusStyle() string {
	status := strings.ToLower(strings.TrimSpace(a.status))
	switch {
	case status == "error" || a.err != "":
		return "notice_error"
	case status == "cancelled":
		return "notice_warning"
	case a.busy || (status != "" && status != "ready"):
		return "notice_info"
	default:
		return "meta"
	}
}
