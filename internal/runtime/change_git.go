package runtime

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"forge/internal/policy"
	"forge/internal/tool"
)

type gitEntry struct{ xy, from string }

func validLabel(s string) bool {
	return s == "unavailable" || s == "unlisted" || (len(s) == 2 && strings.Trim(s, " MADRCUT?!") == "")
}

func gitLabel(m map[string]gitEntry, path string) string {
	if m == nil {
		return "unavailable"
	}
	if e, ok := m[path]; ok {
		return e.xy
	}
	return "unlisted"
}

// Never publish raw status output. The process can consult repository config,
// so require project command trust in addition to normal tool and sandbox gates.
func (t *toolRuntime) gitState(ctx context.Context) map[string]gitEntry {
	trust := t.rt.Cfg.Security.TrustProjectCommands
	if trust == nil || !*trust || t.rt.Sandboxes == nil || t.rt.Tools == nil {
		return nil
	}
	if fi, err := os.Lstat(filepath.Join(t.Workspace(), ".git")); err != nil || !fi.IsDir() {
		return nil
	}
	allowed := false
	for _, v := range t.rt.Tools.Resolve(t.agent.Tools) {
		if v.Name() == "git.status" {
			allowed = true
			break
		}
	}
	cmd := []string{"git", "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all"}
	if !allowed || !t.rt.Policies.Evaluate(policy.Request{AgentID: t.agent.Name, ToolID: "git.status", Policy: t.agent.Policy, SessionID: t.sessionID, RunID: t.runID}).Allowed ||
		t.rt.authorizeLifecycleTool(ctx, t.agent, "git.status") != nil || t.AllowCommand("git status") != nil || t.AllowCommand(strings.Join(cmd, " ")) != nil {
		return nil
	}
	runner, _, err := t.sandboxRunner()
	if err != nil {
		return nil
	}
	res, err := runner.Run(ctx, cmd, tool.ExecOpts{Timeout: 2 * time.Second, MaxOutputBytes: 64 << 10})
	if err != nil || res.ExitCode != 0 || res.StdoutTruncated || res.StderrTruncated || res.Stderr != "" || len(res.Stdout) > 64<<10 {
		return nil
	}
	return parseStatus(res.Stdout, t.reference)
}

func parseStatus(raw string, authorize func(string) string) map[string]gitEntry {
	entries := map[string]gitEntry{}
	for n := 0; raw != ""; n++ {
		record, rest, ok := strings.Cut(raw, "\x00")
		if !ok || n >= 256 || len(record) < 4 || record[2] != ' ' || !validLabel(record[:2]) {
			return nil
		}
		raw = rest
		e := gitEntry{xy: record[:2]}
		if strings.ContainsAny(e.xy, "RC") {
			e.from, raw, ok = strings.Cut(raw, "\x00")
			if !ok {
				return nil
			}
			if !localReference(e.from) || authorize(e.from) != e.from {
				continue
			}
		}
		p := record[3:]
		if localReference(p) && authorize(p) == p {
			entries[p] = e
		}
	}
	return entries
}

func changedPaths(before, after map[string]gitEntry) []string {
	var out []string
	for p, v := range after {
		if before[p] != v {
			out = append(out, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}
