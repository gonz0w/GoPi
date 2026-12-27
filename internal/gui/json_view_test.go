package gui

import (
	"strings"
	"testing"
)

func TestNormalizedDetailJSONRemovesDisplayedFieldsAndEmptyValues(t *testing.T) {
	item := &activityItem{
		Text: "tests passed",
		Raw:  `{"status":"complete","call_id":"call","output":"tests passed","provider":"openai","usage":{"input":12,"note":""},"agent":""}`,
	}
	got := normalizedDetailJSON(item)
	if strings.Contains(got, "status") || strings.Contains(got, "call_id") || strings.Contains(got, "output") || strings.Contains(got, `"note"`) || strings.Contains(got, `"agent"`) {
		t.Fatalf("duplicated or empty fields remained: %s", got)
	}
	if !strings.Contains(got, `"provider": "openai"`) || !strings.Contains(got, `"input": 12`) {
		t.Fatalf("useful structured fields were lost: %s", got)
	}
}

func TestFormattedJSONRejectsPlainTextAndIndentsObjects(t *testing.T) {
	if got, ok := formattedJSON("plain text"); ok || got != "plain text" {
		t.Fatalf("plain text=%q valid=%t", got, ok)
	}
	got, ok := formattedJSON(`{"a":{"b":true}}`)
	if !ok || !strings.Contains(got, "\n") || !strings.Contains(got, `  "a"`) {
		t.Fatalf("formatted=%q valid=%t", got, ok)
	}
}

func TestNormalizedDetailJSONKeepsStructuredResultWithoutOutputBody(t *testing.T) {
	item := &activityItem{Raw: `{"status":"complete","result":{"files":3,"changed":true}}`}
	got := normalizedDetailJSON(item)
	if !strings.Contains(got, `"result"`) || !strings.Contains(got, `"files": 3`) {
		t.Fatalf("structured result was discarded: %s", got)
	}
}
