package runtime

import (
	"context"
	"fmt"

	"forge/internal/codeintel"
	"forge/internal/knowledge"
	"forge/internal/planning"
	"forge/internal/project"
)

func (rt *Runtime) knowledgeStore(ctx context.Context) (*knowledge.Store, error) {
	rt.knowledgeMu.Lock()
	defer rt.knowledgeMu.Unlock()
	if rt.Knowledge != nil {
		return rt.Knowledge, nil
	}
	workspace := rt.Cfg.Runtime.Workspace
	if err := project.RequireWrite(workspace); err != nil {
		return nil, err
	}
	store, err := knowledge.Open(knowledge.DefaultPath(workspace))
	if err != nil {
		return nil, err
	}
	rt.Knowledge = store
	return store, nil
}

func (rt *Runtime) RebuildKnowledge(ctx context.Context) error {
	store, err := rt.knowledgeStore(ctx)
	if err != nil {
		return err
	}
	if _, err := rt.planningService(ctx); err != nil {
		return err
	}
	var code knowledge.CodeSource = emptyCodeSource{}
	if rt.Intel != nil {
		code = runtimeCodeAdapter{catalog: rt.Intel}
	}
	return store.Rebuild(ctx, code, runtimeLifeAdapter{svc: rt.Planning})
}

func (rt *Runtime) MaintainKnowledgeCode(ctx context.Context, dirty []string) error {
	store, err := rt.knowledgeStore(ctx)
	if err != nil {
		return err
	}
	var files []knowledge.IndexedFile
	var symbols []knowledge.CodeSymbol
	if rt.Intel != nil {
		adapter := runtimeCodeAdapter{catalog: rt.Intel}
		files, err = adapter.graphFiles(ctx, dirty...)
		if err != nil {
			return err
		}
		allSymbols, err := adapter.Symbols(ctx)
		if err != nil {
			return err
		}
		dirtySet := make(map[string]struct{}, len(dirty))
		for _, path := range dirty {
			dirtySet[path] = struct{}{}
		}
		for _, sy := range allSymbols {
			if _, ok := dirtySet[sy.File]; ok {
				symbols = append(symbols, sy)
			}
		}
	}
	if err := store.MaintainCode(ctx, files, symbols, dirty); err != nil {
		return err
	}
	if rt.Planning == nil {
		return nil
	}
	snap, err := runtimeLifeAdapter{svc: rt.Planning}.Snapshot(ctx)
	if err != nil {
		return err
	}
	return store.RelinkURIFiles(ctx, snap, files)
}

func (rt *Runtime) MaintainKnowledgeLife(ctx context.Context) error {
	store, err := rt.knowledgeStore(ctx)
	if err != nil {
		return err
	}
	snap, err := runtimeLifeAdapter{svc: rt.Planning}.Snapshot(ctx)
	if err != nil {
		return err
	}
	var files []knowledge.IndexedFile
	if rt.Intel != nil {
		metadata, filesErr := rt.Intel.Files(ctx)
		if filesErr != nil {
			return filesErr
		}
		for _, f := range metadata {
			files = append(files, knowledge.IndexedFile{Path: f.Path, Language: f.Language, Hash: f.Hash})
		}
	}
	return store.MaintainLife(ctx, snap, files)
}

type emptyCodeSource struct{}

func (emptyCodeSource) Generation(context.Context) string { return "" }

func (emptyCodeSource) Files(context.Context) ([]knowledge.IndexedFile, error) { return nil, nil }

func (emptyCodeSource) Symbols(context.Context) ([]knowledge.CodeSymbol, error) { return nil, nil }

type runtimeCodeAdapter struct {
	catalog *codeintel.Catalog
}

func (a runtimeCodeAdapter) Generation(ctx context.Context) string {
	if a.catalog == nil {
		return ""
	}
	return a.catalog.Generation(ctx)
}

func (a runtimeCodeAdapter) Files(ctx context.Context) ([]knowledge.IndexedFile, error) {
	if a.catalog == nil {
		return nil, nil
	}
	return a.graphFiles(ctx)
}

