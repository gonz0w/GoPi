package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forge/internal/event"
	"forge/internal/ferr"
	"forge/internal/model"
	"forge/internal/session"
	"forge/internal/tool"
)

type fakeExec struct {
	mu      sync.Mutex
	specs   []model.ToolSpec
	calls   []model.ToolCall
	effects map[string]tool.Effect
}

type retryOnceModel struct {
	calls    int
	requests []model.Request
}

type idleOnceModel struct {
	calls int
}

func (m *retryOnceModel) ID() string { return "retry" }
func (m *retryOnceModel) Stream(_ context.Context, req model.Request) (<-chan model.ModelEvent, error) {
	m.calls++
	m.requests = append(m.requests, req)
	if m.calls == 1 {
		err := ferr.Provider("busy", "retry")
		err.Retryable = true
		return nil, err
	}
	ch := make(chan model.ModelEvent, 2)
	ch <- model.ModelEvent{Type: model.TextDelta, Text: "ok"}
	ch <- model.ModelEvent{Type: model.CompletedEvent}
	close(ch)
	return ch, nil
}

func (m *idleOnceModel) ID() string { return "idle-once" }
func (m *idleOnceModel) Stream(ctx context.Context, _ model.Request) (<-chan model.ModelEvent, error) {
	m.calls++
	ch := make(chan model.ModelEvent, 2)
	if m.calls == 1 {
		go func() {
			<-ctx.Done()
			close(ch)
		}()
		return ch, nil
	}
	ch <- model.ModelEvent{Type: model.TextDelta, Text: "recovered"}
	ch <- model.ModelEvent{Type: model.CompletedEvent}
	close(ch)
	return ch, nil
}

func (f *fakeExec) Specs() []model.ToolSpec { return f.specs }
func (f *fakeExec) Execute(_ context.Context, call model.ToolCall) (tool.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return tool.Result{Content: "ok:" + call.Name}, nil
}
func (f *fakeExec) Effect(name string) (tool.Effect, error) {
	if effect, ok := f.effects[name]; ok {
		return effect, nil
	}
	return tool.EffectMutation, nil
}

func TestRunTextOnly(t *testing.T) {
	bus := event.NewBus()
	sess := session.New("default", "fake")
	sess.Add(model.Message{Role: "user", Content: "hi"})
	m := &model.Fake{Turns: [][]model.ModelEvent{
		{{Type: model.TextDelta, Text: "hello"}, {Type: model.CompletedEvent}},
	}}
	if err := Run(context.Background(), Params{
		Agent:   Agent{Name: "default", SystemPrompt: "sys"},
		Session: sess, Model: m, Events: bus,
	}); err != nil {
		t.Fatal(err)
	}
	if sess.LastAssistant() != "hello" {
		t.Fatalf("got %q", sess.LastAssistant())
	}
	if sess.HasSystem() {
		t.Fatal("system prompt should not persist in shared session")
	}
}

func TestRunUsesActiveAgentSystemPrompt(t *testing.T) {
	bus := event.NewBus()
	sess := session.New("first", "fake")
	sess.Add(model.Message{Role: "system", Content: "stale"})
	sess.Add(model.Message{Role: "user", Content: "hi"})
	var got model.Request
	m := &model.Fake{Handler: func(req model.Request) []model.ModelEvent {
		got = req
		return []model.ModelEvent{{Type: model.TextDelta, Text: "ok"}, {Type: model.CompletedEvent}}
	}}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "second", SystemPrompt: "active"}, Session: sess, Model: m, Events: bus,
	}); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) == 0 || got.Messages[0].Role != "system" || got.Messages[0].Content != "active" {
		t.Fatalf("messages=%+v", got.Messages)
	}
	for _, msg := range got.Messages[1:] {
		if msg.Role == "system" {
			t.Fatalf("stale system message leaked: %+v", got.Messages)
		}
	}
}

