package gui

import (
	"testing"

	"forge/internal/theme"
)

func TestSemanticPaletteOverridesLegacyRoles(t *testing.T) {
	palette := newPalette(theme.Theme{
		Semantic: theme.SemanticTokens{
			Surfaces:  theme.SurfaceTokens{Base: "#010203", Raised: "#111213", Overlay: "#212223", Border: "#313233"},
			Text:      theme.TextTokens{Primary: "#f1f2f3", Secondary: "#b1b2b3", Muted: "#a1a2a3", Accent: "#818283", Inverse: "#090a0b"},
			Selection: theme.SelectionTokens{FG: "#fafafa", BG: "#414243"},
			Focus:     theme.FocusTokens{Ring: "#515253"},
			Code:      theme.ContentSurfaceTokens{FG: "#616263", BG: "#070809", Border: "#717273"},
			Tool:      theme.ContentSurfaceTokens{FG: "#919293", BG: "#171819", Border: "#a1a2a3"},
			Awareness: theme.AwarenessTokens{Info: "#111111", Success: "#222222", Warning: "#333333", Error: "#444444"},
		},
		Window: theme.Style{BG: "#ffffff", FG: "#000000"},
	})
	if palette.Bg != parseColor("#010203", palette.Bg) || palette.Fg != parseColor("#f1f2f3", palette.Fg) || palette.Secondary != parseColor("#b1b2b3", palette.Secondary) ||
		palette.Selected != parseColor("#414243", palette.Selected) || palette.CodeBG != parseColor("#070809", palette.CodeBG) ||
		palette.CodeBorder != parseColor("#717273", palette.CodeBorder) || palette.ToolBorder != parseColor("#a1a2a3", palette.ToolBorder) || palette.Focus != parseColor("#515253", palette.Focus) ||
		palette.Info != parseColor("#111111", palette.Info) || palette.Success != parseColor("#222222", palette.Success) || palette.Warning != parseColor("#333333", palette.Warning) || palette.Danger != parseColor("#444444", palette.Danger) {
		t.Fatalf("semantic palette not applied: %+v", palette)
	}
}

func TestContentVisualUsesThemeRolesAndIndependentStatusColors(t *testing.T) {
	themeValue := theme.Theme{
		Semantic: theme.SemanticTokens{
			Surfaces:  theme.SurfaceTokens{Base: "#010203", Raised: "#111213", Border: "#313233"},
			Text:      theme.TextTokens{Primary: "#f1f2f3", Secondary: "#b1b2b3", Accent: "#818283"},
			Awareness: theme.AwarenessTokens{Info: "#111111", Success: "#222222", Warning: "#333333", Error: "#444444"},
		},
		Graph: theme.Style{Prefix: "Workflow", FG: "#abcdef", BG: "#102030", Border: "#405060"},
	}
	a := &App{theme: themeValue, pal: newPalette(themeValue)}
	visual := a.visualFor("workflow")
	if visual.Prefix != "Workflow" || visual.FG != parseColor("#abcdef", visual.FG) || visual.BG != parseColor("#102030", visual.BG) || visual.Border != parseColor("#405060", visual.Border) {
		t.Fatalf("workflow visual=%+v", visual)
	}
	if a.statusColor("running") != a.pal.Info || a.statusColor("retrying") != a.pal.Warning || a.statusColor("failed") != a.pal.Danger || a.statusColor("complete") != a.pal.Success {
		t.Fatal("semantic statuses did not retain independent awareness colors")
	}
}
