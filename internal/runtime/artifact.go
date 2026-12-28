package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"forge/internal/event"
	"forge/internal/fsx"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/tool"
	"forge/internal/tool/lifecycle"
)

// Artifact describes an observed output. It grants no access and carries no file bytes.
type Artifact struct {
	Checks    *tool.CheckSummary `json:"checks,omitempty"`
	Decision  *DecisionDetail    `json:"decision,omitempty"`
	Kind      string             `json:"kind"`
	Status    string             `json:"status"`
	Reference string             `json:"reference"`
	Workspace string             `json:"workspace"`
	Producer  string             `json:"producer"`
	Digest    string             `json:"digest,omitempty"`
	Evidence  int                `json:"evidence,omitempty"`
}

// DecisionDetail retains the rationale and a bounded sample of references.
// Evidence contents, command output and URIs stay outside the receipt.
type DecisionDetail struct {
	Target string         `json:"target"`
	Reason string         `json:"reason,omitempty"`
	Links  []EvidenceLink `json:"links,omitempty"`
}

type EvidenceLink struct {
	ID        string `json:"id,omitempty"`
	Attempt   string `json:"attempt,omitempty"`
	Criterion string `json:"criterion,omitempty"`
}

func linkID(s string) string {
	if len(s) > 96 || !safeReference(s) || strings.IndexFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_.", r)
	}) >= 0 {
		return ""
	}
	return s
}

func decisionDetail(target, notes string, records []planning.Evidence) *DecisionDetail {
	if linkID(target) == "" {
		return nil
	}
	d := &DecisionDetail{Target: target}
	reason := strings.TrimSpace(event.SanitizeProse(notes))
	if len(reason) <= 240 && !strings.Contains(reason, "://") {
		d.Reason = reason
	}
	for _, e := range records {
		l := EvidenceLink{linkID(e.ID), linkID(e.AttemptID), linkID(e.AcceptanceCriterionID)}
		if l != (EvidenceLink{}) {
			d.Links = append(d.Links, l)
		}
		if len(d.Links) == 4 {
			break
		}
	}
	return d
}

func checkStatus(c tool.CheckSummary, n int) string {
	if linkID(c.Name) != c.Name || c.Failed == 0 && c.Name != "" {
		return ""
	}
	if n < 0 || n > 1000000 || c.Passed < 0 || c.Passed > n || c.Failed < 0 || c.Failed > n || c.Skipped < 0 || c.Skipped > n || c.FirstFailure < 0 || c.FirstFailure > n || (c.Failed == 0) != (c.FirstFailure == 0) {
		return ""
	}
	total := c.Passed + c.Failed + c.Skipped
	switch {
	case total > n:
		return ""
	case c.Cancelled:
		return "cancelled"
	case total != n:
		return ""
	case n == 0 || c.Skipped == n:
		return "skipped"
	case c.Skipped > 0:
		return "partial"
	case c.Failed > 0:
		return "failed"
	default:
		return "verified"
	}
}

func (rt *Runtime) LocalArtifact(a Artifact) bool {
	return a.Workspace != "" && a.Workspace == workspaceID(rt.Cfg.Runtime.Workspace)
}

func workspaceID(ws string) string {
	abs, err := filepath.Abs(ws)
	if err != nil || ws == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(abs)))
}

func safeReference(s string) bool {
	return s != "" && len(s) <= 512 && s == strings.TrimSpace(s) && !strings.ContainsAny(s, ":\\") &&
		strings.IndexFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) || r == unicode.ReplacementChar }) < 0 && event.SanitizeText(s) == s
}

