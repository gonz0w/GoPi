package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"forge/internal/ferr"
	"forge/internal/httpsecure"
	"forge/internal/model"
)

type Client struct {
	id      string
	model   string
	baseURL string
	apiKey  string
	headers map[string]string
	http    *http.Client
}

func New(id, modelName, baseURL, apiKey string) *Client {
	return NewWith(id, modelName, baseURL, apiKey, nil)
}

func NewWith(id, modelName, baseURL, apiKey string, headers map[string]string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	h := map[string]string{}
	for k, v := range headers {
		h[k] = v
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	target, _ := url.Parse(baseURL)
	credentialed := apiKey != "" && apiKey != "none" || len(h) > 0
	client := &http.Client{}
	httpsecure.ConfigureRedirects(client, transport, target, credentialed, h)
	return &Client{
		id:      id,
		model:   modelName,
		baseURL: baseURL,
		apiKey:  apiKey,
		headers: h,
		http:    client,
	}
}

// LocalContextModel binds sensitive turn data to a numeric loopback endpoint.
// Use a dedicated transport without environment proxies or redirects.
func (c *Client) LocalContextModel() model.Model {
	u, err := url.Parse(c.baseURL)
	if err != nil || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	local := *c
	local.http = directClient()
	return &local
}

func (c *Client) ID() string { return c.id }

func (c *Client) Stream(ctx context.Context, request model.Request) (<-chan model.ModelEvent, error) {
	return c.StreamWithHeaders(ctx, request, nil)
}

func (c *Client) StreamWithHeaders(ctx context.Context, request model.Request, headers map[string]string) (<-chan model.ModelEvent, error) {
	body, err := json.Marshal(buildRequest(c.model, request))
	if err != nil {
		return nil, ferr.Provider("encode", err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, ferr.Provider("request", err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" && c.apiKey != "none" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		e := ferr.Wrap(ferr.KindProvider, "http", err.Error(), err)
		e.Retryable = true
		e.Source = c.id
		return nil, e
	}
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		e := ferr.Provider("http", fmt.Sprintf("%s: %s", resp.Status, strings.TrimSpace(string(b))))
		e.Source = c.id
		e.Retryable = resp.StatusCode == 429 || resp.StatusCode >= 500
		return nil, e
	}
	ch := make(chan model.ModelEvent, 32)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		parseSSE(ctx, resp.Body, ch)
	}()
	return ch, nil
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Tools          []chatTool      `json:"tools,omitempty"`
	Temperature    *float64        `json:"temperature,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	Stream         bool            `json:"stream"`
	StreamOpts     *streamOpts     `json:"stream_options,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type       string          `json:"type"`
	JSONSchema *jsonSchemaSpec `json:"json_schema,omitempty"`
}

type jsonSchemaSpec struct {
	Name   string         `json:"name,omitempty"`
	Schema map[string]any `json:"schema"`
	Strict bool           `json:"strict,omitempty"`
}

type streamOpts struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatMessage struct {
	Role       string   `json:"role"`
	Content    string   `json:"content,omitempty"`
	ToolCalls  []chatTC `json:"tool_calls,omitempty"`
	ToolCallID string   `json:"tool_call_id,omitempty"`
}

type chatTC struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Index    int    `json:"index,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Parameters  any    `json:"parameters"`
	} `json:"function"`
}

func buildRequest(modelName string, req model.Request) chatRequest {
	out := chatRequest{
		Model:      modelName,
		Stream:     true,
		StreamOpts: &streamOpts{IncludeUsage: true},
	}
	if req.TemperatureSet || req.Temperature != 0 {
		t := req.Temperature
		out.Temperature = &t
	}
	if req.MaxTokens > 0 {
		out.MaxTokens = req.MaxTokens
	}
	if req.ResponseFormat != nil && req.ResponseFormat.Type != "" {
		out.ResponseFormat = &responseFormat{Type: req.ResponseFormat.Type}
		if req.ResponseFormat.Type == "json_schema" {
			out.ResponseFormat.JSONSchema = &jsonSchemaSpec{
				Name: req.ResponseFormat.Name, Schema: req.ResponseFormat.Schema, Strict: req.ResponseFormat.Strict,
			}
		}
	}
	for _, m := range req.Messages {
		cm := chatMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			var c chatTC
			c.ID = tc.ID
			c.Type = "function"
			c.Function.Name = tc.Name
			c.Function.Arguments = string(tc.Arguments)
			cm.ToolCalls = append(cm.ToolCalls, c)
		}
		out.Messages = append(out.Messages, cm)
	}
	for _, t := range req.Tools {
		var ct chatTool
		ct.Type = "function"
		ct.Function.Name = t.Name
		ct.Function.Description = t.Description
		params := any(t.Parameters)
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		ct.Function.Parameters = params
		out.Tools = append(out.Tools, ct)
	}
	return out
}

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content          string   `json:"content"`
			ReasoningContent string   `json:"reasoning_content"`
			Reasoning        string   `json:"reasoning"`
			ToolCalls        []chatTC `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     *int `json:"prompt_tokens"`
		CompletionTokens *int `json:"completion_tokens"`
		PromptDetails    struct {
			CachedTokens *int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	MTPLXStats map[string]any `json:"mtplx_stats"`
	Error      *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func parseSSE(ctx context.Context, r io.Reader, ch chan<- model.ModelEvent) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	type toolCallParts struct {
		id        strings.Builder
		name      strings.Builder
		arguments strings.Builder
	}
	acc := map[int]*toolCallParts{}
	finished := false
	toolsFlushed := false
	emit := func(ev model.ModelEvent) bool {
		select {
		case <-ctx.Done():
			return false
		case ch <- ev:
			return true
		}
	}
	flushTools := func() bool {
		indices := make([]int, 0, len(acc))
		for index := range acc {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		for _, index := range indices {
			parts := acc[index]
			arguments := parts.arguments.String()
			if arguments == "" {
				arguments = "{}"
			}
			if !json.Valid([]byte(arguments)) {
				emit(model.ModelEvent{Type: model.ErrorEvent, Error: ferr.Provider("stream", fmt.Sprintf("tool call %d has invalid JSON arguments", index))})
				return false
			}
			id, name := parts.id.String(), parts.name.String()
			if !emit(model.ModelEvent{Type: model.ToolCallStart, ToolCall: &model.ToolCall{ID: id, Name: name}}) {
				return false
			}
			if parts.arguments.Len() > 0 && !emit(model.ModelEvent{
				Type: model.ToolCallDelta, Text: arguments,
				ToolCall: &model.ToolCall{ID: id, Name: name, Arguments: json.RawMessage(arguments)},
			}) {
				return false
			}
			if !emit(model.ModelEvent{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: id, Name: name, Arguments: json.RawMessage(arguments)}}) {
				return false
			}
		}
		return true
	}
	flushOnce := func() bool {
		if toolsFlushed {
			return true
		}
		toolsFlushed = true
		return flushTools()
	}
	complete := func() {
		if flushOnce() {
			emit(model.ModelEvent{Type: model.CompletedEvent})
		}
	}
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			complete()
			return
		}
		var chunk sseChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			emit(model.ModelEvent{Type: model.ErrorEvent, Error: ferr.Provider("stream", "invalid SSE JSON: "+err.Error())})
			return
		}
		if chunk.Error != nil {
			emit(model.ModelEvent{Type: model.ErrorEvent, Error: ferr.Provider("stream", chunk.Error.Message)})
			return
		}
		if chunk.Usage != nil || len(chunk.MTPLXStats) > 0 {
			usage := &model.Usage{ProviderStats: chunk.MTPLXStats}
			var input, output, cached *int
			if chunk.Usage != nil {
				input, output, cached = chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens, chunk.Usage.PromptDetails.CachedTokens
			}
			usage.InputTokens, usage.InputSource = observedTokens(input, chunk.MTPLXStats, "prompt_tokens")
			usage.OutputTokens, usage.OutputSource = observedTokens(output, chunk.MTPLXStats, "completion_tokens")
			usage.CachedInputTokens, usage.CachedSource = observedTokens(cached, chunk.MTPLXStats, "cached_tokens")
			emit(model.ModelEvent{Type: model.UsageEvent, Usage: usage})
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta
		if d.Content != "" {
			if !emit(model.ModelEvent{Type: model.TextDelta, Text: d.Content}) {
				return
			}
		}
		reason := d.ReasoningContent
		if reason == "" {
			reason = d.Reasoning
		}
		if reason != "" {
			if !emit(model.ModelEvent{Type: model.ReasoningDelta, Text: reason}) {
				return
			}
		}
		for _, tc := range d.ToolCalls {
			parts, ok := acc[tc.Index]
			if !ok {
				parts = &toolCallParts{}
				acc[tc.Index] = parts
			}
			parts.id.WriteString(tc.ID)
			parts.name.WriteString(tc.Function.Name)
			parts.arguments.WriteString(tc.Function.Arguments)
		}
		if chunk.Choices[0].FinishReason != "" {
			if !flushOnce() {
				return
			}
			finished = true
		}
	}
	if ctx.Err() != nil {
		return
	}
	if err := sc.Err(); err != nil {
		emit(model.ModelEvent{Type: model.ErrorEvent, Error: ferr.Provider("stream", err.Error())})
		return
	}
	if finished {
		emit(model.ModelEvent{Type: model.CompletedEvent})
		return
	}
	emit(model.ModelEvent{Type: model.ErrorEvent, Error: ferr.Provider("stream", "stream ended before a completion marker or finish reason")})
}

