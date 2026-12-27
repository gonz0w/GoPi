package tool

import (
	"context"
	"encoding/json"
)

type Fake struct {
	ToolName   string
	ToolDesc   string
	ToolSchema JSONSchema
	Handler    func(ctx context.Context, input json.RawMessage) (Result, error)
}

func (f *Fake) Name() string        { return f.ToolName }
func (f *Fake) Description() string { return f.ToolDesc }
func (f *Fake) Schema() JSONSchema {
	if f.ToolSchema != nil {
		return f.ToolSchema
	}
	return ObjectSchema("", map[string]any{}, nil)
}

func (f *Fake) Execute(ctx context.Context, input json.RawMessage, _ Runtime) (Result, error) {
	if f.Handler != nil {
		return f.Handler(ctx, input)
	}
	return Result{Content: "ok"}, nil
}
