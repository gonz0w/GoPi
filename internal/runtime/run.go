package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"forge/internal/agent"
	"forge/internal/authz"
	"forge/internal/event"
	"forge/internal/ferr"
	"forge/internal/graph"
	"forge/internal/id"
	"forge/internal/model"
	"forge/internal/policy"
	"forge/internal/session"
	"forge/internal/specloop"
	"forge/internal/store"
	"forge/internal/tool"
)

const finalizationTimeout = 5 * time.Second

type graphChildSessionKey struct{}

type graphChildSessions struct {
	mu  sync.Mutex
	ids []string
}

func (c *graphChildSessions) add(id string) {
	if c == nil || id == "" {
		return
	}
	c.mu.Lock()
	c.ids = append(c.ids, id)
	c.mu.Unlock()
}

func (c *graphChildSessions) snapshot() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ids...)
}

type temperatureSetModel struct {
	model.Model
}

func (m temperatureSetModel) Stream(ctx context.Context, request model.Request) (<-chan model.ModelEvent, error) {
	request.TemperatureSet = true
	return m.Model.Stream(ctx, request)
}

type temperatureSetCountingModel struct {
	temperatureSetModel
	counter model.TokenCounter
}

func (m temperatureSetCountingModel) CountTokens(ctx context.Context, request model.Request) (int, error) {
	request.TemperatureSet = true
	return m.counter.CountTokens(ctx, request)
}

func withTemperatureSet(mdl model.Model) model.Model {
	wrapped := temperatureSetModel{Model: mdl}
	if counter, ok := mdl.(model.TokenCounter); ok {
		return temperatureSetCountingModel{temperatureSetModel: wrapped, counter: counter}
	}
	return wrapped
}

func finalizationContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), finalizationTimeout)
}

func graphIdentity(g *graph.Graph) (string, error) {
	return graph.Identity(g)
}

func operationalPrincipal(ctx context.Context, ag agent.Agent) *authz.Principal {
	info, ok := graph.ExecutionFromContext(ctx)
	if !ok || info.AgentID == "" || info.AgentID != ag.Name {
		return nil
	}
	return &authz.Principal{AgentID: ag.Name, SessionID: info.SessionID, RunID: info.RunID}
}

func (rt *Runtime) modelTelemetry(ag agent.Agent) (provider, providerModel string) {
	profile, ok := rt.Cfg.Models[ag.Model]
	if !ok {
		return "", ""
	}
	return profile.Provider, profile.Model
}

func (rt *Runtime) NewSession(ctx context.Context, agentName string, held ...string) (*session.Session, error) {
	ag, err := rt.Agents.Get(agentName)
	if err != nil {
		return nil, ferr.Config("agent", err.Error())
	}
	sess := session.New(ag.Name, ag.Model)
	if scope := rt.excerptScope(ag.Name); scope != "" {
		sess.Metadata[excerptScopeKey] = scope
	}
	if err := rt.Sessions.Save(ctx, sess); err != nil {
		return nil, err
	}
	rt.Events.Publish(event.New(event.SessionCreated, "session", "", sess.ID, map[string]any{
		"agent": ag.Name, "model": ag.Model,
	}))
	if err := rt.Store.PruneSessions(ctx, rt.Cfg.Sessions.Retain, sess.ID, held...); err != nil {
		slog.Warn("prune sessions", "session_id", sess.ID, "error", err)
	}
	return sess, nil
}

func (rt *Runtime) LoadSession(ctx context.Context, id string) (*session.Session, error) {
	return rt.Sessions.Get(ctx, id)
}

func (rt *Runtime) LatestSession(ctx context.Context) (*session.Session, error) {
	return rt.Sessions.Latest(ctx)
}

func (rt *Runtime) ListSessions(ctx context.Context, limit int) ([]*session.Session, error) {
	return rt.Sessions.List(ctx, limit)
}

func (rt *Runtime) RenameSession(ctx context.Context, id, title string) error {
	return rt.Sessions.RenameSession(ctx, id, title)
}

func (rt *Runtime) SetSessionPinned(ctx context.Context, id string, pinned bool) error {
	return rt.Sessions.SetSessionPinned(ctx, id, pinned)
}

