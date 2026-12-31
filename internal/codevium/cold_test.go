package codevium

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestColdSerial(t *testing.T) {
	id, selected := os.LookupEnv("FORGE_COLD_CASE")
	if !selected {
		t.Skip("select one fresh deployment with FORGE_COLD_CASE")
	}
	tasks, ok := coldCases[id]
	if !ok || os.Getenv("FORGE_PAIR_ROOT") == "" {
		t.Fatal("cold trial requires a known case and a private deployment root")
	}
	for _, key := range []string{"FORGE_COLD_MTPLX", "FORGE_COLD_MODEL_DIR"} {
		path := os.Getenv(key)
		info, err := os.Stat(path)
		if !filepath.IsAbs(path) || err != nil || info.IsDir() != (key == "FORGE_COLD_MODEL_DIR") {
			t.Fatal("expected installed local tool and model", key)
		}
	}
	runPairs(t, coldFixture(tasks), []string{"serial"})
}

func coldUsage(a *attempt) bool {
	return a != nil && a.Input != nil && a.Input.Source == "usage" && a.Input.Tokens > 0 &&
		a.Cached != nil && a.Cached.Source == "usage" && a.Cached.Tokens == 0
}

type coldTask struct {
	name, stub, intent string
	// The sandbox sees the first four examples. The independent verifier
	// checks the last one against the compiled service.
	examples coldExamples
}

func coldFixture(tasks [2]coldTask) pairFixture {
	f := pairFixture{cold: true, source: map[string]string{"go.mod": overlapSource["go.mod"]}}
	var calls [2]string
	var checks []map[string]any
	for i, task := range tasks {
		slot := []string{"a", "b"}[i]
		src := "package main\n"
		constraint := " No imports are available. Use only Go built-ins and the parameters."
		if strings.Contains(task.stub, "strings.") {
			src += "import \"strings\"\n"
			constraint = " The only import is strings. Use it in the function."
		}
		f.source[slot+".go"] = src + "func " + task.name + task.stub + "\n"
		var test strings.Builder
		test.WriteString("package main\nimport (\"testing\"; \"fmt\")\nfunc TestEdges(t *testing.T){\n")
		for _, ex := range task.examples[:4] {
			fmt.Fprintf(&test, "if fmt.Sprint(%s(%s)) != %q { t.Fail() }\n", task.name, ex.args, ex.want)
		}
		f.edits[i] = pairEdit{task.name, task.intent + constraint, test.String() + "}\n"}
		http := task.examples[4]
		calls[i] = task.name + "(" + http.args + ")"
		checks = append(checks, map[string]any{"id": slot, "method": "GET", "path": "/" + slot, "status": 200, "body": http.want})
	}
	f.source["main.go"] = pairService(calls[0], calls[1])
	f.checks, _ = json.Marshal(checks)
	return f
}

func TestColdUsage(t *testing.T) {
	input := &observation{120, "usage"}
	zero := &observation{0, "usage"}
	for _, tc := range []struct {
		in, cached *observation
		want       bool
	}{
		{input, zero, true},
		{input, nil, false},
		{nil, zero, false},
		{zero, zero, false},
		{input, &observation{1, "usage"}, false},
		{input, &observation{0, "provider_stats"}, false},
	} {
		if coldUsage(&attempt{Input: tc.in, Cached: tc.cached}) != tc.want {
			t.Fatalf("input %v cached %v", tc.in, tc.cached)
		}
	}
	if coldUsage(nil) {
		t.Fatal("missing report")
	}
}

func TestColdFixtures(t *testing.T) {
	names := map[string]bool{}
	for id, tasks := range coldCases {
		f := coldFixture(tasks)
		var checks []struct{ Path, Body string }
		if !f.cold || json.Unmarshal(f.checks, &checks) != nil || len(checks) != 2 {
			t.Fatal(id)
		}
		for i, task := range tasks {
			if names[task.name] || len(f.edits[i].intent) > 512 || task.intent == "" {
				t.Fatal(id, task.name)
			}
			names[task.name] = true
			slot := []string{"a", "b"}[i]
			src := f.source[slot+".go"]
			if strings.Contains(task.intent, "strings") && !strings.Contains(src, `import "strings"`) {
				t.Fatalf("%s requires an unavailable import", task.name)
			}
			ex := task.examples[4]
			call := task.name + "(" + ex.args + ")"
			if checks[i].Path != "/"+slot || checks[i].Body != ex.want || ex.want == "" ||
				!strings.Contains(f.source["main.go"], call) || strings.Contains(f.edits[i].test, call) {
				t.Fatal("expected separate HTTP example", id, task.name)
			}
			if _, err := functionContext([]byte(src), task.name, "target.go"); err != nil {
				t.Fatal(id, err)
			}
			for _, code := range []string{src, f.source["main.go"], f.edits[i].test} {
				if _, err := format.Source([]byte(code)); err != nil {
					t.Fatal(id, err)
				}
			}
		}
	}
	if len(names) != 24 {
		t.Fatal("expected 24 distinct tasks")
	}
}

func TestColdMissedEdges(t *testing.T) {
	for _, tc := range []struct {
		id    string
		slot  int
		check string
	}{
		{"calendar", 1, "NextWeekday(5, 0)) != \"2\""},
		{"routing", 0, "RoutePath(\"///a//b#ref\")) != \"/a//b\""},
	} {
		if !strings.Contains(coldFixture(coldCases[tc.id]).edits[tc.slot].test, tc.check) {
			t.Error("missing local regression", tc.id)
		}
	}
}

func TestColdBodyRejections(t *testing.T) {
	src := []byte("package p\nfunc F() int { return 0 }")
	for _, tc := range []struct{ body, want string }{
		{"return    0", "unchanged"},
		{"return 1 }\nfunc Private(){", "extra_declaration"},
		{"return private +", "syntax"},
		{"func F() int { return 1 }", "function_wrapper"},
		{"```go\nreturn 1\n```\nprivate", "markdown"},
		{"```go\nreturn 0\n```", "unchanged"},
		{"```go\nreturn private +\n```", "syntax"},
	} {
		code, err := replaceBody(src, "F", tc.body)
		if code != nil || !errors.Is(err, badEdit) || err.Error() != badEdit.Error() {
			t.Fatal("expected opaque rejection", tc.want)
		}
		var rejection rejectedBody
		if !errors.As(err, &rejection) || rejection.reason != tc.want {
			t.Error("missing rejection reason", tc.want)
		}
	}
}
