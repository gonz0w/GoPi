package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"forge/internal/config"
	"forge/internal/graph"
	"forge/internal/help"
	"gopkg.in/yaml.v3"
)

func TestLoadPack(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "list")
	mustWrite(t, filepath.Join(dir, "pack.yaml"), "id: list\nname: List\n")
	mustWrite(t, filepath.Join(dir, "skills", "list.yaml"), "id: list\nprompt: Be brief.\ntools: [files.read]\n")
	mustWrite(t, filepath.Join(dir, "commands", "list.yaml"), "slash: /list\nkind: view\nview: list\n")
	mustWrite(t, filepath.Join(dir, "views", "list.yaml"), "id: list\ntitle: List\nsource:\n  path: .forge/list.yaml\nactions:\n  - id: approve\n    key: a\n    type: approve\n")
	mustWrite(t, filepath.Join(dir, "agents", "steward.yaml"), "model: default\nskills: [list]\n")
	r, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Command("/list"); !ok {
		t.Fatal("command")
	}
	view, ok := r.View("list")
	if !ok {
		t.Fatal("view")
	}
	if view.Source.Path != ".forge/list.yaml" {
		t.Fatalf("source=%+v", view.Source)
	}
	if len(view.Actions) != 1 || view.Actions[0].Type != ActionApprove {
		t.Fatalf("actions=%+v", view.Actions)
	}
	if _, ok := view.ActionByKey("A"); !ok {
		t.Fatal("action key matching should be case-insensitive")
	}
	if _, ok := r.Skill("list"); !ok {
		t.Fatal("skill")
	}
	got := r.ApplySkills("base", []string{"list"})
	if got == "base" {
		t.Fatal("skills not applied")
	}
	tools := r.ApplySkillTools([]string{"files.list"}, []string{"list"})
	if len(tools) != 2 || tools[1] != "files.read" {
		t.Fatalf("skill tools=%v", tools)
	}
}

func TestLoadReportsCommandCollisionAndKeepsFirst(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "a")
	second := filepath.Join(root, "b")
	mustWrite(t, filepath.Join(first, "pack.yaml"), "id: first\n")
	mustWrite(t, filepath.Join(first, "commands", "one.yaml"), "id: one\nslash: /same\ndescription: first\n")
	mustWrite(t, filepath.Join(second, "pack.yaml"), "id: second\n")
	mustWrite(t, filepath.Join(second, "commands", "two.yaml"), "id: two\nslash: /same\ndescription: second\n")

	registry, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	command, ok := registry.Command("/same")
	if !ok || command.Description != "first" {
		t.Fatalf("command = %+v, present=%t", command, ok)
	}
	if len(registry.Diagnostics()) != 1 {
		t.Fatalf("diagnostics = %v", registry.Diagnostics())
	}
}

func TestMCPPackLoadsAsOptIn(t *testing.T) {
	registry, err := Load(filepath.Join("..", "..", "packs"))
	if err != nil {
		t.Fatal(err)
	}
	skill, ok := registry.Skill("mcp")
	if !ok || skill.Always {
		t.Fatalf("mcp skill = %+v, present=%t", skill, ok)
	}
	tools := registry.ApplySkillTools(nil, []string{"mcp"})
	if len(tools) != 2 || tools[0] != "mcp.discover" || tools[1] != "mcp.call" {
		t.Fatalf("mcp skill tools = %v", tools)
	}
	command, ok := registry.Command("/mcp")
	if !ok || command.Agent != "mcp" {
		t.Fatalf("mcp command = %+v, present=%t", command, ok)
	}
	cfg := config.Defaults()
	registry.MergeInto(cfg)
	agent, ok := cfg.Agents["mcp"]
	if !ok || agent.Sandbox != "trusted-local" || len(agent.Skills) != 1 || agent.Skills[0] != "mcp" {
		t.Fatalf("mcp agent = %+v, present=%t", agent, ok)
	}
	if _, ok := cfg.Policies["mcp"]; !ok {
		t.Fatal("mcp policy missing")
	}
	cfg.Sandboxes["trusted-local"] = config.Sandbox{Type: "local"}
	if err := config.Validate(cfg); err != nil {
		t.Fatalf("mcp pack config: %v", err)
	}
}

