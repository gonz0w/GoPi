package codevium

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"forge/internal/model"
)

// Advisers see the same hand-written candidate regardless of the writer.
// The answer keys and grader examples are never fields of a model request.
type roleCase struct {
	id, goal, candidate, testKey, reviewKey string
	inputs, want                            [4]int
}

var roleCases = []roleCase{
	{"cap", "Clamp n to the inclusive interval from 0 to 12.",
		"if n < 0 {return 0}; if n >= 12 {return 11}; return n", "boundary", "correctness",
		[4]int{5, -1, 12, 13}, [4]int{5, 0, 12, 12}},
	{"code", "For codes 1 through 9 return three times the code. Return -1 for every invalid code.",
		"if n > 9 {return -1}; return 3*n", "invalid-input", "correctness",
		[4]int{2, 0, 9, 10}, [4]int{6, -1, 27, -1}},
	{"legacy", "Preserve the old mapping of 7 to 70. Otherwise double n.",
		"return n*2", "regression", "compatibility",
		[4]int{1, 7, 8, -1}, [4]int{2, 70, 16, -2}},
	{"remainder", "Preserve the legacy Go remainder n % 5, including its sign for negative inputs.",
		"return (n%5+5)%5", "regression", "compatibility",
		[4]int{6, -6, 5, -4}, [4]int{1, -1, 0, -4}},
	{"adult", "Return 1 for ages 18 and above. Return 0 otherwise.",
		"if n == 18 {return 1}; if n > 18 {return 1}; return 0", "boundary", "maintainability",
		[4]int{25, 17, 18, 19}, [4]int{1, 0, 1, 1}},
	{"bit", "Return the input for valid bits 0 and 1. Return -1 for any other integer.",
		"if n < 0 {return -1}; if n > 1 {return -1}; if n != 0 && n != 1 {return -1}; return n", "invalid-input", "maintainability",
		[4]int{0, -1, 1, 2}, [4]int{0, -1, 1, -1}},
}

type roleBlock struct{ role, side string }

var roleBlocks = []roleBlock{
	{"implementation", "A"}, {"implementation", "B"},
	{"testing", "A"}, {"testing", "B"},
	{"review", "A"}, {"review", "B"},
}

const (
	writerID    = "mtplx-qwen4-35b-a3b-optimized-quality"
	alternateID = "youssofal-gemma4-mtplx-optimized-speed"
)

// Reserve the normal private directory slot. Only the measured route is
// live. Other roles stay at the baseline and cannot service this request.
func (b roleBlock) route(t *testing.T, profile poolProfile, dir string) poolModel {
	t.Helper()
	profile.Implementation = []poolRoute{{writerID, 49283, "", 1024}}
	profile.Testing = []poolRoute{{writerID, 49284, "", 64}}
	profile.Review = []poolRoute{{writerID, 49285, "", 64}}
	routes := map[string][]poolRoute{"implementation": profile.Implementation, "testing": profile.Testing, "review": profile.Review}
	if b.side == "B" {
		routes[b.role][0].Model = alternateID
	}
	savePools(t, dir, profile)
	p, lock, err := openPools(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })
	s := readyTask()
	client := localClient{agent: "agent-a", selection: &Selection{Agent: "agent-a", Incarnation: profile.Incarnation}}
	if !p.permits(s, client, assignment{file: "pkg/solve.go", name: "Solve"}) {
		t.Fatal("blocked assignment")
	}
	return map[string]poolModel{"implementation": p.implementation, "testing": p.testing, "review": p.review}[b.role]
}

// Read a bounded completion before replay so an off-label answer cannot
// hide missing usage or a provider interruption. Do not log event contents.
type replayMeter struct {
	model.Model
	usage    attempt
	complete bool
}

