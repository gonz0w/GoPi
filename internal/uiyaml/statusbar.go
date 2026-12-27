package uiyaml

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Segment struct {
	ID            string `yaml:"id"`
	Text          string `yaml:"text"`
	Style         string `yaml:"style"`
	Align         string `yaml:"align"`
	HideOnCompact bool   `yaml:"hide_on_compact"`
}

type StatusBar struct {
	Replace     bool         `yaml:"replace"`
	Sep         string       `yaml:"sep"`
	SepSet      bool         `yaml:"-"`
	FontSize    int          `yaml:"font_size"`
	FontSizeSet bool         `yaml:"-"`
	Padding     int          `yaml:"padding"`
	PaddingSet  bool         `yaml:"-"`
	Segments    []Segment    `yaml:"segments"`
	Diagnostics []Diagnostic `yaml:"-"`
}

func DefaultStatusBar() StatusBar {
	return StatusBar{
		Sep:         "·",
		SepSet:      true,
		FontSize:    12,
		FontSizeSet: true,
		Padding:     16,
		PaddingSet:  true,
		Segments: []Segment{
			{ID: "model", Text: "{{model}}", Style: "prompt"},
			{ID: "agent", Text: "{{agent}}", Style: "assistant", HideOnCompact: true},
			{ID: "tokens", Text: "{{tokens}}tok", Style: "meta", HideOnCompact: true},
			{ID: "notice", Text: "{{notice.text}}", Style: "{{notice.style}}", Align: "center"},
			{ID: "status", Text: "{{status}}", Style: "{{status_style}}", Align: "right"},
		},
	}
}

func LoadStatusBar(paths ...string) StatusBar {
	bar := DefaultStatusBar()
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			if !os.IsNotExist(err) {
				bar.Diagnostics = append(bar.Diagnostics, Diagnostic{Source: p, Message: err.Error()})
			}
			continue
		}
		var overlay StatusBar
		if err := yaml.Unmarshal(raw, &overlay); err != nil {
			bar.Diagnostics = append(bar.Diagnostics, Diagnostic{Source: p, Message: err.Error()})
			continue
		}
		var fields map[string]yaml.Node
		_ = yaml.Unmarshal(raw, &fields)
		_, overlay.SepSet = fields["sep"]
		_, overlay.FontSizeSet = fields["font_size"]
		_, overlay.PaddingSet = fields["padding"]
		if diagnostics := ValidateStatusBar(overlay, p); len(diagnostics) > 0 {
			bar.Diagnostics = append(bar.Diagnostics, diagnostics...)
			continue
		}
		if overlay.SepSet {
			bar.Sep = overlay.Sep
			bar.SepSet = true
		}
		if overlay.FontSizeSet {
			bar.FontSize = overlay.FontSize
			bar.FontSizeSet = true
		}
		if overlay.PaddingSet {
			bar.Padding = overlay.Padding
			bar.PaddingSet = true
		}
		if overlay.Replace {
			bar.Replace = true
			bar.Segments = overlay.Segments
			continue
		}
		bar.Segments = mergeSegments(bar.Segments, overlay.Segments)
	}
	return bar
}

func ValidateStatusBar(bar StatusBar, source string) []Diagnostic {
	var out []Diagnostic
	if bar.FontSize < 0 || (bar.FontSizeSet && bar.FontSize == 0) {
		out = append(out, Diagnostic{Source: source, Path: "font_size", Message: "must be positive"})
	}
	if bar.Padding < 0 {
		out = append(out, Diagnostic{Source: source, Path: "padding", Message: "must be non-negative"})
	}
	ids := map[string]struct{}{}
	for i, segment := range bar.Segments {
		path := "segments[" + strconv.Itoa(i) + "]"
		if strings.TrimSpace(segment.Text) == "" {
			out = append(out, Diagnostic{Source: source, Path: path + ".text", Message: "must not be empty"})
		}
		if segment.Align != "" && !strings.EqualFold(segment.Align, "left") && !strings.EqualFold(segment.Align, "center") && !strings.EqualFold(segment.Align, "right") {
			out = append(out, Diagnostic{Source: source, Path: path + ".align", Message: "must be left, center, or right"})
		}
		if segment.ID != "" {
			if _, exists := ids[segment.ID]; exists {
				out = append(out, Diagnostic{Source: source, Path: path + ".id", Message: "must be unique"})
			}
			ids[segment.ID] = struct{}{}
		}
	}
	return out
}

func StatusBarPaths(workspace string, packDirs []string) []string {
	var paths []string
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".forge", "statusbar.yaml"))
	}
	if workspace != "" {
		paths = append(paths, filepath.Join(workspace, ".forge", "statusbar.yaml"))
	}
	for _, d := range packDirs {
		paths = append(paths, filepath.Join(d, "statusbar.yaml"))
	}
	return paths
}

func mergeSegments(base, extra []Segment) []Segment {
	idx := map[string]int{}
	out := append([]Segment{}, base...)
	for i, s := range out {
		if s.ID != "" {
			idx[s.ID] = i
		}
	}
	for _, s := range extra {
		if s.ID != "" {
			if i, ok := idx[s.ID]; ok {
				out[i] = s
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

func (s Segment) Right() bool {
	return strings.EqualFold(s.Align, "right")
}

func (s Segment) Center() bool {
	return strings.EqualFold(s.Align, "center")
}
