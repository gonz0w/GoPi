package model

type ModelEventType string

const (
	TextDelta      ModelEventType = "text.delta"
	ReasoningDelta ModelEventType = "reasoning.delta"
	ToolCallStart  ModelEventType = "tool.start"
	ToolCallDelta  ModelEventType = "tool.delta"
	ToolCallEnd    ModelEventType = "tool.end"
	UsageEvent     ModelEventType = "usage"
	CompletedEvent ModelEventType = "completed"
	ErrorEvent     ModelEventType = "error"
)

type ModelEvent struct {
	Type     ModelEventType
	Text     string
	ToolCall *ToolCall
	Usage    *Usage
	Error    error
}