func TestRunCompactsAtSoftCeilingAndReportsCategories(t *testing.T) {
	bus := event.NewBus()
	events, unsubscribe := bus.Subscribe(event.EventFilter{Types: []string{event.ModelContextBudgeted}})
	defer unsubscribe()
	sess := session.New("worker", "fake")
	for _, content := range []string{strings.Repeat("a", 220), strings.Repeat("b", 220), strings.Repeat("c", 40)} {
		sess.Add(model.Message{Role: "user", Content: content})
	}
	tools := &fakeExec{specs: []model.ToolSpec{{Name: "read", Description: "read data"}}}
	active := activeMessages("instructions", "repository", sess.Messages)
	before := model.EstimateTokens(active) + model.EstimateToolTokens(tools.specs)
	maxTokens := before + 10
	var request model.Request
	mdl := &model.Fake{Handler: func(req model.Request) []model.ModelEvent {
		request = req
		return []model.ModelEvent{{Type: model.TextDelta, Text: "ok"}, {Type: model.CompletedEvent}}
	}}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker", SystemPrompt: "instructions", SkillBodies: 1, SkillMenu: 2}, Session: sess, Model: mdl, Tools: tools, Events: bus,
		RepositoryContext: "repository", MaxTokens: maxTokens,
	}); err != nil {
		t.Fatal(err)
	}
	target := maxTokens * proactiveContextPercent / 100
	if got := model.EstimateTokens(request.Messages) + model.EstimateToolTokens(request.Tools); got > target || !hasCompactionNote(request.Messages) {
		t.Fatalf("request tokens=%d target=%d messages=%+v", got, target, request.Messages)
	}
	var data map[string]any
	if err := json.Unmarshal((<-events).Data, &data); err != nil {
		t.Fatal(err)
	}
	if data["compacted"] != true || data["target_budget"] != float64(target) || data["budget"] != float64(maxTokens) {
		t.Fatalf("budget telemetry=%+v", data)
	}
	summary := data["context_summary"].(map[string]any)
	sent := 0
	for _, msg := range request.Messages {
		if msg.Role != "system" {
			sent++
		}
	}
	if summary["messages"] != float64(sent) || summary["excluded"] != float64(3-sent) || summary["tools"] != float64(len(request.Tools)) || summary["skill_bodies"] != float64(1) || summary["skill_menu"] != float64(2) {
		t.Fatal(summary)
	}
	beforeCategories, ok := data["before_categories"].(map[string]any)
	if !ok {
		t.Fatalf("before categories=%T", data["before_categories"])
	}
	for _, category := range []string{"instructions", "repository", "conversation", "tools"} {
		if _, ok := beforeCategories[category]; !ok {
			t.Fatalf("missing context category %q: %+v", category, beforeCategories)
		}
	}
}

func TestRunForwardsStructuredResponseFormat(t *testing.T) {
	bus := event.NewBus()
	sess := session.New("worker", "fake")
	sess.Add(model.Message{Role: "user", Content: "plan"})
	var request model.Request
	mdl := &model.Fake{Handler: func(req model.Request) []model.ModelEvent {
		request = req
		return []model.ModelEvent{{Type: model.TextDelta, Text: `{"result":"ok"}`}, {Type: model.CompletedEvent}}
	}}
	format := &model.ResponseFormat{Type: "json_schema", Name: "result", Schema: map[string]any{"type": "object"}, Strict: true}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: bus, ResponseFormat: format,
	}); err != nil {
		t.Fatal(err)
	}
	if request.ResponseFormat != format {
		t.Fatalf("response format = %+v", request.ResponseFormat)
	}
}

func TestRunUsesFrozenRepositoryContextAsStablePrefix(t *testing.T) {
	bus := event.NewBus()
	sess := session.New("worker", "fake")
	sess.Add(model.Message{Role: "user", Content: "inspect"})
	var requests []model.Request
	mdl := &model.Fake{Handler: func(req model.Request) []model.ModelEvent {
		requests = append(requests, req)
		if len(requests) == 1 {
			return []model.ModelEvent{
				{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: "1", Name: "files.read", Arguments: json.RawMessage(`{"path":"a.go"}`)}},
				{Type: model.CompletedEvent},
			}
		}
		return []model.ModelEvent{{Type: model.TextDelta, Text: "done"}, {Type: model.CompletedEvent}}
	}}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker", SystemPrompt: "instructions", MaxTurns: 2}, Session: sess, Model: mdl,
		Tools: &fakeExec{specs: []model.ToolSpec{{Name: "files.read"}}}, Events: bus,
		RepositoryContext: "a.go\n  func Relevant\n",
	}); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || len(requests[0].Messages) == 0 || len(requests[1].Messages) == 0 {
		t.Fatalf("requests=%+v", requests)
	}
	want := "instructions\n\nRepository context (frozen for this session; use code tools or file reads for current state):\na.go\n  func Relevant\n"
	if requests[0].Messages[0].Content != want || requests[1].Messages[0].Content != want {
		t.Fatalf("unstable context: first=%q second=%q", requests[0].Messages[0].Content, requests[1].Messages[0].Content)
	}
	if sess.HasSystem() {
		t.Fatal("repository context should not persist as a conversation message")
	}
}

