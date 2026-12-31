package codevium

import (
	"encoding/json"
	"strings"

	"forge/internal/sandbox"
)

const failureLimit = 32

type failureSummary struct {
	Tests       int          `json:"tests"`
	Subtests    int          `json:"subtests"`
	Multi       int          `json:"multi_test_packages"`
	Packages    int          `json:"packages"`
	Builds      int          `json:"builds"`
	References  int          `json:"build_references"`
	Shared      int          `json:"shared_references"`
	Partial     bool         `json:"partial"`
	Tree        *failureTree `json:"test_tree,omitempty"`
	TreeOmitted string       `json:"test_tree_omitted,omitempty"`
}

type failureTree struct {
	Leaves    int `json:"leaves"`
	Ancestors int `json:"ancestors"`
}

type testKey struct{ pkg, name string }

// Package roots use the empty name. A true value marks an open node
// with a failed child. This describes event structure only. A parent
// can fail silently in addition to its child's failure.
type branchTracker struct {
	open    map[testKey]bool
	failed  map[testKey]bool
	counts  failureTree
	limited bool
}

func (b *branchTracker) observe(action, pkg, name string) bool {
	k := testKey{pkg, name}
	childFailed, active := b.open[k]
	if pkg == "" || b.failed[k] {
		return false
	}
	parent := testKey{pkg: pkg}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		parent.name = name[:i]
		// A single t.Run label can contain a path or URL. Track its
		// lifetime under an active root, but never guess a failed edge.
		root, _, _ := strings.Cut(name, "/")
		if _, ok := b.open[testKey{pkg, root}]; root == "" || !ok {
			return false
		}
		if _, ok := b.open[parent]; action == "fail" && (!ok || i == len(name)-1) {
			return false
		}
	} else if _, ok := b.open[parent]; name != "" && !ok {
		return false
	}
	// A matching parent must already be open when its child starts
	// and remain open until the child finishes.
	prefix := name + "/"
	for other := range b.open {
		if other.pkg == pkg && other != k && (name == "" || strings.HasPrefix(other.name, prefix)) {
			return false
		}
	}
	switch action {
	case "start", "run":
		if len(b.open) >= 2*failureLimit {
			b.limited = true
			return false
		}
		if active || (action == "start") != (name == "") {
			return false
		}
		b.open[k] = false
	case "pass", "skip", "fail":
		if !active || (childFailed && action != "fail") {
			return false
		}
		delete(b.open, k)
		if action == "fail" {
			if len(b.failed) >= 2*failureLimit {
				b.limited = true
				return false
			}
			b.failed[k] = true
			if name != "" {
				b.open[parent] = true
				if childFailed {
					b.counts.Ancestors++
				} else {
					b.counts.Leaves++
				}
			}
		}
	}
	return true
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
	branches := branchTracker{open: make(map[testKey]bool), failed: make(map[testKey]bool)}
	valid := true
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
			valid = valid && branches.observe(e.Action, e.Package, e.Test)
			open++
		case "pass", "skip", "fail":
			valid = valid && branches.observe(e.Action, e.Package, e.Test)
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
	if s.Tests == 0 {
		return s
	}
	switch {
	case s.Partial:
		s.TreeOmitted = "partial"
	case branches.limited:
		s.TreeOmitted = "limit"
	case !valid || len(branches.open) != 0:
		s.TreeOmitted = "sequence"
	default:
		counts := branches.counts
		s.Tree = &counts
	}
	return s
}
