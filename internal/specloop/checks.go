package specloop

import (
	"context"
	"io/fs"
	"regexp"
	"strconv"
	"strings"

	"forge/internal/checkrun"
	"forge/internal/planning"
	"forge/internal/tool"
)

type Location struct {
	Path string
	Line int
}

var sourceLine = regexp.MustCompile(`(?m)^[ \t]*(?:\./)?([a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)*\.[a-zA-Z0-9]+):([1-9][0-9]{0,8})(?:[: \t]|\r?$)`)

func failureLocation(output string) Location {
	for _, m := range sourceLine.FindAllStringSubmatch(output, 32) {
		if len(m[1]) <= 512 && fs.ValidPath(m[1]) {
			line, _ := strconv.Atoi(m[2])
			return Location{Path: m[1], Line: line}
		}
	}
	return Location{}
}

type Report struct {
	Counts   tool.CheckSummary `json:"-"`
	Failure  Location
	AllRan   bool
	AllPass  bool
	Evidence []planning.Evidence
	failures []checkFailure
}

type checkFailure struct {
	name, hash string
}

func RunChecks(ctx context.Context, rt tool.Runtime, checks []planning.PlannedCheck) Report {
	return runChecks(ctx, rt, "", checks)
}

func runChecks(ctx context.Context, rt tool.Runtime, attemptID string, checks []planning.PlannedCheck) Report {
	report := Report{AllRan: true, AllPass: true}
	if len(checks) == 0 {
		return Report{}
	}
	for i, check := range checks {
		if ctx.Err() != nil {
			report.Counts.Cancelled = true
			report.AllRan, report.AllPass = false, false
			return report
		}
		r := checkrun.Run(ctx, rt, attemptID, check)
		ev := planning.Evidence{Kind: "check", Content: r.Content, URI: r.URI, Pass: r.Pass}
		report.Evidence = append(report.Evidence, ev)
		switch {
		case ctx.Err() != nil:
			report.Counts.Cancelled = true
			report.AllRan, report.AllPass = false, false
			return report
		case !r.Ran:
			report.Counts.Skipped++
		case r.Passed:
			report.Counts.Passed++
		default:
			report.Counts.Failed++
			if report.Counts.FirstFailure == 0 {
				report.Counts.FirstFailure = i + 1
				report.Counts.Name = check.Name
			}
		}
		if !r.Ran {
			report.AllRan = false
			report.AllPass = false
			continue
		}
		if !r.Passed {
			if report.Failure.Line == 0 {
				_, output, _ := strings.Cut(strings.TrimPrefix(ev.Content, check.Name), "\n")
				report.Failure = failureLocation(output)
			}
			report.AllPass = false
			if r.Failure != "" {
				report.failures = append(report.failures, checkFailure{name: check.Name, hash: r.Failure})
			}
		}
	}
	if !report.AllRan {
		report.AllPass = false
	}
	return report
}
