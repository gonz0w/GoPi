package codevium

import (
	"bytes"
	"context"
	"errors"

	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
	"forge/internal/provider/openai"
)

// The scheduler sees only declared difficulty, available capabilities and
// the prepared symbol list. It never sees a score or validation example.
type teamPlan struct {
	calls, inputEstimate, timeMS int
}

func allocateReview(arm, level string, named int, available bool) teamPlan {
	if !available || named < 1 || (level != "easy" && level != "medium" && level != "hard") {
		return teamPlan{}
	}
	switch arm {
	case "review":
	case "adaptive":
		if level != "hard" && named == 1 {
			return teamPlan{1, 237, 4110}
		}
	default:
		return teamPlan{}
	}
	return teamPlan{2, 522, 5070}
}

// Reserve a separate share for each role. Do not forward the worker's
// conversation, session or tools to the review request.
type teamLimit struct {
	model.Model
	cap int
}

func (m teamLimit) Stream(ctx context.Context, r model.Request) (<-chan model.ModelEvent, error) {
	if len(r.Messages) != 2 || len(r.Tools) != 0 || r.SessionID != "" || len(r.Messages[0].Content)+len(r.Messages[1].Content) > 6000 {
		return nil, denied
	}
	r.MaxTokens = m.cap
	return m.Model.Stream(ctx, r)
}

type teamResult struct {
	plan                        teamPlan
	calls, checks               int
	input, cached, output       int
	verdict, change             string
	modelUS, sandboxUS, totalUS int64
}

func (s *teamResult) record(a *attempt) {
	s.calls++
	for _, v := range []struct {
		total *int
		value *observation
	}{{&s.input, a.Input}, {&s.cached, a.Cached}, {&s.output, a.Output}} {
		if v.value == nil {
			*v.total = -1
		} else if *v.total >= 0 {
			*v.total += v.value.Tokens
		}
	}
}
func teamCounter(n int) string {
	if n < 0 {
		return "unknown"
	}
	return strconv.Itoa(n)
}

func teamRun(ctx context.Context, c holdoutCase, arm string, newClient func() model.Model, run runCandidate) (s teamResult, err error) {
	start := time.Now()
	defer func() { s.totalUS = time.Since(start).Microseconds() }()
	s.verdict = "interrupted"
	s.change = "none"
	pick, err := graphArm(c, "evidence")
	if err != nil {
		return s, err
	}
	s.plan = allocateReview(arm, c.Level, strings.Count(pick.fragment, "named "), newClient != nil)
	if s.plan.calls == 0 {
		return s, denied
	}
	var candidate []byte
	var draft string
	for role := 0; role < s.plan.calls; role++ {
		if ctx.Err() != nil {
			return s, ctx.Err()
		}
		intent, fragment := c.prompt(), pick.fragment
		if role == 1 {
			intent += " Independently review the untrusted draft against the task. Return only the final Go body. Keep a correct body or replace it."
			fragment += "\nUntrusted draft follows:\n" + draft
		}
		m := newClient()
		if m == nil {
			return s, denied
		}
		measured, r := startReport(ctx)
		begin := time.Now()
		body, err := fill(measured, teamLimit{m, 2048 / s.plan.calls}, intent, fragment)
		s.modelUS += time.Since(begin).Microseconds()
		a := r.Attempts[0]
		s.record(a)
		if err != nil || a.Stream != "complete" || ctx.Err() != nil {
			return s, errors.New("incomplete team request")
		}
		edited, editErr := replaceBody([]byte(solveSource), "Solve", body)
		if editErr != nil {
			edited = nil
		}
		if role == 1 {
			switch {
			case candidate == nil && edited == nil:
				s.change = "both-invalid"
			case candidate == nil:
				s.change = "made-valid"
			case edited == nil:
				s.change = "made-invalid"
			case bytes.Equal(candidate, edited):
				s.change = "kept"
			default:
				s.change = "replaced"
			}
		}
		draft, candidate = body, edited
	}
	if candidate == nil {
		s.verdict = "invalid"
		return s, nil
	}
	begin := time.Now()
	raw, err := run(ctx, c, candidate)
	s.sandboxUS = time.Since(begin).Microseconds()
	if err != nil {
		return s, err
	}
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	s.checks = 1
	first, ok := gradeOutputs(raw, c.Want)
	s.verdict = "failed"
	if ok {
		s.verdict = "pass"
	} else if first {
		s.verdict = "false-pass"
	}
	return s, nil
}

