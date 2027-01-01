package codevium

import (
	"context"
	"strings"
	"testing"

	"forge/internal/model"
)

// Corrections follow the entire initial block. The previous edit stays
// in memory and only the same implementation route receives it.
type replayJob struct {
	roleCase
	source      []byte
	allowRepair bool
}

func replayQueue(cases []roleCase, repair bool) []replayJob {
	jobs := make([]replayJob, len(cases))
	for i, c := range cases {
		jobs[i] = replayJob{c, []byte(solveSource), repair}
	}
	return jobs
}

func (j replayJob) execute(ctx context.Context, m *replayMeter, role string, run runCandidate) (string, string, int64, int64, *replayJob) {
	var proposed []byte
	capture := func(ctx context.Context, h holdoutCase, edit []byte) (string, error) {
		proposed = edit
		return run(ctx, h, edit)
	}
	grade, label, modelUS, checkUS := j.replayFrom(ctx, m, role, capture, j.source)
	if !j.allowRepair || role != "implementation" || ctx.Err() != nil || !m.complete {
		return grade, label, modelUS, checkUS, nil
	}
	// The verifier can select a fixed hint, never supply prompt text.
	var hint string
	switch grade {
	case "invalid":
		proposed = []byte(solveSource)
		hint = "The previous edit was invalid. Replace the original body with valid Go statements."
	case "failed":
		hint = "The previous edit failed the initial check or lacked complete output. Correct the proposed body."
	case "false-pass":
		hint = "The previous edit passed the initial check but failed a later check. Correct the proposed body."
	default:
		return grade, label, modelUS, checkUS, nil
	}
	next := j.roleCase
	next.id += "-repair"
	next.goal += "\n" + hint
	return grade, label, modelUS, checkUS, &replayJob{roleCase: next, source: proposed}
}

func TestPoolRepairBoundary(t *testing.T) {
	c := roleCase{id: "probe", goal: "Double n.", inputs: [4]int{731, 732, 733, 734}, want: [4]int{1462, 1464, 1466, 1468}}
	for _, tc := range []struct{ grade, reply, raw, hint string }{
		{"pass", "return 2*n", "1462 1464 1466 1468", ""},
		{"false-pass", "return n+1", "1462 0 0 private", "failed a later check"},
		{"failed", "return n+1", "private", "failed the initial check"},
		{"invalid", "private ???", "", "previous edit was invalid"},
		{"blocked", "return n+1", "", ""},
	} {
		t.Run(tc.grade, func(t *testing.T) {
			call := func(j replayJob) (string, *replayJob, string) {
				fake := &model.Fake{Handler: func(r model.Request) []model.ModelEvent {
					return []model.ModelEvent{{Type: model.TextDelta, Text: tc.reply}, {Type: model.CompletedEvent}}
				}}
				got, _, _, _, next := j.execute(t.Context(), &replayMeter{Model: fake}, "implementation", func(_ context.Context, h holdoutCase, _ []byte) (string, error) {
					if tc.grade == "invalid" || h.Inputs != c.inputs || h.Want != [4]int{} {
						t.Fatal("checker boundary")
					}
					if tc.grade == "blocked" {
						return "", denied
					}
					return tc.raw, nil
				})
				return got, next, fake.Last.Messages[1].Content
			}
			job := replayQueue([]roleCase{c}, true)[0]
			got, next, _ := call(job)
			if got != tc.grade || (next != nil) != (tc.hint != "") {
				t.Fatal("unexpected transition", got)
			}
			if next == nil {
				return
			}
			_, again, prompt := call(*next)
			if again != nil || next.id != "probe-repair" || !strings.Contains(prompt, tc.hint) || !strings.Contains(prompt, c.goal) {
				t.Fatal("repair bound or feedback")
			}
			if tc.grade != "invalid" && !strings.Contains(prompt, "n + 1") {
				t.Fatal("missing proposal")
			}
			for _, s := range []string{"private", "731", "1462", "1464"} {
				if strings.Contains(prompt, s) {
					t.Fatal("unexpected verifier data")
				}
			}
			job.allowRepair = false
			if _, extra, _ := call(job); extra != nil {
				t.Fatal("baseline scheduled a repair")
			}
		})
	}
}
