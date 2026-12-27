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
	p, s := ev.LivePacked, ev.LiveSkill
	if p == nil || s == nil || p.Strategy != StrategyPacked || s.Strategy != StrategyPackedSkill || p.Runs != s.Runs ||
		!validCompletion(p) || !validCompletion(s) || s.WorkflowCompletion.Value <= p.WorkflowCompletion.Value ||
		!recallGain(ev.HermeticPacked, ev.HermeticSkill) {
		return AttachDecision{Reason: AttachReasonPackedOnlyWins}
	}
	return AttachDecision{Attach: true, Reason: AttachReasonSkillWins}
}

func validCompletion(score *ReliabilityScore) bool {
	r := score.WorkflowCompletion
	return score.Runs > 0 && r.Denominator == int64(score.Runs) && r.Numerator >= 0 && r.Numerator <= r.Denominator && r.Value == float64(r.Numerator)/float64(r.Denominator)
}

// Compare the same cases and budgets. Missing labels cannot establish a gain.
func recallGain(p, s Report) bool {
	if p.Corpus == "" || s.Corpus != p.Corpus || len(p.Cases) == 0 || len(p.Cases) != len(s.Cases) {
		return false
	}
	for i, a := range p.Cases {
		b := s.Cases[i]
		if a.ID == "" || a.ID != b.ID || i > 0 && p.Cases[i-1].ID >= a.ID || a.TokenBudget <= 0 || a.TokenBudget != b.TokenBudget ||
			a.Tokens < 0 || b.Tokens < 0 || a.Tokens > a.TokenBudget || b.Tokens > b.TokenBudget ||
			a.FileRecall.Relevant != b.FileRecall.Relevant || a.SymbolRecall.Relevant != b.SymbolRecall.Relevant {
			return false
		}
	}
	return validRecall(p) && validRecall(s) && s.FileRecall.Value > p.FileRecall.Value && s.SymbolRecall.Value > p.SymbolRecall.Value
}

func validRecall(r Report) bool {
	var files, symbols Recall
	add := func(total *Recall, v Recall) bool {
		total.Matched += v.Matched
		total.Relevant += v.Relevant
		return v.Matched >= 0 && v.Matched <= v.Relevant && v.Value == recallValue(v.Matched, v.Relevant)
	}
	for _, c := range r.Cases {
		if !add(&files, c.FileRecall) || !add(&symbols, c.SymbolRecall) {
			return false
		}
	}
	files.Value = recallValue(files.Matched, files.Relevant)
	symbols.Value = recallValue(symbols.Matched, symbols.Relevant)
	return files.Relevant > 0 && symbols.Relevant > 0 && files == r.FileRecall && symbols == r.SymbolRecall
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
