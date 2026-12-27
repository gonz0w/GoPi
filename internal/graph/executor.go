package graph

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"forge/internal/event"
	"forge/internal/ferr"
	"forge/internal/id"
	"forge/internal/store"
	"golang.org/x/sync/errgroup"
)

type AgentRunner func(ctx context.Context, name, prompt string) (string, error)
type ToolRunner func(ctx context.Context, name string, input json.RawMessage) (string, error)
type GraphLoader func(name string) (*Graph, error)

type ExecutionInfo struct {
	RunID       string
	SessionID   string
	ParentRunID string
	NodeID      string
	AgentID     string
}

type executionInfoKey struct{}

func ExecutionFromContext(ctx context.Context) (ExecutionInfo, bool) {
	info, ok := ctx.Value(executionInfoKey{}).(ExecutionInfo)
	return info, ok
}

func WithExecution(ctx context.Context, info ExecutionInfo) context.Context {
	return context.WithValue(ctx, executionInfoKey{}, info)
}

type Executor struct {
	Agents            AgentRunner
	Tools             ToolRunner
	Load              GraphLoader
	Events            *event.Bus
	Store             store.Store
	MaxParallel       int
	MaxDepth          int
	MaxNodeExecutions int
	Timeout           time.Duration
}

type executionBudget struct {
	used atomic.Int64
	max  int64
}

type executionBudgetKey struct{}

const completionCheckpointTimeout = 5 * time.Second

type CheckpointData struct {
	Completed map[string]bool   `json:"completed"`
	Taken     map[string]string `json:"taken"`
	Current   []string          `json:"current"`
	State     State             `json:"state"`
	Sequence  int               `json:"sequence"`
}

// Identity returns the stable identity persisted with resumable graph runs.
func Identity(g *Graph) (string, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return "", ferr.Graph("identity", "encode graph: "+err.Error())
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)), nil
}

