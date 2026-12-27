package knowledge

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"forge/internal/codeintel"
	"forge/internal/planning"
	"forge/internal/project"
	_ "modernc.org/sqlite"
)

type codeAdapter struct {
	catalog *codeintel.Catalog
}

func (a codeAdapter) Generation(ctx context.Context) string {
	if a.catalog == nil {
		return ""
	}
	return a.catalog.Generation(ctx)
}

func (a codeAdapter) Files(ctx context.Context) ([]IndexedFile, error) {
	if a.catalog == nil {
		return nil, nil
	}
	files, err := a.catalog.Files(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]IndexedFile, 0, len(files))
	for _, f := range files {
		out = append(out, IndexedFile{Path: f.Path, Language: f.Language, Hash: f.Hash})
	}
	return out, nil
}

func (a codeAdapter) Symbols(ctx context.Context) ([]CodeSymbol, error) {
	if a.catalog == nil {
		return nil, nil
	}
	symbols, err := a.catalog.Symbols(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CodeSymbol, 0, len(symbols))
	for _, s := range symbols {
		out = append(out, CodeSymbol{Name: s.Name, Kind: s.Kind, File: s.File, Line: s.Line})
	}
	return out, nil
}

type lifeAdapter struct {
	svc *planning.Service
}

func (a lifeAdapter) Snapshot(ctx context.Context) (LifeSnapshot, error) {
	snap, err := a.svc.GraphSnapshot(ctx)
	if err != nil {
		return LifeSnapshot{}, err
	}
	out := LifeSnapshot{ProjectID: snap.Project.ID}
	for _, b := range snap.Briefs {
		out.Briefs = append(out.Briefs, LifeBrief{ID: b.ID, Label: b.Title})
	}
	for _, r := range snap.Reports {
		out.Reports = append(out.Reports, LifeReport{ID: r.ID, Label: r.Title})
	}
	for _, m := range snap.Milestones {
		out.Milestones = append(out.Milestones, LifeMilestone{ID: m.ID, Title: m.Title})
	}
	for _, p := range snap.Phases {
		out.Phases = append(out.Phases, LifePhase{ID: p.ID, MilestoneID: p.MilestoneID, Title: p.Title})
	}
	for _, t := range snap.Tasks {
		out.Tasks = append(out.Tasks, LifeTask{
			ID: t.ID, PhaseID: t.PhaseID, Title: t.Title, Status: t.Status, DependsOn: t.DependsOn,
		})
	}
	for _, c := range snap.Criteria {
		out.Criteria = append(out.Criteria, LifeCriterion{ID: c.ID, TaskID: c.TaskID, Text: c.Label})
	}
	for _, c := range snap.Claims {
		out.Claims = append(out.Claims, LifeClaim{ID: c.ID, TaskID: c.TaskID, AttemptID: c.AttemptID, Settled: c.Settled})
	}
	for _, att := range snap.Attempts {
		out.Attempts = append(out.Attempts, LifeAttempt{ID: att.ID, ClaimID: att.ClaimID, TaskID: att.TaskID})
	}
	for _, e := range snap.Evidence {
		out.Evidence = append(out.Evidence, LifeEvidence{
			ID: e.ID, TaskID: e.TaskID, AttemptID: e.AttemptID, CriterionID: e.CriterionID, Kind: e.Kind, URI: e.URI,
		})
	}
	for _, v := range snap.Verifications {
		out.Verifications = append(out.Verifications, LifeVerification{ID: v.ID, TaskID: v.TaskID})
	}
	for i, j := range snap.Journal {
		out.Journal = append(out.Journal, LifeJournal{
			ID:         fmt.Sprintf("%d:%s:%s:%s", i, j.EntityType, j.EntityID, j.ToStatus),
			EntityType: j.EntityType,
			EntityID:   j.EntityID,
			ToStatus:   j.ToStatus,
		})
	}
	return out, nil
}

type rebuildEnv struct {
	workspace   string
	workflowDB  string
	knowledgeDB string
	catalog     *codeintel.Catalog
	planning    *planning.Service
	claimID     string
}

