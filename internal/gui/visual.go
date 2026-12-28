package gui

import (
	"image/color"
	"strings"

	"forge/internal/theme"
)

type contentVisual struct {
	FG     color.NRGBA
	Accent color.NRGBA
	BG     color.NRGBA
	Border color.NRGBA
	Prefix string
}

func (a *App) visualFor(kind string) contentVisual {
	role := visualRole(kind)
	style := a.theme.Role(role)
	if kind == "warning" {
		style = theme.Style{FG: a.theme.Semantic.Text.Primary, PrefixFG: a.theme.Semantic.Awareness.Warning}
	}
	fg := parseColor(style.FG, a.pal.Fg)
	if style.Faint {
		fg = mix(fg, a.pal.Secondary, 0.35)
	}
	accent := parseColor(first(style.Border, style.PrefixFG, style.FG), a.pal.Accent)
	bg := visualFallbackBG(a.pal, role, accent)
	bg = parseColor(style.BG, bg)
	border := parseColor(style.Border, mix(bg, accent, 0.24))
	return contentVisual{FG: fg, Accent: accent, BG: bg, Border: border, Prefix: style.Prefix}
}

func visualRole(kind string) string {
	switch strings.ToLower(kind) {
	case "agent", "model", "assistant":
		return "assistant"
	case "reasoning", "thinking":
		return "thinking"
	case "tool", "sandbox", "out":
		return "tool"
	case "workflow", "graph":
		return "graph"
	case "error", "deny":
		return "error"
	case "user":
		return "user"
	default:
		return "system"
	}
}

func visualFallbackBG(p palette, role string, accent color.NRGBA) color.NRGBA {
	switch role {
	case "tool":
		return p.ToolBG
	case "user":
		return mix(p.Card, accent, 0.08)
	case "thinking":
		return mix(p.Card, accent, 0.055)
	case "graph":
		return mix(p.Card, accent, 0.065)
	case "error":
		return mix(p.Card, p.Danger, 0.07)
	default:
		return mix(p.Card, accent, 0.035)
	}
}

func (a *App) statusColor(status string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "denied", "error", "blocked":
		return a.pal.Danger
	case "complete", "completed", "allowed", "verified", "done", "success", "passed", "ok":
		return a.pal.Success
	case "retrying", "warning", "degraded", "cancelled", "canceled", "stopping":
		return a.pal.Warning
	case "queued", "preparing", "running", "streaming", "writing", "thinking", "active", "in progress":
		return a.pal.Info
	default:
		return a.pal.Muted
	}
}

func (a *App) transcriptVisual(kind string) contentVisual {
	v := a.visualFor(kind)
	switch kind {
	case "assistant", "thinking":
		v.BG = color.NRGBA{}
		v.Border = color.NRGBA{}
		v.FG = a.pal.Fg
		if kind == "thinking" {
			v.FG = a.pal.Secondary
		}
	case "user":
		v.FG = a.pal.Fg
		v.BG = mix(a.pal.Bg, v.Accent, 0.09)
		v.Border = color.NRGBA{}
	}
	return v
}