func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (a Artifact) valid() bool {
	if !safeReference(a.Reference) || !safeReference(a.Producer) || !validDigest(a.Workspace) || a.Evidence < 0 {
		return false
	}
	if a.Checks != nil && (a.Kind != "checks" || a.Status == "" || checkStatus(*a.Checks, a.Evidence) != a.Status) {
		return false
	}
	if d := a.Decision; d != nil {
		if (a.Kind != "verification" && a.Kind != "validation" && a.Kind != "attempt") || linkID(d.Target) == "" || len(d.Reason) > 240 || event.SanitizeProse(d.Reason) != d.Reason || strings.Contains(d.Reason, "://") || len(d.Links) > min(4, a.Evidence) {
			return false
		}
		for _, l := range d.Links {
			if linkID(l.ID) != l.ID || linkID(l.Attempt) != l.Attempt || linkID(l.Criterion) != l.Criterion {
				return false
			}
		}
	}
	switch a.Kind {
	case "file":
		return a.Status == "draft" && filepath.IsLocal(a.Reference) && filepath.Clean(a.Reference) == a.Reference && a.Reference != "." && validDigest(a.Digest)
	case "checks":
		return a.Checks != nil || (a.Evidence == 0 && a.Status == "missing") || (a.Evidence > 0 && (a.Status == "verified" || a.Status == "failed"))
	case "verification":
		return a.Status == "recorded" || a.Status == "failed"
	case "validation":
		return a.Status == "awaiting approval" || a.Status == "failed"
	case "research", "attempt":
		return a.Status == "draft"
	}
	return false
}

func ArtifactFromEvent(ev event.Event) (Artifact, bool) {
	var a Artifact
	if ev.Type != event.ArtifactRecorded || ev.Source != "runtime/artifact" || ev.ID == "" || len(ev.Data) > 4096 || json.Unmarshal(ev.Data, &a) != nil || !a.valid() {
		return Artifact{}, false
	}
	return a, true
}

// Only trusted tool result fields can describe outputs. Ignore model prose,
// command output, evidence URIs and any check report passed as input.
func (rt *Runtime) artifactReceipts(producer, name string, res tool.Result) []Artifact {
	if res.IsError {
		return nil
	}
	a := Artifact{Workspace: workspaceID(rt.Cfg.Runtime.Workspace), Producer: producer, Status: "draft"}
	switch name {
	case "files.write", "files.patch":
		var out []Artifact
		for _, r := range res.Written {
			path := r.Path
			if filepath.IsAbs(path) {
				var err error
				path, err = filepath.Rel(rt.Cfg.Runtime.Workspace, path)
				if err != nil {
					continue
				}
			}
			a.Kind, a.Reference, a.Digest = "file", filepath.Clean(path), r.Digest
			if a.valid() {
				out = append(out, a)
			}
		}
		return out
	case "lifecycle.checks":
		var data struct {
			Report lifecycle.CheckReport `json:"check_report"`
		}
		if json.Unmarshal(res.Data, &data) != nil {
			return nil
		}
		report := data.Report
		if (report.TaskID == "") == (report.MilestoneID == "") {
			return nil
		}
		a.Kind, a.Reference, a.Evidence = "checks", report.TaskID+report.MilestoneID, len(report.Evidence)
		switch {
		case res.Checks != nil && (res.Checks.Cancelled || report.Skipped || a.Evidence > 0):
			summary := *res.Checks
			summary.Name = linkID(summary.Name)
			a.Checks = &summary
			a.Status = checkStatus(*a.Checks, a.Evidence)
			if (!summary.Cancelled && report.Skipped != (a.Evidence == 0)) || (a.Status == "verified" && (!report.AllRan || !report.AllPass)) {
				return nil
			}
		case a.Evidence == 0:
			a.Status = "missing"
		default:
			return nil
		}
	case "lifecycle.verify":
		// A recorded task verdict is not proof that checks ran.
		var task planning.VerificationResult
		if json.Unmarshal(res.Data, &task) == nil && task.TaskID != "" {
			a.Kind, a.Reference, a.Evidence = "verification", task.ID, len(task.Evidence)
			a.Decision = decisionDetail(task.TaskID, task.Notes, task.Evidence)
			switch task.Verdict {
			case planning.VerdictPass:
				a.Status = "recorded"
			case planning.VerdictFail, planning.VerdictBlocked:
				a.Status = "failed"
			default:
				return nil
			}
			break
		}
		var v planning.MilestoneValidation
		if json.Unmarshal(res.Data, &v) != nil || v.MilestoneID == "" || !v.Current {
			return nil
		}
		a.Kind, a.Reference = "validation", v.ID
		a.Decision = decisionDetail(v.MilestoneID, v.Notes, nil)
		switch v.Verdict {
		case planning.VerdictPass:
			a.Status = "awaiting approval"
		case planning.VerdictFail, planning.VerdictBlocked:
			a.Status = "failed"
		default:
			return nil
		}
	case "lifecycle.research":
		var r planning.ResearchReport
		if json.Unmarshal(res.Data, &r) != nil {
			return nil
		}
		a.Kind, a.Reference = "research", r.ID
	case "lifecycle.task":
		var attempt planning.Attempt
		if json.Unmarshal(res.Data, &attempt) != nil || attempt.Settlement == nil {
			return nil
		}
		a.Kind, a.Reference = "attempt", attempt.ID
		a.Decision = decisionDetail(attempt.TaskID, "", nil)
	default:
		return nil
	}
	if !a.valid() {
		return nil
	}
	if a.Decision != nil {
		if raw, _ := json.Marshal(a); len(raw) > 4096 {
			a.Decision = nil
		}
	}
	return []Artifact{a}
}

