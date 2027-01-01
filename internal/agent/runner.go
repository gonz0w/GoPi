package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"forge/internal/event"
	"forge/internal/ferr"
	"forge/internal/id"
	"forge/internal/model"
	"forge/internal/session"
	"forge/internal/tool"
)

type Executor interface {
	Execute(ctx context.Context, call model.ToolCall) (tool.Result, error)
	Specs() []model.ToolSpec
}

type effectExecutor interface {
	Effect(name string) (tool.Effect, error)
}

type Params struct {
	Summary               event.ContextSummary
	firstDelta            *time.Time
	ModelRevision         uint64
	SingleFill            bool
	Agent                 Agent
	Session               *session.Session
	Model                 model.Model
	Tools                 Executor
	Events                *event.Bus
	Save                  func() error
	RunID                 string
	ParentRunID           string
	NodeID                string
	Provider              string
	ProviderModel         string
	RepositoryContext     string
	TurnContext           string
	MaxTokens             int
	ReserveTokens         int
	Attempts              int
	RetryStrategy         string
	RetryInitial          time.Duration
	RetryMaximum          time.Duration
	StreamIdleTimeout     time.Duration
	RetryJitter           float64
	MaxToolParallelism    int
	ResponseFormat        *model.ResponseFormat
	ConversationSessionID string
}

const repositoryContextHeading = "Repository context (frozen for this session; use code tools or file reads for current state):\n"
const proactiveContextPercent = 90

