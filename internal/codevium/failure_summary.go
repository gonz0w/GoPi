package codevium

import (
	"encoding/json"
	"strings"

	"forge/internal/sandbox"
)

const failureLimit = 32

type failureSummary struct {
	Tests      int  `json:"tests"`
	Subtests   int  `json:"subtests"`
	Multi      int  `json:"multi_test_packages"`
	Packages   int  `json:"packages"`
	Builds     int  `json:"builds"`
	References int  `json:"build_references"`
	Shared     int  `json:"shared_references"`
	Partial    bool `json:"partial"`
}

func (s *failureSummary) count(n *int) {
	if *n == failureLimit {
		s.Partial = true
		return
	}
	*n++
}

// Read the bounded capture independently of testResult. Never feed these
// observations into repair selection, publication, or model context.
func summarizeFailures(result sandbox.ExecutionResult, reason incompleteCheck) *failureSummary {
	s := &failureSummary{Partial: result.StdoutTruncated || result.StderrTruncated ||
		reason == "invalid_sequence" || reason == "unfinished" || reason == "invalid_json"}
	tests := make(map[string]int)
	builds := make(map[string]bool)
	references := make(map[string]bool)
	open := 0
	for line := range strings.SplitSeq(strings.TrimSuffix(result.Stdout, "\n"), "\n") {
		// Do not decode compiler messages or test output.
		var e struct{ Action, Package, Test, ImportPath, FailedBuild string }
		if json.Unmarshal([]byte(line), &e) != nil {
			s.Partial = true
			continue
		}
		switch e.Action {
		case "build-fail":
			if e.ImportPath == "" || builds[e.ImportPath] || len(builds) == failureLimit {
				s.Partial = true
				continue
			}
			builds[e.ImportPath] = true
			s.Builds++
		case "start", "run":
			open++
		case "pass", "skip", "fail":
			open--
			if open < 0 || e.Package == "" {
				s.Partial = true
			}
			if e.Action != "fail" || e.Package == "" {
				continue
			}
			if e.Test != "" {
				s.count(&s.Tests)
				if strings.Contains(e.Test, "/") {
					s.count(&s.Subtests)
				}
				if tests[e.Package] == 0 && len(tests) == failureLimit {
					s.Partial = true
					continue
				}
				tests[e.Package]++
				if tests[e.Package] == 2 {
					s.count(&s.Multi)
				}
				continue
			}
			s.count(&s.Packages)
			if e.FailedBuild != "" {
				s.count(&s.References)
				if !builds[e.FailedBuild] {
					s.Partial = true
				} else if references[e.FailedBuild] {
					s.count(&s.Shared)
				} else {
					references[e.FailedBuild] = true
				}
			}
		case "output", "build-output", "pause", "cont", "bench":
		default:
			s.Partial = true
		}
	}
	s.Partial = s.Partial || open != 0 || len(builds) != len(references)
	return s
}
