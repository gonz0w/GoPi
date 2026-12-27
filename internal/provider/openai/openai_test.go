package openai

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"forge/internal/model"
)

func TestStreamParsesTextAndTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MTPLX-Session-ID") != "" || r.Header.Get("X-MTPLX-Request-ID") != "" ||
			r.Header.Get("X-Session-ID") != "" || r.Header.Get("X-Request-ID") != "" {
			t.Errorf("generic OpenAI request included backend-specific identity headers: %+v", r.Header)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"files.read\",\"arguments\":\"{\\\"path\\\":\\\"a.go\\\"}\"}}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()
	c := New("coding", "qwen", srv.URL, "none")
	ch, err := c.Stream(context.Background(), model.Request{
		Messages:  []model.Message{{Role: "user", Content: "hi"}},
		SessionID: "internal-session", RequestID: "internal-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	var text string
	var tools int
	for ev := range ch {
		if ev.Type == model.TextDelta {
			text += ev.Text
		}
		if ev.Type == model.ToolCallEnd && ev.ToolCall != nil {
			tools++
			if ev.ToolCall.Name != "files.read" {
				t.Fatalf("%+v", ev.ToolCall)
			}
		}
	}
	if text != "Hi" || tools != 1 {
		t.Fatalf("text=%q tools=%d", text, tools)
	}
}

func TestHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", 500)
	}))
	defer srv.Close()
	c := New("coding", "qwen", srv.URL, "")
	_, err := c.Stream(context.Background(), model.Request{Messages: []model.Message{{Role: "user", Content: "x"}}})
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err=%v", err)
	}
}

func TestStreamParsesUsageAndCachedTokens(t *testing.T) {
	body := "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":123,\"completion_tokens\":17,\"prompt_tokens_details\":{\"cached_tokens\":80}}}\n\ndata: [DONE]\n\n"
	events := streamEvents(t, body)
	for _, ev := range events {
		if ev.Type == model.UsageEvent && ev.Usage != nil {
			if ev.Usage.InputTokens != 123 || ev.Usage.OutputTokens != 17 || ev.Usage.CachedInputTokens != 80 {
				t.Fatalf("usage=%+v", ev.Usage)
			}
			return
		}
	}
	t.Fatal("missing usage event")
}

func TestStreamReadsUsageAfterFinishReason(t *testing.T) {
	body := strings.Join([]string{
		`data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":123,"completion_tokens":17,"prompt_tokens_details":{"cached_tokens":80}}}`,
		`data: [DONE]`,
		"",
	}, "\n\n")
	events := streamEvents(t, body)
	usageIndex, completedIndex := -1, -1
	for i, ev := range events {
		switch ev.Type {
		case model.UsageEvent:
			usageIndex = i
			if ev.Usage == nil || ev.Usage.InputTokens != 123 || ev.Usage.CachedInputTokens != 80 {
				t.Fatalf("usage = %+v", ev.Usage)
			}
		case model.CompletedEvent:
			completedIndex = i
		}
	}
	if usageIndex < 0 || completedIndex < 0 || usageIndex > completedIndex {
		t.Fatalf("events = %+v", events)
	}
}

func TestStreamParsesProviderStats(t *testing.T) {
	body := "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":123,\"completion_tokens\":17},\"mtplx_stats\":{\"ram_cached_tokens\":80,\"ssd_cached_tokens\":20}}\n\ndata: [DONE]\n\n"
	events := streamEvents(t, body)
	for _, ev := range events {
		if ev.Type != model.UsageEvent || ev.Usage == nil {
			continue
		}
		if ev.Usage.ProviderStats["ram_cached_tokens"] != float64(80) || ev.Usage.ProviderStats["ssd_cached_tokens"] != float64(20) {
			t.Fatalf("provider stats=%+v", ev.Usage.ProviderStats)
		}
		return
	}
	t.Fatal("missing usage event")
}

func TestBuildRequestIncludesJSONSchemaResponseFormat(t *testing.T) {
	req := buildRequest("test-model", model.Request{ResponseFormat: &model.ResponseFormat{
		Type: "json_schema", Name: "result", Strict: true,
		Schema: map[string]any{"type": "object", "required": []string{"answer"}},
	}})
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	format := body["response_format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatalf("response format=%+v", format)
	}
	schema := format["json_schema"].(map[string]any)
	if schema["name"] != "result" || schema["strict"] != true {
		t.Fatalf("json schema=%+v", schema)
	}
}