func Run(ctx context.Context, p Params) error {
	src := "agent/" + p.Agent.Name
	p.Events.Publish(agentEvent(p, event.AgentStarted, src,
		map[string]any{"agent": p.Agent.Name, "model": p.Model.ID()}))
	var runErr error
	defer func() {
		data := map[string]any{"status": "complete"}
		if runErr != nil {
			data["status"] = "failed"
			data["error"] = runErr.Error()
		}
		p.Events.Publish(agentEvent(p, event.AgentCompleted, src, data))
	}()

	maxTurns := p.Agent.MaxTurns
	if p.SingleFill {
		maxTurns, p.Attempts = 1, 1
	}
	if maxTurns <= 0 {
		maxTurns = 32
	}
	if p.Agent.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.Agent.Timeout)
		defer cancel()
	}

	if p.Session.Metadata == nil {
		p.Session.Metadata = map[string]string{}
	}
	for turn := 0; turn < maxTurns; turn++ {
		p.Session.Metadata["turn"] = strconv.Itoa(turn + 1)
		if err := ctx.Err(); err != nil {
			runErr = err
			return err
		}
		msgs := activeMessages(p.Agent.SystemPrompt, p.RepositoryContext, p.Session.Messages)
		if p.TurnContext != "" {
			// Only the request copy carries selected material. Never persist it in the session.
			for i := len(msgs) - 1; i >= 0; i-- {
				if msgs[i].Role == "user" {
					msgs[i].Content += "\n\n" + p.TurnContext
					break
				}
			}
		}
		requestID := id.NewLong()
		req := model.Request{
			Messages:       msgs,
			Temperature:    p.Agent.Temperature,
			MaxTokens:      p.Agent.MaxTokens,
			SessionID:      p.Session.ID,
			RequestID:      requestID,
			ResponseFormat: p.ResponseFormat,
		}
		if p.Tools != nil {
			req.Tools = p.Tools.Specs()
		}
		hardBudget := p.MaxTokens - p.ReserveTokens
		targetBudget := hardBudget
		compactionReserve := p.ReserveTokens
		if hardBudget > 0 && !p.SingleFill {
			targetBudget = hardBudget * proactiveContextPercent / 100
			compactionReserve = p.MaxTokens - targetBudget
		}
		budgetTelemetry := map[string]any{
			"model_revision": p.ModelRevision, "request_id": requestID, "strategy": "estimated", "budget": hardBudget, "target_budget": targetBudget,
			"before_tokens":          model.EstimateTokens(req.Messages) + model.EstimateToolTokens(req.Tools),
			"before_categories":      contextCategories(p.Agent.SystemPrompt, p.RepositoryContext, p.Session.Messages, req.Tools),
			"frozen_prefix_retained": p.RepositoryContext != "",
		}
		if counter, ok := p.Model.(model.TokenCounter); ok {
			memo := &tokenCountMemo{counter: counter, values: map[[32]byte]int{}}
			if count, err := memo.CountTokens(ctx, req); err == nil {
				budgetTelemetry["strategy"] = "exact"
				budgetTelemetry["before_tokens"] = count
				var exact bool
				req.Messages, exact, runErr = compactToExactBudget(ctx, memo, req, count, p.MaxTokens, compactionReserve)
				if exact {
					probe := req
					if after, err := memo.CountTokens(ctx, probe); err == nil {
						budgetTelemetry["after_tokens"] = after
					}
				} else {
					budgetTelemetry["strategy"] = "estimated"
				}
			} else {
				req.Messages, runErr = compact(req, p.MaxTokens, compactionReserve)
			}
			budgetTelemetry["count_calls"] = memo.calls
			budgetTelemetry["count_cache_hits"] = memo.hits
		} else {
			req.Messages, runErr = compact(req, p.MaxTokens, compactionReserve)
		}
		if runErr != nil {
			return runErr
		}
		if _, ok := budgetTelemetry["after_tokens"]; !ok {
			budgetTelemetry["strategy"] = "estimated"
			budgetTelemetry["after_tokens"] = model.EstimateTokens(req.Messages) + model.EstimateToolTokens(req.Tools)
		}
		compacted := hasCompactionNote(req.Messages)
		if p.SingleFill && compacted {
			runErr = contextOverflow(hardBudget)
			return runErr
		}
		droppedMessages := len(msgs) - len(req.Messages)
		if compacted {
			droppedMessages++ // The note occupies one slot that did not exist in the original request.
		}
		budgetTelemetry["compacted"] = compacted
		budgetTelemetry["dropped_messages"] = droppedMessages
		summary := p.Summary
		summary.SkillBodies, summary.SkillMenu = p.Agent.SkillBodies, p.Agent.SkillMenu
		summary.Tools = len(req.Tools)
		for _, msg := range req.Messages {
			if msg.Role != "system" {
				summary.Messages++
			}
		}
		summary.Excluded = max(0, len(p.Session.Messages)-summary.Messages)
		if p.TurnContext != "" {
			retained := false
			for _, m := range req.Messages {
				if m.Role == "user" && strings.HasSuffix(m.Content, p.TurnContext) {
					retained = true
					break
				}
			}
			if !retained {
				summary.Excerpts = 0
				summary.Symbols, summary.Tasks, summary.Files, summary.Artifacts = 0, 0, 0, 0
			}
		}
		budgetTelemetry["context_summary"] = summary
		budgetTelemetry["after_categories"] = contextCategories(p.Agent.SystemPrompt, p.RepositoryContext, conversationMessages(req.Messages), req.Tools)
		advertisedTools := append([]model.ToolSpec(nil), req.Tools...)
		p.Events.Publish(agentEvent(p, event.ModelContextBudgeted, "model/"+p.Model.ID(), budgetTelemetry))
		started := time.Now()
		telemetry := map[string]any{
			"request_id": requestID, "agent": p.Agent.Name, "turn": turn,
			"model_profile": p.Model.ID(), "message_count": len(req.Messages), "tool_count": len(req.Tools),
			"estimated_message_tokens": model.EstimateTokens(req.Messages),
			"estimated_tool_tokens":    model.EstimateToolTokens(req.Tools),
		}
		telemetry["estimated_input_tokens"] = telemetry["estimated_message_tokens"].(int) + telemetry["estimated_tool_tokens"].(int)
		if p.NodeID != "" {
			telemetry["node"] = p.NodeID
		}
		if p.Provider != "" {
			telemetry["provider"] = p.Provider
		}
		if p.ProviderModel != "" {
			telemetry["provider_model"] = p.ProviderModel
		}
		p.Events.Publish(agentEvent(p, event.ModelReqStarted, "model/"+p.Model.ID(), map[string]any{
			"model_revision": p.ModelRevision, "request_id": requestID, "agent": p.Agent.Name, "node": p.NodeID, "model_profile": p.Model.ID(), "provider": p.Provider,
			"provider_model": p.ProviderModel, "turn": turn, "message_count": len(req.Messages), "tool_count": len(req.Tools),
			"estimated_message_tokens": telemetry["estimated_message_tokens"], "estimated_tool_tokens": telemetry["estimated_tool_tokens"],
			"estimated_input_tokens": telemetry["estimated_input_tokens"],
		}))
		var first time.Time
		p.firstDelta = &first
		resp, usage, usageReported, retries, err := requestWithRetry(ctx, p, req, requestID)
		if !first.IsZero() {
			telemetry["first_delta_us"] = first.Sub(started).Microseconds()
		}
		p.Session.Usage.InputTokens += usage.InputTokens
		p.Session.Usage.OutputTokens += usage.OutputTokens
		p.Session.Usage.CachedInputTokens += usage.CachedInputTokens
		completeRequest(p, telemetry, started, retries, usage, usageReported, err)
		if err != nil {
			markSafeToResume(err, turn == 0)
			if p.Save != nil {
				_ = p.Save()
			}
			runErr = err
			return err
		}
		// A rejected call has no tool result. Keep it out of subsequent turns.
		if len(resp.ToolCalls) > 0 && p.Tools == nil {
			runErr = ferr.Tool("unavailable", "tool calls received but no tools configured")
			return runErr
		}
		p.Session.Add(resp)
		if p.Save != nil {
			if err := p.Save(); err != nil {
				runErr = err
				return err
			}
		}
		if len(resp.ToolCalls) == 0 {
			return nil
		}
		results, errs := executeModelToolCalls(ctx, p.Tools, advertisedTools, resp.ToolCalls, p.MaxToolParallelism)
		for i, call := range resp.ToolCalls {
			p.Session.AddToolResult(call, formatToolObservation(results[i], errs[i], 2000))
		}
		if p.Save != nil {
			if err := p.Save(); err != nil {
				runErr = err
				return err
			}
		}
		if p.SingleFill {
			for i, res := range results {
				if errs[i] != nil || res.IsError {
					runErr = ferr.Tool("fill", "executor tool batch failed")
					return runErr
				}
			}
			return nil
		}
	}
	runErr = ferr.New(ferr.KindRuntime, "max_turns", "agent exceeded max turns")
	return runErr
}

