package checkrun

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"forge/internal/ferr"
	"forge/internal/tool"
)

// CoverageScope comes only from a trusted produce row, never from a planned task.
type CoverageScope struct {
	TaskID string
	Files  []string
}

var taskIDPattern = regexp.MustCompile(`^task-[0-9a-f]{32}$`)

func validFile(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, "\\:\x00\t\r\n") && strings.TrimSpace(path) == path
}

// Valid requires the exact persisted task ID format and unambiguous relative paths.
func (s *CoverageScope) Valid() bool {
	if s == nil || !taskIDPattern.MatchString(s.TaskID) || len(s.Files) == 0 {
		return false
	}
	seen := make(map[string]bool)
	for _, file := range s.Files {
		if !validFile(file) || seen[file] {
			return false
		}
		seen[file] = true
	}
	return true
}

func (s *CoverageScope) clone() *CoverageScope {
	if s == nil {
		return nil
	}
	return &CoverageScope{TaskID: s.TaskID, Files: slices.Clone(s.Files)}
}

func sameScope(a, b *CoverageScope) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.TaskID == b.TaskID && slices.Equal(a.Files, b.Files)
}

// Required selects the same task-specific gates at dispatch and settlement.
func Required(catalog, task []Definition, taskID string) ([]Definition, error) {
	var active []Definition
	for _, check := range catalog {
		if check.Coverage != nil {
			if !check.Coverage.Valid() {
				return nil, ferr.Lifecycle("checks", "invalid coverage scope")
			}
			if check.Coverage.TaskID != taskID {
				continue
			}
		}
		active = append(active, check)
	}
	for _, check := range task {
		if check.Coverage != nil {
			return nil, ferr.Lifecycle("checks", "coverage requires a trusted catalog")
		}
	}
	return Union(active, task)
}

type statementCount struct{ Covered, Total uint64 }

// Baseline keeps the measured scope and original command private across repairs.
type Baseline struct {
	attempt string
	check   Definition
	before  []statementCount
}

// StartCoverage takes the pre-edit measurement through the authorized runner.
func StartCoverage(ctx context.Context, rt tool.Runtime, attempt string, check Definition) *Baseline {
	if attempt == "" || !check.Coverage.Valid() {
		return nil
	}
	check = check.clone()
	before := measure(ctx, rt, check)
	if before == nil {
		return nil
	}
	return &Baseline{attempt, check, before}
}

func measure(ctx context.Context, rt tool.Runtime, check Definition) []statementCount {
	if ctx.Err() != nil {
		return nil
	}
	res, ran, err := execute(ctx, rt, check)
	if !ran || err != nil || ctx.Err() != nil || res.ExitCode != 0 || res.StdoutTruncated || res.StderrTruncated || len(res.Stdout) > 1<<20 {
		return nil
	}
	counts := make(map[string]statementCount)
	for line := range strings.Lines(res.Stdout) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(fields) != 3 || !validFile(fields[0]) {
			return nil
		}
		if _, duplicate := counts[fields[0]]; duplicate {
			return nil
		}
		covered, e1 := strconv.ParseUint(fields[1], 10, 32)
		total, e2 := strconv.ParseUint(fields[2], 10, 32)
		if e1 != nil || e2 != nil || covered > total {
			return nil
		}
		counts[fields[0]] = statementCount{covered, total}
	}
	selected := make([]statementCount, len(check.Coverage.Files))
	for i, path := range check.Coverage.Files {
		count := counts[path]
		if count.Total == 0 {
			return nil
		}
		selected[i] = count
	}
	return selected
}

// Compare issues a pass only for a strict aggregate gain with stable per-file denominators.
func (b *Baseline) Compare(ctx context.Context, rt tool.Runtime) Result {
	after := measure(ctx, rt, b.check)
	if after == nil {
		return Result{Content: "coverage candidate unavailable"}
	}
	var beforeHits, afterHits, total uint64
	for i, old := range b.before {
		if old.Total != after[i].Total {
			return Result{Content: "coverage totals changed"}
		}
		total += old.Total
		beforeHits += old.Covered
		afterHits += after[i].Covered
	}
	content := fmt.Sprintf("%s claimed coverage %d/%d to %d/%d statements", b.check.Name, beforeHits, total, afterHits, total)
	// Hash the ordered samples and scope without persisting raw output or command arguments.
	raw, _ := json.Marshal([]any{b.attempt, b.check.Name, b.check.Command, b.check.Hosts, b.check.Coverage, b.before, after})
	uri := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	r := Result{Ran: true, Content: content, URI: uri}
	if afterHits > beforeHits && ctx.Err() == nil {
		r.Passed = true
		r.Pass = &Pass{attemptID: b.attempt, check: b.check, content: content, uri: uri}
	}
	return r
}
