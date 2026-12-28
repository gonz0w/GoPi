package files

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"forge/internal/ferr"
	"forge/internal/fsx"
	"forge/internal/tool"
)

const maxRead = 1 << 20
const binaryProbeSize = 8 << 10

type Options struct {
	MaxReadBytes int
	MaxMatches   int
	MaxFileBytes int
	Exclude      []string
	Index        PathIndexer
}

type PathIndexer interface {
	MarkDirty(path string) error
}

func Register(r *tool.Registry, options Options) {
	r.RegisterEffect(Read{options: options}, tool.EffectReadOnly)
	r.RegisterEffect(Write{options: options}, tool.EffectMutation)
	r.RegisterEffect(List{}, tool.EffectReadOnly)
	r.RegisterEffect(Search{options: options}, tool.EffectReadOnly)
}

type Read struct{ options Options }

func (Read) Name() string { return "files.read" }
func (Read) Description() string {
	return "Read a UTF-8 text file from the workspace."
}
func (Read) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Read a file", map[string]any{
		"path":   map[string]any{"type": "string", "description": "Workspace-relative path"},
		"offset": map[string]any{"type": "integer", "minimum": 0, "description": "Zero-based line offset"},
		"limit":  map[string]any{"type": "integer", "minimum": 1, "description": "Maximum lines to return"},
	}, []string{"path"})
}

func (t Read) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  *int   `json:"limit"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if err := rt.AllowPath(in.Path, "read"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	p := resolve(rt.Workspace(), in.Path)
	file, err := os.Open(p)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, ferr.Tool("read", err.Error())
	}
	defer file.Close()
	limit := t.options.MaxReadBytes
	if limit <= 0 {
		limit = maxRead
	}
	if in.Offset < 0 || in.Limit != nil && *in.Limit <= 0 {
		err := ferr.Tool("args", "offset must be nonnegative and limit must be positive")
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	return readLines(file, in.Path, in.Offset, in.Limit, limit)
}

func readLines(file io.Reader, path string, offset int, requested *int, maxBytes int) (tool.Result, error) {
	lineLimit := 2000
	if requested != nil {
		lineLimit = *requested
	}
	reader := bufio.NewReader(file)
	var output strings.Builder
	line, returned := 0, 0
	for {
		collectLimit := 0
		if line >= offset {
			collectLimit = maxBytes - output.Len()
		}
		text, tooLong, readErr := readBoundedLine(reader, collectLimit)
		if readErr != nil && readErr != io.EOF {
			return tool.Result{Content: readErr.Error(), IsError: true}, ferr.Tool("read", readErr.Error())
		}
		if text == "" && !tooLong && readErr == io.EOF {
			return tool.Result{Content: output.String()}, nil
		}
		if line >= offset {
			if returned >= lineLimit {
				return pagedReadResult(output.String(), path, line, lineLimit), nil
			}
			if tooLong {
				if output.Len() == 0 {
					err := ferr.Tool("read", "line exceeds tools.files.max_read_bytes")
					return tool.Result{Content: err.Error(), IsError: true}, err
				}
				return pagedReadResult(output.String(), path, line, lineLimit), nil
			}
			output.WriteString(text)
			returned++
		}
		line++
		if readErr == io.EOF {
			return tool.Result{Content: output.String()}, nil
		}
	}
}

func readBoundedLine(reader *bufio.Reader, limit int) (string, bool, error) {
	var output strings.Builder
	tooLong := false
	for {
		fragment, err := reader.ReadSlice('\n')
		if !tooLong && output.Len()+len(fragment) <= limit {
			output.Write(fragment)
		} else if len(fragment) > 0 {
			tooLong = true
		}
		if err == nil || err == io.EOF {
			return output.String(), tooLong, err
		}
		if err != bufio.ErrBufferFull {
			return "", tooLong, err
		}
	}
}

func pagedReadResult(content, path string, offset, limit int) tool.Result {
	continuation, _ := json.Marshal(map[string]any{"path": path, "offset": offset, "limit": limit})
	return tool.Result{Content: content, Truncated: true, Continuation: continuation}
}

type Write struct{ options Options }

func (Write) Name() string { return "files.write" }
func (Write) Description() string {
	return "Write a text file in the workspace, creating parent directories as needed."
}
func (Write) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Write a file", map[string]any{
		"path":    map[string]any{"type": "string"},
		"content": map[string]any{"type": "string"},
	}, []string{"path", "content"})
}

func (t Write) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if err := rt.AllowPath(in.Path, "write"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	p := resolve(rt.Workspace(), in.Path)
	if t.options.Index != nil {
		defer func() { _ = t.options.Index.MarkDirty(p) }()
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, ferr.Tool("write", err.Error())
	}
	tool.ObserveWrite(ctx, rt, in.Path)
	staged, err := fsx.StageWrite(p, []byte(in.Content), 0o644)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, ferr.Tool("write", err.Error())
	}
	defer staged.Cleanup()
	tool.ObserveWrite(ctx, rt, in.Path)
	if err := staged.Commit(); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, ferr.Tool("write", err.Error())
	}
	msg := "wrote " + in.Path
	if extra := rt.Hook(ctx, "after_write", in.Path); extra != "" {
		msg += "\n" + extra
	}
	return tool.Result{Content: msg, Written: []tool.FileReceipt{tool.Written(in.Path, []byte(in.Content))}}, nil
}

type List struct{}

func (List) Name() string { return "files.list" }
func (List) Description() string {
	return "List files and directories at a workspace path."
}
func (List) Schema() tool.JSONSchema {
	return tool.ObjectSchema("List a directory", map[string]any{
		"path": map[string]any{"type": "string"},
	}, nil)
}

func (List) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Path string `json:"path"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if in.Path == "" {
		in.Path = "."
	}
	if err := rt.AllowPath(in.Path, "read"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	p := resolve(rt.Workspace(), in.Path)
	entries, err := os.ReadDir(p)
	if err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, ferr.Tool("list", err.Error())
	}
	var b strings.Builder
	for _, e := range entries {
		if e.IsDir() {
			b.WriteString(e.Name())
			b.WriteString("/\n")
			continue
		}
		b.WriteString(e.Name())
		b.WriteByte('\n')
	}
	return tool.Result{Content: b.String()}, nil
}

