package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"forge/internal/agent"
	"forge/internal/authz"
	"forge/internal/codeintel"
	"forge/internal/config"
	"forge/internal/connect"
	"forge/internal/event"
	"forge/internal/execution"
	"forge/internal/ferr"
	"forge/internal/fsx"
	"forge/internal/graph"
	"forge/internal/hooks"
	"forge/internal/id"
	"forge/internal/knowledge"
	"forge/internal/model"
	"forge/internal/pack"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/project"
	"forge/internal/provider/mtplx"
	"forge/internal/provider/openai"
	"forge/internal/sandbox"
	"forge/internal/session"
	"forge/internal/specloop"
	"forge/internal/store"
	"forge/internal/tool"
	"forge/internal/tool/compose"
	"forge/internal/tool/files"
	"forge/internal/tool/git"
	"forge/internal/tool/lifecycle"
	toolmcp "forge/internal/tool/mcp"
	"forge/internal/tool/shell"
	"forge/internal/tool/web"
)

type Runtime struct {
	baselines    baselineCache
	Cfg          *config.Config
	Events       *event.Bus
	Store        store.Store
	Sessions     *session.Manager
	Models       *model.Registry
	Agents       *agent.Registry
	Tools        *tool.Registry
	Policies     *policy.Engine
	Sandboxes    *sandbox.Registry
	Host         execution.Runner
	Graphs       *graph.Executor
	Connect      *connect.Manager
	Packs        *pack.Registry
	Intel        *codeintel.Catalog
	Hooks        *hooks.Catalog
	Checks       *specloop.Catalog
	Planning     *planning.Service
	Knowledge    *knowledge.Store
	sideMu       sync.Mutex
	sessionMu    sync.Mutex
	sessionLocks map[string]*sync.Mutex
	planningMu   sync.Mutex
	knowledgeMu  sync.Mutex
	persistUnsub func()
	persistWG    sync.WaitGroup
	persistMu    sync.Mutex
	persistErr   error
	tokenCountMu sync.Mutex
	tokenCounts  map[string]int

	skillEvidence skillEvidence
}

const repositoryContextKey = "repository_context"
const repositoryContextMetadataKey = "repository_context.v1"

