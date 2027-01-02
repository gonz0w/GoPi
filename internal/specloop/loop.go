// Package specloop runs the spec-build loop: implement, named checks, repair.
package specloop

import (
	"context"
	"fmt"
	"strings"

	"forge/internal/authz"
	"forge/internal/planning"
	"forge/internal/tool"
)

const (
	maxRepairs                 = 1
	defaultMaxDistinctFailures = 3
)

type Result struct {
	Status      string
	Summary     string
	Evidence    []planning.Evidence
	RepairCount int
}

type Planner interface {
	SettleAttempt(context.Context, planning.Actor, planning.AttemptSettlement) (planning.Attempt, error)
	BlockAttempt(context.Context, planning.Actor, planning.AttemptBlock) (planning.Attempt, error)
}

type Coordinator struct {
	Planning            Planner
	RunExecutor         func(ctx context.Context, name, prompt string) (string, error)
	MaxDistinctFailures int
	IdempotencyKey      string
	Catalog             *Catalog
}

func (c *Coordinator) Run(ctx context.Context, claim planning.ClaimedTask, rt tool.Runtime) (Result, error) {
	if c == nil || c.Planning == nil || c.RunExecutor == nil {
		return Result{}, fmt.Errorf("specloop: coordinator is not configured")
	}
	principal, err := authz.RequirePrincipal(ctx)
	if err != nil {
		return Result{}, err
	}
	actor := planning.Actor{
		RunID: principal.RunID, SessionID: principal.SessionID, AgentID: principal.AgentID, Human: principal.Human,
	}
	checks, err := Union(c.Catalog.ForStage("produce"), claim.Task.Checks)
	if err != nil {
		return c.block(ctx, actor, claim.Attempt.ID, "conflicting named checks", "blocked", 0, nil)
	}
	if len(checks) == 0 {
		return c.block(ctx, actor, claim.Attempt.ID, "named checks missing", "blocked", 0, []planning.Evidence{{
			Kind: "check", Content: "named checks missing",
		}})
	}
	maxDistinct := c.MaxDistinctFailures
	if maxDistinct <= 0 {
		maxDistinct = defaultMaxDistinctFailures
	}
	qualityIDs := c.Catalog.produceQualityIDs()
	qualityFailures, testFailures := make(map[string]struct{}), make(map[string]struct{})
	scope := &executionScope{task: claim.Task}
	execCtx := context.WithValue(ctx, scopeKey{}, scope)
	var last []planning.Evidence
	for i := 0; i <= maxRepairs; i++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		_, execErr := c.RunExecutor(execCtx, "executor", "Implement the claimed task. Send all edits in one tool batch.\n"+strings.TrimSpace(claim.Task.Title))
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if execErr != nil {
			return c.block(ctx, actor, claim.Attempt.ID, "executor failed", "blocked", i, last)
		}
		report := runChecks(ctx, rt, claim.Attempt.ID, checks)
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		last = report.Evidence
		if report.AllPass {
			summary := "named checks passed"
			scope.mu.Lock()
			report.Evidence = append(report.Evidence, scope.snippets...)
			scope.mu.Unlock()
			if _, err := c.Planning.SettleAttempt(ctx, actor, planning.AttemptSettlement{
				AttemptID:      claim.Attempt.ID,
				Summary:        summary,
				Evidence:       report.Evidence,
				IdempotencyKey: c.IdempotencyKey,
			}); err != nil {
				return Result{}, err
			}
			return Result{Status: "passed", Summary: summary, Evidence: report.Evidence, RepairCount: i}, nil
		}
		if !report.AllRan {
			return c.block(ctx, actor, claim.Attempt.ID, "named checks not run", "blocked", i, last)
		}
		for _, failure := range report.failures {
			if qualityIDs[failure.name] {
				qualityFailures[failure.hash] = struct{}{}
			} else {
				testFailures[failure.hash] = struct{}{}
			}
		}
		qualityFull, testsFull := len(qualityFailures) >= maxDistinct, len(testFailures) >= maxDistinct
		switch {
		case qualityFull && testsFull:
			return c.block(ctx, actor, claim.Attempt.ID, "quality and test failure budgets exhausted", "blocked", i, last)
		case qualityFull:
			return c.block(ctx, actor, claim.Attempt.ID, "quality failure budget exhausted", "blocked", i, last)
		case testsFull:
			return c.block(ctx, actor, claim.Attempt.ID, "test failure budget exhausted", "blocked", i, last)
		}
		if i < maxRepairs {
			if report.Failure.Line == 0 {
				return c.block(ctx, actor, claim.Attempt.ID, "no usable failure location", "blocked", i, last)
			}
			scope.fill.Failure = report.Failure
		}
	}
	return c.block(ctx, actor, claim.Attempt.ID, "repair budget exhausted", "exhausted", maxRepairs, last)
}

func (c *Coordinator) block(ctx context.Context, actor planning.Actor, attemptID, summary, status string, repairs int, evidence []planning.Evidence) (Result, error) {
	if len(evidence) == 0 {
		evidence = []planning.Evidence{{Kind: "check", Content: summary}}
	}
	if _, err := c.Planning.BlockAttempt(ctx, actor, planning.AttemptBlock{
		AttemptID:      attemptID,
		Summary:        summary,
		Evidence:       evidence,
		IdempotencyKey: c.IdempotencyKey,
	}); err != nil {
		return Result{}, err
	}
	return Result{Status: status, Summary: summary, Evidence: evidence, RepairCount: repairs}, nil
}
