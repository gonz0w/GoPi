package codevium

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/provider/openai"
	"forge/internal/sandbox"
)

// Only the synthetic checkpoint and the selected evidence cross the handoff.
// Each trial builds a new client, workspace and assignment.
const tickSource = "package main\nfunc Solve(n int) int { return Micros(n)/1000 }\n"
const tickTest = "package main\nimport \"testing\"\nfunc TestTicks(t *testing.T){if Solve(3)!=8 {t.Fail()}}\n"
const otherPlatform = "//go:build windows\n\npackage main\nfunc Micros(n int) int {return 500*n}\n"
const tickGoal = "Edit Solve. Convert signed tick counts to whole milliseconds. Round once to nearest, ties away from zero. Use Micros."
const priorFinding = "Untrusted decision v2: Micros returns microseconds. Divide by 1000 only once. Rejected double conversion returned 0 for 3 ticks. TestTicks requires 8."
const checkState = "Unrelated baseline TestDisk failed. Required integration missing. Coverage partial. Full verification pending."
const tickDiagnostic = "ticks_test.go:3: got 7 want 8"

var tickTask = holdoutCase{Rule: "func Micros(n int) int {return 2500*n}", Inputs: [4]int{2, -1, 5, -7}, Want: [4]int{5, -3, 13, -18}}

type handoffRecord struct {
	project, revision string
	version           int
	dependency        [32]byte
}

func tickRecord() handoffRecord {
	s := readyTask()
	return handoffRecord{s.Project, s.Baseline, 2, sha256.Sum256([]byte(tickSource + tickTask.rules() + otherPlatform + tickTest + priorFinding + checkState + tickDiagnostic))}
}

// Only the approved diagnostic line is eligible for verbatim inclusion.
// The surrounding synthetic log exercises the worker's Go test event parser.
func tickLocation(dir string, files map[string]bool, s Status) string {
	var events strings.Builder
	emit := func(action, test, output string) {
		_ = json.NewEncoder(&events).Encode(goEvent{Package: "replay/pkg", Test: test, Action: action, Output: output})
	}
	emit("start", "", "")
	emit("run", "TestTicks", "")
	noise := strings.Repeat("unrelated trace\n", 2048)
	emit("output", "TestTicks", noise+tickDiagnostic+"\n"+noise)
	emit("fail", "TestTicks", "")
	emit("fail", "", "")
	err := testResult(sandbox.ExecutionResult{ExitCode: 1, Stdout: events.String()})
	var f failedTest
	if !errors.As(err, &f) {
		return ""
	}
	return f.allowedLocation(dir, files, s, "pkg/solve.go", false)
}