func TestPrimeDirectivePackLoads(t *testing.T) {
	registry, loaded := loadPrimeDirectivePack(t)

	wantCommands := map[string]bool{
		"/status": true, "/project": true, "/backlog": true, "/milestone": true,
		"/plan": true, "/execute": true, "/verify": true, "/uat": true, "/go": true,
	}
	if len(loaded.Commands) != len(wantCommands) {
		t.Fatalf("commands=%d, want %d", len(loaded.Commands), len(wantCommands))
	}
	seenCommands := map[string]bool{}
	for _, command := range loaded.Commands {
		if !wantCommands[command.Slash] {
			t.Fatalf("unexpected command %s", command.Slash)
		}
		seenCommands[command.Slash] = true
		if _, ok := registry.Command(command.Slash); !ok {
			t.Fatalf("missing registered command %s", command.Slash)
		}
	}
	for slash := range wantCommands {
		if !seenCommands[slash] {
			t.Fatalf("missing command %s", slash)
		}
	}

	wantWorkflows := map[string]bool{
		"status": true, "project": true, "backlog": true,
		"milestone": true, "plan": true, "execute": true,
		"verify": true, "uat": true,
	}
	if len(loaded.Workflows) != len(wantWorkflows) {
		t.Fatalf("workflows=%d, want %d", len(loaded.Workflows), len(wantWorkflows))
	}
	for name, path := range loaded.Workflows {
		if !wantWorkflows[name] {
			t.Fatalf("unexpected workflow %s", name)
		}
		if _, err := graph.LoadFile(path); err != nil {
			t.Fatalf("load workflow %s: %v", name, err)
		}
	}
	for name, path := range loaded.Workflows {
		workflow, err := graph.LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for id, node := range workflow.Nodes {
			if node.Type == graph.TypeAgent && node.Output == nil {
				t.Fatalf("workflow %s agent node %s has no output schema", name, id)
			}
			if node.Tool == "lifecycle.status" {
				projection, _ := node.Input["projection"].(string)
				if !slices.Contains([]string{"full", "directive", "work"}, projection) {
					t.Fatalf("workflow %s status node %s uses unsupported projection %q", name, id, projection)
				}
			}
		}
	}
	projectCommand, ok := registry.Command("/project")
	if !ok || !projectCommand.InitWorkspace || projectCommand.MaxOperations != 512 {
		t.Fatalf("project command = %+v, present=%t", projectCommand, ok)
	}
	wantContinuations := map[string]string{
		"save_brief": "project", "approve_brief": "project", "record_project_research": "project",
		"draft_backlog": "backlog", "approve_backlog": "backlog",
		"create_milestone": "milestone", "record_milestone_research": "milestone",
		"save_roadmap": "milestone", "approve_roadmap": "milestone",
		"plan_next_phase": "plan", "claim_task": "execute", "verify_task": "verify",
		"validate_milestone": "verify", "resolve_blocker": "milestone", "project_complete": "project",
	}
	if len(projectCommand.Continue) != len(wantContinuations) {
		t.Fatalf("project continuations=%v, want %v", projectCommand.Continue, wantContinuations)
	}
	for action, workflow := range wantContinuations {
		if projectCommand.Continue[action] != workflow {
			t.Fatalf("project continuation %s=%q, want %q", action, projectCommand.Continue[action], workflow)
		}
	}
	if !slices.Equal(projectCommand.StartActions, []string{"start_project", "answer_question", "save_brief"}) || projectCommand.MaxTurnRollovers != 8 || projectCommand.ResumeClaims {
		t.Fatalf("project command entry contract = %+v", projectCommand)
	}
	goCommand, ok := registry.Command("/go")
	if !ok || !goCommand.ResumeClaims || goCommand.MaxOperations != 512 || goCommand.MaxTurnRollovers != 8 || goCommand.Continue["claim_task"] != "execute" || goCommand.Continue["validate_milestone"] != "verify" {
		t.Fatalf("go command = %+v, present=%t", goCommand, ok)
	}
	milestoneCommand, ok := registry.Command("/milestone")
	if !ok || milestoneCommand.Subs["resolve"].Action != "resolve" || milestoneCommand.Subs["cancel"].Action != "cancel" {
		t.Fatalf("milestone command = %+v, present=%t", milestoneCommand, ok)
	}
	milestoneView, ok := registry.View("milestone")
	if !ok || len(milestoneView.Source.Entities) != 2 || milestoneView.Source.Entities[0] != "milestone_proposal" || milestoneView.Source.Entities[1] != "milestone" {
		t.Fatalf("milestone view = %+v, present=%t", milestoneView, ok)
	}

	wantAgents := []string{
		"interviewer", "project-researcher", "backlog-curator",
		"milestone-researcher", "roadmap-planner", "phase-planner",
		"executor", "verifier",
	}
	if len(loaded.Agents) != len(wantAgents) {
		t.Fatalf("agents=%d, want %d", len(loaded.Agents), len(wantAgents))
	}
	if len(loaded.Policies) != len(wantAgents) {
		t.Fatalf("policies=%d, want %d", len(loaded.Policies), len(wantAgents))
	}
	for _, name := range wantAgents {
		if _, ok := loaded.Agents[name]; !ok {
			t.Fatalf("missing agent %s", name)
		}
		if _, ok := loaded.Policies[name]; !ok {
			t.Fatalf("missing policy %s", name)
		}
	}
}

