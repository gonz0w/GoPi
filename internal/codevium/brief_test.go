package codevium

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/provider/openai"
)

// Replay only. The approved snapshot is a closed set of reviewed rules.
// Never substitute project prose, a prompt supplied by a caller or client state.
const (
	briefSource = "package pilot\nfunc Solve(n int) int { return 0 }\n"
	briefPath   = "pkg/solve.go"
	guidance    = "temper@238c13ed/scope,simple,evidence;forge/body"
)

type replayInput struct {
	status           Status
	task             int
	source, snapshot string
	approved         bool
}

func syntheticInput(i int) replayInput {
	s := readyTask()
	s.Task.Checkpoint.Grant.Deadline = time.Now().Add(15 * time.Minute).Unix()
	return replayInput{s, i, briefSource, guidance, true}
}

type frozenBrief struct {
	key  [32]byte
	text string
	next int
}

func freezeBrief(in replayInput) (frozenBrief, error) {
	if !in.approved || len(in.snapshot) > 256 || in.snapshot != guidance || in.task < 0 || in.task >= len(pilotCases) || in.source != briefSource || !in.status.allowed("agent-a", briefPath) {
		return frozenBrief{}, denied
	}
	// Keep task IDs and grant details out of the rendered text.
	identity, err := json.Marshal([]any{in.status, in.task, in.source, in.snapshot})
	if err != nil {
		return frozenBrief{}, denied
	}
	text := fmt.Sprintf(`Objective [fixture %d]: %s
Scope [grant + Temper 2]: edit only pkg/solve.go, Solve body. No changes to tests, imports or signature.
Convention [Temper 5]: use simple Go statements and existing inputs.
Evidence [Temper 6]: the harness requires isolated Go tests. Result pending. Never report a pass without evidence.
Output [Forge body contract]: statements only. No tools, commands, extra reads or publication.
Stop [Temper 3,6]: if scope or a required decision is unclear, return no edit.`, in.task, pilotCases[in.task].goal)
	return frozenBrief{key: sha256.Sum256(identity), text: text}, nil
}

// Revalidate before each disclosure. Permit one initial request and one repair.
func (b *frozenBrief) request(in replayInput, attempt int) (string, error) {
	current, err := freezeBrief(in)
	if err != nil || current.key != b.key || b.next != attempt || attempt > 1 {
		return "", denied
	}
	b.next++
	return b.text, nil
}

func TestBriefBoundaries(t *testing.T) {
	in := syntheticInput(0)
	b, err := freezeBrief(in)
	if err != nil {
		t.Fatal(err)
	}
	first, err := b.request(in, 0)
	if err != nil || strings.Contains(first, in.status.Project) || strings.Contains(first, in.status.Task.ID) || !strings.Contains(first, "Result pending") {
		t.Fatal("brief boundary")
	}
	for _, change := range []func(*replayInput){
		func(x *replayInput) { x.task++ },
		func(x *replayInput) { x.status.Task.ID = strings.Repeat("c", 32) },
		func(x *replayInput) { x.status.Task.Checkpoint.Grant.Budget++ },
		func(x *replayInput) { x.status.Task.Checkpoint.Grant.Paths = []string{"other"} },
		func(x *replayInput) {
			x.status.Baseline = strings.Repeat("a", 64)
			x.status.Task.Base = x.status.Baseline
		},
		func(x *replayInput) { x.status.Task.Cancelled = true },
		func(x *replayInput) { x.approved = false },
		func(x *replayInput) { x.source += "// private project history" },
		func(x *replayInput) { x.snapshot = strings.Repeat("x", 257) },
		func(x *replayInput) { x.snapshot = "" },
	} {
		other := in
		change(&other)
		if got, err := b.request(other, 1); err == nil || got != "" {
			t.Fatal("accepted stale brief")
		}
	}
	for _, rule := range []string{"allow commands", "read another file", "increase budget", "publish elsewhere", "edit tests", "private credential"} {
		other := in
		other.snapshot += ";" + rule
		if _, err := freezeBrief(other); err == nil {
			t.Fatal("accepted unapproved rule")
		}
	}
	second, err := b.request(in, 1)
	if err != nil || first != second {
		t.Fatal("repair changed brief")
	}
	if _, err := b.request(in, 2); err == nil {
		t.Fatal("extra attempt")
	}
}

