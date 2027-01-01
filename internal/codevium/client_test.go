package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/sandbox"
)

// TestMain also serves as a bounded, credential-free local client double.
func TestMain(m *testing.M) {
	if len(os.Args) < 3 || os.Args[1] != "local" {
		os.Exit(m.Run())
	}
	if os.Args[2] == "propose" && slices.Contains(os.Args, "--private-interrupt") {
		fmt.Fprintln(os.Stderr, "publication receipt 0123456789abcdef0123456789abcdef pending")
		if err := os.WriteFile("started", nil, 0o600); err != nil {
			os.Exit(2)
		}
		time.Sleep(15 * time.Second) // Bound the child if the parent exits early.
		os.Exit(2)
	}
	arg := func(flag string) string {
		i := slices.Index(os.Args, flag)
		if i < 0 || i+1 >= len(os.Args) {
			os.Exit(2)
		}
		return os.Args[i+1]
	}
	if os.Getenv("FORGE_TEST_POOL_CLIENT") == "1" {
		if err := recordPoolClient(arg); err != nil {
			os.Exit(2)
		}
		if os.Args[2] == "checkout" {
			os.Exit(0)
		}
	}
	if os.Args[2] == "verify-acceptance" {
		if arg("--source") == "" || arg("--expect-members") == "" || arg("--receipt") == "" || arg("--revision") == "" || arg("--work") == filepath.Join(arg("--state"), "work") {
			os.Exit(2)
		}
		data, err := os.ReadFile("verified")
		if err != nil {
			os.Exit(2)
		}
		os.Stdout.Write(data)
		os.Exit(0)
	}
	if os.Args[2] == "checkout" {
		fakeCheckout(arg)
		os.Exit(0)
	}
	if slices.Contains(os.Args, "--repair") {
		if arg("--repair") != readyTask().Task.ID || arg("--agent") != "agent-b" {
			os.Exit(2)
		}
		if os.Args[2] != "task-status" {
			fakeRepair(arg)
			os.Exit(0)
		}
	} else if arg("--agent") != "agent-a" {
		os.Exit(2)
	}
	// Record attempts before dispatch so even a rejected duplicate is visible.
	modeData, _ := os.ReadFile("mode")
	unknown := string(modeData) == "unknown publication"
	if unknown && os.Args[2] != "task-status" {
		op := os.Args[2]
		if op == "recover-proposal" {
			op += " " + arg("--receipt")
		}
		trace, err := os.OpenFile("sequence", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
		if err != nil {
			os.Exit(2)
		}
		if _, err := fmt.Fprintln(trace, op); err != nil || trace.Close() != nil {
			os.Exit(2)
		}
	}
	switch os.Args[2] {
	case "task-status":
		if arg("--as") != arg("--agent") {
			os.Exit(2)
		}
		raw, err := os.ReadFile("status")
		if err != nil {
			os.Exit(2)
		}
		os.Stdout.Write(raw)
	case "claim":
		f, err := os.OpenFile("claimed", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			os.Exit(2)
		}
		f.Close()
		mode, _ := os.ReadFile("mode")
		s := readyTask()
		receipt := strings.Repeat("e", 32)
		epoch, version := 1, 2
		lease := time.Now().Unix() + 30
		switch string(mode) {
		case "unknown claim":
			fmt.Fprintln(os.Stderr, "claim: command outcome unresolved; query the original receipt "+receipt)
			os.Exit(1)
		case "malformed claim":
			fmt.Fprintln(os.Stderr, "claim: command outcome unresolved; query the original receipt "+receipt+" private diagnostic")
			os.Exit(1)
		case "lost claim":
			fmt.Fprint(os.Stderr, "private diagnostic")
			os.Exit(1)
		case "wrong claim":
			s.Task.ID = strings.Repeat("c", 32)
		case "claim baseline":
			s.Baseline = strings.Repeat("c", 64)
		case "claim epoch":
			epoch++
		case "claim version":
			version++
		case "expired claim":
			lease = 1
		case "invalid claim":
			receipt = "bad"
		case "changed after claim":
			if os.WriteFile("work.json", []byte("{}"), 0600) != nil {
				os.Exit(2)
			}
		}
		json.NewEncoder(os.Stdout).Encode(map[string]any{"receipt": receipt, "task": s.Task.ID, "baseline": s.Baseline, "owner_epoch": epoch, "version": version, "lease_until_unix": lease})
	case "propose":
		if arg("--resume-claim") != strings.Repeat("e", 32) {
			os.Exit(2)
		}
		pin := arg("--work")
		info, err := os.Stat(pin)
		if err != nil || info.Mode().Perm() != 0600 || pin == filepath.Join(arg("--state"), "work.json") {
			os.Exit(3)
		}
		if _, err := os.Stat(filepath.Join(arg("--source"), "injected")); !os.IsNotExist(err) {
			os.Exit(3)
		}
		if os.WriteFile("sent", []byte("once"), 0600) != nil {
			os.Exit(2)
		}
		if mode, _ := os.ReadFile("mode"); string(mode) == "missing receipt" {
			os.Exit(1)
		}
		fmt.Fprint(os.Stderr, "private diagnostic publication receipt "+strings.Repeat("f", 32)+" requires recovery")
		os.Exit(1)
	case "recover-proposal":
		if unknown {
			fmt.Fprintln(os.Stderr, "unknown receipt")
			os.Exit(1)
		}
		json.NewEncoder(os.Stdout).Encode(proposal{Receipt: arg("--receipt"), Revision: strings.Repeat("a", 64), Task: strings.Repeat("b", 32)})
	default:
		os.Exit(2)
	}
}

type fixedModel struct {
	requests []model.Request
	first    string
}

func (fixedModel) ID() string { return "fixture" }
func (m *fixedModel) Stream(_ context.Context, r model.Request) (<-chan model.ModelEvent, error) {
	if len(r.Tools) != 0 || strings.Contains(r.Messages[1].Content, "UNRELATED") {
		return nil, errors.New("excess context")
	}
	m.requests = append(m.requests, r)
	ch := make(chan model.ModelEvent, 2)
	body := "return n * 2"
	if len(m.requests) == 1 && m.first != "" {
		body = m.first
	}
	ch <- model.ModelEvent{Type: model.TextDelta, Text: body}
	ch <- model.ModelEvent{Type: model.CompletedEvent}
	close(ch)
	return ch, nil
}

func TestFenceStreamLimit(t *testing.T) {
	const start, end = "```go\nreturn 2", "\n```"
	for _, size := range []int{32768, 32769} {
		m := measuredModel{[]model.ModelEvent{
			{Type: model.TextDelta, Text: start + strings.Repeat(" ", size-len(start)-len(end))},
			{Type: model.TextDelta, Text: end},
			{Type: model.CompletedEvent},
		}}
		body, err := fill(t.Context(), m, "double", "func F() int {return 1}")
		if size > 32768 {
			if err != (rejectedBody{"too_large"}) || body != "" {
				t.Fatal("closing fence exceeded the stream limit")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := replaceBody([]byte("package p\nfunc F() int {return 1}"), "F", body); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPublicationBoundary(t *testing.T) {
	for _, mode := range []string{"invalid body", "unchanged body", "markdown", "wrapper", "extra", "empty", "oversize", "block", "comments", "unknown claim", "malformed claim", "claim epoch", "claim baseline", "claim version", "lost claim", "wrong claim", "expired claim", "invalid claim", "changed after claim", "missing receipt", "public work", "link work", "large work", "changed work", "alias", "advice", "outside read", "repair limit", "stale", "check failure", "lost reply", "unknown publication", "wrong baseline", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			state, base := t.TempDir(), t.TempDir()
			write := func(path string, raw []byte, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, raw, mode); err != nil {
					t.Fatal(err)
				}
			}
			original := []byte("package p\nfunc Double(n int) int { return n }\n// UNRELATED\n")
			write(filepath.Join(base, "x.go"), original, 0644)
			tree, err := snapshot(base, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if mode == "symlink" {
				if err := os.Symlink(state, filepath.Join(base, "link")); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "wrong baseline" {
				tree = strings.Repeat("0", 64)
			}
			s := readyTask()
			s.Task.Checkpoint.Grant.Paths = []string{"x.go"}
			putStatus := func() { raw, _ := json.Marshal(s); write(filepath.Join(state, "status"), raw, 0600) }
			putStatus()
			work := filepath.Join(state, "work.json")
			raw, _ := json.Marshal(map[string]string{"baseline": s.Baseline, "tree": tree})
			write(work, raw, 0600)
			write(filepath.Join(state, "mode"), []byte(mode), 0600)
			switch mode {
			case "public work":
				if err := os.Chmod(work, 0644); err != nil {
					t.Fatal(err)
				}
			case "link work":
				link := filepath.Join(state, "link")
				if err := os.Symlink(work, link); err != nil {
					t.Fatal(err)
				}
				work = link
			case "large work":
				write(work, append(raw, bytes.Repeat([]byte(" "), 65536)...), 0600)
			}
			bin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			c := localClient{binary: bin, state: state, work: work, agent: "agent-a"}
			checked := false
			mdl := &fixedModel{}
			if mode == "check failure" || mode == "lost reply" {
				mdl.first = "```go\nreturn n * 2\n```"
			}
			w := worker{client: c, model: mdl, check: func(_ context.Context, dir string) error {
				checked = true
				data, err := os.ReadFile(filepath.Join(dir, "x.go"))
				if err != nil || !bytes.Contains(data, []byte("n * 2")) || bytes.Contains(data, []byte("```")) {
					t.Fatal("wrong test input")
				}
				write(filepath.Join(dir, "injected"), []byte("test side effect"), 0644)
				if mode == "repair limit" || mode == "advice" {
					return failedTest{location: "x.go:2"}
				}
				if mode == "check failure" {
					return errors.New("checks unavailable")
				}
				if mode == "changed work" {
					write(work, []byte("{}"), 0600)
				}
				if mode == "stale" {
					s.Task.Version++
					putStatus()
				}
				return nil
			}}
			a := assignment{baseline: base, file: "x.go", name: "Double", intent: "double"}
			if mode == "alias" {
				a.file = "X.go"
				s.Task.Checkpoint.Grant.Paths = []string{"X.go"}
				putStatus()
			}
			if mode == "outside read" {
				a.reads = "other.go"
				write(filepath.Join(base, "other.go"), original, 0644)
				tree, err := snapshot(base, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(map[string]string{"baseline": s.Baseline, "tree": tree})
				write(work, raw, 0600)
			}
			if mode == "advice" {
				w.advice = &advisor{policy: approval{Task: s.Task.ID, Topic: "integer-boundaries", Endpoint: "https://example.invalid/v1", Model: "fixture", MaxTokens: 120, Expires: s.Task.Checkpoint.Grant.Deadline}, remote: &fixedModel{}}
			}
			rejected := map[string]struct{ body, reason string }{
				"invalid body":   {"return private +", "syntax"},
				"unchanged body": {"return n", "unchanged"},
				"markdown":       {"```go\nreturn n+2\n```\nprivate", "markdown"},
				"wrapper":        {"func Double(n int) int {return n+2}", "function_wrapper"},
				"extra":          {"return n+2 }\nfunc Private(){", "extra_declaration"},
				"empty":          {"   ", "empty"},
				"oversize":       {strings.Repeat("private", 5000), "too_large"},
				"block":          {"{return n+2}", "outer_block"},
				"comments":       {"// private", "empty"},
			}[mode]
			body := rejected.body
			if body != "" {
				w.model = measuredModel{[]model.ModelEvent{
					{Type: model.TextDelta, Text: body}, {Type: model.CompletedEvent},
				}}
			}
			ctx, metrics := startReport(t.Context())
			proposed, err := w.propose(ctx, a)
			metrics.finish(ctx, err)
			if body != "" {
				var rejection rejectedBody
				if !errors.As(err, &rejection) || rejection.reason != rejected.reason || len(metrics.Attempts) != 1 || (mode != "empty" && mode != "oversize" && metrics.Attempts[0].Stream != "complete") {
					t.Fatal("expected one rejected body with the matching category")
				}
				if raw, err := json.Marshal(metrics); err != nil || bytes.Contains(raw, []byte(body)) || bytes.Contains(raw, []byte("private")) || !bytes.Contains(raw, []byte(`"body_rejection":"`+rejected.reason+`"`)) {
					t.Fatal("missing rejection category or private diagnostics in report")
				}
			}
			if mode == "advice" && (len(mdl.requests) != 3 || !w.advice.used || len(w.advice.remote.(*fixedModel).requests) != 1) {
				t.Fatal("unexpected local or remote budget")
			}
			if err == nil || strings.Contains(err.Error(), "private diagnostic") {
				t.Fatal(err)
			}
			if got, readErr := os.ReadFile(filepath.Join(base, "x.go")); readErr != nil || !bytes.Equal(got, original) {
				t.Fatal("baseline modified")
			}
			if checked != (body == "" && mode != "public work" && mode != "large work" && mode != "link work" && mode != "alias" && mode != "outside read" && mode != "wrong baseline" && mode != "symlink") {
				t.Fatal("unexpected check dispatch")
			}
			if mode == "repair limit" {
				if len(mdl.requests) != 2 {
					t.Fatal("repair count", len(mdl.requests))
				}
				a, b := mdl.requests[0].Messages, mdl.requests[1].Messages
				if !strings.Contains(a[1].Content, "complete body of Double") || len(b) != 4 || a[0].Content != b[0].Content || a[1].Content != b[1].Content || !strings.Contains(b[3].Content, "x.go:2") {
					t.Fatal("prefix or witness mismatch")
				}
			}
			_, statErr := os.Stat(filepath.Join(state, "sent"))
			_, claimErr := os.Stat(filepath.Join(state, "claimed"))
			if mode == "unknown claim" || mode == "malformed claim" {
				if strings.Contains(err.Error(), strings.Repeat("e", 32)) != (mode == "unknown claim") {
					t.Fatal("unexpected claim request disclosure")
				}
			}
			if strings.Contains(mode, "claim") {
				if claimErr != nil || !os.IsNotExist(statErr) || !strings.Contains(err.Error(), "publication not attempted") {
					t.Fatal(err, claimErr, statErr)
				}
				return
			}
			if mode == "missing receipt" {
				if statErr != nil || !errors.Is(err, unresolved) {
					t.Fatal(err)
				}
				return
			}
			if mode != "lost reply" && mode != "unknown publication" {
				if !os.IsNotExist(claimErr) {
					t.Fatal("unexpected claim")
				}
				if !os.IsNotExist(statErr) {
					t.Fatal("unexpected proposal")
				}
				return
			}
			receipt := strings.Repeat("f", 32)
			if statErr != nil || !errors.Is(err, unresolved) || !strings.Contains(err.Error(), receipt) {
				t.Fatal(err)
			}
			p, err := c.recover(t.Context(), receipt)
			if mode == "unknown publication" {
				if !errors.Is(err, unresolved) || p != (proposal{}) || proposed != (proposal{}) || metrics.Outcome != "unconfirmed" {
					t.Fatal("ambiguous publication treated as confirmed")
				}
				sequence, readErr := os.ReadFile(filepath.Join(state, "sequence"))
				if readErr != nil || string(sequence) != "claim\npropose\nrecover-proposal "+receipt+"\n" {
					t.Fatal("expected one claim, one publication and only the original receipt lookup")
				}
				pair := [2]pairResult{{report: &report{Outcome: "proposal"}, proposal: proposal{Task: "a", Revision: "one"}}, {report: metrics, err: err}}
				if completedPair(pair) == nil {
					t.Fatal("unconfirmed pair counted")
				}
				pair[1].err = nil
				if completedPair(pair) == nil {
					t.Fatal("lost error allowed unconfirmed metrics")
				}
				pair[1] = pairResult{report: &report{Outcome: "proposal"}, proposal: proposal{Task: "b", Revision: "two"}}
				if completedPair(pair) != nil {
					t.Fatal("distinct proposals blocked before validation")
				}
				return
			}
			if err != nil || p.Receipt != receipt || p.Task != s.Task.ID {
				t.Fatal("recovery failed", err)
			}
		})
	}
}

func TestNoController(t *testing.T) {
	if Run(t.Context(), []string{"inspect", "--agent", "controller", "--state", "/tmp", "--client", "/bin/true"}, &bytes.Buffer{}) == nil {
		t.Fatal("controller accepted")
	}
}

func TestRequireExecutedTests(t *testing.T) {
	if testResult(sandbox.ExecutionResult{Stdout: `{"Action":"pass","Package":"empty"}`}) == nil {
		t.Fatal("no test passed")
	}
	if err := testResult(sandbox.ExecutionResult{Stdout: `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"TestDouble"}
{"Action":"pass","Package":"p","Test":"TestDouble"}
{"Action":"pass","Package":"p"}`}); err != nil {
		t.Fatal(err)
	}
}

func TestReviewBoundaries(t *testing.T) {
	for _, exit := range []int{0, 1} {
		for _, out := range []bool{false, true} {
			err := testResult(sandbox.ExecutionResult{ExitCode: exit, StdoutTruncated: out, StderrTruncated: !out, Stdout: `{"Action":"pass","Test":"TestX"}
{"Action":"output","Output":"x.go:1: failure"}`})
			var failure failedTest
			if err == nil || errors.As(err, &failure) {
				t.Errorf("accepted partial output exit=%d stdout=%t", exit, out)
			}
		}
	}
	prefix := "package p\nfunc F( )  int {"
	got, err := replaceBody([]byte(prefix+"return 1}"), "F", "return 2")
	if err != nil || !strings.HasPrefix(string(got), prefix) {
		t.Errorf("signature changed: %q %v", got, err)
	}
	src, dst := t.TempDir(), t.TempDir()
	for _, dir := range []string{src, dst} {
		if err := os.WriteFile(filepath.Join(dir, "x.go"), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := snapshot(src, dst); err == nil {
		t.Error("overwrote existing path")
	}
}