func TestRunToolThenText(t *testing.T) {
	bus := event.NewBus()
	sess := session.New("default", "fake")
	sess.Add(model.Message{Role: "user", Content: "write"})
	exec := &fakeExec{specs: []model.ToolSpec{{Name: "files.write"}}}
	m := &model.Fake{Turns: [][]model.ModelEvent{
		{
			{Type: model.ToolCallStart, ToolCall: &model.ToolCall{ID: "1", Name: "files.write", Arguments: json.RawMessage(`{"path":"a"}`)}},
			{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: "1", Name: "files.write", Arguments: json.RawMessage(`{"path":"a"}`)}},
			{Type: model.CompletedEvent},
		},
		{{Type: model.TextDelta, Text: "done"}, {Type: model.CompletedEvent}},
	}}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "default"}, Session: sess, Model: m, Tools: exec, Events: bus,
	}); err != nil {
		t.Fatal(err)
	}
	if len(exec.calls) != 1 || exec.calls[0].Name != "files.write" {
		t.Fatalf("calls %+v", exec.calls)
	}
	if sess.LastAssistant() != "done" {
		t.Fatalf("got %q", sess.LastAssistant())
	}
}

func TestRunRejectsToolNotAdvertisedForTheRequest(t *testing.T) {
	sess := session.New("worker", "fake")
	sess.Add(model.Message{Role: "user", Content: "inspect"})
	exec := &fakeExec{specs: []model.ToolSpec{{Name: "files.read"}}}
	mdl := &model.Fake{Turns: [][]model.ModelEvent{
		{{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: "bad", Name: "shell.exec"}}, {Type: model.CompletedEvent}},
		{{Type: model.TextDelta, Text: "done"}, {Type: model.CompletedEvent}},
	}}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker", MaxTurns: 2}, Session: sess, Model: mdl, Tools: exec, Events: event.NewBus(),
	}); err != nil {
		t.Fatal(err)
	}
	if len(exec.calls) != 0 {
		t.Fatalf("unadvertised tool reached executor: %+v", exec.calls)
	}
	var observation string
	for _, message := range sess.Messages {
		if message.Role == "tool" && message.ToolCallID == "bad" {
			observation = message.Content
		}
	}
	if !strings.Contains(observation, "unadvertised tool shell.exec") {
		t.Fatalf("rejection observation=%q", observation)
	}
}

type orderingExec struct {
	mu          sync.Mutex
	starts      []string
	activeReads atomic.Int32
	maxReads    atomic.Int32
	firstReads  atomic.Int32
	readBarrier chan struct{}
	violation   atomic.Bool
}

func (e *orderingExec) Specs() []model.ToolSpec {
	return []model.ToolSpec{{Name: "read.one"}, {Name: "read.two"}, {Name: "write"}, {Name: "network"}, {Name: "read.three"}}
}

func (e *orderingExec) Effect(name string) (tool.Effect, error) {
	switch name {
	case "read.one", "read.two", "read.three":
		return tool.EffectReadOnly, nil
	case "network":
		return tool.EffectNetwork, nil
	default:
		return tool.EffectMutation, nil
	}
}

func (e *orderingExec) Execute(ctx context.Context, call model.ToolCall) (tool.Result, error) {
	if strings.HasPrefix(call.Name, "read.") {
		active := e.activeReads.Add(1)
		for {
			max := e.maxReads.Load()
			if active <= max || e.maxReads.CompareAndSwap(max, active) {
				break
			}
		}
		if call.Name == "read.three" && !e.started("network") {
			e.violation.Store(true)
		}
		defer e.activeReads.Add(-1)
		if call.Name == "read.one" || call.Name == "read.two" {
			if e.firstReads.Add(1) == 2 {
				close(e.readBarrier)
			}
			select {
			case <-e.readBarrier:
			case <-ctx.Done():
				return tool.Result{}, ctx.Err()
			}
		}
	} else if e.activeReads.Load() != 0 {
		e.violation.Store(true)
	}
	e.mu.Lock()
	e.starts = append(e.starts, call.Name)
	e.mu.Unlock()
	return tool.Result{Content: call.Name}, nil
}

