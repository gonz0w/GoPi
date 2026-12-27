package theme

import (
	"fmt"
	"strconv"
	"strings"

	"forge/internal/uiyaml"
)

type Diagnostic = uiyaml.Diagnostic

// Validate checks semantic theme constraints and attaches source to each issue.
func Validate(t Theme, source string) []Diagnostic {
	return t.Validate(source)
}

func (t Theme) Validate(source string) []Diagnostic {
	var out []Diagnostic
	add := func(path, message string) {
		out = append(out, Diagnostic{Source: source, Path: path, Message: message})
	}
	if strings.TrimSpace(t.ID) == "" {
		add("id", "must not be empty")
	}

	colors := []struct {
		path  string
		value string
	}{
		{"semantic.surfaces.base", t.Semantic.Surfaces.Base},
		{"semantic.surfaces.sunken", t.Semantic.Surfaces.Sunken},
		{"semantic.surfaces.raised", t.Semantic.Surfaces.Raised},
		{"semantic.surfaces.overlay", t.Semantic.Surfaces.Overlay},
		{"semantic.surfaces.border", t.Semantic.Surfaces.Border},
		{"semantic.text.primary", t.Semantic.Text.Primary},
		{"semantic.text.secondary", t.Semantic.Text.Secondary},
		{"semantic.text.muted", t.Semantic.Text.Muted},
		{"semantic.text.accent", t.Semantic.Text.Accent},
		{"semantic.text.inverse", t.Semantic.Text.Inverse},
		{"semantic.focus.ring", t.Semantic.Focus.Ring},
		{"semantic.selection.fg", t.Semantic.Selection.FG},
		{"semantic.selection.bg", t.Semantic.Selection.BG},
		{"semantic.code.fg", t.Semantic.Code.FG},
		{"semantic.code.bg", t.Semantic.Code.BG},
		{"semantic.code.border", t.Semantic.Code.Border},
		{"semantic.tool.fg", t.Semantic.Tool.FG},
		{"semantic.tool.bg", t.Semantic.Tool.BG},
		{"semantic.tool.border", t.Semantic.Tool.Border},
		{"semantic.awareness.info", t.Semantic.Awareness.Info},
		{"semantic.awareness.success", t.Semantic.Awareness.Success},
		{"semantic.awareness.warning", t.Semantic.Awareness.Warning},
		{"semantic.awareness.error", t.Semantic.Awareness.Error},
	}
	for _, color := range colors {
		if color.value != "" && !validColor(color.value) {
			add(color.path, "must be a supported named color or hex color")
		}
	}

	values := []struct {
		path  string
		value int
	}{
		{"semantic.radii.small", t.Semantic.Radii.Small},
		{"semantic.radii.medium", t.Semantic.Radii.Medium},
		{"semantic.radii.large", t.Semantic.Radii.Large},
		{"semantic.spacing.xs", t.Semantic.Spacing.XS},
		{"semantic.spacing.small", t.Semantic.Spacing.Small},
		{"semantic.spacing.medium", t.Semantic.Spacing.Medium},
		{"semantic.spacing.large", t.Semantic.Spacing.Large},
		{"semantic.spacing.xl", t.Semantic.Spacing.XL},
		{"semantic.density.control_height", t.Semantic.Density.ControlHeight},
		{"semantic.density.row_height", t.Semantic.Density.RowHeight},
		{"motion.fast_ms", t.Motion.FastMS},
		{"motion.normal_ms", t.Motion.NormalMS},
	}
	for _, value := range values {
		if value.value < 0 {
			add(value.path, "must be non-negative")
		}
	}
	if t.Semantic.Density.Mode != "" && !oneOf(t.Semantic.Density.Mode, "compact", "comfortable", "spacious") {
		add("semantic.density.mode", "must be compact, comfortable, or spacious")
	}
	if t.Motion.Mode != "" && !oneOf(t.Motion.Mode, "full", "reduced", "none") {
		add("motion.mode", "must be full, reduced, or none")
	}
	if t.Motion.Easing != "" && !oneOf(t.Motion.Easing, "linear", "ease", "ease-in", "ease-out", "ease-in-out") {
		add("motion.easing", "must be linear, ease, ease-in, ease-out, or ease-in-out")
	}
	if t.Motion.NormalMS > 0 && t.Motion.FastMS > t.Motion.NormalMS {
		add("motion.fast_ms", "must not exceed normal_ms")
	}
	return out
}

func validColor(value string) bool {
	value = strings.TrimSpace(value)
	if oneOf(strings.ToLower(value), "black", "white", "red", "green", "blue", "yellow", "cyan", "magenta", "gray", "grey") {
		return true
	}
	if !strings.HasPrefix(value, "#") || (len(value) != 4 && len(value) != 7 && len(value) != 9) {
		return false
	}
	_, err := strconv.ParseUint(value[1:], 16, 32)
	return err == nil
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func diagnosticsError(kind string, diagnostics []Diagnostic) error {
	if len(diagnostics) == 0 {
		return nil
	}
	return fmt.Errorf("%s validation: %s", kind, diagnostics[0].Error())
}
