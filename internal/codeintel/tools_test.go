package codeintel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"forge/internal/tool"
)

type restrictedToolRuntime struct {
	workspace string
}

func (r restrictedToolRuntime) Workspace() string { return r.workspace }
func (restrictedToolRuntime) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{}, nil
}
func (r restrictedToolRuntime) AllowPath(path, op string) error {
	if op != "read" {
		return nil
	}
	if filepath.IsAbs(path) {
		if relative, err := filepath.Rel(r.workspace, path); err == nil {
			path = relative
		}
	}
	if filepath.ToSlash(filepath.Clean(path)) == "private/secret.go" {
		return errors.New("read denied")
	}
	return nil
}
func (restrictedToolRuntime) AllowCommand(string) error                   { return nil }
func (restrictedToolRuntime) AllowNetwork(string) error                   { return nil }
func (restrictedToolRuntime) Hook(context.Context, string, string) string { return "" }

type commandToolRuntime struct {
	workspace   string
	denyPath    error
	denyCommand error
	paths       []string
	commands    []string
	runs        int
	result      tool.ExecResult
}

func (r *commandToolRuntime) Workspace() string { return r.workspace }
func (r *commandToolRuntime) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	r.runs++
	return r.result, nil
}
func (r *commandToolRuntime) AllowPath(path, op string) error {
	r.paths = append(r.paths, op+":"+path)
	return r.denyPath
}
func (r *commandToolRuntime) AllowCommand(command string) error {
	r.commands = append(r.commands, command)
	return r.denyCommand
}
func (*commandToolRuntime) AllowNetwork(string) error                   { return nil }
func (*commandToolRuntime) Hook(context.Context, string, string) string { return "" }

func TestCommandToolsUseScopedRuntimeAndAuthorizeOperations(t *testing.T) {
	workspace := t.TempDir()
	path := filepath.Join(workspace, "sample.custom")
	if err := os.WriteFile(path, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	defaultRunner := &fakeRunner{run: func(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
		t.Fatal("default host runner used by model tool")
		return tool.ExecResult{}, nil
	}}
	catalog := LoadWithRunner(workspace, defaultRunner)
	catalog.langs["configured"] = Lang{
		Globs: []string{"**/*.custom"}, Outline: "command", Command: []string{"outline-never-installed"},
		Format: []string{"format-never-installed", "--write"}, Diagnose: []string{"diagnose-never-installed"},
	}

	tests := []struct {
		name      string
		execute   func(*commandToolRuntime) (tool.Result, error)
		pathOp    string
		command   string
		runResult tool.ExecResult
	}{
		{
			name: "format",
			execute: func(runtime *commandToolRuntime) (tool.Result, error) {
				return (formatTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"path":"sample.custom"}`), runtime)
			},
			pathOp: "write:sample.custom", command: "format-never-installed --write sample.custom",
		},
		{
			name: "diagnose",
			execute: func(runtime *commandToolRuntime) (tool.Result, error) {
				return (diagTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"path":"sample.custom"}`), runtime)
			},
			pathOp: "read:sample.custom", command: "diagnose-never-installed",
		},
		{
			name: "outline",
			execute: func(runtime *commandToolRuntime) (tool.Result, error) {
				return (outlineTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"path":"sample.custom"}`), runtime)
			},
			pathOp: "read:sample.custom", command: "outline-never-installed sample.custom",
			runResult: tool.ExecResult{Stdout: "Scoped\tfunction\t3\tsample.custom\n"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtime := &commandToolRuntime{workspace: workspace, result: test.runResult}
			result, err := test.execute(runtime)
			if err != nil || result.IsError {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if runtime.runs != 1 || !reflect.DeepEqual(runtime.paths, []string{test.pathOp}) || !reflect.DeepEqual(runtime.commands, []string{test.command}) {
				t.Fatalf("runs=%d paths=%v commands=%v", runtime.runs, runtime.paths, runtime.commands)
			}
		})
	}
	if len(defaultRunner.calls) != 0 {
		t.Fatalf("default runner calls=%+v", defaultRunner.calls)
	}
}

func TestCommandToolsStopOnPathAndCommandDenials(t *testing.T) {
	workspace := t.TempDir()
	catalog := LoadWithRunner(workspace, &fakeRunner{})

	pathDenied := errors.New("read denied")
	diagnoseRuntime := &commandToolRuntime{workspace: workspace, denyPath: pathDenied}
	result, err := (diagTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"path":"main.go"}`), diagnoseRuntime)
	if !errors.Is(err, pathDenied) || !result.IsError || diagnoseRuntime.runs != 0 || len(diagnoseRuntime.commands) != 0 {
		t.Fatalf("diagnose result=%+v err=%v runtime=%+v", result, err, diagnoseRuntime)
	}

	commandDenied := errors.New("command denied")
	formatRuntime := &commandToolRuntime{workspace: workspace, denyCommand: commandDenied}
	result, err = (formatTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"path":"main.go"}`), formatRuntime)
	if !errors.Is(err, commandDenied) || !result.IsError || formatRuntime.runs != 0 || len(formatRuntime.commands) != 1 {
		t.Fatalf("format result=%+v err=%v runtime=%+v", result, err, formatRuntime)
	}

	outlinePath := filepath.Join(workspace, "sample.custom")
	if err := os.WriteFile(outlinePath, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.langs["configured"] = Lang{Globs: []string{"**/*.custom"}, Outline: "command", Command: []string{"outline-never-installed"}}
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close() })
	outlineRuntime := &commandToolRuntime{workspace: workspace, denyCommand: commandDenied}
	result, err = (outlineTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"path":"sample.custom"}`), outlineRuntime)
	if !errors.Is(err, commandDenied) || !result.IsError || outlineRuntime.runs != 0 || len(outlineRuntime.commands) != 1 {
		t.Fatalf("outline result=%+v err=%v runtime=%+v", result, err, outlineRuntime)
	}
}

