package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ContextStrategy names one repository-context implementation. Every strategy
// is evaluated against the same normalized corpus and per-case token budgets.
type ContextStrategy struct {
	Name     string
	Retrieve Retriever
}

type StrategyReport struct {
	Name   string `json:"name"`
	Report Report `json:"report"`
}

type ComparisonReport struct {
	SchemaVersion   int              `json:"schema_version"`
	Corpus          string           `json:"corpus"`
	Strategies      []StrategyReport `json:"strategies"`
	DeterminismHash string           `json:"determinism_hash"`
}

// Compare evaluates named context strategies in name order. Evaluate enforces
// each corpus case's budget, so reports are directly comparable.
func Compare(ctx context.Context, corpus Corpus, strategies []ContextStrategy) (ComparisonReport, error) {
	corpus, err := normalizeCorpus(corpus)
	if err != nil {
		return ComparisonReport{}, err
	}
	strategies = append([]ContextStrategy(nil), strategies...)
	for i := range strategies {
		strategies[i].Name = strings.TrimSpace(strategies[i].Name)
		if strategies[i].Name == "" {
			return ComparisonReport{}, fmt.Errorf("strategy name is empty")
		}
	}
	sort.Slice(strategies, func(i, j int) bool { return strategies[i].Name < strategies[j].Name })
	for i := 1; i < len(strategies); i++ {
		if strategies[i-1].Name == strategies[i].Name {
			return ComparisonReport{}, fmt.Errorf("duplicate strategy name %q", strategies[i].Name)
		}
	}

	report := ComparisonReport{SchemaVersion: SchemaVersion, Corpus: corpus.Name}
	for _, strategy := range strategies {
		result, err := Evaluate(ctx, corpus, strategy.Retrieve)
		if err != nil {
			return ComparisonReport{}, fmt.Errorf("strategy %q: %w", strategy.Name, err)
		}
		report.Strategies = append(report.Strategies, StrategyReport{Name: strategy.Name, Report: result})
	}
	return sealComparison(report)
}

// MarshalComparison emits canonical, indented JSON with a trailing newline.
func MarshalComparison(report ComparisonReport) ([]byte, error) {
	sealed, err := sealComparison(report)
	if err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(sealed, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func sealComparison(report ComparisonReport) (ComparisonReport, error) {
	if report.SchemaVersion != SchemaVersion {
		return ComparisonReport{}, fmt.Errorf("unsupported comparison schema version %d", report.SchemaVersion)
	}
	report.Corpus = strings.TrimSpace(report.Corpus)
	if report.Corpus == "" {
		return ComparisonReport{}, fmt.Errorf("comparison corpus is empty")
	}
	report.Strategies = append([]StrategyReport(nil), report.Strategies...)
	for i := range report.Strategies {
		strategy := &report.Strategies[i]
		strategy.Name = strings.TrimSpace(strategy.Name)
		if strategy.Name == "" {
			return ComparisonReport{}, fmt.Errorf("strategy name is empty")
		}
		var err error
		strategy.Report, err = sealReport(strategy.Report)
		if err != nil {
			return ComparisonReport{}, fmt.Errorf("strategy %q: %w", strategy.Name, err)
		}
		if strategy.Report.Corpus != report.Corpus {
			return ComparisonReport{}, fmt.Errorf("strategy %q reports corpus %q, want %q", strategy.Name, strategy.Report.Corpus, report.Corpus)
		}
	}
	sort.Slice(report.Strategies, func(i, j int) bool { return report.Strategies[i].Name < report.Strategies[j].Name })
	for i := 1; i < len(report.Strategies); i++ {
		if report.Strategies[i-1].Name == report.Strategies[i].Name {
			return ComparisonReport{}, fmt.Errorf("duplicate strategy name %q", report.Strategies[i].Name)
		}
	}
	report.DeterminismHash = ""
	payload, err := json.Marshal(report)
	if err != nil {
		return ComparisonReport{}, err
	}
	sum := sha256.Sum256(payload)
	report.DeterminismHash = "sha256:" + hex.EncodeToString(sum[:])
	return report, nil
}
