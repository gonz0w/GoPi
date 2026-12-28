package codeintel

import (
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"forge/internal/execution"
	"forge/internal/ferr"
	"forge/internal/tool"
)

func Register(r *tool.Registry, c *Catalog) {
	if c == nil {
		c = Load("")
	}
	r.RegisterEffect(outlineTool{c: c}, tool.EffectReadOnly)
	r.RegisterEffect(mapTool{c: c}, tool.EffectReadOnly)
	r.RegisterEffect(symbolTool{c: c}, tool.EffectReadOnly)
	r.RegisterEffect(searchTool{c: c}, tool.EffectReadOnly)
	r.RegisterEffect(contextTool{c: c}, tool.EffectReadOnly)
	r.RegisterEffect(patchTool{c: c}, tool.EffectMutation)
	r.RegisterEffect(formatTool{c: c}, tool.EffectMutation)
	r.RegisterEffect(diagTool{c: c}, tool.EffectCommand)
}

type outlineTool struct{ c *Catalog }

func (outlineTool) Name() string { return "code.outline" }
func (outlineTool) Description() string {
	return "List symbols in a file (AST or ctags). Used automatically when available."
}
func (outlineTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Outline a file", map[string]any{
		"path": map[string]any{"type": "string"},
	}, []string{"path"})
}
func (t outlineTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Path string `json:"path"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if err := rt.AllowPath(in.Path, "read"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	p := in.Path
	if !filepath.IsAbs(p) {
		p = filepath.Join(rt.Workspace(), p)
	}
	syms, err := t.c.OutlineFileWithRunner(ctx, authorizedToolRunner{rt}, p)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	if len(syms) == 0 {
		return tool.Result{Content: "(no symbols)"}, nil
	}
	return tool.Result{Content: FormatSymbols(syms)}, nil
}

type mapTool struct{ c *Catalog }

func (mapTool) Name() string { return "code.map" }
func (mapTool) Description() string {
	return "Ranked repo symbol map. Provide the task as query for relevant context."
}
func (mapTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Repo map", map[string]any{
		"limit":        map[string]any{"type": "integer"},
		"query":        map[string]any{"type": "string", "description": "Task or search terms used to rank files"},
		"token_budget": map[string]any{"type": "integer", "minimum": 1},
	}, nil)
}
func (t mapTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, _ := tool.Decode[struct {
		Limit       int    `json:"limit"`
		Query       string `json:"query"`
		TokenBudget int    `json:"token_budget"`
	}](input)
	allowed := newReadPathFilter(rt)
	content := repositoryMapForRuntime(ctx, t.c, authorizedToolRunner{rt}, MapOptions{Query: in.Query, MaxLines: in.Limit, MaxTokens: in.TokenBudget}, allowed)
	return tool.Result{Content: content}, nil
}

type symbolTool struct{ c *Catalog }

func (symbolTool) Name() string { return "code.symbol" }
func (symbolTool) Description() string {
	return "Find a symbol name (definition-like). Prefer over grep for identifiers."
}
func (symbolTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Find symbol", map[string]any{
		"name": map[string]any{"type": "string"},
	}, []string{"name"})
}
func (t symbolTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Name string `json:"name"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	syms := t.c.FindSymbolWithRunner(ctx, authorizedToolRunner{rt}, rt.Workspace(), in.Name)
	allowed := newReadPathFilter(rt)
	filtered := syms[:0]
	for _, symbol := range syms {
		if allowed(symbol.File) {
			filtered = append(filtered, symbol)
		}
	}
	syms = filtered
	if len(syms) == 0 {
		return tool.Result{Content: "not found"}, nil
	}
	return tool.Result{Content: FormatSymbols(syms)}, nil
}

type searchTool struct{ c *Catalog }

