package gui

import (
	"strings"
	"testing"
)

func TestParseMarkdownProducesEditorialParts(t *testing.T) {
	parts := parseMarkdown("# Heading\n\nA **strong** and *quiet* [link](https://example.com) with `code`.\n\n- one\n- two\n\n```go\nfmt.Println(1)\n```\n")
	if len(parts) != 5 {
		t.Fatalf("parts=%+v", parts)
	}
	if parts[0].Kind != "heading" || parts[0].Text != "Heading" {
		t.Fatalf("heading=%+v", parts[0])
	}
	paragraph := parts[1].Text
	if strings.Contains(paragraph, "**") || strings.Contains(paragraph, "*quiet*") || !strings.Contains(paragraph, "link (https://example.com)") || !strings.Contains(paragraph, "`code`") {
		t.Fatalf("paragraph=%q", paragraph)
	}
	if parts[4].Kind != "code" || parts[4].Language != "go" || parts[4].Text != "fmt.Println(1)" {
		t.Fatalf("code=%+v", parts[4])
	}
}

func TestParseMarkdownPlainTextFallback(t *testing.T) {
	parts := parseMarkdown("unfinished **stream")
	if len(parts) != 1 || parts[0].Text == "" {
		t.Fatalf("parts=%+v", parts)
	}
}
