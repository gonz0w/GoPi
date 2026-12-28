package gui

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func (a *App) turnSummaryAt(indices []int, i int) bool {
	b := &a.blocks[indices[i]]
	if b.RunID == "" || b.Kind != "assistant" || !b.Completed {
		return false
	}
	for _, idx := range indices[i+1:] {
		next := &a.blocks[idx]
		if next.Kind == "user" {
			break
		}
		if next.RunID == b.RunID && next.Kind == "assistant" && next.Completed {
			return false
		}
	}
	return true
}

type markdownEntry struct {
	source string
	parts  []markdownPart
}
type markdownCache struct {
	entries [32]markdownEntry
	next    int
}

const maxCachedMarkdown = 64 << 10

// Store text and rune ranges only. Width, theme and selection remain live.
func (c *markdownCache) parts(source string) []markdownPart {
	if len(source) > maxCachedMarkdown {
		return parseMarkdown(source)
	}
	for i := range c.entries {
		if c.entries[i].source == source {
			return c.entries[i].parts
		}
	}
	parts := parseMarkdown(source)
	for i := range parts {
		parts[i].marks = markText(parts[i])
	}
	c.entries[c.next] = markdownEntry{source, parts}
	c.next = (c.next + 1) % len(c.entries)
	return parts
}

type textMark struct {
	start, end int
	kind       string
	ref        string
}

var syntaxPattern = regexp.MustCompile(`//[^\n]*|#[^\n]*|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\b(?:func|package|import|type|struct|interface|return|var|let|const|if|else|for|range|go|defer|switch|case|class|def|function|true|false|null|nil|[0-9]+)\b`)
var filePattern = regexp.MustCompile(`(?:[\w.-]+/|/)*[\w-]+\.(?:go|mod|sum|md|txt|json|ya?ml|toml|rs|py|[jt]sx?|sh|c|h|cpp|java|zig|sql|html|css)(?::[0-9]+(?::[0-9]+)?)?\b`)

func markText(part markdownPart) []textMark {
	if len(part.Text) > 8192 {
		return nil
	}
	pattern := filePattern
	if part.Kind == "code" {
		pattern = syntaxPattern
	} else if !strings.Contains(part.Text, ".") {
		return nil
	}
	var marks []textMark
	prev, pos := 0, 0
	for _, at := range pattern.FindAllStringIndex(part.Text, 96) {
		token := part.Text[at[0]:at[1]]
		pos += utf8.RuneCountInString(part.Text[prev:at[0]])
		m := textMark{start: pos, end: pos + utf8.RuneCountInString(token), kind: "accent"}
		if part.Kind != "code" {
			m.ref = token
		} else {
			switch token[0] {
			case '/', '#':
				m.kind = "comment"
			case '"', 39:
				m.kind = "string"
			}
		}
		marks = append(marks, m)
		prev, pos = at[1], m.end
	}
	return marks
}

// Keep one selectable text surface. Clip additional foreground colors to
// the shaped rune regions so wrapping and pointer selection agree.
func (a *App) markedLabel(gtx layout.Context, id string, label material.LabelStyle, marks []textMark) layout.Dimensions {
	dims := a.layoutSelectableLabel(gtx, id, label)
	state := a.textSelect[id]
	if len(marks) == 0 || state.SelectionLen() != 0 {
		return dims
	}
	for _, role := range []struct {
		kind string
		col  color.NRGBA
	}{{"accent", a.pal.Accent}, {"string", a.pal.Success}, {"comment", a.pal.Secondary}} {
		var regions []widget.Region
		for _, m := range marks {
			if m.kind == role.kind {
				regions = append(regions, state.Regions(m.start, m.end, nil)...)
			}
		}
		if len(regions) == 0 {
			continue
		}
		var path clip.Path
		path.Begin(gtx.Ops)
		for _, r := range regions {
			b := r.Bounds
			path.MoveTo(f32.Pt(float32(b.Min.X), float32(b.Min.Y)))
			path.LineTo(f32.Pt(float32(b.Max.X), float32(b.Min.Y)))
			path.LineTo(f32.Pt(float32(b.Max.X), float32(b.Max.Y)))
			path.LineTo(f32.Pt(float32(b.Min.X), float32(b.Max.Y)))
			path.Close()
		}
		mask := clip.Outline{Path: path.End()}.Op().Push(gtx.Ops)
		label.Color = role.col
		label.Layout(gtx)
		mask.Pop()
	}
	return dims
}

func (a *App) startCopyPick(blocks []block) {
	var items []pickItem
	add := func(title, value string) {
		if len(items) < 64 && strings.TrimSpace(value) != "" {
			items = append(items, pickItem{ID: fmt.Sprint(len(items)), Title: title, Desc: clipRunes(value[:min(len(value), 512)], 80), copyValue: value})
		}
	}
	for i := len(blocks) - 1; i >= 0 && len(items) < 64 && i >= len(blocks)-32; i-- {
		b := &blocks[i]
		if !isConversationBlock(*b) || isBufferedModelBlock(*b) {
			continue
		}
		add("Copy "+b.Kind, b.Text)
		if !b.Completed || len(b.Text) > maxCachedMarkdown || (b.Kind != "assistant" && b.Kind != "workflow") {
			continue
		}
		for _, p := range a.markdown.parts(b.Text) {
			if len(items) >= 64 {
				break
			}
			if p.Kind == "code" {
				add("Copy code "+p.Language, p.Text)
			}
			for _, m := range p.marks {
				if m.ref != "" {
					add("Copy file reference", m.ref)
				}
			}
		}
	}
	if len(items) == 0 {
		a.announceInfo("Nothing to copy")
		return
	}
	a.openPick(pickCopy, "Copy from recent messages", items)
}

func (a *App) hasCopyParts(b *block) bool {
	if b.Collapsed || !b.Completed || len(b.Text) > maxCachedMarkdown || (b.Kind != "assistant" && b.Kind != "workflow") {
		return false
	}
	for _, p := range a.markdown.parts(b.Text) {
		if p.Kind == "code" || len(p.marks) > 0 {
			return true
		}
	}
	return false
}

func (a *App) copyTranscript(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	a.clipText = text
	a.announceSuccess("Copied")
}