func New(cfg *config.Config) (*Runtime, error) {
	slog.Info("initializing runtime", "workspace", cfg.Runtime.Workspace)
	bus := event.NewBus()
	st, err := openStore(cfg)
	if err != nil {
		return nil, err
	}
	executable, _ := os.Executable()
	if err := pack.InstallStock(stockPackRoots(cfg.Runtime.Workspace, executable)...); err != nil {
		slog.Warn("install stock packs", "error", err)
	}
	packs, packErr := pack.Load(pack.DefaultDirs()...)
	if packErr != nil {
		slog.Warn("load packs", "error", packErr)
	}
	if packs == nil {
		packs, packErr = pack.Load()
		if packErr != nil {
			slog.Warn("load fallback packs", "error", packErr)
		}
	}
	if packs != nil {
		if err := validatePackPaths(cfg.Runtime.Workspace, packs); err != nil {
			_ = st.Close()
			return nil, err
		}
		packs.MergeInto(cfg)
	}
	if err := config.Validate(cfg); err != nil {
		_ = st.Close()
		return nil, err
	}
	rt := &Runtime{
		Cfg:          cfg,
		Events:       bus,
		Store:        st,
		Sessions:     session.NewManager(st),
		Models:       model.NewRegistry(),
		Agents:       agent.NewRegistry(),
		Tools:        tool.NewRegistry(),
		Policies:     policy.New(cfg.Policies, cfg.Runtime.Workspace),
		Sandboxes:    sandbox.NewRegistry(),
		Host:         execution.NewHost(cfg.Runtime.Workspace),
		Packs:        packs,
		sessionLocks: map[string]*sync.Mutex{},
		tokenCounts:  map[string]int{},
	}
	if err := rt.loadModels(); err != nil {
		_ = st.Close()
		return nil, err
	}
	for name, a := range cfg.Agents {
		rt.Agents.Register(agent.FromConfig(name, a))
	}
	if err := rt.initConnect(); err != nil {
		_ = st.Close()
		return nil, err
	}
	trustProjectCommands := cfg.Security.TrustProjectCommands != nil && *cfg.Security.TrustProjectCommands
	rt.Intel = codeintel.LoadTrustedWithRunner(cfg.Runtime.Workspace, trustProjectCommands, rt.Host)
	if cfg.Tools.CodeIntel.Enabled == nil || *cfg.Tools.CodeIntel.Enabled {
		indexPath := cfg.Tools.CodeIntel.Path
		if indexPath != "" && !filepath.IsAbs(indexPath) {
			indexPath = filepath.Join(cfg.Runtime.Workspace, indexPath)
		}
		if err := rt.Intel.OpenIndex(context.Background(), codeintel.IndexOptions{Path: indexPath, MaxFileBytes: cfg.Tools.CodeIntel.MaxFileBytes}); err != nil {
			slog.Warn("open code index", "workspace", cfg.Runtime.Workspace, "error", err)
		}
	}
	if !trustProjectCommands {
		slog.Debug("project command configuration disabled", "workspace", cfg.Runtime.Workspace)
	}
	rt.Hooks = hooks.LoadWithRunner(cfg.Runtime.Workspace, rt.Intel, rt.Host)
	var packDirs []string
	if rt.Packs != nil {
		packDirs = rt.Packs.PackDirs()
	}
	home, _ := os.UserHomeDir()
	checks, err := specloop.Load(specloop.LoadOptions{
		PackDirs:             packDirs,
		Home:                 home,
		Workspace:            cfg.Runtime.Workspace,
		TrustProjectCommands: trustProjectCommands,
	})
	if err != nil {
		_ = rt.Intel.Close()
		_ = st.Close()
		return nil, err
	}
	rt.Checks = checks
	files.Register(rt.Tools, files.Options{
		MaxReadBytes: cfg.Tools.Files.MaxReadBytes,
		MaxMatches:   cfg.Tools.Files.Search.MaxMatches,
		MaxFileBytes: cfg.Tools.Files.Search.MaxFileBytes,
		Exclude:      cfg.Tools.Files.Search.Exclude,
		Index:        rt.Intel,
	})
	shell.Register(rt.Tools)
	git.Register(rt.Tools)
	codeintel.Register(rt.Tools, rt.Intel)
	lifecycle.Register(rt.Tools, rt.planningService, rt.Checks)
	lifecycle.RegisterLoop(rt.Tools, rt.planningService, specloop.Coordinator{RunExecutor: rt.runNamedAgent, Catalog: rt.Checks})
	web.Register(rt.Tools)
	toolmcp.Register(rt.Tools, cfg.Tools.MCP)
	rt.Tools.RegisterEffect(compose.AgentRun{Run: rt.runNamedAgent}, tool.EffectDelegation)
	rt.Tools.RegisterEffect(compose.GraphRun{Run: rt.runNamedGraph}, tool.EffectDelegation)
	for name, sb := range cfg.Sandboxes {
		box, err := sandbox.FromConfig(name, sb, cfg.Runtime.Workspace)
		if err != nil {
			_ = rt.Intel.Close()
			_ = st.Close()
			return nil, err
		}
		rt.Sandboxes.Register(name, box)
	}
	rt.Graphs = &graph.Executor{
		Agents:            rt.runNamedAgent,
		Tools:             rt.runNamedTool,
		Load:              rt.loadGraph,
		Events:            bus,
		Store:             st,
		MaxParallel:       cfg.Runtime.Graph.MaxParallelNodes,
		MaxDepth:          cfg.Runtime.Graph.MaxDepth,
		MaxNodeExecutions: cfg.Runtime.Graph.MaxNodeExecutions,
	}
	rt.Graphs.Timeout, _ = time.ParseDuration(cfg.Runtime.Graph.Timeout)
	ch, unsub := bus.SubscribeReliable(event.EventFilter{}, 1024)
	rt.persistUnsub = unsub
	rt.persistWG.Add(1)
	go rt.persistEvents(ch)
	slog.Info("runtime initialized", "models", len(rt.Models.Names()), "agents", len(rt.Agents.Names()))
	return rt, nil
}

func stockPackRoots(workspace, executable string) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(path string) {
		path = filepath.Clean(path)
		if path == "." || path == "" || seen[path] || pathWithin(workspace, path) || pathWithinResolved(workspace, path) {
			return
		}
		seen[path] = true
		roots = append(roots, path)
	}
	if executable != "" {
		dir := filepath.Dir(executable)
		add(filepath.Join(dir, "packs"))
		if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
			add(filepath.Join(filepath.Dir(dir), "Resources", "packs"))
		}
	}
	return roots
}

func validatePackPaths(workspace string, registry *pack.Registry) error {
	for _, loaded := range registry.Packs() {
		for name, view := range loaded.Views {
			path := view.Source.Path
			if path == "" {
				path = ".forge/list.yaml"
			}
			if err := validateWorkspacePath(workspace, path); err != nil {
				return ferr.Config("pack", fmt.Sprintf("pack %q view %q source path: %v", loaded.Manifest.ID, name, err))
			}
		}
	}
	return nil
}

