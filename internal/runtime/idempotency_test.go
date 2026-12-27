package runtime

import (
	"encoding/json"
	"testing"
)

func TestWithIdempotencyKeyAddsAndPreservesKey(t *testing.T) {
	raw := withIdempotencyKey(json.RawMessage(`{"action":"draft"}`), "run:node:lifecycle.backlog")
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if value["idempotency_key"] != "run:node:lifecycle.backlog" {
		t.Fatalf("value = %+v", value)
	}

	original := json.RawMessage(`{"idempotency_key":"caller"}`)
	if got := string(withIdempotencyKey(original, "generated")); got != string(original) {
		t.Fatalf("existing key changed: %s", got)
	}
}

func TestWithIdempotencyKeyLeavesInvalidInputUntouched(t *testing.T) {
	original := json.RawMessage(`not-json`)
	if got := string(withIdempotencyKey(original, "generated")); got != string(original) {
		t.Fatalf("invalid input changed: %s", got)
	}
}