func (e *Executor) Run(ctx context.Context, g *Graph, input State, runID, sessionID, parent string) (State, error) {
	if err := g.Validate(); err != nil {
		return nil, ferr.Graph("validation", err.Error())
	}
	if e.Store != nil {
		if err := validatePersistedParallel(g); err != nil {
			return nil, ferr.Graph("validation", err.Error())
		}
	}
	if err := g.ValidateState(input); err != nil {
		return nil, ferr.Graph("state", err.Error())
	}
	if e.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}
	if ctx.Value(executionBudgetKey{}) == nil {
		max := e.MaxNodeExecutions
		if max <= 0 {
			max = 256
		}
		ctx = context.WithValue(ctx, executionBudgetKey{}, &executionBudget{max: int64(max)})
	}
	ctx = WithExecution(ctx, ExecutionInfo{
		RunID: runID, SessionID: sessionID, ParentRunID: parent,
	})
	st := g.InitState(input)
	completed := map[string]bool{NodeStart: true}
	taken := map[string]string{}
	seq := 0
	e.emit(event.GraphStarted, "graph/"+g.Name, runID, sessionID, parent, map[string]any{"graph": g.Name})

	if e.Store != nil {
		ck, err := e.Store.LatestCheckpoint(ctx, runID)
		if err != nil {
			return nil, ferr.Graph("checkpoint", "load checkpoint: "+err.Error())
		}
		if ck != nil {
			var data CheckpointData
			if err := json.Unmarshal(ck.StateJSON, &data); err != nil {
				return nil, ferr.Graph("checkpoint", "decode checkpoint: "+err.Error())
			}
			if data.Completed == nil || data.State == nil {
				return nil, ferr.Graph("checkpoint", "checkpoint is missing required state")
			}
			completed = data.Completed
			taken = data.Taken
			if taken == nil {
				taken = map[string]string{}
			}
			st = data.State
			seq = ck.Sequence
		}
	}

	for {
		if err := ctx.Err(); err != nil {
			return st, err
		}
		ready := e.ready(g, completed, taken)
		if contains(ready, NodeEnd) || (len(ready) == 0 && completed[NodeEnd]) {
			e.emit(event.GraphCompleted, "graph/"+g.Name, runID, sessionID, parent, map[string]any{"graph": g.Name})
			return st, nil
		}
		if len(ready) == 0 {
			keys := make([]string, 0, len(completed))
			for k, v := range completed {
				if v {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			return st, ferr.Graph("stuck", "no ready nodes after "+strings.Join(keys, ","))
		}
		work := filterEnd(ready)
		if len(work) == 0 {
			completed[NodeEnd] = true
			e.emit(event.GraphCompleted, "graph/"+g.Name, runID, sessionID, parent, map[string]any{"graph": g.Name})
			return st, nil
		}
		limit := e.MaxParallel
		if limit <= 0 {
			limit = 8
		}
		jobs := make([]nodeExecution, len(work))
		for i, nodeID := range work {
			node, ok := g.Node(nodeID)
			if !ok && nodeID != NodeEnd {
				if g.IsRouter(nodeID) {
					node = Node{ID: nodeID, Type: TypeRouter}
				} else {
					return st, ferr.Graph("node", "unknown node "+nodeID)
				}
			}
			jobs[i] = nodeExecution{
				node:  node,
				input: st.Snapshot(),
				checkpoint: e.checkpoint(runID, nodeID, &seq, CheckpointData{
					Completed: copyBool(completed),
					Taken:     copyStr(taken),
					Current:   []string{nodeID},
					State:     st.Snapshot(),
				}),
			}
		}
		grp, gctx := errgroup.WithContext(ctx)
		grp.SetLimit(limit)
		for i := range jobs {
			job := &jobs[i]
			grp.Go(func() error {
				job.err = e.execNode(gctx, g, job, runID, sessionID, parent)
				return job.err
			})
		}
		executionErr := grp.Wait()
		commitCtx := ctx
		cancelCommit := func() {}
		if executionErr != nil || ctx.Err() != nil {
			commitCtx, cancelCommit = context.WithTimeout(context.WithoutCancel(ctx), completionCheckpointTimeout)
		}
		var checkpointErrs []error
		for i := range jobs {
			if jobs[i].err != nil {
				continue
			}
			if err := e.commitNode(commitCtx, g, jobs[i], &st, completed, taken, &seq, runID, sessionID, parent); err != nil {
				checkpointErrs = append(checkpointErrs, fmt.Errorf("checkpoint completed node %q: %w", jobs[i].node.ID, err))
			}
		}
		cancelCommit()
		if executionErr != nil || len(checkpointErrs) > 0 {
			return st, errors.Join(executionErr, errors.Join(checkpointErrs...))
		}
	}
}

type nodeExecution struct {
	node       Node
	input      State
	output     State
	checkpoint *store.Checkpoint
	startedAt  time.Time
	err        error
}

func (e *Executor) execNode(ctx context.Context, g *Graph, job *nodeExecution, runID, sessionID, parent string) error {
	job.startedAt = time.Now()
	e.emit(event.GraphNodeStarted, "graph/"+g.Name, runID, sessionID, parent, nodeEventData(job.node))
	if err := e.saveCkpt(ctx, job.checkpoint); err != nil {
		return err
	}
	out, err := e.dispatch(ctx, g, job.node, job.input, runID, sessionID)
	if err != nil {
		return err
	}
	job.output = out
	return nil
}

func (e *Executor) commitNode(ctx context.Context, g *Graph, job nodeExecution, st *State, completed map[string]bool, taken map[string]string, seq *int, runID, sessionID, parent string) error {
	nodeID := job.node.ID
	var routeTo string
	st.Merge(job.output)
	completed[nodeID] = true
	next := e.successors(g, job.node, *st)
	if g.IsRouter(nodeID) && len(next) > 0 {
		taken[nodeID] = next[0]
		routeTo = next[0]
		if completed[next[0]] && next[0] != NodeEnd {
			uncompleteFrom(g, next[0], nodeID, completed)
			delete(completed, nodeID)
		}
	}
	for _, n := range next {
		if n == NodeEnd {
			completed[NodeEnd] = true
		}
	}
	ckpt := e.checkpoint(runID, nodeID, seq, CheckpointData{
		Completed: copyBool(completed),
		Taken:     copyStr(taken),
		State:     st.Snapshot(),
	})

	if routeTo != "" {
		e.emit(event.GraphRoute, "graph/"+g.Name, runID, sessionID, parent, map[string]any{
			"from": nodeID, "to": routeTo,
		})
	}
	e.emit(event.StateUpdated, "graph/"+g.Name, runID, sessionID, parent, map[string]any{"node": nodeID})
	data := nodeEventData(job.node)
	data["duration_ms"] = time.Since(job.startedAt).Milliseconds()
	if result, ok := job.output[nodeID]; ok {
		data["result"] = result
	}
	e.emit(event.GraphNodeDone, "graph/"+g.Name, runID, sessionID, parent, data)
	return e.saveCkpt(ctx, ckpt)
}

func nodeEventData(node Node) map[string]any {
	return map[string]any{
		"node":  node.ID,
		"type":  effectiveNodeType(node),
		"agent": node.Agent,
		"tool":  node.Tool,
		"graph": node.Graph,
	}
}

func effectiveNodeType(node Node) string {
	if node.Type != "" {
		return node.Type
	}
	if node.Agent != "" {
		return TypeAgent
	}
	if node.Tool != "" {
		return TypeTool
	}
	return ""
}

func (e *Executor) dispatch(ctx context.Context, g *Graph, node Node, st State, runID, sessionID string) (State, error) {
	if budget, ok := ctx.Value(executionBudgetKey{}).(*executionBudget); ok && budget.used.Add(1) > budget.max {
		return nil, ferr.Graph("limit", fmt.Sprintf("graph exceeded %d node executions", budget.max))
	}
	info, _ := ExecutionFromContext(ctx)
	info.RunID = runID
	info.SessionID = sessionID
	info.NodeID = node.ID
	info.AgentID = node.Agent
	ctx = WithExecution(ctx, info)
	if node.Timeout != "" {
		timeout, err := time.ParseDuration(node.Timeout)
		if err != nil {
			return nil, ferr.Graph("timeout", "invalid timeout for node "+node.ID+": "+err.Error())
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := e.dispatchNode(ctx, g, node, st, runID, sessionID)
	if err != nil {
		return out, err
	}
	return out, nil
}

func validatePersistedParallel(g *Graph) error {
	ids := make([]string, 0, len(g.Nodes))
	for nodeID := range g.Nodes {
		ids = append(ids, nodeID)
	}
	sort.Strings(ids)
	for _, nodeID := range ids {
		node := g.Nodes[nodeID]
		if effectiveNodeType(node) != TypeParallel {
			continue
		}
		for _, childID := range node.Nodes {
			child := g.Nodes[childID]
			typ := effectiveNodeType(child)
			if typ != TypeAgent && typ != TypeTool && typ != TypeSubgraph {
				continue
			}
			return fmt.Errorf("persisted parallel node %q cannot contain %s child %q because parallel children are not independently checkpointed", nodeID, typ, childID)
		}
	}
	return nil
}

func (e *Executor) dispatchNode(ctx context.Context, g *Graph, node Node, st State, runID, sessionID string) (State, error) {
	typ := effectiveNodeType(node)
	if typ == "" && g.IsRouter(node.ID) {
		typ = TypeRouter
	}
	switch typ {
	case TypeRouter, TypeJoin:
		return nil, nil
	case TypeParallel:
		return e.runParallel(ctx, g, node, st, runID, sessionID)
	case TypeAgent:
		if e.Agents == nil {
			return nil, ferr.Graph("agent", "no agent runner")
		}
		prompt := render(node.Prompt, st)
		if prompt == "" {
			if v := st.Get("task"); v != nil {
				prompt = stringify(v)
			} else {
				b, _ := json.Marshal(st)
				prompt = string(b)
			}
		}
		if node.Output == nil {
			text, err := e.Agents(ctx, node.Agent, prompt)
			if err != nil {
				return nil, err
			}
			out := State{node.ID: text}
			if obj := extractJSON(text); obj != nil {
				out.Merge(obj)
			}
			return out, nil
		}
		originalPrompt := prompt
		var lastText string
		var validationErr error
		for attempt := 0; attempt <= node.Output.RepairAttempts; attempt++ {
			request := AgentOutputRequest{Name: node.Output.Name, Schema: node.Output.Schema, Repair: attempt > 0}
			if report := st.Get("check_report"); report != nil {
				request.CheckReport, _ = json.Marshal(report)
			}
			text, err := e.Agents(WithAgentOutput(ctx, request), node.Agent, prompt)
			if err != nil {
				return nil, err
			}
			lastText = text
			object, err := parseStructuredOutput(text, node.Output.Schema)
			if err == nil {
				out := State{node.ID: text}
				out.Merge(object)
				return out, nil
			}
			validationErr = err
			prompt = repairOutputPrompt(originalPrompt, text, err)
		}
		return State{node.ID: lastText}, ferr.Graph("agent_output", fmt.Sprintf("node %s returned invalid structured output: %v", node.ID, validationErr))
	case TypeTool:
		if e.Tools == nil {
			return nil, ferr.Graph("tool", "no tool runner")
		}
		input := renderMap(node.Input, st)
		raw, _ := json.Marshal(input)
		text, err := e.Tools(ctx, node.Tool, raw)
		if err != nil {
			return State{node.ID: text}, err
		}
		out := State{node.ID: text}
		if obj := extractJSON(text); obj != nil {
			out.Merge(obj)
		}
		return out, nil
	case TypeSubgraph:
		if e.Load == nil {
			return nil, ferr.Graph("subgraph", "no graph loader")
		}
		depth := depthOf(ctx)
		max := e.MaxDepth
		if max <= 0 {
			max = 5
		}
		if depth >= max {
			return nil, ferr.Graph("depth", "max graph depth exceeded")
		}
		sg, err := e.Load(node.Graph)
		if err != nil {
			return nil, err
		}
		graphHash, err := Identity(sg)
		if err != nil {
			return nil, err
		}
		child := st.Snapshot()
		if node.Input != nil {
			child.Merge(renderMap(node.Input, st))
		}
		childRunID := id.New()
		now := time.Now().UTC()
		inputJSON, _ := json.Marshal(child)
		if e.Store != nil {
			if err := e.Store.SaveRun(ctx, store.Run{
				ID: childRunID, SessionID: sessionID, ParentRunID: runID,
				Kind: "graph", Name: sg.Name, Status: "running", GraphPath: node.Graph,
				GraphHash: graphHash, InputJSON: inputJSON, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return nil, err
			}
		}
		res, err := e.Run(withDepth(ctx, depth+1), sg, child, childRunID, sessionID, runID)
		if e.Store != nil {
			status := "ok"
			if err != nil {
				status = "error"
			}
			saveErr := e.Store.SaveRun(ctx, store.Run{
				ID: childRunID, SessionID: sessionID, ParentRunID: runID,
				Kind: "graph", Name: sg.Name, Status: status, GraphPath: node.Graph,
				GraphHash: graphHash, InputJSON: inputJSON, CreatedAt: now, UpdatedAt: time.Now().UTC(),
			})
			err = errors.Join(err, saveErr)
		}
		if err != nil {
			return nil, err
		}
		return State{node.ID: res}, nil
	default:
		return nil, ferr.Graph("type", "unsupported node type "+typ)
	}
}

func (e *Executor) runParallel(ctx context.Context, g *Graph, node Node, st State, runID, sessionID string) (State, error) {
	limit := e.MaxParallel
	if limit <= 0 {
		limit = 8
	}
	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(limit)
	outputs := make([]State, len(node.Nodes))
	for i, id := range node.Nodes {
		i := i
		id := id
		child, ok := g.Node(id)
		if !ok {
			return nil, ferr.Graph("node", "unknown parallel child "+id)
		}
		grp.Go(func() error {
			out, err := e.dispatch(gctx, g, child, st.Snapshot(), runID, sessionID)
			if err != nil {
				return err
			}
			outputs[i] = out
			return nil
		})
	}
	if err := grp.Wait(); err != nil {
		return nil, err
	}
	merged := State{}
	for _, out := range outputs {
		merged.Merge(out)
	}
	return merged, nil
}

func (e *Executor) ready(g *Graph, completed map[string]bool, taken map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	consider := func(id string) {
		if id == "" || seen[id] || completed[id] {
			return
		}
		if e.isReady(g, id, completed, taken) {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, n := range g.Outgoing(NodeStart) {
		consider(n)
	}
	for id := range g.Nodes {
		consider(id)
	}
	for _, routes := range g.Routes {
		for _, r := range routes {
			consider(r.To)
		}
	}
	for _, e := range g.Edges {
		consider(e.To)
	}
	sort.Strings(out)
	return out
}

func (e *Executor) isReady(g *Graph, id string, completed map[string]bool, taken map[string]string) bool {
	if completed[id] {
		return false
	}
	preds := e.livePreds(g, id, taken)
	if len(preds) == 0 {
		return hasEdge(g, NodeStart, id) && completed[NodeStart]
	}
	for _, p := range preds {
		if !completed[p] {
			return false
		}
	}
	return true
}

func (e *Executor) livePreds(g *Graph, id string, taken map[string]string) []string {
	var preds []string
	seen := map[string]bool{}
	for _, edge := range g.Edges {
		if edge.To != id {
			continue
		}
		if g.IsRouter(edge.From) {
			continue
		}
		if !seen[edge.From] {
			preds = append(preds, edge.From)
			seen[edge.From] = true
		}
	}
	if len(preds) > 0 {
		return preds
	}
	for src, dest := range taken {
		if dest == id && !seen[src] {
			preds = append(preds, src)
			seen[src] = true
		}
	}
	return preds
}

func (e *Executor) successors(g *Graph, node Node, st State) []string {
	if routes, ok := g.Routes[node.ID]; ok {
		to := EvalRoute(routes, st)
		if to != "" {
			return []string{to}
		}
	}
	if g.IsRouter(node.ID) {
		return nil
	}
	return g.Outgoing(node.ID)
}

func (e *Executor) checkpoint(runID, nodeID string, seq *int, data CheckpointData) *store.Checkpoint {
	if e.Store == nil {
		return nil
	}
	(*seq)++
	data.Sequence = *seq
	raw, _ := json.Marshal(data)
	return &store.Checkpoint{
		ID:        id.NewLong(),
		RunID:     runID,
		NodeID:    nodeID,
		Sequence:  data.Sequence,
		StateJSON: raw,
		CreatedAt: time.Now().UTC(),
	}
}

func (e *Executor) saveCkpt(ctx context.Context, ckpt *store.Checkpoint) error {
	if ckpt == nil {
		return nil
	}
	return e.Store.SaveCheckpoint(ctx, *ckpt)
}

func (e *Executor) emit(typ, src, runID, sessionID, parent string, data any) {
	if e.Events == nil {
		return
	}
	ev := event.New(typ, src, runID, sessionID, data)
	ev.ParentRunID = parent
	e.Events.Publish(ev)
}

func hasEdge(g *Graph, from, to string) bool {
	for _, e := range g.Edges {
		if e.From == from && e.To == to {
			return true
		}
	}
	return false
}

func uncompleteFrom(g *Graph, start, stop string, completed map[string]bool) {
	stack := []string{start}
	seen := map[string]bool{}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == stop || n == NodeEnd || seen[n] {
			continue
		}
		seen[n] = true
		delete(completed, n)
		for _, s := range g.Outgoing(n) {
			stack = append(stack, s)
		}
		if rs, ok := g.Routes[n]; ok {
			for _, r := range rs {
				stack = append(stack, r.To)
			}
		}
	}
}

func render(s string, st State) string {
	if s == "" {
		return s
	}
	out := s
	for _, key := range keysOf(st) {
		out = strings.ReplaceAll(out, "{{state."+key+"}}", stringify(st.Get(key)))
	}
	return out
}

func renderMap(m map[string]any, st State) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := map[string]any{}
	for k, v := range m {
		out[k] = renderValue(v, st)
	}
	return out
}

func renderValue(v any, st State) any {
	switch t := v.(type) {
	case string:
		if path, ok := strings.CutPrefix(t, "{{state."); ok {
			if path, ok = strings.CutSuffix(path, "}}"); ok && path != "" && !strings.ContainsAny(path, "{}") {
				return st.Get(path)
			}
		}
		return render(t, st)
	case map[string]any:
		return renderMap(t, st)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = renderValue(item, st)
		}
		return out
	default:
		return v
	}
}

func keysOf(st State) []string {
	var keys []string
	for k := range st {
		keys = append(keys, k)
	}
	return keys
}

func extractJSON(text string) State {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal([]byte(text), &obj) == nil {
		return State(obj)
	}
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start >= 0 && end > start {
		if json.Unmarshal([]byte(text[start:end+1]), &obj) == nil {
			return State(obj)
		}
	}
	return nil
}

func copyBool(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyStr(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func filterEnd(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x != NodeEnd {
			out = append(out, x)
		}
	}
	return out
}

type depthKey struct{}

func depthOf(ctx context.Context) int {
	v, _ := ctx.Value(depthKey{}).(int)
	return v
}

func withDepth(ctx context.Context, d int) context.Context {
	return context.WithValue(ctx, depthKey{}, d)
}

func FormatState(st State) string {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Sprint(st)
	}
	return string(b)
}