func TestPrimeDirectiveWorkflowToolsAreCanonical(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	canonical := map[string]bool{
		"lifecycle.status": true, "lifecycle.project": true, "lifecycle.research": true,
		"lifecycle.backlog": true, "lifecycle.milestone": true, "lifecycle.roadmap": true,
		"lifecycle.phase": true, "lifecycle.task": true, "lifecycle.loop": true, "lifecycle.checks": true, "lifecycle.verify": true, "lifecycle.uat": true,
	}
	for name, path := range loaded.Workflows {
		workflow, err := graph.LoadFile(path)
		if err != nil {
			t.Fatalf("load workflow %s: %v", name, err)
		}
		for id, node := range workflow.Nodes {
			if node.Tool != "" && !canonical[node.Tool] {
				t.Errorf("workflow %s node %s references non-canonical tool %s", name, id, node.Tool)
			}
		}
	}
}

func TestPrimeDirectiveAgentsHaveNoGraphTools(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	for name, ag := range loaded.Agents {
		for _, toolName := range ag.Tools {
			lower := strings.ToLower(toolName)
			if strings.Contains(lower, "graph") || strings.Contains(lower, "knowledge") || strings.Contains(lower, "pack") {
				t.Errorf("agent %s tool %s contains graph, knowledge, or pack", name, toolName)
			}
		}
	}
	verifier := loaded.Agents["verifier"]
	want := []string{}
	if !slices.Equal(verifier.Tools, want) {
		t.Fatalf("verifier tools=%v, want %v", verifier.Tools, want)
	}
}

func TestPrimeDirectiveAgentPromptsOmitDocumentDumps(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	forbidden := []string{"{{state.plans}}", "{{state.brief}}", "{{state.task}}"}
	sawBacklog := false
	for name, path := range loaded.Workflows {
		workflow, err := graph.LoadFile(path)
		if err != nil {
			t.Fatalf("load workflow %s: %v", name, err)
		}
		for id, node := range workflow.Nodes {
			if node.Type != graph.TypeAgent {
				continue
			}
			for _, needle := range forbidden {
				if strings.Contains(node.Prompt, needle) {
					t.Errorf("%s %s still interpolates %s", name, id, needle)
				}
			}
			if strings.TrimSpace(stripInterpolations(node.Prompt)) == "" {
				t.Errorf("%s %s agent prompt empty after interpolations removed", name, id)
			}
			if (name == "milestone" && id == "milestone-proposal") || (name == "backlog" && id == "backlog-curate") {
				if strings.Contains(node.Prompt, "{{state.backlog}}") {
					sawBacklog = true
				}
			}
		}
	}
	if !sawBacklog {
		t.Error("milestone propose or backlog curator prompt must still interpolate backlog")
	}
}

