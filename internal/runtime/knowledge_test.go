package runtime

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/codeintel"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/graph"
	"forge/internal/knowledge"
	"forge/internal/planning"
	"forge/internal/project"
	"forge/internal/session"
)

func TestKnowledgeDefaultPath(t *testing.T) {
	workspace := t.TempDir()
	got := knowledge.DefaultPath(workspace)
	want := filepath.Join(project.Dir(workspace), "knowledge.db")
	if got != want {
		t.Fatalf("DefaultPath=%q want=%q", got, want)
	}
}

func TestRuntimeKnowledgeOpenClose(t *testing.T) {
	workspace := t.TempDir()
	if err := project.Init(workspace); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{
		Cfg:    &config.Config{Runtime: config.RuntimeConfig{Workspace: workspace}},
		Events: event.NewBus(),
	}
	store, err := rt.knowledgeStore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if store == nil {
		t.Fatal("knowledge store is nil")
	}
	path := knowledge.DefaultPath(workspace)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o want 0600", info.Mode().Perm())
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRebuildKnowledge(t *testing.T) {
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
	if err := catalog.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{
		Cfg:    &config.Config{Runtime: config.RuntimeConfig{Workspace: workspace}},
		Events: event.NewBus(),
		Intel:  catalog,
	}
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	stats, err := rt.Knowledge.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Nodes == 0 {
		t.Fatal("rebuild wrote no nodes")
	}
	path := knowledge.DefaultPath(workspace)
	if err := rt.Knowledge.Close(); err != nil {
		t.Fatal(err)
	}
	rt.Knowledge = nil
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(p)
	}
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeCloseJoinsKnowledge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "knowledge.db")
	store, err := knowledge.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{Knowledge: store, Events: event.NewBus()}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Stats(context.Background()); err == nil {
		t.Fatal("knowledge store still usable after Runtime.Close")
	}
	if rt.Knowledge != nil {
		t.Fatal("Knowledge field not nil after Close")
	}
}

func TestFreezePackSeedsFromNextAction(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	action := seedPlanningClaimTask(t, rt)
	if action.Kind != planning.ActionClaimTask || action.TaskID == "" {
		t.Fatalf("next action=%+v, want claim_task with TaskID", action)
	}
	mapped := seedsFromNextAction(planning.NextAction{Kind: planning.ActionClaimTask, TaskID: "task-1"})
	found := false
	for _, id := range mapped {
		if id == knowledge.NodeID("task", "task-1") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("seedsFromNextAction claim_task=%v, want task:task-1", mapped)
	}
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "zzzz-unrelated-xyz")
	meta, ok := repositoryContextMetadata(child)
	if !ok {
		t.Fatal("missing freeze metadata")
	}
	want := knowledge.NodeID("task", action.TaskID)
	if !strings.Contains(meta.Text, want) {
		t.Fatalf("freeze text missing seed %s: %q", want, meta.Text)
	}
}

func TestFreezeSeedsBriefForProjectResearch(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	briefID, projectID := seedPlanningResearch(t, rt)
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	wantBrief := knowledge.NodeID("brief", briefID)
	wantProject := knowledge.NodeID("project", projectID)
	if seeds := rt.packSeeds(ctx); !containsSeed(seeds, wantBrief) || !containsSeed(seeds, wantProject) {
		t.Fatalf("packSeeds=%v, want %s and %s", seeds, wantBrief, wantProject)
	}
	meta := freezeWorker(t, rt, ctx, mdl, "zzzz-unrelated-xyz")
	if meta.PrefixVersion != repositoryContextPrefixVersion {
		t.Fatalf("PrefixVersion=%d want %d", meta.PrefixVersion, repositoryContextPrefixVersion)
	}
	seedIDs := freezeSeedIDs(meta.Text)
	if !containsSeed(seedIDs, wantBrief) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantBrief, meta.Text, seedIDs)
	}
	if !containsSeed(seedIDs, wantProject) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantProject, meta.Text, seedIDs)
	}
	if strings.Contains(meta.Text, "Build the authority") {
		t.Fatalf("freeze copied brief body: %q", meta.Text)
	}
}

