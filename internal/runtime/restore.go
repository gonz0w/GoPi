package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"forge/internal/authz"
	"forge/internal/event"
	"forge/internal/fsx"
	"forge/internal/id"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/tool"
)

// Only the process that observed the commit can mint a restoration plan.
// There is no model tool or serialized capability for this operation.
type restoreCheckpoint struct {
	info    os.FileInfo
	attempt string
	gated   bool
}
type RestorePlan struct {
	ev event.Event
	cp *restoreCheckpoint
}

func (rt *Runtime) restoreAttempt(ctx context.Context, viewer, session, run string) string {
	svc, err := rt.planningService(ctx)
	if err != nil {
		return ""
	}
	action, err := svc.NextAction(ctx, planning.Actor{AgentID: viewer, SessionID: session, RunID: run})
	if err != nil || action.Kind != planning.ActionSettleAttempt {
		return ""
	}
	return action.AttemptID
}

func (t *toolRuntime) restoreCheckpoint(ctx context.Context, c Change) *restoreCheckpoint {
	if c.Kind != "edit" || c.Before == "" || c.Before == c.After || c.From != "" || c.State != "committed" || ctx.Err() != nil {
		return nil
	}
	for _, xy := range []string{c.Prior, c.Current} {
		if xy == "AA" || xy == "DD" || strings.Contains(xy, "U") {
			return nil
		}
	}
	for _, part := range strings.Split(c.Path, "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".forge") {
			return nil
		}
	}
	if t.agent.LifecycleGated {
		p, ok := authz.PrincipalFrom(ctx)
		if !ok || p.Human || p.RunID != t.runID || p.SessionID != t.sessionID || p.AgentID != t.agent.Name || t.changes.attempt == "" {
			return nil
		}
	}
	info := restoreInfo(t.Workspace(), c.Path)
	if info == nil {
		return nil
	}
	return &restoreCheckpoint{info: info, attempt: t.changes.attempt, gated: t.agent.LifecycleGated}
}

func restoreInfo(ws, path string) os.FileInfo {
	full, err := fsx.AbsJoin(ws, path)
	if err != nil {
		return nil
	}
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 {
		return nil
	}
	return info
}

func (rt *Runtime) checkpointFor(ev event.Event, c Change) *restoreCheckpoint {
	rt.baselines.mu.Lock()
	defer rt.baselines.mu.Unlock()
	for _, e := range rt.baselines.entries {
		if e.id == ev.ID && e.session == ev.SessionID && e.run == ev.RunID && e.change == c {
			return e.checkpoint
		}
	}
	return nil
}

func (rt *Runtime) PrepareRestore(ctx context.Context, viewer, session string, ev event.Event) *RestorePlan {
	c, ok := ChangeFromEvent(ev)
	if !ok || c.Producer != viewer || ev.SessionID != session || session == "" || ev.ConversationSessionID != "" {
		return nil
	}
	cp := rt.checkpointFor(ev, c)
	if cp == nil {
		return nil
	}
	plan := &RestorePlan{ev: ev, cp: cp}
	if _, _, ok := rt.restoreInput(ctx, viewer, session, plan); !ok {
		return nil
	}
	return plan
}

func (rt *Runtime) restoreInput(ctx context.Context, viewer, session string, plan *RestorePlan) (Change, string, bool) {
	if plan == nil || plan.cp == nil || plan.ev.SessionID != session || ctx.Err() != nil {
		return Change{}, "", false
	}
	ev, cp := plan.ev, plan.cp
	c, ok := ChangeFromEvent(ev)
	if !ok || c.Producer != viewer || rt.checkpointFor(ev, c) != cp {
		return Change{}, "", false
	}
	before, _, state := rt.ReadChange(ctx, viewer, ev)
	if state != "available" || tool.Written(c.Path, []byte(before)).Digest != c.Before {
		return Change{}, "", false
	}
	ag, err := rt.Agents.Get(viewer)
	if err != nil || ag.LifecycleGated != cp.gated {
		return Change{}, "", false
	}
	allowed := false
	for _, v := range rt.Tools.Resolve(ag.Tools) {
		if v.Name() == "files.write" {
			allowed = true
			break
		}
	}
	req := policy.Request{AgentID: viewer, Policy: ag.Policy, ToolID: "files.write", SessionID: session, RunID: ev.RunID}
	if !allowed || !rt.Policies.Evaluate(req).Allowed || rt.Policies.CheckPath(ag.Policy, c.Path, "write") != nil {
		return Change{}, "", false
	}
	if cp.gated {
		owner := authz.WithPrincipal(ctx, authz.Principal{AgentID: viewer, SessionID: session, RunID: ev.RunID})
		if rt.authorizeLifecycleTool(owner, ag, "files.write") != nil || cp.attempt == "" || rt.restoreAttempt(owner, viewer, session, ev.RunID) != cp.attempt {
			return Change{}, "", false
		}
	}
	info := restoreInfo(rt.Cfg.Runtime.Workspace, c.Path)
	if info == nil || !os.SameFile(info, cp.info) || info.Mode() != cp.info.Mode() || !info.ModTime().Equal(cp.info.ModTime()) || info.Size() != cp.info.Size() {
		return Change{}, "", false
	}
	return c, before, true
}