func TestPrimeDirectiveToolInputsKeepStructuredState(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	sawAttemptID := false
	sawPhaseTasks := false
	sawNextActionID := false
	for name, path := range loaded.Workflows {
		workflow, err := graph.LoadFile(path)
		if err != nil {
			t.Fatalf("load workflow %s: %v", name, err)
		}
		for _, node := range workflow.Nodes {
			if node.Type != graph.TypeTool {
				continue
			}
			blob := fmt.Sprint(node.Input)
			if name == "execute" && strings.Contains(blob, "{{state.attempt.id}}") {
				sawAttemptID = true
			}
			if name == "plan" && strings.Contains(blob, "{{state.phase_input.tasks}}") {
				sawPhaseTasks = true
			}
			if strings.Contains(blob, "{{state.next_action.task_id}}") ||
				strings.Contains(blob, "{{state.next_action.milestone_id}}") ||
				strings.Contains(blob, "{{state.next_action.phase_id}}") {
				sawNextActionID = true
			}
		}
	}
	if !sawAttemptID {
		t.Error("execute workflow tool input missing attempt id interpolation")
	}
	if !sawPhaseTasks {
		t.Error("plan workflow tool input missing phase_input tasks")
	}
	if !sawNextActionID {
		t.Error("no tool input interpolates next_action task_id, milestone_id, or phase_id")
	}
}

func stripInterpolations(prompt string) string {
	for {
		start := strings.Index(prompt, "{{")
		if start < 0 {
			return prompt
		}
		end := strings.Index(prompt[start:], "}}")
		if end < 0 {
			return prompt
		}
		prompt = prompt[:start] + prompt[start+end+2:]
	}
}

func TestPrimeDirectiveVerifierUsesOnlyFrozenEvidence(t *testing.T) {
	registry, loaded := loadPrimeDirectivePack(t)
	verifier := loaded.Agents["verifier"]
	inspectionTools := []string{}
	if !slices.Equal(verifier.Tools, inspectionTools) {
		t.Fatalf("verifier tools=%v, want %v", verifier.Tools, inspectionTools)
	}
	if len(verifier.Skills) != 0 {
		t.Fatalf("verifier skills may expand tool capabilities: %v", verifier.Skills)
	}
	verifierPrompt := strings.ToLower(verifier.SystemPrompt)
	for _, required := range []string{"never edit files or execute host commands", "claimed snippets", "harness check report"} {
		if !strings.Contains(verifierPrompt, required) {
			t.Errorf("verifier system prompt does not state %q", required)
		}
	}

	verifierPolicy := loaded.Policies["verifier"]
	wantAllowed := append(append([]string{}, inspectionTools...), "lifecycle.checks", "lifecycle.verify", "lifecycle.milestone")
	if !slices.Equal(verifierPolicy.Tools.Allow, wantAllowed) {
		t.Fatalf("verifier policy allow=%v, want %v", verifierPolicy.Tools.Allow, wantAllowed)
	}
	if !slices.Equal(verifierPolicy.Filesystem.Read, []string{"workspace/**"}) || len(verifierPolicy.Filesystem.Write) != 0 {
		t.Fatalf("verifier filesystem policy=%+v, want workspace read-only", verifierPolicy.Filesystem)
	}

	verify, err := graph.LoadFile(loaded.Workflows["verify"])
	if err != nil {
		t.Fatal(err)
	}
	for _, nodeID := range []string{"task-verify", "milestone-validate"} {
		prompt := strings.ToLower(verify.Nodes[nodeID].Prompt)
		for _, required := range []string{"source artifacts", "harness check report", "do not run commands or checks"} {
			if !strings.Contains(prompt, required) {
				t.Errorf("node %s prompt does not state %q", nodeID, required)
			}
		}
	}

	helpCatalog, err := help.Load(registry.HelpDirs()...)
	if err != nil {
		t.Fatal(err)
	}
	topic, ok := helpCatalog.Get("prime-directive")
	if !ok {
		t.Fatal("Prime Directive help topic was not loaded")
	}
	for _, required := range []string{"executor implements", "harness runs named checks", "read-only verifier", "never runs commands or checks"} {
		if !strings.Contains(strings.ToLower(topic.Body), required) {
			t.Errorf("Prime Directive help does not state %q", required)
		}
	}
}

