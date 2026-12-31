package codevium

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/sandbox"
)

// Captured from the pinned image with timestamps and elapsed times removed.
func fixture(t *testing.T, packages ...string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/go-test.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for line := range strings.SplitSeq(string(raw), "\n") {
		for _, pkg := range packages {
			if strings.Contains(line, "example.com/fixture/"+pkg) {
				b.WriteString(line + "\n")
				break
			}
		}
	}
	return b.String()
}

// Go emits one compiler record and one package failure per dependent.
func sharedBuild(t *testing.T) string {
	build := fixture(t, "broken")
	_, events, ok := strings.Cut(build, `{"Action":"start"`)
	if !ok {
		t.Fatal("missing package events")
	}
	return build + strings.ReplaceAll(`{"Action":"start"`+events, `"Package":"example.com/fixture/broken"`, `"Package":"example.com/fixture/app"`)
}

func TestGoEvents(t *testing.T) {
	build := fixture(t, "broken")
	test := fixture(t, "wrong")
	pass := fixture(t, "ok")
	for _, tc := range []struct{ input, location string }{
		{build, "broken/x.go:2"}, {test, "x_test.go:4"}, {pass + build, "broken/x.go:2"},
		{sharedBuild(t), "broken/x.go:2"},
		{strings.ReplaceAll(sharedBuild(t), "fixture/app", "fixture/broken"), ""},
		{sharedBuild(t) + test, ""},
		{sharedBuild(t) + strings.ReplaceAll(build, "fixture/broken", "fixture/other"), ""},
		{fixture(t, "wrong", "ok"), "x_test.go:4"},
		{fixture(t, "ok", "broken", "wrong"), ""},
		{strings.Replace(build, "build-fail", "build-output", 1), ""},
		{strings.Replace(build, `"FailedBuild":"`, `"FailedBuild":"other`, 1), ""},
		{strings.Replace(build, "broken/x.go", "../x.go", 1), ""},
		{strings.Replace(test, "x_test.go:4", "x_test.go:4: x.go:5", 1), ""},
		{strings.Replace(test, "x_test.go:4", "/private/x.go:4", 1), ""},
		{strings.Replace(test, "x_test.go:4", "x.go:4: error\\nx.go:5", 1), ""},
		{test + "{", ""}, {pass, ""}, {build[:strings.LastIndex(strings.TrimSpace(build), "\n")], ""},
	} {
		err := testResult(sandbox.ExecutionResult{ExitCode: 1, Stdout: tc.input})
		var f failedTest
		if err == nil || errors.As(err, &f) != (tc.location != "") || f.location != tc.location || strings.Contains(err.Error(), "private") {
			t.Fatalf("expected %q got %#v", tc.location, err)
		}
	}
	if err := testResult(sandbox.ExecutionResult{Stdout: pass}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{pass + test, pass + "{", pass + build, pass[:strings.LastIndex(strings.TrimSpace(pass), "\n")]} {
		if testResult(sandbox.ExecutionResult{Stdout: s}) == nil {
			t.Fatal("inconsistent pass")
		}
	}
}

// Go 1.26.12, go test -json -count=1 ./... with two undefined names
// on separate lines or the same line, a //line directive and a bare t.Fail.
func TestFailureLocations(t *testing.T) {
	raw, err := os.ReadFile("testdata/go-locations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pkg, location string
		reason        incompleteCheck
	}{
		{"compiler", "compiler/x.go:2", ""},
		{"repeated", "repeated/x.go:2", ""},
		{"missing", "", "test_location_missing"},
		{"malformed", "", "build_location_malformed"},
		{"conflict", "", "build_location_conflict"},
	} {
		t.Run(tc.pkg, func(t *testing.T) {
			var stream strings.Builder
			for line := range strings.SplitSeq(string(raw), "\n") {
				if strings.Contains(line, "example.org/fixture/"+tc.pkg) {
					stream.WriteString(line + "\n")
				}
			}
			res := sandbox.ExecutionResult{ExitCode: 1, Stdout: stream.String()}
			err := testResult(res)
			var f failedTest
			var checks goChecks
			checks.observe(res, err)
			if tc.location != "" {
				if !errors.As(err, &f) || f.location != tc.location || checks.Required != "failed" {
					t.Fatal("missing verified line", err)
				}
			} else if err != tc.reason || checks.Reason != tc.reason || checks.Required != "incomplete" || errors.As(err, &f) {
				t.Fatalf("want %s, got %v", tc.reason, err)
			}
		})
	}
}

func TestIncompleteReasons(t *testing.T) {
	pass := fixture(t, "ok")
	build := sharedBuild(t)
	for _, tc := range []struct {
		reason incompleteCheck
		result sandbox.ExecutionResult
	}{
		{"truncated", sandbox.ExecutionResult{Stdout: pass, StderrTruncated: true}},
		{"truncated", sandbox.ExecutionResult{Stdout: build, StdoutTruncated: true, ExitCode: 1}},
		{"invalid_json", sandbox.ExecutionResult{Stdout: pass + "private"}},
		{"invalid_sequence", sandbox.ExecutionResult{Stdout: pass + pass}},
		{"ambiguous_failure", sandbox.ExecutionResult{Stdout: build + fixture(t, "wrong"), ExitCode: 1}},
		{"build_location_malformed", sandbox.ExecutionResult{Stdout: strings.Replace(build, "broken/x.go", "/private/x.go", 1), ExitCode: 1}},
		{"build_location_missing", sandbox.ExecutionResult{Stdout: strings.Replace(build, "broken/x.go", "private", 1), ExitCode: 1}},
		{"test_location_conflict", sandbox.ExecutionResult{Stdout: strings.Replace(fixture(t, "wrong"), "x_test.go:4:", "x_test.go:4: private\\nx_test.go:5:", 1), ExitCode: 1}},
		{"test_location_malformed", sandbox.ExecutionResult{Stdout: strings.Replace(fixture(t, "wrong"), "x_test.go:4:", "x_test.go:4: private\\n../x.go:2: private\\nx_test.go:4:", 1), ExitCode: 1}},
		{"unfinished", sandbox.ExecutionResult{Stdout: pass + `{"Action":"start","Package":"private"}`}},
		{"no_pass", sandbox.ExecutionResult{Stdout: "{\"Action\":\"start\",\"Package\":\"private\"}\n{\"Action\":\"skip\",\"Package\":\"private\"}"}},
		{"exit_mismatch", sandbox.ExecutionResult{Stdout: build}},
	} {
		err := testResult(tc.result)
		var checks goChecks
		checks.observe(tc.result, err)
		if err != tc.reason || checks.Required != "incomplete" || checks.Reason != tc.reason {
			t.Fatalf("want %s, got %v and %+v", tc.reason, err, checks)
		}
		raw, _ := json.Marshal(checks)
		if strings.Contains(string(raw)+err.Error(), "private") || !strings.Contains(string(raw), `"incomplete_reason":"`+string(tc.reason)+`"`) {
			t.Fatal("unsafe or absent reason")
		}
	}
}

func TestLocationScope(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "wrong"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"go.mod": "module example.com/fixture\n", "wrong/x_test.go": "line1\nline2\nline3\nline4\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]bool{"wrong/x_test.go": true}
	err := testResult(sandbox.ExecutionResult{ExitCode: 1, Stdout: fixture(t, "wrong")})
	var f failedTest
	if !errors.As(err, &f) {
		t.Fatal(err)
	}
	s := readyTask()
	loc := func(strict bool) string { return f.allowedLocation(dir, files, s, "wrong/x.go", strict) }
	if loc(false) != "" {
		t.Fatal("beyond grant")
	}
	s.Task.Checkpoint.Grant.Paths = []string{"wrong"}
	if loc(false) != "wrong/x_test.go:4" || loc(true) != "" {
		t.Fatal("invalid package location")
	}
	f.location = "x_test.go:5"
	if loc(false) != "" {
		t.Fatal("line beyond file")
	}
}

func TestCompilerRepair(t *testing.T) {
	for _, mode := range []string{"pass", "cancel", "exhaust", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			state, base := t.TempDir(), t.TempDir()
			if err := os.Mkdir(filepath.Join(base, "broken"), 0755); err != nil {
				t.Fatal(err)
			}
			put := func(name string, data any) {
				b, _ := json.Marshal(data)
				if err := os.WriteFile(filepath.Join(state, name), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for file, text := range map[string]string{"go.mod": "module example.com/fixture\n\ngo 1.26\n", "broken/x.go": "package p\nfunc Double(n int) int {return n}\n", "broken/x_test.go": "package p\nimport \"testing\"\nfunc TestDouble(t *testing.T){if Double(2)!=4{t.Fail()}}\n"} {
				if err := os.WriteFile(filepath.Join(base, file), []byte(text), 0644); err != nil {
					t.Fatal(err)
				}
			}
			tree, err := snapshot(base, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			s := readyTask()
			s.Task.Checkpoint.Grant.Paths = []string{"broken/x.go"}
			put("status", s)
			put("work.json", map[string]string{"tree": tree, "baseline": s.Baseline})
			bin, _ := os.Executable()
			m := &fixedModel{first: "return missing"}
			checks := 0
			w := worker{client: localClient{binary: bin, state: state, work: filepath.Join(state, "work.json"), agent: "agent-a"}, model: m, check: func(ctx context.Context, dir string) error {
				checks++
				marker := filepath.Join(dir, "injected")
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatal("reused test copy")
				}
				if err := os.WriteFile(marker, nil, 0644); err != nil {
					t.Fatal(err)
				}
				if mode == "cancel" {
					cancel()
				}
				if mode == "revoked" {
					s.Task.Cancelled = true
					put("status", s)
				}
				if mode == "pass" && os.Getenv("FORGE_TEST_CODEVIUM_DOCKER") == "1" {
					return checkGo(ctx, dir)
				}
				if mode == "pass" && checks == 2 {
					return testResult(sandbox.ExecutionResult{Stdout: fixture(t, "ok")})
				}
				return testResult(sandbox.ExecutionResult{Stdout: sharedBuild(t), ExitCode: 1})
			}}
			ctx, metrics := startReport(ctx)
			_, err = w.propose(ctx, assignment{baseline: base, file: "broken/x.go", name: "Double", intent: "double"})
			metrics.finish(ctx, err)
			if mode == "pass" {
				if len(metrics.Attempts) != 2 || metrics.Attempts[0].Kind != "initial" || metrics.Attempts[1].Kind != "repair" {
					t.Fatal("incorrect attempts")
				}
				for _, a := range metrics.Attempts {
					if a.Stream != "complete" || a.SandboxUS == nil || a.ClientUS <= 0 || a.TotalUS < a.ClientUS+*a.SandboxUS {
						t.Fatal("missing stage timing")
					}
				}
			}
			_, claimed := os.Stat(filepath.Join(state, "claimed"))
			_, sent := os.Stat(filepath.Join(state, "sent"))
			if err == nil || (claimed == nil) != (mode == "pass") || (sent == nil) != (mode == "pass") {
				t.Fatalf("publication boundary %v", err)
			}
			want := 2
			if mode == "cancel" || mode == "revoked" {
				want = 1
			}
			if len(m.requests) != want || checks != want {
				t.Fatalf("fills %d checks %d", len(m.requests), checks)
			}
			if want == 2 {
				a, b := m.requests[0].Messages, m.requests[1].Messages
				if len(b) != 4 || a[0].Content != b[0].Content || a[1].Content != b[1].Content || !strings.Contains(b[3].Content, "broken/x.go:") || strings.Contains(b[3].Content, "undefined") {
					t.Fatal("unsafe repair prefix or location")
				}
			}
		})
	}
}