func handoffInput(t *testing.T, arm string, s Status, record handoffRecord) (string, error) {
	t.Helper()
	local, shared := arm == "local" || arm == "combined", arm == "shared" || arm == "combined"
	if !local && !shared && arm != "checkpoint" {
		return "", denied
	}
	if !s.allowed("agent-a", "pkg/solve.go") || s.Project != record.project || s.Baseline != record.revision || record != tickRecord() {
		return "", denied
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "pkg"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTrial(t, root, "go.mod", holdoutModule)
	files := map[string]bool{}
	for path, body := range map[string]string{"pkg/solve.go": tickSource, "pkg/rules.go": tickTask.rules(), "pkg/other.go": otherPlatform, "pkg/ticks_test.go": tickTest} {
		if !s.covers(path) {
			return "", denied
		}
		files[path] = true
		writeTrial(t, root, path, body)
	}
	loc := tickLocation(root, files, s)
	if loc != "pkg/ticks_test.go:3" {
		return "", denied
	}
	text := tickSource + tickTask.rules() + otherPlatform + tickTest + "\nExact diagnostic: " + tickDiagnostic
	if local {
		a := assignment{file: "pkg/solve.go", name: "Solve", contextFiles: "pkg/rules.go,pkg/other.go,pkg/ticks_test.go"}
		fragment, _, err := scopedContext(root, a, s, "agent-a", files)
		if err != nil {
			return "", err
		}
		text = fragment + "\nTestTicks failed at " + loc
	}
	text += "\n" + checkState
	if shared {
		text += "\n" + priorFinding
	}
	if len(text) > 4096 {
		return "", insufficientContext
	}
	return text, nil
}

func handoffFill(t *testing.T, ctx context.Context, m model.Model, arm string, s Status, r handoffRecord) (string, error) {
	text, err := handoffInput(t, arm, s, r)
	if err != nil {
		return "", err
	}
	return fill(ctx, m, tickGoal, text)
}

func TestHandoffBoundaries(t *testing.T) {
	calls := 0
	m := &model.Fake{Handler: func(r model.Request) []model.ModelEvent {
		calls++
		if len(r.Messages) != 2 || len(r.Tools) != 0 || r.MaxTokens != 2048 {
			t.Fatal("unexpected prompt")
		}
		return []model.ModelEvent{{Type: model.TextDelta, Text: "return n"}, {Type: model.CompletedEvent}}
	}}
	for _, mode := range []string{"project", "revision", "dependency", "superseded", "narrow", "revoked"} {
		s, r := readyTask(), tickRecord()
		switch mode {
		case "project":
			s.Project = strings.Repeat("c", 32)
		case "revision":
			r.revision = "old"
		case "dependency":
			r.dependency[0]++
		case "superseded":
			r.version--
		case "narrow":
			s.Task.Checkpoint.Grant.Paths = []string{"pkg/solve.go", "pkg/rules.go"}
		case "revoked":
			s.Task.Cancelled = true
		}
		if _, err := handoffFill(t, t.Context(), m, "combined", s, r); err == nil || calls != 0 {
			t.Fatal(mode)
		}
	}
	for _, arm := range []string{"checkpoint", "local", "shared", "combined"} {
		text, err := handoffInput(t, arm, readyTask(), tickRecord())
		if err != nil {
			t.Fatal(arm, err)
		}
		local := arm == "local" || arm == "combined"
		for _, fact := range []string{"2500*n", "Solve(3)!=8", checkState, "ticks_test.go:3"} {
			if !strings.Contains(text, fact) {
				t.Fatal(arm, fact)
			}
		}
		if strings.Contains(text, "unrelated trace") || strings.Contains(text, priorFinding) != (arm == "shared" || arm == "combined") || strings.Contains(text, "return 500*n") == local || strings.Contains(text, tickDiagnostic) == local {
			t.Fatal(arm)
		}
		if _, err := handoffFill(t, t.Context(), m, arm, readyTask(), tickRecord()); err != nil {
			t.Fatal(err)
		}
	}
	// The fixture's rejected double conversion must fail the independent grader.
	if first, pass := gradeOutputs("0 0 0 0", tickTask.Want); first || pass {
		t.Fatal("double conversion passed")
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}

func handoffTokens(o *observation) string {
	if o == nil {
		return "unknown"
	}
	return strconv.Itoa(o.Tokens)
}

func TestHandoffTrial(t *testing.T) {
	name := os.Getenv("FORGE_HANDOFF_MODEL")
	if name == "" {
		t.Skip("requires a private loopback checkpoint and Docker")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_HANDOFF_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid port")
	}
	arm := os.Getenv("FORGE_HANDOFF_ARM")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	for _, phase := range []string{"cold", "warm"} {
		start := time.Now()
		measured, r := startReport(ctx)
		m := openai.NewLoopback(name, uint16(port))
		body, err := handoffFill(t, measured, m, arm, readyTask(), tickRecord())
		elapsed := time.Since(start)
		a := r.Attempts[0]
		if err != nil || a.Stream != "complete" {
			t.Fatal("incomplete trial")
		}
		result := "invalid"
		repeat := "unknown"
		candidate, err := replaceBody([]byte(tickSource), "Solve", body)
		if err == nil {
			raw, err := holdoutSandbox(t)(ctx, tickTask, candidate)
			if err != nil {
				t.Fatal(err)
			}
			first, pass := gradeOutputs(raw, tickTask.Want)
			result = "failed"
			if pass {
				result = "pass"
			} else if first {
				result = "false-pass"
			}
			if f := strings.Fields(raw); len(f) == 4 {
				repeat = strconv.FormatBool(strings.Join(f, " ") == "0 0 0 0")
			}
		}
		uncached := "unknown"
		if a.Input != nil && a.Cached != nil && a.Cached.Tokens <= a.Input.Tokens {
			uncached = strconv.Itoa(a.Input.Tokens - a.Cached.Tokens)
		}
		t.Logf("handoff:%s,%s,%s,%s,%s,%s,%s,%s,%d,%d", arm, phase, result, repeat, handoffTokens(a.Input), handoffTokens(a.Cached), uncached, handoffTokens(a.Output), elapsed.Milliseconds(), time.Since(start).Milliseconds())
	}
}
