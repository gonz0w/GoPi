package codevium

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// The local format-1 tree ID binds the operator's copy to the work file
// before any source is sent to inference. The client checks it again at publish.
type entry struct {
	Blob *string `json:"blob"`
	Kind string  `json:"kind"`
	Mode int     `json:"mode"`
	Path string  `json:"path"`
}

func objectID(kind string, b []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "codevium/%s/v1\x00", kind)
	h.Write(b)
	return fmt.Sprintf("%x", h.Sum(nil))
}

var badSource = errors.New("expected a clean, bounded Go source tree without links")

func snapshot(dir, dest string) (string, error) {
	return copyTree(dir, dest, nil)
}

func copyTree(dir, dest string, files map[string]bool) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", badSource
	}
	defer root.Close()
	var tree []entry
	remaining := 64 << 20
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return badSource
		}
		if p == "." {
			return nil
		}
		if len(tree) >= 4096 || len(p) > 255 || !pathPattern.MatchString(p) || d.Name() == ".git" || d.Name() == ".forge" || d.Name() == ".env" {
			return badSource
		}
		info, err := d.Info()
		if err != nil {
			return badSource
		}
		mode := info.Mode()
		path := filepath.Join(dest, p)
		e := entry{Path: p, Mode: int(mode.Perm())}
		switch mode {
		case os.ModeDir | 0755:
			e.Kind = "directory"
			if dest != "" {
				if err := os.Mkdir(path, 0755); err != nil {
					return badSource
				}
			}
		case 0644, 0755:
			f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
			if err != nil {
				return badSource
			}
			defer f.Close()
			st, err := f.Stat()
			if err != nil || !os.SameFile(info, st) {
				return badSource
			}
			limit := min(8<<20, remaining)
			data, err := io.ReadAll(io.LimitReader(f, int64(limit+1)))
			if err != nil || len(data) > limit {
				return badSource
			}
			remaining -= len(data)
			blob := objectID("blob", data)
			e.Kind = "file"
			e.Blob = &blob
			if dest != "" {
				out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
				if err != nil {
					return badSource
				}
				_, err = out.Write(data)
				if closeErr := out.Close(); err != nil || closeErr != nil {
					return badSource
				}
			}
			if files != nil {
				files[p] = true
			}
		default:
			return badSource
		}
		tree = append(tree, e)
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.SortFunc(tree, func(a, b entry) int { return strings.Compare(a.Path, b.Path) })
	raw, err := json.Marshal(tree)
	if err != nil {
		return "", badSource
	}
	return objectID("tree", raw), nil
}

var badEdit = errors.New("expected a changed body for one existing Go function")

// Keep the cause available to the trial without retaining parser errors or source.
type rejectedBody struct{ reason string }

func (rejectedBody) Error() string { return badEdit.Error() }
func (rejectedBody) Unwrap() error { return badEdit }

func targetFunction(src []byte, name string) (*token.FileSet, *ast.FuncDecl, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "source.go", src, 0)
	if err != nil || name == "init" || name == "_" {
		return nil, nil, badEdit
	}
	var target *ast.FuncDecl
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Name.Name != name {
			continue
		}
		if target != nil || f.Body == nil {
			return nil, nil, badEdit
		}
		target = f
	}
	if target == nil {
		return nil, nil, badEdit
	}
	return set, target, nil
}