func validateWorkspacePath(workspace, path string) error {
	if workspace == "" {
		return errors.New("workspace is required")
	}
	if filepath.IsAbs(path) {
		return errors.New("must be relative to the workspace")
	}
	root, err := filepath.Abs(workspace)
	if err != nil {
		return err
	}
	target, err := filepath.Abs(filepath.Join(root, path))
	if err != nil {
		return err
	}
	if !pathWithin(root, target) {
		return errors.New("escapes the workspace")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	ancestor := target
	var suffix []string
	for {
		resolved, resolveErr := filepath.EvalSymlinks(ancestor)
		if resolveErr == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			if !pathWithin(resolvedRoot, resolved) {
				return errors.New("escapes the workspace through a symlink")
			}
			return nil
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return resolveErr
		}
		suffix = append(suffix, filepath.Base(ancestor))
		ancestor = parent
	}
}

func pathWithin(root, path string) bool {
	if root == "" {
		return false
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(rootAbs, pathAbs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func pathWithinResolved(root, path string) bool {
	if root == "" {
		return false
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return pathWithin(resolvedRoot, resolvedPath)
}

func (rt *Runtime) Close() error {
	if rt.persistUnsub != nil {
		rt.persistUnsub()
		rt.persistUnsub = nil
	}
	rt.persistWG.Wait()
	rt.persistMu.Lock()
	persistErr := rt.persistErr
	rt.persistMu.Unlock()
	var closeErr error
	if rt.Planning != nil {
		closeErr = rt.Planning.Close()
	}
	rt.knowledgeMu.Lock()
	if rt.Knowledge != nil {
		closeErr = errors.Join(closeErr, rt.Knowledge.Close())
		rt.Knowledge = nil
	}
	rt.knowledgeMu.Unlock()
	if rt.Intel != nil {
		closeErr = errors.Join(closeErr, rt.Intel.Close())
	}
	if rt.Store != nil {
		closeErr = errors.Join(closeErr, rt.Store.Close())
	}
	if dropped := rt.Events.Dropped(); dropped > 0 {
		slog.Warn("best-effort events dropped", "count", dropped)
	}
	slog.Info("runtime closed")
	return errors.Join(persistErr, closeErr)
}

func (rt *Runtime) planningService(ctx context.Context) (planning.API, error) {
	rt.planningMu.Lock()
	defer rt.planningMu.Unlock()
	if rt.Planning != nil {
		return rt.Planning, nil
	}
	workspace := rt.Cfg.Runtime.Workspace
	if err := project.RequireWrite(workspace); err != nil {
		return nil, err
	}
	service, err := planning.OpenWithChecks(filepath.Join(project.Dir(workspace), "workflow.db"), rt.Checks.ForStage("produce"))
	if err != nil {
		return nil, err
	}
	rt.Planning = service
	return service, nil
}

func (rt *Runtime) PlanningService(ctx context.Context) (planning.API, error) {
	return rt.planningService(ctx)
}

func openStore(cfg *config.Config) (store.Store, error) {
	path := cfg.Store.Path
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, ".forge", "forge.db")
	}
	return store.Open(path)
}

func (rt *Runtime) loadModels() error {
	for name, profile := range rt.Cfg.Models {
		prov, ok := rt.Cfg.Providers[profile.Provider]
		if !ok {
			return ferr.Config("provider", "unknown provider "+profile.Provider+" for model "+name)
		}
		if prov.Type != "" && prov.Type != "openai" && prov.Type != "mtplx" {
			return ferr.Config("provider", "unsupported provider type "+prov.Type)
		}
		base := profile.BaseURL
		if base == "" {
			base = prov.BaseURL
		}
		if err := config.ValidateEndpointURL(base, prov.APIKey != "" && prov.APIKey != "none"); err != nil {
			return ferr.Config("provider", "invalid base_url for model "+name+": "+err.Error())
		}
		dialect := prov.Dialect
		if dialect == "" {
			dialect = prov.Type
		}
		switch dialect {
		case "mtplx":
			rt.Models.Register(name, mtplx.New(name, profile.Model, base, prov.APIKey))
		case "", "openai", "ollama", "omlx", "vllm":
			rt.Models.Register(name, openai.New(name, profile.Model, base, prov.APIKey))
		default:
			return ferr.Config("provider", "unsupported provider dialect "+dialect)
		}
	}
	return nil
}

func (rt *Runtime) persistEvents(ch <-chan event.Event) {
	defer rt.persistWG.Done()
	ctx := context.Background()
	for ev := range ch {
		if ev.Type == event.ModelTextDelta || ev.Type == event.ModelReasonDelta {
			continue
		}
		ev = event.Sanitize(ev)
		if err := rt.Store.SaveEvent(ctx, ev); err != nil {
			slog.Error("persist event", "event_id", ev.ID, "run_id", ev.RunID, "error", err)
			rt.persistMu.Lock()
			rt.persistErr = errors.Join(rt.persistErr, err)
			rt.persistMu.Unlock()
		}
	}
}

type toolBridge struct {
	rt          *Runtime
	agent       agent.Agent
	runID       string
	sess        *session.Session
	operational *authz.Principal
}

func (b toolBridge) Specs() []model.ToolSpec {
	return b.rt.Tools.Specs(b.agent.Tools)
}

func (b toolBridge) Effect(name string) (tool.Effect, error) {
	return b.rt.Tools.Effect(name)
}

func (b toolBridge) Execute(ctx context.Context, call model.ToolCall) (tool.Result, error) {
	if err := agent.RequireAdvertisedTool(ctx, call.Name); err != nil {
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	return b.rt.executeToolWithPrincipal(ctx, b.agent, b.sess, b.runID, call, false, b.operational)
}

func (rt *Runtime) executeTool(ctx context.Context, ag agent.Agent, sess *session.Session, runID string, call model.ToolCall) (tool.Result, error) {
	return rt.executeToolAs(ctx, ag, sess, runID, call, false)
}

func (rt *Runtime) executeToolAs(ctx context.Context, ag agent.Agent, sess *session.Session, runID string, call model.ToolCall, preserveHuman bool) (tool.Result, error) {
	return rt.executeToolWithPrincipal(ctx, ag, sess, runID, call, preserveHuman, nil)
}

func (rt *Runtime) executeToolWithPrincipal(ctx context.Context, ag agent.Agent, sess *session.Session, runID string, call model.ToolCall, preserveHuman bool, operational *authz.Principal) (tool.Result, error) {
	src := "tool/" + call.Name
	started := time.Now()
	nodeID := ""
	conversationSessionID := ""
	if info, ok := graph.ExecutionFromContext(ctx); ok {
		nodeID = info.NodeID
		conversationSessionID = info.SessionID
	}
	publish := func(ev event.Event) {
		rt.Events.Publish(event.ToConversation(ev, conversationSessionID))
	}
	slog.Info("tool started", "tool", call.Name, "agent", ag.Name, "run_id", runID, "session_id", sess.ID)
	publish(event.New(event.ToolStarted, src, runID, sess.ID, map[string]any{
		"call_id": call.ID, "tool": call.Name, "agent": ag.Name, "status": "running", "duration_ms": int64(0),
		"node":           nodeID,
		"argument_bytes": len(call.Arguments), "argument_sha256": fmt.Sprintf("%x", sha256.Sum256(call.Arguments)),
	}))
	policySessionID, policyRunID := sess.ID, runID
	if operational != nil {
		policySessionID, policyRunID = operational.SessionID, operational.RunID
	}
	dec := rt.Policies.Evaluate(policy.Request{
		AgentID:   ag.Name,
		ToolID:    call.Name,
		Arguments: call.Arguments,
		Policy:    ag.Policy,
		SessionID: policySessionID,
		RunID:     policyRunID,
	})
	if !dec.Allowed {
		slog.Warn("tool denied", "tool", call.Name, "agent", ag.Name, "run_id", runID, "reason", dec.Reason)
		duration := time.Since(started)
		publish(event.New(event.PolicyDenied, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "denied", "duration_ms": duration.Milliseconds(), "reason": dec.Reason}))
		err := ferr.Policy("denied", dec.Reason)
		publish(event.New(event.ToolFailed, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "failed", "duration_ms": duration.Milliseconds(), "error": err.Error()}))
		return tool.Result{Content: err.Error(), IsError: true}, err
	}
	publish(event.New(event.PolicyAllowed, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "allowed", "duration_ms": time.Since(started).Milliseconds()}))
	principal := authz.Principal{AgentID: ag.Name, SessionID: sess.ID, RunID: runID}
	if operational != nil {
		principal = *operational
	} else if caller, ok := authz.PrincipalFrom(ctx); preserveHuman && ok && caller.Human {
		principal = caller
		if principal.SessionID == "" {
			principal.SessionID = sess.ID
		}
		if principal.RunID == "" {
			principal.RunID = runID
		}
	}
	ctx = authz.WithPrincipal(ctx, principal)
	if err := rt.authorizeLifecycleTool(ctx, ag, call.Name); err != nil {
		res := tool.Result{Content: err.Error(), IsError: true}
		publish(event.New(event.ToolFailed, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "failed", "duration_ms": time.Since(started).Milliseconds(), "error": err.Error()}))
		return res, err
	}
	tr := &toolRuntime{rt: rt, agent: ag, runID: runID, sessionID: sess.ID, conversationSessionID: conversationSessionID, callID: call.ID, nodeID: nodeID}
	tr.startChanges(ctx, call.Name)
	res, err := rt.Tools.Execute(ctx, call.Name, call.Arguments, tr)
	tr.finishChanges(ctx, res.Written, err != nil || res.IsError)
	if err != nil || res.IsError {
		if call.Name == "lifecycle.checks" {
			receipt := Artifact{Kind: "checks", Status: "missing", Reference: "lifecycle.checks", Producer: ag.Name, Workspace: workspaceID(rt.Cfg.Runtime.Workspace)}
			if ctx.Err() != nil {
				receipt.Status = "cancelled"
				receipt.Checks = &tool.CheckSummary{Cancelled: true}
			}
			if receipt.valid() {
				publish(event.New(event.ArtifactRecorded, "runtime/artifact", runID, sess.ID, receipt))
			}
		}
		msg := res.Content
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if err == nil {
			err = ferr.Tool("failed", msg)
		}
		publish(event.New(event.ToolFailed, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "failed", "duration_ms": time.Since(started).Milliseconds(), "error": msg}))
		slog.Error("tool failed", "tool", call.Name, "run_id", runID, "duration", time.Since(started), "error", msg)
		return res, err
	}
	for _, receipt := range rt.artifactReceipts(ag.Name, call.Name, res) {
		publish(event.New(event.ArtifactRecorded, "runtime/artifact", runID, sess.ID, receipt))
	}
	rt.maintainKnowledgeAfterTool(ctx, call, res)
	duration := time.Since(started)
	publish(event.New(event.ToolOutput, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "running", "duration_ms": duration.Milliseconds(), "output": fsx.Clip(res.Content, 4000)}))
	publish(event.New(event.ToolCompleted, src, runID, sess.ID, map[string]any{"call_id": call.ID, "tool": call.Name, "node": nodeID, "status": "complete", "duration_ms": duration.Milliseconds()}))
	slog.Info("tool completed", "tool", call.Name, "run_id", runID, "duration", time.Since(started))
	return res, nil
}