func TestBuildRequestPreservesExplicitZeroTemperature(t *testing.T) {
	tests := []struct {
		name string
		req  model.Request
		want bool
	}{
		{name: "unset zero", req: model.Request{}, want: false},
		{name: "explicit zero", req: model.Request{TemperatureSet: true}, want: true},
		{name: "legacy nonzero", req: model.Request{Temperature: 0.5}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(buildRequest("test-model", tc.req))
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(data, &body); err != nil {
				t.Fatal(err)
			}
			value, present := body["temperature"]
			if present != tc.want {
				t.Fatalf("temperature present=%v value=%v", present, value)
			}
			if tc.req.TemperatureSet && value != float64(0) {
				t.Fatalf("temperature=%v", value)
			}
		})
	}
}

func TestClientUsesStreamSafeHeaderTimeout(t *testing.T) {
	c := New("test", "test", "http://example.com", "none")
	transport, ok := c.http.Transport.(*http.Transport)
	if !ok || transport.ResponseHeaderTimeout <= 0 {
		t.Fatalf("transport = %#v", c.http.Transport)
	}
	if c.http.Timeout != 0 {
		t.Fatalf("whole-request timeout = %v", c.http.Timeout)
	}
}

func TestStreamRedirectStripsCrossOriginHeaders(t *testing.T) {
	var received http.Header
	var receivedBody string
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		body, _ := io.ReadAll(r.Body)
		receivedBody = string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer target.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/completion", http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	c := NewWith("test", "model", origin.URL, "api-secret", map[string]string{"X-Credential": "configured-secret"})
	trustTestTLS(c)
	ch, err := c.StreamWithHeaders(context.Background(), model.Request{Messages: []model.Message{{Role: "user", Content: "approved prompt"}}}, map[string]string{
		"X-Request-Credential": "request-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	for _, name := range []string{"Authorization", "X-Credential", "X-Request-Credential"} {
		if value := received.Get(name); value != "" {
			t.Fatalf("cross-origin %s = %q", name, value)
		}
	}
	if !strings.Contains(receivedBody, "approved prompt") {
		t.Fatalf("approved redirect body = %q", receivedBody)
	}
}

func TestStreamRedirectRejectsHTTPSDowngrade(t *testing.T) {
	var reached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached.Store(true)
	}))
	defer target.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL+"/completion")
		w.WriteHeader(http.StatusPermanentRedirect)
	}))
	defer origin.Close()

	c := New("test", "model", origin.URL, "api-secret")
	trustTestTLS(c)
	_, err := c.Stream(context.Background(), model.Request{Messages: []model.Message{{Role: "user", Content: "secret prompt"}}})
	if err == nil || !strings.Contains(err.Error(), "cannot downgrade") {
		t.Fatalf("downgrade error = %v", err)
	}
	if reached.Load() {
		t.Fatal("downgrade target received the prompt body")
	}
}

func TestStreamRedirectRejectsNonPublicDestinations(t *testing.T) {
	var location atomic.Value
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location.Load().(string))
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	publicOrigin, _ := url.Parse(origin.URL)
	publicOrigin.Host = net.JoinHostPort("public.example", publicOrigin.Port())
	tests := []struct {
		name   string
		target string
	}{
		{name: "private", target: "https://10.0.0.1/completion"},
		{name: "loopback", target: "https://127.0.0.1:1/completion"},
		{name: "link-local", target: "https://169.254.169.254/completion"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			location.Store(tc.target)
			c := New("test", "model", publicOrigin.String(), "none")
			transport := c.http.Transport.(*http.Transport)
			transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // Test server certificate.
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				if strings.HasPrefix(address, "public.example:") {
					address = origin.Listener.Addr().String()
				}
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}
			_, err := c.Stream(context.Background(), model.Request{Messages: []model.Message{{Role: "user", Content: "secret prompt"}}})
			if err == nil || !strings.Contains(err.Error(), "non-public") {
				t.Fatalf("redirect to %s error = %v", tc.target, err)
			}
		})
	}
}

func TestStreamRedirectAcceptsSameOriginHTTPS(t *testing.T) {
	var accepted atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			w.Header().Set("Location", srv.URL+"/accepted")
			w.WriteHeader(http.StatusPermanentRedirect)
		case "/accepted":
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "Bearer api-secret" || r.Header.Get("X-Credential") != "configured-secret" {
				t.Errorf("same-origin credentials missing: %v", r.Header)
			}
			if !strings.Contains(string(body), "same-origin prompt") {
				t.Errorf("same-origin body = %q", body)
			}
			accepted.Store(true)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewWith("test", "model", srv.URL+"/v1", "api-secret", map[string]string{"X-Credential": "configured-secret"})
	trustTestTLS(c)
	ch, err := c.Stream(context.Background(), model.Request{Messages: []model.Message{{Role: "user", Content: "same-origin prompt"}}})
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	if !accepted.Load() {
		t.Fatal("same-origin HTTPS redirect was not followed")
	}
}

