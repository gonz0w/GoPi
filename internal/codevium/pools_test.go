package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func poolHome(t *testing.T) (string, poolProfile) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".forge", "worker")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := readyTask()
	return dir, poolProfile{Project: s.Project, Incarnation: strings.Repeat("c", 64), Task: s.Task.ID, Baseline: s.Baseline, Target: "pkg/x.go:x", Expires: time.Now().Unix() + 300, Disclosure: "local-source", Spend: "zero",
		Implementation: []poolRoute{{"writer", 8011, "", 256}}, Testing: []poolRoute{{"test", 8012, "", 40}}, Review: []poolRoute{{"reader", 8013, "", 32}}}
}

func savePools(t *testing.T, dir string, v poolProfile) {
	t.Helper()
	raw, err := yaml.Marshal(v)
	if err != nil || os.WriteFile(filepath.Join(dir, "pools.yaml"), raw, 0600) != nil {
		t.Fatal("write profile")
	}
}

func TestPoolRouteDefaults(t *testing.T) {
	dir, v := poolHome(t)
	raw, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	// The first route lacks a token budget. The second needs no credential.
	before, _, ok := strings.Cut(string(raw), "review:")
	if !ok {
		t.Fatal("missing review pool")
	}
	profile := before + `review:
  - {model: disabled, port: 8014, credential: missing}
  - {model: reader, port: 8013, credential: "", max_tokens: 32}
`
	if err := os.WriteFile(filepath.Join(dir, "pools.yaml"), []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	p, lock, err := openPools(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if p.review.slot != 2 || p.review.ID() != "reader" || p.review.limit != 32 {
		t.Fatal("unexpected route defaults")
	}
}

func TestPoolApproval(t *testing.T) {
	for _, mode := range []string{"expired", "spend", "disclosure", "absent", "disabled", "shared", "reference", "credential", "permissions", "unknown", "extra", "busy", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			dir, v := poolHome(t)
			path := filepath.Join(dir, "pools.yaml")
			switch mode {
			case "expired":
				v.Expires = 1
			case "spend":
				v.Spend = "paid"
			case "disclosure":
				v.Disclosure = "remote"
			case "absent":
				v.Testing = nil
			case "disabled":
				v.Testing[0].MaxTokens = 0
			case "shared":
				v.Testing[0].Port = v.Review[0].Port
			case "reference":
				v.Review[0].Credential = "../private"
			case "credential":
				v.Review[0].Credential = "missing"
			}
			savePools(t, dir, v)
			switch mode {
			case "permissions":
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			case "unknown", "extra":
				raw, _ := os.ReadFile(path)
				extra := "rogue: private\n"
				if mode == "extra" {
					extra = "---\n{}\n"
				}
				if err := os.WriteFile(path, append(raw, extra...), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if os.Rename(path, path+".old") != nil || os.Symlink(path+".old", path) != nil {
					t.Fatal("link")
				}
			case "busy":
				_, lock, err := openPools(io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			p, f, err := openPools(io.Discard)
			if err == nil || p != nil || f != nil || strings.Contains(err.Error(), "private/") {
				t.Fatal("unexpected profile", err)
			}
		})
	}
	for _, flag := range []string{"--model=desktop", "--port=1234", "--metrics", "--timings", "--context-files=x.go", "--targets=a.go:a,b.go:b"} {
		err := run(t.Context(), []string{"submit", "--worker-pools", flag}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "one target") {
			t.Fatal(flag, err)
		}
	}
}

func TestWorkerPools(t *testing.T) {
	dir, v := poolHome(t)
	var desktopCalls atomic.Int32
	desktop := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { desktopCalls.Add(1) }))
	defer desktop.Close()
	t.Setenv("OPENAI_BASE_URL", desktop.URL)
	t.Setenv("OPENAI_API_KEY", "desktop-private")
	t.Setenv("OPENAI_MODEL", "first")
	state, base := t.TempDir(), t.TempDir()
	write := func(path string, b []byte) {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(base, "pkg"), 0755); err != nil {
		t.Fatal(err)
	}
	for file, src := range map[string]string{"x.go": "package p\nfunc x(n int) int {return n}\n", "data.go": "package p\n// private-verifier\n"} {
		if err := os.WriteFile(filepath.Join(base, "pkg", file), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := snapshot(base, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := readyTask()
	s.Task.Checkpoint.Role = "repair"
	s.Task.Checkpoint.Grant.Deadline = v.Expires
	s.Task.Checkpoint.Grant.Actions = append(s.Task.Checkpoint.Grant.Actions, "inspect", "checkpoint")
	raw, _ := json.Marshal(s)
	status := filepath.Join(state, "status")
	write(status, raw)
	sel := Selection{Client: exe, Config: filepath.Join(state, "profile"), Agent: "agent-b", Project: s.Project, Repair: s.Task.ID, Work: filepath.Join(state, "work"), Incarnation: v.Incarnation}
	work, _ := json.Marshal(workRecord{Baseline: s.Baseline, Tree: tree})
	write(sel.Work, work)
	c := localClient{selection: &sel, agent: sel.Agent, work: sel.Work, prepared: Workspace{Project: s.Project, Task: s.Task.ID, Revision: s.Baseline, Tree: tree}}
	a := assignment{baseline: base, file: "pkg/x.go", name: "x", intent: "double", reads: "pkg/data.go"}
	calls := make(chan string, 32)
	endpoint := func(name, answer string, limit int) poolRoute {
		write(filepath.Join(dir, name+".token"), []byte("private-"+name))
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls <- name
			b, _ := io.ReadAll(r.Body)
			var req struct {
				Model    string
				Max      int `json:"max_tokens"`
				Messages []struct{ Content string }
			}
			if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer private-"+name || json.Unmarshal(b, &req) != nil || req.Model != name || req.Max != limit || len(req.Messages) != 2 || bytes.Contains(b, []byte("private")) || bytes.Contains(b, []byte("invalid-input")) && name == "reader" {
				t.Error("wrong routing or disclosure", name)
			}
			if name != "writer" && !bytes.Contains(b, []byte("return n * 2")) {
				t.Error("missing candidate")
			}
			if name == "failed" {
				http.Error(w, "private-response", 503)
				return
			}
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: [DONE]\n\n", answer)
		}))
		t.Cleanup(srv.Close)
		return poolRoute{name, uint16(srv.Listener.Addr().(*net.TCPAddr).Port), name, limit}
	}
	v.Implementation = []poolRoute{endpoint("writer", "return n * 2", 256)}
	v.Testing = []poolRoute{{"paused", 1, "", 0}, endpoint("tester", "invalid-input", 40)}
	v.Review = []poolRoute{endpoint("reader", "correctness", 32)}
	sent := filepath.Join(state, "sent")
	attempt := func(want, blocked string) {
		t.Helper()
		savePools(t, dir, v)
		var log bytes.Buffer
		p, lock, err := openPools(&log)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		w := worker{client: c, pools: p, check: func(_ context.Context, path string) error {
			b, err := os.ReadFile(filepath.Join(path, "pkg/x.go"))
			if err != nil || !bytes.Contains(b, []byte("return n * 2")) {
				t.Fatal("missing edit")
			}
			if blocked == "revoked" {
				write(status, []byte("{}"))
			}
			return nil
		}}
		result, err := w.propose(t.Context(), a)
		var got []string
		for len(calls) > 0 {
			got = append(got, <-calls)
		}
		if strings.Join(got, ",") != want || desktopCalls.Load() != 0 || strings.Contains(log.String(), "private") {
			t.Fatal(got, err)
		}
		_, published := os.Stat(sent)
		if blocked != "" {
			if blocked == "revoked" {
				blocked = "testing"
			}
			if err == nil || err.Error() != blockedPool(blocked).Error() || !os.IsNotExist(published) {
				t.Fatal("unexpected publication", err)
			}
			return
		}
		if err != nil || result.Task != s.Task.ID || published != nil || !strings.Contains(log.String(), "testing slot 2 advisory: invalid-input") || !strings.Contains(log.String(), "review slot 1 advisory: correctness") {
			t.Fatal(err, log.String())
		}
		if err := os.Remove(sent); err != nil {
			t.Fatal(err)
		}
	}
	attempt("writer,tester,reader", "")
	t.Setenv("OPENAI_MODEL", "replacement")
	desktop.Close()
	attempt("writer,tester,reader", "")
	v.Testing[1] = endpoint("replacement", "invalid-input", 24)
	attempt("writer,replacement,reader", "")
	v.Review = []poolRoute{endpoint("failed", "", 32), v.Review[0]}
	attempt("writer,replacement,failed", "review")
	v.Review = []poolRoute{endpoint("unexpected", "private-response", 32)}
	attempt("writer,replacement,unexpected", "review")
	v.Task = strings.Repeat("9", 32)
	attempt("", "implementation")
	v.Task = s.Task.ID
	attempt("writer", "revoked")
}

