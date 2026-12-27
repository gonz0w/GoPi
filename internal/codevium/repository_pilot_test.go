package codevium

import (
	"context"
	"crypto/sha256"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/codeintel"
	"forge/internal/config"
	"forge/internal/knowledge"
	"forge/internal/provider/openai"
	"forge/internal/sandbox"
)

// The model never sees the acceptance inputs or expected outputs.
type repoCase struct {
	id, goal, rule string
	inputs, want   [4]int
}

var repoCases = []repoCase{
	{"shipping", "Return the shipping charge for n units. Use ShippingRate per unit up to 5 units, half that rate for subsequent units. Nonpositive orders are free.", "func ShippingRate() int { return 14 }", [4]int{2, 0, 5, 8}, [4]int{28, 0, 70, 91}},
	{"clock", "Wrap a signed offset n into the nonnegative range of a ShiftLength cycle.", "func ShiftLength() int { return 37 }", [4]int{40, -1, -74, 0}, [4]int{3, 36, 0, 0}},
	{"pages", "Return the number of pages required for n items using PageSize. Nonpositive counts need no pages.", "func PageSize() int { return 17 }", [4]int{18, 34, -4, 0}, [4]int{2, 2, 0, 0}},
	{"credit", "Apply CreditDelta to n and clamp the result to the inclusive range 0 to 100.", "func CreditDelta(n int) int { return n-13 }", [4]int{25, 7, 120, 13}, [4]int{12, 0, 100, 0}},
	{"tiers", "For positive n, apply TierPrice to each unit position from 1 through n and sum. Otherwise return zero.", "func TierPrice(position int) int { if position<=3{return 9};return 4 }", [4]int{2, 5, -3, 3}, [4]int{18, 35, 0, 27}},
	{"round", "Round n up to the nearest multiple of BatchWidth, including for negative n. Leave exact multiples unchanged.", "func BatchWidth() int { return 11 }", [4]int{12, 22, -12, -1}, [4]int{22, 22, -11, 0}},
}

const solveSource = "package main\nfunc Previous(n int) int {return n+1}\nfunc Solve(n int) int { return n }\n"

func (tc repoCase) rules() string {
	return "package main\n" + tc.rule + "\nfunc OldRate() int { return 77 }\n"
}