func (rt *Runtime) maintainKnowledgeAfterTool(ctx context.Context, call model.ToolCall, res tool.Result) {
	if strings.HasPrefix(call.Name, "lifecycle.") && call.Name != "lifecycle.status" {
		if mErr := rt.MaintainKnowledgeLife(ctx); mErr != nil {
			slog.Warn("knowledge maintain failed", "tool", call.Name, "error", mErr)
		}
		return
	}
	switch call.Name {
	case "files.write", "files.patch", "code.format":
	default:
		return
	}
	paths := dirtyPathsAfterTool(call, res)
	if call.Name == "files.patch" && len(paths) == 0 {
		slog.Warn("knowledge maintain failed", "tool", call.Name, "error", "no patched paths")
	}
	if rt.Intel == nil || len(paths) == 0 {
		return
	}
	for _, path := range paths {
		if rErr := rt.Intel.RefreshPath(ctx, path); rErr != nil {
			slog.Warn("knowledge maintain failed", "tool", call.Name, "error", rErr)
			continue
		}
		// A full write can introduce declarations absent from the initial pack.
		if _, claimed := specloop.ExecutionTask(ctx); claimed && call.Name == "files.write" {
			if syms, err := rt.Intel.SymbolsFor(ctx, path); err == nil {
				for _, sym := range syms {
					specloop.RecordSnippet(ctx, sym.File, sym.Name)
				}
			}
		}
	}
	if mErr := rt.MaintainKnowledgeCode(ctx, paths); mErr != nil {
		slog.Warn("knowledge maintain failed", "tool", call.Name, "error", mErr)
	}
}

