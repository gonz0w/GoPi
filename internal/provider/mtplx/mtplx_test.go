package mtplx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"forge/internal/model"
)

func TestStreamUsesMTPLXIdentityHeaders(t *testing.T) {
	requests := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path=%q", r.URL.Path)
		}
		if got := r.Header.Get("X-MTPLX-Session-ID"); got != "session-1" {
			t.Errorf("session header=%q", got)
		}
		if got := r.Header.Get("X-MTPLX-Request-ID"); got != "request-1" {
			t.Errorf("request header=%q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	client := New("coding", "test-model", srv.URL+"/v1", "none")
	stream, err := client.Stream(context.Background(), model.Request{
		SessionID: "session-1", RequestID: "request-1",
		Messages: []model.Message{{Role: "user", Content: "hello"}},
		ResponseFormat: &model.ResponseFormat{
			Type: "json_schema", Name: "answer", Strict: true,
			Schema: map[string]any{"type": "object"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for range stream {
	}
	body := <-requests
	format := body["response_format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatalf("response format=%+v", format)
	}
}

func TestCountTokensTranslatesRequestAndUsesMTPLXHeaders(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages/count_tokens" {
			t.Errorf("path=%q", r.URL.Path)
		}
		if got := r.Header.Get("X-MTPLX-Session-ID"); got != "session-2" {
			t.Errorf("session header=%q", got)
		}
		if got := r.Header.Get("X-MTPLX-Request-ID"); got != "request-2" {
			t.Errorf("request header=%q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":321}`))
	}))
	defer srv.Close()

	client := New("coding", "test-model", srv.URL+"/v1", "none")
	count, err := client.CountTokens(context.Background(), model.Request{
		SessionID: "session-2", RequestID: "request-2", MaxTokens: 100,
		Messages: []model.Message{
			{Role: "system", Content: "instructions"},
			{Role: "user", Content: "question"},
		},
		Tools: []model.ToolSpec{{Name: "files.read", Description: "Read a file"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 321 {
		t.Fatalf("count=%d", count)
	}
	if body["model"] != "test-model" || body["system"] != "instructions" {
		t.Fatalf("body=%+v", body)
	}
	messages := body["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["role"] != "user" {
		t.Fatalf("messages=%+v", messages)
	}
	tools := body["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "files.read" {
		t.Fatalf("tools=%+v", tools)
	}
}

func TestCapabilities(t *testing.T) {
	capabilities := New("coding", "test-model", "http://localhost/v1", "none").Capabilities()
	if !capabilities.ExactTokenCount || !capabilities.StructuredOutput || !capabilities.SessionAffinity ||
		!capabilities.CacheTelemetry || capabilities.Embeddings || capabilities.Reranking {
		t.Fatalf("capabilities=%+v", capabilities)
	}
}