func TestFreezeSeedsPhaseForPlan(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	action := seedPlanningPlanNextPhase(t, rt)
	if action.Kind != planning.ActionPlanNextPhase || action.PhaseID == "" || action.MilestoneID == "" {
		t.Fatalf("next action=%+v, want plan_next_phase with PhaseID and MilestoneID", action)
	}
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	wantPhase := knowledge.NodeID("phase", action.PhaseID)
	wantMilestone := knowledge.NodeID("milestone", action.MilestoneID)
	if seeds := rt.packSeeds(ctx); !containsSeed(seeds, wantPhase) || !containsSeed(seeds, wantMilestone) {
		t.Fatalf("packSeeds=%v, want %s and %s", seeds, wantPhase, wantMilestone)
	}
	meta := freezeWorker(t, rt, ctx, mdl, "zzzz-unrelated-xyz")
	seedIDs := freezeSeedIDs(meta.Text)
	if !containsSeed(seedIDs, wantPhase) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantPhase, meta.Text, seedIDs)
	}
	if !containsSeed(seedIDs, wantMilestone) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantMilestone, meta.Text, seedIDs)
	}
}

func TestFreezeSeedsTaskAndEvidenceForVerify(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	taskID, evidenceID := seedPlanningVerifyTask(t, rt)
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	wantTask := knowledge.NodeID("task", taskID)
	wantEvidence := knowledge.NodeID("evidence", evidenceID)
	if seeds := rt.packSeeds(ctx); !containsSeed(seeds, wantTask) || !containsSeed(seeds, wantEvidence) {
		t.Fatalf("packSeeds=%v, want %s and %s", seeds, wantTask, wantEvidence)
	}
	meta := freezeWorker(t, rt, ctx, mdl, "zzzz-unrelated-xyz")
	seedIDs := freezeSeedIDs(meta.Text)
	if !containsSeed(seedIDs, wantTask) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantTask, meta.Text, seedIDs)
	}
	if !containsSeed(seedIDs, wantEvidence) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantEvidence, meta.Text, seedIDs)
	}
	if strings.Contains(meta.Text, "file://verify-evidence.log") {
		t.Fatalf("freeze copied evidence URI: %q", meta.Text)
	}
}

func TestFreezeSeedsSettledClaim(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	if err := project.Init(rt.Cfg.Runtime.Workspace); err != nil {
		t.Fatal(err)
	}
	claimedID, attemptID, pendingID := seedPlanningTwoTasksClaimFirst(t, rt)
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	execCtx := graph.WithExecution(ctx, graph.ExecutionInfo{
		RunID: "run-1", SessionID: "graph-sess", AgentID: "executor",
	})
	wantTask := knowledge.NodeID("task", claimedID)
	wantAttempt := knowledge.NodeID("attempt", attemptID)
	pendingTask := knowledge.NodeID("task", pendingID)
	seeds := rt.packSeeds(execCtx)
	if !containsSeed(seeds, wantTask) || !containsSeed(seeds, wantAttempt) {
		t.Fatalf("packSeeds=%v, want claimed %s and %s", seeds, wantTask, wantAttempt)
	}
	if containsSeed(seeds, pendingTask) {
		t.Fatalf("packSeeds seeded unclaimed pending task %s: %v", pendingTask, seeds)
	}
	meta := freezeWorker(t, rt, execCtx, mdl, "zzzz-unrelated-xyz")
	seedIDs := freezeSeedIDs(meta.Text)
	if !containsSeed(seedIDs, wantTask) {
		t.Fatalf("freeze Seeds missing claimed %s: text=%q seeds=%v", wantTask, meta.Text, seedIDs)
	}
	if !containsSeed(seedIDs, wantAttempt) {
		t.Fatalf("freeze Seeds missing %s: text=%q seeds=%v", wantAttempt, meta.Text, seedIDs)
	}
	if containsSeed(seedIDs, pendingTask) {
		t.Fatalf("freeze Seeds contained unclaimed pending %s: text=%q seeds=%v", pendingTask, meta.Text, seedIDs)
	}
}

