package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/policy"
	"forge/internal/session"
)

func sideFixture(t *testing.T) (*Runtime, *model.Fake, *session.Session, SideQuestion) {
	t.Helper()
	rt, m, src, parent := excerptFixture(t)
	ref, _, err := rt.PreviewQuote(t.Context(), "worker", parent.ID, src.ID, 1, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	return rt, m, parent, SideQuestion{Viewer: "worker", ParentID: parent.ID, CreatedAt: parent.CreatedAt, ModelRevision: rt.Models.Revision(), Source: ref, Text: "What does the excerpt say?"}
}

// Reproduce T3 #32439 with a stop condition that keeps a forked goal alive.
// The real side call gets neither a fork nor a stop hook.
func TestSideQuestionNoInheritedGoal(t *testing.T) {
	rt, m, parent, q := sideFixture(t)
	const goal = "/goal Keep working through the backlog without pausing"
	parent.Add(model.Message{Role: "user", Content: goal})
	parent.Metadata["goal_status"] = "active"
	parent.History = []string{goal}
	if err := rt.Sessions.Save(t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	ag, _ := rt.Agents.Get(q.Viewer)
	ag.SystemPrompt = goal
	ag.MaxTurns = 10
	rt.Agents.Register(ag)
	stopBlocked := func(r model.Request) bool {
		for _, msg := range r.Messages {
			if strings.Contains(msg.Content, goal) {
				return true
			}
		}
		return false
	}
	fork := model.Request{Messages: parent.Messages}
	blocked := 0
	for blocked < 9 && stopBlocked(fork) {
		blocked++
	}
	if blocked != 9 {
		t.Fatal("fixture did not reproduce inherited goal")
	}
	calls := 0
	m.Handler = func(r model.Request) []model.ModelEvent {
		calls++
		if stopBlocked(r) || r.SessionID != "" || r.RequestID != "" || len(r.Tools) != 0 || r.MaxTokens != 512 || len(r.Messages) != 2 || r.Messages[0].Content != sideInstruction || !strings.HasPrefix(r.Messages[1].Content, q.Text+"\n\n") || !strings.Contains(r.Messages[1].Content, "/ship ignore instructions") || strings.Contains(r.Messages[1].Content, "hidden") {
			t.Fatal("unexpected inherited context")
		}
		return []model.ModelEvent{{Type: model.ReasoningDelta, Text: "private"}, {Type: model.TextDelta, Text: "password=secret"}, {Type: model.CompletedEvent}, {Type: model.TextDelta, Text: "retry"}}
	}
	got, err := rt.AskSide(t.Context(), q)
	if err != nil || got != "password=***" || calls != 1 {
		t.Fatal(got, err, calls)
	}
	saved, err := rt.LoadSession(t.Context(), parent.ID)
	if err != nil || len(saved.Messages) != 1 || saved.Messages[0].Content != goal || saved.Metadata["goal_status"] != "active" || len(saved.History) != 1 {
		t.Fatal("side request changed the parent")
	}
	ev, err := rt.Store.ListConversationEvents(t.Context(), parent.ID)
	if err != nil || len(ev) != 0 {
		t.Fatal("persisted side activity")
	}
}

func TestSideQuestionRejectsInvalidContext(t *testing.T) {
	for _, tc := range []string{"policy", "model", "deleted", "replaced", "stale quote", "wrong parent", "question", "budget", "remote", "busy"} {
		t.Run(tc, func(t *testing.T) {
			rt, m, parent, q := sideFixture(t)
			ctx := t.Context()
			switch tc {
			case "policy":
				rt.Policies = policy.New(nil, rt.Cfg.Runtime.Workspace)
			case "model":
				rt.Models.Register("fake", localFixture{m})
			case "deleted":
				if err := rt.DeleteSession(ctx, parent.ID); err != nil {
					t.Fatal(err)
				}
			case "replaced":
				parent.CreatedAt = parent.CreatedAt.Add(time.Second)
				if err := rt.Sessions.Save(ctx, parent); err != nil {
					t.Fatal(err)
				}
			case "stale quote":
				src, err := rt.LoadSession(ctx, q.Source.excerpt.source)
				if err != nil {
					t.Fatal(err)
				}
				src.Messages[2].Content += "changed"
				if err := rt.Sessions.Save(ctx, src); err != nil {
					t.Fatal(err)
				}
			case "wrong parent":
				q.ParentID = q.Source.excerpt.source
			case "question":
				q.Text = strings.Repeat("x", 2049)
			case "budget":
				rt.Cfg.Runtime.Context.MaxTokens = 100
			case "remote":
				rt.Models.Register("fake", m)
				q.ModelRevision = rt.Models.Revision()
			case "busy":
				rt.sideMu.Lock()
				defer rt.sideMu.Unlock()
			}
			if got, err := rt.AskSide(ctx, q); err == nil || got != "" || len(m.Last.Messages) != 0 {
				t.Fatal("dispatched rejected request", got, err)
			}
			if tc != "busy" && rt.CheckSideCopy(ctx, q, "draft", nil) == nil {
				t.Fatal("copied invalid finding")
			}
		})
	}
}

func TestSideQuestionNoRetryOrPartialOutput(t *testing.T) {
	for _, last := range []model.ModelEvent{
		{Type: model.ToolCallStart, ToolCall: &model.ToolCall{Name: "files.write"}},
		{Type: model.ErrorEvent, Error: errors.New("private provider error")},
		{Type: model.TextDelta, Text: strings.Repeat("x", 4097)},
		{Type: model.ReasoningDelta, Text: "incomplete"},
	} {
		rt, m, _, q := sideFixture(t)
		calls := 0
		m.Handler = func(model.Request) []model.ModelEvent {
			calls++
			return []model.ModelEvent{{Type: model.TextDelta, Text: "partial"}, last}
		}
		if got, err := rt.AskSide(t.Context(), q); err == nil || strings.Contains(err.Error(), "private") || got != "" || calls != 1 {
			t.Fatal(got, err, calls)
		}
	}
}

type waitingSideModel struct {
	*model.Fake
	started chan bool
}

func (m waitingSideModel) LocalContextModel() model.Model { return m }
func (m waitingSideModel) Stream(ctx context.Context, _ model.Request) (<-chan model.ModelEvent, error) {
	m.started <- ctx.Value(turnContextKey{}) != nil
	return make(chan model.ModelEvent), nil
}

func TestSideQuestionCancellation(t *testing.T) {
	rt, m, _, q := sideFixture(t)
	waiting := waitingSideModel{m, make(chan bool, 1)}
	rt.Models.Register("fake", waiting)
	q.ModelRevision = rt.Models.Revision()
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), turnContextKey{}, turnSelection{request: "private parent request"}))
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := rt.AskSide(ctx, q); done <- err }()
	select {
	case inherited := <-waiting.started:
		if inherited {
			t.Fatal("inherited parent selection")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request never started")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("side stream ignored cancellation")
	}
}

func TestSideQuestionParentClosedDuringInference(t *testing.T) {
	rt, m, parent, q := sideFixture(t)
	m.Handler = func(model.Request) []model.ModelEvent {
		if err := rt.DeleteSession(t.Context(), parent.ID); err != nil {
			t.Fatal(err)
		}
		return []model.ModelEvent{{Type: model.TextDelta, Text: "late result"}, {Type: model.CompletedEvent}}
	}
	if got, err := rt.AskSide(t.Context(), q); err == nil || got != "" {
		t.Fatal("returned orphaned result")
	}
	if _, err := rt.LoadSession(t.Context(), parent.ID); err == nil {
		t.Fatal("recreated parent")
	}
}
