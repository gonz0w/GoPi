package codeintel

import (
	"bufio"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"forge/internal/execution"
)

func (c *Catalog) OutlineFile(path string) ([]Symbol, error) {
	return c.OutlineFileWithRunner(context.Background(), c.runner, path)
}

func (c *Catalog) OutlineFileWithRunner(ctx context.Context, runner execution.Runner, path string) ([]Symbol, error) {
	language, _, ok := c.LangFor(path)
	if !ok {
		return c.outlineFileLegacy(ctx, runner, path)
	}
	if c.index != nil {
		if err := c.index.refreshPath(ctx, c, runner, path); err == nil {
			abs, _ := filepath.Abs(path)
			rel, relErr := filepath.Rel(c.index.workspace, abs)
			if relErr == nil {
				return c.index.symbolsForPath(ctx, filepath.ToSlash(rel), path)
			}
		} else if _, strict := runner.(interface{ strictExecution() }); strict {
			return nil, err
		}
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parsed, err := c.extractFile(ctx, runner, language, path, content)
	if err != nil {
		return nil, err
	}
	return parsed.Symbols, nil
}

func (c *Catalog) extractFile(ctx context.Context, runner execution.Runner, language, path string, content []byte) (parsedFile, error) {
	_, lang, ok := c.LangFor(path)
	if !ok {
		return parsedFile{}, fmt.Errorf("unsupported source file %s", path)
	}
	if lang.Outline == "command" {
		symbols, err := c.outlineCmd(ctx, runner, lang.Command, path)
		return parsedFile{Symbols: symbols}, err
	}
	if grammarFor(language, path) != nil {
		if parsed, err := parseTreeSitter(ctx, language, path, content); err == nil {
			return parsed, nil
		} else if ctx.Err() != nil {
			return parsedFile{}, ctx.Err()
		}
	}
	symbols, err := c.outlineFileLegacy(ctx, runner, path)
	return parsedFile{Symbols: symbols}, err
}

func (c *Catalog) outlineFileLegacy(ctx context.Context, runner execution.Runner, path string) ([]Symbol, error) {
	_, lang, ok := c.LangFor(path)
	if !ok {
		lang = Lang{Outline: "ctags"}
	}
	switch lang.Outline {
	case "go":
		return outlineGo(path)
	case "command":
		return c.outlineCmd(ctx, runner, lang.Command, path)
	default:
		return c.outlineCtags(ctx, runner, path, lang.Ctags)
	}
}

func outlineGo(path string) ([]Symbol, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []Symbol
	for _, d := range f.Decls {
		switch n := d.(type) {
		case *ast.FuncDecl:
			if n.Name == nil {
				continue
			}
			pos := fset.Position(n.Pos())
			kind := "func"
			if n.Recv != nil {
				kind = "method"
			}
			out = append(out, Symbol{Name: n.Name.Name, Kind: kind, File: path, Line: pos.Line})
		case *ast.GenDecl:
			for _, spec := range n.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					pos := fset.Position(s.Pos())
					out = append(out, Symbol{Name: s.Name.Name, Kind: "type", File: path, Line: pos.Line})
				case *ast.ValueSpec:
					for _, name := range s.Names {
						pos := fset.Position(name.Pos())
						kind := "var"
						if n.Tok == token.CONST {
							kind = "const"
						}
						out = append(out, Symbol{Name: name.Name, Kind: kind, File: path, Line: pos.Line})
					}
				}
			}
		}
	}
	return out, nil
}

func (c *Catalog) outlineCtags(ctx context.Context, runner execution.Runner, path, lang string) ([]Symbol, error) {
	if runner == nil {
		return nil, fmt.Errorf("outline runner is not configured")
	}
	commandPath := c.commandPath(path)
	args := []string{"-x", "--_xformat=%N\t%K\t%n\t%F", commandPath}
	if lang != "" {
		args = []string{"-x", "--language-force=" + lang, "--_xformat=%N\t%K\t%n\t%F", commandPath}
	}
	res, err := runner.Run(ctx, append([]string{"ctags"}, args...), execution.Options{
		WorkDir: c.workspace, MaxOutputBytes: subprocessMaxOutputBytes,
	})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		res, err = runner.Run(ctx, []string{"ctags", "-x", commandPath}, execution.Options{
			WorkDir: c.workspace, MaxOutputBytes: subprocessMaxOutputBytes,
		})
		if err != nil {
			return nil, err
		}
		if res.ExitCode != 0 {
			return nil, commandExitError("ctags", res)
		}
		return parseCtagsX(res.Stdout, path), nil
	}
	return parseCtagsTabs(res.Stdout, path), nil
}