func dirtyPathsAfterTool(call model.ToolCall, res tool.Result) []string {
	switch call.Name {
	case "files.write", "code.format":
		var in struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(call.Arguments, &in) != nil {
			return nil
		}
		path := strings.TrimSpace(in.Path)
		if path == "" {
			return nil
		}
		return []string{path}
	case "files.patch":
		if paths := patchedPathsFromContent(res.Content); len(paths) > 0 {
			return paths
		}
		var in struct {
			Diff string `json:"diff"`
		}
		if json.Unmarshal(call.Arguments, &in) != nil {
			return nil
		}
		return pathsFromDiffHeaders(in.Diff)
	default:
		return nil
	}
}

func patchedPathsFromContent(content string) []string {
	line := content
	if i := strings.IndexByte(content, '\n'); i >= 0 {
		line = content[:i]
	}
	const prefix = "patched "
	if !strings.HasPrefix(line, prefix) {
		return nil
	}
	rest := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	if rest == "" {
		return nil
	}
	parts := strings.Split(rest, ", ")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func pathsFromDiffHeaders(diff string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, line := range strings.Split(diff, "\n") {
		if !strings.HasPrefix(line, "+++ ") && !strings.HasPrefix(line, "--- ") {
			continue
		}
		path := strings.TrimSpace(line[4:])
		path = strings.TrimPrefix(path, "a/")
		path = strings.TrimPrefix(path, "b/")
		if path == "" || path == "/dev/null" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	return out
}

func (rt *Runtime) authorizeLifecycleTool(ctx context.Context, ag agent.Agent, toolName string) error {
	if !ag.LifecycleGated {
		return nil
	}
	effect, err := rt.Tools.Effect(toolName)
	if err != nil {
		return err
	}
	write := effect == tool.EffectMutation
	command := effect == tool.EffectCommand
	if !write && !command {
		return nil
	}
	principal, err := authz.RequirePrincipal(ctx)
	if err != nil {
		return ferr.Lifecycle("principal", err.Error())
	}
	service, err := rt.planningService(ctx)
	if err != nil {
		return ferr.Lifecycle("authority", err.Error())
	}
	action, err := service.NextAction(ctx, planning.Actor{RunID: principal.RunID, SessionID: principal.SessionID, AgentID: principal.AgentID, Human: principal.Human})
	if err != nil {
		return ferr.Lifecycle("authorize", err.Error())
	}
	if write && action.Kind != planning.ActionSettleAttempt {
		return ferr.Lifecycle("claim_required", "product writes require a caller-owned task claim")
	}
	if command && action.Kind != planning.ActionSettleAttempt && action.Kind != planning.ActionVerifyTask && action.Kind != planning.ActionValidateMilestone {
		return ferr.Lifecycle("work_required", "commands require claimed execution or authorized verification")
	}
	return nil
}

type toolRuntime struct {
	changes               *changeSet
	rt                    *Runtime
	agent                 agent.Agent
	runID                 string
	sessionID             string
	conversationSessionID string
	callID                string
	nodeID                string
}

func (t *toolRuntime) Workspace() string { return t.rt.Cfg.Runtime.Workspace }

func (t *toolRuntime) AllowPath(path, op string) error {
	return t.rt.Policies.CheckPath(t.agent.Policy, path, op)
}

func (t *toolRuntime) AllowCommand(cmd string) error {
	return t.rt.Policies.CheckCommand(t.agent.Policy, cmd)
}

func (t *toolRuntime) AllowNetwork(host string) error {
	return t.rt.Policies.CheckNetwork(t.agent.Policy, host)
}

func (t *toolRuntime) Hook(ctx context.Context, on, path string) string {
	if t.rt.Hooks == nil {
		return ""
	}
	return t.rt.Hooks.RunWithRunner(ctx, authorizedHookRunner{t}, on, path)
}

type authorizedHookRunner struct {
	*toolRuntime
}

func (r authorizedHookRunner) Run(ctx context.Context, command []string, opts execution.Options) (execution.Result, error) {
	if err := r.AllowCommand(strings.Join(command, " ")); err != nil {
		return execution.Result{}, err
	}
	return r.toolRuntime.Run(ctx, command, opts)
}

func (t *toolRuntime) Run(ctx context.Context, command []string, opts tool.ExecOpts) (tool.ExecResult, error) {
	if err := t.AllowCommand(strings.Join(command, " ")); err != nil {
		return tool.ExecResult{}, err
	}
	runner, box, err := t.sandboxRunner()
	if err != nil {
		return tool.ExecResult{}, err
	}
	src := "sandbox/" + box.Name()
	rawCommand, _ := json.Marshal(command)
	t.publish(event.New(event.SandboxStarted, src, t.runID, t.sessionID, map[string]any{
		"call_id": t.callID, "node": t.nodeID,
		"command_bytes": len(rawCommand), "command_sha256": fmt.Sprintf("%x", sha256.Sum256(rawCommand)),
	}))
	res, err := runner.Run(ctx, command, opts)
	t.publishProcessResult(src, res)
	return tool.ExecResult{
		ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr,
		StdoutTruncated: res.StdoutTruncated, StderrTruncated: res.StderrTruncated,
	}, err
}

func (t *toolRuntime) Start(ctx context.Context, command []string, opts tool.ExecOpts) (tool.ExecProcess, error) {
	if err := t.AllowCommand(strings.Join(command, " ")); err != nil {
		return nil, err
	}
	runner, box, err := t.sandboxRunner()
	if err != nil {
		return nil, err
	}
	src := "sandbox/" + box.Name()
	rawCommand, _ := json.Marshal(command)
	t.publish(event.New(event.SandboxStarted, src, t.runID, t.sessionID, map[string]any{
		"call_id": t.callID, "node": t.nodeID,
		"command_bytes": len(rawCommand), "command_sha256": fmt.Sprintf("%x", sha256.Sum256(rawCommand)),
	}))
	process, err := runner.Start(ctx, command, opts)
	if err != nil {
		t.publishProcessResult(src, execution.Result{ExitCode: 1, Stderr: err.Error()})
		return nil, err
	}
	return &eventProcess{Process: process, finish: func(res execution.Result) { t.publishProcessResult(src, res) }}, nil
}

func (t *toolRuntime) sandboxRunner() (*execution.SandboxRunner, sandbox.Sandbox, error) {
	box, err := t.rt.Sandboxes.Get(t.agent.Sandbox)
	if err != nil {
		return nil, nil, err
	}
	limits := execution.SandboxLimits{
		Workspace:      t.rt.Cfg.Runtime.Workspace,
		MaxOutputBytes: t.rt.Cfg.Runtime.MaxOutputBytes,
	}
	limits.DefaultTimeout, _ = time.ParseDuration(t.rt.Cfg.Runtime.ToolTimeout)
	if configured, ok := t.rt.Cfg.Policies[t.agent.Policy]; ok {
		limits.Network = strings.EqualFold(configured.Network.Default, "allow")
		limits.MemoryMB = configured.Limits.MemoryMB
		limits.CPU = configured.Limits.CPU
		if configured.Limits.RuntimeSeconds > 0 {
			policyTimeout := time.Duration(configured.Limits.RuntimeSeconds) * time.Second
			if limits.DefaultTimeout == 0 || policyTimeout < limits.DefaultTimeout {
				limits.DefaultTimeout = policyTimeout
			}
		}
	}
	return execution.NewSandbox(box, limits), box, nil
}

func (t *toolRuntime) publishProcessResult(src string, res execution.Result) {
	t.publish(event.New(event.SandboxOutput, src, t.runID, t.sessionID, map[string]any{
		"call_id": t.callID, "node": t.nodeID,
		"stdout": fsx.Clip(res.Stdout, 2000), "stderr": fsx.Clip(res.Stderr, 2000), "exit": res.ExitCode,
		"stdout_truncated": res.StdoutTruncated, "stderr_truncated": res.StderrTruncated,
	}))
	t.publish(event.New(event.SandboxCompleted, src, t.runID, t.sessionID, map[string]any{"call_id": t.callID, "node": t.nodeID, "exit": res.ExitCode}))
}

func (t *toolRuntime) publish(ev event.Event) {
	t.rt.Events.Publish(event.ToConversation(ev, t.conversationSessionID))
}

type eventProcess struct {
	execution.Process
	once   sync.Once
	finish func(execution.Result)
}

func (p *eventProcess) Stdin() io.WriteCloser { return p.Process.Stdin() }
func (p *eventProcess) Stdout() io.ReadCloser { return p.Process.Stdout() }
func (p *eventProcess) Wait() (execution.Result, error) {
	res, err := p.Process.Wait()
	p.once.Do(func() { p.finish(res) })
	return res, err
}
func (p *eventProcess) Close() error {
	err := p.Process.Close()
	res, waitErr := p.Process.Wait()
	p.once.Do(func() { p.finish(res) })
	return errors.Join(err, waitErr)
}

type sessionContextKey struct{}

func withSession(ctx context.Context, sess *session.Session) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, sess)
}