func (a runtimeCodeAdapter) graphFiles(ctx context.Context, paths ...string) ([]knowledge.IndexedFile, error) {
	files, err := a.catalog.GraphFiles(ctx, paths...)
	if err != nil {
		return nil, err
	}
	out := make([]knowledge.IndexedFile, 0, len(files))
	for _, f := range files {
		file := knowledge.IndexedFile{Path: f.Path, Language: f.Language, Hash: f.Hash}
		for _, fact := range f.Facts {
			file.Facts = append(file.Facts, knowledge.CodeFact(fact))
		}
		out = append(out, file)
	}
	return out, nil
}

func (a runtimeCodeAdapter) Symbols(ctx context.Context) ([]knowledge.CodeSymbol, error) {
	if a.catalog == nil {
		return nil, nil
	}
	symbols, err := a.catalog.Symbols(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]knowledge.CodeSymbol, 0, len(symbols))
	for _, s := range symbols {
		out = append(out, knowledge.CodeSymbol{Name: s.Name, Kind: s.Kind, File: s.File, Line: s.Line})
	}
	return out, nil
}

type runtimeLifeAdapter struct {
	svc *planning.Service
}

func (a runtimeLifeAdapter) Snapshot(ctx context.Context) (knowledge.LifeSnapshot, error) {
	if a.svc == nil {
		return knowledge.LifeSnapshot{}, fmt.Errorf("knowledge: planning service is required")
	}
	snap, err := a.svc.GraphSnapshot(ctx)
	if err != nil {
		return knowledge.LifeSnapshot{}, err
	}
	out := knowledge.LifeSnapshot{ProjectID: snap.Project.ID}
	for _, b := range snap.Briefs {
		out.Briefs = append(out.Briefs, knowledge.LifeBrief{ID: b.ID, Label: b.Title})
	}
	for _, r := range snap.Reports {
		out.Reports = append(out.Reports, knowledge.LifeReport{ID: r.ID, Label: r.Title})
	}
	for _, m := range snap.Milestones {
		out.Milestones = append(out.Milestones, knowledge.LifeMilestone{ID: m.ID, Title: m.Title})
	}
	for _, p := range snap.Phases {
		out.Phases = append(out.Phases, knowledge.LifePhase{ID: p.ID, MilestoneID: p.MilestoneID, Title: p.Title})
	}
	for _, t := range snap.Tasks {
		out.Tasks = append(out.Tasks, knowledge.LifeTask{
			ID: t.ID, PhaseID: t.PhaseID, Title: t.Title, Status: t.Status, DependsOn: t.DependsOn,
		})
	}
	for _, c := range snap.Criteria {
		out.Criteria = append(out.Criteria, knowledge.LifeCriterion{ID: c.ID, TaskID: c.TaskID, Text: c.Label})
	}
	for _, c := range snap.Claims {
		out.Claims = append(out.Claims, knowledge.LifeClaim{ID: c.ID, TaskID: c.TaskID, AttemptID: c.AttemptID, Settled: c.Settled})
	}
	for _, att := range snap.Attempts {
		out.Attempts = append(out.Attempts, knowledge.LifeAttempt{ID: att.ID, ClaimID: att.ClaimID, TaskID: att.TaskID})
	}
	for _, e := range snap.Evidence {
		out.Evidence = append(out.Evidence, knowledge.LifeEvidence{
			ID: e.ID, TaskID: e.TaskID, AttemptID: e.AttemptID, CriterionID: e.CriterionID, Kind: e.Kind, URI: e.URI,
		})
	}
	for _, v := range snap.Verifications {
		out.Verifications = append(out.Verifications, knowledge.LifeVerification{ID: v.ID, TaskID: v.TaskID})
	}
	for i, j := range snap.Journal {
		out.Journal = append(out.Journal, knowledge.LifeJournal{
			ID:         fmt.Sprintf("%d:%s:%s:%s", i, j.EntityType, j.EntityID, j.ToStatus),
			EntityType: j.EntityType,
			EntityID:   j.EntityID,
			ToStatus:   j.ToStatus,
		})
	}
	return out, nil
}