const restoreDenied = "Restore blocked. Check the file, checkpoint and permissions."
const restoreFailed = "Restore failed before replacement. Check the workspace."
const restoreUncertain = "Replacement may have completed. Check the file before retrying."

// ConfirmRestore revalidates after staging, before the only visible mutation.
// Resolve temporary and target names relative to the same open parent.
func (rt *Runtime) ConfirmRestore(ctx context.Context, viewer, session string, plan *RestorePlan) (bool, string) {
	rt.baselines.restore.Lock()
	defer rt.baselines.restore.Unlock()
	c, before, ok := rt.restoreInput(ctx, viewer, session, plan)
	if !ok {
		return false, restoreDenied
	}
	ws := rt.Cfg.Runtime.Workspace
	root, err := os.OpenRoot(ws)
	if err != nil {
		return false, restoreFailed
	}
	defer root.Close()
	dir, err := root.OpenRoot(filepath.Dir(c.Path))
	if err != nil {
		return false, restoreFailed
	}
	defer dir.Close()
	name := filepath.Base(c.Path)
	temp := ".forge-restore-" + id.NewLong()
	f, err := dir.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, restoreFailed
	}
	pending := true
	defer func() {
		if pending {
			_ = dir.Remove(temp)
		}
	}()
	_, err = f.WriteString(before)
	if err == nil {
		err = f.Chmod(plan.cp.info.Mode().Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	staged, statErr := f.Stat()
	if closeErr := f.Close(); err != nil || statErr != nil || closeErr != nil {
		return false, restoreFailed
	}
	if _, _, ok = rt.restoreInput(ctx, viewer, session, plan); !ok {
		return false, restoreDenied
	}
	target, err := dir.Lstat(name)
	if err != nil || !os.SameFile(plan.cp.info, target) || target.Mode() != plan.cp.info.Mode() || !target.ModTime().Equal(plan.cp.info.ModTime()) || target.Size() != plan.cp.info.Size() {
		return false, restoreDenied
	}
	current, err := dir.Lstat(temp)
	if err != nil || !os.SameFile(staged, current) || current.Size() != staged.Size() || !current.ModTime().Equal(staged.ModTime()) || current.Mode() != staged.Mode() || rt.checkpointFor(plan.ev, c) != plan.cp || ctx.Err() != nil {
		return false, restoreDenied
	}
	if err = dir.Rename(temp, name); err != nil {
		return false, restoreFailed
	}
	pending = false
	rt.baselines.mu.Lock()
	for i := range rt.baselines.entries {
		if rt.baselines.entries[i].checkpoint == plan.cp {
			rt.baselines.entries[i].checkpoint = nil
		}
	}
	rt.baselines.mu.Unlock()
	if rt.Intel != nil {
		_ = rt.Intel.MarkDirty(filepath.Join(ws, c.Path))
	}
	parent, err := dir.Open(".")
	if err != nil {
		return false, restoreUncertain
	}
	syncErr := parent.Sync()
	if err = parent.Close(); err != nil || syncErr != nil {
		return false, restoreUncertain
	}
	if !rt.artifactAccess(viewer, c.Path) {
		return false, restoreUncertain
	}
	data, state := rt.readCurrent(ctx, c.Path, baselineBytes)
	if state != "available" || tool.Written(c.Path, data).Digest != c.Before {
		return false, restoreUncertain
	}
	return true, "Restored the reviewed file. Forge left the index intact."
}
