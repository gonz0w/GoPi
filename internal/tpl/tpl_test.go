package tpl

import "testing"

func TestExpandDotPath(t *testing.T) {
	vars := map[string]any{
		"model": "grok-4.6",
		"backlog": map[string]any{
			"count": 3,
		},
	}
	got := Expand("{{model}} · {{backlog.count}} open", vars)
	if got != "grok-4.6 · 3 open" {
		t.Fatalf("%q", got)
	}
	if Expand("{{missing}}", vars) != "" {
		t.Fatal("missing")
	}
}
