package codevium

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/format"
	"os"
	"path"
	"path/filepath"
	"strings"

	"forge/internal/sandbox"
)

// Only closed labels and bounded counts leave the worker. The package identity is local to
// one candidate and never selects an executable or supplies an argument.
type goChecks struct {
	Syntax    string          `json:"parse_format"`
	Selection string          `json:"selection"`
	Package   string          `json:"advisory_package"`
	Analyzer  string          `json:"extra_analyzer"`
	Required  string          `json:"required_full"`
	Reason    incompleteCheck `json:"incomplete_reason,omitempty"`
	Summary   *failureSummary `json:"failure_summary,omitempty"`
	pkg       string
}

func planGo(ctx context.Context, base string, a assignment, files map[string]bool, s Status) *goChecks {
	p := &goChecks{Syntax: "skipped", Selection: "uncertain", Package: "skipped", Analyzer: "skipped", Required: "skipped"}
	if m := currentAttempt(ctx); m != nil {
		m.Checks = p
	}
	if len(a.others) > 0 {
		p.Selection = "multiple_targets"
		return p
	}
	if ast.IsExported(a.name) {
		p.Selection = "shared_surface"
		return p
	}
	if !s.covers("go.mod") || !files["go.mod"] || files["go.work"] {
		return p
	}
	dir := path.Dir(a.file)
	for d := dir; d != "."; d = path.Dir(d) {
		if files[path.Join(d, "go.mod")] {
			return p
		}
	}
	raw, err := os.ReadFile(filepath.Join(base, "go.mod"))
	if err != nil {
		return p
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" && pathPattern.MatchString(fields[1]) && path.Clean(fields[1]) == fields[1] {
			p.pkg = path.Join(fields[1], dir)
			p.Selection = "affected_package"
			break
		}
	}
	return p
}

// The edit path only replaces function bodies. Check every changed file
// before running tests, without rewriting any surrounding baseline bytes.
func (p *goChecks) validate(dir string, a assignment) error {
	p.Syntax = "failed"
	for _, t := range append([]target{{a.file, a.name}}, a.others...) {
		src, err := os.ReadFile(filepath.Join(dir, t.file))
		if err != nil {
			return badSource
		}
		if _, err := format.Source(src); err != nil {
			return badEdit
		}
	}
	p.Syntax = "passed"
	return nil
}

var cachedResult = errors.New("isolated Go check returned cached evidence")

// Extract package observations from the same fresh gate. Only validated
// results may supply advisory evidence, never the reverse.
func (p *goChecks) observe(result sandbox.ExecutionResult, err error) {
	p.Reason = ""
	p.Summary = nil
	var failure failedTest
	switch {
	case errors.Is(err, cachedResult):
		p.Required = "cached"
	case err == nil:
		p.Required = "passed"
	case errors.As(err, &failure):
		p.Required = "failed"
	default:
		p.Required = "incomplete"
		p.Reason, _ = err.(incompleteCheck)
	}
	if p.Required == "failed" || p.Required == "incomplete" {
		p.Summary = summarizeFailures(result, p.Reason)
	}
	if p.pkg == "" {
		return
	}
	p.Package = "incomplete"
	if p.Required != "passed" && p.Required != "failed" {
		return
	}
	ran := false
	for line := range strings.SplitSeq(result.Stdout, "\n") {
		var e goEvent
		if json.Unmarshal([]byte(line), &e) != nil || e.Package != p.pkg {
			continue
		}
		if e.Test != "" {
			ran = ran || e.Action == "pass"
			continue
		}
		switch e.Action {
		case "fail":
			p.Package = "failed"
		case "skip":
			p.Package = "skipped"
		case "pass":
			p.Package = "skipped"
			if ran {
				p.Package = "passed"
			}
		}
	}
}
