package codevium

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func contextFixture(t *testing.T, value string) (assignment, map[string]bool) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "pkg"), 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for file, src := range map[string]string{
		"entry.go":      "func Entry(n int) int { return helper(n) }\nfunc Irrelevant() int {return 129}",
		"helper.go":     "func helper(n int) int { return int(Count(n)) }\nfunc Secret(){}",
		"type.go":       "type Count " + value,
		"entry_test.go": "import \"testing\"\nfunc TestEntry(t *testing.T){ if Entry(1)!=2 {t.Fail()} }",
		"noise.go":      "func Noise(){}",
		"denied.go":     "func Hidden(){}",
	} {
		p := "pkg/" + file
		files[p] = true
		if err := os.WriteFile(filepath.Join(dir, p), []byte("package p\n"+src+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return assignment{baseline: dir, file: "pkg/entry.go", name: "Entry", contextFiles: "pkg/type.go,pkg/helper.go,pkg/entry_test.go,pkg/noise.go", reads: "pkg/type.go"}, files
}

func TestScopedContext(t *testing.T) {
	a, files := contextFixture(t, "int")
	s := readyTask()
	// An adjacent stale index cannot supplement or replace explicit inputs.
	if err := os.Mkdir(filepath.Join(a.baseline, ".forge"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.baseline, ".forge", "index.db"), []byte("stale helper"), 0600); err != nil {
		t.Fatal(err)
	}
	pack, reads, err := scopedContext(a.baseline, a, s, "agent-a", files)
	if err != nil || reads != "pkg/entry_test.go,pkg/helper.go,pkg/type.go" {
		t.Fatal(reads, err)
	}
	for _, want := range []string{"func helper", "type Count int", "func TestEntry", "pkg/type.go:2-2", "sha256="} {
		if !strings.Contains(pack, want) {
			t.Fatal(want, pack)
		}
	}
	for _, bad := range []string{"stale", "Secret", "Hidden", "Noise", "noise.go", "denied.go", "Irrelevant"} {
		if strings.Contains(pack, bad) {
			t.Fatal(bad)
		}
	}
	other, index := contextFixture(t, "int32")
	s.Project = strings.Repeat("c", 32)
	got, _, err := scopedContext(other.baseline, other, s, "agent-a", index)
	if err != nil || got == pack || !strings.Contains(got, "Count int32") {
		t.Fatal("stale project", err)
	}
	s.Task.Checkpoint.Grant.Paths = []string{a.file}
	if got, _, err = scopedContext(a.baseline, a, s, "agent-a", files); err == nil || got != "" {
		t.Fatal("narrow grant")
	}
	s = readyTask()
	s.Task.Cancelled = true
	if got, _, err = scopedContext(a.baseline, a, s, "agent-a", files); err == nil || got != "" {
		t.Fatal("revoked")
	}
	s = readyTask()
	replace := func(path, src string) {
		if err := os.WriteFile(filepath.Join(a.baseline, path), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	replace("pkg/noise.go", "package p\nfunc helper(){}")
	if _, _, err = scopedContext(a.baseline, a, s, "agent-a", files); !errors.Is(err, ambiguousContext) {
		t.Fatal(err)
	}
	replace("pkg/noise.go", "//go:build windows\n\npackage p\nfunc helper(){}")
	if got, _, err = scopedContext(a.baseline, a, s, "agent-a", files); err != nil || got != pack {
		t.Fatal("build constraint", err)
	}
	replace("pkg/helper.go", "//go:build windows\n\npackage p\nfunc helper(){}")
	if _, _, err = scopedContext(a.baseline, a, s, "agent-a", files); !errors.Is(err, insufficientContext) {
		t.Fatal("scope", err)
	}
	replace("pkg/helper.go", "package p\nfunc helper(){/*"+strings.Repeat("x", 16384)+"*/}")
	if _, _, err = scopedContext(a.baseline, a, s, "agent-a", files); !errors.Is(err, insufficientContext) {
		t.Fatal("budget", err)
	}
}

func TestContextComparison(t *testing.T) {
	a, files := contextFixture(t, "int")
	s := readyTask()
	for _, mode := range []string{"file", "same", "scoped"} {
		start := time.Now()
		var got string
		for range 100 {
			var err error
			if mode == "scoped" {
				got, _, err = scopedContext(a.baseline, a, s, "agent-a", files)
			} else {
				var src []byte
				src, err = os.ReadFile(filepath.Join(a.baseline, a.file))
				if err == nil && mode == "same" {
					got, err = functionContext(src, a.name, a.file)
				} else {
					got = string(src)
				}
			}
			if err != nil || len(got) > 16384 {
				t.Fatal(mode, err)
			}
		}
		elapsed := time.Since(start) / 100
		recall := 0
		for _, want := range []string{"func helper", "type Count", "func TestEntry"} {
			if strings.Contains(got, want) {
				recall++
			}
		}
		irrelevant := 0
		if strings.Contains(got, "func Irrelevant") {
			irrelevant = (len("func Irrelevant() int {return 129}") + 3) / 4
		}
		t.Logf("%s recall %d/3 omissions %d irrelevant %d estimated tokens total %d mean %s", mode, recall, 3-recall, irrelevant, (len(got)+3)/4, elapsed)
		if mode == "scoped" && recall != 3 {
			t.Fatal("missing evidence")
		}
	}
}
