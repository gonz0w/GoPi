package uilayout

import (
	"fmt"
	"math"
	"strings"

	"forge/internal/uiyaml"
)

type Diagnostic = uiyaml.Diagnostic

var nodeTypes = map[string]struct{}{
	"column": {}, "row": {}, "header": {}, "sidebar": {},
	"conversation": {}, "composer": {}, "statusbar": {},
	"inspector": {}, "spacer": {},
}

// Validate checks semantic layout constraints and attaches source to each issue.
func Validate(l Layout, source string) []Diagnostic {
	return l.Validate(source)
}

func (l Layout) Validate(source string) []Diagnostic {
	var out []Diagnostic
	add := func(path, message string) {
		out = append(out, Diagnostic{Source: source, Path: path, Message: message})
	}
	if strings.TrimSpace(l.ID) == "" {
		add("id", "must not be empty")
	}
	validateNonNegative := func(path string, value int) {
		if value < 0 {
			add(path, "must be non-negative")
		}
	}
	validateNonNegative("conversation.max_width", l.Conversation.MaxWidth)
	validateNonNegative("conversation.padding", l.Conversation.Padding)
	validateNonNegative("conversation.message_gap", l.Conversation.MessageGap)
	validateNonNegative("conversation.assistant_line_threshold", l.Conversation.AssistantLineThreshold)
	validateNonNegative("conversation.tool_line_threshold", l.Conversation.ToolLineThreshold)
	validateNonNegative("conversation.reasoning_line_threshold", l.Conversation.ReasoningLineThreshold)
	validateNonNegative("conversation.preview_lines", l.Conversation.PreviewLines)
	validateNonNegative("responsive.compact_breakpoint", l.Responsive.CompactBreakpoint)
	validateNonNegative("responsive.wide_breakpoint", l.Responsive.WideBreakpoint)
	validateNonNegative("sidebar.default_width", l.Sidebar.DefaultWidth)
	validateNonNegative("sidebar.min_width", l.Sidebar.MinWidth)
	validateNonNegative("sidebar.max_width", l.Sidebar.MaxWidth)
	if l.Responsive.WideBreakpoint > 0 && l.Responsive.CompactBreakpoint > l.Responsive.WideBreakpoint {
		add("responsive.compact_breakpoint", "must not exceed wide_breakpoint")
	}
	if l.Sidebar.MaxWidth > 0 && l.Sidebar.MinWidth > l.Sidebar.MaxWidth {
		add("sidebar.min_width", "must not exceed max_width")
	}
	if l.Sidebar.DefaultWidth > 0 {
		if l.Sidebar.MinWidth > 0 && l.Sidebar.DefaultWidth < l.Sidebar.MinWidth {
			add("sidebar.default_width", "must be at least min_width")
		}
		if l.Sidebar.MaxWidth > 0 && l.Sidebar.DefaultWidth > l.Sidebar.MaxWidth {
			add("sidebar.default_width", "must not exceed max_width")
		}
	}
	validateNode(l.Root, "root", add)
	return out
}

func validateNode(n Node, path string, add func(string, string)) {
	if _, ok := nodeTypes[n.Type]; !ok {
		if n.Type == "" {
			add(path+".type", "must not be empty")
		} else {
			add(path+".type", fmt.Sprintf("unknown node type %q", n.Type))
		}
	}
	values := []struct {
		name  string
		value int
	}{{"width", n.Width}, {"height", n.Height}, {"min", n.Min}, {"max", n.Max}}
	for _, value := range values {
		if value.value < 0 {
			add(path+"."+value.name, "must be non-negative")
		}
	}
	if n.Grow < 0 || math.IsNaN(float64(n.Grow)) || math.IsInf(float64(n.Grow), 0) {
		add(path+".grow", "must be a finite non-negative number")
	}
	if n.Max > 0 && n.Min > n.Max {
		add(path+".min", "must not exceed max")
	}
	for i, child := range n.Children {
		validateNode(child, fmt.Sprintf("%s.children[%d]", path, i), add)
	}
}

func diagnosticsError(kind string, diagnostics []Diagnostic) error {
	if len(diagnostics) == 0 {
		return nil
	}
	return fmt.Errorf("%s validation: %s", kind, diagnostics[0].Error())
}
