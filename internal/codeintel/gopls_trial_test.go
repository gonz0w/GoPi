package codeintel

import (
	"bufio"
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	trialImage = "golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe"
	rootURI    = "file:///workspace/"
	mainDoc    = "package demo\nimport \"demo/lib\"\nfunc Use() int { return lib.Value() }\n"
)

var trialFiles = map[string]string{
	"go.mod":         "module demo\n\ngo 1.26.0\n",
	"use.go":         mainDoc,
	"use_test.go":    "package demo\nimport \"testing\"\nfunc TestUse(t *testing.T){if Use()!=1{t.Fatal()}}\n",
	"lib/lib.go":     "package lib\ntype Reader interface{ Read() int }\ntype Number int\nfunc (Number) Read() int {return 1}\nfunc Value() int {return platform()}\n",
	"lib/linux.go":   "//go:build linux\n\npackage lib\nfunc platform() int{return 1}\n",
	"lib/other.go":   "//go:build !linux\n\npackage lib\nfunc platform() int{return 2}\n",
	"other/other.go": "package other\nfunc Value() int{return 4}\n",
}

type trialCase struct {
	method, file, word string
	line               int
	want               []string
}

var navigation = []trialCase{
	{"definition", "use.go", "Value", 3, []string{"lib/lib.go:5"}},
	{"implementation", "lib/lib.go", "Read()", 2, []string{"lib/lib.go:4"}},
	{"definition", "lib/lib.go", "platform", 5, []string{"lib/linux.go:4"}},
	{"references", "lib/lib.go", "Value", 5, []string{"lib/lib.go:5", "use.go:3"}},
	{"rename", "lib/lib.go", "Value", 5, []string{"lib/lib.go:5", "use.go:3"}},
}

type trialScore struct{ correct, wrong, missing int }

func (s *trialScore) count(got, want []string) {
	slices.Sort(got)
	got = slices.Compact(got)
	for _, loc := range got {
		if slices.Contains(want, loc) {
			s.correct++
		} else {
			s.wrong++
		}
	}
	for _, loc := range want {
		if !slices.Contains(got, loc) {
			s.missing++
		}
	}
}

func trialCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for p, src := range trialFiles {
		name := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func indexRound(t *testing.T, c *Catalog, dir string) trialScore {
	var score trialScore
	for _, q := range navigation {
		var got []string
		if q.method == "references" || q.method == "rename" {
			matches, err := c.Search(t.Context(), q.word, 20)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range matches {
				got = append(got, fmt.Sprintf("%s:%d", m.Path, m.Line))
			}
		} else {
			for _, sym := range c.FindSymbol(dir, strings.TrimSuffix(q.word, "()")) {
				got = append(got, fmt.Sprintf("%s:%d", sym.File, sym.Line))
			}
		}
		score.count(got, q.want)
	}
	return score
}

type sampleTimes []time.Duration

func (s sampleTimes) summary() string {
	slices.Sort(s)
	return fmt.Sprintf("p50=%s p95=%s", s[(len(s)-1)/2], s[(95*len(s)+99)/100-1])
}

func TestTrialIndex(t *testing.T) {
	var cold, warm sampleTimes
	var score trialScore
	for range 3 {
		dir := trialCopy(t)
		start := time.Now()
		c := Load(dir)
		if err := c.OpenIndex(t.Context(), IndexOptions{Path: filepath.Join(t.TempDir(), "trial.db")}); err != nil {
			t.Fatal(err)
		}
		if err := c.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		score = indexRound(t, c, dir)
		cold = append(cold, time.Since(start))
		for range 5 {
			start = time.Now()
			if indexRound(t, c, dir) != score {
				t.Fatal("unstable index")
			}
			warm = append(warm, time.Since(start))
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("index %+v cold %s warm %s", score, cold.summary(), warm.summary())
}

type object = map[string]any
type generation struct{ version, grant int }
type session struct {
	r       *bufio.Reader
	w       io.Writer
	id      int
	current generation
}

var fallback = errors.New("discard response and fall back to index and CLI")

func (s *session) send(m object) error {
	m["jsonrpc"] = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return fallback
	}
	_, err = fmt.Fprintf(s.w, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}
func (s *session) notify(method string, params object) error {
	return s.send(object{"method": method, "params": params})
}

func (s *session) receive(ctx context.Context, at generation) (json.RawMessage, error) {
	for range 512 {
		header, prefix, err := s.r.ReadLine()
		if err != nil || prefix || !bytes.HasPrefix(header, []byte("Content-Length: ")) {
			return nil, fallback
		}
		n, err := strconv.Atoi(string(header[len("Content-Length: "):]))
		if err != nil || n <= 0 || n > 1<<20 {
			return nil, fallback
		}
		if line, _, err := s.r.ReadLine(); err != nil || len(line) != 0 {
			return nil, fallback
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(s.r, b); err != nil {
			return nil, fallback
		}
		var msg struct {
			ID            json.RawMessage
			Method        string
			Result, Error json.RawMessage
		}
		if json.Unmarshal(b, &msg) != nil || ctx.Err() != nil || at != s.current {
			return nil, fallback
		}
		if msg.Method != "" {
			// Ignore notifications. Reject every server request, including applyEdit.
			if msg.ID != nil {
				if s.send(object{"id": msg.ID, "error": object{"code": -32601, "message": "disabled"}}) != nil {
					return nil, fallback
				}
			}
			continue
		}
		if string(msg.ID) != strconv.Itoa(s.id) || msg.Error != nil || msg.Result == nil {
			return nil, fallback
		}
		return msg.Result, nil
	}
	return nil, fallback
}
func (s *session) call(ctx context.Context, method string, params object) (json.RawMessage, error) {
	at := s.current
	s.id++
	if ctx.Err() != nil || s.send(object{"id": s.id, "method": method, "params": params}) != nil {
		return nil, fallback
	}
	return s.receive(ctx, at)
}

type lspRange struct{ Start struct{ Line int } }
type location struct {
	URI   string
	Range lspRange
}

func checkedLocation(uri string, line int) (string, error) {
	p, ok := strings.CutPrefix(uri, rootURI)
	src, exists := trialFiles[p]
	if !ok || !exists || line < 0 || line >= strings.Count(src, "\n") {
		return "", fallback
	}
	return fmt.Sprintf("%s:%d", p, line+1), nil
}

func (s *session) round(ctx context.Context) (trialScore, error) {
	var score trialScore
	for _, q := range navigation {
		pos := strings.Index(strings.Split(trialFiles[q.file], "\n")[q.line-1], q.word)
		params := object{"textDocument": object{"uri": rootURI + q.file}, "position": object{"line": q.line - 1, "character": pos}}
		if q.method == "references" {
			params["context"] = object{"includeDeclaration": true}
		}
		if q.method == "rename" {
			params["newName"] = "Renamed"
		}
		raw, err := s.call(ctx, "textDocument/"+q.method, params)
		if err != nil {
			return score, fmt.Errorf("%s: %w", q.method, err)
		}
		var locs []location
		if q.method == "rename" {
			var edits struct {
				DocumentChanges []struct {
					TextDocument struct {
						URI     string
						Version int
					}
					Edits []struct{ Range lspRange }
				}
			}
			if json.Unmarshal(raw, &edits) != nil {
				return score, fallback
			}
			for _, change := range edits.DocumentChanges {
				doc := change.TextDocument
				if doc.URI == "" || doc.URI == rootURI+"use.go" && doc.Version != s.current.version || doc.URI != rootURI+"use.go" && doc.Version != 0 {
					return score, fallback
				}
				for _, edit := range change.Edits {
					locs = append(locs, location{doc.URI, edit.Range})
				}
			}
		} else if json.Unmarshal(raw, &locs) != nil {
			return score, fallback
		}
		var got []string
		for _, loc := range locs {
			p, err := checkedLocation(loc.URI, loc.Range.Start.Line)
			if err != nil {
				return score, err
			}
			got = append(got, p)
		}
		score.count(got, q.want)
	}
	return score, nil
}

func trialArgs(dir string) []string {
	return []string{"run", "--rm", "--pull=never", "--read-only", "--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--memory", "768m", "--cpus", "2", "--pids-limit", "128", "--tmpfs", "/tmp:rw,size=384m", "-v", dir + ":/workspace:ro", "-w", "/workspace", "-e", "HOME=/tmp", "-e", "GOCACHE=/tmp/cache", "-e", "GOPATH=/tmp/gopath", "-e", "GOPROXY=off", "-e", "GOTOOLCHAIN=local", "-e", "CGO_ENABLED=0", "-e", "GOMAXPROCS=2"}
}

func TestTrialCLI(t *testing.T) {
	if os.Getenv("FORGE_TRIAL_CLI") != "1" {
		t.Skip("requires local pinned Docker image")
	}
	dir := trialCopy(t)
	for _, saved := range []bool{false, true} {
		if saved {
			if err := os.WriteFile(filepath.Join(dir, "use.go"), []byte(strings.Replace(mainDoc, "lib.Value", "lib.Absent", 1)), 0644); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		start := time.Now()
		name := "forge-cli-trial-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		args := append(trialArgs(dir), "--name", name, "--tmpfs", "/build:rw,exec,size=192m", "-e", "GOTMPDIR=/build", trialImage, "go", "test", "-count=1", "./...")
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if ctx.Err() != nil {
			removeTrial(t, name, true)
		} else {
			removeTrial(t, name, false)
		}
		cancel()
		if !saved && err != nil || saved && (err == nil || !bytes.Contains(out, []byte("use.go:3:"))) {
			t.Fatal("CLI evidence unavailable")
		}
		t.Logf("saved change=%t elapsed=%s", saved, time.Since(start))
	}
}

func trialBinary(p string) error {
	if !filepath.IsAbs(p) || strings.ContainsAny(p, ":\n") {
		return fallback
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&0111 == 0 {
		return fallback
	}
	meta, err := buildinfo.ReadFile(p)
	if err != nil || meta.Path != "golang.org/x/tools/gopls" || meta.Main.Version != "v0.21.1" || meta.Main.Replace != nil {
		return fallback
	}
	for _, kv := range meta.Settings {
		if kv.Key == "GOOS" && kv.Value == "linux" {
			return nil
		}
	}
	return fallback
}

func removeTrial(t *testing.T, name string, force bool) {
	t.Helper()
	cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if force {
		exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
	}
	out, err := exec.CommandContext(cleanup, "docker", "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
	if err != nil || len(out) != 0 {
		t.Error("cleanup unconfirmed")
	}
}
func trialSession(t *testing.T, bin string, cold, warm *sampleTimes) (trialScore, int) {
	t.Helper()
	dir := trialCopy(t)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	name := "forge-trial-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	args := append(trialArgs(dir), "-i", "--name", name, "-v", bin+":/gopls:ro", trialImage, "/gopls", "serve")
	cmd := exec.CommandContext(ctx, "docker", args...)
	w, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(fallback)
	}
	r, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(fallback)
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(fallback)
	}
	defer func() {
		w.Close()
		removeTrial(t, name, cmd.ProcessState == nil || ctx.Err() != nil)
		if cmd.ProcessState == nil {
			cancel()
			cmd.Wait()
		}
		for p, src := range trialFiles {
			b, err := os.ReadFile(filepath.Join(dir, p))
			if err != nil || string(b) != src {
				t.Error("fixture changed")
			}
		}
	}()
	s := session{r: bufio.NewReader(r), w: w, current: generation{1, 1}}
	_, err = s.call(ctx, "initialize", object{"rootUri": "file:///workspace", "capabilities": object{"workspace": object{"workspaceEdit": object{"documentChanges": true}}}})
	if err != nil || s.notify("initialized", object{}) != nil {
		t.Fatal("initialize", fallback)
	}
	uri := rootURI + "use.go"
	if s.notify("textDocument/didOpen", object{"textDocument": object{"uri": uri, "languageId": "go", "version": 1, "text": mainDoc}}) != nil {
		t.Fatal(fallback)
	}
	score, err := s.round(ctx)
	if err != nil {
		t.Fatal(err)
	}
	*cold = append(*cold, time.Since(start))
	for range 5 {
		start = time.Now()
		got, err := s.round(ctx)
		if err != nil || got != score {
			t.Fatal("unstable warm result", err)
		}
		*warm = append(*warm, time.Since(start))
	}
	s.current.version++
	if s.notify("textDocument/didChange", object{"textDocument": object{"uri": uri, "version": 2}, "contentChanges": []object{{"text": strings.Replace(mainDoc, "lib.Value", "lib.Absent", 1)}}}) != nil {
		t.Fatal(fallback)
	}
	start = time.Now()
	raw, err := s.call(ctx, "textDocument/diagnostic", object{"textDocument": object{"uri": uri}})
	var report struct {
		Items []struct {
			Range    lspRange
			Severity int
		}
	}
	if err != nil || json.Unmarshal(raw, &report) != nil {
		t.Fatal("diagnostics", fallback)
	}
	var got []string
	for _, item := range report.Items {
		if item.Severity != 1 {
			continue
		}
		p, err := checkedLocation(uri, item.Range.Start.Line)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, p)
	}
	t.Logf("overlay diagnostics=%v elapsed=%s", got, time.Since(start))
	score.count(got, []string{"use.go:3"})
	peakRaw, err := exec.CommandContext(ctx, "docker", "exec", name, "cat", "/sys/fs/cgroup/memory.peak").Output()
	peak, parseErr := strconv.Atoi(strings.TrimSpace(string(peakRaw)))
	if err != nil || parseErr != nil || peak <= 0 {
		t.Fatal("memory unavailable")
	}
	if _, err := s.call(ctx, "shutdown", nil); err != nil || s.notify("exit", nil) != nil {
		t.Fatal("shutdown", fallback)
	}
	w.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal("server exit", fallback)
	}
	return score, peak
}

func TestTrialGopls(t *testing.T) {
	p := os.Getenv("FORGE_TRIAL_GOPLS")
	if p == "" {
		t.Skip("no selected Linux gopls, fall back to index and CLI")
	}
	if trialBinary(p) != nil {
		t.Fatal(fallback)
	}
	var cold, warm sampleTimes
	peak := 0
	for range 3 {
		score, n := trialSession(t, p, &cold, &warm)
		t.Logf("score %+v peak=%d", score, n)
		peak = max(peak, n)
	}
	t.Logf("gopls cold %s warm %s peak=%d model bytes=0", cold.summary(), warm.summary(), peak)
}

func TestTrialFallback(t *testing.T) {
	if trialBinary(filepath.Join(t.TempDir(), "missing")) == nil {
		t.Fatal("missing binary")
	}
	for _, uri := range []string{"file:///other/use.go", rootURI + "../use.go", rootURI + "private.go", "https://example.invalid/use.go"} {
		if _, err := checkedLocation(uri, 0); err == nil {
			t.Fatal("outside fixture")
		}
	}
	for _, mode := range []string{"late", "cancel", "crash", "grant", "version", "deny"} {
		var input, output bytes.Buffer
		s := session{r: bufio.NewReader(&input), w: &input, id: 1, current: generation{1, 1}}
		ctx, cancel := context.WithCancel(t.Context())
		at := s.current
		id := 1
		switch mode {
		case "late":
			id = 2
		case "cancel":
			cancel()
		case "grant":
			s.current.grant++
		case "version":
			s.current.version++
		case "deny":
			for _, method := range []string{"workspace/applyEdit", "workspace/executeCommand"} {
				if s.send(object{"method": method, "id": 9}) != nil {
					t.Fatal("fixture")
				}
			}
		}
		if mode != "crash" {
			s.send(object{"id": id, "result": "answer"})
		}
		s.w = &output
		raw, err := s.receive(ctx, at)
		cancel()
		if mode == "deny" {
			if err != nil || bytes.Count(output.Bytes(), []byte("-32601")) != 2 {
				t.Fatal("server request accepted")
			}
		} else if !errors.Is(err, fallback) || raw != nil {
			t.Fatal("unsafe response", mode)
		}
	}
}

func TestTrialResponses(t *testing.T) {
	for _, mode := range []string{"complete", "outside", "stale edit", "stale id"} {
		var wire, requests bytes.Buffer
		srv := session{w: &wire}
		for i, q := range navigation {
			var locs, edits []object
			for _, want := range q.want {
				file, line, _ := strings.Cut(want, ":")
				n, _ := strconv.Atoi(line)
				uri := rootURI + file
				version := 0
				if file == "use.go" {
					version = 1
				}
				if mode == "outside" {
					uri = "file:///another/project.go"
				}
				if mode == "stale edit" {
					version = 3
				}
				span := object{"start": object{"line": n - 1}}
				locs = append(locs, object{"uri": uri, "range": span})
				edits = append(edits, object{"textDocument": object{"uri": uri, "version": version}, "edits": []object{{"range": span}}})
			}
			var result any = locs
			if q.method == "rename" {
				result = object{"documentChanges": edits}
			}
			id := i + 1
			if mode == "stale id" {
				id++
			}
			if err := srv.send(object{"id": id, "result": result}); err != nil {
				t.Fatal(err)
			}
		}
		s := session{w: &requests, r: bufio.NewReader(&wire), current: generation{1, 1}}
		score, err := s.round(t.Context())
		if mode == "complete" {
			if err != nil || score != (trialScore{correct: 7}) {
				t.Fatal(score, err)
			}
		} else if !errors.Is(err, fallback) {
			t.Fatal(mode)
		}
	}
}