func openRebuildEnv(t *testing.T, evidenceURI string) rebuildEnv {
	t.Helper()
	ctx := context.Background()
	workspace := t.TempDir()
	if err := project.Init(workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\nfunc Current() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	catalog := codeintel.Load(workspace)
	if err := catalog.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "codeintel.db")}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalog.Close(); err != nil {
			t.Errorf("close catalog: %v", err)
		}
	})
	if err := catalog.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	workflowDB := filepath.Join(project.Dir(workspace), "workflow.db")
	svc, err := planning.Open(workflowDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("close planning: %v", err)
		}
	})
	claimID := seedSettledClaim(t, svc, evidenceURI)

	return rebuildEnv{
		workspace:   workspace,
		workflowDB:  workflowDB,
		knowledgeDB: filepath.Join(project.Dir(workspace), "knowledge.db"),
		catalog:     catalog,
		planning:    svc,
		claimID:     claimID,
	}
}

func seedSettledClaim(t *testing.T, svc *planning.Service, evidenceURI string) string {
	t.Helper()
	ctx := context.Background()
	human := planning.Actor{Human: true, AgentID: "test", SessionID: "test-session"}
	agent := planning.Actor{RunID: "run-1", SessionID: "session-1", AgentID: "agent-1"}

	if _, err := svc.StartProject(ctx, planning.StartProjectInput{Name: "Example"}); err != nil {
		t.Fatal(err)
	}
	q, err := svc.AddQuestion(ctx, planning.QuestionInput{Prompt: "Who uses this?"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.AnswerQuestion(ctx, planning.AnswerInput{QuestionID: q.ID, Answer: "Operators"}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveBrief(ctx, planning.BriefInput{Body: "Build the authority"}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ApproveBrief(ctx, human); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.RecordResearch(ctx, planning.ResearchInput{
		Scope: "project", Summary: "SQLite is appropriate", Complete: true,
		Sources: []planning.Source{{URI: "https://sqlite.org"}},
	}); err != nil {
		t.Fatal(err)
	}
	batch, err := svc.DraftBacklog(ctx, planning.BacklogDraftInput{Items: []planning.BacklogItem{{Title: "Feature"}}})
	if err != nil {
		t.Fatal(err)
	}
	if batch, err = svc.ApproveBacklog(ctx, planning.BacklogApprovalInput{BatchID: batch.ID, Actor: human}); err != nil {
		t.Fatal(err)
	}
	proposal, err := svc.ProposeMilestone(ctx, planning.MilestoneProposal{
		Title: "Release", DoneWhen: "validated", BacklogItemIDs: []string{batch.Items[0].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.ConfirmMilestone(ctx, proposal.ID, human)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.RecordMilestoneResearch(ctx, planning.ResearchInput{MilestoneID: m.ID, Scope: "start", Summary: "research started"}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.RecordMilestoneResearch(ctx, planning.ResearchInput{MilestoneID: m.ID, Scope: "complete", Summary: "research complete", Complete: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveRoadmap(ctx, planning.RoadmapInput{MilestoneID: m.ID, Phases: []planning.RoadmapPhase{{Title: "A"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ApproveRoadmap(ctx, m.ID, human); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.PlanNextPhase(ctx, planning.PhasePlan{
		MilestoneID: m.ID,
		Tasks:       []planning.PlannedTask{{Title: "implement", AcceptanceCriteria: []string{"works"}}},
	}); err != nil {
		t.Fatal(err)
	}
	claimed, err := svc.ClaimNextTask(ctx, agent)
	if err != nil || claimed == nil {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if _, err = svc.SettleAttempt(ctx, agent, planning.AttemptSettlement{
		AttemptID: claimed.Attempt.ID,
		Summary:   "implemented",
		Evidence:  []planning.Evidence{{Kind: "test", Content: "passed", URI: evidenceURI}},
	}); err != nil {
		t.Fatal(err)
	}
	return claimed.Claim.ID
}

func planningRowCounts(t *testing.T, workflowDB string) (claims, evidence int) {
	t.Helper()
	db, err := sql.Open("sqlite", workflowDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT COUNT(*) FROM claims`).Scan(&claims); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM evidence`).Scan(&evidence); err != nil {
		t.Fatal(err)
	}
	return claims, evidence
}

func removeKnowledgeDB(t *testing.T, path string) {
	t.Helper()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func TestRebuildDoesNotTouchPlanning(t *testing.T) {
	ctx := context.Background()
	env := openRebuildEnv(t, "main.go")
	code := codeAdapter{catalog: env.catalog}
	life := lifeAdapter{svc: env.planning}

	store, err := Open(env.knowledgeDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}
	claimsBefore, evidenceBefore := planningRowCounts(t, env.workflowDB)
	if claimsBefore == 0 || evidenceBefore == 0 {
		t.Fatalf("planning counts claims=%d evidence=%d, want both > 0", claimsBefore, evidenceBefore)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	removeKnowledgeDB(t, env.knowledgeDB)

	store, err = Open(env.knowledgeDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close knowledge: %v", err)
		}
	})
	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}

	claimsAfter, evidenceAfter := planningRowCounts(t, env.workflowDB)
	if claimsAfter != claimsBefore || evidenceAfter != evidenceBefore {
		t.Fatalf("planning counts changed: claims %d→%d evidence %d→%d", claimsBefore, claimsAfter, evidenceBefore, evidenceAfter)
	}

	got, err := store.Path(ctx, NodeID("claim", env.claimID), NodeID("file", "main.go"), 4)
	if err != nil {
		t.Fatal(err)
	}
	hasURI := false
	for _, h := range got.Hops {
		if h.P == "uri_file" {
			hasURI = true
			break
		}
	}
	if !hasURI {
		t.Fatalf("hops=%v want uri_file after delete-and-rebuild", got.Hops)
	}
}

func TestRebuildEmptyURIHasNoFileHop(t *testing.T) {
	ctx := context.Background()
	env := openRebuildEnv(t, "")
	store, err := Open(env.knowledgeDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close knowledge: %v", err)
		}
	})
	if err := store.Rebuild(ctx, codeAdapter{catalog: env.catalog}, lifeAdapter{svc: env.planning}); err != nil {
		t.Fatal(err)
	}

	got, err := store.Path(ctx, NodeID("claim", env.claimID), NodeID("file", "main.go"), 4)
	if err == nil {
		for _, h := range got.Hops {
			if h.P == "uri_file" {
				t.Fatalf("empty URI produced uri_file hop: %+v", got.Hops)
			}
		}
		t.Fatalf("path to file succeeded without uri_file: %+v", got.Hops)
	}
}

func TestMaintainCodeUpdatesOneFile(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	code.files = append(code.files, IndexedFile{Path: "other.go", Language: "go", Hash: "old"})
	code.symbols = append(code.symbols, CodeSymbol{Name: "OldName", Kind: "function", File: "other.go", Line: 1})
	ctx := context.Background()
	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}

	code.files[len(code.files)-1].Hash = "new"
	code.symbols[len(code.symbols)-1].Name = "NewName"
	if err := store.MaintainCode(ctx, code.files, code.symbols, []string{"other.go"}); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("file:%s count=%d, want 1", goldenFile, n)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", "other.go")).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("file:other.go count=%d, want 1", n)
	}
	if hasTriple(t, store, NodeID("file", "other.go"), "contains", NodeID("symbol", "other.go#OldName@1")) {
		t.Fatal("old other.go symbol still present after maintain")
	}
	if !hasTriple(t, store, NodeID("file", "other.go"), "contains", NodeID("symbol", "other.go#NewName@1")) {
		t.Fatal("new other.go symbol missing after maintain")
	}

	if err := store.MaintainCode(ctx, code.files, code.symbols, nil); err != nil {
		t.Fatal(err)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("after empty dirty, file:%s count=%d, want 1", goldenFile, n)
	}

	if err := store.MaintainCode(ctx, code.files, code.symbols, []string{"other.go"}); err != nil {
		t.Fatal(err)
	}
	otherID := NodeID("file", "other.go")
	var fts, nodes int
	if err := store.db.QueryRow(`SELECT count(*) FROM node_fts WHERE id=?`, otherID).Scan(&fts); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, otherID).Scan(&nodes); err != nil {
		t.Fatal(err)
	}
	if fts != nodes {
		t.Fatalf("after second maintain, node_fts=%d nodes=%d, want equal", fts, nodes)
	}

	got, err := store.Pack(ctx, PackRequest{
		Query:  "Implement",
		Seeds:  []string{NodeID("task", goldenTaskID)},
		Budget: 4000,
		Hops:   2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Empty {
		t.Fatalf("Empty=true after MaintainCode, want false; text=%q", got.Text)
	}
}

func TestMaintainCodeRelinksURIFile(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	life.snap.Evidence = append(life.snap.Evidence, LifeEvidence{
		ID: "ev-other", TaskID: goldenTaskID, Kind: "test", URI: "other.go",
	})
	ctx := context.Background()
	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}
	if hasTriple(t, store, NodeID("evidence", "ev-other"), "uri_file", NodeID("file", "other.go")) {
		t.Fatal("uri_file existed before other.go was indexed")
	}

	code.files = append(code.files, IndexedFile{Path: "other.go", Language: "go", Hash: "abc"})
	if err := store.MaintainCode(ctx, code.files, code.symbols, []string{"other.go"}); err != nil {
		t.Fatal(err)
	}
	if err := store.RelinkURIFiles(ctx, life.snap, code.files); err != nil {
		t.Fatal(err)
	}
	if !hasTriple(t, store, NodeID("evidence", "ev-other"), "uri_file", NodeID("file", "other.go")) {
		t.Fatal("missing evidence:ev-other --uri_file--> file:other.go")
	}

	var n int
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("file:%s count=%d, want 1", goldenFile, n)
	}

	if err := store.RelinkURIFiles(ctx, LifeSnapshot{}, nil); err != nil {
		t.Fatal(err)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("after empty RelinkURIFiles, file:%s count=%d, want 1", goldenFile, n)
	}
}

func TestMaintainLifeKeepsCode(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	ctx := context.Background()
	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}

	life.snap.Tasks[0].Title = "Updated"
	if err := store.MaintainLife(ctx, life.snap, code.files); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("file:%s count=%d, want 1", goldenFile, n)
	}

	symbolID := goldenFile + "#Current@2"
	if !hasTriple(t, store, NodeID("file", goldenFile), "contains", NodeID("symbol", symbolID)) {
		t.Fatal("missing contains after MaintainLife")
	}
	if !hasTriple(t, store, NodeID("file", goldenFile), "in_package", NodeID("package", ".")) {
		t.Fatal("missing in_package after MaintainLife")
	}

	hasClaims := hasTriple(t, store, NodeID("claim", goldenClaimID), "claims", NodeID("task", goldenTaskID))
	hasURI := hasTriple(t, store, NodeID("evidence", goldenEvidenceID), "uri_file", NodeID("file", goldenFile))
	hasAbout := hasTriple(t, store, NodeID("evidence", goldenEvidenceID), "about_task", NodeID("task", goldenTaskID))
	if !hasClaims && !hasURI && !hasAbout {
		t.Fatal("missing claim/about_task/uri_file adjacency after MaintainLife")
	}

	for _, typ := range []string{"file", "symbol", "package"} {
		n = 0
		if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE type=?`, typ).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Fatalf("type %s count=0 after MaintainLife", typ)
		}
	}

	var title string
	if err := store.db.QueryRow(`SELECT label FROM nodes WHERE id=?`, NodeID("task", goldenTaskID)).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Updated" {
		t.Fatalf("task title=%q, want Updated", title)
	}

	if err := store.MaintainLife(ctx, life.snap, code.files); err != nil {
		t.Fatal(err)
	}
	var fts, nodes int
	if err := store.db.QueryRow(`SELECT count(*) FROM node_fts WHERE id IN (SELECT id FROM nodes WHERE type='task')`).Scan(&fts); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE type='task'`).Scan(&nodes); err != nil {
		t.Fatal(err)
	}
	if fts != nodes {
		t.Fatalf("after second MaintainLife, task node_fts=%d nodes=%d, want equal", fts, nodes)
	}

	if err := store.MaintainLife(ctx, LifeSnapshot{}, code.files); err != nil {
		t.Fatal(err)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("missing file:main.go after empty MaintainLife")
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE type='task'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("task nodes=%d after empty MaintainLife, want 0", n)
	}
}

func TestRebuildStillFullClear(t *testing.T) {
	store := openTestStore(t)
	code, life := goldenSources()
	ctx := context.Background()
	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}

	strayID := NodeID("file", "stray.go")
	if _, err := store.db.ExecContext(ctx, `INSERT INTO nodes(id, type, label, attrs) VALUES(?,?,?,?)`, strayID, "file", "stray.go", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO node_fts(id, label) VALUES(?,?)`, strayID, "stray.go"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, strayID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("stray insert failed, count=%d", n)
	}

	if err := store.Rebuild(ctx, code, life); err != nil {
		t.Fatal(err)
	}

	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, strayID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("file:stray.go count=%d after Rebuild, want 0", n)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM nodes WHERE id=?`, NodeID("file", goldenFile)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("file:%s count=%d after Rebuild, want 1", goldenFile, n)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM node_fts WHERE id=?`, strayID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("node_fts stray count=%d after Rebuild, want 0", n)
	}
	n = 0
	if err := store.db.QueryRow(`SELECT count(*) FROM triples WHERE s=? OR o=?`, strayID, strayID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("triples involving stray=%d after Rebuild, want 0", n)
	}
}