func (rt *Runtime) DeleteSession(ctx context.Context, id string) error {
	return rt.Sessions.DeleteSession(ctx, id)
}

// PromptMode limits a single interactive turn. Execute preserves normal checks.
type PromptMode uint8

const (
	Execute PromptMode = iota
	Ask
	Plan
)

type promptModeKey struct{}

func (rt *Runtime) PromptWithMode(ctx context.Context, sess *session.Session, agentName, text string, mode PromptMode) error {
	switch mode {
	case Execute, Ask, Plan:
	default:
		return ferr.Config("mode", "unknown prompt mode")
	}
	return rt.Prompt(context.WithValue(ctx, promptModeKey{}, mode), sess, agentName, text)
}

func (rt *Runtime) Prompt(ctx context.Context, sess *session.Session, agentName, text string) error {
	// A save can recreate a deleted session or replace a newer source answer.
	// Check the stored selection before writing any part of the request.
	if selection, ok := ctx.Value(turnContextKey{}).(turnSelection); ok {
		if _, err := rt.recheckSelection(ctx, sess, agentName, text, selection); err != nil {
			return err
		}
	}
	sess.Add(model.Message{Role: "user", Content: text})
	if err := rt.Sessions.Save(ctx, sess); err != nil {
		return err
	}
	return rt.RunAgent(ctx, sess, agentName)
}

func (rt *Runtime) RunAgent(ctx context.Context, sess *session.Session, agentName string) error {
	return rt.runAgent(ctx, sess, agentName, "")
}

func (rt *Runtime) runAgent(ctx context.Context, sess *session.Session, agentName, parentRunID string) error {
	ag, mdl, err := rt.resolveAgentModel(agentName)
	if err != nil {
		return err
	}
	if version, ok := ctx.Value(followupKey{}).(uint64); ok && rt.Models.Revision() != version {
		return fmt.Errorf("model changed before follow-up")
	}
	if selection, ok := ctx.Value(turnContextKey{}).(turnSelection); ok {
		n := len(sess.Messages)
		if n == 0 || sess.Messages[n-1].Role != "user" {
			return fmt.Errorf("attachment request changed")
		}
		ctx, err = rt.recheckSelection(ctx, sess, ag.Name, sess.Messages[n-1].Content, selection)
		if err != nil {
			return err
		}
		mdl = localContextModel(mdl)
		if mdl == nil {
			return fmt.Errorf("attachments require a local model")
		}
	}
	if ag.Name == "interviewer" || sess.Agent == "interviewer" {
		if sess.Agent != ag.Name {
			delete(sess.Metadata, repositoryContextMetadataKey)
			delete(sess.Metadata, repositoryContextKey)
		}
		if _, ok := repositoryContextMetadata(sess); ag.Name == "interviewer" && !ok {
			prompt := ""
			if n := len(sess.Messages); n > 0 {
				prompt = sess.Messages[n-1].Content
			}
			rt.freezeRepositoryContext(ctx, sess, ag, mdl, prompt)
		}
	}
	return rt.runResolvedAgent(ctx, sess, ag, mdl, parentRunID)
}

func (rt *Runtime) resolveAgentModel(agentName string) (agent.Agent, model.Model, error) {
	ag, err := rt.Agents.Get(agentName)
	if err != nil {
		return agent.Agent{}, nil, ferr.Config("agent", err.Error())
	}
	if rt.Packs != nil {
		rt.applySkills(&ag)
	}
	if err := rt.resolveAgentTools(&ag); err != nil {
		return agent.Agent{}, nil, err
	}
	mdl, err := rt.Models.Get(ag.Model)
	if err != nil {
		return agent.Agent{}, nil, ferr.Config("model", err.Error())
	}
	return ag, mdl, nil
}