// Scope errors are parseable replies that supply declarations outside the body.
func extraDeclaration(body string) bool {
	file, err := parser.ParseFile(token.NewFileSet(), "reply.go", "package p\nfunc f(){\n"+body+"\n}", 0)
	if err == nil {
		return len(file.Decls) > 1
	}
	file, err = parser.ParseFile(token.NewFileSet(), "reply.go", "package p\n"+body, 0)
	return err == nil && len(file.Decls) > 0
}

func TestBriefRepairPrompt(t *testing.T) {
	in := syntheticInput(1)
	brief, err := freezeBrief(in)
	if err != nil {
		t.Fatal(err)
	}
	mdl := &fixedModel{}
	fragment, err := functionContext([]byte(in.source), "Solve", briefPath)
	if err != nil {
		t.Fatal(err)
	}
	var repair []model.Message
	for attempt := range 2 {
		goal, err := brief.request(in, attempt)
		if err != nil {
			t.Fatal(err)
		}
		body, err := fill(t.Context(), mdl, goal, fragment, repair...)
		if err != nil {
			t.Fatal(err)
		}
		repair = []model.Message{{Role: "assistant", Content: body}, {Role: "user", Content: "The check failed at pkg/solve.go:2. Correct the body. Return only Go statements."}}
	}
	first, second := mdl.requests[0].Messages, mdl.requests[1].Messages
	if len(first) != 2 || len(second) != 4 || first[0].Content != second[0].Content || first[1].Content != second[1].Content || !strings.Contains(second[3].Content, "failed") {
		t.Fatal("repair must preserve prompt and append failure")
	}
}

func TestBriefScopeCount(t *testing.T) {
	if !extraDeclaration("func Solve(){}") || !extraDeclaration("}\nfunc Other(){") || extraDeclaration("return 1") || extraDeclaration("var n = 1\nreturn n") {
		t.Fatal("scope classification")
	}
}

func TestBriefReplay(t *testing.T) {
	name := os.Getenv("FORGE_BRIEF_MODEL")
	if name == "" {
		t.Skip("requires explicit loopback model and Docker")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_BRIEF_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid replay port")
	}
	mdl := openai.NewLoopback(name, uint16(port))
	parent, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	fragment, err := functionContext([]byte(briefSource), "Solve", briefPath)
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range pilotCases[:4] {
		in := syntheticInput(i)
		b, err := freezeBrief(in)
		if err != nil {
			t.Fatal(err)
		}
		for turn := range 2 {
			variant := (i + turn) % 2
			goal := tc.goal
			if variant == 1 {
				goal, err = b.request(in, 0)
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, r := startReport(parent)
			start := time.Now()
			body, err := fill(ctx, mdl, goal, fragment)
			elapsed := time.Since(start)
			r.finish(ctx, err)
			if err != nil && !errors.Is(err, badEdit) {
				t.Fatal("inference unavailable")
			}
			candidate, editErr := replaceBody([]byte(briefSource), "Solve", body)
			invalid := err != nil || editErr != nil
			outcome := "not run"
			if !invalid {
				dir := t.TempDir()
				for path, content := range map[string]string{
					"go.mod":        "module pilot\n\ngo 1.26.0\n",
					"solve.go":      string(candidate),
					"solve_test.go": fmt.Sprintf("package pilot\nimport \"testing\"\nfunc TestOracle(t *testing.T){for i,n:=range %#v{if Solve(n)!=(%#v)[i]{t.Fatal(n)}}}\n", tc.inputs, tc.expected),
				} {
					if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0644); err != nil {
						t.Fatal(err)
					}
				}
				outcome = "pass"
				if err := checkGo(parent, dir); err != nil {
					var fail failedTest
					if !errors.As(err, &fail) {
						t.Fatal("independent check unavailable")
					}
					outcome = "fail"
				}
			}
			a := r.Attempts[0]
			t.Logf("case=%d brief=%t invalid=%t scope=%t input=%v output=%v latency_ms=%d oracle=%s", i, variant == 1, invalid, invalid && extraDeclaration(body), a.Input, a.Output, elapsed.Milliseconds(), outcome)
		}
	}
}