func contextCategories(systemPrompt, repositoryContext string, messages []model.Message, tools []model.ToolSpec) map[string]int {
	estimate := func(role, content string) int {
		if content == "" {
			return 0
		}
		return model.EstimateTokens([]model.Message{{Role: role, Content: content}})
	}
	return map[string]int{
		"instructions": estimate("system", systemPrompt),
		"repository":   estimate("system", repositoryContext),
		"conversation": model.EstimateTokens(messages),
		"tools":        model.EstimateToolTokens(tools),
	}
}

func conversationMessages(messages []model.Message) []model.Message {
	if len(messages) > 0 && messages[0].Role == "system" {
		return messages[1:]
	}
	return messages
}

func hasCompactionNote(messages []model.Message) bool {
	for _, message := range messages {
		if message.Role == "system" && message.Content == compactionNote {
			return true
		}
	}
	return false
}

type advertisedToolsKey struct{}

func withAdvertisedTools(ctx context.Context, specs []model.ToolSpec) context.Context {
	allowed := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		allowed[spec.Name] = struct{}{}
	}
	return context.WithValue(ctx, advertisedToolsKey{}, allowed)
}

// RequireAdvertisedTool is a defense-in-depth check for model-only executor bridges.
// Deterministic graph tool nodes do not carry this model request context.
func RequireAdvertisedTool(ctx context.Context, name string) error {
	allowed, ok := ctx.Value(advertisedToolsKey{}).(map[string]struct{})
	if !ok {
		return ferr.Tool("not_advertised", "model tool execution is missing its advertised tool set")
	}
	if _, ok := allowed[name]; !ok {
		return ferr.Tool("not_advertised", "model called unadvertised tool "+name)
	}
	return nil
}

func executeModelToolCalls(ctx context.Context, executor Executor, specs []model.ToolSpec, calls []model.ToolCall, maxParallel int) ([]tool.Result, []error) {
	results := make([]tool.Result, len(calls))
	errs := make([]error, len(calls))
	ctx = withAdvertisedTools(ctx, specs)
	allowed := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		allowed[spec.Name] = struct{}{}
	}
	for i := 0; i < len(calls); {
		if _, ok := allowed[calls[i].Name]; !ok {
			errs[i] = ferr.Tool("not_advertised", "model called unadvertised tool "+calls[i].Name)
			i++
			continue
		}
		if executorEffect(executor, calls[i].Name) != tool.EffectReadOnly {
			results[i], errs[i] = executor.Execute(ctx, calls[i])
			i++
			continue
		}
		end := i + 1
		for end < len(calls) {
			if _, ok := allowed[calls[end].Name]; !ok || executorEffect(executor, calls[end].Name) != tool.EffectReadOnly {
				break
			}
			end++
		}
		executeReadBatch(ctx, executor, calls, results, errs, i, end, maxParallel)
		i = end
	}
	return results, errs
}

