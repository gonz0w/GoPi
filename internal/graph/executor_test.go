package graph

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forge/internal/event"
	"forge/internal/store"
)

func testGraph() *Graph {
	raw := []byte(`
name: implement-feature
state:
  task:
    type: string
  approved:
    type: boolean
    default: false
nodes:
  architect:
    type: agent
    agent: architect
  coder:
    type: agent
    agent: coder
  tests:
    type: tool
    tool: shell.exec
    input:
      command: echo ok
  review:
    type: agent
    agent: reviewer
  decision:
    type: router
edges:
  - from: START
    to: architect
  - from: architect
    to: coder
  - from: coder
    to: tests
  - from: tests
    to: review
  - from: review
    to: decision
routes:
  decision:
    - when: state.approved == true
      to: END
    - otherwise:
        to: coder
`)
	g, err := Parse(raw)
	if err != nil {
		panic(err)
	}
	return g
}

func TestGraphNodeCompletionIncludesTimelineMetadata(t *testing.T) {
	bus := event.NewBus()
	events, unsubscribe := bus.Subscribe(event.EventFilter{Types: []string{event.GraphNodeDone}})
	defer unsubscribe()
	g := &Graph{
		Name: "timeline",
		Nodes: map[string]Node{
			"implement": {ID: "implement", Type: TypeAgent, Agent: "executor"},
		},
		Edges: []Edge{{From: NodeStart, To: "implement"}, {From: "implement", To: NodeEnd}},
	}
	executor := &Executor{Events: bus, Agents: func(context.Context, string, string) (string, error) {
		return `{"summary":"complete"}`, nil
	}}
	if _, err := executor.Run(context.Background(), g, nil, "run", "session", ""); err != nil {
		t.Fatal(err)
	}
	ev := <-events
	var data map[string]any
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data["node"] != "implement" || data["type"] != TypeAgent || data["agent"] != "executor" || data["result"] != `{"summary":"complete"}` {
		t.Fatalf("node completion data=%+v", data)
	}
	if _, ok := data["duration_ms"]; !ok {
		t.Fatalf("node completion lacks duration: %+v", data)
	}
}

func TestParseRoutes(t *testing.T) {
	g := testGraph()
	if len(g.Edges) != 5 {
		t.Fatalf("edges=%d", len(g.Edges))
	}
	rs := g.Routes["decision"]
	if len(rs) != 2 || rs[0].To != "END" || !rs[1].Otherwise || rs[1].To != "coder" {
		t.Fatalf("routes=%+v", rs)
	}
}

func TestExecutorEnforcesRunWideNodeBudget(t *testing.T) {
	g, err := Parse([]byte(`
name: bounded
nodes:
  first:
    type: agent
    agent: worker
  second:
    type: agent
    agent: worker
edges:
  - from: START
    to: first
  - from: first
    to: second
  - from: second
    to: END
`))
	if err != nil {
		t.Fatal(err)
	}
	executor := &Executor{
		MaxNodeExecutions: 1,
		Agents:            func(context.Context, string, string) (string, error) { return "ok", nil },
	}
	_, err = executor.Run(context.Background(), g, State{}, "run", "session", "")
	if err == nil || !strings.Contains(err.Error(), "exceeded 1 node executions") {
		t.Fatalf("budget error=%v", err)
	}
}

func TestExecutorEnforcesRunTimeout(t *testing.T) {
	g, err := Parse([]byte(`
name: bounded
nodes:
  wait:
    type: agent
    agent: worker
edges:
  - from: START
    to: wait
  - from: wait
    to: END
`))
	if err != nil {
		t.Fatal(err)
	}
	executor := &Executor{
		Timeout: 10 * time.Millisecond,
		Agents: func(ctx context.Context, _, _ string) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		},
	}
	_, err = executor.Run(context.Background(), g, State{}, "run", "session", "")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error=%v", err)
	}
}

func TestParseRejectsInvalidGraphReferencesAndTimeouts(t *testing.T) {
	for name, raw := range map[string]string{
		"edge":           "name: bad\nnodes:\n  work:\n    type: join\nedges:\n  - from: START\n    to: missing\n",
		"timeout":        "name: bad\nnodes:\n  work:\n    type: join\n    timeout: forever\nedges:\n  - from: START\n    to: work\n",
		"state":          "name: bad\nstate:\n  ready:\n    type: boolean\n    default: nope\n",
		"reserved START": "name: bad\nnodes:\n  START:\n    type: join\n",
		"reserved END":   "name: bad\nnodes:\n  END:\n    type: join\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(raw)); err == nil {
				t.Fatal("expected graph validation error")
			}
		})
	}
}