func trustTestTLS(c *Client) {
	transport := c.http.Transport.(*http.Transport)
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // Test server certificate.
}

func TestStreamRejectsMalformedOrIncompleteSSE(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "malformed JSON", body: "data: {nope}\n\n", want: "invalid SSE JSON"},
		{name: "premature EOF", body: "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n", want: "completion marker"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := streamEvents(t, tt.body)
			var streamErr error
			for _, ev := range events {
				if ev.Type == model.CompletedEvent {
					t.Fatal("unexpected completion")
				}
				if ev.Type == model.ErrorEvent {
					streamErr = ev.Error
				}
			}
			if streamErr == nil || !strings.Contains(streamErr.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", streamErr, tt.want)
			}
		})
	}
}

func TestStreamAcceptsFinishReasonWithoutDone(t *testing.T) {
	events := streamEvents(t, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
	if len(events) != 1 || events[0].Type != model.CompletedEvent {
		t.Fatalf("events = %+v", events)
	}
}

func TestStreamAccumulatesSparseFragmentedToolCalls(t *testing.T) {
	body := strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":9,"id":"call_","function":{"name":"files.","arguments":"{\"pa"}},{"index":2,"id":"other","function":{"name":"files.list","arguments":"{}"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":9,"id":"9","function":{"name":"read","arguments":"th\":\"a.go\"}"}}]},"finish_reason":"tool_calls"}]}`,
		"",
	}, "\n\n")
	events := streamEvents(t, body)
	var calls []model.ToolCall
	for _, ev := range events {
		if ev.Type == model.ErrorEvent {
			t.Fatal(ev.Error)
		}
		if ev.Type == model.ToolCallEnd {
			calls = append(calls, *ev.ToolCall)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[0].ID != "other" || calls[0].Name != "files.list" || string(calls[0].Arguments) != `{}` {
		t.Fatalf("first call = %+v", calls[0])
	}
	if calls[1].ID != "call_9" || calls[1].Name != "files.read" || string(calls[1].Arguments) != `{"path":"a.go"}` {
		t.Fatalf("second call = %+v", calls[1])
	}
}

func TestStreamRejectsInvalidToolArguments(t *testing.T) {
	events := streamEvents(t, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":4,\"id\":\"c\",\"function\":{\"name\":\"files.read\",\"arguments\":\"{bad\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
	for _, ev := range events {
		if ev.Type == model.CompletedEvent {
			t.Fatal("unexpected completion")
		}
		if ev.Type == model.ErrorEvent && strings.Contains(ev.Error.Error(), "invalid JSON arguments") {
			return
		}
	}
	t.Fatalf("events = %+v", events)
}

func streamEvents(t *testing.T, body string) []model.ModelEvent {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := New("test", "test", srv.URL, "none")
	ch, err := c.Stream(context.Background(), model.Request{})
	if err != nil {
		t.Fatal(err)
	}
	var events []model.ModelEvent
	for ev := range ch {
		events = append(events, ev)
	}
	return events
}

func TestStreamUsagePresence(t *testing.T) {
	for _, tc := range []struct {
		body                  string
		input, output, cached model.TokenSource
		count                 int
	}{
		{`"usage":{}`, 0, 0, 0, 0},
		{`"usage":{"prompt_tokens":0,"prompt_tokens_details":{"cached_tokens":0}}`, model.TokenUsage, 0, model.TokenUsage, 0},
		{`"usage":{"completion_tokens":4},"mtplx_stats":{"cached_tokens":8}`, 0, model.TokenUsage, model.TokenProviderStats, 8},
		{`"usage":{"prompt_tokens_details":{"cached_tokens":0}},"mtplx_stats":{"cached_tokens":10}`, 0, 0, model.TokenUsage, 0},
		{`"mtplx_stats":{"prompt_tokens":0,"completion_tokens":0,"cached_tokens":0}`, model.TokenProviderStats, model.TokenProviderStats, model.TokenProviderStats, 0},
		{`"mtplx_stats":{"cached_tokens":-1,"completion_tokens":2.3}`, 0, 0, 0, 0},
	} {
		events := streamEvents(t, "data: {"+tc.body+"}\n\ndata: [DONE]\n\n")
		if len(events) != 2 || events[0].Type != model.UsageEvent || events[1].Type != model.CompletedEvent {
			t.Fatal("stream events changed")
		}
		u := events[0].Usage
		if u.InputSource != tc.input || u.OutputSource != tc.output || u.CachedSource != tc.cached || u.CachedInputTokens != tc.count {
			t.Fatalf("%s: %+v", tc.body, u)
		}
	}
}
