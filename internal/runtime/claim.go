package runtime

import (
	"context"
	"fmt"
	"strings"

	"forge/internal/agent"
	"forge/internal/codeintel"
	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/session"
	"forge/internal/specloop"
)

// Child sessions remain separate. Only the repair inherits the fitted prefix.
func (rt *Runtime) prepareFill(ctx context.Context, child *session.Session, ag agent.Agent, mdl model.Model, prompt string, fill *specloop.Fill) error {
	child.Add(model.Message{Role: "user", Content: prompt})
	if fill == nil || fill.Failure.Line == 0 {
		rt.freezeRepositoryContext(ctx, child, ag, mdl, prompt)
		if fill != nil {
			fill.Prefix = child.Metadata[repositoryContextKey]
			fill.Metadata = child.Metadata[repositoryContextMetadataKey]
		}
		return nil
	}
	child.Metadata[repositoryContextKey] = fill.Prefix
	child.Metadata[repositoryContextMetadataKey] = fill.Metadata
	for _, m := range fill.Recent {
		child.Add(m)
	}
	delta, err := rt.repairContext(ctx, ag, fill)
	if err != nil {
		return err
	}
	child.Add(model.Message{Role: "user", Content: delta})
	return nil
}

func (rt *Runtime) repairContext(ctx context.Context, ag agent.Agent, fill *specloop.Fill) (string, error) {
	loc := fill.Failure
	locator := rt.executorLocator(ctx, ag, true)
	p := rolePack{budget: rt.repositoryContextBudget()}
	if !p.add(fmt.Sprintf("Repair the failed check at %s:%d in one batch. Earlier tool pairs omitted: %d. Current declarations below supersede frozen versions.", loc.Path, loc.Line, fill.Omitted)) {
		return "", fmt.Errorf("repair budget exhausted")
	}
	seeds, err := locator.Materialize(ctx, []codeintel.Symbol{{File: loc.Path, Line: loc.Line}}, p.remaining())
	if err != nil || len(seeds) != 1 {
		return "", fmt.Errorf("failure declaration unavailable")
	}
	seed := seeds[0].Symbol
	refs := []codeintel.Symbol{seed}
	for _, ref := range specloop.SelectedSpans(ctx) {
		refs = append(refs, codeintel.Symbol{File: ref.Path, Name: ref.Name, Line: ref.Line})
	}
	if store, err := rt.knowledgeStore(ctx); err == nil {
		names, err := store.Callees(ctx, seed.File, seed.Name, seed.Line)
		if err != nil {
			return "", err
		}
		for _, name := range names {
			refs = append(refs, codeintel.Symbol{File: seed.File, Name: name})
		}
	}
	for _, ev := range specloop.SnippetRefs(ctx) {
		if !locator.Allow(ev.URI) {
			return "", fmt.Errorf("claim read policy changed")
		}
		refs = append(refs, codeintel.Symbol{File: ev.URI, Name: ev.Content})
	}
	cards, err := locator.Materialize(ctx, refs, p.budget*2)
	if err != nil || len(cards) == 0 || cards[0].Text() != seeds[0].Text() {
		return "", fmt.Errorf("unstable failure declaration")
	}
	for _, card := range cards {
		if strings.Contains(fill.Prefix, card.Text()) {
			continue
		}
		if !p.add(card.Text()) {
			return "", fmt.Errorf("repair declarations exceed budget")
		}
		p.cards = append(p.cards, card)
	}
	for _, card := range p.cards {
		specloop.RecordSpan(ctx, card.SpanID, spanRef(card))
		specloop.RecordSnippet(ctx, card.Symbol.File, card.Symbol.Name)
	}
	return p.text.String(), nil
}

// The executor emits one assistant batch. Keep a bounded suffix of complete pairs.
func recentPairs(messages []model.Message, budget int) ([]model.Message, int) {
	if len(messages) < 3 || messages[1].Role != "assistant" {
		return nil, 0
	}
	calls := messages[1].ToolCalls
	n := len(calls)
	if n+2 != len(messages) {
		return nil, n
	}
	start := n
	for start > 0 && n-start < 4 {
		call, result := calls[start-1], messages[start+1]
		if result.Role != "tool" || result.ToolCallID != call.ID || result.Name != call.Name || call.ID == "" {
			break
		}
		args := string(call.Arguments)
		if event.SanitizeText(args) != args || event.SanitizeText(result.Content) != result.Content {
			break
		}
		cost := len(call.ID)/2 + model.EstimateTokens([]model.Message{{ToolCalls: []model.ToolCall{call}}, result}) + 8
		if cost > budget {
			break
		}
		budget -= cost
		start--
	}
	if start == n {
		return nil, n
	}
	out := []model.Message{{Role: "assistant", ToolCalls: append([]model.ToolCall(nil), calls[start:]...)}}
	return append(out, messages[start+2:]...), start
}