func TestPrimeDirectiveTechnicalProseIsStyleOnly(t *testing.T) {
	registry, loaded := loadPrimeDirectivePack(t)
	skill, ok := registry.Skill("technical-prose")
	if !ok || skill.Always || len(skill.Tools) != 0 || strings.TrimSpace(skill.Prompt) == "" {
		t.Fatalf("technical-prose = %+v, present=%t", skill, ok)
	}
	for _, name := range []string{"project-researcher", "milestone-researcher", "roadmap-planner", "phase-planner"} {
		agent := loaded.Agents[name]
		if !slices.Contains(agent.Skills, "technical-prose") {
			t.Errorf("agent %s skills=%v, want technical-prose", name, agent.Skills)
		}
	}
	for _, name := range []string{"executor", "interviewer", "backlog-curator", "verifier"} {
		if slices.Contains(loaded.Agents[name].Skills, "technical-prose") {
			t.Errorf("agent %s should not use technical-prose", name)
		}
	}
}

func TestPrimeDirectiveSkillsDoNotExpandTools(t *testing.T) {
	registry, loaded := loadPrimeDirectivePack(t)
	if _, ok := registry.Skill("verification"); ok {
		t.Fatal("verification skill must not exist")
	}
	for id, skill := range loaded.Skills {
		if len(skill.Tools) != 0 {
			t.Errorf("prime-directive skill %s lists tools %v; tools belong on the agent", id, skill.Tools)
		}
	}
	for name, agent := range loaded.Agents {
		if tools := registry.ApplySkillTools(agent.Tools, agent.Skills); !slices.Equal(tools, agent.Tools) {
			t.Errorf("agent %s skills expanded tools: %v -> %v", name, agent.Tools, tools)
		}
	}
}

func TestPrimeDirectiveUsesScopedStatusAndDeterministicExecution(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	projections := map[string]string{
		"status": "full", "project": "work", "backlog": "work",
		"milestone": "work", "plan": "work", "execute": "work",
		"verify": "work", "uat": "directive",
	}
	for name, projection := range projections {
		workflow, err := graph.LoadFile(loaded.Workflows[name])
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, node := range workflow.Nodes {
			if node.Tool == "lifecycle.status" {
				found = true
				if node.Input["projection"] != projection {
					t.Fatalf("workflow %s projection=%v", name, node.Input["projection"])
				}
			}
		}
		if !found {
			t.Fatalf("workflow %s has no status node", name)
		}
	}

	milestone, err := graph.LoadFile(loaded.Workflows["milestone"])
	if err != nil {
		t.Fatal(err)
	}
	if milestone.Nodes["roadmap-save"].Input["milestone_id"] != "{{state.next_action.milestone_id}}" {
		t.Fatal("roadmap milestone ID is not graph-authoritative")
	}
	for id, wantAgent := range map[string]string{
		"milestone-confirm": "milestone-researcher",
		"roadmap-approve":   "roadmap-planner",
		"milestone-resolve": "verifier",
	} {
		if node := milestone.Nodes[id]; node.Agent != wantAgent {
			t.Fatalf("milestone node %s=%+v, want agent %s", id, node, wantAgent)
		}
	}
	assertOutputOmitsFields(t, milestone.Nodes["roadmap-plan"], "roadmap_input", "milestone_id")

	plan, err := graph.LoadFile(loaded.Workflows["plan"])
	if err != nil {
		t.Fatal(err)
	}
	phaseSave := plan.Nodes["phase-save"]
	if phaseSave.Input["milestone_id"] != "{{state.next_action.milestone_id}}" {
		t.Fatal("phase milestone ID is not graph-authoritative")
	}
	if phaseSave.Input["phase_id"] != "{{state.next_action.phase_id}}" {
		t.Fatal("phase ID is not graph-authoritative")
	}
	assertOutputOmitsFields(t, plan.Nodes["phase-plan"], "phase_input", "milestone_id", "phase_id")

	execute, err := graph.LoadFile(loaded.Workflows["execute"])
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]struct{ tool, agent string }{
		"task-claim": {"lifecycle.task", "executor"},
		"task-loop":  {"lifecycle.loop", "executor"},
	}
	for id, want := range checks {
		node, ok := execute.Nodes[id]
		if !ok || node.Tool != want.tool || node.Agent != want.agent {
			t.Fatalf("node %s=%+v", id, node)
		}
	}
	if execute.Nodes["task-loop"].Input["attempt_id"] != "{{state.attempt.id}}" {
		t.Fatalf("lifecycle IDs are not graph-authoritative")
	}
	if _, ok := execute.Nodes["task-settle"]; ok {
		t.Fatal("execute must not unconditionally settle")
	}
	if _, ok := execute.Nodes["task-execute"]; ok {
		t.Fatal("execute must not run a one-shot settle-schema agent")
	}
	for _, route := range execute.Routes["execute-route"] {
		if route.When == `state.next_action.kind == "settle_attempt"` {
			t.Fatal("fresh workflow must not adopt a run-bound attempt")
		}
	}
	verify, err := graph.LoadFile(loaded.Workflows["verify"])
	if err != nil {
		t.Fatal(err)
	}
	if verify.Nodes["task-record-verification"].Input["task_id"] != "{{state.next_action.task_id}}" {
		t.Fatal("verification task ID is not graph-authoritative")
	}
	if verify.Nodes["milestone-record-validation"].Input["milestone_id"] != "{{state.next_action.milestone_id}}" {
		t.Fatal("validation milestone ID is not graph-authoritative")
	}
	assertOutputOmitsFields(t, verify.Nodes["task-verify"], "verification_input", "task_id")
	assertOutputOmitsFields(t, verify.Nodes["milestone-validate"], "verification_input", "milestone_id")
	for _, name := range []string{"executor", "verifier"} {
		ag := loaded.Agents[name]
		if !ag.LifecycleGated {
			t.Fatalf("agent %s must declare lifecycle_gated", name)
		}
		for _, toolName := range ag.Tools {
			if toolName == "lifecycle.task" || toolName == "lifecycle.verify" || toolName == "lifecycle.loop" {
				t.Fatalf("agent %s exposes lifecycle tool %s", name, toolName)
			}
		}
	}
}