func (e *orderingExec) started(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, started := range e.starts {
		if started == name {
			return true
		}
	}
	return false
}

func TestModelToolEffectsCreateProviderOrderBarriers(t *testing.T) {
	exec := &orderingExec{readBarrier: make(chan struct{})}
	calls := []model.ToolCall{
		{Name: "read.one"}, {Name: "read.two"}, {Name: "write"}, {Name: "network"}, {Name: "read.three"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, errs := executeModelToolCalls(ctx, exec, exec.Specs(), calls, 2)
	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d error=%v", i, err)
		}
	}
	if exec.maxReads.Load() != 2 {
		t.Fatalf("maximum concurrent reads=%d, want 2", exec.maxReads.Load())
	}
	if exec.violation.Load() {
		t.Fatal("read/write execution barrier was violated")
	}
	exec.mu.Lock()
	starts := append([]string(nil), exec.starts...)
	exec.mu.Unlock()
	if len(starts) != 5 || starts[2] != "write" || starts[3] != "network" || starts[4] != "read.three" {
		t.Fatalf("execution starts=%v", starts)
	}
}

func TestConsumeCorrelatesToolPhasesAndReconcilesCompletedText(t *testing.T) {
	bus := event.NewBus()
	events, unsub := bus.Subscribe(event.EventFilter{Types: []string{event.ModelToolCall, event.ModelCompleted, event.AgentTurnCompleted}})
	defer unsub()
	stream := make(chan model.ModelEvent, 5)
	stream <- model.ModelEvent{Type: model.TextDelta, Text: "partial"}
	stream <- model.ModelEvent{Type: model.ReasoningDelta, Text: "because"}
	stream <- model.ModelEvent{Type: model.ToolCallStart, ToolCall: &model.ToolCall{ID: "call", Name: "files.read"}}
	stream <- model.ModelEvent{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: "call", Name: "files.read"}}
	stream <- model.ModelEvent{Type: model.CompletedEvent, Text: "complete"}
	close(stream)
	p := Params{Agent: Agent{Name: "worker"}, Session: session.New("worker", "fake"), Model: &model.Fake{}, Events: bus, RunID: "run", ParentRunID: "graph", NodeID: "implement", ConversationSessionID: "conversation"}
	msg, _, _, err := consume(context.Background(), p, stream, "request")
	if err != nil || msg.Content != "complete" || msg.Reasoning != "because" {
		t.Fatalf("message=%+v err=%v", msg, err)
	}
	for _, wantPhase := range []string{"start", "end"} {
		ev := <-events
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatal(err)
		}
		if data["request_id"] != "request" || data["call_id"] != "call" || data["tool"] != "files.read" || data["phase"] != wantPhase {
			t.Fatalf("phase event=%+v", data)
		}
	}
	completed := <-events
	var data map[string]any
	if err := json.Unmarshal(completed.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data["request_id"] != "request" || data["text"] != "complete" || data["reasoning"] != "because" || data["agent"] != "worker" || data["node"] != "implement" {
		t.Fatalf("completed=%+v", data)
	}
	projected := <-events
	if projected.Type != event.AgentTurnCompleted || projected.SessionID != "conversation" || projected.ParentRunID != "graph" {
		t.Fatalf("projected event=%+v", projected)
	}
}

func TestConsumeAssignsUniqueIDsToRepeatedAnonymousTools(t *testing.T) {
	stream := make(chan model.ModelEvent, 5)
	for i := 0; i < 2; i++ {
		stream <- model.ModelEvent{Type: model.ToolCallStart, ToolCall: &model.ToolCall{Name: "files.read"}}
		stream <- model.ModelEvent{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{Name: "files.read"}}
	}
	stream <- model.ModelEvent{Type: model.CompletedEvent}
	close(stream)
	p := Params{Agent: Agent{Name: "worker"}, Session: session.New("worker", "fake"), Model: &model.Fake{}, Events: event.NewBus(), RunID: "run"}
	msg, _, _, err := consume(context.Background(), p, stream, "request")
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.ToolCalls) != 2 || msg.ToolCalls[0].ID == msg.ToolCalls[1].ID {
		t.Fatalf("anonymous tool calls=%+v", msg.ToolCalls)
	}
}

