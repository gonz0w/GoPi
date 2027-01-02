package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"forge/internal/agent"
	"forge/internal/authz"
	"forge/internal/codeintel"
	"forge/internal/event"
	"forge/internal/graph"
	"forge/internal/id"
	"forge/internal/knowledge"
	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/session"
	"forge/internal/specloop"
)

const repositoryContextMetadataVersion = 1
const repositoryContextPrefixVersion = 3
const maxTokenCountCacheEntries = 256

type frozenRepositoryContext struct {
	Sources          *event.RepositorySources `json:"sources,omitempty"`
	Version          int                      `json:"version"`
	Text             string                   `json:"text"`
	IndexGeneration  string                   `json:"index_generation,omitempty"`
	Hash             string                   `json:"hash"`
	SelectedPaths    []string                 `json:"selected_paths,omitempty"`
	EstimatedTokens  int                      `json:"estimated_tokens"`
	ExactTokens      *int                     `json:"exact_tokens,omitempty"`
	ModelProfile     string                   `json:"model_profile,omitempty"`
	PrefixVersion    int                      `json:"prefix_version"`
	TokenCountMode   string                   `json:"token_count_mode"`
	CountCalls       int                      `json:"count_calls,omitempty"`
	CountCacheHits   int                      `json:"count_cache_hits,omitempty"`
	ConfiguredBudget int                      `json:"configured_budget"`
	Empty            bool                     `json:"empty"`
	Trimmed          bool                     `json:"trimmed"`
}

func (rt *Runtime) freezeRepositoryContext(ctx context.Context, child *session.Session, ag agent.Agent, mdl model.Model, prompt string) {
	budget := rt.repositoryContextBudget()
	text := ""
	empty, trimmed := true, false
	generation := ""
	if child.Metadata == nil {
		child.Metadata = map[string]string{}
	}
	if rt.Intel != nil && ag.Name != "interviewer" {
		generation = rt.Intel.Generation(ctx)
	}
	sources := &event.RepositorySources{}
	var snippets []codeintel.Card
	if roleText, cards, handled := rt.roleContext(ctx, ag, budget, &trimmed); handled {
		text, snippets = roleText, cards
		empty = text == ""
	} else if store, err := rt.knowledgeStore(ctx); err == nil {
		needed, refreshErr := store.NeedsRebuild(ctx)
		if refreshErr == nil && needed {
			refreshErr = rt.RebuildKnowledge(ctx)
		}
		if refreshErr == nil {
			packed, err := store.Pack(ctx, knowledge.PackRequest{
				Query:  prompt,
				Seeds:  rt.packSeeds(ctx),
				Budget: budget,
				Hops:   2,
			})
			if err == nil {
				sources.Graph = true
				sources.Seeds = len(packed.Seeds)
				for _, seed := range packed.Seeds {
					kind, _, ok := strings.Cut(seed, ":")
					if !ok {
						continue
					}
					switch kind {
					case "symbol":
						sources.SymbolSeeds++
					case "file", "package":
					default:
						if knowledge.AllowedType(kind) {
							sources.LifecycleSeeds++
						}
					}
				}
				sources.Relationships = len(packed.TripleIDs)
				text = packed.Text
				empty = packed.Empty
				trimmed = packed.Trimmed
			}
		}
	}
	snapshot := codeintel.NewRepositorySnapshot(text, generation)
	metadata := frozenRepositoryContext{
		Version: repositoryContextMetadataVersion, Text: snapshot.Text,
		IndexGeneration: snapshot.IndexGeneration, Hash: snapshot.Hash,
		SelectedPaths: snapshot.SelectedPaths, EstimatedTokens: snapshot.EstimatedTokens,
		ModelProfile: ag.Model, PrefixVersion: repositoryContextPrefixVersion,
		TokenCountMode: "estimated", ConfiguredBudget: budget,
		Empty: empty, Trimmed: trimmed,
	}
	if counter, ok := mdl.(model.TokenCounter); ok && snapshot.Text != "" {
		fitted, exact, calls, hits, err := rt.fitRepositorySnapshot(ctx, counter, mdl, child.ID, ag, prompt, snapshot, budget)
		if fitted.Text != snapshot.Text {
			metadata.Trimmed = true
		}
		metadata.Text = fitted.Text
		metadata.IndexGeneration = fitted.IndexGeneration
		metadata.Hash = fitted.Hash
		metadata.SelectedPaths = fitted.SelectedPaths
		metadata.EstimatedTokens = fitted.EstimatedTokens
		metadata.CountCalls = calls
		metadata.CountCacheHits = hits
		if err == nil {
			metadata.ExactTokens = &exact
			metadata.TokenCountMode = "exact"
		}
	}
	if len(snippets) > 0 {
		metadata.SelectedPaths = nil
		seen := map[string]bool{}
		for _, card := range snippets {
			if !strings.Contains(metadata.Text, card.Text()) {
				continue
			}
			sources.Symbols++
			if !seen[card.Symbol.File] {
				metadata.SelectedPaths = append(metadata.SelectedPaths, card.Symbol.File)
				seen[card.Symbol.File] = true
			}
			if ag.Name == "executor" {
				specloop.RecordSpan(ctx, card.SpanID, spanRef(card.Symbol))
				specloop.RecordSnippet(ctx, card.Symbol.File, card.Symbol.Name)
			}
		}
		metadata.Empty = metadata.Text == ""
	}
	sources.Trimmed = metadata.Trimmed
	if !sources.Graph && ag.Name != "interviewer" && metadata.Text != "" {
		sources.Lifecycle = max(0, strings.Count(metadata.Text, "\n")+1-sources.Symbols)
	}
	metadata.Sources = sources
	child.Metadata[repositoryContextKey] = metadata.Text
	if raw, err := json.Marshal(metadata); err == nil {
		child.Metadata[repositoryContextMetadataKey] = string(raw)
	}
}

