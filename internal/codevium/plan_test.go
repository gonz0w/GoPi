package codevium

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/sandbox"
)

func TestAmbiguousSummary(t *testing.T) {
	// The parser stops on the second named failure. Later packages still
	// matter for diagnostics, including two references to the same build.
	wrong := fixture(t, "wrong")
	wrong = strings.Replace(wrong, `"Action":"pass"`, `"Action":"fail"`, 1)
	wrong = strings.ReplaceAll(wrong, "TestDouble", "TestPass/private")
	other := strings.ReplaceAll(fixture(t, "broken"), "fixture/broken", "fixture/other")
	res := sandbox.ExecutionResult{ExitCode: 1, Stdout: wrong + sharedBuild(t) + other}
	err := testResult(res)
	var p goChecks
	p.observe(res, err)
	if err != incompleteCheck("ambiguous_failure") || p.Required != "incomplete" || p.Reason != err {
		t.Fatal("ambiguous evidence changed gate", err)
	}
	raw, _ := json.Marshal(p)
	var report struct {
		Summary map[string]any `json:"failure_summary"`
	}
	if json.Unmarshal(raw, &report) != nil || report.Summary == nil {
		t.Fatal("no summary after ambiguity")
	}
	for key, want := range map[string]float64{
		"tests": 2, "subtests": 1, "multi_test_packages": 1, "packages": 4,
		"builds": 2, "build_references": 3, "shared_references": 1,
	} {
		if report.Summary[key] != want {
			t.Fatalf("%s got %v, want %v", key, report.Summary[key], want)
		}
	}
	if report.Summary["partial"] != false || report.Summary["test_tree_omitted"] != "sequence" || len(report.Summary) != 9 || strings.ContainsAny(string(raw), "/.") || strings.Contains(string(raw), "private") {
		t.Fatal("unexpected data in report")
	}
}

func TestFailureSummaryLimits(t *testing.T) {
	var input strings.Builder
	for i := range failureLimit + 2 {
		fmt.Fprintf(&input, `{"Action":"start","Package":"private%d"}
{"Action":"run","Package":"private%d","Test":"private"}
{"Action":"fail","Package":"private%d","Test":"private"}
{"Action":"fail","Package":"private%d"}
`, i, i, i, i)
	}
	res := sandbox.ExecutionResult{ExitCode: 1, Stdout: input.String()}
	s := summarizeFailures(res, "")
	raw, _ := json.Marshal(s)
	if !s.Partial || s.TreeOmitted != "partial" || s.Tests != failureLimit || s.Packages != failureLimit || len(raw) > 215 || strings.Contains(string(raw), "private") {
		t.Fatal("unbounded failure summary")
	}
	wrong := fixture(t, "wrong")
	for _, result := range []sandbox.ExecutionResult{
		{Stdout: wrong, StdoutTruncated: true},
		{Stdout: wrong, StderrTruncated: true},
		{Stdout: "private\n" + wrong},
		{Stdout: wrong + `{"Action":"start","Package":"private"}`},
	} {
		s := summarizeFailures(result, "ambiguous_failure")
		if !s.Partial || s.Tests != 1 || s.Packages != 1 {
			t.Fatal("partial stream reported as complete or lost later events")
		}
	}
	var p goChecks
	res.Stdout = sharedBuild(t)
	p.observe(res, testResult(res))
	if p.Required != "failed" || p.Summary == nil || p.Summary.Shared != 1 || p.Summary.Partial {
		t.Fatal("shared build lost")
	}
	p.observe(sandbox.ExecutionResult{}, nil)
	if p.Summary != nil {
		t.Fatal("stale summary")
	}
}

func TestGoPlan(t *testing.T) {
	dir := t.TempDir()
	files := map[string]bool{"go.mod": true, "ok/value.go": true}
	if err := os.Mkdir(filepath.Join(dir, "ok"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(p, data string) {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/fixture\n")
	a := assignment{file: "ok/value.go", name: "value"}
	pass := fixture(t, "ok")
	ctx, r := startReport(t.Context())
	s := readyTask()
	if planGo(ctx, dir, a, files, s).Selection != "uncertain" {
		t.Fatal("unapproved module")
	}
	s.Task.Checkpoint.Grant.Paths = []string{"."}
	for _, tc := range []struct {
		name           string
		res            sandbox.ExecutionResult
		err            error
		gate, advisory string
	}{
		{"clean", sandbox.ExecutionResult{Stdout: pass}, nil, "passed", "passed"},
		{"dependent", sandbox.ExecutionResult{Stdout: pass + fixture(t, "wrong"), ExitCode: 1}, nil, "failed", "passed"},
		{"local", sandbox.ExecutionResult{Stdout: strings.ReplaceAll(fixture(t, "wrong"), "/wrong", "/ok"), ExitCode: 1}, nil, "failed", "failed"},
		{"absent", sandbox.ExecutionResult{ExitCode: 127}, nil, "unavailable", "skipped"},
		{"denied", sandbox.ExecutionResult{}, errors.New("private command"), "unavailable", "skipped"},
		{"timeout", sandbox.ExecutionResult{}, context.DeadlineExceeded, "incomplete", "skipped"},
		{"missing", sandbox.ExecutionResult{}, nil, "incomplete", "incomplete"},
		{"cached", sandbox.ExecutionResult{Stdout: strings.Replace(pass, "0.001s", "(cached)", 1)}, nil, "cached", "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(a.file, "package ok\nfunc value(){/*"+tc.name+"*/}")
			p := planGo(ctx, dir, a, files, s)
			if err := p.validate(dir, a); err != nil || p.Selection != "affected_package" {
				t.Fatal(err, p)
			}
			calls := 0
			err := runGo(ctx, func(_ context.Context, spec sandbox.ExecutionSpec) (sandbox.ExecutionResult, error) {
				calls++
				if strings.Join(spec.Command, " ") != "go test -json -count=1 -timeout=45s ./..." || spec.Network || spec.Env["GOPROXY"] != "off" || spec.Env["GOTOOLCHAIN"] != "local" {
					t.Fatal("gate changed")
				}
				return tc.res, tc.err
			})
			if calls != 1 || (err == nil) != (tc.gate == "passed") || p.Required != tc.gate || p.Package != tc.advisory || p.Analyzer != "skipped" {
				t.Fatal(err, p)
			}
			raw, _ := json.Marshal(r)
			if tc.name == "timeout" && p.Reason != "interrupted" || tc.gate != "incomplete" && strings.Contains(string(raw), "incomplete_reason") {
				t.Fatal("unexpected incomplete reason")
			}
			if strings.Contains(string(raw), "example.com") || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "value.go") {
				t.Fatal("report leak")
			}
		})
	}
	write(a.file, "package ok\nfunc value(")
	if planGo(ctx, dir, a, files, s).validate(dir, a) == nil {
		t.Fatal("accepted syntax")
	}
	files["ok/go.mod"] = true
	if planGo(ctx, dir, a, files, s).Selection != "uncertain" {
		t.Fatal("nested module")
	}
	delete(files, "ok/go.mod")
	files["go.work"] = true
	if planGo(ctx, dir, a, files, s).Selection != "uncertain" {
		t.Fatal("workspace")
	}
	a.name = "Shared"
	if planGo(ctx, dir, a, files, s).Selection != "shared_surface" {
		t.Fatal("shared surface")
	}
	a.others = []target{{"ok/other.go", "other"}}
	if planGo(ctx, dir, a, files, s).Selection != "multiple_targets" {
		t.Fatal("multiple targets")
	}
}