func executorEffect(executor Executor, name string) tool.Effect {
	provider, ok := executor.(effectExecutor)
	if !ok {
		return tool.EffectMutation
	}
	effect, err := provider.Effect(name)
	if err != nil {
		return tool.EffectMutation
	}
	return effect
}

func executeReadBatch(ctx context.Context, executor Executor, calls []model.ToolCall, results []tool.Result, errs []error, start, end, maxParallel int) {
	limit := maxParallel
	if limit <= 0 || limit > end-start {
		limit = end - start
	}
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := start; i < end; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}
			results[i], errs[i] = executor.Execute(ctx, calls[i])
		}()
	}
	wg.Wait()
}

type tokenCountMemo struct {
	counter model.TokenCounter
	values  map[[32]byte]int
	calls   int
	hits    int
}

func (m *tokenCountMemo) CountTokens(ctx context.Context, request model.Request) (int, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return 0, err
	}
	key := sha256.Sum256(raw)
	if count, ok := m.values[key]; ok {
		m.hits++
		return count, nil
	}
	m.calls++
	count, err := m.counter.CountTokens(ctx, request)
	if err == nil {
		m.values[key] = count
	}
	return count, err
}

func compactToExactBudget(ctx context.Context, counter model.TokenCounter, req model.Request, count, maxTokens, reserve int) ([]model.Message, bool, error) {
	if maxTokens <= 0 || count <= maxTokens-reserve {
		return req.Messages, true, nil
	}
	budget := maxTokens - reserve
	prefix, units, leadingTools := messageUnits(req.Messages)
	base := compactionCandidate(prefix, units, len(units)-1, leadingTools, true)
	probe := req
	probe.Messages = base
	n, err := counter.CountTokens(ctx, probe)
	if err != nil {
		messages, compactErr := compactEstimated(req, maxTokens, reserve, true)
		return messages, false, compactErr
	}
	if n > budget {
		base = compactionCandidate(prefix, units, len(units)-1, leadingTools, false)
		probe.Messages = base
		n, err = counter.CountTokens(ctx, probe)
		if err != nil {
			messages, compactErr := compactEstimated(req, maxTokens, reserve, true)
			return messages, false, compactErr
		}
		if n > budget {
			return nil, true, contextOverflow(budget)
		}
	}
	best := base
	for start := len(units) - 1; start >= 0; start-- {
		if !leadingTools && start == 0 {
			continue
		}
		candidate := compactionCandidate(prefix, units, start, leadingTools, true)
		probe.Messages = candidate
		n, err = counter.CountTokens(ctx, probe)
		if err != nil {
			messages, compactErr := compactEstimated(req, maxTokens, reserve, true)
			return messages, false, compactErr
		}
		if n > budget {
			candidate = compactionCandidate(prefix, units, start, leadingTools, false)
			probe.Messages = candidate
			n, err = counter.CountTokens(ctx, probe)
			if err != nil {
				messages, compactErr := compactEstimated(req, maxTokens, reserve, true)
				return messages, false, compactErr
			}
			if n > budget {
				break
			}
		}
		best = candidate
	}
	return best, true, nil
}

// activeMessages keeps agent instructions scoped to this run instead of
// persisting one agent's system prompt into a shared conversation.
func activeMessages(systemPrompt, repositoryContext string, messages []model.Message) []model.Message {
	return BuildActiveMessages(systemPrompt, repositoryContext, messages)
}

func BuildActiveMessages(systemPrompt, repositoryContext string, messages []model.Message) []model.Message {
	out := make([]model.Message, 0, len(messages)+1)
	if repositoryContext != "" {
		if systemPrompt != "" {
			systemPrompt += "\n\n"
		}
		systemPrompt += repositoryContextHeading + repositoryContext
	}
	if systemPrompt != "" {
		out = append(out, model.Message{Role: "system", Content: systemPrompt})
	}
	for _, msg := range messages {
		if msg.Role != "system" {
			out = append(out, msg)
		}
	}
	return out
}