func (rt *Runtime) resolveAgentTools(ag *agent.Agent) error {
	if len(ag.Tools) == 0 {
		return nil
	}
	registered := rt.Tools.List()
	for _, pattern := range ag.Tools {
		matched := false
		for _, candidate := range registered {
			if tool.Match(pattern, candidate.Name()) {
				matched = true
				break
			}
		}
		if !matched {
			return ferr.Config("agent_tools", fmt.Sprintf("agent %q tool pattern %q matches no registered tool", ag.Name, pattern))
		}
	}
	resolved := rt.Tools.Resolve(ag.Tools)
	tools := make([]string, 0, len(resolved))
	for _, candidate := range resolved {
		decision := rt.Policies.Evaluate(policy.Request{
			AgentID: ag.Name,
			ToolID:  candidate.Name(),
			Policy:  ag.Policy,
		})
		if !decision.Allowed {
			return ferr.Config("agent_tools", fmt.Sprintf("agent %q exposes tool %q denied by policy %q: %s", ag.Name, candidate.Name(), ag.Policy, decision.Reason))
		}
		tools = append(tools, candidate.Name())
	}
	ag.Tools = tools
	return nil
}

func (rt *Runtime) runResolvedAgent(ctx context.Context, sess *session.Session, ag agent.Agent, mdl model.Model, parentRunID string) error {
	started := time.Now()
	var err error
	if scope := sess.Metadata[excerptScopeKey]; scope != "" && scope != rt.excerptScope(ag.Name) {
		delete(sess.Metadata, excerptScopeKey)
	}
	sess.Agent = ag.Name
	sess.Model = ag.Model
	runID := id.New()
	now := time.Now().UTC()
	retryInitial, _ := time.ParseDuration(rt.Cfg.Runtime.Retry.Model.Initial)
	retryMaximum, _ := time.ParseDuration(rt.Cfg.Runtime.Retry.Model.Maximum)
	streamIdleTimeout, _ := time.ParseDuration(rt.Cfg.Runtime.Retry.Model.StreamIdleTimeout)
	retryJitter := 0.0
	if rt.Cfg.Runtime.Retry.Model.Jitter != nil {
		retryJitter = *rt.Cfg.Runtime.Retry.Model.Jitter
	}
	providerName, providerModel := rt.modelTelemetry(ag)
	var responseFormat *model.ResponseFormat
	if output, ok := graph.AgentOutputFromContext(ctx); ok {
		if reporter, reported := mdl.(model.CapabilityReporter); !reported || reporter.Capabilities().StructuredOutput {
			responseFormat = &model.ResponseFormat{Type: "json_schema", Name: output.Name, Schema: output.Schema, Strict: true}
		}
	}
	contextMaxTokens := rt.Cfg.Runtime.Context.MaxTokens - model.EstimateResponseFormatTokens(responseFormat)
	if configured, ok := rt.Cfg.Agents[ag.Name]; ok && configured.TemperatureConfigured() {
		mdl = withTemperatureSet(mdl)
	}
	nodeID := ""
	conversationSessionID := ""
	if info, ok := graph.ExecutionFromContext(ctx); ok {
		nodeID = info.NodeID
		conversationSessionID = info.SessionID
	}
	slog.Info("agent run started", "agent", ag.Name, "run_id", runID, "parent_run_id", parentRunID, "session_id", sess.ID)
	if err := rt.Store.SaveRun(ctx, store.Run{
		ID: runID, SessionID: sess.ID, ParentRunID: parentRunID, Kind: "agent", Name: ag.Name, Status: "running",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return err
	}
	if metadata, ok := repositoryContextMetadata(sess); ok {
		data := map[string]any{
			"version": metadata.Version, "hash": metadata.Hash,
			"index_generation": metadata.IndexGeneration, "selected_path_count": len(metadata.SelectedPaths),
			"estimated_tokens": metadata.EstimatedTokens, "token_count_mode": metadata.TokenCountMode,
			"model_profile": metadata.ModelProfile, "configured_budget": metadata.ConfiguredBudget,
			"count_calls": metadata.CountCalls, "count_cache_hits": metadata.CountCacheHits,
			"empty": metadata.Empty, "trimmed": metadata.Trimmed,
		}
		if metadata.ExactTokens != nil {
			data["exact_tokens"] = *metadata.ExactTokens
		}
		rt.Events.Publish(event.ToConversation(event.NewChild(event.RepositoryContextFrozen, "codeintel", runID, parentRunID, sess.ID, data), conversationSessionID))
	}
	var executor agent.Executor = toolBridge{rt: rt, agent: ag, runID: runID, sess: sess, operational: operationalPrincipal(ctx, ag)}
	if mode, _ := ctx.Value(promptModeKey{}).(PromptMode); mode != Execute {
		executor = nil
		ag.Tools = nil
		if mode == Plan {
			ag.SystemPrompt += "\nDraft a proposed plan in chat. List steps, dependencies and checks. Do not call tools or claim execution."
		} else {
			ag.SystemPrompt += "\nAnswer the question in chat. Do not call tools or claim execution."
		}
	}
	selected, _ := ctx.Value(turnContextKey{}).(turnSelection)
	if m, ok := repositoryContextMetadata(sess); ok {
		selected.summary.Repository = m.Sources
	}
	if selected.data != "" {
		// Neither tools nor child runs inherit the user's selection.
		ctx = context.WithValue(ctx, turnContextKey{}, struct{}{})
	}
	err = agent.Run(ctx, agent.Params{
		ModelRevision:         rt.Models.Revision(),
		TurnContext:           selected.data,
		Summary:               selected.summary,
		SingleFill:            ag.Name == "executor" && specloop.ExecutionFill(ctx) != nil,
		Agent:                 ag,
		Session:               sess,
		Model:                 mdl,
		Tools:                 executor,
		Events:                rt.Events,
		Save:                  func() error { return rt.Sessions.Save(ctx, sess) },
		RunID:                 runID,
		ParentRunID:           parentRunID,
		NodeID:                nodeID,
		Provider:              providerName,
		ProviderModel:         providerModel,
		ResponseFormat:        responseFormat,
		ConversationSessionID: conversationSessionID,
		RepositoryContext:     repositoryContextText(sess),
		MaxTokens:             contextMaxTokens,
		ReserveTokens:         rt.Cfg.Runtime.Context.ReserveTokens,
		Attempts:              rt.Cfg.Runtime.Retry.Model.Attempts,
		RetryStrategy:         rt.Cfg.Runtime.Retry.Model.Backoff,
		RetryInitial:          retryInitial,
		RetryMaximum:          retryMaximum,
		StreamIdleTimeout:     streamIdleTimeout,
		RetryJitter:           retryJitter,
		MaxToolParallelism:    rt.Cfg.Runtime.MaxToolParallelism,
	})
	status := "ok"
	if err != nil {
		status = "error"
		rt.Events.Publish(event.ToConversation(event.NewChild(event.ErrorEvent, "agent/"+ag.Name, runID, parentRunID, sess.ID, map[string]any{"error": err.Error()}), conversationSessionID))
	}
	finalCtx, cancelFinal := finalizationContext()
	defer cancelFinal()
	runSaveErr := rt.Store.SaveRun(finalCtx, store.Run{
		ID: runID, SessionID: sess.ID, ParentRunID: parentRunID, Kind: "agent", Name: ag.Name, Status: status,
		CreatedAt: now, UpdatedAt: time.Now().UTC(),
	})
	sessionSaveErr := rt.Sessions.Save(finalCtx, sess)
	err = errors.Join(err, runSaveErr, sessionSaveErr)
	if err != nil {
		slog.Error("agent run failed", "agent", ag.Name, "run_id", runID, "duration", time.Since(started), "error", err)
	} else {
		slog.Info("agent run completed", "agent", ag.Name, "run_id", runID, "duration", time.Since(started))
	}
	return err
}

func repositoryContextText(sess *session.Session) string {
	if metadata, ok := repositoryContextMetadata(sess); ok {
		return metadata.Text
	}
	return ""
}

func (rt *Runtime) RunGraphFile(ctx context.Context, sess *session.Session, path string, input graph.State) (string, graph.State, error) {
	g, err := rt.loadGraph(path)
	if err != nil {
		return "", nil, err
	}
	return rt.RunGraph(ctx, sess, g, path, input)
}

func (rt *Runtime) RunGraph(ctx context.Context, sess *session.Session, g *graph.Graph, path string, input graph.State) (string, graph.State, error) {
	return rt.runGraph(ctx, sess, g, path, input, "")
}

func (rt *Runtime) runGraph(ctx context.Context, sess *session.Session, g *graph.Graph, path string, input graph.State, parentRunID string) (string, graph.State, error) {
	started := time.Now()
	runID := id.New()
	now := time.Now().UTC()
	raw, _ := json.Marshal(input)
	graphHash, err := graphIdentity(g)
	if err != nil {
		return runID, nil, err
	}
	slog.Info("graph run started", "graph", g.Name, "run_id", runID, "parent_run_id", parentRunID, "session_id", sess.ID)
	if err := rt.Store.SaveRun(ctx, store.Run{
		ID: runID, SessionID: sess.ID, ParentRunID: parentRunID, Kind: "graph", Name: g.Name, Status: "running",
		GraphPath: path, GraphHash: graphHash, InputJSON: raw, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return runID, nil, err
	}
	children := &graphChildSessions{}
	ctx = context.WithValue(withSession(ctx, sess), graphChildSessionKey{}, children)
	st, err := rt.Graphs.Run(ctx, g, input, runID, sess.ID, parentRunID)
	status := "ok"
	if err != nil {
		status = "error"
		rt.Events.Publish(event.NewChild(event.ErrorEvent, "graph/"+g.Name, runID, parentRunID, sess.ID, map[string]any{"error": err.Error()}))
	}
	finalCtx, cancelFinal := finalizationContext()
	defer cancelFinal()
	saveErr := rt.Store.SaveRun(finalCtx, store.Run{
		ID: runID, SessionID: sess.ID, ParentRunID: parentRunID, Kind: "graph", Name: g.Name, Status: status,
		GraphPath: path, GraphHash: graphHash, InputJSON: raw, CreatedAt: now, UpdatedAt: time.Now().UTC(),
	})
	err = errors.Join(err, saveErr)
	if err == nil {
		rt.cleanupGraphChildren(finalCtx, runID, children)
	}
	if err != nil {
		slog.Error("graph run failed", "graph", g.Name, "run_id", runID, "duration", time.Since(started), "error", err)
	} else {
		slog.Info("graph run completed", "graph", g.Name, "run_id", runID, "duration", time.Since(started))
	}
	return runID, st, err
}

func (rt *Runtime) Resume(ctx context.Context, runID string) (graph.State, error) {
	run, err := rt.Store.LoadRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, ferr.Graph("resume", "run not found: "+runID)
	}
	if run.Kind != "graph" {
		return nil, ferr.Graph("resume", "run is not a graph")
	}
	g, err := rt.loadGraph(run.GraphPath)
	if err != nil {
		return nil, err
	}
	graphHash, err := graphIdentity(g)
	if err != nil {
		return nil, err
	}
	if run.GraphHash == "" {
		return nil, ferr.Graph("resume", "run has no graph identity; start a new run")
	}
	if run.GraphHash != graphHash {
		return nil, ferr.Graph("resume", "workflow changed since the run was checkpointed")
	}
	var input graph.State
	if err := json.Unmarshal(run.InputJSON, &input); err != nil {
		return nil, ferr.Graph("resume", "invalid stored graph input: "+err.Error())
	}
	sess, err := rt.Sessions.Get(ctx, run.SessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		sess = session.New("graph", "")
		sess.ID = run.SessionID
		if err := rt.Sessions.Save(ctx, sess); err != nil {
			return nil, err
		}
	}
	children := &graphChildSessions{}
	ctx = context.WithValue(withSession(ctx, sess), graphChildSessionKey{}, children)
	st, err := rt.Graphs.Run(ctx, g, input, runID, sess.ID, run.ParentRunID)
	status := "ok"
	if err != nil {
		status = "error"
	}
	run.Status = status
	run.UpdatedAt = time.Now().UTC()
	finalCtx, cancelFinal := finalizationContext()
	defer cancelFinal()
	saveErr := rt.Store.SaveRun(finalCtx, *run)
	err = errors.Join(err, saveErr)
	if err == nil {
		rt.cleanupGraphChildren(finalCtx, runID, children)
	}
	return st, err
}

func (rt *Runtime) cleanupGraphChildren(ctx context.Context, runID string, children *graphChildSessions) {
	for _, sessionID := range children.snapshot() {
		if err := rt.Store.DeleteSession(ctx, sessionID); err != nil {
			slog.Warn("retain completed graph child session", "run_id", runID, "session_id", sessionID, "error", err)
		}
	}
}

func (rt *Runtime) HasModel() bool {
	return len(rt.Models.Names()) > 0
}