type Search struct{ options Options }

func (Search) Name() string { return "files.search" }
func (Search) Description() string {
	return "Search workspace files for a substring. Returns file:line matches."
}
func (Search) Schema() tool.JSONSchema {
	return tool.ObjectSchema("Search files", map[string]any{
		"query": map[string]any{"type": "string"},
		"path":  map[string]any{"type": "string"},
	}, []string{"query"})
}

func (t Search) Execute(ctx context.Context, input json.RawMessage, rt tool.Runtime) (tool.Result, error) {
	in, err := tool.Decode[struct {
		Query string `json:"query"`
		Path  string `json:"path"`
	}](input)
	if err != nil {
		return tool.Result{}, ferr.Tool("args", err.Error())
	}
	if in.Path == "" {
		in.Path = "."
	}
	if err := rt.AllowPath(in.Path, "read"); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	root := resolve(rt.Workspace(), in.Path)
	maxMatches := t.options.MaxMatches
	if maxMatches <= 0 {
		maxMatches = 50
	}
	maxFileBytes := t.options.MaxFileBytes
	if maxFileBytes <= 0 {
		maxFileBytes = maxRead
	}
	var b strings.Builder
	count := 0
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if count >= maxMatches {
			return fs.SkipAll
		}
		if d.IsDir() {
			if excluded(rt.Workspace(), path, d.Name(), t.options.Exclude) {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > int64(maxFileBytes) {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		var probe [binaryProbeSize]byte
		n, readErr := io.ReadFull(f, probe[:])
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			_ = f.Close()
			return readErr
		}
		if bytes.IndexByte(probe[:n], 0) >= 0 {
			_ = f.Close()
			return nil
		}
		data := append([]byte(nil), probe[:n]...)
		rest, readErr := io.ReadAll(io.LimitReader(f, int64(maxFileBytes+1-n)))
		closeErr := f.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if bytes.IndexByte(rest, 0) >= 0 {
			return nil
		}
		data = append(data, rest...)
		if len(data) > maxFileBytes {
			return nil
		}
		rel, _ := filepath.Rel(rt.Workspace(), path)
		for i, line := range strings.Split(string(data), "\n") {
			if err := ctx.Err(); err != nil {
				return err
			}
			if strings.Contains(line, in.Query) {
				b.WriteString(rel)
				b.WriteByte(':')
				b.WriteString(strconv.Itoa(i + 1))
				b.WriteByte(':')
				b.WriteString(strings.TrimSpace(line))
				b.WriteByte('\n')
				count++
				if count >= maxMatches {
					return fs.SkipAll
				}
			}
		}
		return nil
	})
	if walkErr != nil {
		if err := ctx.Err(); err != nil {
			return tool.Result{Content: err.Error(), IsError: true}, err
		}
		err := ferr.Tool("search", walkErr.Error())
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	if count == 0 {
		return tool.Result{Content: "no matches"}, nil
	}
	return tool.Result{Content: b.String()}, nil
}

func excluded(workspace, path, name string, patterns []string) bool {
	if len(patterns) == 0 {
		patterns = []string{".git", "node_modules", "vendor", "dist", "__pycache__", ".venv", "venv"}
	}
	rel, _ := filepath.Rel(workspace, path)
	rel = filepath.ToSlash(rel)
	for _, pattern := range patterns {
		pattern = filepath.ToSlash(strings.TrimSuffix(pattern, "/**"))
		if name == pattern || rel == pattern || strings.HasPrefix(rel, pattern+"/") {
			return true
		}
		if matched, _ := filepath.Match(pattern, rel); matched {
			return true
		}
	}
	return false
}

func resolve(workspace, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(workspace, path)
}
