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
			if err := os.Mkdir(path, 0755); err != nil {
				return badSource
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
			if err := os.WriteFile(path, data, mode); err != nil {
				return badSource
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

func function(src []byte, name string) (int, int, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "source.go", src, 0)
	if err != nil {
		return 0, 0, badEdit
	}
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == name && f.Recv == nil && f.Body != nil && name != "init" {
			return fset.PositionFor(f.Pos(), false).Offset, fset.PositionFor(f.End(), false).Offset, nil
		}
	}
	return 0, 0, badEdit
}

func replaceBody(src []byte, name, body string) ([]byte, error) {
	start, end, err := function(src, name)
	if err != nil {
		return nil, err
	}
	// Parse the reply inside a single function and reject extra declarations.
	fs := token.NewFileSet()
	wrapper := "package p\nfunc f(){\n" + body + "\n}"
	parsed, err := parser.ParseFile(fs, "body.go", wrapper, 0)
	if err != nil || len(parsed.Decls) != 1 || fs.PositionFor(parsed.End(), false).Offset != len(wrapper) {
		return nil, badEdit
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fragment.go", append([]byte("package p\n"), src[start:end]...), 0)
	if err != nil {
		return nil, badEdit
	}
	brace := fset.PositionFor(file.Decls[0].(*ast.FuncDecl).Body.Lbrace, false).Offset - len("package p\n")
	code, err := format.Source([]byte(string(src[start:start+brace]) + "{\n" + body + "\n}"))
	old, _ := format.Source([]byte(string(src[start:start+brace]) + "{\n" + strings.TrimSpace(string(src[start+brace+1:end-1])) + "\n}"))
	if err != nil || bytes.Equal(code, old) {
		return nil, badEdit
	}
	return bytes.Join([][]byte{src[:start], code, src[end:]}, nil), nil
}