func writeTrial(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func (tc repoCase) contexts(t *testing.T) [2]string {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	writeTrial(t, root, "solve.go", solveSource)
	writeTrial(t, root, "rules.go", tc.rules())
	c := codeintel.LoadTrusted(root, false)
	if err := c.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "i.db")}); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	store, err := knowledge.Open(filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	indexed, err := c.GraphFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var files []knowledge.IndexedFile
	for _, f := range indexed {
		file := knowledge.IndexedFile{Path: f.Path, Language: f.Language, Hash: f.Hash}
		for _, fact := range f.Facts {
			file.Facts = append(file.Facts, knowledge.CodeFact(fact))
		}
		files = append(files, file)
	}
	symbols, err := c.Symbols(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var defs []knowledge.CodeSymbol
	for _, s := range symbols {
		defs = append(defs, knowledge.CodeSymbol{File: s.File, Name: s.Name, Line: s.Line, Kind: s.Kind})
	}
	if err := store.MaintainCode(ctx, files, defs, []string{"solve.go", "rules.go"}); err != nil {
		t.Fatal(err)
	}
	loc := codeintel.Locator{Catalog: c, Graph: store, Allow: func(p string) bool { return p == "solve.go" || p == "rules.go" }}
	const budget = 60
	cards, err := loc.Locate(ctx, "Solve "+tc.goal, budget)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, card := range cards {
		lines = append(lines, card.Text())
	}
	prompts := [2]string{"solve.go\n" + solveSource + "\nrules.go\n" + tc.rules(), strings.Join(lines, "\n")}
	for _, text := range prompts {
		if len(text) > 4*budget || !strings.Contains(text, "func Solve") || !strings.Contains(text, "func "+strings.Fields(tc.rule)[1]) {
			t.Fatalf("incomplete selection for %s: %s", tc.id, text)
		}
	}
	return prompts
}

func TestFrozenRepositoryCases(t *testing.T) {
	for _, tc := range repoCases {
		a, b := tc.contexts(t), tc.contexts(t)
		if a != b || strings.Contains(a[1], "OldRate") || strings.Contains(a[1], "Previous") {
			t.Fatal(tc.id, a)
		}
	}
}

func gradeOutputs(raw string, expected [4]int) (bool, bool) {
	fields := strings.Fields(raw)
	if len(fields) != len(expected) {
		return false, false
	}
	visible := fields[0] == strconv.Itoa(expected[0])
	for i, want := range expected {
		if fields[i] != strconv.Itoa(want) {
			return visible, false
		}
	}
	return visible, true
}

func TestTrialFalsePass(t *testing.T) {
	visible, accepted := gradeOutputs("1 2 3 4", [4]int{1, 2, 3, 5})
	if !visible || accepted {
		t.Fatal("held-out mismatch counted as accepted")
	}
	if visible, accepted = gradeOutputs("1", [4]int{1, 2, 3, 4}); visible || accepted {
		t.Fatal("incomplete evidence")
	}
}

// Run only a generated program in a disposable offline container. Compare the
// results outside that container. Never mount the answer key or host project.
func (tc repoCase) check(ctx context.Context, t *testing.T, candidate []byte) (bool, bool) {
	root := t.TempDir()
	writeTrial(t, root, "go.mod", "module trial\n\ngo 1.26.0\n")
	writeTrial(t, root, "solve.go", string(candidate))
	writeTrial(t, root, "rules.go", tc.rules())
	writeTrial(t, root, "main.go", fmt.Sprintf("package main\nfunc main(){for _,x:=range %#v{println(Solve(x))}}\n", tc.inputs))
	box := sandbox.NewContainer("trial", config.Sandbox{Image: goImage}, root)
	result, err := box.Execute(ctx, sandbox.ExecutionSpec{Command: []string{"go", "run", "."}, Env: map[string]string{"GOPROXY": "off", "GOTOOLCHAIN": "local"}, CPU: 2, MemoryMB: 2048, MaxOutputBytes: 4096, Timeout: 30 * time.Second})
	if ctx.Err() != nil || result.ExitCode < 0 || result.ExitCode >= 125 || err != nil && result.ExitCode == 0 {
		t.Fatal("sandbox unavailable or interrupted")
	}
	if err != nil || result.ExitCode != 0 || result.StdoutTruncated || result.StderrTruncated || result.Stdout != "" {
		return false, false
	}
	return gradeOutputs(result.Stderr, tc.want)
}

func TestRepositoryPilot(t *testing.T) {
	name := os.Getenv("FORGE_REPO_MODEL")
	if name == "" {
		t.Skip("requires a selected local checkpoint and Docker")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_REPO_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid port")
	}
	mdl := openai.NewLoopback(name, uint16(port))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	for i, tc := range repoCases {
		prompts := tc.contexts(t)
		for rep := range 3 {
			for j := range 2 {
				which := (i + rep + j) % 2
				start := time.Now()
				body, err := fill(ctx, mdl, "Edit Solve. "+tc.goal, prompts[which])
				elapsed := time.Since(start)
				if err != nil && err != badEdit {
					t.Fatal("local endpoint failed")
				}
				candidate, editErr := replaceBody([]byte(solveSource), "Solve", body)
				outcome := "invalid"
				var digest string
				if err == nil && editErr == nil {
					digest = fmt.Sprintf("%x", sha256.Sum256(append([]byte(tc.rules()), candidate...)))
					visible, accepted := tc.check(ctx, t, candidate)
					switch {
					case accepted:
						outcome = "accepted"
					case visible:
						outcome = "false-pass"
					default:
						outcome = "failed"
					}
				} else if formatted, e := format.Source([]byte(body)); e == nil && strings.TrimSpace(string(formatted)) == "return n" {
					outcome = "no-change"
				}
				t.Logf("case=%s round=%d strategy=%s result=%s inference_ms=%d total_ms=%d bytes=%d revision=%s", tc.id, rep+1, []string{"files", "graph"}[which], outcome, elapsed.Milliseconds(), time.Since(start).Milliseconds(), len(prompts[which]), digest)
			}
		}
	}
}
