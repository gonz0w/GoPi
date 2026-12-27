package files

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/tool"
)

type rt struct {
	ws string
}

type trackingIndex struct{ path string }

func (i *trackingIndex) MarkDirty(path string) error {
	i.path = path
	return nil
}

func (r rt) Workspace() string { return r.ws }
func (rt) Run(context.Context, []string, tool.ExecOpts) (tool.ExecResult, error) {
	return tool.ExecResult{}, nil
}

func TestWriteMarksIndexDirtyAfterHooks(t *testing.T) {
	dir := t.TempDir()
	index := &trackingIndex{}
	input, _ := json.Marshal(map[string]string{"path": "hello.go", "content": "package main\n"})
	if _, err := (Write{options: Options{Index: index}}).Execute(context.Background(), input, rt{ws: dir}); err != nil {
		t.Fatal(err)
	}
	if index.path != filepath.Join(dir, "hello.go") {
		t.Fatalf("dirty path=%q", index.path)
	}
}

func TestWriteAtomicallyPreservesModeAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "private.txt")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]string{"path": "private.txt", "content": "new"})
	if _, err := (Write{}).Execute(context.Background(), input, rt{ws: dir}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new" {
		t.Fatalf("content = %q", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".private.txt.tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary files remain: %v", matches)
	}
}
func (rt) AllowPath(string, string) error              { return nil }
func (rt) AllowCommand(string) error                   { return nil }
func (rt) AllowNetwork(string) error                   { return nil }
func (rt) Hook(context.Context, string, string) string { return "" }

func TestFilesReadWriteListSearch(t *testing.T) {
	dir := t.TempDir()
	r := rt{ws: dir}
	ctx := context.Background()
	in, _ := json.Marshal(map[string]string{"path": "hello.go", "content": "package main\nfunc Hello() {}\n"})
	if _, err := (Write{}).Execute(ctx, in, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "hello.go")); err != nil {
		t.Fatal(err)
	}
	out, err := (Read{}).Execute(ctx, []byte(`{"path":"hello.go"}`), r)
	if err != nil || out.Content == "" {
		t.Fatalf("%v %q", err, out.Content)
	}
	list, err := (List{}).Execute(ctx, []byte(`{"path":"."}`), r)
	if err != nil || list.Content == "" {
		t.Fatal(err)
	}
	found, err := (Search{}).Execute(ctx, []byte(`{"query":"func Hello"}`), r)
	if err != nil || found.Content == "no matches" {
		t.Fatalf("search: %v %q", err, found.Content)
	}
}

func TestReadPaginatesWithReplayableContinuation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lines.txt"), []byte("zero\none\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reader := Read{}
	first, err := reader.Execute(context.Background(), []byte(`{"path":"lines.txt","limit":2}`), rt{ws: dir})
	if err != nil {
		t.Fatal(err)
	}
	if first.Content != "zero\none\n" || !first.Truncated || len(first.Continuation) == 0 {
		t.Fatalf("first page=%+v", first)
	}
	second, err := reader.Execute(context.Background(), first.Continuation, rt{ws: dir})
	if err != nil {
		t.Fatal(err)
	}
	if second.Content != "two\nthree\n" || second.Truncated {
		t.Fatalf("second page=%+v", second)
	}
}

func TestReadUsesByteLimitWithoutSplittingLines(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lines.txt"), []byte("first\nsecond\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := (Read{options: Options{MaxReadBytes: 7}}).Execute(context.Background(), []byte(`{"path":"lines.txt"}`), rt{ws: dir})
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "first\n" || !got.Truncated || len(got.Continuation) == 0 {
		t.Fatalf("bounded read=%+v", got)
	}
}

func TestReadRejectsLineLargerThanByteLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte("12345678\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := (Read{options: Options{MaxReadBytes: 4}}).Execute(context.Background(), []byte(`{"path":"long.txt"}`), rt{ws: dir})
	if err == nil || !result.IsError || !strings.Contains(result.Content, "max_read_bytes") {
		t.Fatalf("oversized line: result=%+v err=%v", result, err)
	}
}

func TestSearchSkipsOversizedBinaryAndNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	query := "needle"
	if err := os.WriteFile(filepath.Join(dir, "text.txt"), []byte("a "+query+" b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "binary.dat"), []byte(query+"\x00data"), 0o644); err != nil {
		t.Fatal(err)
	}
	large := make([]byte, maxRead+1)
	copy(large, query)
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), large, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "text.txt"), filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}

	got, err := (Search{}).Execute(context.Background(), []byte(`{"query":"needle"}`), rt{ws: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Content, "text.txt:1:") || strings.Contains(got.Content, "binary.dat") || strings.Contains(got.Content, "large.txt") || strings.Contains(got.Content, "link.txt") {
		t.Fatalf("search result = %q", got.Content)
	}
}

func TestSearchCancellationAndTraversalErrors(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := (Search{}).Execute(ctx, []byte(`{"query":"x"}`), rt{ws: dir})
	if !errors.Is(err, context.Canceled) || !result.IsError {
		t.Fatalf("canceled search: result=%+v err=%v", result, err)
	}

	result, err = (Search{}).Execute(context.Background(), []byte(`{"query":"x","path":"missing"}`), rt{ws: dir})
	if err == nil || !result.IsError {
		t.Fatalf("missing root: result=%+v err=%v", result, err)
	}
}
