package model

import "testing"

func TestEstimateToolTokensIncludesSchema(t *testing.T) {
	without := EstimateToolTokens([]ToolSpec{{Name: "read"}})
	with := EstimateToolTokens([]ToolSpec{{
		Name: "read", Description: "Read a workspace file",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}},
	}})
	if without < 0 || with <= without {
		t.Fatalf("tool estimates without=%d with=%d", without, with)
	}
	if EstimateToolTokens(nil) != 0 {
		t.Fatal("empty tools should estimate zero tokens")
	}
}

func TestEstimateResponseFormatTokensIncludesSchema(t *testing.T) {
	without := EstimateResponseFormatTokens(&ResponseFormat{Type: "json_schema", Name: "result"})
	with := EstimateResponseFormatTokens(&ResponseFormat{
		Type: "json_schema", Name: "result",
		Schema: map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "string"}}},
	})
	if without <= 0 || with <= without {
		t.Fatalf("response format estimates without=%d with=%d", without, with)
	}
	if EstimateResponseFormatTokens(nil) != 0 {
		t.Fatal("missing response format should estimate zero tokens")
	}
}