func TestPrimeDirectiveExecuteUsesLoop(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	execute, err := graph.LoadFile(loaded.Workflows["execute"])
	if err != nil {
		t.Fatal(err)
	}
	node, ok := execute.Nodes["task-loop"]
	if !ok || node.Type != graph.TypeTool || node.Tool != "lifecycle.loop" || node.Agent != "executor" {
		t.Fatalf("task-loop=%+v", node)
	}
	if node.Input["attempt_id"] != "{{state.attempt.id}}" {
		t.Fatalf("attempt_id=%v", node.Input["attempt_id"])
	}
	if _, ok := execute.Nodes["task-execute"]; ok {
		t.Fatal("execute must not run a one-shot settle-schema agent")
	}
	if _, ok := execute.Nodes["task-settle"]; ok {
		t.Fatal("execute must not unconditionally settle")
	}
	foundLoopToEnd := false
	for _, edge := range execute.Edges {
		if edge.From == "task-loop" && edge.To == "END" {
			foundLoopToEnd = true
			break
		}
	}
	if !foundLoopToEnd {
		t.Fatal("execute must edge task-loop to END")
	}
	for _, name := range []string{"executor", "verifier"} {
		for _, toolName := range loaded.Agents[name].Tools {
			if toolName == "lifecycle.loop" || toolName == "lifecycle.task" || toolName == "lifecycle.verify" {
				t.Fatalf("agent %s exposes lifecycle tool %s", name, toolName)
			}
		}
	}
}