func requestWithRetry(ctx context.Context, p Params, req model.Request, requestID string) (model.Message, model.Usage, bool, int, error) {
	attempts := p.Attempts
	if attempts <= 0 {
		attempts = 1
	}
	var last error
	for i := 0; i < attempts; i++ {
		attemptCtx, cancel := context.WithCancel(ctx)
		ch, err := p.Model.Stream(attemptCtx, req)
		var msg model.Message
		var usage model.Usage
		var usageReported bool
		if err == nil {
			msg, usage, usageReported, err = consume(attemptCtx, p, ch, requestID)
		}
		cancel()
		if err == nil {
			return msg, usage, usageReported, i, nil
		}
		last = err
		if !ferr.IsRetryable(err) || i == attempts-1 {
			return msg, usage, usageReported, i, err
		}
		delay := retryDelay(p, i)
		p.Events.Publish(agentEvent(p, event.ModelRetry, "model/"+p.Model.ID(), map[string]any{
			"request_id": requestID, "attempt": i + 2, "retry_count": i + 1, "delay": delay.String(), "error": err.Error(),
		}))
		select {
		case <-ctx.Done():
			return msg, usage, usageReported, i, ctx.Err()
		case <-time.After(delay):
		}
	}
	return model.Message{}, model.Usage{}, false, attempts - 1, last
}

func retryDelay(p Params, attempt int) time.Duration {
	delay := p.RetryInitial
	if delay <= 0 {
		delay = 200 * time.Millisecond
	}
	if p.RetryStrategy != "constant" {
		delay *= time.Duration(1 << attempt)
	}
	if p.RetryMaximum > 0 && delay > p.RetryMaximum {
		delay = p.RetryMaximum
	}
	if p.RetryJitter > 0 {
		factor := 1 + ((rand.Float64()*2 - 1) * p.RetryJitter)
		delay = time.Duration(float64(delay) * factor)
	}
	return delay
}

func markSafeToResume(err error, safe bool) {
	var target *ferr.Error
	if !safe || !errors.As(err, &target) || !target.Retryable {
		return
	}
	if target.Meta == nil {
		target.Meta = map[string]any{}
	}
	target.Meta["safe_to_resume"] = true
}