func (rt *Runtime) packSeeds(ctx context.Context) []string {
	if rt.Planning == nil {
		return nil
	}
	actor := planning.Actor{}
	if principal, ok := authz.PrincipalFrom(ctx); ok {
		actor = planning.Actor{
			RunID: principal.RunID, SessionID: principal.SessionID,
			AgentID: principal.AgentID, Human: principal.Human,
		}
	}
	if actor.RunID == "" {
		if info, ok := graph.ExecutionFromContext(ctx); ok {
			actor.RunID = info.RunID
			actor.SessionID = info.SessionID
			actor.AgentID = info.AgentID
			actor.Human = false
		}
	}
	action, err := rt.Planning.NextAction(ctx, actor)
	if err != nil {
		return nil
	}
	return rt.appendSnapshotSeeds(ctx, action, seedsFromNextAction(action))
}

func seedsFromNextAction(action planning.NextAction) []string {
	add := func(dst []string, typ, id string) []string {
		if id == "" {
			return dst
		}
		return append(dst, knowledge.NodeID(typ, id))
	}
	var seeds []string
	switch action.Kind {
	case planning.ActionClaimTask, planning.ActionSettleAttempt:
		seeds = add(seeds, "task", action.TaskID)
		seeds = add(seeds, "attempt", action.AttemptID)
	case planning.ActionVerifyTask:
		seeds = add(seeds, "task", action.TaskID)
	case planning.ActionPlanNextPhase:
		seeds = add(seeds, "phase", action.PhaseID)
		seeds = add(seeds, "milestone", action.MilestoneID)
	case planning.ActionRecordProjectResearch:
		seeds = add(seeds, "project", action.ProjectID)
	case planning.ActionRecordMilestoneResearch, planning.ActionSaveRoadmap, planning.ActionValidateMilestone:
		seeds = add(seeds, "milestone", action.MilestoneID)
	}
	return seeds
}

func (rt *Runtime) appendSnapshotSeeds(ctx context.Context, action planning.NextAction, seeds []string) []string {
	switch action.Kind {
	case planning.ActionRecordProjectResearch, planning.ActionRecordMilestoneResearch, planning.ActionVerifyTask:
	default:
		return seeds
	}
	snap, err := rt.Planning.GraphSnapshot(ctx)
	if err != nil {
		return seeds
	}
	add := func(typ, id string) {
		if id == "" {
			return
		}
		seeds = append(seeds, knowledge.NodeID(typ, id))
	}
	switch action.Kind {
	case planning.ActionRecordProjectResearch, planning.ActionRecordMilestoneResearch:
		brief, err := rt.Planning.CurrentBrief(ctx)
		if err == nil && brief != nil && brief.ID != "" {
			add("brief", brief.ID)
			break
		}
		for _, b := range snap.Briefs {
			add("brief", b.ID)
		}
	case planning.ActionVerifyTask:
		for _, e := range snap.Evidence {
			if e.TaskID == action.TaskID {
				add("evidence", e.ID)
			}
		}
	}
	return seeds
}