func TestPrimeDirectiveVerifyUsesChecks(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	verify, err := graph.LoadFile(loaded.Workflows["verify"])
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"task-checks", "milestone-checks"} {
		node, ok := verify.Nodes[id]
		if !ok || node.Type != graph.TypeTool || node.Tool != "lifecycle.checks" || node.Agent != "verifier" {
			t.Fatalf("%s=%+v", id, node)
		}
	}
	if verify.Nodes["task-checks"].Input["action"] != "task" {
		t.Fatal("task-checks action is not task")
	}
	if verify.Nodes["task-checks"].Input["task_id"] != "{{state.next_action.task_id}}" {
		t.Fatal("task-checks task ID is not graph-authoritative")
	}
	if verify.Nodes["milestone-checks"].Input["action"] != "milestone" {
		t.Fatal("milestone-checks action is not milestone")
	}
	if verify.Nodes["milestone-checks"].Input["milestone_id"] != "{{state.next_action.milestone_id}}" {
		t.Fatal("milestone-checks milestone ID is not graph-authoritative")
	}
	for _, id := range []string{"task-record-fail", "milestone-record-fail"} {
		node, ok := verify.Nodes[id]
		if !ok || node.Type != graph.TypeTool || node.Tool != "lifecycle.verify" || node.Agent != "verifier" {
			t.Fatalf("%s=%+v", id, node)
		}
		if node.Input["verdict"] != "fail" {
			t.Fatalf("%s verdict=%v, want fail", id, node.Input["verdict"])
		}
	}
	if verify.Nodes["task-record-fail"].Input["task_id"] != "{{state.next_action.task_id}}" {
		t.Fatal("task-record-fail task ID is not graph-authoritative")
	}
	if verify.Nodes["milestone-record-fail"].Input["milestone_id"] != "{{state.next_action.milestone_id}}" {
		t.Fatal("milestone-record-fail milestone ID is not graph-authoritative")
	}

	var sawTask, sawMilestone, sawOtherwise bool
	for _, route := range verify.Routes["verify-route"] {
		switch {
		case route.When == `state.next_action.kind == "verify_task"`:
			if route.To != "task-checks" {
				t.Fatalf("verify_task to=%s, want task-checks", route.To)
			}
			sawTask = true
		case route.When == `state.next_action.kind == "validate_milestone"`:
			if route.To != "milestone-checks" {
				t.Fatalf("validate_milestone to=%s, want milestone-checks", route.To)
			}
			sawMilestone = true
		case route.Otherwise:
			if route.To != graph.NodeEnd {
				t.Fatalf("otherwise to=%s, want END", route.To)
			}
			sawOtherwise = true
		}
	}
	if !sawTask || !sawMilestone || !sawOtherwise {
		t.Fatal("verify-route missing expected destinations")
	}
	for _, edge := range verify.Edges {
		if edge.From == "verify-status" && (edge.To == "task-checks" || edge.To == "milestone-checks") {
			t.Fatal("verify-status must not edge to a checks node")
		}
	}

	execute, err := graph.LoadFile(loaded.Workflows["execute"])
	if err != nil {
		t.Fatal(err)
	}
	foundLoopToEnd := false
	for _, edge := range execute.Edges {
		if edge.From == "task-loop" && edge.To == graph.NodeEnd {
			foundLoopToEnd = true
			break
		}
	}
	if !foundLoopToEnd {
		t.Fatal("execute must edge task-loop to END")
	}
	for _, name := range []string{"executor", "verifier"} {
		for _, toolName := range loaded.Agents[name].Tools {
			switch toolName {
			case "lifecycle.checks", "lifecycle.verify", "lifecycle.loop", "lifecycle.task":
				t.Fatalf("agent %s exposes lifecycle tool %s", name, toolName)
			}
		}
	}
}

func assertOutputOmitsFields(t *testing.T, node graph.Node, envelope string, fields ...string) {
	t.Helper()
	if node.Output == nil {
		t.Fatalf("node %s has no output schema", node.ID)
	}
	topProperties, ok := node.Output.Schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("node %s has invalid top-level properties", node.ID)
	}
	envelopeSchema, ok := topProperties[envelope].(map[string]any)
	if !ok {
		t.Fatalf("node %s has no %s schema", node.ID, envelope)
	}
	properties, ok := envelopeSchema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("node %s has invalid %s properties", node.ID, envelope)
	}
	requiredFields, ok := envelopeSchema["required"].([]any)
	if !ok {
		t.Fatalf("node %s has invalid %s required fields", node.ID, envelope)
	}
	for _, field := range fields {
		if _, ok := properties[field]; ok {
			t.Errorf("node %s model output includes authoritative field %s", node.ID, field)
		}
		for _, required := range requiredFields {
			if required == field {
				t.Errorf("node %s model output requires authoritative field %s", node.ID, field)
			}
		}
	}
}

