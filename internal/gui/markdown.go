package gui

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

type markdownPart struct {
	marks    []textMark
	Kind     string
	Text     string
	Language string
	Level    int
}

func parseMarkdown(source string) (parts []markdownPart) {
	defer func() {
		if recover() != nil {
			parts = []markdownPart{{Kind: "paragraph", Text: source}}
		}
	}()
	raw := []byte(source)
	doc := goldmark.New().Parser().Parse(text.NewReader(raw))
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Heading:
			parts = appendTextPart(parts, markdownPart{Kind: "heading", Text: inlineText(n, raw), Level: n.Level})
		case *ast.Paragraph:
			parts = appendTextPart(parts, markdownPart{Kind: "paragraph", Text: inlineText(n, raw)})
		case *ast.TextBlock:
			parts = appendTextPart(parts, markdownPart{Kind: "paragraph", Text: inlineText(n, raw)})
		case *ast.FencedCodeBlock:
			parts = append(parts, markdownPart{Kind: "code", Text: blockLines(n, raw), Language: string(n.Language(raw))})
		case *ast.CodeBlock:
			parts = append(parts, markdownPart{Kind: "code", Text: blockLines(n, raw)})
		case *ast.List:
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				prefix := "• "
				if n.IsOrdered() {
					prefix = "1. "
				}
				parts = appendTextPart(parts, markdownPart{Kind: "list", Text: prefix + strings.TrimSpace(inlineText(item, raw))})
			}
		case *ast.Blockquote:
			parts = appendTextPart(parts, markdownPart{Kind: "quote", Text: inlineText(n, raw)})
		case *ast.HTMLBlock:
			parts = appendTextPart(parts, markdownPart{Kind: "paragraph", Text: blockLines(n, raw)})
		default:
			parts = appendTextPart(parts, markdownPart{Kind: "paragraph", Text: inlineText(n, raw)})
		}
	}
	if len(parts) == 0 && source != "" {
		return []markdownPart{{Kind: "paragraph", Text: source}}
	}
	return parts
}

func appendTextPart(parts []markdownPart, part markdownPart) []markdownPart {
	part.Text = strings.TrimSpace(part.Text)
	if part.Text != "" {
		return append(parts, part)
	}
	return parts
}

func inlineText(root ast.Node, source []byte) string {
	var out strings.Builder
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if node == root {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Text:
			if entering {
				out.Write(n.Segment.Value(source))
				if n.HardLineBreak() || n.SoftLineBreak() {
					out.WriteByte('\n')
				}
			}
		case *ast.CodeSpan:
			if entering {
				out.WriteByte('`')
				out.Write(n.Text(source))
				out.WriteByte('`')
				return ast.WalkSkipChildren, nil
			}
		case *ast.Link:
			if !entering && len(n.Destination) > 0 {
				out.WriteString(" (")
				out.Write(n.Destination)
				out.WriteByte(')')
			}
		case *ast.AutoLink:
			if entering {
				out.Write(n.URL(source))
				return ast.WalkSkipChildren, nil
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(out.String())
}

type lineReader interface {
	Lines() *text.Segments
}

func blockLines(node lineReader, source []byte) string {
	var out strings.Builder
	lines := node.Lines()
	for i := 0; i < lines.Len(); i++ {
		segment := lines.At(i)
		out.Write(segment.Value(source))
	}
	return strings.TrimSuffix(out.String(), "\n")
}
