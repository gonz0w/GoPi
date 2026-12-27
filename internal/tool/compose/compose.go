package compose

import (
	"context"
	"encoding/json"

	"forge/internal/ferr"
	"forge/internal/tool"
)

type AgentFunc func(ctx context.Context, name, prompt string) (string, error)
type GraphFunc func(ctx context.Context, name string, input map[string]any) (map[string]any, error)

type AgentRun struct {
	Run AgentFunc
}

func (AgentRun) Name() string { return "agent.run" }
func (AgentRun) Description() string {
	return "Run a named agent with a prompt and return its final reply."
}
func (AgentRun) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Run an agent", map[string]any{
		"agent":  map[string]any{"type": "string"},
		"prompt": map[string]any{"type": "string"},
	}, []string{"agent", "prompt"})
}

func (a AgentRun) Execute(ctx context.Context, input json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Agent  string `json:"agent"`
		Prompt string `json:"prompt"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if a.Run == nil {
		return tool.Result{}, ferr.Tool("unavailable", "agent.run is not configured")
	}
	out, err := a.Run(ctx, in.Agent, in.Prompt)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	return tool.Result{Content: out}, nil
}

type GraphRun struct {
	Run GraphFunc
}

func (GraphRun) Name() string { return "graph.run" }
func (GraphRun) Description() string {
	return "Run a named graph workflow with optional input state."
}
func (GraphRun) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Run a graph", map[string]any{
		"graph": map[string]any{"type": "string"},
		"input": map[string]any{"type": "object"},
	}, []string{"graph"})
}

func (g GraphRun) Execute(ctx context.Context, input json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Graph string         `json:"graph"`
		Input map[string]any `json:"input"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if g.Run == nil {
		return tool.Result{}, ferr.Tool("unavailable", "graph.run is not configured")
	}
	out, err := g.Run(ctx, in.Graph, in.Input)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	return tool.Result{Content: string(b), Data: b}, nil
}
