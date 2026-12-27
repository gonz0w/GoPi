package git

import (
	"context"
	"encoding/json"
	"strings"

	"forge/internal/ferr"
	"forge/internal/tool"
)

func Register(r *tool.Registry) {
	r.RegisterEffect(Status{}, tool.EffectReadOnly)
	r.RegisterEffect(Diff{}, tool.EffectReadOnly)
}

type Status struct{}

func (Status) Name() string        { return "git.status" }
func (Status) Description() string { return "Show git working tree status." }
func (Status) Schema() tool.JSONSchema {
	return tool.ObjectSchema("git status", map[string]any{}, nil)
}

func (Status) Execute(ctx context.Context, _ json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	if err := rt.AllowCommand("git status"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	res, err := rt.Run(ctx, []string{"git", "status", "--porcelain=v1", "-b"}, tool.ExecOpts{})
	return gitResult(res, err)
}

type Diff struct{}

func (Diff) Name() string        { return "git.diff" }
func (Diff) Description() string { return "Show git diff for the workspace or a path." }
func (Diff) Schema() tool.JSONSchema {
	return tool.ObjectSchema("git diff", map[string]any{
		"path": map[string]any{"type": "string"},
	}, nil)
}

func (Diff) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Path string `json:"path"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if err := rt.AllowCommand("git diff"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	args := []string{"git", "diff"}
	if in.Path != "" {
		if err := rt.AllowPath(in.Path, "read"); err != nil {
			return tool.Result{Content: err.Error(), IsError: true}, err
		}
		args = append(args, "--", in.Path)
	}
	res, err := rt.Run(ctx, args, tool.ExecOpts{})
	return gitResult(res, err)
}

func gitResult(res tool.ExecResult, err error) (tool.Result, error) {
	var b strings.Builder
	b.WriteString(res.Stdout)
	if res.Stderr != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(res.Stderr)
	}
	out := tool.Result{Content: b.String(), IsError: res.ExitCode != 0}
	if err != nil && out.Content == "" {
		out.Content = err.Error()
		out.IsError = true
	}
	if out.Content == "" {
		out.Content = "(clean)"
	}
	return out, nil
}