func TestCancel(t *testing.T) {
	bus := event.NewBus()
	sess := session.New("default", "fake")
	sess.Add(model.Message{Role: "user", Content: "hi"})
	ctx, cancel := context.WithCancel(context.Background())
	m := &model.Fake{Handler: func(model.Request) []model.ModelEvent {
		cancel()
		return []model.ModelEvent{{Type: model.TextDelta, Text: "x"}}
	}}
	err := Run(ctx, Params{Agent: Agent{Name: "default"}, Session: sess, Model: m, Events: bus})
	if err == nil {
		t.Fatal("expected cancel")
	}
}

func TestRunRejectsStreamWithoutCompletionEvent(t *testing.T) {
	mdl := &model.Fake{Handler: func(model.Request) []model.ModelEvent {
		return []model.ModelEvent{{Type: model.TextDelta, Text: "partial"}}
	}}
	sess := session.New("worker", "fake")
	sess.Add(model.Message{Role: "user", Content: "work"})
	err := Run(context.Background(), Params{Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: event.NewBus()})
	if err == nil || !strings.Contains(err.Error(), "without a completion event") {
		t.Fatalf("error = %v", err)
	}
}

func TestCompactDropsOldestMessagesWithoutMutatingInput(t *testing.T) {
	msgs := []model.Message{
		{Role: "system", Content: strings.Repeat("s", 400)},
		{Role: "user", Content: strings.Repeat("a", 2400)},
		{Role: "assistant", Content: strings.Repeat("b", 2400)},
	}
	original := append([]model.Message(nil), msgs...)
	got, err := compact(model.Request{Messages: msgs}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !reflect.DeepEqual(got[0], msgs[0]) || got[1].Content != "[earlier messages omitted to fit context]" || !reflect.DeepEqual(got[2], msgs[2]) {
		t.Fatalf("compacted messages = %+v", got)
	}
	for i := range msgs {
		if !reflect.DeepEqual(msgs[i], original[i]) {
			t.Fatalf("input mutated at %d", i)
		}
	}
}

func TestCompactUsesConfiguredBudgetWithoutFloor(t *testing.T) {
	req := model.Request{Messages: []model.Message{
		{Role: "user", Content: strings.Repeat("a", 160)},
		{Role: "assistant", Content: strings.Repeat("b", 40)},
	}}
	got, err := compact(req, 25, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Content != compactionNote || !reflect.DeepEqual(got[1], req.Messages[1]) {
		t.Fatalf("messages=%+v", got)
	}
}

func TestCompactBudgetsToolSchemas(t *testing.T) {
	req := model.Request{
		Messages: []model.Message{
			{Role: "user", Content: strings.Repeat("old", 100)},
			{Role: "user", Content: strings.Repeat("n", 40)},
		},
		Tools: []model.ToolSpec{{Name: "read", Description: strings.Repeat("d", 600)}},
	}
	got, err := compact(req, 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Content != compactionNote || !reflect.DeepEqual(got[1], req.Messages[1]) {
		t.Fatalf("messages=%+v", got)
	}
	if model.EstimateTokens(got)+model.EstimateToolTokens(req.Tools) > 200 {
		t.Fatalf("compacted request exceeds budget")
	}
}

func TestCompactKeepsToolExchangeAtomic(t *testing.T) {
	call1 := model.ToolCall{ID: "1", Name: "read"}
	call2 := model.ToolCall{ID: "2", Name: "read"}
	req := model.Request{Messages: []model.Message{
		{Role: "user", Content: strings.Repeat("old", 400)},
		{Role: "assistant", ToolCalls: []model.ToolCall{call1, call2}},
		{Role: "tool", ToolCallID: "1", Content: strings.Repeat("a", 400)},
		{Role: "tool", ToolCallID: "2", Content: strings.Repeat("b", 400)},
	}}
	got, err := compact(req, 225, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Content != compactionNote || got[1].Role != "assistant" || got[2].Role != "tool" || got[3].Role != "tool" {
		t.Fatalf("messages=%+v", got)
	}
}

func TestCompactRetainsLatestOmittedUserIntentWhenItFits(t *testing.T) {
	req := model.Request{Messages: []model.Message{
		{Role: "user", Content: "implement paginated file reads"},
		{Role: "assistant", Content: strings.Repeat("discarded detail ", 100)},
		{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "1", Name: "files.read"}}},
		{Role: "tool", ToolCallID: "1", Content: strings.Repeat("result", 12)},
	}}
	got, err := compact(req, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Content != compactionNote || got[1].Role != "user" || got[1].Content != req.Messages[0].Content || got[2].Role != "assistant" || got[3].Role != "tool" {
		t.Fatalf("messages=%+v", got)
	}
	if model.EstimateTokens(got) > 50 {
		t.Fatalf("intent anchor exceeds budget: %d", model.EstimateTokens(got))
	}
}

func TestCompactNeverStartsRetainedHistoryWithToolResult(t *testing.T) {
	req := model.Request{Messages: []model.Message{
		{Role: "user", Content: strings.Repeat("old", 400)},
		{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "1", Name: "read"}, {ID: "2", Name: "read"}}},
		{Role: "tool", ToolCallID: "1", Content: strings.Repeat("a", 400)},
		{Role: "tool", ToolCallID: "2", Content: strings.Repeat("b", 400)},
		{Role: "user", Content: "latest"},
	}}
	got, err := compact(req, 120, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Content != compactionNote || got[1].Role != "user" || got[1].Content != "latest" {
		t.Fatalf("messages=%+v", got)
	}
}

func TestRunReturnsContextOverflowBeforeModelInvocation(t *testing.T) {
	calls := 0
	mdl := &model.Fake{Handler: func(model.Request) []model.ModelEvent {
		calls++
		return []model.ModelEvent{{Type: model.CompletedEvent}}
	}}
	sess := session.New("worker", "fake")
	sess.Add(model.Message{Role: "user", Content: strings.Repeat("x", 400)})
	err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: event.NewBus(), MaxTokens: 20,
	})
	var contextErr *ferr.Error
	if !errors.As(err, &contextErr) || contextErr.Kind != ferr.KindContext || contextErr.Code != "context_overflow" {
		t.Fatalf("error=%v", err)
	}
	if calls != 0 {
		t.Fatalf("model invoked %d times", calls)
	}
}