func observedTokens(counter *int, stats map[string]any, key string) (int, model.TokenSource) {
	if counter != nil && *counter >= 0 {
		return *counter, model.TokenUsage
	}
	// JSON numbers in provider extensions decode as float64.
	if n, ok := stats[key].(float64); ok && n >= 0 && float64(int(n)) == n {
		return int(n), model.TokenProviderStats
	}
	return 0, model.TokenUnknown
}

func (c *Client) CountAnthropicTokens(ctx context.Context, request model.Request, headers map[string]string) (int, error) {
	body, err := json.Marshal(buildAnthropicCountRequest(c.model, request))
	if err != nil {
		return 0, ferr.Provider("count_tokens", err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/messages/count_tokens", bytes.NewReader(body))
	if err != nil {
		return 0, ferr.Provider("count_tokens", err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" && c.apiKey != "none" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, ferr.Wrap(ferr.KindProvider, "count_tokens", err.Error(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, ferr.Provider("count_tokens", fmt.Sprintf("%s: %s", resp.Status, strings.TrimSpace(string(data))))
	}
	var result struct {
		InputTokens int `json:"input_tokens"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, ferr.Provider("count_tokens", err.Error())
	}
	return result.InputTokens, nil
}

func buildAnthropicCountRequest(modelName string, req model.Request) map[string]any {
	out := map[string]any{"model": modelName, "max_tokens": max(req.MaxTokens, 1)}
	var system []string
	messages := make([]map[string]any, 0, len(req.Messages))
	for _, message := range req.Messages {
		if message.Role == "system" {
			if message.Content != "" {
				system = append(system, message.Content)
			}
			continue
		}
		role := message.Role
		content := make([]map[string]any, 0, 1+len(message.ToolCalls))
		switch message.Role {
		case "tool":
			role = "user"
			content = append(content, map[string]any{"type": "tool_result", "tool_use_id": message.ToolCallID, "content": message.Content})
		default:
			if message.Content != "" {
				content = append(content, map[string]any{"type": "text", "text": message.Content})
			}
			for _, call := range message.ToolCalls {
				input := any(map[string]any{})
				if len(call.Arguments) > 0 {
					_ = json.Unmarshal(call.Arguments, &input)
				}
				content = append(content, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": input})
			}
		}
		if len(content) > 0 {
			messages = append(messages, map[string]any{"role": role, "content": content})
		}
	}
	if len(system) > 0 {
		out["system"] = strings.Join(system, "\n\n")
	}
	out["messages"] = messages
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, spec := range req.Tools {
			schema := spec.Parameters
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{"name": spec.Name, "description": spec.Description, "input_schema": schema})
		}
		out["tools"] = tools
	}
	return out
}

func SleepBackoff(attempt int) time.Duration {
	d := time.Duration(200*(1<<attempt)) * time.Millisecond
	if d > 4*time.Second {
		d = 4 * time.Second
	}
	return d
}

// NewLoopback confines an operator-selected local inference call to one port.
// No proxy, credentials, fallback host or redirect can forward its input.
func NewLoopback(name string, port uint16) *Client {
	return NewDirect(name, fmt.Sprintf("http://127.0.0.1:%d/v1", port), "")
}

// NewDirect disables proxy and redirect forwarding for an approved endpoint.
func NewDirect(name, endpoint, token string) *Client {
	c := New(name, name, endpoint, token)
	c.http = directClient()
	return c
}

func directClient() *http.Client {
	return &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 90 * time.Second, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("inference redirects disabled") }}
}
