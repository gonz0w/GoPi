package codevium

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/model"
)

func TestMultiFileBoundary(t *testing.T) {
	c := multiCases[0]
	for _, mode := range []string{"pass", "behavior", "invalid", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			fake := &model.Fake{Handler: func(r model.Request) []model.ModelEvent {
				if r.MaxTokens != 1024 || strings.Contains(r.Messages[1].Content, "func Quote(") {
					t.Fatal("request scope")
				}
				body := "if n<=0{return n};return (n+Step()-1)/Step()"
				if strings.Contains(r.Messages[1].Content, "complete body of Fee.") {
					body = "if n<=0{return n};return 3*n+2"
					if mode == "invalid" {
						body = "return n };func Extra(){"
					}
					if mode == "unchanged" {
						body = "return n"
					}
				}
				u := &model.Usage{InputSource: model.TokenUsage, OutputSource: model.TokenUsage, CachedSource: model.TokenUsage, InputTokens: 120, OutputTokens: 18, ProviderStats: map[string]any{"peak_memory_bytes": float64(100)}}
				return []model.ModelEvent{{Type: model.TextDelta, Text: body}, {Type: model.UsageEvent, Usage: u}, {Type: model.CompletedEvent}}
			}}
			m := &multiMeter{Model: fake, task: c}
			grade := c.run(t.Context(), t, m, func(_ context.Context, _ *testing.T, _ string) string {
				if mode != "pass" && mode != "behavior" {
					t.Fatal("checked incomplete edit")
				}
				return mode
			})
			want := mode
			if mode == "unchanged" || mode == "invalid" {
				want = "incomplete"
			}
			if grade != want || m.calls != 2 || m.input != 240 || m.output != 36 {
				t.Fatal("unexpected result", grade, m.calls)
			}
		})
	}
}

func TestMultiFileScope(t *testing.T) {
	c := multiCases[0]
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "pkg"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, src := range c.files() {
		writeTrial(t, root, "pkg/"+name, src)
	}
	if c.scope(root) != "incomplete" {
		t.Fatal("unchanged targets")
	}
	for _, file := range []string{"units.go", "fee.go"} {
		writeTrial(t, root, "pkg/"+file, strings.Replace(c.files()[file], "return n", "return n+1", 1))
	}
	if c.scope(root) != "complete" {
		t.Fatal("two valid body edits")
	}
	for _, file := range []string{"data.go", "fee.go", "extra.go"} {
		writeTrial(t, root, "pkg/"+file, c.files()[file]+"\nfunc Extra(){}")
		if c.scope(root) != "scope" {
			t.Fatal("unexpected write", file)
		}
		writeTrial(t, root, "pkg/"+file, strings.Replace(c.files()[file], "return n", "return n+1", 1))
	}
}

func TestMultiFileGrades(t *testing.T) {
	c := multiCases[0]
	for raw, want := range map[string]string{
		"ready -1 -1 -1 0 0 0 1 20 5 2 23 8": "pass",
		"ready -1 0 -1 0 0 0 1 20 5 2 23 8":  "regression",
		"ready -1 -1 -1 0 0 0 1 20 5 2 23 9": "behavior",
		"ready -1 -1 -1":                     "output",
	} {
		if c.grade(raw) != want {
			t.Fatal(want)
		}
	}
}

// Exercise each answer table through the same proposal and sandbox path
// with fixed, known-good edits before any checkpoint sees a task.
func TestMultiFileControls(t *testing.T) {
	if os.Getenv("FORGE_MULTI_CONTROLS") != "1" {
		t.Skip("requires pinned offline Go image")
	}
	controls := map[string][2]string{
		"crates": {"return (n+Step()-1)/Step()", "if n==0{return 0};return 3*n+2"},
		"passes": {"return n/Step()", "return n-n/3"},
		"tiers":  {"return min(n,Step())", "return n+min(n,3)"},
		"clock":  {"return n%Step()", "return 5-n%5"},
		"bits":   {"return n&((1<<Step())-1)", "k:=0;for i:=0;i<8;i++{k+=(n>>i)&1};return k"},
		"digits": {"k:=0;for n>0{k+=n%10;n/=10};return k", "return (n+Step()-1)/Step()*Step()"},
	}
	for _, c := range multiCases {
		t.Run(c.id, func(t *testing.T) {
			var turns [][]model.ModelEvent
			for _, body := range controls[c.id] {
				turns = append(turns, []model.ModelEvent{{Type: model.TextDelta, Text: "if n<0{return -1};" + body}, {Type: model.CompletedEvent}})
			}
			if result := c.run(t.Context(), t, &model.Fake{Turns: turns}, c.check); result != "pass" {
				t.Fatal(result)
			}
		})
	}
}
