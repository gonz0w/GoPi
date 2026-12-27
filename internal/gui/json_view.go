package gui

import (
	"encoding/json"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

func normalizedDetailJSON(item *activityItem) string {
	if item == nil {
		return ""
	}
	value, fallback := mergedActivityData(item)
	if value == nil {
		return fallback
	}
	if object, ok := value.(map[string]any); ok {
		for _, key := range []string{"status", "duration_ms", "call_id", "request_id", "node", "type", "tool", "name", "agent"} {
			delete(object, key)
		}
		if hasVisibleContent(item.Text) {
			for _, key := range []string{"output", "stdout", "stderr", "error", "reason", "message", "result"} {
				delete(object, key)
			}
		}
		pruneEmptyJSON(object)
		if len(object) == 0 {
			return ""
		}
		value = object
	}
	formatted, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return item.Raw
	}
	return string(formatted)
}

func mergedActivityData(item *activityItem) (any, string) {
	merged := map[string]any{}
	fallback := item.Raw
	merge := func(raw string) {
		if !hasVisibleContent(raw) {
			return
		}
		var object map[string]any
		if json.Unmarshal([]byte(raw), &object) != nil {
			fallback = raw
			return
		}
		for key, value := range object {
			merged[key] = value
		}
	}
	for _, detail := range item.Events {
		merge(detail.Raw)
	}
	if len(item.Events) == 0 {
		merge(item.Raw)
	}
	if len(merged) == 0 {
		return nil, fallback
	}
	return merged, fallback
}

func pruneEmptyJSON(object map[string]any) {
	for key, value := range object {
		switch typed := value.(type) {
		case nil:
			delete(object, key)
		case string:
			if strings.TrimSpace(typed) == "" {
				delete(object, key)
			}
		case map[string]any:
			pruneEmptyJSON(typed)
			if len(typed) == 0 {
				delete(object, key)
			}
		case []any:
			if len(typed) == 0 {
				delete(object, key)
			}
		}
	}
}

func formattedJSON(text string) (string, bool) {
	var value any
	if json.Unmarshal([]byte(text), &value) != nil {
		return text, false
	}
	formatted, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return text, false
	}
	return string(formatted), true
}

func (a *App) layoutJSON(gtx layout.Context, text string) layout.Dimensions {
	formatted, ok := formattedJSON(text)
	if !ok {
		return a.layoutCodeText(gtx, text, a.pal.CodeFG)
	}
	lines := strings.Split(formatted, "\n")
	children := make([]layout.FlexChild, 0, len(lines))
	for _, line := range lines {
		line := line
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutJSONLine(gtx, line)
		}))
	}
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := macro.Stop()
	radius := a.theme.Semantic.Radii.Small
	if radius <= 0 {
		radius = 6
	}
	a.paintSurface(gtx, dims.Size, a.pal.CodeBG, a.pal.CodeBorder, unit.Dp(radius))
	call.Add(gtx.Ops)
	return dims
}

func (a *App) layoutJSONLine(gtx layout.Context, line string) layout.Dimensions {
	colon := jsonKeyColon(line)
	if colon < 0 {
		return a.layoutCodeText(gtx, line, jsonValueColor(a, strings.TrimSpace(line)))
	}
	key := line[:colon+1] + " "
	value := strings.TrimSpace(line[colon+1:])
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutCodeText(gtx, key, a.visualFor("assistant").Accent)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return a.layoutCodeText(gtx, value, jsonValueColor(a, value))
		}),
	)
}

func (a *App) layoutCodeText(gtx layout.Context, text string, fg color.NRGBA) layout.Dimensions {
	label := material.Label(a.th, unit.Sp(11), text)
	label.Color = fg
	label.Font = font.Font{Typeface: "Go Mono"}
	return label.Layout(gtx)
}

func jsonKeyColon(line string) int {
	inString, escaped := false, false
	for index, char := range line {
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' && inString {
			escaped = true
			continue
		}
		if char == '"' {
			inString = !inString
			continue
		}
		if char == ':' && !inString {
			return index
		}
	}
	return -1
}

func jsonValueColor(a *App, value string) color.NRGBA {
	value = strings.TrimSpace(value)
	if value == "" {
		return a.pal.CodeFG
	}
	switch value[0] {
	case '"':
		return a.visualFor("user").Accent
	case 't', 'f':
		return a.pal.Info
	case 'n':
		return a.pal.Muted
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return a.visualFor("workflow").Accent
	default:
		return a.pal.CodeFG
	}
}
