package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forge/internal/agent"
	"forge/internal/authz"
	"forge/internal/codeintel"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/execution"
	"forge/internal/ferr"
	"forge/internal/graph"
	"forge/internal/hooks"
	"forge/internal/knowledge"
	"forge/internal/model"
	"forge/internal/pack"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/project"
	"forge/internal/sandbox"
	"forge/internal/session"
	"forge/internal/store"
	"forge/internal/tool"
	"forge/internal/tool/files"
	"forge/internal/tool/lifecycle"
)

func TestStockPackRootsExcludeWorkspaceAndIncludeDistribution(t *testing.T) {
	want := []string{filepath.Join("distribution", "packs")}
	if got := stockPackRoots("workspace", filepath.Join("distribution", "forge-app")); !reflect.DeepEqual(got, want) {
		t.Fatalf("roots=%v want=%v", got, want)
	}
	bundle := filepath.Join("Forge.app", "Contents", "MacOS", "forge")
	want = []string{
		filepath.Join("Forge.app", "Contents", "MacOS", "packs"),
		filepath.Join("Forge.app", "Contents", "Resources", "packs"),
	}
	if got := stockPackRoots("workspace", bundle); !reflect.DeepEqual(got, want) {
		t.Fatalf("bundle roots=%v want=%v", got, want)
	}
	if got := stockPackRoots("workspace", filepath.Join("workspace", "forge")); len(got) != 0 {
		t.Fatalf("workspace executable exposed project packs for global installation: %v", got)
	}
	workspace := t.TempDir()
	distribution := t.TempDir()
	if err := os.Mkdir(filepath.Join(workspace, "packs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(workspace, "packs"), filepath.Join(distribution, "packs")); err != nil {
		t.Fatal(err)
	}
	if got := stockPackRoots(workspace, filepath.Join(distribution, "forge")); len(got) != 0 {
		t.Fatalf("symlinked workspace packs exposed for global installation: %v", got)
	}
}

func TestValidatePackPathsRejectsWorkspaceEscape(t *testing.T) {
	workspace := t.TempDir()
	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "parent traversal", path: "../outside.yaml"},
		{name: "absolute", path: filepath.Join(string(filepath.Separator), "tmp", "outside.yaml")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			packDir := filepath.Join(root, "hostile")
			if err := os.MkdirAll(filepath.Join(packDir, "views"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(packDir, "pack.yaml"), []byte("id: hostile\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			view := "id: hostile\nsource:\n  path: " + tc.path + "\n"
			if err := os.WriteFile(filepath.Join(packDir, "views", "hostile.yaml"), []byte(view), 0o600); err != nil {
				t.Fatal(err)
			}
			registry, err := pack.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := validatePackPaths(workspace, registry); err == nil {
				t.Fatalf("pack path %q was accepted", tc.path)
			}
		})
	}
}

func TestValidatePackPathsRejectsSymlinkEscape(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(workspace, "linked")); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	packDir := filepath.Join(root, "hostile")
	if err := os.MkdirAll(filepath.Join(packDir, "views"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "pack.yaml"), []byte("id: hostile\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "views", "hostile.yaml"), []byte("id: hostile\nsource:\n  path: linked/data.yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry, err := pack.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePackPaths(workspace, registry); err == nil {
		t.Fatal("symlink pack path escape was accepted")
	}
}

func isolatedNewConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := config.Defaults()
	cfg.Runtime.Workspace = t.TempDir()
	cfg.Store.Path = filepath.Join(t.TempDir(), "forge.db")
	off := false
	cfg.Tools.CodeIntel.Enabled = &off
	return cfg
}

func TestNewFailsClosedOnBadChecksCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".forge"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".forge", "checks.yaml"), []byte("checks: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := New(isolatedNewConfig(t))
	if err == nil {
		t.Fatal("expected malformed trusted catalog error")
	}
	if !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("err=%v kind want config", err)
	}
}

func TestNewDoesNotFailClosedOnUntrustedProjectChecks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	workspace := t.TempDir()
	forgeDir := filepath.Join(workspace, ".forge")
	if err := os.MkdirAll(forgeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(forgeDir, "checks.yaml"), []byte("checks: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := isolatedNewConfig(t)
	cfg.Runtime.Workspace = workspace
	rt, err := New(cfg)
	if ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("untrusted project catalog refused start: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
}

type trackingModel struct {
	active atomic.Int32
	max    atomic.Int32
}

type countingModel struct {
	trackingModel
	counts atomic.Int32
}

type cancelOnStreamModel struct {
	cancel context.CancelFunc
}

type rolloverModel struct {
	calls atomic.Int32
}

type unsupportedStructuredModel struct {
	*model.Fake
}

func (*unsupportedStructuredModel) Capabilities() model.Capabilities {
	return model.Capabilities{StructuredOutput: false}
}

type runtimeRunner struct {
	calls int
}

func (r *runtimeRunner) Run(context.Context, []string, execution.Options) (execution.Result, error) {
	r.calls++
	return execution.Result{}, nil
}

func (*cancelOnStreamModel) ID() string { return "cancel-on-stream" }

func (m *cancelOnStreamModel) Stream(context.Context, model.Request) (<-chan model.ModelEvent, error) {
	m.cancel()
	return nil, context.Canceled
}

func (m *countingModel) CountTokens(_ context.Context, req model.Request) (int, error) {
	m.counts.Add(1)
	return model.EstimateTokens(req.Messages) + model.EstimateToolTokens(req.Tools), nil
}

func (*rolloverModel) ID() string { return "fake" }

func (m *rolloverModel) Stream(_ context.Context, _ model.Request) (<-chan model.ModelEvent, error) {
	ch := make(chan model.ModelEvent, 2)
	if m.calls.Add(1) == 1 {
		call := &model.ToolCall{ID: "inspect", Name: "test.principal", Arguments: json.RawMessage(`{}`)}
		ch <- model.ModelEvent{Type: model.ToolCallEnd, ToolCall: call}
	} else {
		ch <- model.ModelEvent{Type: model.TextDelta, Text: "complete"}
	}
	ch <- model.ModelEvent{Type: model.CompletedEvent}
	close(ch)
	return ch, nil
}

type errorTool struct{}

type principalTool struct {
	name      string
	principal authz.Principal
}

func (errorTool) Name() string            { return "test.fail" }
func (errorTool) Description() string     { return "fail" }
func (errorTool) Schema() tool.JSONSchema { return tool.ObjectSchema("fail", nil, nil) }
func (errorTool) Execute(context.Context, json.RawMessage, tool.Runtime) (tool.Result, error) {
	return tool.Result{Content: "failed result", IsError: true}, nil
}

func (t *principalTool) Name() string {
	if t.name != "" {
		return t.name
	}
	return "test.principal"
}
func (*principalTool) Description() string     { return "capture principal" }
func (*principalTool) Schema() tool.JSONSchema { return tool.ObjectSchema("capture", nil, nil) }
func (t *principalTool) Execute(ctx context.Context, _ json.RawMessage, _ tool.Runtime) (tool.Result, error) {
	t.principal, _ = authz.PrincipalFrom(ctx)
	return tool.Result{Content: "ok"}, nil
}

func (m *trackingModel) ID() string { return "fake" }

func (m *trackingModel) Stream(ctx context.Context, _ model.Request) (<-chan model.ModelEvent, error) {
	active := m.active.Add(1)
	for {
		max := m.max.Load()
		if active <= max || m.max.CompareAndSwap(max, active) {
			break
		}
	}
	ch := make(chan model.ModelEvent, 2)
	go func() {
		defer close(ch)
		defer m.active.Add(-1)
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Millisecond):
			ch <- model.ModelEvent{Type: model.TextDelta, Text: "ok"}
			ch <- model.ModelEvent{Type: model.CompletedEvent}
		}
	}()
	return ch, nil
}

