package codevium

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The test executable doubles as the workstation client. Record attempts
// before validation, so a rejected duplicate is visible to the parent.
func poolRecord(path, action string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, action)
	return errors.Join(err, f.Close())
}

func recordPoolClient(arg func(string) string) error {
	op := os.Args[2]
	if err := poolRecord("sequence", op); err != nil {
		return err
	}
	switch op {
	case "checkout":
		out := arg("--out")
		if arg("--import-commit") != strings.Repeat("f", 40) {
			return badSource
		}
		if err := os.Mkdir(out, 0700); err != nil {
			return err
		}
		tree, err := snapshot("fixture", out)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]string{
			"revision_id": arg("--revision"), "current_incarnation": arg("--incarnation"),
			"tree_id": tree, "output_directory": out,
		})
	case "propose":
		// The standard repair double checks the checkpoint receipt and reads.
		got, err := snapshot(arg("--source"), "")
		want, readErr := os.ReadFile("expected")
		if err != nil || readErr != nil || got != string(want) {
			return badSource
		}
	}
	return nil
}

func poolCLIEndpoint(t *testing.T, dir, log, role, reply string) poolRoute {
	t.Helper()
	token := "private-" + role
	if err := os.WriteFile(filepath.Join(dir, role+".token"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := poolRecord(log, role); err != nil {
			t.Error("missing route record")
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8193))
		var req struct {
			Model    string
			Messages []struct{ Content string }
		}
		if err != nil || len(raw) > 8192 || json.Unmarshal(raw, &req) != nil || req.Model != role || len(req.Messages) != 2 ||
			r.Header.Get("Authorization") != "Bearer "+token || bytes.Contains(raw, []byte("private-")) || bytes.Contains(raw, []byte("TestDouble")) {
			t.Error("unexpected role request")
			http.Error(w, "rejected", 400)
			return
		}
		if reply == "" {
			http.Error(w, "private-service-error", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: [DONE]\n\n", reply)
	}))
	t.Cleanup(srv.Close)
	return poolRoute{Model: role, Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port), MaxTokens: 64, Credential: role}
}

// Only the host launches the pinned CLI. Inside the offline checker the
// opt-in is absent and the candidate cannot start more containers.
func TestOfflinePoolCLI(t *testing.T) {
	cli, ok := os.LookupEnv("FORGE_TEST_POOL_CLI")
	if !ok {
		t.Skip("requires the image-pinned CLI and Docker")
	}
	if !filepath.IsAbs(cli) || offlineImageID == "" {
		t.Fatal("missing CLI or image pin")
	}
	const before = "task-status checkout task-status task-status task-status implementation"
	const advice = " task-status testing task-status review"
	const checked = "implementation slot 1: local check passed\ntesting slot 1 advisory: boundary\n"
	for _, tc := range []struct {
		name, body, review, sequence, diagnostics string
		exit                                      int
	}{
		{"correct", "return n * 2", "correctness", before + advice + " task-status claim checkpoint propose", checked + "review slot 1 advisory: correctness\n", 0},
		{"wrong", "return n + 2", "correctness", before, "isolated Go check failed\n", 1},
		{"unavailable", "return n * 2", "", before + advice, checked + "worker pool blocked: review\n", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, v := poolHome(t)
			state, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			path := func(name string) string { return filepath.Join(state, name) }
			for _, d := range []string{"out", "tmp", "fixture"} {
				if err := os.Mkdir(path(d), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(path("fixture/pkg"), 0755); err != nil {
				t.Fatal(err)
			}
			write := func(name, text string, mode os.FileMode) {
				if err := os.WriteFile(path(name), []byte(text), mode); err != nil {
					t.Fatal(err)
				}
			}
			write("fixture/go.mod", "module example.org/pool\n\ngo 1.26.12\n", 0644)
			write("fixture/pkg/data.go", "package p\n// private-dependency\n", 0644)
			write("fixture/pkg/x_test.go", `package p
import "testing"
func TestDouble(t *testing.T) {
 if x(7) != 14 { t.Fatal("private-test-output") }
}
`, 0644)
			write("fixture/pkg/x.go", "package p\nfunc x(n int) int {\n\treturn n * 2\n}\n", 0644)
			expected, err := snapshot(path("fixture"), "")
			if err != nil {
				t.Fatal(err)
			}
			write("expected", expected, 0600)
			write("fixture/pkg/x.go", "package p\nfunc x(n int) int { return n }\n", 0644)
			tree, err := snapshot(path("fixture"), "")
			if err != nil {
				t.Fatal(err)
			}
			s := readyTask()
			s.Task.Checkpoint.Role = "repair"
			s.Task.Checkpoint.Grant.Actions = append(s.Task.Checkpoint.Grant.Actions, "inspect", "checkpoint")
			s.Task.Checkpoint.Grant.Deadline = v.Expires
			status, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			write("status", string(status), 0600)
			work, err := json.Marshal(workRecord{Schema: "codevium.local-work/v1", Project: s.Project, Objective: s.Task.Objective, Baseline: s.Baseline, Tree: tree})
			if err != nil {
				t.Fatal(err)
			}
			write("work", string(work), 0600)
			write("profile", "private-profile", 0600)
			v.Implementation = []poolRoute{poolCLIEndpoint(t, dir, path("sequence"), "implementation", tc.body)}
			v.Testing = []poolRoute{poolCLIEndpoint(t, dir, path("sequence"), "testing", "boundary")}
			v.Review = []poolRoute{poolCLIEndpoint(t, dir, path("sequence"), "review", tc.review)}
			savePools(t, dir, v)
			client, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), cli, "codevium", "submit", "--worker-pools", "--client", client,
				"--config", path("profile"), "--work", path("work"), "--project", s.Project, "--incarnation", v.Incarnation,
				"--agent", "agent-b", "--repair", s.Task.ID, "--import-commit", strings.Repeat("f", 40), "--parent", path("out"),
				"--targets", v.Target, "--reads", "pkg/data.go", "--intent", "Double the input")
			cmd.Dir = state
			cmd.Env = append(cmd.Environ(), "FORGE_TEST_POOL_CLIENT=1", "TMPDIR="+path("tmp"))
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err = cmd.Run()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit || (err == nil) != (tc.exit == 0) {
				t.Fatalf("unexpected CLI exit: %v", err)
			}
			seq, err := os.ReadFile(path("sequence"))
			if err != nil || strings.Join(strings.Fields(string(seq)), " ") != tc.sequence {
				t.Fatal("unexpected client or model order")
			}
			want := ""
			if tc.exit == 0 {
				want = fmt.Sprintf("{\"revision\":%q,\"task\":%q}\n", strings.Repeat("1", 64), s.Task.ID)
			}
			if stdout.String() != want || stderr.String() != tc.diagnostics {
				t.Fatal("unexpected proposal or diagnostic output")
			}
			for _, d := range []string{"out", "tmp"} {
				if entries, err := os.ReadDir(path(d)); err != nil || len(entries) != 0 {
					t.Fatal("worker scratch left behind")
				}
			}
			t.Log("verified sequence", tc.sequence)
		})
	}
}