type exactCounter struct {
	requests []model.Request
}

func (c *exactCounter) CountTokens(_ context.Context, req model.Request) (int, error) {
	c.requests = append(c.requests, req)
	count := 0
	for _, message := range req.Messages {
		if message.Content != "[earlier messages omitted to fit context]" {
			count += 400
		}
	}
	return count, nil
}

func TestCompactToExactBudgetWithoutSystemDropsOldestUserMessage(t *testing.T) {
	counter := &exactCounter{}
	req := model.Request{
		SessionID: "session", RequestID: "request",
		Messages: []model.Message{
			{Role: "user", Content: "oldest"},
			{Role: "assistant", Content: "older"},
			{Role: "user", Content: "newer"},
			{Role: "assistant", Content: "latest"},
		},
	}
	got, exact, err := compactToExactBudget(context.Background(), counter, req, 1600, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !exact {
		t.Fatal("expected exact compaction")
	}
	if len(got) != 3 || got[0].Content != "[earlier messages omitted to fit context]" || got[1].Content != "newer" || got[2].Content != "latest" {
		t.Fatalf("messages=%+v", got)
	}
	for _, probe := range counter.requests {
		if probe.SessionID != req.SessionID || probe.RequestID != req.RequestID {
			t.Fatalf("probe identity=%+v", probe)
		}
	}
}

func TestCompactToExactBudgetKeepsToolExchangeAtomic(t *testing.T) {
	counter := &exactCounter{}
	req := model.Request{Messages: []model.Message{
		{Role: "user", Content: "old"},
		{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "1", Name: "read"}, {ID: "2", Name: "read"}}},
		{Role: "tool", ToolCallID: "1", Content: "one"},
		{Role: "tool", ToolCallID: "2", Content: "two"},
	}}
	got, exact, err := compactToExactBudget(context.Background(), counter, req, 1600, 1200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !exact || len(got) != 4 || got[0].Content != compactionNote || got[1].Role != "assistant" || got[2].Role != "tool" || got[3].Role != "tool" {
		t.Fatalf("exact=%v messages=%+v", exact, got)
	}
}