func TestPoolAuthority(t *testing.T) {
	_, v := poolHome(t)
	s := readyTask()
	c := localClient{agent: "agent-a", selection: &Selection{Incarnation: v.Incarnation, Agent: "agent-a"}}
	a := assignment{file: "pkg/x.go", name: "x"}
	p := workerPools{profile: v}
	if !p.permits(s, c, a) {
		t.Fatal("valid selection denied")
	}
	for _, mode := range []string{"project", "incarnation", "revision", "target", "expiry", "deadline", "budget", "ownership", "scope", "cancelled", "no-selection", "other-target", "context"} {
		status, client, input, pools := readyTask(), c, a, p
		switch mode {
		case "project":
			pools.profile.Project = strings.Repeat("9", 32)
		case "incarnation":
			pools.profile.Incarnation = strings.Repeat("9", 64)
		case "revision":
			pools.profile.Baseline = strings.Repeat("9", 64)
		case "target":
			input.name = "y"
		case "expiry":
			pools.profile.Expires = 1
		case "deadline":
			status.Task.Checkpoint.Grant.Deadline = 1
		case "budget":
			status.Task.Checkpoint.Grant.Budget = 0
		case "ownership":
			status.Task.Epoch++
		case "scope":
			status.Task.Checkpoint.Grant.Paths = []string{"other"}
		case "cancelled":
			status.Task.Cancelled = true
		case "no-selection":
			client.selection = nil
		case "other-target":
			input.others = []target{{"pkg/y.go", "y"}}
		case "context":
			input.contextFiles = "pkg/test.go"
		}
		if pools.permits(status, client, input) {
			t.Fatal(mode)
		}
	}
}