// functionContext follows direct same-file bindings only. Selectors, function
// values and unresolved calls cannot justify disclosure of a guessed callee.
func functionContext(src []byte, name, path string) (string, error) {
	set, target, err := targetFunction(src, name)
	if err != nil {
		return "", err
	}
	text := func(fn *ast.FuncDecl) string {
		return string(src[set.PositionFor(fn.Pos(), false).Offset:set.PositionFor(fn.End(), false).Offset])
	}
	const limit = 16 << 10
	var b strings.Builder
	if target.End()-target.Pos() > limit {
		return "", badEdit
	}
	b.WriteString(text(target))
	seen := map[*ast.FuncDecl]bool{target: true}
	layer := []*ast.FuncDecl{target}
	for range 2 {
		var next []*ast.FuncDecl
		for _, fn := range layer {
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				ident, ok := call.Fun.(*ast.Ident)
				if !ok || ident.Obj == nil {
					return true
				}
				callee, ok := ident.Obj.Decl.(*ast.FuncDecl)
				if !ok || callee.Body == nil || seen[callee] {
					return true
				}
				seen[callee] = true
				header := fmt.Sprintf("\n\nRead-only helper at %s:%d\n", path, set.PositionFor(callee.Pos(), false).Line)
				if b.Len()+len(header)+int(callee.End()-callee.Pos()) <= limit {
					b.WriteString(header)
					b.WriteString(text(callee))
					next = append(next, callee)
				}
				return true
			})
		}
		layer = next
	}
	return b.String(), nil
}

// Accept one complete Go envelope. Never search for a usable snippet or
// discard surrounding prose. The stream limit includes the delimiters.
func unwrapGoBody(reply string) (string, error) {
	text := strings.TrimSpace(reply)
	const fence = "```"
	if !strings.HasPrefix(text, fence) {
		return text, nil
	}
	open, rest, ok := strings.Cut(text, "\n")
	if !ok || strings.TrimSuffix(open, "\r") != fence+"go" {
		return "", rejectedBody{"markdown"}
	}
	body, ok := strings.CutSuffix(rest, "\n"+fence)
	if !ok || strings.Contains(body, fence) {
		return "", rejectedBody{"markdown"}
	}
	return strings.TrimSpace(body), nil
}

func replaceBody(src []byte, name, body string) ([]byte, error) {
	set, target, err := targetFunction(src, name)
	if err != nil {
		return nil, err
	}
	body, err = unwrapGoBody(body)
	if err != nil {
		return nil, err
	}
	// Parse the reply inside a single function and reject extra declarations.
	fs := token.NewFileSet()
	wrapper := "package p\nfunc f(){\n" + body + "\n}"
	parsed, err := parser.ParseFile(fs, "body.go", wrapper, 0)
	if err != nil {
		if strings.HasPrefix(body, "func ") {
			return nil, rejectedBody{"function_wrapper"}
		}
		return nil, rejectedBody{"syntax"}
	}
	if len(parsed.Decls) != 1 || fs.PositionFor(parsed.End(), false).Offset != len(wrapper) {
		return nil, rejectedBody{"extra_declaration"}
	}
	statements := parsed.Decls[0].(*ast.FuncDecl).Body.List
	if len(statements) == 0 {
		return nil, rejectedBody{"empty"}
	}
	if len(statements) == 1 {
		if _, block := statements[0].(*ast.BlockStmt); block {
			return nil, rejectedBody{"outer_block"}
		}
	}
	start := set.PositionFor(target.Body.Lbrace, false).Offset
	end := set.PositionFor(target.Body.Rbrace, false).Offset + 1
	formatBody := func(stmts string) ([]byte, error) {
		code, err := format.Source([]byte("func f(){\n" + strings.TrimSpace(stmts) + "\n}"))
		if err != nil {
			return nil, err
		}
		return code[bytes.IndexByte(code, '{'):], nil
	}
	code, err := formatBody(body)
	old, oldErr := formatBody(string(src[start+1 : end-1]))
	if err != nil || oldErr != nil {
		return nil, rejectedBody{"format"}
	}
	if bytes.Equal(old, code) {
		return nil, rejectedBody{"unchanged"}
	}
	return bytes.Join([][]byte{src[:start], code, src[end:]}, nil), nil
}

// Preserve the client's private input boundary when pinning the assignment.
func readWork(path string) ([]byte, error) {
	invalid := errors.New("expected a private Codevium work file")
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, invalid
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return nil, invalid
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, invalid
	}
	return data, nil
}