type failingExactModel struct {
	countCalls int
	requests   []model.Request
}

func (m *failingExactModel) ID() string { return "failing-exact" }

func (m *failingExactModel) CountTokens(_ context.Context, _ model.Request) (int, error) {
	m.countCalls++
	if m.countCalls == 1 {
		return 1000, nil
	}
	return 0, errors.New("counter unavailable")
}

func (m *failingExactModel) Stream(_ context.Context, req model.Request) (<-chan model.ModelEvent, error) {
	m.requests = append(m.requests, req)
	ch := make(chan model.ModelEvent, 1)
	ch <- model.ModelEvent{Type: model.CompletedEvent}
	close(ch)
	return ch, nil
}

func TestRunFallsBackToEstimatedCompactionWhenExactRecountFails(t *testing.T) {
	mdl := &failingExactModel{}
	sess := session.New("worker", mdl.ID())
	sess.Add(model.Message{Role: "user", Content: "old"})
	sess.Add(model.Message{Role: "user", Content: "latest"})
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: event.NewBus(), MaxTokens: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if len(mdl.requests) != 1 {
		t.Fatalf("requests=%d", len(mdl.requests))
	}
	got := mdl.requests[0].Messages
	if len(got) != 2 || got[0].Content != compactionNote || got[1].Content != "latest" {
		t.Fatalf("messages=%+v", got)
	}
}

func TestRunEmitsRequestTelemetry(t *testing.T) {
	bus := event.NewBus()
	events, unsub := bus.Subscribe(event.EventFilter{})
	defer unsub()
	sess := session.New("worker", "fake")
	sess.Add(model.Message{Role: "user", Content: "inspect"})
	exec := &fakeExec{specs: []model.ToolSpec{{Name: "files.read", Description: "Read a file", Parameters: map[string]any{"type": "object"}}}}
	m := &model.Fake{Turns: [][]model.ModelEvent{{
		{Type: model.TextDelta, Text: "ok"},
		{Type: model.UsageEvent, Usage: &model.Usage{InputTokens: 120, OutputTokens: 8, CachedInputTokens: 40}},
		{Type: model.CompletedEvent},
	}}}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: m, Tools: exec, Events: bus,
		RunID: "run", ParentRunID: "graph", NodeID: "work", Provider: "openai", ProviderModel: "gpt-test",
	}); err != nil {
		t.Fatal(err)
	}
	if sess.Usage.InputTokens != 120 || sess.Usage.OutputTokens != 8 || sess.Usage.CachedInputTokens != 40 {
		t.Fatalf("session usage=%+v", sess.Usage)
	}
	var started, completed map[string]any
	for {
		select {
		case ev := <-events:
			var data map[string]any
			_ = json.Unmarshal(ev.Data, &data)
			switch ev.Type {
			case event.ModelReqStarted:
				started = data
			case event.ModelReqCompleted:
				completed = data
			}
		default:
			if started == nil || completed == nil {
				t.Fatalf("telemetry started=%+v completed=%+v", started, completed)
			}
			if started["request_id"] != completed["request_id"] || completed["status"] != "ok" || completed["usage_reported"] != true {
				t.Fatalf("telemetry mismatch started=%+v completed=%+v", started, completed)
			}
			if completed["node"] != "work" || completed["provider"] != "openai" || completed["provider_model"] != "gpt-test" {
				t.Fatalf("telemetry context=%+v", completed)
			}
			if completed["first_delta_us"] == nil || completed["output_observed"] != true {
				t.Fatal(completed)
			}
			usage := completed["provider_usage"].(map[string]any)
			if usage["input_tokens"] != float64(120) || usage["cached_input_tokens"] != float64(40) {
				t.Fatalf("provider usage=%+v", usage)
			}
			return
		}
	}
}