func consume(ctx context.Context, p Params, stream <-chan model.ModelEvent, requestID string) (model.Message, model.Usage, bool, error) {
	msg := model.Message{Role: "assistant"}
	var usage model.Usage
	usageReported := false
	var text, reason []byte
	var completeText string
	tools := map[string]*model.ToolCall{}
	order := []string{}
	anonymousTools := map[string][]string{}
	completed := false
	src := "model/" + p.Model.ID()
	var idleTimer *time.Timer
	var idle <-chan time.Time
	if p.StreamIdleTimeout > 0 {
		idleTimer = time.NewTimer(p.StreamIdleTimeout)
		idle = idleTimer.C
		defer idleTimer.Stop()
	}
	for {
		select {
		case <-ctx.Done():
			return msg, usage, usageReported, ctx.Err()
		case <-idle:
			err := ferr.Provider("stream_idle", fmt.Sprintf("model stream was inactive for %s", p.StreamIdleTimeout))
			err.Source = p.Model.ID()
			err.Retryable = true
			return msg, usage, usageReported, err
		case ev, ok := <-stream:
			if !ok {
				if !completed {
					return msg, usage, usageReported, ferr.Provider("stream", "model stream ended without a completion event")
				}
				msg.Content = string(text)
				msg.Reasoning = string(reason)
				if completeText != "" {
					msg.Content = completeText
				}
				for _, id := range order {
					msg.ToolCalls = append(msg.ToolCalls, *tools[id])
				}
				toolNames := make([]string, 0, len(msg.ToolCalls))
				for _, call := range msg.ToolCalls {
					if call.Name != "" {
						toolNames = append(toolNames, call.Name)
					}
				}
				data := map[string]any{
					"request_id": requestID, "text": msg.Content, "reasoning": msg.Reasoning,
					"tool_calls": len(msg.ToolCalls), "tools": toolNames, "agent": p.Agent.Name, "node": p.NodeID,
				}
				p.Events.Publish(event.NewChild(event.ModelCompleted, src, p.RunID, p.ParentRunID, p.Session.ID, data))
				if p.ConversationSessionID != "" && p.ConversationSessionID != p.Session.ID {
					p.Events.Publish(event.NewChild(event.AgentTurnCompleted, src, p.RunID, p.ParentRunID, p.ConversationSessionID, data))
				}
				return msg, usage, usageReported, nil
			}
			if idleTimer != nil {
				if !idleTimer.Stop() {
					select {
					case <-idleTimer.C:
					default:
					}
				}
				idleTimer.Reset(p.StreamIdleTimeout)
			}
			if (ev.Type == model.TextDelta || ev.Type == model.ReasoningDelta) && ev.Text != "" && p.firstDelta != nil && p.firstDelta.IsZero() {
				*p.firstDelta = time.Now()
			}
			switch ev.Type {
			case model.TextDelta:
				text = append(text, ev.Text...)
				p.Events.Publish(event.NewChild(event.ModelTextDelta, src, p.RunID, p.ParentRunID, p.Session.ID, map[string]any{"request_id": requestID, "text": ev.Text}))
			case model.ReasoningDelta:
				reason = append(reason, ev.Text...)
				p.Events.Publish(event.NewChild(event.ModelReasonDelta, src, p.RunID, p.ParentRunID, p.Session.ID, map[string]any{"request_id": requestID, "text": ev.Text}))
			case model.ToolCallStart, model.ToolCallDelta, model.ToolCallEnd:
				if ev.ToolCall == nil {
					continue
				}
				id := ev.ToolCall.ID
				if id == "" {
					name := ev.ToolCall.Name
					active := anonymousTools[name]
					if ev.Type == model.ToolCallStart || len(active) == 0 {
						id = fmt.Sprintf("anonymous:%s:%d", name, len(order)+1)
						anonymousTools[name] = append(active, id)
					} else {
						id = active[len(active)-1]
					}
				}
				if _, ok := tools[id]; !ok {
					cp := *ev.ToolCall
					if cp.ID == "" {
						cp.ID = id
					}
					tools[id] = &cp
					order = append(order, id)
				} else {
					if ev.ToolCall.Name != "" {
						tools[id].Name = ev.ToolCall.Name
					}
					if len(ev.ToolCall.Arguments) > 0 {
						tools[id].Arguments = ev.ToolCall.Arguments
					}
				}
				if ev.Type == model.ToolCallEnd || ev.Type == model.ToolCallStart {
					phase := "start"
					if ev.Type == model.ToolCallEnd {
						phase = "end"
					}
					p.Events.Publish(agentEvent(p, event.ModelToolCall, src, map[string]any{
						"request_id": requestID, "call_id": id, "tool": ev.ToolCall.Name, "node": p.NodeID, "phase": phase,
					}))
				}
				if ev.Type == model.ToolCallEnd && ev.ToolCall.ID == "" {
					active := anonymousTools[ev.ToolCall.Name]
					if len(active) <= 1 {
						delete(anonymousTools, ev.ToolCall.Name)
					} else {
						anonymousTools[ev.ToolCall.Name] = active[:len(active)-1]
					}
				}
			case model.UsageEvent:
				if ev.Usage != nil {
					usage = *ev.Usage
					usageReported = true
				}
			case model.ErrorEvent:
				if ev.Error != nil {
					return msg, usage, usageReported, ev.Error
				}
			case model.CompletedEvent:
				completed = true
				completeText = ev.Text
			}
		}
	}
}

func completeRequest(p Params, base map[string]any, started time.Time, retries int, usage model.Usage, usageReported bool, err error) {
	data := make(map[string]any, len(base)+5)
	for key, value := range base {
		data[key] = value
	}
	data["status"] = "ok"
	if err != nil {
		data["status"] = "error"
		data["error"] = err.Error()
	}
	data["retry_count"] = retries
	data["duration_ms"] = time.Since(started).Milliseconds()
	data["usage_reported"] = usageReported
	if usageReported {
		data["provider_usage"] = usage
		data["input_observed"] = usage.InputSource != model.TokenUnknown || usage.InputTokens > 0
		data["output_observed"] = usage.OutputSource != model.TokenUnknown || usage.OutputTokens > 0
	}
	p.Events.Publish(agentEvent(p, event.ModelReqCompleted, "model/"+p.Model.ID(), data))
}

