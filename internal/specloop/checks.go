package specloop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"forge/internal/planning"
	"forge/internal/tool"
)

const checkOutputLimit = 8 << 10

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
	Counts        tool.CheckSummary `json:"-"`
	Failure       Location
	AllRan        bool
	AllPass       bool
	Evidence      []planning.Evidence
	FailingHashes []string
}

var (
	rfcLikeTimestamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?`)
	durationToken    = regexp.MustCompile(`\b\d+(?:\.\d+)?s\b`)
	whitespaceSeq    = regexp.MustCompile(`\s+`)
)

func RunChecks(ctx context.Context, rt tool.Runtime, checks []planning.PlannedCheck) Report {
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
		ev, ran, pass, hash := runNamedCheck(ctx, rt, check)
		report.Evidence = append(report.Evidence, ev)
		switch {
		case ctx.Err() != nil:
			report.Counts.Cancelled = true
			report.AllRan, report.AllPass = false, false
			return report
		case !ran:
			report.Counts.Skipped++
		case pass:
			report.Counts.Passed++
		default:
			report.Counts.Failed++
			if report.Counts.FirstFailure == 0 {
				report.Counts.FirstFailure = i + 1
				report.Counts.Name = check.Name
			}
		}
		if !ran {
			report.AllRan = false
			report.AllPass = false
			continue
		}
		if !pass {
			if report.Failure.Line == 0 {
				_, output, _ := strings.Cut(strings.TrimPrefix(ev.Content, check.Name), "\n")
				report.Failure = failureLocation(output)
			}
			report.AllPass = false
			if hash != "" {
				report.FailingHashes = append(report.FailingHashes, hash)
			}
		}
	}
	if !report.AllRan {
		report.AllPass = false
	}
	return report
}

func runNamedCheck(ctx context.Context, rt tool.Runtime, check planning.PlannedCheck) (planning.Evidence, bool, bool, string) {
	if len(check.Command) == 0 {
		return checkEvidence(check.Name, 1, "empty command"), false, false, ""
	}
	if err := rt.AllowCommand(strings.Join(check.Command, " ")); err != nil {
		return checkEvidence(check.Name, 1, err.Error()), false, false, ""
	}
	for _, host := range check.Hosts {
		if err := rt.AllowNetwork(host); err != nil {
			return checkEvidence(check.Name, 1, err.Error()), false, false, ""
		}
	}
	if _, err := exec.LookPath(check.Command[0]); err != nil {
		return checkEvidence(check.Name, 1, err.Error()), false, false, ""
	}
	res, err := rt.Run(ctx, append([]string(nil), check.Command...), tool.ExecOpts{WorkDir: rt.Workspace()})
	if errors.Is(err, exec.ErrNotFound) {
		return checkEvidence(check.Name, 1, err.Error()), false, false, ""
	}
	out := combinedOutput(res)
	exit := res.ExitCode
	if err != nil {
		if exit == 0 {
			exit = 1
		}
		if out == "" {
			out = err.Error()
		}
	}
	ev := checkEvidence(check.Name, exit, out)
	if err != nil || exit != 0 {
		return ev, true, false, failingHash(check.Name, exit, out)
	}
	return ev, true, true, ""
}

func normalizeOutput(s string) string {
	s = strings.TrimSpace(s)
	s = rfcLikeTimestamp.ReplaceAllString(s, " ")
	s = durationToken.ReplaceAllString(s, " ")
	s = whitespaceSeq.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func failingHash(name string, exit int, out string) string {
	payload := name + "\x00" + strconv.Itoa(exit) + "\x00" + normalizeOutput(out)
	sum := sha256.Sum256([]byte(payload))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func checkEvidence(name string, exit int, out string) planning.Evidence {
	out = truncate(out, checkOutputLimit)
	content := name + " exit " + strconv.Itoa(exit) + "\n" + out
	return planning.Evidence{
		Kind:    "check",
		Content: content,
		URI:     failingHash(name, exit, out),
	}
}

func combinedOutput(res tool.ExecResult) string {
	switch {
	case res.Stdout == "":
		return res.Stderr
	case res.Stderr == "":
		return res.Stdout
	default:
		return res.Stdout + "\n" + res.Stderr
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