func TestRenderMapPreservesWholePlaceholderValues(t *testing.T) {
	st := State{
		"object":  map[string]any{"name": "widget"},
		"items":   []any{"first", 2},
		"enabled": true,
		"name":    "Ada",
		"nested":  map[string]any{"count": 3},
	}
	input := map[string]any{
		"map":    "{{state.object}}",
		"array":  "{{state.items}}",
		"scalar": "{{state.enabled}}",
		"mixed":  "hello {{state.name}}",
		"nested": map[string]any{"value": "{{state.nested.count}}"},
		"values": []any{"{{state.enabled}}", map[string]any{"value": "{{state.object}}"}, "by {{state.name}}"},
	}
	want := map[string]any{
		"map":    map[string]any{"name": "widget"},
		"array":  []any{"first", 2},
		"scalar": true,
		"mixed":  "hello Ada",
		"nested": map[string]any{"value": 3},
		"values": []any{true, map[string]any{"value": map[string]any{"name": "widget"}}, "by Ada"},
	}

	if got := renderMap(input, st); !reflect.DeepEqual(got, want) {
		t.Fatalf("renderMap() = %#v, want %#v", got, want)
	}
}

func TestRunRejectsInvalidInputStateType(t *testing.T) {
	g, err := Parse([]byte("name: typed\nstate:\n  ready:\n    type: boolean\nnodes:\n  done:\n    type: join\nedges:\n  - from: START\n    to: done\n  - from: done\n    to: END\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (&Executor{}).Run(context.Background(), g, State{"ready": "yes"}, "run", "session", ""); err == nil {
		t.Fatal("expected input state validation error")
	}
}

func TestSequentialAndRouter(t *testing.T) {
	var reviews atomic.Int32
	ex := &Executor{
		Events: event.NewBus(),
		Store:  store.NewMemory(),
		Agents: func(_ context.Context, name, prompt string) (string, error) {
			if name == "reviewer" {
				if reviews.Add(1) == 1 {
					return `needs work {"approved": false}`, nil
				}
				return `ok {"approved": true}`, nil
			}
			return name + " did " + prompt, nil
		},
		Tools: func(_ context.Context, name string, input json.RawMessage) (string, error) {
			return "pass", nil
		},
	}
	st, err := ex.Run(context.Background(), testGraph(), State{"task": "auth"}, "run1", "s1", "")
	if err != nil {
		t.Fatal(err)
	}
	if !AsBool(st.Get("approved")) {
		t.Fatalf("state %+v", st)
	}
	if reviews.Load() != 2 {
		t.Fatalf("reviews %d", reviews.Load())
	}
}

func TestParallelJoin(t *testing.T) {
	var n atomic.Int32
	g, err := Parse([]byte(`
name: par
nodes:
  startwork:
    type: agent
    agent: a
  backend:
    type: agent
    agent: backend
  frontend:
    type: agent
    agent: frontend
  join:
    type: join
edges:
  - from: START
    to: startwork
  - from: startwork
    to: backend
  - from: startwork
    to: frontend
  - from: backend
    to: join
  - from: frontend
    to: join
  - from: join
    to: END
`))
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	ex := &Executor{
		Events:      event.NewBus(),
		MaxParallel: 8,
		Agents: func(_ context.Context, name, _ string) (string, error) {
			if name == "backend" || name == "frontend" {
				n.Add(1)
				<-start
				time.Sleep(20 * time.Millisecond)
				return name, nil
			}
			close(start)
			return "ok", nil
		},
	}
	if _, err := ex.Run(context.Background(), g, nil, "p1", "s", ""); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 2 {
		t.Fatalf("parallel nodes %d", n.Load())
	}
}

func TestParallelChildMergeUsesDeclaredOrder(t *testing.T) {
	g := &Graph{
		Name: "ordered-parallel",
		Nodes: map[string]Node{
			"parallel": {ID: "parallel", Type: TypeParallel, Nodes: []string{"first", "second"}},
			"first":    {ID: "first", Type: TypeAgent, Agent: "first"},
			"second":   {ID: "second", Type: TypeAgent, Agent: "second"},
		},
		Edges: []Edge{{From: NodeStart, To: "parallel"}, {From: "parallel", To: NodeEnd}},
	}
	firstStarted := make(chan struct{})
	secondDone := make(chan struct{})
	ex := &Executor{Agents: func(_ context.Context, name, _ string) (string, error) {
		switch name {
		case "first":
			close(firstStarted)
			<-secondDone
			time.Sleep(20 * time.Millisecond)
			return `{"collision":"first"}`, nil
		case "second":
			<-firstStarted
			close(secondDone)
			return `{"collision":"second"}`, nil
		default:
			return "", nil
		}
	}}

	st, err := ex.Run(context.Background(), g, nil, "ordered", "session", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Get("collision"); got != "second" {
		t.Fatalf("collision=%v, want second", got)
	}
}

func TestReadyNodeCommitsAreDeterministic(t *testing.T) {
	g := &Graph{
		Name: "deterministic-commits",
		Nodes: map[string]Node{
			"zeta":  {ID: "zeta", Type: TypeAgent, Agent: "zeta"},
			"alpha": {ID: "alpha", Type: TypeAgent, Agent: "alpha"},
		},
		Edges: []Edge{
			{From: NodeStart, To: "zeta"},
			{From: NodeStart, To: "alpha"},
			{From: "zeta", To: NodeEnd},
			{From: "alpha", To: NodeEnd},
		},
	}
	type checkpointSnapshot struct {
		NodeID   string
		Sequence int
		Data     CheckpointData
	}
	type runSnapshot struct {
		State       State
		Checkpoints []checkpointSnapshot
		Events      []string
	}

	var baseline runSnapshot
	for iteration := 0; iteration < 10; iteration++ {
		recorder := newCheckpointStore(0)
		bus := event.NewBus()
		events, unsubscribe := bus.Subscribe(event.EventFilter{})
		var started atomic.Int32
		gate := make(chan struct{})
		ex := &Executor{
			Store:       recorder,
			Events:      bus,
			MaxParallel: 2,
			Agents: func(_ context.Context, name, _ string) (string, error) {
				if started.Add(1) == 2 {
					close(gate)
				}
				<-gate
				if (iteration%2 == 0) == (name == "alpha") {
					time.Sleep(5 * time.Millisecond)
				} else {
					time.Sleep(20 * time.Millisecond)
				}
				return `{"collision":"` + name + `"}`, nil
			},
		}
		state, err := ex.Run(context.Background(), g, nil, "run-"+strconv.Itoa(iteration), "session", "")
		if err != nil {
			t.Fatal(err)
		}
		unsubscribe()
		if got := state.Get("collision"); got != "zeta" {
			t.Fatalf("iteration %d collision=%v, want zeta", iteration, got)
		}

		recorder.mu.Lock()
		checkpoints := append([]store.Checkpoint(nil), recorder.checkpoints...)
		recorder.mu.Unlock()
		sort.Slice(checkpoints, func(i, j int) bool {
			return checkpoints[i].Sequence < checkpoints[j].Sequence
		})
		snapshot := runSnapshot{State: state}
		for _, checkpoint := range checkpoints {
			var data CheckpointData
			if err := json.Unmarshal(checkpoint.StateJSON, &data); err != nil {
				t.Fatal(err)
			}
			snapshot.Checkpoints = append(snapshot.Checkpoints, checkpointSnapshot{
				NodeID: checkpoint.NodeID, Sequence: checkpoint.Sequence, Data: data,
			})
		}
		for ev := range events {
			if ev.Type != event.StateUpdated && ev.Type != event.GraphNodeDone {
				continue
			}
			var data struct {
				Node string `json:"node"`
			}
			if err := json.Unmarshal(ev.Data, &data); err != nil {
				t.Fatal(err)
			}
			snapshot.Events = append(snapshot.Events, ev.Type+":"+data.Node)
		}
		wantEvents := []string{
			event.StateUpdated + ":alpha",
			event.GraphNodeDone + ":alpha",
			event.StateUpdated + ":zeta",
			event.GraphNodeDone + ":zeta",
		}
		if !reflect.DeepEqual(snapshot.Events, wantEvents) {
			t.Fatalf("iteration %d post-node events=%v, want %v", iteration, snapshot.Events, wantEvents)
		}
		var postCheckpointNodes []string
		for _, checkpoint := range snapshot.Checkpoints {
			if len(checkpoint.Data.Current) == 0 {
				postCheckpointNodes = append(postCheckpointNodes, checkpoint.NodeID)
			}
		}
		if want := []string{"alpha", "zeta"}; !reflect.DeepEqual(postCheckpointNodes, want) {
			t.Fatalf("iteration %d post-node checkpoints=%v, want %v", iteration, postCheckpointNodes, want)
		}
		if iteration == 0 {
			baseline = snapshot
			continue
		}
		if !reflect.DeepEqual(snapshot, baseline) {
			t.Fatalf("iteration %d snapshot differs\n got: %#v\nwant: %#v", iteration, snapshot, baseline)
		}
	}
}

type cancelAwareCheckpointStore struct {
	*store.Memory
}

func (s *cancelAwareCheckpointStore) SaveCheckpoint(ctx context.Context, checkpoint store.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Memory.SaveCheckpoint(ctx, checkpoint)
}

func TestReadyBatchCheckpointsSuccessfulSiblingBeforeResume(t *testing.T) {
	g := &Graph{
		Name: "partial-ready-batch",
		Nodes: map[string]Node{
			"effect":  {ID: "effect", Type: TypeAgent, Agent: "effect"},
			"failure": {ID: "failure", Type: TypeAgent, Agent: "failure"},
		},
		Edges: []Edge{
			{From: NodeStart, To: "effect"},
			{From: NodeStart, To: "failure"},
			{From: "effect", To: NodeEnd},
			{From: "failure", To: NodeEnd},
		},
	}
	st := &cancelAwareCheckpointStore{Memory: store.NewMemory()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	effectDone := make(chan struct{})
	executionErr := errors.New("sibling failed")
	var effectCalls, failureCalls atomic.Int32
	ex := &Executor{
		Store:       st,
		MaxParallel: 2,
		Agents: func(ctx context.Context, name, _ string) (string, error) {
			switch name {
			case "effect":
				if effectCalls.Add(1) == 1 {
					close(effectDone)
					<-ctx.Done()
				}
				return `{"effect_result":"persisted"}`, nil
			case "failure":
				<-effectDone
				if failureCalls.Add(1) == 1 {
					cancel()
					return "", executionErr
				}
				return `{"failure_result":"recovered"}`, nil
			default:
				return "", nil
			}
		},
	}

	first, err := ex.Run(ctx, g, nil, "partial-ready-batch", "session", "")
	if !errors.Is(err, executionErr) {
		t.Fatalf("first run error=%v, want %v", err, executionErr)
	}
	if got := first.Get("effect_result"); got != "persisted" {
		t.Fatalf("first run effect_result=%v, want persisted", got)
	}
	latest, err := st.LatestCheckpoint(context.Background(), "partial-ready-batch")
	if err != nil {
		t.Fatal(err)
	}
	if latest == nil {
		t.Fatal("successful sibling was not checkpointed")
	}
	var checkpoint CheckpointData
	if err := json.Unmarshal(latest.StateJSON, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if !checkpoint.Completed["effect"] || checkpoint.Completed["failure"] {
		t.Fatalf("completed=%v, want only effect completed", checkpoint.Completed)
	}

	resumed, err := ex.Run(context.Background(), g, nil, "partial-ready-batch", "session", "")
	if err != nil {
		t.Fatal(err)
	}
	if effectCalls.Load() != 1 || failureCalls.Load() != 2 {
		t.Fatalf("calls effect=%d failure=%d, want 1 and 2", effectCalls.Load(), failureCalls.Load())
	}
	if resumed.Get("effect_result") != "persisted" || resumed.Get("failure_result") != "recovered" {
		t.Fatalf("resumed state=%v", resumed)
	}
}

type failingCompletionCheckpointStore struct {
	*store.Memory
	err error
}

func (s *failingCompletionCheckpointStore) SaveCheckpoint(ctx context.Context, checkpoint store.Checkpoint) error {
	var data CheckpointData
	if err := json.Unmarshal(checkpoint.StateJSON, &data); err != nil {
		return err
	}
	if len(data.Current) == 0 {
		return s.err
	}
	return s.Memory.SaveCheckpoint(ctx, checkpoint)
}

func TestReadyBatchJoinsExecutionAndCheckpointErrors(t *testing.T) {
	g := &Graph{
		Name: "joined-errors",
		Nodes: map[string]Node{
			"effect":  {ID: "effect", Type: TypeAgent, Agent: "effect"},
			"failure": {ID: "failure", Type: TypeAgent, Agent: "failure"},
		},
		Edges: []Edge{{From: NodeStart, To: "effect"}, {From: NodeStart, To: "failure"}},
	}
	executionErr := errors.New("execution failed")
	checkpointErr := errors.New("checkpoint failed")
	effectDone := make(chan struct{})
	ex := &Executor{
		Store:       &failingCompletionCheckpointStore{Memory: store.NewMemory(), err: checkpointErr},
		MaxParallel: 2,
		Agents: func(_ context.Context, name, _ string) (string, error) {
			if name == "effect" {
				close(effectDone)
				return "ok", nil
			}
			<-effectDone
			return "", executionErr
		},
	}

	_, err := ex.Run(context.Background(), g, nil, "joined-errors", "session", "")
	if !errors.Is(err, executionErr) || !errors.Is(err, checkpointErr) {
		t.Fatalf("error=%v, want joined execution and checkpoint errors", err)
	}
}

func TestPersistedParallelRejectsEffectfulChildren(t *testing.T) {
	for _, test := range []struct {
		typ   string
		child Node
	}{
		{typ: TypeAgent, child: Node{ID: "child", Type: TypeAgent, Agent: "worker"}},
		{typ: TypeTool, child: Node{ID: "child", Type: TypeTool, Tool: "write"}},
		{typ: TypeSubgraph, child: Node{ID: "child", Type: TypeSubgraph, Graph: "child"}},
	} {
		t.Run(test.typ, func(t *testing.T) {
			g := &Graph{
				Name: "unsafe-parallel",
				Nodes: map[string]Node{
					"parallel": {ID: "parallel", Type: TypeParallel, Nodes: []string{"child"}},
					"child":    test.child,
				},
				Edges: []Edge{{From: NodeStart, To: "parallel"}, {From: "parallel", To: NodeEnd}},
			}
			_, err := (&Executor{Store: store.NewMemory()}).Run(context.Background(), g, nil, "unsafe", "session", "")
			want := "persisted parallel node \"parallel\" cannot contain " + test.typ + " child \"child\" because parallel children are not independently checkpointed"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("error=%v, want %q", err, want)
			}
		})
	}
}

func TestPersistedParallelAllowsStructuralChildren(t *testing.T) {
	g := &Graph{
		Name: "structural-parallel",
		Nodes: map[string]Node{
			"parallel": {ID: "parallel", Type: TypeParallel, Nodes: []string{"route", "join"}},
			"route":    {ID: "route", Type: TypeRouter},
			"join":     {ID: "join", Type: TypeJoin},
		},
		Edges: []Edge{{From: NodeStart, To: "parallel"}, {From: "parallel", To: NodeEnd}},
	}
	if _, err := (&Executor{Store: store.NewMemory()}).Run(context.Background(), g, nil, "structural", "session", ""); err != nil {
		t.Fatal(err)
	}
}

func TestStuckDiagnosticSortsCompletedNodeIDs(t *testing.T) {
	g := &Graph{
		Name: "stuck",
		Nodes: map[string]Node{
			"zeta":  {ID: "zeta", Type: TypeJoin},
			"alpha": {ID: "alpha", Type: TypeJoin},
		},
		Edges: []Edge{{From: NodeStart, To: "zeta"}, {From: NodeStart, To: "alpha"}},
	}
	_, err := (&Executor{}).Run(context.Background(), g, nil, "stuck", "session", "")
	if err == nil || !strings.Contains(err.Error(), "no ready nodes after START,alpha,zeta") {
		t.Fatalf("error=%v", err)
	}
}

func TestNodeTimeout(t *testing.T) {
	g := &Graph{
		Name: "timeout",
		Nodes: map[string]Node{
			"slow": {ID: "slow", Type: TypeAgent, Agent: "slow", Timeout: "20ms"},
		},
		Edges: []Edge{{From: NodeStart, To: "slow"}, {From: "slow", To: NodeEnd}},
	}
	ex := &Executor{Agents: func(ctx context.Context, _, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}}

	_, err := ex.Run(context.Background(), g, nil, "timeout", "session", "")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error=%v, want deadline exceeded", err)
	}
}

func TestMalformedCheckpointFailsClosed(t *testing.T) {
	g := &Graph{
		Name:  "bad-checkpoint",
		Nodes: map[string]Node{"work": {ID: "work", Type: TypeJoin}},
		Edges: []Edge{{From: NodeStart, To: "work"}, {From: "work", To: NodeEnd}},
	}
	st := store.NewMemory()
	if err := st.SaveCheckpoint(context.Background(), store.Checkpoint{
		ID: "bad", RunID: "bad-checkpoint", Sequence: 1, StateJSON: []byte(`{"completed":`), CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Executor{Store: st}).Run(context.Background(), g, nil, "bad-checkpoint", "session", ""); err == nil {
		t.Fatal("expected malformed checkpoint error")
	}
}

type checkpointStore struct {
	*store.Memory
	waitFor     int32
	started     atomic.Int32
	gate        chan struct{}
	mu          sync.Mutex
	checkpoints []store.Checkpoint
}

func newCheckpointStore(waitFor int) *checkpointStore {
	return &checkpointStore{
		Memory:  store.NewMemory(),
		waitFor: int32(waitFor),
		gate:    make(chan struct{}),
	}
}

func (s *checkpointStore) SaveCheckpoint(ctx context.Context, ckpt store.Checkpoint) error {
	started := s.started.Add(1)
	if started <= s.waitFor {
		if started == s.waitFor {
			close(s.gate)
		}
		select {
		case <-s.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	s.checkpoints = append(s.checkpoints, ckpt)
	s.mu.Unlock()
	return s.Memory.SaveCheckpoint(ctx, ckpt)
}

func TestConcurrentCheckpointSequencesMatchSnapshots(t *testing.T) {
	const nodeCount = 8
	g := &Graph{Name: "checkpoints", Nodes: map[string]Node{}}
	for i := 0; i < nodeCount; i++ {
		name := "node-" + strconv.Itoa(i)
		g.Nodes[name] = Node{ID: name, Type: TypeAgent, Agent: name}
		g.Edges = append(g.Edges, Edge{From: NodeStart, To: name}, Edge{From: name, To: NodeEnd})
	}
	input := State{}
	for i := 0; i < 4000; i++ {
		input["input-"+strconv.Itoa(i)] = i
	}
	st := newCheckpointStore(nodeCount)
	ex := &Executor{
		Store:       st,
		MaxParallel: nodeCount,
		Agents: func(_ context.Context, name, _ string) (string, error) {
			return name, nil
		},
	}

	if _, err := ex.Run(context.Background(), g, input, "checkpoints", "session", ""); err != nil {
		t.Fatal(err)
	}
	st.mu.Lock()
	checkpoints := append([]store.Checkpoint(nil), st.checkpoints...)
	st.mu.Unlock()
	if len(checkpoints) != nodeCount*2 {
		t.Fatalf("checkpoints=%d, want %d", len(checkpoints), nodeCount*2)
	}
	sort.Slice(checkpoints, func(i, j int) bool {
		return checkpoints[i].Sequence < checkpoints[j].Sequence
	})
	previousCompleted := 0
	for i, ckpt := range checkpoints {
		wantSequence := i + 1
		if ckpt.Sequence != wantSequence {
			t.Fatalf("checkpoint sequence=%d, want %d", ckpt.Sequence, wantSequence)
		}
		var data CheckpointData
		if err := json.Unmarshal(ckpt.StateJSON, &data); err != nil {
			t.Fatal(err)
		}
		if data.Sequence != ckpt.Sequence {
			t.Fatalf("stored sequence=%d, payload sequence=%d", ckpt.Sequence, data.Sequence)
		}
		completed := 0
		for node, done := range data.Completed {
			if done && node != NodeStart && node != NodeEnd {
				completed++
			}
		}
		if completed < previousCompleted {
			t.Fatalf("completed count regressed from %d to %d at sequence %d", previousCompleted, completed, ckpt.Sequence)
		}
		previousCompleted = completed
	}
	if previousCompleted != nodeCount {
		t.Fatalf("last checkpoint completed=%d, want %d", previousCompleted, nodeCount)
	}
}

func TestResumeUsesStoredCheckpointSequence(t *testing.T) {
	g := &Graph{
		Name:  "resume-sequence",
		Nodes: map[string]Node{"work": {ID: "work", Type: TypeJoin}},
		Edges: []Edge{{From: NodeStart, To: "work"}, {From: "work", To: NodeEnd}},
	}
	st := store.NewMemory()
	raw, err := json.Marshal(CheckpointData{
		Completed: map[string]bool{NodeStart: true},
		Taken:     map[string]string{},
		State:     State{},
		Sequence:  2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCheckpoint(context.Background(), store.Checkpoint{
		ID: "seed", RunID: "resume-sequence", Sequence: 7, StateJSON: raw,
	}); err != nil {
		t.Fatal(err)
	}
	ex := &Executor{Store: st}
	if _, err := ex.Run(context.Background(), g, nil, "resume-sequence", "session", ""); err != nil {
		t.Fatal(err)
	}
	latest, err := st.LatestCheckpoint(context.Background(), "resume-sequence")
	if err != nil {
		t.Fatal(err)
	}
	if latest == nil || latest.Sequence != 9 {
		t.Fatalf("latest checkpoint=%+v, want sequence 9", latest)
	}
}

func TestSubgraphAndRouteEventIdentity(t *testing.T) {
	child := &Graph{
		Name:  "child",
		Nodes: map[string]Node{"work": {ID: "work", Type: TypeJoin}},
		Edges: []Edge{{From: NodeStart, To: "work"}, {From: "work", To: NodeEnd}},
	}
	outer := &Graph{
		Name: "outer",
		Nodes: map[string]Node{
			"child":  {ID: "child", Type: TypeSubgraph, Graph: "child"},
			"router": {ID: "router", Type: TypeRouter},
		},
		Edges:  []Edge{{From: NodeStart, To: "child"}, {From: "child", To: "router"}},
		Routes: map[string][]Route{"router": {{Otherwise: true, To: NodeEnd}}},
	}
	bus := event.NewBus()
	events, unsubscribe := bus.Subscribe(event.EventFilter{})
	defer unsubscribe()
	memory := store.NewMemory()
	ex := &Executor{
		Events: bus,
		Store:  memory,
		Load: func(name string) (*Graph, error) {
			return child, nil
		},
	}

	if _, err := ex.Run(context.Background(), outer, nil, "outer-run", "session-1", "root-run"); err != nil {
		t.Fatal(err)
	}
	var childStarted, route *event.Event
	for {
		select {
		case ev := <-events:
			switch {
			case ev.Type == event.GraphStarted && ev.Source == "graph/child":
				copy := ev
				childStarted = &copy
			case ev.Type == event.GraphRoute:
				copy := ev
				route = &copy
			}
		default:
			if childStarted == nil {
				t.Fatal("missing child graph.started event")
			}
			if childStarted.RunID == "outer-run" || childStarted.ParentRunID != "outer-run" || childStarted.SessionID != "session-1" {
				t.Fatalf("child identity=%+v", *childStarted)
			}
			childRun, err := memory.LoadRun(context.Background(), childStarted.RunID)
			if err != nil || childRun == nil || childRun.ParentRunID != "outer-run" || childRun.Status != "ok" {
				t.Fatalf("child run=%+v err=%v", childRun, err)
			}
			wantHash, err := Identity(child)
			if err != nil {
				t.Fatal(err)
			}
			if childRun.GraphHash != wantHash {
				t.Fatalf("child graph hash=%q, want %q", childRun.GraphHash, wantHash)
			}
			if route == nil {
				t.Fatal("missing graph.route event")
			}
			if route.RunID != "outer-run" || route.ParentRunID != "root-run" || route.SessionID != "session-1" {
				t.Fatalf("route identity=%+v", *route)
			}
			return
		}
	}
}

func TestResume(t *testing.T) {
	st := store.NewMemory()
	var hits atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	ex := &Executor{
		Events: event.NewBus(),
		Store:  st,
		Agents: func(_ context.Context, name, _ string) (string, error) {
			if name == "reviewer" {
				if hits.Add(1) == 1 {
					cancel()
					return "", context.Canceled
				}
				return `{"approved": true}`, nil
			}
			return "ok", nil
		},
		Tools: func(context.Context, string, json.RawMessage) (string, error) { return "ok", nil },
	}
	g := testGraph()
	_, err := ex.Run(ctx, g, State{"task": "x"}, "resume1", "s", "")
	if err == nil {
		t.Fatal("expected cancel")
	}
	st2, err := ex.Run(context.Background(), g, State{"task": "x"}, "resume1", "s", "")
	if err != nil {
		t.Fatal(err)
	}
	if !AsBool(st2.Get("approved")) {
		t.Fatalf("%+v", st2)
	}
}