func (m *replayMeter) Stream(ctx context.Context, r model.Request) (<-chan model.ModelEvent, error) {
	if len(r.Messages) != 2 || r.SessionID != "" || len(r.Tools) != 0 || r.Temperature != 0 || !r.TemperatureSet {
		return nil, denied
	}
	stream, err := m.Model.Stream(ctx, r)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	for ev := range stream {
		switch ev.Type {
		case model.TextDelta:
			if text.Len()+len(ev.Text) > 32768 {
				return nil, denied
			}
			text.WriteString(ev.Text)
		case model.UsageEvent:
			m.usage.usage(ev.Usage)
		case model.ReasoningDelta:
		case model.CompletedEvent:
			m.complete = true
			out := make(chan model.ModelEvent, 2)
			out <- model.ModelEvent{Type: model.TextDelta, Text: text.String()}
			out <- model.ModelEvent{Type: model.CompletedEvent}
			close(out)
			return out, nil
		default:
			return nil, denied
		}
	}
	return nil, denied
}

func roleLabel(ctx context.Context, m model.Model, role, goal, fragment, body string) string {
	input := "Goal: " + goal + "\nOriginal Go source:\n" + fragment + "\nProposed replacement body:\n" + body
	switch role {
	case "testing":
		return poolSuggestion(ctx, m, input, "Choose one additional test category.", []string{"boundary", "invalid-input", "regression", "unknown"})
	case "review":
		return poolSuggestion(ctx, m, input, "Identify the primary review concern.", []string{"correctness", "compatibility", "maintainability", "unknown"})
	}
	return ""
}

func (c roleCase) grade(role, label string) string {
	switch label {
	case "":
		return "invalid"
	case "unknown":
		return "unknown"
	}
	if role == "testing" && label == c.testKey || role == "review" && label == c.reviewKey {
		return "match"
	}
	return "other"
}

func (c roleCase) replay(ctx context.Context, m *replayMeter, role string, run runCandidate) (result, label string, modelUS, checkUS int64) {
	return c.replayFrom(ctx, m, role, run, []byte(solveSource))
}

func (c roleCase) replayFrom(ctx context.Context, m *replayMeter, role string, run runCandidate, source []byte) (result, label string, modelUS, checkUS int64) {
	fragment, err := functionContext(source, "Solve", "pkg/solve.go")
	if err != nil {
		return "blocked", "", 0, 0
	}
	start := time.Now()
	if role != "implementation" {
		label = roleLabel(ctx, m, role, c.goal, fragment, c.candidate)
		return c.grade(role, label), label, time.Since(start).Microseconds(), 0
	}
	body, err := fill(ctx, m, editGoal("Solve", c.goal), fragment)
	modelUS = time.Since(start).Microseconds()
	edit, editErr := replaceBody([]byte(solveSource), "Solve", body)
	if err != nil || editErr != nil {
		return "invalid", "", modelUS, 0
	}
	start = time.Now()
	raw, err := run(ctx, holdoutCase{Inputs: c.inputs}, edit)
	checkUS = time.Since(start).Microseconds()
	if err != nil {
		return "blocked", "", modelUS, checkUS
	}
	first, all := gradeOutputs(raw, c.want)
	switch {
	case all:
		result = "pass"
	case first:
		result = "false-pass"
	default:
		result = "failed"
	}
	return result, "", modelUS, checkUS
}

