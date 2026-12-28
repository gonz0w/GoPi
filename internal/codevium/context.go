package codevium

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

var (
	ambiguousContext    = errors.New("ambiguous Go context declaration")
	insufficientContext = errors.New("insufficient approved Go context or source budget")
)

type declaration struct {
	path       string
	src        []byte
	node       ast.Node
	unresolved map[*ast.Ident]bool
}

// scopedContext runs only on the private verified baseline. No index, imports,
// neighboring directories or previous assignment can contribute declarations.
func scopedContext(base string, a assignment, s Status, role string, files map[string]bool) (string, string, error) {
	if !s.allowed(role, a.file) || !files[a.file] {
		return "", "", denied
	}
	paths := strings.Split(a.contextFiles, ",")
	if len(paths) > 32 {
		return "", "", insufficientContext
	}
	seen := map[string]bool{a.file: true}
	for _, p := range paths {
		if seen[p] || !fs.ValidPath(p) || !pathPattern.MatchString(p) || filepath.Dir(p) != filepath.Dir(a.file) || !strings.HasSuffix(p, ".go") || !files[p] || !s.covers(p) {
			return "", "", denied
		}
		seen[p] = true
	}
	slices.Sort(paths)
	set := token.NewFileSet()
	symbols := map[string][]*declaration{}
	var tests []*declaration
	pkg := ""
	env := build.Context{GOOS: "linux", GOARCH: runtime.GOARCH, Compiler: "gc", ReleaseTags: build.Default.ReleaseTags}
	remaining := 2 << 20
	for _, p := range append([]string{a.file}, paths...) {
		src, err := os.ReadFile(filepath.Join(base, p))
		remaining -= len(src)
		if err != nil || remaining < 0 {
			return "", "", badSource
		}
		env.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(src)), nil }
		match, err := env.MatchFile(".", filepath.Base(p))
		if err != nil || !match && p == a.file {
			return "", "", insufficientContext
		}
		if !match {
			continue
		}
		f, err := parser.ParseFile(set, p, src, 0)
		if err != nil {
			return "", "", badSource
		}
		if pkg == "" {
			pkg = f.Name.Name
		}
		if f.Name.Name != pkg {
			continue
		}
		unresolved := map[*ast.Ident]bool{}
		for _, id := range f.Unresolved {
			unresolved[id] = true
		}
		test := strings.HasSuffix(p, "_test.go")
		for _, node := range f.Decls {
			add := func(name string, n ast.Node) {
				symbols[name] = append(symbols[name], &declaration{p, src, n, unresolved})
			}
			switch d := node.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil || d.Body == nil {
					continue
				}
				if test {
					if strings.HasPrefix(d.Name.Name, "Test") {
						tests = append(tests, &declaration{p, src, d, unresolved})
					}
				} else {
					add(d.Name.Name, d)
				}
			case *ast.GenDecl:
				if test {
					continue
				}
				for _, spec := range d.Specs {
					if typ, ok := spec.(*ast.TypeSpec); ok {
						add(typ.Name.Name, typ)
					}
				}
			}
		}
	}
	roots := symbols[a.name]
	if len(roots) > 1 {
		return "", "", ambiguousContext
	}
	if a.name == "init" || a.name == "_" || len(roots) != 1 || roots[0].path != a.file {
		return "", "", insufficientContext
	}
	if _, ok := roots[0].node.(*ast.FuncDecl); !ok {
		return "", "", badEdit
	}
	var out strings.Builder
	reads := []string{}
	if a.reads != "" {
		reads = strings.Split(a.reads, ",")
	}
	used := map[*declaration]bool{}
	emit := func(d *declaration, reason string) bool {
		start, end := set.PositionFor(d.node.Pos(), false), set.PositionFor(d.node.End(), false)
		excerpt := string(d.src[start.Offset:end.Offset])
		if _, ok := d.node.(*ast.TypeSpec); ok {
			excerpt = "type " + excerpt
		}
		part := fmt.Sprintf("%s %s:%d-%d sha256=%x\n%s\n", reason, d.path, start.Line, end.Line, sha256.Sum256(d.src), excerpt)
		// Same four-byte estimate as repository context. Include citations.
		if out.Len()+len(part) > 16<<10 {
			return false
		}
		out.WriteString(part)
		used[d] = true
		if d.path != a.file {
			reads = append(reads, d.path)
		}
		return true
	}
	queue := []*declaration{roots[0]}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		if used[d] {
			continue
		}
		reason := "Read-only referenced declaration"
		if d == roots[0] {
			reason = "Edit target"
		}
		if !emit(d, reason) {
			return "", "", insufficientContext
		}
		var problem error
		ast.Inspect(d.node, func(n ast.Node) bool {
			if problem != nil {
				return false
			}
			// A selector may depend on an import or a method. Do not guess
			// its binding from unrelated declarations in the package.
			if _, ok := n.(*ast.SelectorExpr); ok {
				problem = insufficientContext
				return false
			}
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if id.Obj == nil && !d.unresolved[id] {
				return true
			}
			candidates := symbols[id.Name]
			if id.Obj != nil && !slices.ContainsFunc(candidates, func(x *declaration) bool { return x.node == id.Obj.Decl }) {
				return true
			}
			if len(candidates) > 1 {
				problem = ambiguousContext
			} else if len(candidates) == 1 {
				queue = append(queue, candidates[0])
			} else if types.Universe.Lookup(id.Name) == nil && id.Name != "_" {
				problem = insufficientContext
			}
			return true
		})
		if problem != nil {
			return "", "", problem
		}
	}
	for _, test := range tests {
		found := false
		ast.Inspect(test.node, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if id, ok := call.Fun.(*ast.Ident); ok && id.Name == a.name && test.unresolved[id] {
					found = true
				}
			}
			return !found
		})
		if found {
			if !emit(test, "Read-only direct test") {
				return "", "", insufficientContext
			}
			break
		}
	}
	slices.Sort(reads)
	return out.String(), strings.Join(slices.Compact(reads), ","), nil
}