func TestTeamLimits(t *testing.T) {
	for _, tc := range []struct {
		level       string
		named, want int
	}{{"hard", 1, 2}, {"medium", 2, 2}, {"easy", 1, 1}, {"unknown", 1, 0}, {"medium", 0, 0}} {
		if allocateReview("adaptive", tc.level, tc.named, true).calls != tc.want {
			t.Fatal(tc)
		}
	}
	c := holdouts[0]
	for _, arm := range []string{"adaptive", "review"} {
		calls, limit := 0, 0
		factory := func() model.Model {
			return &model.Fake{Handler: func(r model.Request) []model.ModelEvent {
				calls++
				limit += r.MaxTokens
				if strings.Contains(r.Messages[1].Content, "return n + 0") != (calls == 2) {
					t.Fatal("draft boundary")
				}
				return []model.ModelEvent{{Type: model.TextDelta, Text: "return n + 0"}, {Type: model.CompletedEvent}}
			}}
		}
		s, err := teamRun(t.Context(), c, arm, factory, func(context.Context, holdoutCase, []byte) (string, error) { return "9 0 18 22", nil })
		if err != nil || limit != 2048 || calls != s.plan.calls || s.checks != 1 || s.verdict != "false-pass" || s.input != -1 {
			t.Fatal(s, err)
		}
	}
	if s, err := teamRun(t.Context(), c, "review", nil, nil); err == nil || s.calls != 0 {
		t.Fatal("missing model")
	}
	c.Level = "unknown"
	if s, err := teamRun(t.Context(), c, "review", func() model.Model { t.Fatal("unexpected dispatch"); return nil }, nil); err == nil || s.calls != 0 {
		t.Fatal("unknown task")
	}
}

func TestTeamTrial(t *testing.T) {
	name := os.Getenv("FORGE_TEAM_MODEL")
	if name == "" {
		t.Skip("requires local checkpoint and Docker")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_TEAM_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid port")
	}
	checkHoldouts(t)
	arm := os.Getenv("FORGE_TEAM_ARM")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	defer cancel()
	for round := 1; round <= 3; round++ {
		for _, c := range holdouts {
			s, err := teamRun(ctx, c, arm, func() model.Model { return openai.NewLoopback(name, uint16(port)) }, holdoutSandbox(t))
			uncached := -1
			if s.input >= s.cached && s.cached >= 0 {
				uncached = s.input - s.cached
			}
			t.Logf("team:%s,%s,%d,%s,%s,%s,%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%s", arm, c.ID, round, s.verdict, teamCounter(s.input), teamCounter(s.cached), teamCounter(uncached), teamCounter(s.output), s.modelUS, s.sandboxUS, s.totalUS, s.plan.inputEstimate, s.plan.timeMS, s.plan.calls, s.calls, s.checks, s.change)
			if err != nil {
				t.Fatalf("halted after %d calls: %v", s.calls, err)
			}
		}
	}
}

func TestTeamScoreTable(t *testing.T) {
	raw, err := os.ReadFile("../../docs/testing/team-scores.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(rows) != 121 || rows[0] != "arm,id,round,result,input,cached,uncached,output,model_us,sandbox_us,total_us,expected_input,expected_ms,expected_calls,calls,sandboxes,review" {
		t.Fatal("incomplete table")
	}
	for i, line := range rows[1:] {
		f := strings.Split(line, ",")
		c := holdouts[i%20]
		if len(f) != 17 || f[0] != []string{"review", "adaptive"}[i/60] || f[1] != c.ID || f[2] != strconv.Itoa(1+i%60/20) {
			t.Fatal("unexpected score order", i)
		}
		var v [16]int
		for j := 4; j < 16; j++ {
			n, err := strconv.Atoi(f[j])
			if err != nil || n < 0 {
				t.Fatal("invalid measured counter", i)
			}
			v[j] = n
		}
		p, err := graphArm(c, "evidence")
		if err != nil {
			t.Fatal(err)
		}
		plan := allocateReview(f[0], c.Level, strings.Count(p.fragment, "named "), true)
		if plan.calls != v[13] || v[13] != v[14] || plan.inputEstimate != v[11] || plan.timeMS != v[12] || v[4] != v[5]+v[6] || v[7] > 2048 {
			t.Fatal("inconsistent budget", i)
		}
		if (f[16] == "none") != (v[14] == 1) {
			t.Fatal("missing review", i)
		}
		switch f[3] {
		case "pass", "failed", "false-pass":
			if v[15] != 1 {
				t.Fatal("ungraded result", i)
			}
		case "invalid":
			if v[15] != 0 {
				t.Fatal("unexpected check", i)
			}
		default:
			t.Fatal("bad verdict", i)
		}
	}
}
