package codevium

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"forge/internal/config"
	"forge/internal/sandbox"
)

// Each command gets a fresh copy. The advisory run cannot prepare the gate.
func TestGoPlanTrial(t *testing.T) {
	if os.Getenv("FORGE_GO_PLAN_TRIAL") != "1" {
		t.Skip("requires pinned image in Docker")
	}
	for i, mode := range []string{"package", "dependent", "clean"} {
		base := t.TempDir()
		change := "return n"
		if mode == "package" {
			change = "if n==1{return 2};return n"
		}
		if mode == "dependent" {
			change = "if n==3{return 4};return n"
		}
		for path, data := range map[string]string{
			"go.mod":               "module example.org/demo\n\ngo 1.26.0\n",
			"calc/value.go":        "package calc\nfunc value(n int)int{" + change + "}\nfunc Value(n int)int{return value(n)}",
			"calc/value_test.go":   "package calc\nimport \"testing\"\nfunc TestValue(t *testing.T){if value(1)!=1{t.Fatal(1)}}",
			"consumer/use_test.go": "package consumer\nimport (\"testing\";\"example.org/demo/calc\")\nfunc TestUse(t *testing.T){if calc.Value(3)!=3{t.Fatal(3)}}",
		} {
			p := filepath.Join(base, path)
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(data), 0644); err != nil {
				t.Fatal(err)
			}
		}
		run := func(pattern string, wantFail bool) time.Duration {
			start := time.Now()
			dir := t.TempDir()
			if _, err := snapshot(base, dir); err != nil {
				t.Fatal(err)
			}
			spec := goSpec()
			spec.Command[len(spec.Command)-1] = pattern
			box := sandbox.NewContainer("plan", config.Sandbox{Image: goImage}, dir)
			res, err := box.Execute(t.Context(), spec)
			if err != nil {
				t.Fatal("runner unavailable")
			}
			err = testResult(res)
			var failed failedTest
			if wantFail && !errors.As(err, &failed) || !wantFail && err != nil {
				t.Fatal(mode, pattern, err)
			}
			return time.Since(start)
		}
		for turn := range 2 {
			staged := (i+turn)%2 == 1
			var probe time.Duration
			if staged {
				probe = run("./calc", mode == "package")
			}
			gate := run("./...", mode != "clean")
			first := probe + gate
			if staged && mode == "package" {
				first = probe
			}
			t.Logf("%s staged=%t first_ms=%d total_ms=%d", mode, staged, first.Milliseconds(), (probe + gate).Milliseconds())
		}
	}
}
