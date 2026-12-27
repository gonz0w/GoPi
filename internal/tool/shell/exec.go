package shell

import (
	"context"
	"encoding/json"
	"runtime"
	"strconv"
	"strings"

	"forge/internal/ferr"
	"forge/internal/tool"
)

func Register(r *tool.Registry) {
	r.RegisterEffect(Exec{}, tool.EffectCommand)
}

type Exec struct{}

func (Exec) Name() string { return "shell.exec" }
func (Exec) Description() string {
	return "Execute a shell command in the workspace sandbox."
}
func (Exec) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Run a command", map[string]any{
		"command": map[string]any{"type": "string"},
	}, []string{"command"})
}

func (Exec) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Command string `json:"command"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if err := rt.AllowCommand(in.Command); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	argv := shellArgs(in.Command)
	res, err := rt.Run(ctx, argv, tool.ExecOpts{})
	var b strings.Builder
	if res.Stdout != "" {
		b.WriteString(res.Stdout)
	}
	if res.Stderr != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(res.Stderr)
	}
	if res.ExitCode != 0 && b.Len() == 0 {
		b.WriteString("exit code ")
		b.WriteString(strconv.Itoa(res.ExitCode))
	}
	out := tool.Result{Content: b.String(), IsError: res.ExitCode != 0}
	if err != nil && out.Content == "" {
		out.Content = err.Error()
		out.IsError = true
	}
	return out, nil
}

func shellArgs(command string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd", "/C", command}
	}
	return []string{"sh", "-c", command}
}