func sessionFromContext(ctx context.Context) *session.Session {
	sess, _ := ctx.Value(sessionContextKey{}).(*session.Session)
	return sess
}

func (rt *Runtime) sessionLock(id string) *sync.Mutex {
	rt.sessionMu.Lock()
	defer rt.sessionMu.Unlock()
	lock := rt.sessionLocks[id]
	if lock == nil {
		lock = &sync.Mutex{}
		rt.sessionLocks[id] = lock
	}
	return lock
}

func (rt *Runtime) runNamedAgent(ctx context.Context, name, prompt string) (string, error) {
	sess := sessionFromContext(ctx)
	fill := specloop.ExecutionFill(ctx)
	if fill != nil && name != "executor" {
		return "", fmt.Errorf("unexpected claim agent")
	}
	if info, ok := graph.ExecutionFromContext(ctx); ok || fill != nil {
		ag, mdl, err := rt.resolveAgentModel(name)
		if err != nil {
			return "", ferr.Config("agent", err.Error())
		}
		if output, ok := graph.AgentOutputFromContext(ctx); ok && output.Repair {
			ag.Tools = nil
			ag.MaxTurns = 1
		}
		parentSessionID := info.SessionID
		if sess != nil {
			parentSessionID = sess.ID
		}
		child := session.NewChild(parentSessionID, ag.Name, ag.Model)
		if err := rt.prepareFill(ctx, child, ag, mdl, prompt, fill); err != nil {
			return "", err
		}
		if err := rt.Store.SaveSession(ctx, child); err != nil {
			return "", err
		}
		if children, _ := ctx.Value(graphChildSessionKey{}).(*graphChildSessions); children != nil {
			children.add(child.ID)
		}
		if err := rt.runResolvedAgent(ctx, child, ag, mdl, info.RunID); err != nil {
			return child.LastAssistant(), err
		}
		if fill != nil && fill.Failure.Line == 0 {
			fill.Recent, fill.Omitted = recentPairs(child.Messages, rt.repositoryContextBudget()/4)
		}
		return child.LastAssistant(), nil
	}
	if sess == nil {
		sess = session.New(name, "")
		if err := rt.Store.SaveSession(ctx, sess); err != nil {
			return "", err
		}
	}
	lock := rt.sessionLock(sess.ID)
	lock.Lock()
	defer lock.Unlock()
	sess.Add(model.Message{Role: "user", Content: prompt})
	parent := ""
	if info, ok := graph.ExecutionFromContext(ctx); ok {
		parent = info.RunID
	}
	if err := rt.runAgent(ctx, sess, name, parent); err != nil {
		return sess.LastAssistant(), err
	}
	return sess.LastAssistant(), nil
}

