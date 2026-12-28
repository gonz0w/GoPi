package model

import (
	"context"
	"encoding/json"
)

type Model interface {
	ID() string
	Stream(ctx context.Context, request Request) (<-chan ModelEvent, error)
}

type Request struct {
	Messages       []Message
	Tools          []ToolSpec
	Temperature    float64
	TemperatureSet bool
	MaxTokens      int
	SessionID      string
	RequestID      string
	ResponseFormat *ResponseFormat
}

type ResponseFormat struct {
	Type   string
	Name   string
	Schema map[string]any
	Strict bool
}

type Capabilities struct {
	ExactTokenCount  bool `json:"exact_token_count"`
	StructuredOutput bool `json:"structured_output"`
	SessionAffinity  bool `json:"session_affinity"`
	CacheTelemetry   bool `json:"cache_telemetry"`
	Embeddings       bool `json:"embeddings"`
	Reranking        bool `json:"reranking"`
}

type CapabilityReporter interface {
	Capabilities() Capabilities
}

type TokenCounter interface {
	CountTokens(ctx context.Context, request Request) (int, error)
}

type EmbedRequest struct {
	Inputs    []string
	SessionID string
	RequestID string
}

type EmbedResponse struct {
	// Vectors contains one embedding per input, in input order.
	Vectors [][]float64
}

type Embedder interface {
	Embed(ctx context.Context, request EmbedRequest) (EmbedResponse, error)
}

type RerankRequest struct {
	Query     string
	Documents []string
	TopN      int
	SessionID string
	RequestID string
}

type RerankResult struct {
	// Index identifies the source document in RerankRequest.Documents.
	Index int
	Score float64
}

type RerankResponse struct {
	Results []RerankResult
}

type Reranker interface {
	Rerank(ctx context.Context, request RerankRequest) (RerankResponse, error)
}

type Message struct {
	Role       string
	Content    string
	Reasoning  string `json:",omitempty"`
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// TokenSource distinguishes missing observations from a reported zero.
// It is stream metadata and is never serialized with stored usage.
type TokenSource uint8

const (
	TokenUnknown TokenSource = iota
	TokenUsage
	TokenProviderStats
)

type Usage struct {
	InputSource, OutputSource, CachedSource TokenSource    `json:"-"`
	InputTokens                             int            `json:"input_tokens"`
	OutputTokens                            int            `json:"output_tokens"`
	CachedInputTokens                       int            `json:"cached_input_tokens,omitempty"`
	ProviderStats                           map[string]any `json:"provider_stats,omitempty"`
}

func EstimateToolTokens(tools []ToolSpec) int {
	n := 0
	for _, spec := range tools {
		n += len(spec.Name) + len(spec.Description)
		if raw, err := json.Marshal(spec.Parameters); err == nil {
			n += len(raw)
		}
	}
	return n / 4
}

func EstimateResponseFormatTokens(format *ResponseFormat) int {
	if format == nil {
		return 0
	}
	n := len(format.Type) + len(format.Name)
	if raw, err := json.Marshal(format.Schema); err == nil {
		n += len(raw)
	}
	return n / 4
}

func EstimateTokens(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content) / 4
		for _, tc := range m.ToolCalls {
			n += (len(tc.Name) + len(tc.Arguments)) / 4
		}
	}
	return n
}