func TestFreezeRebuildsEmptyKnowledgeThenPacks(t *testing.T) {
	ctx := context.Background()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	workspace := rt.Cfg.Runtime.Workspace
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
	if err := catalog.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	rt.Intel = catalog
	seedPlanningClaimTask(t, rt)
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	path := knowledge.DefaultPath(workspace)
	if err := rt.Knowledge.Close(); err != nil {
		t.Fatal(err)
	}
	rt.Knowledge = nil
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(p)
	}
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "Implement")
	text := child.Metadata[repositoryContextKey]
	if strings.Contains(text, "Repository map:") {
		t.Fatalf("ranked map leaked into freeze: %q", text)
	}
	if text == "Neighborhood is empty." {
		t.Fatalf("freeze abstained instead of packing rebuilt neighborhood: %q", text)
	}
	if !strings.Contains(text, "uri_file") && !strings.Contains(text, "part_of") && !strings.Contains(text, "claims") {
		t.Fatalf("pack missing uri_file/part_of/claims: %q", text)
	}
}

func containsSeed(seeds []string, id string) bool {
	for _, seed := range seeds {
		if seed == id {
			return true
		}
	}
	return false
}

func freezeSeedIDs(text string) []string {
	const header = "Seeds:\n"
	idx := strings.Index(text, header)
	if idx < 0 {
		return nil
	}
	rest := text[idx+len(header):]
	if end := strings.Index(rest, "\nRelationships:"); end >= 0 {
		rest = rest[:end]
	}
	var ids []string
	for _, line := range strings.Split(rest, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		ids = append(ids, fields[0])
	}
	return ids
}

func freezeWorker(t *testing.T, rt *Runtime, ctx context.Context, mdl *countingModel, prompt string) frozenRepositoryContext {
	t.Helper()
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, prompt)
	meta, ok := repositoryContextMetadata(child)
	if !ok {
		t.Fatal("missing freeze metadata")
	}
	return meta
}

