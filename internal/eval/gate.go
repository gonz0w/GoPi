package eval

import (
	"strings"
)

const (
	LiveNotRun = "not-run"
	LiveScored = "scored"

	AttachReasonNotRun         = "not-run"
	AttachReasonPackedOnlyWins = "packed-only-wins"
	AttachReasonSkillWins      = "skill-wins"
)

// LiveGate is the extra-CI packed-vs-dumped shipping predicate.
// PackedWins is false whenever Status is not LiveScored.
type LiveGate struct {
	Status     string
	PackedWins bool
}

// ScoreLive scores operator-collected workflow observations. An empty slice
// never calls a model and is not-run, not packed-wins.
func ScoreLive(results []WorkflowResult) (LiveGate, ReliabilityReport, error) {
	notRun := LiveGate{Status: LiveNotRun, PackedWins: false}
	if len(results) == 0 {
		return notRun, ReliabilityReport{}, nil
	}
	report, err := ScoreWorkflowResults(results)
	if err != nil {
		return notRun, ReliabilityReport{}, err
	}
	gate := LiveGate{Status: LiveScored}
	var dumped, packed *ReliabilityScore
	for i := range report.Strategies {
		switch report.Strategies[i].Strategy {
		case StrategyDumped:
			dumped = &report.Strategies[i]
		case StrategyPacked:
			packed = &report.Strategies[i]
		}
	}
	if dumped == nil || packed == nil {
		return gate, report, nil
	}
	if packed.WorkflowCompletion.Value <= dumped.WorkflowCompletion.Value {
		return gate, report, nil
	}
	nav := 0
	for _, result := range results {
		if strings.TrimSpace(result.Strategy) == StrategyPacked {
			nav += NavigationCount(result.ToolCalls)
		}
	}
	if nav == 0 {
		gate.PackedWins = true
	}
	return gate, report, nil
}

// AttachDecision is the SKILL-01 predicate for a new skill body.
// Existing execution stays attached; this does not call pack.ApplySkills.
type AttachDecision struct {
	Attach bool
	Reason string
}

// SkillAttachEvidence is the dual oracle for attaching a new skill body.
type SkillAttachEvidence struct {
	HermeticPacked Report
	HermeticSkill  Report
	Live           LiveGate
	LivePacked     *ReliabilityScore
	LiveSkill      *ReliabilityScore
}

// SkillAttach is fail-closed: not-run or a recall/completion tie does not attach.
func SkillAttach(ev SkillAttachEvidence) AttachDecision {
	if ev.Live.Status != LiveScored {
		return AttachDecision{Attach: false, Reason: AttachReasonNotRun}
	}
	if ev.LivePacked == nil || ev.LiveSkill == nil {
		return AttachDecision{Attach: false, Reason: AttachReasonPackedOnlyWins}
	}
	if ev.HermeticSkill.FileRecall.Value <= ev.HermeticPacked.FileRecall.Value {
		return AttachDecision{Attach: false, Reason: AttachReasonPackedOnlyWins}
	}
	if ev.HermeticSkill.SymbolRecall.Value <= ev.HermeticPacked.SymbolRecall.Value {
		return AttachDecision{Attach: false, Reason: AttachReasonPackedOnlyWins}
	}
	if ev.LiveSkill.WorkflowCompletion.Value <= ev.LivePacked.WorkflowCompletion.Value {
		return AttachDecision{Attach: false, Reason: AttachReasonPackedOnlyWins}
	}
	return AttachDecision{Attach: true, Reason: AttachReasonSkillWins}
}

// NavigationCount counts locate/search tools by Name only. It does not parse
// shell.exec arguments.
func NavigationCount(calls []WorkflowToolCall) int {
	n := 0
	for _, call := range calls {
		switch call.Name {
		case "files.search", "files.list", "code.search", "code.map", "code.outline", "code.symbol":
			n++
		}
	}
	return n
}