func (rt *Runtime) fitRepositorySnapshot(ctx context.Context, counter model.TokenCounter, mdl model.Model, sessionID string, ag agent.Agent, prompt string, snapshot codeintel.RepositorySnapshot, contextBudget int) (codeintel.RepositorySnapshot, int, int, int, error) {
	var tools []model.ToolSpec
	if rt.Tools != nil {
		tools = rt.Tools.Specs(ag.Tools)
	}
	requestID := id.NewLong()
	request := func(repositoryContext string) model.Request {
		return model.Request{
			Messages: agent.BuildActiveMessages(ag.SystemPrompt, repositoryContext, []model.Message{{Role: "user", Content: prompt}}),
			Tools:    tools, Temperature: ag.Temperature, MaxTokens: ag.MaxTokens,
			SessionID: sessionID, RequestID: requestID,
		}
	}
	calls, hits := 0, 0
	count := func(req model.Request) (int, error) {
		value, hit, err := rt.cachedTokenCount(ctx, counter, mdl, req)
		if hit {
			hits++
		} else {
			calls++
		}
		return value, err
	}
	baseline, err := count(request(""))
	if err != nil {
		return snapshot, 0, calls, hits, err
	}
	globalBudget := rt.Cfg.Runtime.Context.MaxTokens - rt.Cfg.Runtime.Context.ReserveTokens
	fits := func(text string) (bool, int, error) {
		total, err := count(request(text))
		if err != nil {
			return false, 0, err
		}
		delta := total - baseline
		if delta < 0 {
			delta = 0
		}
		return delta <= contextBudget && (globalBudget <= 0 || total <= globalBudget), delta, nil
	}
	if ok, exact, err := fits(snapshot.Text); err != nil || ok {
		return snapshot, exact, calls, hits, err
	}
	lines := strings.Split(snapshot.Text, "\n")
	low, high := 0, len(lines)
	bestText, bestExact := "", 0
	for low <= high {
		mid := (low + high) / 2
		candidate := strings.TrimSpace(strings.Join(lines[:mid], "\n"))
		ok, exact, err := fits(candidate)
		if err != nil {
			return snapshot, 0, calls, hits, err
		}
		if ok {
			bestText, bestExact = candidate, exact
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	if bestText == "" {
		if seeds := seedPrefix(snapshot.Text); seeds != "" {
			bestText = seeds
		}
	}
	return codeintel.NewRepositorySnapshot(bestText, snapshot.IndexGeneration), bestExact, calls, hits, nil
}

func seedPrefix(text string) string {
	if !strings.HasPrefix(text, "Seeds:") {
		return ""
	}
	lines := strings.Split(text, "\n")
	end := 1
	for end < len(lines) {
		switch lines[end] {
		case "Relationships:", "Paths:", "Citations:":
			return strings.TrimSpace(strings.Join(lines[:end], "\n"))
		}
		end++
	}
	return strings.TrimSpace(text)
}

func (rt *Runtime) cachedTokenCount(ctx context.Context, counter model.TokenCounter, mdl model.Model, request model.Request) (int, bool, error) {
	fingerprintRequest := request
	fingerprintRequest.SessionID = ""
	fingerprintRequest.RequestID = ""
	raw, err := json.Marshal(fingerprintRequest)
	if err != nil {
		return 0, false, err
	}
	identity := fmt.Sprintf("%T", mdl)
	value := reflect.ValueOf(mdl)
	if value.IsValid() && value.Kind() == reflect.Pointer {
		identity += fmt.Sprintf(":%x", value.Pointer())
	}
	sum := sha256.Sum256(append([]byte(identity+"\x00"), raw...))
	key := hex.EncodeToString(sum[:])
	rt.tokenCountMu.Lock()
	count, ok := rt.tokenCounts[key]
	rt.tokenCountMu.Unlock()
	if ok {
		return count, true, nil
	}
	count, err = counter.CountTokens(ctx, request)
	if err != nil {
		return 0, false, err
	}
	rt.tokenCountMu.Lock()
	if rt.tokenCounts == nil {
		rt.tokenCounts = map[string]int{}
	}
	if len(rt.tokenCounts) >= maxTokenCountCacheEntries {
		for existing := range rt.tokenCounts {
			delete(rt.tokenCounts, existing)
			break
		}
	}
	rt.tokenCounts[key] = count
	rt.tokenCountMu.Unlock()
	return count, false, nil
}

func repositoryContextMetadata(sess *session.Session) (frozenRepositoryContext, bool) {
	if sess == nil {
		return frozenRepositoryContext{}, false
	}
	var metadata frozenRepositoryContext
	if raw := sess.Metadata[repositoryContextMetadataKey]; raw != "" && json.Unmarshal([]byte(raw), &metadata) == nil && metadata.Version == repositoryContextMetadataVersion {
		identity := codeintel.NewRepositorySnapshot(metadata.Text, metadata.IndexGeneration)
		if identity.Hash == metadata.Hash {
			return metadata, true
		}
	}
	text := sess.Metadata[repositoryContextKey]
	if text == "" {
		return frozenRepositoryContext{}, false
	}
	snapshot := codeintel.NewRepositorySnapshot(text, "")
	return frozenRepositoryContext{
		Version: repositoryContextMetadataVersion, Text: text, Hash: snapshot.Hash,
		SelectedPaths: snapshot.SelectedPaths, EstimatedTokens: snapshot.EstimatedTokens,
		PrefixVersion: 1, TokenCountMode: "estimated",
	}, true
}