func seedPlanningResearch(t *testing.T, rt *Runtime) (briefID, projectID string) {
	t.Helper()
	ctx := context.Background()
	svc, err := rt.planningService(ctx)
	if err != nil {
		t.Fatal(err)
	}
	human := planning.Actor{AgentID: "cam", Human: true, SessionID: "human-session"}
	proj, err := svc.StartProject(ctx, planning.StartProjectInput{Name: "Example"})
	if err != nil {
		t.Fatal(err)
	}
	brief, err := svc.SaveBrief(ctx, planning.BriefInput{Body: "Build the authority"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ApproveBrief(ctx, human); err != nil {
		t.Fatal(err)
	}
	action, err := svc.NextAction(ctx, planning.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if action.Kind != planning.ActionRecordProjectResearch {
		t.Fatalf("next action=%+v, want record_project_research", action)
	}
	return brief.ID, proj.ID
}

func seedPlanningThroughRoadmap(t *testing.T, rt *Runtime) (planning.API, string) {
	t.Helper()
	ctx := context.Background()
	svc, err := rt.planningService(ctx)
	if err != nil {
		t.Fatal(err)
	}
	human := planning.Actor{AgentID: "cam", Human: true, SessionID: "human-session"}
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
	batch, err := svc.DraftBacklog(ctx, planning.BacklogDraftInput{
		Items: []planning.BacklogItem{{Title: "Feature"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if batch, err = svc.ApproveBacklog(ctx, planning.BacklogApprovalInput{BatchID: batch.ID, Actor: human}); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(batch.Items))
	for i, item := range batch.Items {
		ids[i] = item.ID
	}
	proposal, err := svc.ProposeMilestone(ctx, planning.MilestoneProposal{
		Title: "Release", DoneWhen: "validated", BacklogItemIDs: ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.ConfirmMilestone(ctx, proposal.ID, human)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.RecordMilestoneResearch(ctx, planning.ResearchInput{
		MilestoneID: m.ID, Scope: "start", Summary: "research started",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.RecordMilestoneResearch(ctx, planning.ResearchInput{
		MilestoneID: m.ID, Scope: "complete", Summary: "research complete", Complete: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveRoadmap(ctx, planning.RoadmapInput{
		MilestoneID: m.ID, Phases: []planning.RoadmapPhase{{Title: "A"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.ApproveRoadmap(ctx, m.ID, human); err != nil {
		t.Fatal(err)
	}
	return svc, m.ID
}

func seedPlanningPlanNextPhase(t *testing.T, rt *Runtime) planning.NextAction {
	t.Helper()
	svc, _ := seedPlanningThroughRoadmap(t, rt)
	action, err := svc.NextAction(context.Background(), planning.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	return action
}

func seedPlanningClaimTask(t *testing.T, rt *Runtime) planning.NextAction {
	t.Helper()
	svc, milestoneID := seedPlanningThroughRoadmap(t, rt)
	ctx := context.Background()
	if _, err := svc.PlanNextPhase(ctx, planning.PhasePlan{
		MilestoneID: milestoneID,
		Tasks:       []planning.PlannedTask{{Title: "Implement", AcceptanceCriteria: []string{"works"}}},
	}); err != nil {
		t.Fatal(err)
	}
	action, err := svc.NextAction(ctx, planning.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	return action
}

func seedPlanningTwoTasksClaimFirst(t *testing.T, rt *Runtime) (claimedID, attemptID, pendingID string) {
	t.Helper()
	svc, milestoneID := seedPlanningThroughRoadmap(t, rt)
	ctx := context.Background()
	phase, err := svc.PlanNextPhase(ctx, planning.PhasePlan{
		MilestoneID: milestoneID,
		Tasks: []planning.PlannedTask{
			{Title: "First", AcceptanceCriteria: []string{"works"}},
			{Title: "Second", AcceptanceCriteria: []string{"works"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := svc.ListTasks(ctx, phase.ID)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("tasks=%+v err=%v", tasks, err)
	}
	actor := planning.Actor{RunID: "run-1", SessionID: "graph-sess", AgentID: "executor", Human: false}
	claimed, err := svc.ClaimNextTask(ctx, actor)
	if err != nil || claimed == nil {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	pendingID = tasks[0].ID
	if pendingID == claimed.Task.ID {
		pendingID = tasks[1].ID
	}
	return claimed.Task.ID, claimed.Attempt.ID, pendingID
}

func seedPlanningVerifyTask(t *testing.T, rt *Runtime) (taskID, evidenceID string) {
	t.Helper()
	ctx := context.Background()
	seedPlanningClaimTask(t, rt)
	svc := rt.Planning
	actor := planning.Actor{RunID: "run-verify", SessionID: "sess-verify", AgentID: "executor", Human: false}
	claimed, err := svc.ClaimNextTask(ctx, actor)
	if err != nil || claimed == nil {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	if _, err = svc.SettleAttempt(ctx, actor, planning.AttemptSettlement{
		AttemptID: claimed.Attempt.ID,
		Summary:   "implemented",
		Evidence:  []planning.Evidence{{Kind: "test", Content: "passed", URI: "file://verify-evidence.log"}},
	}); err != nil {
		t.Fatal(err)
	}
	action, err := svc.NextAction(ctx, planning.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if action.Kind != planning.ActionVerifyTask || action.TaskID != claimed.Task.ID {
		t.Fatalf("next action=%+v, want verify_task for %s", action, claimed.Task.ID)
	}
	snap, err := svc.GraphSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range snap.Evidence {
		if e.TaskID == claimed.Task.ID {
			return claimed.Task.ID, e.ID
		}
	}
	t.Fatal("no evidence for settled task")
	return "", ""
}

func TestSourceFactPack(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	if err := project.Init(root); err != nil {
		t.Fatal(err)
	}
	cat := codeintel.Load(root)
	if err := cat.OpenIndex(ctx, codeintel.IndexOptions{Path: filepath.Join(t.TempDir(), "index.db")}); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{Cfg: &config.Config{Runtime: config.RuntimeConfig{Workspace: root}}, Events: event.NewBus(), Intel: cat}
	defer rt.Close()
	update := func(src string) {
		t.Helper()
		path := filepath.Join(root, "main.go")
		var err error
		if src == "" {
			err = os.Remove(path)
		} else {
			err = os.WriteFile(path, []byte(src), 0644)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := cat.MarkDirty("main.go"); err != nil {
			t.Fatal(err)
		}
	}
	update("package main\nimport \"fmt\"\nfunc A(){ B(); fmt.Println(1); B() }\nfunc B(){}\n")
	rebuild := func() {
		t.Helper()
		if err := rt.RebuildKnowledge(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rebuild()
	pack := func(budget int) knowledge.PackResult {
		t.Helper()
		got, err := rt.Knowledge.Pack(ctx, knowledge.PackRequest{Seeds: []string{"file:main.go", "symbol:main.go#A@3"}, Budget: budget})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	full := pack(4000)
	for _, want := range []string{"--imports-->", "--calls--> symbol:main.go#B@4", "main.go:2 EXTRACTED", "main.go:3 INFERRED", "main.go:3 AMBIGUOUS"} {
		if !strings.Contains(full.Text, want) {
			t.Fatalf("missing %q in %s", want, full.Text)
		}
	}
	less := pack(full.Estimated - 1)
	if !less.Trimmed || strings.Contains(less.Text, "Println") || !strings.Contains(less.Text, "INFERRED") {
		t.Fatal(less.Text)
	}
	least := pack(less.Estimated - 1)
	if strings.Contains(least.Text, "--calls-->") || !strings.Contains(least.Text, "--imports-->") {
		t.Fatal(least.Text)
	}
	rebuild()
	if pack(4000).Text != full.Text {
		t.Fatal("unstable rebuild")
	}
	for _, src := range []string{"package main\nimport \"log\"\nfunc A(){log.Print(2)}\n", ""} {
		update(src)
		if err := rt.MaintainKnowledgeCode(ctx, []string{"main.go"}); err != nil {
			t.Fatal(err)
		}
		incremental := pack(4000)
		stats, err := rt.Knowledge.Stats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		rebuild()
		fresh, err := rt.Knowledge.Stats(ctx)
		if err != nil || fresh != stats || incremental.Text != pack(4000).Text || strings.Contains(incremental.Text, "fmt") {
			t.Fatalf("dirty and rebuilt differ: %+v %+v %s %v", stats, fresh, incremental.Text, err)
		}
	}
}

func TestFailedGraphRefreshAbstains(t *testing.T) {
	ctx := t.Context()
	mdl := &countingModel{}
	rt, _ := testRuntime(t, mdl)
	root := rt.Cfg.Runtime.Workspace
	if err := project.Init(root); err != nil {
		t.Fatal(err)
	}
	seedPlanningClaimTask(t, rt)
	if err := rt.RebuildKnowledge(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", knowledge.DefaultPath(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("DELETE FROM graph_features; CREATE TRIGGER stop_refresh BEFORE DELETE ON triples BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	ag, _, err := rt.resolveAgentModel("worker")
	if err != nil {
		t.Fatal(err)
	}
	child := session.NewChild("parent", ag.Name, ag.Model)
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "Implement")
	if child.Metadata[repositoryContextKey] != "" {
		t.Error("stale graph reused")
	}
	if _, err = db.Exec("DROP TRIGGER stop_refresh"); err != nil {
		t.Fatal(err)
	}
	rt.freezeRepositoryContext(ctx, child, ag, mdl, "Implement")
	if child.Metadata[repositoryContextKey] == "" {
		t.Error("refresh did not recover")
	}
}