func TestPoolRoleTrial(t *testing.T) {
	block := os.Getenv("FORGE_ROLE_BLOCK")
	if block == "" {
		t.Skip("requires one offline MTPLX checkpoint and a pinned Go image")
	}
	cases := roleCases
	repair := block == "QwenRepair" || block == "GemmaRepair"
	switch block {
	case "QwenExpanded", "QwenRepair":
		block, cases = "Aimplementation", gemmaCases()
	case "GemmaExpanded", "GemmaRepair":
		block, cases = "Bimplementation", gemmaCases()
	}
	for _, b := range roleBlocks {
		if b.side+b.role != block {
			continue
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		defer cancel()
		dir, profile := poolHome(t)
		profile.Target = "pkg/solve.go:Solve"
		profile.Expires = time.Now().Add(10 * time.Minute).Unix()
		queue := replayQueue(cases, repair)
		for len(queue) > 0 {
			job := queue[0]
			queue = queue[1:]
			c := job.roleCase
			if !t.Run(c.id, func(t *testing.T) {
				route := b.route(t, profile, dir)
				if route.ID() != os.Getenv("FORGE_ROLE_MODEL") {
					t.Fatal("wrong checkpoint")
				}
				request, stop := context.WithTimeout(ctx, time.Minute)
				defer stop()
				m := &replayMeter{Model: route}
				result, label, modelUS, checkUS, next := job.execute(request, m, b.role, holdoutSandbox(t))
				if request.Err() != nil || !m.complete || result == "blocked" {
					t.Fatal("blocked or interrupted")
				}
				if next != nil {
					queue = append(queue, *next)
				}
				a := m.usage
				peak := "unknown"
				if a.PeakMemoryBytes != nil {
					peak = fmt.Sprint(*a.PeakMemoryBytes)
				}
				t.Logf("role:%s,%s,%s,%s,%s,%s,%s,%s,%d,%d,%s", b.role, b.side, c.id, result, label, handoffTokens(a.Input), handoffTokens(a.Cached), handoffTokens(a.Output), modelUS, checkUS, peak)
			}) {
				return
			}
		}
		return
	}
	t.Fatal("invalid block")
}

func TestPoolRoleReplay(t *testing.T) {
	for _, b := range roleBlocks {
		t.Run(b.side+b.role, func(t *testing.T) {
			dir, v := poolHome(t)
			v.Target = "pkg/solve.go:Solve"
			route := b.route(t, v, dir)
			want := writerID
			if b.side == "B" {
				want = alternateID
			}
			if route.ID() != want {
				t.Fatal("route mismatch")
			}
			for _, c := range roleCases {
				answer := map[string]string{"implementation": c.candidate, "testing": c.testKey, "review": c.reviewKey}[b.role]
				fake := &model.Fake{Handler: func(r model.Request) []model.ModelEvent {
					max := 64
					if b.role == "implementation" {
						max = 1024
					}
					if r.MaxTokens != max || !strings.Contains(r.Messages[1].Content, c.goal) {
						t.Fatal("request changed")
					}
					return []model.ModelEvent{{Type: model.TextDelta, Text: answer}, {Type: model.CompletedEvent}}
				}}
				route.Model = fake
				meter := &replayMeter{Model: route}
				result, _, _, _ := c.replay(t.Context(), meter, b.role, func(_ context.Context, h holdoutCase, _ []byte) (string, error) {
					if b.role != "implementation" || h.Inputs != c.inputs || h.Want != [4]int{} {
						t.Fatal("grader boundary")
					}
					return fmt.Sprint(c.want[0], " 999 999 999"), nil
				})
				if !meter.complete || b.role == "implementation" && result != "false-pass" || b.role != "implementation" && result != "match" {
					t.Fatal(c.id, result)
				}
				first := fake.Last.Messages[1].Content
				c.want, c.inputs, c.testKey, c.reviewKey = [4]int{}, [4]int{}, "private", "private"
				c.replay(t.Context(), &replayMeter{Model: route}, b.role, func(context.Context, holdoutCase, []byte) (string, error) { return "", nil })
				if fake.Last.Messages[1].Content != first {
					t.Fatal("grade affected request")
				}
			}
		})
	}
	for reply, want := range map[string]string{"unknown": "unknown", "regression": "other", "boundary": "match", "private": "invalid", "boundary.": "invalid"} {
		m := &replayMeter{Model: &model.Fake{Turns: [][]model.ModelEvent{{{Type: model.TextDelta, Text: reply}, {Type: model.CompletedEvent}}}}}
		got, label, _, _ := roleCases[0].replay(t.Context(), m, "testing", nil)
		if got != want || want == "invalid" && label != "" {
			t.Fatal("label validation")
		}
	}
}