func (rt *Runtime) repositoryContextBudget() int {
	budget := rt.Cfg.Tools.CodeIntel.ContextTokens
	if budget <= 0 {
		budget = 4000
	}
	return budget
}

func (rt *Runtime) runNamedGraph(ctx context.Context, name string, input map[string]any) (map[string]any, error) {
	g, err := rt.loadGraph(name)
	if err != nil {
		return nil, err
	}
	sess := sessionFromContext(ctx)
	if sess == nil {
		sess = session.New("graph", "")
		if err := rt.Store.SaveSession(ctx, sess); err != nil {
			return nil, err
		}
	}
	parent := ""
	if info, ok := graph.ExecutionFromContext(ctx); ok {
		parent = info.RunID
	}
	_, st, err := rt.runGraph(ctx, sess, g, name, graph.State(input), parent)
	return map[string]any(st), err
}

func (rt *Runtime) runNamedTool(ctx context.Context, name string, input json.RawMessage) (string, error) {
	ag, _ := rt.Agents.Get("default")
	info, graphExecution := graph.ExecutionFromContext(ctx)
	if graphExecution && info.AgentID == "" && strings.HasPrefix(name, "lifecycle.") {
		ag = agent.Agent{Name: "lifecycle-workflow", Policy: "lifecycle-workflow"}
	}
	sess := sessionFromContext(ctx)
	if sess == nil {
		sess = session.New(ag.Name, ag.Model)
	}
	runID := id.New()
	if graphExecution {
		runID = info.RunID
		if strings.HasPrefix(name, "lifecycle.") && info.NodeID != "" {
			input = withIdempotencyKey(input, info.RunID+":"+info.NodeID+":"+name)
		}
		if info.AgentID != "" {
			var err error
			ag, err = rt.Agents.Get(info.AgentID)
			if err != nil {
				return "", ferr.Config("agent", err.Error())
			}
			res, err := rt.executeToolAs(ctx, ag, sess, runID, model.ToolCall{ID: id.New(), Name: name, Arguments: input}, false)
			return res.Content, err
		}
	}
	res, err := rt.executeToolAs(ctx, ag, sess, runID, model.ToolCall{ID: id.New(), Name: name, Arguments: input}, true)
	return res.Content, err
}