func (searchTool) Name() string { return "code.search" }
func (searchTool) Description() string {
	return "Search indexed source files for a literal substring."
}
func (searchTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Search indexed source", map[string]any{
		"query": map[string]any{"type": "string"},
		"limit": map[string]any{"type": "integer", "minimum": 1},
	}, []string{"query"})
}
func (t searchTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}
	// Search builds its complete match set before applying the limit, so asking for
	// all results lets denied matches be replaced without doing additional I/O.
	matches, err := t.c.SearchWithRunner(ctx, authorizedToolRunner{rt}, in.Query, int(^uint(0)>>1))
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	allowed := newReadPathFilter(rt)
	filtered := matches[:0]
	for _, match := range matches {
		if allowed(match.Path) {
			filtered = append(filtered, match)
			if len(filtered) == limit {
				break
			}
		}
	}
	if len(filtered) == 0 {
		return tool.Result{Content: "not found"}, nil
	}
	var output strings.Builder
	for _, match := range filtered {
		output.WriteString(match.Path)
		output.WriteByte(':')
		output.WriteString(strconv.Itoa(match.Line))
		output.WriteByte(':')
		output.WriteString(strings.TrimSpace(match.Text))
		output.WriteByte('\n')
	}
	return tool.Result{Content: output.String()}, nil
}

type contextTool struct{ c *Catalog }

func (contextTool) Name() string { return "code.context" }
func (contextTool) Description() string {
	return "Build task-ranked repository context within a token budget."
}
func (contextTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Build repository context", map[string]any{
		"query":        map[string]any{"type": "string"},
		"token_budget": map[string]any{"type": "integer", "minimum": 1},
	}, []string{"query"})
}
func (t contextTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Query       string `json:"query"`
		TokenBudget int    `json:"token_budget"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	allowed := newReadPathFilter(rt)
	return tool.Result{Content: contextForRuntime(ctx, t.c, authorizedToolRunner{rt}, in.Query, in.TokenBudget, allowed)}, nil
}

type authorizedToolRunner struct {
	tool.Runtime
}

func (authorizedToolRunner) strictExecution() {}

func (r authorizedToolRunner) Run(ctx context.Context, command []string, options execution.Options) (execution.Result, error) {
	if err := r.AllowCommand(strings.Join(command, " ")); err != nil {
		return execution.Result{}, err
	}
	return r.Runtime.Run(ctx, command, options)
}

type readPathFilter func(string) bool

func newReadPathFilter(rt tool.Runtime) readPathFilter {
	decisions := map[string]bool{}
	return func(path string) bool {
		if allowed, ok := decisions[path]; ok {
			return allowed
		}
		allowed := rt.AllowPath(path, "read") == nil
		decisions[path] = allowed
		return allowed
	}
}

func repositoryMapForRuntime(ctx context.Context, c *Catalog, runner execution.Runner, options MapOptions, allowed readPathFilter) string {
	if options.MaxLines <= 0 {
		options.MaxLines = 80
	}
	if c.index != nil && c.index.ensureFresh(ctx, c, runner) == nil {
		if files, err := c.index.rankFiles(ctx, options.Query); err == nil {
			filtered := files[:0]
			for _, file := range files {
				if allowed(file.path) {
					filtered = append(filtered, file)
				}
			}
			return renderRankedMap(filtered, options)
		}
	}

	// Catalog's legacy map is preformatted, and a path beginning with spaces is
	// indistinguishable from a symbol line. Walk and render it again rather than
	// parsing that text; query ranking remains unavailable in the legacy backend.
	root := c.workspace
	if root == "" {
		return "(no outline)"
	}
	var files []rankedFile
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if excludedIndexDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, _, ok := c.LangFor(path); !ok {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || !allowed(relative) {
			return nil
		}
		symbols, err := c.OutlineFileWithRunner(ctx, runner, path)
		if err == nil && len(symbols) > 0 {
			files = append(files, rankedFile{path: relative, symbols: symbols})
		}
		return nil
	})
	return renderRankedMap(files, options)
}

func contextForRuntime(ctx context.Context, c *Catalog, runner execution.Runner, query string, tokenBudget int, allowed readPathFilter) string {
	if tokenBudget <= 0 {
		tokenBudget = 4000
	}
	mapBudget := tokenBudget * 3 / 4
	if mapBudget < 1 {
		mapBudget = tokenBudget
	}
	mapText := repositoryMapForRuntime(ctx, c, runner, MapOptions{Query: query, MaxLines: 200, MaxTokens: mapBudget}, allowed)
	var output strings.Builder
	output.WriteString("Repository map:\n")
	output.WriteString(mapText)
	if !strings.HasSuffix(mapText, "\n") {
		output.WriteByte('\n')
	}
	if c.index == nil {
		return fitTextBudget(output.String(), tokenBudget)
	}

	// Context is also preformatted by Catalog. Rebuild it from structured matches
	// so denied paths cannot be confused with excerpt delimiters in source text.
	matches, err := c.index.search(ctx, query, int(^uint(0)>>1), true)
	if err != nil {
		return fitTextBudget(output.String(), tokenBudget)
	}
	filtered := matches[:0]
	for _, match := range matches {
		if allowed(match.Path) {
			filtered = append(filtered, match)
			if len(filtered) == 24 {
				break
			}
		}
	}
	if len(filtered) == 0 {
		return fitTextBudget(output.String(), tokenBudget)
	}
	heading := "\nRelevant excerpts:\n"
	if estimatedTextTokens(output.String()+heading) > tokenBudget {
		return fitTextBudget(output.String(), tokenBudget)
	}
	output.WriteString(heading)
	for _, match := range filtered {
		line := match.Path + ":" + strconv.Itoa(match.Line) + ":" + strings.TrimSpace(match.Text) + "\n"
		if estimatedTextTokens(output.String()+line) > tokenBudget {
			break
		}
		output.WriteString(line)
	}
	return output.String()
}

type patchTool struct{ c *Catalog }

func (patchTool) Name() string { return "files.patch" }
func (patchTool) Description() string {
	return "Apply a unified diff. Prefer this over files.write for edits."
}
func (patchTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Apply patch", map[string]any{
		"diff": map[string]any{"type": "string"},
	}, []string{"diff"})
}
func (t patchTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Diff string `json:"diff"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	files, err := splitDiff(in.Diff)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	for _, f := range files {
		if err := rt.AllowPath(f.path, "write"); err != nil {
			return tool.Result{Content: err.Error(), IsError: true}, err
		}
	}
	var written []tool.FileReceipt
	for _, f := range files {
		tool.ObserveWrite(ctx, rt, f.path)
	}
	msg, err := commitPatch(rt.Workspace(), in.Diff, func(path string) { tool.ObserveWrite(ctx, rt, path) }, func(r tool.FileReceipt) { written = append(written, r) })
	for _, file := range files {
		_ = t.c.MarkDirty(file.path)
	}
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true, Written: written}, err
	}
	if extra := rt.Hook(ctx, "after_write", ""); extra != "" {
		msg += "\n" + extra
	}
	return tool.Result{Content: msg, Written: written}, nil
}