func TestPrimeDirectiveChecksYAML(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test path")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "packs", "prime-directive", "checks.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Checks *[]any `yaml:"checks"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Checks == nil {
		t.Fatal("checks key missing")
	}
	if len(*doc.Checks) != 6 {
		t.Fatalf("checks len=%d want 6", len(*doc.Checks))
	}
	want := []struct {
		id    string
		argv  []string
		stage string
		hosts []string
	}{
		{id: "gofmt", argv: []string{"make", "check-format"}, stage: "both"},
		{id: "vet", argv: []string{"go", "vet", "./..."}, stage: "both"},
		{id: "test", argv: []string{"go", "test", "-count=1", "./..."}, stage: "verify"},
		{id: "govulncheck", argv: []string{"govulncheck", "./..."}, stage: "verify", hosts: []string{"vuln.go.dev"}},
		{id: "review", argv: []string{"staticcheck", "./..."}, stage: "verify"},
		{id: "gosec", argv: []string{"gosec", "./..."}, stage: "verify"},
	}
	forbidden := map[string]struct{}{
		"-format": {}, "-json": {}, "-no-fail": {}, "-ai-": {}, "-race": {},
	}
	for i, row := range want {
		got, ok := (*doc.Checks)[i].(map[string]any)
		if !ok {
			t.Fatalf("checks[%d] type=%T want map", i, (*doc.Checks)[i])
		}
		if got["id"] != row.id {
			t.Fatalf("checks[%d].id=%v want %s", i, got["id"], row.id)
		}
		if got["stage"] != row.stage {
			t.Fatalf("checks[%d].stage=%v want %s", i, got["stage"], row.stage)
		}
		rawArgv, ok := got["argv"].([]any)
		if !ok {
			t.Fatalf("checks[%d].argv type=%T want []any", i, got["argv"])
		}
		argv := make([]string, len(rawArgv))
		for j, tok := range rawArgv {
			s, ok := tok.(string)
			if !ok {
				t.Fatalf("checks[%d].argv[%d] type=%T want string", i, j, tok)
			}
			if _, bad := forbidden[s]; bad {
				t.Fatalf("checks[%d].argv contains forbidden token %q", i, s)
			}
			argv[j] = s
		}
		if !slices.Equal(argv, row.argv) {
			t.Fatalf("checks[%d].argv=%v want %v", i, argv, row.argv)
		}
		if row.hosts == nil {
			if _, present := got["hosts"]; present {
				t.Fatalf("checks[%d] has hosts key want omitted", i)
			}
			continue
		}
		rawHosts, ok := got["hosts"].([]any)
		if !ok {
			t.Fatalf("checks[%d].hosts type=%T want []any", i, got["hosts"])
		}
		hosts := make([]string, len(rawHosts))
		for j, tok := range rawHosts {
			s, ok := tok.(string)
			if !ok {
				t.Fatalf("checks[%d].hosts[%d] type=%T want string", i, j, tok)
			}
			hosts[j] = s
		}
		if !slices.Equal(hosts, row.hosts) {
			t.Fatalf("checks[%d].hosts=%v want %v", i, hosts, row.hosts)
		}
	}
}

func loadPrimeDirectivePack(t *testing.T) (*Registry, *Pack) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test path")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "packs")
	registry, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, loaded := range registry.Packs() {
		if loaded.Manifest.ID == "prime-directive" {
			return registry, loaded
		}
	}
	t.Fatal("Prime Directive pack was not loaded")
	return nil, nil
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDirectiveToolsMatchFrozenRoles(t *testing.T) {
	_, loaded := loadPrimeDirectivePack(t)
	for _, role := range []string{"executor", "verifier"} {
		ag := loaded.Agents[role]
		for _, tool := range append(slices.Clone(ag.Tools), loaded.Policies[role].Tools.Allow...) {
			switch tool {
			case "files.write", "files.patch", "code.format", "code.diagnose":
				if role == "verifier" {
					t.Fatal(tool)
				}
			case "lifecycle.task", "lifecycle.loop", "lifecycle.checks", "lifecycle.verify", "lifecycle.milestone":
			default:
				t.Fatalf("unexpected %s tool %s", role, tool)
			}
		}
	}
	verify, err := graph.LoadFile(loaded.Workflows["verify"])
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"task-verify", "milestone-validate"} {
		if strings.Contains(verify.Nodes[id].Prompt, "state.next_action") {
			t.Fatal("raw status in verifier prompt")
		}
	}
}