func TestRunTelemetryCorrelatesRetry(t *testing.T) {
	bus := event.NewBus()
	events, unsub := bus.Subscribe(event.EventFilter{})
	defer unsub()
	sess := session.New("worker", "retry")
	sess.Add(model.Message{Role: "user", Content: "retry"})
	mdl := &retryOnceModel{}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: bus,
		RunID: "run", Attempts: 2, RetryInitial: time.Nanosecond,
	}); err != nil {
		t.Fatal(err)
	}
	if len(mdl.requests) != 2 || mdl.requests[0].RequestID == "" || mdl.requests[0].RequestID != mdl.requests[1].RequestID {
		t.Fatalf("retry requests=%+v", mdl.requests)
	}
	if mdl.requests[0].SessionID != sess.ID || mdl.requests[1].SessionID != sess.ID {
		t.Fatalf("session identity=%+v", mdl.requests)
	}
	var retry, complete map[string]any
	for {
		select {
		case ev := <-events:
			var data map[string]any
			_ = json.Unmarshal(ev.Data, &data)
			if ev.Type == event.ModelRetry {
				retry = data
			}
			if ev.Type == event.ModelReqCompleted {
				complete = data
			}
		default:
			if retry == nil || complete == nil || retry["request_id"] != complete["request_id"] || complete["retry_count"] != float64(1) {
				t.Fatalf("retry=%+v complete=%+v", retry, complete)
			}
			return
		}
	}
}

func TestRunRetriesInactiveModelStream(t *testing.T) {
	bus := event.NewBus()
	events, unsub := bus.Subscribe(event.EventFilter{Types: []string{event.ModelRetry}})
	defer unsub()
	sess := session.New("worker", "idle-once")
	sess.Add(model.Message{Role: "user", Content: "recover"})
	mdl := &idleOnceModel{}
	if err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: bus,
		Attempts: 2, RetryInitial: time.Nanosecond, StreamIdleTimeout: 10 * time.Millisecond,
	}); err != nil {
		t.Fatal(err)
	}
	if mdl.calls != 2 || sess.LastAssistant() != "recovered" {
		t.Fatalf("calls=%d response=%q", mdl.calls, sess.LastAssistant())
	}
	select {
	case ev := <-events:
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil || data["attempt"] != float64(2) {
			t.Fatalf("retry event=%+v err=%v", data, err)
		}
	default:
		t.Fatal("missing model retry event")
	}
}

func TestRunMarksTurnZeroRetryFailureSafeToResume(t *testing.T) {
	sess := session.New("worker", "idle")
	sess.Add(model.Message{Role: "user", Content: "recover"})
	mdl := &idleOnceModel{}
	err := Run(context.Background(), Params{
		Agent: Agent{Name: "worker"}, Session: sess, Model: mdl, Events: event.NewBus(),
		Attempts: 1, StreamIdleTimeout: time.Millisecond,
	})
	var target *ferr.Error
	if !errors.As(err, &target) || !target.Retryable || target.Meta["safe_to_resume"] != true {
		t.Fatalf("error=%#v", err)
	}
}

func TestSingleFill(t *testing.T) {
	for _, name := range []string{"files.write", "denied"} {
		sess := session.New("executor", "fake")
		sess.Add(model.Message{Role: "user", Content: "edit"})
		exec := &fakeExec{specs: []model.ToolSpec{{Name: "files.write"}}}
		calls := 0
		mdl := &model.Fake{Handler: func(model.Request) []model.ModelEvent {
			calls++
			return []model.ModelEvent{{Type: model.ToolCallEnd, ToolCall: &model.ToolCall{ID: "1", Name: name, Arguments: json.RawMessage(`{}`)}}, {Type: model.CompletedEvent}}
		}}
		err := Run(t.Context(), Params{Agent: Agent{Name: "executor"}, Session: sess, Tools: exec, Events: event.NewBus(), Model: mdl, SingleFill: true})
		if calls != 1 || (err == nil) != (name == "files.write") || len(sess.Messages) != 3 {
			t.Fatalf("%s: %d %v %+v", name, calls, err, sess.Messages)
		}
	}
	retry := &retryOnceModel{}
	err := Run(t.Context(), Params{Agent: Agent{Name: "executor"}, Session: session.New("executor", "retry"), Events: event.NewBus(), Model: retry, Attempts: 3, SingleFill: true})
	if err == nil || retry.calls != 1 {
		t.Fatal(err, retry.calls)
	}
}