func agentEvent(p Params, eventType, source string, data any) event.Event {
	ev := event.NewChild(eventType, source, p.RunID, p.ParentRunID, p.Session.ID, data)
	return event.ToConversation(ev, p.ConversationSessionID)
}

const compactionNote = "[earlier messages omitted to fit context]"

func compact(req model.Request, maxTokens, reserve int) ([]model.Message, error) {
	return compactEstimated(req, maxTokens, reserve, false)
}

func compactEstimated(req model.Request, maxTokens, reserve int, force bool) ([]model.Message, error) {
	if maxTokens <= 0 {
		return req.Messages, nil
	}
	budget := maxTokens - reserve
	if !force && model.EstimateTokens(req.Messages)+model.EstimateToolTokens(req.Tools) <= budget {
		return req.Messages, nil
	}
	prefix, units, leadingTools := messageUnits(req.Messages)
	base := compactionCandidate(prefix, units, len(units)-1, leadingTools, true)
	if model.EstimateTokens(base)+model.EstimateToolTokens(req.Tools) > budget {
		base = compactionCandidate(prefix, units, len(units)-1, leadingTools, false)
		if model.EstimateTokens(base)+model.EstimateToolTokens(req.Tools) > budget {
			return nil, contextOverflow(budget)
		}
	}
	best := base
	for start := len(units) - 1; start >= 0; start-- {
		if !leadingTools && start == 0 {
			continue
		}
		candidate := compactionCandidate(prefix, units, start, leadingTools, true)
		if model.EstimateTokens(candidate)+model.EstimateToolTokens(req.Tools) > budget {
			candidate = compactionCandidate(prefix, units, start, leadingTools, false)
			if model.EstimateTokens(candidate)+model.EstimateToolTokens(req.Tools) > budget {
				break
			}
		}
		best = candidate
	}
	return best, nil
}

func messageUnits(messages []model.Message) ([]model.Message, [][]model.Message, bool) {
	var prefix []model.Message
	rest := messages
	if len(rest) > 0 && rest[0].Role == "system" {
		prefix = rest[:1]
		rest = rest[1:]
	}
	leadingTools := false
	for len(rest) > 0 && rest[0].Role == "tool" {
		leadingTools = true
		rest = rest[1:]
	}
	units := make([][]model.Message, 0, len(rest))
	for len(rest) > 0 {
		end := 1
		for end < len(rest) && rest[end].Role == "tool" {
			end++
		}
		units = append(units, rest[:end])
		rest = rest[end:]
	}
	return prefix, units, leadingTools
}

func compactionCandidate(prefix []model.Message, units [][]model.Message, start int, leadingTools, keepIntent bool) []model.Message {
	if start < 0 {
		start = 0
	}
	retained := units[start:]
	omitted := leadingTools || start > 0
	var intent *model.Message
	if keepIntent && omitted && !containsUserMessage(retained) {
		intent = latestUserMessage(units[:start])
	}
	return compactedMessages(prefix, retained, omitted, intent)
}

func containsUserMessage(units [][]model.Message) bool {
	for _, unit := range units {
		for _, message := range unit {
			if message.Role == "user" {
				return true
			}
		}
	}
	return false
}

func latestUserMessage(units [][]model.Message) *model.Message {
	for i := len(units) - 1; i >= 0; i-- {
		for j := len(units[i]) - 1; j >= 0; j-- {
			if units[i][j].Role == "user" {
				message := units[i][j]
				return &message
			}
		}
	}
	return nil
}

func compactedMessages(prefix []model.Message, units [][]model.Message, omitted bool, intent *model.Message) []model.Message {
	size := len(prefix)
	for _, unit := range units {
		size += len(unit)
	}
	if omitted {
		size++
	}
	if intent != nil {
		size++
	}
	out := make([]model.Message, 0, size)
	out = append(out, prefix...)
	if omitted {
		out = append(out, model.Message{Role: "system", Content: compactionNote})
	}
	if intent != nil {
		out = append(out, *intent)
	}
	for _, unit := range units {
		out = append(out, unit...)
	}
	return out
}

func contextOverflow(budget int) error {
	return ferr.New(ferr.KindContext, "context_overflow", fmt.Sprintf("mandatory context and latest message unit exceed input token budget (%d)", budget))
}