func (rt *Runtime) artifactAccess(agentName, path string) bool {
	if rt.Agents == nil || rt.Policies == nil || rt.Tools == nil || agentName == "" {
		return false
	}
	ag, err := rt.Agents.Get(agentName)
	if err != nil {
		return false
	}
	for _, t := range rt.Tools.Resolve(ag.Tools) {
		if t.Name() == "files.read" {
			return rt.Policies.Evaluate(policy.Request{AgentID: ag.Name, ToolID: "files.read", Policy: ag.Policy}).Allowed &&
				rt.Policies.CheckPath(ag.Policy, path, "read") == nil
		}
	}
	return false
}

// ReadArtifact rechecks both principals and returns only matching current bytes.
func (rt *Runtime) ReadArtifact(ctx context.Context, viewer string, a Artifact) ([]byte, string) {
	const denied = "inaccessible"
	if ctx.Err() != nil || rt.Cfg == nil || !a.valid() || a.Kind != "file" {
		return nil, denied
	}
	ws := rt.Cfg.Runtime.Workspace
	if workspaceID(ws) != a.Workspace {
		return nil, "other workspace"
	}
	if !rt.artifactAccess(viewer, a.Reference) || !rt.artifactAccess(a.Producer, a.Reference) {
		return nil, denied
	}
	data, state := rt.readCurrent(ctx, a.Reference, 4<<20)
	if state != "available" {
		return nil, state
	}
	if tool.Written(a.Reference, data).Digest != a.Digest {
		return nil, "changed"
	}
	return data, "matches recorded digest"
}

// readCurrent requires prior workspace and read authorization by the caller.
func (rt *Runtime) readCurrent(ctx context.Context, ref string, capBytes int) ([]byte, string) {
	const denied = "inaccessible"
	ws := rt.Cfg.Runtime.Workspace
	path, err := fsx.AbsJoin(ws, ref)
	if err != nil {
		return nil, denied
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, "missing"
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, denied
	}
	limit := int64(min(capBytes, rt.Cfg.Tools.Files.MaxReadBytes))
	if limit <= 0 {
		return nil, denied
	}
	if info.Size() > limit {
		return nil, "too large"
	}
	root, err := os.OpenRoot(ws)
	if err != nil {
		return nil, denied
	}
	defer root.Close()
	f, err := root.OpenFile(ref, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, denied
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return nil, denied
	}
	data, err := io.ReadAll(io.LimitReader(artifactReader{ctx, f}, limit+1))
	if err != nil || ctx.Err() != nil {
		return nil, denied
	}
	if int64(len(data)) > limit {
		return nil, "too large"
	}
	current, err := root.Lstat(ref)
	if err != nil || !os.SameFile(opened, current) || !fsx.Within(ws, path) {
		return nil, denied
	}
	return data, "available"
}

// Check cancellation between chunks, including reads superseded by a new preview.
type artifactReader struct {
	ctx  context.Context
	file *os.File
}

func (r artifactReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(buf[:min(len(buf), 64<<10)])
}