func parseCtagsTabs(s, fallback string) []Symbol {
	var out []Symbol
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		if len(p) < 3 {
			continue
		}
		line, _ := strconv.Atoi(p[2])
		file := fallback
		if len(p) > 3 && p[3] != "" {
			file = p[3]
		}
		out = append(out, Symbol{Name: p[0], Kind: p[1], File: file, Line: line})
	}
	return out
}

func parseCtagsX(s, fallback string) []Symbol {
	var out []Symbol
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 {
			continue
		}
		line, _ := strconv.Atoi(f[2])
		file := fallback
		if len(f) > 3 {
			file = f[3]
		}
		out = append(out, Symbol{Name: f[0], Kind: f[1], File: file, Line: line})
	}
	return out
}

func (c *Catalog) outlineCmd(ctx context.Context, runner execution.Runner, argv []string, path string) ([]Symbol, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("outline_cmd empty")
	}
	if runner == nil {
		return nil, fmt.Errorf("outline runner is not configured")
	}
	command := append([]string(nil), argv...)
	command = append(command, c.commandPath(path))
	res, err := runner.Run(ctx, command, execution.Options{
		WorkDir: c.workspace, MaxOutputBytes: subprocessMaxOutputBytes,
	})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, commandExitError(argv[0], res)
	}
	return parseCtagsTabs(res.Stdout, path), nil
}

func (c *Catalog) commandPath(path string) string {
	if c.workspace == "" || !filepath.IsAbs(path) {
		return path
	}
	relative, err := filepath.Rel(c.workspace, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return path
	}
	return relative
}

func commandExitError(name string, res execution.Result) error {
	if output := strings.TrimSpace(combinedOutput(res)); output != "" {
		return fmt.Errorf("%s exited with code %d: %s", name, res.ExitCode, output)
	}
	return fmt.Errorf("%s exited with code %d", name, res.ExitCode)
}

func FormatSymbols(syms []Symbol) string {
	var b strings.Builder
	for _, s := range syms {
		rel := s.File
		fmt.Fprintf(&b, "%s\t%s\t%s:%d\n", s.Name, s.Kind, rel, s.Line)
	}
	return b.String()
}

func (c *Catalog) Map(root string, limit int) string {
	if c.index != nil {
		return c.RepositoryMap(context.Background(), MapOptions{MaxLines: limit})
	}
	return c.mapLegacy(root, limit)
}

func (c *Catalog) mapLegacy(root string, limit int) string {
	return c.mapLegacyWithRunner(context.Background(), c.runner, root, limit)
}

func (c *Catalog) mapLegacyWithRunner(ctx context.Context, runner execution.Runner, root string, limit int) string {
	if limit <= 0 {
		limit = 80
	}
	var b strings.Builder
	n := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if excludedIndexDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, _, ok := c.LangFor(path); !ok {
			return nil
		}
		syms, err := c.OutlineFileWithRunner(ctx, runner, path)
		if err != nil || len(syms) == 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		fmt.Fprintf(&b, "%s\n", rel)
		n++
		for _, s := range syms {
			fmt.Fprintf(&b, "  %s %s\n", s.Kind, s.Name)
			n++
			if n >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	if b.Len() == 0 {
		return "(no outline)"
	}
	return b.String()
}

func (c *Catalog) FindSymbol(root, name string) []Symbol {
	return c.FindSymbolWithRunner(context.Background(), c.runner, root, name)
}

func (c *Catalog) FindSymbolWithRunner(ctx context.Context, runner execution.Runner, root, name string) []Symbol {
	if c.index != nil {
		if err := c.index.ensureFresh(ctx, c, runner); err == nil {
			if symbols, err := c.index.findSymbol(ctx, name); err == nil {
				return symbols
			}
		}
	}
	return c.findSymbolLegacy(ctx, runner, root, name)
}

func (c *Catalog) findSymbolLegacy(ctx context.Context, runner execution.Runner, root, name string) []Symbol {
	var out []Symbol
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if excludedIndexDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, _, ok := c.LangFor(path); !ok {
			return nil
		}
		syms, err := c.OutlineFileWithRunner(ctx, runner, path)
		if err != nil {
			return nil
		}
		for _, s := range syms {
			if s.Name == name {
				rel, _ := filepath.Rel(root, path)
				s.File = rel
				out = append(out, s)
			}
		}
		return nil
	})
	return out
}
