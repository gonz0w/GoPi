package tool

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"forge/internal/execution"
)

type JSONSchema map[string]any

// FileReceipt binds a successful mutation to the bytes committed by the tool.
// It is internal metadata, never a model-supplied output field.
type FileReceipt struct {
	Path   string
	Digest string
}

func Written(path string, data []byte) FileReceipt {
	return FileReceipt{Path: path, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
}

// ObserveWrite lets the runtime check a baseline without granting tools read access.
func ObserveWrite(ctx context.Context, rt Runtime, path string) {
	if observer, ok := rt.(interface{ ObserveWrite(context.Context, string) }); ok {
		observer.ObserveWrite(ctx, path)
	}
}

// CheckSummary counts runner outcomes without retaining command arguments or output.
type CheckSummary struct {
	Passed       int    `json:"passed"`
	Failed       int    `json:"failed"`
	Skipped      int    `json:"skipped"`
	Cancelled    bool   `json:"cancelled,omitempty"`
	Name         string `json:"first_failure_name,omitempty"`
	FirstFailure int    `json:"first_failure,omitempty"`
}

type Result struct {
	Checks       *CheckSummary `json:"-"`
	Written      []FileReceipt `json:"-"`
	Content      string
	Data         json.RawMessage
	Continuation json.RawMessage
	Truncated    bool
	IsError      bool
}

type Effect string

const (
	EffectReadOnly   Effect = "read_only"
	EffectMutation   Effect = "mutation"
	EffectCommand    Effect = "command"
	EffectNetwork    Effect = "network"
	EffectDelegation Effect = "delegation"
	EffectLifecycle  Effect = "lifecycle"
)

type ExecOpts = execution.Options

type ExecResult = execution.Result
type ExecProcess = execution.Process

type ProcessRuntime interface {
	Runtime
	Start(ctx context.Context, command []string, opts ExecOpts) (ExecProcess, error)
}

type Runtime interface {
	Workspace() string
	Run(ctx context.Context, command []string, opts ExecOpts) (ExecResult, error)
	AllowPath(path, op string) error
	AllowCommand(cmd string) error
	AllowNetwork(host string) error
	Hook(ctx context.Context, on, path string) string
}

type Tool interface {
	Name() string
	Description() string
	Schema() JSONSchema
	Execute(ctx context.Context, input json.RawMessage, runtime Runtime) (Result, error)
}

func ObjectSchema(desc string, props map[string]any, required []string) JSONSchema {
	s := JSONSchema{
		"type":       "object",
		"properties": props,
	}
	if desc != "" {
		s["description"] = desc
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func Decode[T any](input json.RawMessage) (T, error) {
	var v T
	if len(input) > 0 {
		if err := json.Unmarshal(input, &v); err != nil {
			return v, err
		}
	}
	return v, nil
}