func withIdempotencyKey(input json.RawMessage, key string) json.RawMessage {
	if key == "" {
		return input
	}
	var object map[string]any
	if json.Unmarshal(input, &object) != nil || object == nil {
		return input
	}
	if existing, _ := object["idempotency_key"].(string); existing != "" {
		return input
	}
	object["idempotency_key"] = key
	raw, err := json.Marshal(object)
	if err != nil {
		return input
	}
	return raw
}

func GraphNeedsModel(g *graph.Graph) bool {
	for _, n := range g.Nodes {
		if n.Type == graph.TypeAgent || (n.Type == "" && n.Agent != "" && n.Tool == "") {
			return true
		}
	}
	return false
}

func (rt *Runtime) LoadGraph(name string) (*graph.Graph, error) {
	return rt.loadGraph(name)
}

func (rt *Runtime) loadGraph(name string) (*graph.Graph, error) {
	candidates := []string{name}
	ws := rt.Cfg.Runtime.Workspace
	if rt.Packs != nil {
		if p := rt.Packs.WorkflowPath(name); p != "" {
			candidates = append([]string{p}, candidates...)
		}
	}
	if !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") {
		candidates = append(candidates,
			filepath.Join(ws, "workflows", name+".yaml"),
			filepath.Join(ws, ".forge", "workflows", name+".yaml"),
			filepath.Join(ws, "workflows", name),
		)
	} else if !filepath.IsAbs(name) {
		candidates = append(candidates, filepath.Join(ws, name), filepath.Join(ws, "workflows", filepath.Base(name)))
	}
	var last error
	for _, p := range candidates {
		g, err := graph.LoadFile(p)
		if err == nil {
			if g.Name == "" {
				g.Name = name
			}
			return g, nil
		}
		last = err
	}
	if last == nil {
		last = ferr.Graph("load", "graph not found: "+name)
	}
	return nil, ferr.Graph("load", name+" not found (deploy packs with ./deploy.sh). last: "+last.Error())
}
