package codevium

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"forge/internal/sandbox"
)

// Go 1.26.12 go test -json, retaining only start, run and fail identities.
// TestSilent also called t.Fail after the child returned. Its structure is
// identical to TestOne, whose only failure came from the child.
func TestFailedBranches(t *testing.T) {
	data, err := os.ReadFile("testdata/go-subtests.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	capture := func(name string) string {
		var b strings.Builder
		for line := range strings.Lines(string(data)) {
			if !strings.Contains(line, `"Test":`) || strings.Contains(line, name) {
				b.WriteString(line)
			}
		}
		return b.String()
	}
	one := capture("TestOne")
	other := capture("TestOther")
	lines := strings.Split(one, "\n")
	lines[3], lines[4] = lines[4], lines[3]
	if summarizeFailures(sandbox.ExecutionResult{Stdout: one, StdoutTruncated: true}, "truncated").Tree != nil {
		t.Fatal("classified truncated stream")
	}
	for _, tc := range []struct{ name, input, want string }{
		{"child", one, `{"leaves":1,"ancestors":1}`},
		{"silent", capture("TestSilent"), `{"leaves":1,"ancestors":1}`},
		{"nested", capture("TestNested"), `{"leaves":1,"ancestors":2}`},
		{"siblings", capture("TestTwo"), `{"leaves":2,"ancestors":1}`},
		{"mixed", string(data), `{"leaves":6,"ancestors":5}`},
		{"packages", one + strings.ReplaceAll(strings.ReplaceAll(other, "TestOther", "TestOne"), "fixture", "another"), `{"leaves":2,"ancestors":1}`},
		{"prefix", strings.ReplaceAll(one, "TestOne/", "TestOnes/"), ""},
		{"parent first", strings.Join(lines, "\n"), ""},
		{"passing parent", strings.Replace(one, `"fail","Package":"example.org/fixture","Test":"TestOne"`, `"pass","Package":"example.org/fixture","Test":"TestOne"`, 1), ""},
		{"duplicate", one + one, ""},
		{"unbalanced", one + strings.Split(other, "\n")[0], ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := sandbox.ExecutionResult{ExitCode: 1, Stdout: tc.input}
			if tc.want != "" && testResult(res) != incompleteCheck("ambiguous_failure") {
				t.Fatal("multiple failures must still block repair")
			}
			s := summarizeFailures(res, "ambiguous_failure")
			raw, err := json.Marshal(s)
			var report struct {
				Tree json.RawMessage `json:"test_tree"`
			}
			if err != nil || json.Unmarshal(raw, &report) != nil || strings.Contains(string(raw), "Test") || strings.Contains(string(raw), "example") {
				t.Fatal("invalid or identifying summary")
			}
			if string(report.Tree) != tc.want {
				t.Fatalf("tree %s, want %s", report.Tree, tc.want)
			}
		})
	}
}

// Go preserves slashes within a single t.Run label. Passing path and URL
// cases elsewhere in the suite must not hide a matched failure pair.
func TestMixedFailureTree(t *testing.T) {
	data, err := os.ReadFile("testdata/go-subtests.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	pair := strings.Join(lines[:5], "\n") + "\n" + lines[len(lines)-2] + "\n"
	for _, label := range []string{"../outside", "/private/tmp/dir", "https://example.org/path", "nested/"} {
		passing := strings.ReplaceAll(pair, "TestOne/child", "TestOne/"+label)
		passing = strings.ReplaceAll(passing, "fixture", "private")
		input := strings.ReplaceAll(passing, `"fail"`, `"pass"`) + pair
		s := summarizeFailures(sandbox.ExecutionResult{Stdout: input}, "ambiguous_failure")
		if s.Partial || s.TreeOmitted != "" || s.Tree == nil || s.Tree.Leaves != 1 || s.Tree.Ancestors != 1 {
			t.Error("passing label lost the failed pair")
		}
		s = summarizeFailures(sandbox.ExecutionResult{Stdout: passing}, "ambiguous_failure")
		if s.Tree != nil || s.TreeOmitted != "sequence" {
			t.Error("guessed failed ancestry")
		}
	}
	var wide strings.Builder
	for i := range 65 {
		fmt.Fprintf(&wide, "{\"Action\":\"start\",\"Package\":\"p%d\"}\n", i)
	}
	for i := range 65 {
		fmt.Fprintf(&wide, "{\"Action\":\"pass\",\"Package\":\"p%d\"}\n", i)
	}
	s := summarizeFailures(sandbox.ExecutionResult{Stdout: wide.String() + pair}, "ambiguous_failure")
	if s.Partial || s.Tree != nil || s.TreeOmitted != "limit" {
		t.Fatal("missing tracker limit")
	}
}