func testRuntime(t *testing.T, mdl model.Model) (*Runtime, *store.Memory) {
	t.Helper()
	cfg := config.Defaults()
	cfg.Runtime.Workspace = t.TempDir()
	cfg.Policies["test"] = config.Policy{Tools: config.ToolRules{Allow: []string{"test.*"}}}
	st := store.NewMemory()
	rt := &Runtime{
		Cfg:          cfg,
		Events:       event.NewBus(),
		Store:        st,
		Sessions:     session.NewManager(st),
		Models:       model.NewRegistry(),
		Agents:       agent.NewRegistry(),
		Tools:        tool.NewRegistry(),
		Policies:     policy.New(cfg.Policies, cfg.Runtime.Workspace),
		Sandboxes:    sandbox.NewRegistry(),
		sessionLocks: map[string]*sync.Mutex{},
	}
	rt.Models.Register("fake", mdl)
	rt.Agents.Register(agent.Agent{Name: "worker", Model: "fake", Policy: "test", MaxTurns: 2})
	rt.Graphs = &graph.Executor{
		Agents: rt.runNamedAgent,
		Tools:  rt.runNamedTool,
		Load:   rt.loadGraph,
		Events: rt.Events,
		Store:  st,
	}
	return rt, st
}

func TestSessionManagementAPIs(t *testing.T) {
	rt, st := testRuntime(t, &trackingModel{})
	ctx := context.Background()
	parent := session.New("worker", "fake")
	parent.ID = "parent"
	parent.UpdatedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	parent.Add(model.Message{Role: "user", Content: "parent"})
	parent.UpdatedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	child := session.NewChild(parent.ID, "worker", "fake")
	child.ID = "child"
	if err := st.SaveSession(ctx, parent); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSession(ctx, child); err != nil {
		t.Fatal(err)
	}

	beforeRename := parent.UpdatedAt
	if err := rt.RenameSession(ctx, parent.ID, "  Important session  "); err != nil {
		t.Fatal(err)
	}
	renamed, err := st.LoadSession(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Title != "Important session" || !renamed.UpdatedAt.After(beforeRename) {
		t.Fatalf("renamed session = %+v", renamed)
	}

	if err := rt.SetSessionPinned(ctx, parent.ID, true); err != nil {
		t.Fatal(err)
	}
	pinned, err := st.LoadSession(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pinned.PinnedAt == nil || !pinned.UpdatedAt.Equal(*pinned.PinnedAt) || pinned.PinnedAt.Location() != time.UTC {
		t.Fatalf("pinned session timestamps = updated %v pinned %v", pinned.UpdatedAt, pinned.PinnedAt)
	}
	loaded, err := rt.LoadSession(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.UpdatedAt.Equal(pinned.UpdatedAt) || !loaded.PinnedAt.Equal(*pinned.PinnedAt) {
		t.Fatalf("load mutated session timestamps: before=%+v after=%+v", pinned, loaded)
	}
	reloaded, err := st.LoadSession(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.UpdatedAt.Equal(pinned.UpdatedAt) {
		t.Fatalf("load promoted persisted session: got %v want %v", reloaded.UpdatedAt, pinned.UpdatedAt)
	}

	if err := rt.SetSessionPinned(ctx, parent.ID, false); err != nil {
		t.Fatal(err)
	}
	unpinned, err := st.LoadSession(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unpinned.PinnedAt != nil || unpinned.UpdatedAt.Before(pinned.UpdatedAt) {
		t.Fatalf("unpinned session = %+v", unpinned)
	}

	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{name: "empty title", err: rt.RenameSession(ctx, parent.ID, "  "), want: "title is required"},
		{name: "empty ID", err: rt.SetSessionPinned(ctx, "", true), want: "session ID is required"},
		{name: "rename missing", err: rt.RenameSession(ctx, "missing", "title"), want: "session missing not found"},
		{name: "pin missing", err: rt.SetSessionPinned(ctx, "missing", true), want: "session missing not found"},
		{name: "delete missing", err: rt.DeleteSession(ctx, "missing"), want: "session missing not found"},
	} {
		if test.err == nil || !strings.Contains(test.err.Error(), test.want) {
			t.Fatalf("%s error = %v, want containing %q", test.name, test.err, test.want)
		}
	}

	if err := rt.DeleteSession(ctx, parent.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{parent.ID, child.ID} {
		if sess, err := st.LoadSession(ctx, id); err != nil || sess != nil {
			t.Fatalf("session %s survived API delete: %+v err=%v", id, sess, err)
		}
	}
}

func TestLoadModelsSelectsExplicitProviderDialect(t *testing.T) {
	cfg := config.Defaults()
	cfg.Providers["local"] = config.Provider{Type: "openai", Dialect: "mtplx", BaseURL: "http://localhost/v1"}
	cfg.Models["coding"] = config.ModelProfile{Provider: "local", Model: "test-model"}
	rt := &Runtime{Cfg: cfg, Models: model.NewRegistry()}
	if err := rt.loadModels(); err != nil {
		t.Fatal(err)
	}
	mdl, err := rt.Models.Get("coding")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := mdl.(model.TokenCounter); !ok {
		t.Fatalf("model type %T does not expose exact token counting", mdl)
	}
	reporter, ok := mdl.(model.CapabilityReporter)
	if !ok || !reporter.Capabilities().SessionAffinity {
		t.Fatalf("model type %T does not expose MTPLX capabilities", mdl)
	}
}

func TestStructuredResponseFormatRespectsReportedCapabilityAndBudgetsSchema(t *testing.T) {
	output := graph.AgentOutputRequest{
		Name: "result",
		Schema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"answer": map[string]any{"type": "string"}},
		},
	}

	t.Run("unknown capability preserves native format", func(t *testing.T) {
		fake := &model.Fake{Turns: [][]model.ModelEvent{{
			{Type: model.TextDelta, Text: `{}`}, {Type: model.CompletedEvent},
		}}}
		rt, _ := testRuntime(t, fake)
		events, unsubscribe := rt.Events.Subscribe(event.EventFilter{Types: []string{event.ModelContextBudgeted}})
		defer unsubscribe()
		ag, _, err := rt.resolveAgentModel("worker")
		if err != nil {
			t.Fatal(err)
		}
		ctx := graph.WithAgentOutput(context.Background(), output)
		if err := rt.runResolvedAgent(ctx, session.New("worker", "fake"), ag, fake, ""); err != nil {
			t.Fatal(err)
		}
		if fake.Last.ResponseFormat == nil || fake.Last.ResponseFormat.Type != "json_schema" {
			t.Fatalf("response format = %+v", fake.Last.ResponseFormat)
		}
		var data map[string]any
		if err := json.Unmarshal((<-events).Data, &data); err != nil {
			t.Fatal(err)
		}
		formatCost := model.EstimateResponseFormatTokens(fake.Last.ResponseFormat)
		wantBudget := rt.Cfg.Runtime.Context.MaxTokens - rt.Cfg.Runtime.Context.ReserveTokens - formatCost
		if data["budget"] != float64(wantBudget) {
			t.Fatalf("budget = %v, want %d (schema cost %d)", data["budget"], wantBudget, formatCost)
		}
	})

	t.Run("reported unsupported omits native format", func(t *testing.T) {
		fake := &model.Fake{Turns: [][]model.ModelEvent{{
			{Type: model.TextDelta, Text: `{}`}, {Type: model.CompletedEvent},
		}}}
		mdl := &unsupportedStructuredModel{Fake: fake}
		rt, _ := testRuntime(t, mdl)
		ag, _, err := rt.resolveAgentModel("worker")
		if err != nil {
			t.Fatal(err)
		}
		ctx := graph.WithAgentOutput(context.Background(), output)
		if err := rt.runResolvedAgent(ctx, session.New("worker", "fake"), ag, mdl, ""); err != nil {
			t.Fatal(err)
		}
		if fake.Last.ResponseFormat != nil {
			t.Fatalf("response format = %+v", fake.Last.ResponseFormat)
		}
	})
}

func TestExplicitZeroTemperatureReachesModelRequest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("agents:\n  worker:\n    temperature: 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(config.LoadOptions{ConfigPath: path, Workspace: dir})
	if err != nil {
		t.Fatal(err)
	}
	fake := &model.Fake{Turns: [][]model.ModelEvent{{{Type: model.CompletedEvent}}}}
	rt, _ := testRuntime(t, fake)
	rt.Cfg.Agents = loaded.Agents
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.runResolvedAgent(context.Background(), session.New("worker", "fake"), ag, fake, ""); err != nil {
		t.Fatal(err)
	}
	if fake.Last.Temperature != 0 || !fake.Last.TemperatureSet {
		t.Fatalf("temperature = %v set=%v", fake.Last.Temperature, fake.Last.TemperatureSet)
	}
}

func TestCanceledAgentRunIsFinalized(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "forge.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Defaults()
	cfg.Runtime.Workspace = t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	mdl := &cancelOnStreamModel{cancel: cancel}
	rt := &Runtime{
		Cfg: cfg, Events: event.NewBus(), Store: st, Sessions: session.NewManager(st),
		Models: model.NewRegistry(), Agents: agent.NewRegistry(), Tools: tool.NewRegistry(),
		Policies: policy.New(nil, cfg.Runtime.Workspace), Sandboxes: sandbox.NewRegistry(),
		sessionLocks: map[string]*sync.Mutex{},
	}
	rt.Models.Register("cancel", mdl)
	rt.Agents.Register(agent.Agent{Name: "worker", Model: "cancel", MaxTurns: 1})
	sess := session.New("worker", "cancel")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	events, unsub := rt.Events.Subscribe(event.EventFilter{Types: []string{event.AgentStarted}})
	defer unsub()
	if err := rt.RunAgent(ctx, sess, "worker"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	var runID string
	select {
	case ev := <-events:
		runID = ev.RunID
	default:
		t.Fatal("missing agent start event")
	}
	run, err := st.LoadRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if run == nil || run.Status != "error" {
		t.Fatalf("run = %+v", run)
	}
}

func TestLoadModelsRejectsUnknownProviderDialect(t *testing.T) {
	cfg := config.Defaults()
	cfg.Providers["local"] = config.Provider{Type: "openai", Dialect: "typo"}
	cfg.Models["coding"] = config.ModelProfile{Provider: "local", Model: "test-model"}
	rt := &Runtime{Cfg: cfg, Models: model.NewRegistry()}
	if err := rt.loadModels(); err == nil {
		t.Fatal("expected unsupported dialect error")
	}
}

func TestFrozenRepositoryContextPersistsProvenanceUsesExactCountCacheAndEmitsEvents(t *testing.T) {
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(rt.Cfg.Runtime.Workspace, "service.go")
	if err := os.WriteFile(file, []byte("package service\nfunc NeedleSymbol() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt.Intel = codeintel.Load(rt.Cfg.Runtime.Workspace)
	if err := rt.Intel.OpenIndex(context.Background(), codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	defer rt.Intel.Close()
	store, err := rt.knowledgeStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rebuildGoldenKnowledge(t, store)
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}

	first := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(context.Background(), first, ag, mdl, "Implement")
	metadata, ok := repositoryContextMetadata(first)
	if !ok || metadata.Hash == "" || metadata.ExactTokens == nil || metadata.TokenCountMode != "exact" {
		t.Fatalf("metadata=%+v ok=%v", metadata, ok)
	}
	if first.Metadata[repositoryContextKey] != metadata.Text {
		t.Fatalf("text metadata mismatch metadata=%+v", metadata)
	}
	if strings.Contains(metadata.Text, "Repository map:") || strings.Contains(metadata.Text, "NeedleSymbol") {
		t.Fatalf("ranked map leaked into freeze: %q", metadata.Text)
	}
	if metadata.PrefixVersion != 3 {
		t.Fatalf("prefix version=%d want 3", metadata.PrefixVersion)
	}
	firstCalls := mdl.counts.Load()
	second := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(context.Background(), second, ag, mdl, "Implement")
	secondMetadata, _ := repositoryContextMetadata(second)
	if secondMetadata.CountCacheHits == 0 || mdl.counts.Load() != firstCalls {
		t.Fatalf("cache hits=%d calls before=%d after=%d", secondMetadata.CountCacheHits, firstCalls, mdl.counts.Load())
	}

	events, unsubscribe := rt.Events.Subscribe(event.EventFilter{})
	defer unsubscribe()
	first.Add(model.Message{Role: "user", Content: "Implement"})
	if err := rt.runResolvedAgent(context.Background(), first, ag, mdl, "parent-run"); err != nil {
		t.Fatal(err)
	}
	seenFrozen, seenBudgeted := false, false
	for {
		select {
		case ev := <-events:
			seenFrozen = seenFrozen || ev.Type == event.RepositoryContextFrozen
			seenBudgeted = seenBudgeted || ev.Type == event.ModelContextBudgeted
			if ev.Type == event.RepositoryContextFrozen {
				data := string(ev.Data)
				if strings.Contains(data, "NeedleSymbol") || strings.Contains(data, "--p-->") {
					t.Fatalf("repository text leaked into observability event: %s", ev.Data)
				}
				var payload map[string]any
				if err := json.Unmarshal(ev.Data, &payload); err != nil {
					t.Fatalf("frozen event data: %v", err)
				}
				if _, ok := payload["empty"]; !ok {
					t.Fatalf("frozen event missing empty: %s", ev.Data)
				}
				if _, ok := payload["trimmed"]; !ok {
					t.Fatalf("frozen event missing trimmed: %s", ev.Data)
				}
				if _, ok := payload["text"]; ok {
					t.Fatalf("frozen event leaked text: %s", ev.Data)
				}
			}
		default:
			if !seenFrozen || !seenBudgeted {
				t.Fatalf("events frozen=%v budgeted=%v", seenFrozen, seenBudgeted)
			}
			return
		}
	}
}

func TestPackEstimatedTokensLessThanSnapshot(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	body.WriteString("package service\nfunc NeedleSymbol() {}\n")
	for i := 0; i < 80; i++ {
		body.WriteString("func Helper")
		body.WriteString(strings.Repeat("A", i+1))
		body.WriteString("() {}\n")
	}
	file := filepath.Join(rt.Cfg.Runtime.Workspace, "service.go")
	if err := os.WriteFile(file, []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	rt.Intel = codeintel.Load(rt.Cfg.Runtime.Workspace)
	if err := rt.Intel.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	defer rt.Intel.Close()
	if err := rt.Intel.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	store, err := rt.knowledgeStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rebuildGoldenKnowledge(t, store)
	budget := rt.repositoryContextBudget()
	packed, err := store.Pack(ctx, knowledge.PackRequest{Query: "Implement", Budget: budget, Hops: 2})
	if err != nil {
		t.Fatal(err)
	}
	snap := rt.Intel.Snapshot(ctx, "Implement", budget)
	if packed.Estimated >= snap.EstimatedTokens {
		t.Fatalf("pack estimated %d not less than snapshot %d", packed.Estimated, snap.EstimatedTokens)
	}
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "Implement")
	meta, ok := repositoryContextMetadata(child)
	if !ok {
		t.Fatal("missing freeze metadata")
	}
	if strings.Contains(meta.Text, "Repository map:") || meta.Text == snap.Text {
		t.Fatalf("freeze used snapshot: %q", meta.Text)
	}
	if packed.Text != "" && !strings.Contains(meta.Text, "Seeds:") {
		t.Fatalf("freeze text is not the pack: %q", meta.Text)
	}
}

func TestFreezePacksSubgraph(t *testing.T) {
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	store, err := rt.knowledgeStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rebuildGoldenKnowledge(t, store)
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(context.Background(), child, ag, mdl, "Implement")
	text := child.Metadata[repositoryContextKey]
	if !strings.Contains(text, "task:task-1") {
		t.Fatalf("pack text missing task:task-1: %q", text)
	}
	if !strings.Contains(text, "--part_of-->") && !strings.Contains(text, "--uri_file-->") && !strings.Contains(text, "--claims-->") {
		t.Fatalf("pack text missing relationship: %q", text)
	}
	if strings.Contains(text, "Repository map:") || strings.Contains(text, "NeedleSymbol") {
		t.Fatalf("ranked map leaked into freeze: %q", text)
	}
	meta, ok := repositoryContextMetadata(child)
	if !ok || meta.PrefixVersion != 3 {
		t.Fatalf("prefix version=%d ok=%v", meta.PrefixVersion, ok)
	}
}

func TestPrimeDirectiveChildGetsPack(t *testing.T) {
	mdl := &trackingModel{}
	rt, st := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	store, err := rt.knowledgeStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rebuildGoldenKnowledge(t, store)
	rt.Intel = nil
	parent := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), parent); err != nil {
		t.Fatal(err)
	}
	children := &graphChildSessions{}
	ctx := graph.WithExecution(context.Background(), graph.ExecutionInfo{
		RunID: "run-1", SessionID: parent.ID, NodeID: "n1",
	})
	ctx = context.WithValue(ctx, graphChildSessionKey{}, children)
	if _, err := rt.runNamedAgent(ctx, "worker", "Implement"); err != nil {
		t.Fatal(err)
	}
	ids := children.snapshot()
	if len(ids) != 1 {
		t.Fatalf("child sessions=%v", ids)
	}
	child, err := st.LoadSession(context.Background(), ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if child == nil {
		t.Fatal("child session is nil")
	}
	text := child.Metadata[repositoryContextKey]
	if !strings.Contains(text, "task:task-1") {
		t.Fatalf("missing task:task-1: %q", text)
	}
	if !strings.Contains(text, "--part_of-->") && !strings.Contains(text, "--uri_file-->") && !strings.Contains(text, "--claims-->") {
		t.Fatalf("missing relationship: %q", text)
	}
	if strings.Contains(text, "Repository map:") {
		t.Fatalf("ranked map leaked: %q", text)
	}
}

type goldenCodeSource struct{}

func (goldenCodeSource) Generation(context.Context) string { return "gen-1" }

func (goldenCodeSource) Files(context.Context) ([]knowledge.IndexedFile, error) {
	return []knowledge.IndexedFile{{Path: "main.go", Language: "go", Hash: "abc"}}, nil
}

func (goldenCodeSource) Symbols(context.Context) ([]knowledge.CodeSymbol, error) {
	return []knowledge.CodeSymbol{{Name: "Current", Kind: "function", File: "main.go", Line: 2}}, nil
}

type goldenLifeSource struct{}

func (goldenLifeSource) Snapshot(context.Context) (knowledge.LifeSnapshot, error) {
	return knowledge.LifeSnapshot{
		ProjectID:  "proj-1",
		Milestones: []knowledge.LifeMilestone{{ID: "ms-1", Title: "M1"}},
		Phases:     []knowledge.LifePhase{{ID: "ph-1", MilestoneID: "ms-1", Title: "P1"}},
		Tasks:      []knowledge.LifeTask{{ID: "task-1", PhaseID: "ph-1", Title: "Implement", Status: "claimed"}},
		Claims:     []knowledge.LifeClaim{{ID: "claim-1", TaskID: "task-1", AttemptID: "att-1", Settled: true}},
		Attempts:   []knowledge.LifeAttempt{{ID: "att-1", ClaimID: "claim-1", TaskID: "task-1"}},
		Evidence:   []knowledge.LifeEvidence{{ID: "ev-1", TaskID: "task-1", AttemptID: "att-1", Kind: "test", URI: "main.go"}},
	}, nil
}

func rebuildGoldenKnowledge(t *testing.T, store *knowledge.Store) {
	t.Helper()
	if err := store.Rebuild(context.Background(), goldenCodeSource{}, goldenLifeSource{}); err != nil {
		t.Fatal(err)
	}
}

func TestParallelGraphAgentsUseIsolatedChildSessions(t *testing.T) {
	mdl := &trackingModel{}
	rt, st := testRuntime(t, mdl)
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	events, unsub := rt.Events.Subscribe(event.EventFilter{})
	defer unsub()
	g := &graph.Graph{
		Name: "parallel-agents",
		Nodes: map[string]graph.Node{
			"one": {ID: "one", Type: graph.TypeAgent, Agent: "worker", Prompt: "one"},
			"two": {ID: "two", Type: graph.TypeAgent, Agent: "worker", Prompt: "two"},
		},
		Edges: []graph.Edge{
			{From: graph.NodeStart, To: "one"}, {From: graph.NodeStart, To: "two"},
			{From: "one", To: graph.NodeEnd}, {From: "two", To: graph.NodeEnd},
		},
	}
	runID, _, err := rt.RunGraph(context.Background(), sess, g, "parallel.yaml", nil)
	if err != nil {
		t.Fatal(err)
	}
	if mdl.max.Load() != 2 {
		t.Fatalf("isolated session model concurrency=%d, want 2", mdl.max.Load())
	}
	loaded, err := st.LoadSession(context.Background(), sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || len(loaded.Messages) != 0 {
		t.Fatalf("parent session messages=%+v", loaded)
	}
	starts := 0
	turns := 0
	children := map[string]bool{}
	for {
		select {
		case ev := <-events:
			if ev.Type == event.AgentStarted {
				starts++
				if ev.ParentRunID != runID || ev.SessionID == sess.ID {
					t.Fatalf("agent identity=%+v", ev)
				}
				children[ev.SessionID] = true
			} else if ev.Type == event.AgentTurnCompleted {
				turns++
				if ev.ParentRunID != runID || ev.SessionID != sess.ID {
					t.Fatalf("projected turn identity=%+v", ev)
				}
			}
		default:
			if starts != 2 || turns != 2 || len(children) != 2 {
				t.Fatalf("agent starts=%d projected turns=%d", starts, turns)
			}
			for childID := range children {
				child, err := st.LoadSession(context.Background(), childID)
				if err != nil || child != nil {
					t.Fatalf("completed graph child retained: child=%+v err=%v", child, err)
				}
			}
			return
		}
	}
}

func TestResumeReusesStoredSession(t *testing.T) {
	rt, st := testRuntime(t, &trackingModel{})
	workflow := filepath.Join(rt.Cfg.Runtime.Workspace, "resume.yaml")
	if err := os.WriteFile(workflow, []byte("name: resume\nnodes:\n  work:\n    type: agent\n    agent: worker\n    prompt: resumed\nedges:\n  - from: START\n    to: work\n  - from: work\n    to: END\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	runID := "resume-run"
	input, _ := json.Marshal(graph.State{})
	now := time.Now().UTC()
	g, err := rt.loadGraph(workflow)
	if err != nil {
		t.Fatal(err)
	}
	graphHash, err := graphIdentity(g)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRun(context.Background(), store.Run{ID: runID, SessionID: sess.ID, Kind: "graph", Name: "resume", Status: "running", GraphPath: workflow, GraphHash: graphHash, InputJSON: input, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	events, unsub := rt.Events.Subscribe(event.EventFilter{})
	defer unsub()
	if _, err := rt.Resume(context.Background(), runID); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.LoadSession(context.Background(), sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || len(loaded.Messages) != 0 {
		t.Fatalf("resumed session=%+v", loaded)
	}
	for {
		select {
		case ev := <-events:
			if ev.Type != event.AgentStarted {
				continue
			}
			child, err := st.LoadSession(context.Background(), ev.SessionID)
			if err != nil || child != nil || ev.ParentRunID != runID {
				t.Fatalf("resumed child=%+v event=%+v err=%v", child, ev, err)
			}
			return
		default:
			t.Fatal("missing resumed agent event")
		}
	}
}

func TestResumeAfterMaxTurnsUsesFreshChildSession(t *testing.T) {
	mdl := &rolloverModel{}
	rt, st := testRuntime(t, mdl)
	rt.Tools.Register(&principalTool{})
	rt.Agents.Register(agent.Agent{Name: "worker", Model: "fake", Tools: []string{"test.principal"}, Policy: "test", MaxTurns: 1})
	workflow := filepath.Join(rt.Cfg.Runtime.Workspace, "rollover.yaml")
	if err := os.WriteFile(workflow, []byte("name: rollover\nnodes:\n  work:\n    type: agent\n    agent: worker\n    prompt: continue bounded work\nedges:\n  - from: START\n    to: work\n  - from: work\n    to: END\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := session.New("graph", "fake")
	if err := st.SaveSession(context.Background(), parent); err != nil {
		t.Fatal(err)
	}
	events, unsub := rt.Events.Subscribe(event.EventFilter{})
	defer unsub()
	runID, _, err := rt.RunGraphFile(context.Background(), parent, workflow, graph.State{})
	if err == nil || !strings.Contains(err.Error(), "max turns") {
		t.Fatalf("first run err=%v", err)
	}
	if _, err = rt.Resume(context.Background(), runID); err != nil {
		t.Fatal(err)
	}
	children := map[string]bool{}
	for {
		select {
		case ev := <-events:
			if ev.Type == event.AgentStarted {
				children[ev.SessionID] = true
			}
		default:
			if len(children) != 2 {
				t.Fatalf("child sessions=%v", children)
			}
			retained := 0
			for childID := range children {
				child, loadErr := st.LoadSession(context.Background(), childID)
				if loadErr != nil {
					t.Fatalf("child=%+v err=%v", child, loadErr)
				}
				if child != nil {
					retained++
					if child.ParentSessionID != parent.ID {
						t.Fatalf("child=%+v", child)
					}
				}
			}
			if retained != 1 {
				t.Fatalf("retained failed child sessions=%d, want 1", retained)
			}
			return
		}
	}
}

func TestResumeRejectsChangedGraph(t *testing.T) {
	rt, st := testRuntime(t, &trackingModel{})
	workflow := filepath.Join(rt.Cfg.Runtime.Workspace, "resume-changed.yaml")
	original := "name: resume\nnodes:\n  work:\n    type: agent\n    agent: worker\n    prompt: original\nedges:\n  - from: START\n    to: work\n  - from: work\n    to: END\n"
	if err := os.WriteFile(workflow, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := rt.loadGraph(workflow)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := graphIdentity(g)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(graph.State{})
	now := time.Now().UTC()
	if err := st.SaveRun(context.Background(), store.Run{
		ID: "changed-run", SessionID: sess.ID, Kind: "graph", Name: "resume", Status: "running",
		GraphPath: workflow, GraphHash: hash, InputJSON: input, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(original, "prompt: original", "prompt: changed", 1)
	if err := os.WriteFile(workflow, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Resume(context.Background(), "changed-run"); err == nil || !strings.Contains(err.Error(), "workflow changed") {
		t.Fatalf("error = %v", err)
	}
}

func TestFailedChildGraphCanBeIdentityCheckedAndResumed(t *testing.T) {
	rt, st := testRuntime(t, &trackingModel{})
	workspace := rt.Cfg.Runtime.Workspace
	childPath := filepath.Join(workspace, "child.yaml")
	childWorkflow := "name: child\nnodes:\n  work:\n    type: tool\n    tool: test.flaky\nedges:\n  - from: START\n    to: work\n  - from: work\n    to: END\n"
	if err := os.WriteFile(childPath, []byte(childWorkflow), 0o600); err != nil {
		t.Fatal(err)
	}
	parentPath := filepath.Join(workspace, "parent.yaml")
	parentWorkflow := "name: parent\nnodes:\n  child:\n    type: subgraph\n    graph: child.yaml\nedges:\n  - from: START\n    to: child\n  - from: child\n    to: END\n"
	if err := os.WriteFile(parentPath, []byte(parentWorkflow), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	rt.Graphs.Tools = func(context.Context, string, json.RawMessage) (string, error) {
		if calls.Add(1) == 1 {
			return "", errors.New("child failed")
		}
		return "ok", nil
	}
	events, unsubscribe := rt.Events.Subscribe(event.EventFilter{})
	defer unsubscribe()
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	parentRunID, _, err := rt.RunGraphFile(context.Background(), sess, parentPath, nil)
	if err == nil || !strings.Contains(err.Error(), "child failed") {
		t.Fatalf("parent run error=%v", err)
	}

	childRunID := ""
	for {
		select {
		case ev := <-events:
			if ev.Type == event.GraphStarted && ev.Source == "graph/child" {
				childRunID = ev.RunID
			}
		default:
			goto eventsDrained
		}
	}

eventsDrained:
	if childRunID == "" {
		t.Fatal("missing child graph run event")
	}
	childRun, err := st.LoadRun(context.Background(), childRunID)
	if err != nil {
		t.Fatal(err)
	}
	if childRun == nil || childRun.ParentRunID != parentRunID || childRun.Status != "error" || childRun.GraphHash == "" {
		t.Fatalf("failed child run=%+v", childRun)
	}
	childGraph, err := rt.loadGraph("child.yaml")
	if err != nil {
		t.Fatal(err)
	}
	wantHash, err := graphIdentity(childGraph)
	if err != nil {
		t.Fatal(err)
	}
	if childRun.GraphHash != wantHash {
		t.Fatalf("child graph hash=%q, want %q", childRun.GraphHash, wantHash)
	}

	changed := strings.Replace(childWorkflow, "tool: test.flaky", "tool: test.changed", 1)
	if err := os.WriteFile(childPath, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Resume(context.Background(), childRunID); err == nil || !strings.Contains(err.Error(), "workflow changed") {
		t.Fatalf("changed child resume error=%v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("tool calls after identity rejection=%d, want 1", calls.Load())
	}

	if err := os.WriteFile(childPath, []byte(childWorkflow), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Resume(context.Background(), childRunID); err != nil {
		t.Fatal(err)
	}
	resumed, err := st.LoadRun(context.Background(), childRunID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed == nil || resumed.Status != "ok" || resumed.GraphHash != wantHash || calls.Load() != 2 {
		t.Fatalf("resumed child=%+v tool calls=%d", resumed, calls.Load())
	}
}

func TestGraphToolUsesDeclaredAgentPrincipal(t *testing.T) {
	rt, st := testRuntime(t, &trackingModel{})
	capture := &principalTool{}
	rt.Tools.Register(capture)
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	g := &graph.Graph{
		Name: "role-tool",
		Nodes: map[string]graph.Node{
			"capture": {ID: "capture", Type: graph.TypeTool, Agent: "worker", Tool: capture.Name()},
		},
		Edges: []graph.Edge{{From: graph.NodeStart, To: "capture"}, {From: "capture", To: graph.NodeEnd}},
	}
	human := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "local-user", SessionID: sess.ID, Human: true})
	runID, _, err := rt.RunGraph(human, sess, g, "role-tool.yaml", nil)
	if err != nil {
		t.Fatal(err)
	}
	if capture.principal.AgentID != "worker" || capture.principal.SessionID != sess.ID || capture.principal.RunID != runID || capture.principal.Human {
		t.Fatalf("graph tool principal=%+v", capture.principal)
	}
}

func TestGraphLifecycleToolUsesWorkflowPolicyAndHumanPrincipal(t *testing.T) {
	rt, st := testRuntime(t, &trackingModel{})
	capture := &principalTool{name: "lifecycle.capture"}
	rt.Tools.Register(capture)
	rt.Policies = policy.New(map[string]config.Policy{
		"test":               {Tools: config.ToolRules{Allow: []string{"test.*"}}},
		"lifecycle-workflow": {Tools: config.ToolRules{Allow: []string{"lifecycle.*"}}},
	}, rt.Cfg.Runtime.Workspace)
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	g := &graph.Graph{
		Name: "lifecycle-tool",
		Nodes: map[string]graph.Node{
			"capture": {ID: "capture", Type: graph.TypeTool, Tool: capture.Name()},
		},
		Edges: []graph.Edge{{From: graph.NodeStart, To: "capture"}, {From: "capture", To: graph.NodeEnd}},
	}
	human := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "local-user", SessionID: sess.ID, Human: true})
	if _, _, err := rt.RunGraph(human, sess, g, "lifecycle-tool.yaml", nil); err != nil {
		t.Fatal(err)
	}
	if !capture.principal.Human || capture.principal.AgentID != "local-user" {
		t.Fatalf("lifecycle principal=%+v", capture.principal)
	}
}

func TestGraphAgentToolsUseGraphOperationalPrincipal(t *testing.T) {
	mdl := &model.Fake{Turns: [][]model.ModelEvent{
		{
			{Type: model.ToolCallStart, ToolCall: &model.ToolCall{ID: "capture", Name: "test.principal", Arguments: json.RawMessage(`{}`)}},
			{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: "capture", Name: "test.principal", Arguments: json.RawMessage(`{}`)}},
			{Type: model.CompletedEvent},
		},
		{{Type: model.TextDelta, Text: "ok"}, {Type: model.CompletedEvent}},
	}}
	rt, st := testRuntime(t, mdl)
	capture := &principalTool{}
	rt.Tools.Register(capture)
	rt.Agents.Register(agent.Agent{Name: "worker", Model: "fake", Tools: []string{capture.Name()}, Policy: "test", MaxTurns: 2})
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	g := &graph.Graph{
		Name: "operational-agent",
		Nodes: map[string]graph.Node{
			"work": {ID: "work", Type: graph.TypeAgent, Agent: "worker", Prompt: "work"},
		},
		Edges: []graph.Edge{{From: graph.NodeStart, To: "work"}, {From: "work", To: graph.NodeEnd}},
	}
	runID, _, err := rt.RunGraph(context.Background(), sess, g, "operational-agent.yaml", nil)
	if err != nil {
		t.Fatal(err)
	}
	if capture.principal.AgentID != "worker" || capture.principal.SessionID != sess.ID || capture.principal.RunID != runID || capture.principal.Human {
		t.Fatalf("agent tool principal=%+v", capture.principal)
	}
}

func TestGraphNeedsModelIgnoresRoleBoundToolNodes(t *testing.T) {
	toolOnly := &graph.Graph{Nodes: map[string]graph.Node{
		"claim": {ID: "claim", Type: graph.TypeTool, Agent: "executor", Tool: "lifecycle.task"},
	}}
	if GraphNeedsModel(toolOnly) {
		t.Fatal("role-bound tool node should not require a model")
	}
	toolOnly.Nodes["work"] = graph.Node{ID: "work", Type: graph.TypeAgent, Agent: "executor"}
	if !GraphNeedsModel(toolOnly) {
		t.Fatal("agent node should require a model")
	}
}

func TestNamedToolPropagatesErrorResult(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	rt.Agents.Register(agent.Agent{Name: "default", Model: "fake", Policy: "test"})
	rt.Tools.Register(errorTool{})
	_, err := rt.runNamedTool(context.Background(), "test.fail", json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("expected failed tool result to return an error")
	}
}

func TestExecuteToolInjectsAgentPrincipalAndDirectGraphPreservesHuman(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	capture := &principalTool{}
	rt.Tools.Register(capture)
	ag := agent.Agent{Name: "worker", Policy: "test"}
	sess := session.New("worker", "fake")
	if _, err := rt.executeTool(context.Background(), ag, sess, "run-1", model.ToolCall{Name: capture.Name(), Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if capture.principal.AgentID != "worker" || capture.principal.SessionID != sess.ID || capture.principal.RunID != "run-1" || capture.principal.Human {
		t.Fatalf("agent principal=%+v", capture.principal)
	}
	human := authz.Principal{AgentID: "local-user", SessionID: sess.ID, Human: true}
	ctx := authz.WithPrincipal(context.Background(), human)
	if _, err := rt.executeTool(ctx, ag, sess, "run-2", model.ToolCall{Name: capture.Name(), Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if capture.principal.AgentID != "worker" || capture.principal.Human {
		t.Fatalf("agent call retained human privilege: %+v", capture.principal)
	}
	if _, err := rt.executeToolAs(ctx, ag, sess, "run-3", model.ToolCall{Name: capture.Name(), Arguments: json.RawMessage(`{}`)}, true); err != nil {
		t.Fatal(err)
	}
	if capture.principal.AgentID != human.AgentID || !capture.principal.Human || capture.principal.RunID != "run-3" {
		t.Fatalf("direct graph principal=%+v", capture.principal)
	}
}

func TestModelToolBridgeRequiresAdvertisedContextButDirectExecutionDoesNot(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	capture := &principalTool{}
	rt.Tools.Register(capture)
	ag := agent.Agent{Name: "worker", Tools: []string{capture.Name()}, Policy: "test"}
	sess := session.New("worker", "fake")
	bridge := toolBridge{rt: rt, agent: ag, sess: sess, runID: "model-run"}
	call := model.ToolCall{Name: capture.Name(), Arguments: json.RawMessage(`{}`)}
	if _, err := bridge.Execute(context.Background(), call); err == nil || !strings.Contains(err.Error(), "advertised tool set") {
		t.Fatalf("bridge error=%v", err)
	}
	if _, err := rt.executeToolAs(context.Background(), ag, sess, "graph-run", call, false); err != nil {
		t.Fatalf("direct tool execution failed: %v", err)
	}
	if capture.principal.RunID != "graph-run" {
		t.Fatalf("direct principal=%+v", capture.principal)
	}
}

func TestResolveAgentModelRejectsUnmatchedToolPattern(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	ag, err := rt.Agents.Get("worker")
	if err != nil {
		t.Fatal(err)
	}
	ag.Tools = []string{"missing.*"}
	rt.Agents.Register(ag)

	_, _, err = rt.resolveAgentModel("worker")
	if err == nil || !strings.Contains(err.Error(), `tool pattern "missing.*" matches no registered tool`) {
		t.Fatalf("resolve error = %v", err)
	}
}

func TestResolveAgentModelRejectsPolicyDeniedTool(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	rt.Tools.RegisterEffect(&tool.Fake{ToolName: "other.read"}, tool.EffectReadOnly)
	ag, err := rt.Agents.Get("worker")
	if err != nil {
		t.Fatal(err)
	}
	ag.Tools = []string{"other.read"}
	rt.Agents.Register(ag)

	_, _, err = rt.resolveAgentModel("worker")
	if err == nil || !strings.Contains(err.Error(), `denied by policy "test"`) {
		t.Fatalf("resolve error = %v", err)
	}
}

func TestResolveAgentModelFreezesConcreteToolNames(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	rt.Tools.RegisterEffect(&tool.Fake{ToolName: "test.beta"}, tool.EffectReadOnly)
	rt.Tools.RegisterEffect(&tool.Fake{ToolName: "test.alpha"}, tool.EffectReadOnly)
	ag, err := rt.Agents.Get("worker")
	if err != nil {
		t.Fatal(err)
	}
	ag.Tools = []string{"test.*"}
	rt.Agents.Register(ag)

	resolved, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"test.alpha", "test.beta"}
	if !reflect.DeepEqual(resolved.Tools, want) {
		t.Fatalf("tools = %v, want %v", resolved.Tools, want)
	}
}

func TestToolStartedEventDoesNotExposeArguments(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	capture := &principalTool{}
	rt.Tools.Register(capture)
	events, unsub := rt.Events.Subscribe(event.EventFilter{Types: []string{event.ToolStarted}})
	defer unsub()
	secret := json.RawMessage(`{"token":"do-not-persist"}`)
	ag := agent.Agent{Name: "worker", Policy: "test"}
	sess := session.New("worker", "fake")
	if _, err := rt.executeTool(context.Background(), ag, sess, "run", model.ToolCall{Name: capture.Name(), Arguments: secret}); err != nil {
		t.Fatal(err)
	}
	ev := <-events
	var data map[string]any
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatal(err)
	}
	if _, ok := data["arguments"]; ok {
		t.Fatalf("raw arguments published: %+v", data)
	}
	if data["argument_bytes"] != float64(len(secret)) || data["argument_sha256"] == "" {
		t.Fatalf("argument metadata = %+v", data)
	}
}

func TestToolLifecycleEventsCarryCorrelationStatusAndDuration(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	capture := &principalTool{}
	rt.Tools.Register(capture)
	events, unsub := rt.Events.Subscribe(event.EventFilter{Types: []string{event.ToolStarted, event.ToolOutput, event.ToolCompleted}})
	defer unsub()
	call := model.ToolCall{ID: "call-1", Name: capture.Name(), Arguments: json.RawMessage(`{}`)}
	if _, err := rt.executeTool(context.Background(), agent.Agent{Name: "worker", Policy: "test"}, session.New("worker", "fake"), "run", call); err != nil {
		t.Fatal(err)
	}
	for _, wantStatus := range []string{"running", "running", "complete"} {
		ev := <-events
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatal(err)
		}
		if data["call_id"] != call.ID || data["tool"] != call.Name || data["status"] != wantStatus {
			t.Fatalf("event %s data=%+v", ev.Type, data)
		}
		if _, ok := data["duration_ms"]; !ok {
			t.Fatalf("event %s missing duration: %+v", ev.Type, data)
		}
	}
}

func TestLifecycleGateRequiresAuthorizedWork(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	rt.Tools.RegisterEffect(&tool.Fake{ToolName: "custom.mutate"}, tool.EffectMutation)
	rt.Tools.RegisterEffect(&tool.Fake{ToolName: "custom.command"}, tool.EffectCommand)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	ctx := authz.WithPrincipal(context.Background(), authz.Principal{AgentID: "executor", SessionID: "session-1", RunID: "run-1"})
	err := rt.authorizeLifecycleTool(ctx, agent.Agent{Name: "executor", LifecycleGated: true}, "custom.mutate")
	if !ferr.IsKind(err, ferr.KindLifecycle) {
		t.Fatalf("write gate error=%v", err)
	}
	err = rt.authorizeLifecycleTool(ctx, agent.Agent{Name: "verifier", LifecycleGated: true}, "custom.command")
	if !ferr.IsKind(err, ferr.KindLifecycle) {
		t.Fatalf("command gate error=%v", err)
	}
	if err := rt.authorizeLifecycleTool(ctx, agent.Agent{Name: "worker"}, "custom.mutate"); err != nil {
		t.Fatalf("non-lifecycle agent unexpectedly gated: %v", err)
	}
}

func TestPlanningServiceStartsFreshAndIsReused(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	service, err := rt.planningService(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	items, err := service.ListBacklog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items=%+v", items)
	}
	again, err := rt.planningService(context.Background())
	if err != nil || again != service {
		t.Fatalf("planning service was not reused: again=%p service=%p err=%v", again, service, err)
	}
	if err := rt.Planning.Close(); err != nil {
		t.Fatal(err)
	}
	rt.Planning = nil
}

func TestToolRuntimeHooksUseAgentPolicyAndSandboxInsteadOfHost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	rt, _ := testRuntime(t, &trackingModel{})
	host := &runtimeRunner{}
	rt.Intel = codeintel.LoadWithRunner(rt.Cfg.Runtime.Workspace, host)
	rt.Hooks = hooks.LoadWithRunner(rt.Cfg.Runtime.Workspace, rt.Intel, host)
	box := &sandbox.Fake{BoxName: "scoped"}
	rt.Sandboxes.Register("scoped", box)
	bridge := &toolRuntime{rt: rt, agent: agent.Agent{Name: "worker", Policy: "test", Sandbox: "scoped"}, runID: "run", sessionID: "session"}

	if got := bridge.Hook(context.Background(), hooks.OnAfterWrite, "main.go"); got != "formatted main.go" {
		t.Fatalf("hook output=%q", got)
	}
	if host.calls != 0 || !reflect.DeepEqual(box.Last.Command, []string{"gofmt", "-w", "main.go"}) {
		t.Fatalf("host calls=%d sandbox command=%v", host.calls, box.Last.Command)
	}
	if box.Last.WorkDir != rt.Cfg.Runtime.Workspace || box.Last.MaxOutputBytes <= 0 {
		t.Fatalf("sandbox spec=%+v", box.Last)
	}

	configured := rt.Cfg.Policies["test"]
	configured.Commands.Deny = []string{"gofmt"}
	rt.Cfg.Policies["test"] = configured
	rt.Policies = policy.New(rt.Cfg.Policies, rt.Cfg.Runtime.Workspace)
	box.Last = sandbox.ExecutionSpec{}
	if got := bridge.Hook(context.Background(), hooks.OnAfterWrite, "main.go"); !strings.Contains(got, "command denied") {
		t.Fatalf("denied hook output=%q", got)
	}
	if len(box.Last.Command) != 0 || host.calls != 0 {
		t.Fatalf("denied command reached execution: host=%d sandbox=%v", host.calls, box.Last.Command)
	}
}

func TestToolRuntimeExecutionEnforcesCommandPolicyAndRedactsEvent(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	box := &sandbox.Fake{BoxName: "scoped"}
	rt.Sandboxes.Register("scoped", box)
	configured := rt.Cfg.Policies["test"]
	configured.Commands.Deny = []string{"secret-command"}
	rt.Cfg.Policies["test"] = configured
	rt.Policies = policy.New(rt.Cfg.Policies, rt.Cfg.Runtime.Workspace)
	bridge := &toolRuntime{rt: rt, agent: agent.Agent{Name: "worker", Policy: "test", Sandbox: "scoped"}, runID: "run", sessionID: "session"}

	if _, err := bridge.Run(context.Background(), []string{"secret-command", "token-value"}, tool.ExecOpts{}); err == nil {
		t.Fatal("expected central command denial")
	}
	if len(box.Last.Command) != 0 {
		t.Fatalf("denied command reached sandbox: %v", box.Last.Command)
	}

	events, unsubscribe := rt.Events.Subscribe(event.EventFilter{Types: []string{event.SandboxStarted}})
	defer unsubscribe()
	if _, err := bridge.Run(context.Background(), []string{"go", "version", "token-value"}, tool.ExecOpts{}); err != nil {
		t.Fatal(err)
	}
	ev := <-events
	var data map[string]any
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatal(err)
	}
	if _, exposed := data["command"]; exposed || data["command_bytes"] == nil || data["command_sha256"] == "" {
		t.Fatalf("sandbox event data=%+v", data)
	}
}

func TestPersistEventsSanitizesOutputBeforeStore(t *testing.T) {
	st := store.NewMemory()
	sess := session.New("worker", "fake")
	if err := st.SaveSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{Store: st}
	ch := make(chan event.Event, 1)
	rt.persistWG.Add(1)
	go rt.persistEvents(ch)
	ch <- event.New(event.SandboxOutput, "sandbox/test", "run", sess.ID, map[string]any{
		"stdout": "Authorization: Bearer persisted-secret",
		"nested": map[string]any{"api_key": "nested-persisted-secret"},
	})
	close(ch)
	rt.persistWG.Wait()

	events, err := st.ListEvents(context.Background(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("persisted events=%d", len(events))
	}
	data := string(events[0].Data)
	if strings.Contains(data, "persisted-secret") || !strings.Contains(data, `"api_key":"***"`) {
		t.Fatalf("persisted data was not sanitized: %s", data)
	}
}

func TestMaintainLifeAfterLifecycleTool(t *testing.T) {
	ctx := context.Background()
	rt, _ := testRuntime(t, &trackingModel{})
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	store, err := rt.knowledgeStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rebuildGoldenKnowledge(t, store)
	allowTestTools(t, rt, "lifecycle.*")
	lifecycle.Register(rt.Tools, rt.planningService, rt.Checks)

	ag, mdl, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New(ag.Name, ag.Model)
	start, err := rt.executeTool(ctx, ag, sess, "run-life", model.ToolCall{
		ID: "start", Name: "lifecycle.project", Arguments: json.RawMessage(`{"action":"start","name":"Example"}`),
	})
	if err != nil || start.IsError {
		t.Fatalf("start project: err=%v result=%+v", err, start)
	}
	save, err := rt.executeTool(ctx, ag, sess, "run-life", model.ToolCall{
		ID: "brief", Name: "lifecycle.project", Arguments: json.RawMessage(`{"action":"save_brief","body":"Build the authority"}`),
	})
	if err != nil || save.IsError {
		t.Fatalf("save brief: err=%v result=%+v", err, save)
	}
	var brief planning.Brief
	if err := json.Unmarshal([]byte(save.Content), &brief); err != nil || brief.ID == "" {
		t.Fatalf("brief payload=%q err=%v", save.Content, err)
	}
	briefNode := knowledge.NodeID("brief", brief.ID)
	if !knowledgeHasNode(t, rt.Knowledge, briefNode) {
		t.Fatalf("knowledge missing %s after lifecycle.project save_brief", briefNode)
	}
	if !knowledgeHasNode(t, rt.Knowledge, knowledge.NodeID("file", "main.go")) {
		t.Fatal("MaintainLife dropped golden file:main.go")
	}

	stats, err := rt.Knowledge.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Triples == 0 {
		t.Fatal("expected populated knowledge before freeze")
	}
	rt.Intel = nil
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "Implement")
	if !knowledgeHasNode(t, rt.Knowledge, knowledge.NodeID("file", "main.go")) {
		t.Fatal("freeze rebuilt populated knowledge and dropped file:main.go")
	}

	status, err := rt.executeTool(ctx, ag, sess, "run-life", model.ToolCall{
		ID: "status", Name: "lifecycle.status", Arguments: json.RawMessage(`{}`),
	})
	if err != nil || status.IsError {
		t.Fatalf("lifecycle.status: err=%v result=%+v", err, status)
	}

	t.Run("failOpenKeepsPlanningRow", func(t *testing.T) {
		rt2, _ := testRuntime(t, &trackingModel{})
		if err := project.Init(rt2.Cfg.Runtime.Workspace); err != nil {
			t.Fatal(err)
		}
		allowTestTools(t, rt2, "lifecycle.*")
		lifecycle.Register(rt2.Tools, rt2.planningService, rt2.Checks)
		svc, err := rt2.planningService(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.StartProject(ctx, planning.StartProjectInput{Name: "Example"}); err != nil {
			t.Fatal(err)
		}
		if err := rt2.RebuildKnowledge(ctx); err != nil {
			t.Fatal(err)
		}
		if err := rt2.Knowledge.Close(); err != nil {
			t.Fatal(err)
		}
		ag2, _, err := rt2.resolveAgentModel("worker")
		if err != nil {
			t.Fatal(err)
		}
		sess2 := session.New(ag2.Name, ag2.Model)
		res, err := rt2.executeTool(ctx, ag2, sess2, "run-failopen", model.ToolCall{
			ID: "brief", Name: "lifecycle.project", Arguments: json.RawMessage(`{"action":"save_brief","body":"Keep the claim"}`),
		})
		if err != nil || res.IsError {
			t.Fatalf("save brief with closed knowledge: err=%v IsError=%v content=%q", err, res.IsError, res.Content)
		}
		got, err := svc.CurrentBrief(ctx)
		if err != nil || got == nil || got.Body != "Keep the claim" {
			t.Fatalf("planning brief missing after maintain failure: %+v err=%v", got, err)
		}
	})
}

func TestMaintainCodeAfterFileWrite(t *testing.T) {
	ctx := context.Background()
	rt, _ := testRuntime(t, &trackingModel{})
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	store, err := rt.knowledgeStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rebuildGoldenKnowledge(t, store)
	openWorkspaceIntel(t, rt)
	allowTestTools(t, rt, "files.write")
	files.Register(rt.Tools, files.Options{Index: rt.Intel})

	if err := os.WriteFile(filepath.Join(rt.Cfg.Runtime.Workspace, "skipped.go"), []byte("package skipped\nfunc Skip() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rt.Intel.MarkDirty("skipped.go"); err != nil {
		t.Fatal(err)
	}
	if knowledgeHasNode(t, rt.Knowledge, knowledge.NodeID("file", "skipped.go")) {
		t.Fatal("MarkDirty without RefreshPath must not MaintainKnowledgeCode")
	}

	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New(ag.Name, ag.Model)
	args, err := json.Marshal(map[string]string{
		"path":    "extra.go",
		"content": "package extra\nfunc Extra() {}\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := rt.executeTool(ctx, ag, sess, "run-write", model.ToolCall{
		ID: "write", Name: "files.write", Arguments: args,
	})
	if err != nil || res.IsError {
		t.Fatalf("files.write: err=%v result=%+v", err, res)
	}
	if !knowledgeHasNode(t, rt.Knowledge, knowledge.NodeID("file", "extra.go")) {
		t.Fatal("knowledge missing file:extra.go after files.write")
	}
	if !knowledgeHasNode(t, rt.Knowledge, knowledge.NodeID("file", "main.go")) {
		t.Fatal("files.write maintain dropped golden file:main.go")
	}
}

func TestMaintainCodeAfterFilePatch(t *testing.T) {
	ctx := context.Background()
	rt, _ := testRuntime(t, &trackingModel{})
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rt.Cfg.Runtime.Workspace, "main.go"), []byte("package main\nfunc Current() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rt.Cfg.Runtime.Workspace, "extra.go"), []byte("package extra\n\nfunc OldName() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	openWorkspaceIntel(t, rt)
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	stats, err := rt.Knowledge.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Triples == 0 {
		t.Fatal("expected populated knowledge before patch")
	}
	allowTestTools(t, rt, "files.patch")
	codeintel.Register(rt.Tools, rt.Intel)

	ag, mdl, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New(ag.Name, ag.Model)
	diff := "--- a/extra.go\n+++ b/extra.go\n@@ -1,3 +1,3 @@\n package extra\n \n-func OldName() {}\n+func NewName() {}\n"
	args, err := json.Marshal(map[string]string{"diff": diff})
	if err != nil {
		t.Fatal(err)
	}
	res, err := rt.executeTool(ctx, ag, sess, "run-patch", model.ToolCall{
		ID: "patch", Name: "files.patch", Arguments: args,
	})
	if err != nil || res.IsError {
		t.Fatalf("files.patch: err=%v result=%+v", err, res)
	}
	extra := knowledge.NodeID("file", "extra.go")
	if !knowledgeHasNode(t, rt.Knowledge, extra) {
		t.Fatal("knowledge missing file:extra.go after files.patch")
	}
	packed, err := rt.Knowledge.Pack(ctx, knowledge.PackRequest{Seeds: []string{extra}, Budget: 4000, Hops: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(packed.Text, "NewName") {
		t.Fatalf("patched graph missing NewName: %q", packed.Text)
	}
	if strings.Contains(packed.Text, "OldName") {
		t.Fatalf("patched graph kept OldName: %q", packed.Text)
	}
	if !knowledgeHasNode(t, rt.Knowledge, knowledge.NodeID("file", "main.go")) {
		t.Fatal("files.patch maintain dropped unrelated file:main.go")
	}

	rt.Intel = nil
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "Implement")
	if !knowledgeHasNode(t, rt.Knowledge, extra) {
		t.Fatal("freeze rebuilt populated knowledge and dropped file:extra.go")
	}
}

func openWorkspaceIntel(t *testing.T, rt *Runtime) {
	t.Helper()
	ctx := context.Background()
	workspace := rt.Cfg.Runtime.Workspace
	if _, err := os.Stat(filepath.Join(workspace, "main.go")); err != nil {
		if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\nfunc Current() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := codeintel.Load(workspace)
	if err := catalog.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "codeintel.db")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = catalog.Close()
	})
	if err := catalog.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	rt.Intel = catalog
}

func allowTestTools(t *testing.T, rt *Runtime, extra ...string) {
	t.Helper()
	pol := rt.Cfg.Policies["test"]
	pol.Tools.Allow = append(append([]string{}, pol.Tools.Allow...), extra...)
	pol.Filesystem.Read = []string{"workspace/**"}
	pol.Filesystem.Write = []string{"workspace/**"}
	rt.Cfg.Policies["test"] = pol
	rt.Policies = policy.New(rt.Cfg.Policies, rt.Cfg.Runtime.Workspace)
}

func knowledgeHasNode(t *testing.T, store *knowledge.Store, nodeID string) bool {
	t.Helper()
	packed, err := store.Pack(context.Background(), knowledge.PackRequest{
		Seeds:  []string{nodeID},
		Budget: 4000,
		Hops:   2,
	})
	if err != nil {
		t.Fatal(err)
	}
	return !packed.Empty && strings.Contains(packed.Text, nodeID)
}

func TestPromptModes(t *testing.T) {
	for _, mode := range []PromptMode{Ask, Plan, Execute, 99} {
		call := &model.ToolCall{ID: "capture", Name: "test.principal", Arguments: json.RawMessage(`{}`)}
		fake := &model.Fake{Turns: [][]model.ModelEvent{
			{{Type: model.ToolCallStart, ToolCall: call}, {Type: model.ToolCallEnd, ToolCall: call}, {Type: model.CompletedEvent}},
			{{Type: model.TextDelta, Text: "ok"}, {Type: model.CompletedEvent}},
		}}
		rt, _ := testRuntime(t, fake)
		capture := &principalTool{}
		rt.Tools.Register(capture)
		rt.Agents.Register(agent.Agent{Name: "worker", Model: "fake", Tools: []string{capture.Name()}, Policy: "test", MaxTurns: 2})
		s := session.New("worker", "fake")
		err := rt.PromptWithMode(t.Context(), s, "worker", "help", mode)
		switch mode {
		case Execute:
			if err != nil || capture.principal.AgentID != "worker" {
				t.Fatal(err, capture)
			}
		case Ask, Plan:
			if err == nil || len(s.Messages) != 1 || len(fake.Last.Tools) != 0 || capture.principal.AgentID != "" {
				t.Fatal(mode, err, s.Messages)
			}
			if len(fake.Last.Messages) == 0 || strings.Contains(fake.Last.Messages[0].Content, "proposed plan") != (mode == Plan) {
				t.Fatal(fake.Last.Messages)
			}
			if err = rt.PromptWithMode(t.Context(), s, "worker", "again", Execute); err != nil || len(fake.Last.Tools) != 1 {
				t.Fatal(err, fake.Last.Tools)
			}
		default:
			if err == nil || len(s.Messages) != 0 {
				t.Fatal("invalid mode accepted")
			}
		}
	}
}