func TestSymbolToolFiltersDeniedIndexedPaths(t *testing.T) {
	catalog, runtime := restrictedToolCatalog(t)
	result, err := (symbolTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"name":"Shared"}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "public.go") || strings.Count(result.Content, "Shared\t") != 1 {
		t.Fatalf("unexpected symbol result:\n%s", result.Content)
	}
	assertNoRestrictedContent(t, result.Content)
}

func TestSearchToolFiltersDeniedIndexedPathsAndRefillsLimit(t *testing.T) {
	catalog, runtime := restrictedToolCatalog(t)
	result, err := (searchTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"query":"shared needle","limit":1}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "public.go") || !strings.Contains(result.Content, "public excerpt") {
		t.Fatalf("unexpected search result:\n%s", result.Content)
	}
	assertNoRestrictedContent(t, result.Content)
}

func TestMapToolFiltersDeniedIndexedPathsAndPreservesBudget(t *testing.T) {
	catalog, runtime := restrictedToolCatalog(t)
	result, err := (mapTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"query":"SecretOnly","limit":3,"token_budget":100}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Content, "public.go") || !strings.Contains(result.Content, "PublicOnly") {
		t.Fatalf("unexpected map result:\n%s", result.Content)
	}
	if estimatedTextTokens(result.Content) > 100 {
		t.Fatalf("map exceeded token budget: %d", estimatedTextTokens(result.Content))
	}
	assertNoRestrictedContent(t, result.Content)
}

func TestContextToolFiltersDeniedIndexedPathsAndExcerpts(t *testing.T) {
	catalog, runtime := restrictedToolCatalog(t)
	result, err := (contextTool{c: catalog}).Execute(context.Background(), json.RawMessage(`{"query":"shared needle","token_budget":300}`), runtime)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"public.go", "PublicOnly", "public excerpt"} {
		if !strings.Contains(result.Content, want) {
			t.Fatalf("context missing %q:\n%s", want, result.Content)
		}
	}
	if estimatedTextTokens(result.Content) > 300 {
		t.Fatalf("context exceeded token budget: %d", estimatedTextTokens(result.Content))
	}
	assertNoRestrictedContent(t, result.Content)
}

func restrictedToolCatalog(t *testing.T) (*Catalog, restrictedToolRuntime) {
	t.Helper()
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"public.go":         "package sample\nfunc Shared() {}\nfunc PublicOnly() { println(\"shared needle public excerpt\") }\n",
		"private/secret.go": "package sample\nfunc Shared() {}\nfunc SecretOnly() { println(\"shared needle private excerpt\") }\n",
	}
	for name, content := range files {
		path := filepath.Join(workspace, filepath.FromSlash(name))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := Load(workspace)
	if err := catalog.OpenIndex(context.Background(), IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close() })
	return catalog, restrictedToolRuntime{workspace: workspace}
}

func assertNoRestrictedContent(t *testing.T, content string) {
	t.Helper()
	for _, forbidden := range []string{"private/secret.go", "SecretOnly", "private excerpt"} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("result exposed %q:\n%s", forbidden, content)
		}
	}
}
