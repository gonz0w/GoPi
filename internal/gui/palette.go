package gui

import (
	"image/color"
	"strconv"
	"strings"

	"forge/internal/theme"
)

type palette struct {
	Bg         color.NRGBA
	Fg         color.NRGBA
	Secondary  color.NRGBA
	Muted      color.NRGBA
	Accent     color.NRGBA
	OnAccent   color.NRGBA
	Danger     color.NRGBA
	Info       color.NRGBA
	Success    color.NRGBA
	Warning    color.NRGBA
	Sidebar    color.NRGBA
	Header     color.NRGBA
	Composer   color.NRGBA
	Status     color.NRGBA
	Divider    color.NRGBA
	Card       color.NRGBA
	Selected   color.NRGBA
	OnSelected color.NRGBA
	Modal      color.NRGBA
	Scrim      color.NRGBA
	CodeFG     color.NRGBA
	CodeBG     color.NRGBA
	CodeBorder color.NRGBA
	ToolFG     color.NRGBA
	ToolBG     color.NRGBA
	ToolBorder color.NRGBA
	Focus      color.NRGBA
}

func newPalette(th theme.Theme) palette {
	bg := parseColor(first(th.Semantic.Surfaces.Base, th.Window.BG, th.Modal.BG), hex(0x0B1220ff))
	fg := parseColor(first(th.Semantic.Text.Primary, th.Window.FG, th.Title.FG, th.Assistant.FG), hex(0xE5E7EBff))
	return palette{
		Bg:         bg,
		Fg:         fg,
		Secondary:  parseColor(first(th.Semantic.Text.Secondary, th.Meta.FG), mix(fg, bg, 0.2)),
		Muted:      parseColor(first(th.Semantic.Text.Muted, th.Meta.FG, th.Help.FG), hex(0x6B7280ff)),
		Accent:     parseColor(first(th.Semantic.Text.Accent, th.Assistant.PrefixFG, th.Assistant.Border, th.ModalTitle.FG), hex(0x34D399ff)),
		OnAccent:   parseColor(first(th.Semantic.Text.Inverse, th.ModalSelected.FG), hex(0x042F2Eff)),
		Danger:     parseColor(first(th.Semantic.Awareness.Error, th.ErrorBar.FG, th.Error.PrefixFG), hex(0xF87171ff)),
		Info:       parseColor(first(th.Semantic.Awareness.Info, th.Semantic.Focus.Ring, th.Prompt.FG), hex(0x60A5FAff)),
		Success:    parseColor(first(th.Semantic.Awareness.Success, th.Semantic.Text.Accent, th.Assistant.PrefixFG), hex(0x34D399ff)),
		Warning:    parseColor(first(th.Semantic.Awareness.Warning, th.Tool.PrefixFG, th.Tool.FG), hex(0xFBBF24ff)),
		Sidebar:    parseColor(first(th.Semantic.Surfaces.Raised, th.Sidebar.BG, th.Header.BG, th.StatusBar.BG), hex(0x111827ff)),
		Header:     parseColor(first(th.Semantic.Surfaces.Raised, th.Header.BG, th.Sidebar.BG, th.StatusBar.BG), hex(0x111827ff)),
		Composer:   parseColor(first(th.Semantic.Surfaces.Raised, th.Composer.BG, th.Sidebar.BG), hex(0x111827ff)),
		Status:     parseColor(first(th.StatusBar.BG, th.Sidebar.BG), hex(0x1F2937ff)),
		Divider:    parseColor(first(th.Semantic.Surfaces.Border, th.Divider.FG, th.StatusBarSep.FG, th.Sidebar.Border), hex(0x1F2937ff)),
		Card:       parseColor(th.Semantic.Surfaces.Raised, mix(bg, fg, 0.06)),
		Selected:   parseColor(first(th.Semantic.Selection.BG, th.ModalSelected.BG, th.Assistant.PrefixFG), hex(0x34D399ff)),
		OnSelected: parseColor(first(th.Semantic.Selection.FG, th.ModalSelected.FG), hex(0x042F2Eff)),
		Modal:      parseColor(first(th.Semantic.Surfaces.Overlay, th.Modal.BG), hex(0x111827ff)),
		Scrim:      color.NRGBA{A: 0xB0},
		CodeFG:     parseColor(th.Semantic.Code.FG, fg),
		CodeBG:     parseColor(th.Semantic.Code.BG, mix(bg, fg, 0.05)),
		CodeBorder: parseColor(th.Semantic.Code.Border, parseColor(th.Semantic.Surfaces.Border, mix(bg, fg, 0.12))),
		ToolFG:     parseColor(th.Semantic.Tool.FG, fg),
		ToolBG:     parseColor(th.Semantic.Tool.BG, mix(bg, fg, 0.05)),
		ToolBorder: parseColor(th.Semantic.Tool.Border, parseColor(th.Semantic.Surfaces.Border, mix(bg, fg, 0.12))),
		Focus:      parseColor(th.Semantic.Focus.Ring, parseColor(th.Semantic.Text.Accent, fg)),
	}
}

func (p palette) role(th theme.Theme, kind string) (fg, bar color.NRGBA) {
	st := th.Role(kind)
	fg = parseColor(st.FG, p.Fg)
	bar = parseColor(first(st.Border, st.PrefixFG, st.FG), p.Accent)
	if st.Faint {
		fg = mix(fg, p.Bg, 0.35)
	}
	return fg, bar
}

func parseColor(s string, fallback color.NRGBA) color.NRGBA {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if c, ok := namedColor(s); ok {
		return c
	}
	if c, ok := parseHex(s); ok {
		return c
	}
	return fallback
}

func parseHex(s string) (color.NRGBA, bool) {
	s = strings.TrimPrefix(s, "#")
	switch len(s) {
	case 3:
		r, err1 := strconv.ParseUint(s[0:1]+s[0:1], 16, 8)
		g, err2 := strconv.ParseUint(s[1:2]+s[1:2], 16, 8)
		b, err3 := strconv.ParseUint(s[2:3]+s[2:3], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 0xff}, true
	case 6:
		n, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 0xff}, true
	case 8:
		n, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		return color.NRGBA{R: uint8(n >> 24), G: uint8(n >> 16), B: uint8(n >> 8), A: uint8(n)}, true
	default:
		return color.NRGBA{}, false
	}
}

func namedColor(s string) (color.NRGBA, bool) {
	switch strings.ToLower(s) {
	case "black":
		return hex(0x000000ff), true
	case "white":
		return hex(0xffffffff), true
	case "red":
		return hex(0xff0000ff), true
	case "green":
		return hex(0x00ff00ff), true
	case "blue":
		return hex(0x0000ffff), true
	case "yellow":
		return hex(0xffff00ff), true
	case "cyan":
		return hex(0x00ffffff), true
	case "magenta":
		return hex(0xff00ffff), true
	case "gray", "grey":
		return hex(0x808080ff), true
	default:
		return color.NRGBA{}, false
	}
}

func hex(n uint32) color.NRGBA {
	return color.NRGBA{R: uint8(n >> 24), G: uint8(n >> 16), B: uint8(n >> 8), A: uint8(n)}
}

func mix(a, b color.NRGBA, t float32) color.NRGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	m := func(x, y uint8) uint8 {
		return uint8(float32(x)*(1-t) + float32(y)*t)
	}
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: m(a.A, b.A)}
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