type formatTool struct{ c *Catalog }

func (formatTool) Name() string        { return "code.format" }
func (formatTool) Description() string { return "Run the configured formatter for a path." }
func (formatTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Format", map[string]any{
		"path": map[string]any{"type": "string"},
	}, []string{"path"})
}
func (t formatTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Path string `json:"path"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if err := rt.AllowPath(in.Path, "write"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	msg, err := t.c.FormatWithRunner(ctx, authorizedToolRunner{rt}, in.Path)
	_ = t.c.MarkDirty(in.Path)
	if err != nil {
		return tool.Result{Content: msg, IsError: true}, err
	}
	return tool.Result{Content: msg}, nil
}

type diagTool struct{ c *Catalog }

func (diagTool) Name() string { return "code.diagnose" }
func (diagTool) Description() string {
	return "Run configured tests/build and return file:line messages only."
}
func (diagTool) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Diagnose", map[string]any{
		"path": map[string]any{"type": "string"},
	}, nil)
}
func (t diagTool) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, _ := tool.Decode[struct {
		Path string `json:"path"`
	}](input)
	if in.Path != "" {
		if err := rt.AllowPath(in.Path, "read"); err != nil {
			return tool.Result{Content: err.Error(), IsError: true}, err
		}
	}
	out, code, err := t.c.DiagnoseWithRunner(ctx, authorizedToolRunner{rt}, in.Path)
	if err != nil {
		if out == "" {
			out = err.Error()
		}
		return tool.Result{Content: out, IsError: true}, err
	}
	if code != 0 {
		return tool.Result{Content: out, IsError: true}, nil
	}
	if strings.TrimSpace(out) == "" {
		out = "ok"
	}
	return tool.Result{Content: out}, nil
}
