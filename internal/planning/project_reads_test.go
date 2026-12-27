package planning

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestCanonicalQuestionAndBriefReads(t *testing.T) {
	s := openTestService(t)
	var api API = s
	ctx := context.Background()

	brief, err := api.CurrentBrief(ctx)
	if err != nil || brief != nil {
		t.Fatalf("brief before save=%+v err=%v", brief, err)
	}
	p, err := api.StartProject(ctx, StartProjectInput{Name: "Reads"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := api.AddQuestion(ctx, QuestionInput{Prompt: "First?"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := api.AddQuestion(ctx, QuestionInput{Prompt: "Second?"})
	if err != nil {
		t.Fatal(err)
	}
	first, err = api.AnswerQuestion(ctx, AnswerInput{QuestionID: first.ID, Answer: "Yes"})
	if err != nil {
		t.Fatal(err)
	}
	questions, err := api.ListQuestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(questions) != 2 || questions[0].ID != first.ID || questions[1].ID != second.ID {
		t.Fatalf("questions=%+v", questions)
	}
	if questions[0].ProjectID != p.ID || questions[0].Answer != "Yes" || questions[0].Answered == nil || questions[0].CreatedAt.IsZero() {
		t.Fatalf("first question=%+v", questions[0])
	}
	if _, err = api.AnswerQuestion(ctx, AnswerInput{QuestionID: second.ID, Answer: "No"}); err != nil {
		t.Fatal(err)
	}
	firstBrief, err := api.SaveBrief(ctx, BriefInput{Body: "First brief"})
	if err != nil {
		t.Fatal(err)
	}
	secondBrief, err := api.SaveBrief(ctx, BriefInput{Body: "Current brief"})
	if err != nil {
		t.Fatal(err)
	}
	brief, err = api.CurrentBrief(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if brief == nil || brief.ID != secondBrief.ID || brief.ID == firstBrief.ID || brief.Version != 2 || brief.Body != "Current brief" {
		t.Fatalf("current brief=%+v", brief)
	}
}

func TestListResearchScopeOrderingAndDecodeErrors(t *testing.T) {
	s := openTestService(t)
	var api API = s
	ctx := context.Background()
	p, err := api.StartProject(ctx, StartProjectInput{Name: "Research reads"})
	if err != nil {
		t.Fatal(err)
	}
	created := timestamp(time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC))
	later := timestamp(time.Date(2026, 8, 28, 12, 1, 0, 0, time.UTC))
	insert := func(id string, milestoneID any, sources, at string) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, `INSERT INTO research_reports(id,project_id,milestone_id,scope,summary,sources_json,complete,created_at) VALUES(?,?,?,?,?,?,?,?)`, id, p.ID, milestoneID, "scope", id, sources, true, at); err != nil {
			t.Fatal(err)
		}
	}
	insert("project-z", nil, `[{"uri":"https://z.example"}]`, created)
	insert("project-a", nil, `[{"uri":"https://a.example"}]`, created)
	insert("project-later", nil, `[]`, later)
	insert("empty-string", "", `[]`, created)
	insert("milestone-z", "milestone-1", `[]`, created)
	insert("milestone-a", "milestone-1", `[]`, created)
	insert("other-milestone", "milestone-2", `[]`, created)

	projectReports, err := api.ListResearch(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := reportIDs(projectReports); got != "project-a,project-z,project-later" {
		t.Fatalf("project research order=%s", got)
	}
	if projectReports[0].MilestoneID != "" || len(projectReports[0].Sources) != 1 || projectReports[0].Sources[0].URI != "https://a.example" || projectReports[0].CreatedAt.IsZero() {
		t.Fatalf("project report=%+v", projectReports[0])
	}
	milestoneReports, err := api.ListResearch(ctx, "milestone-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := reportIDs(milestoneReports); got != "milestone-a,milestone-z" {
		t.Fatalf("milestone research order=%s", got)
	}
	empty, err := api.ListResearch(ctx, "missing")
	if err != nil || len(empty) != 0 {
		t.Fatalf("missing milestone reports=%+v err=%v", empty, err)
	}

	insert("broken", "broken-milestone", `{`, created)
	_, err = api.ListResearch(ctx, "broken-milestone")
	var syntaxError *json.SyntaxError
	if !errors.As(err, &syntaxError) {
		t.Fatalf("decode error=%v, want json.SyntaxError", err)
	}
}

func reportIDs(reports []ResearchReport) string {
	if len(reports) == 0 {
		return ""
	}
	ids := reports[0].ID
	for _, report := range reports[1:] {
		ids += "," + report.ID
	}
	return ids
}
