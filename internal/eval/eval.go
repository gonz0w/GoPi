// Package eval provides deterministic scoring for repository-context retrieval.
package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

const SchemaVersion = 1

// Symbol identifies a definition by repository-relative path and name.
type Symbol struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Case describes the expected context for one task at a fixed token budget.
type Case struct {
	ID              string   `json:"id"`
	Task            string   `json:"task"`
	TokenBudget     int      `json:"token_budget"`
	RelevantFiles   []string `json:"relevant_files"`
	RelevantSymbols []Symbol `json:"relevant_symbols"`
}

type Corpus struct {
	SchemaVersion int    `json:"schema_version"`
	Name          string `json:"name"`
	Cases         []Case `json:"cases"`
}

// Selection is the context selected by a system under evaluation. Tokens must
// use the same counter that enforced the case budget.
type Selection struct {
	Tokens  int      `json:"tokens"`
	Files   []string `json:"files"`
	Symbols []Symbol `json:"symbols"`
}

type Recall struct {
	Relevant int     `json:"relevant"`
	Matched  int     `json:"matched"`
	Value    float64 `json:"value"`
}

type CaseReport struct {
	ID           string   `json:"id"`
	TokenBudget  int      `json:"token_budget"`
	Tokens       int      `json:"tokens"`
	FileRecall   Recall   `json:"file_recall"`
	SymbolRecall Recall   `json:"symbol_recall"`
	Files        []string `json:"files,omitempty"`
	Symbols      []Symbol `json:"symbols,omitempty"`
}

type Report struct {
	SchemaVersion   int          `json:"schema_version"`
	Corpus          string       `json:"corpus"`
	Cases           []CaseReport `json:"cases"`
	FileRecall      Recall       `json:"file_recall"`
	SymbolRecall    Recall       `json:"symbol_recall"`
	DeterminismHash string       `json:"determinism_hash"`
}

type Retriever func(context.Context, Case) (Selection, error)

// LoadCorpus decodes, validates, and sorts a corpus without accessing the
// network or any process-global state.
func LoadCorpus(r io.Reader) (Corpus, error) {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	var corpus Corpus
	if err := decoder.Decode(&corpus); err != nil {
		return Corpus{}, fmt.Errorf("decode corpus: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return Corpus{}, fmt.Errorf("decode corpus: %w", err)
	}
	return normalizeCorpus(corpus)
}

// Evaluate runs cases in sorted ID order and computes micro-averaged recall.
// A selection that exceeds its token budget is invalid rather than partially
// scored.
func Evaluate(ctx context.Context, corpus Corpus, retrieve Retriever) (Report, error) {
	if retrieve == nil {
		return Report{}, fmt.Errorf("retriever is nil")
	}
	corpus, err := normalizeCorpus(corpus)
	if err != nil {
		return Report{}, err
	}

	report := Report{SchemaVersion: SchemaVersion, Corpus: corpus.Name}
	for _, c := range corpus.Cases {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		selection, err := retrieve(ctx, c)
		if err != nil {
			return Report{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		selection, err = normalizeSelection(selection)
		if err != nil {
			return Report{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		if selection.Tokens > c.TokenBudget {
			return Report{}, fmt.Errorf("case %q used %d tokens, budget is %d", c.ID, selection.Tokens, c.TokenBudget)
		}

		files := recallStrings(c.RelevantFiles, selection.Files)
		symbols := recallSymbols(c.RelevantSymbols, selection.Symbols)
		report.Cases = append(report.Cases, CaseReport{
			ID: c.ID, TokenBudget: c.TokenBudget, Tokens: selection.Tokens,
			FileRecall: files, SymbolRecall: symbols,
			Files: selection.Files, Symbols: selection.Symbols,
		})
		report.FileRecall.Relevant += files.Relevant
		report.FileRecall.Matched += files.Matched
		report.SymbolRecall.Relevant += symbols.Relevant
		report.SymbolRecall.Matched += symbols.Matched
	}
	report.FileRecall.Value = recallValue(report.FileRecall.Matched, report.FileRecall.Relevant)
	report.SymbolRecall.Value = recallValue(report.SymbolRecall.Matched, report.SymbolRecall.Relevant)
	report, err = sealReport(report)
	if err != nil {
		return Report{}, err
	}
	return report, nil
}

// MarshalReport emits canonical, indented JSON with a trailing newline. Slice
// order is normalized before the determinism hash is calculated.
func MarshalReport(report Report) ([]byte, error) {
	sealed, err := sealReport(report)
	if err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(sealed, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func normalizeCorpus(corpus Corpus) (Corpus, error) {
	if corpus.SchemaVersion != SchemaVersion {
		return Corpus{}, fmt.Errorf("unsupported corpus schema version %d", corpus.SchemaVersion)
	}
	corpus.Name = strings.TrimSpace(corpus.Name)
	if corpus.Name == "" {
		return Corpus{}, fmt.Errorf("corpus name is empty")
	}
	corpus.Cases = append([]Case(nil), corpus.Cases...)
	for i := range corpus.Cases {
		c := &corpus.Cases[i]
		c.ID = strings.TrimSpace(c.ID)
		if c.ID == "" {
			return Corpus{}, fmt.Errorf("case ID is empty")
		}
		if strings.TrimSpace(c.Task) == "" {
			return Corpus{}, fmt.Errorf("case %q task is empty", c.ID)
		}
		if c.TokenBudget <= 0 {
			return Corpus{}, fmt.Errorf("case %q token budget must be positive", c.ID)
		}
		var err error
		c.RelevantFiles, err = normalizePaths(c.RelevantFiles)
		if err != nil {
			return Corpus{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		c.RelevantSymbols, err = normalizeSymbols(c.RelevantSymbols)
		if err != nil {
			return Corpus{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		if len(c.RelevantFiles) == 0 && len(c.RelevantSymbols) == 0 {
			return Corpus{}, fmt.Errorf("case %q has no relevance labels", c.ID)
		}
		fileSet := make(map[string]bool, len(c.RelevantFiles))
		for _, file := range c.RelevantFiles {
			fileSet[file] = true
		}
		for _, symbol := range c.RelevantSymbols {
			if !fileSet[symbol.Path] {
				return Corpus{}, fmt.Errorf("case %q symbol %q is not in a relevant file", c.ID, symbol.Name)
			}
		}
	}
	sort.Slice(corpus.Cases, func(i, j int) bool { return corpus.Cases[i].ID < corpus.Cases[j].ID })
	for i := 1; i < len(corpus.Cases); i++ {
		if corpus.Cases[i-1].ID == corpus.Cases[i].ID {
			return Corpus{}, fmt.Errorf("duplicate case ID %q", corpus.Cases[i].ID)
		}
	}
	return corpus, nil
}

func normalizeSelection(selection Selection) (Selection, error) {
	if selection.Tokens < 0 {
		return Selection{}, fmt.Errorf("token count must not be negative")
	}
	var err error
	selection.Files, err = normalizePaths(selection.Files)
	if err != nil {
		return Selection{}, err
	}
	selection.Symbols, err = normalizeSymbols(selection.Symbols)
	if err != nil {
		return Selection{}, err
	}
	return selection, nil
}

func normalizePaths(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, value := range paths {
		value = strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
		value = path.Clean(value)
		if value == "." || strings.HasPrefix(value, "/") || value == ".." || strings.HasPrefix(value, "../") {
			return nil, fmt.Errorf("invalid repository-relative path %q", value)
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out, nil
}

func normalizeSymbols(symbols []Symbol) ([]Symbol, error) {
	out := make([]Symbol, 0, len(symbols))
	seen := make(map[string]bool, len(symbols))
	for _, symbol := range symbols {
		paths, err := normalizePaths([]string{symbol.Path})
		if err != nil {
			return nil, err
		}
		symbol.Path = paths[0]
		symbol.Name = strings.TrimSpace(symbol.Name)
		if symbol.Name == "" {
			return nil, fmt.Errorf("symbol name is empty")
		}
		key := symbolKey(symbol)
		if !seen[key] {
			seen[key] = true
			out = append(out, symbol)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func recallStrings(relevant, selected []string) Recall {
	selectedSet := make(map[string]bool, len(selected))
	for _, value := range selected {
		selectedSet[value] = true
	}
	matched := 0
	for _, value := range relevant {
		if selectedSet[value] {
			matched++
		}
	}
	return Recall{Relevant: len(relevant), Matched: matched, Value: recallValue(matched, len(relevant))}
}

func recallSymbols(relevant, selected []Symbol) Recall {
	selectedSet := make(map[string]bool, len(selected))
	for _, symbol := range selected {
		selectedSet[symbolKey(symbol)] = true
	}
	matched := 0
	for _, symbol := range relevant {
		if selectedSet[symbolKey(symbol)] {
			matched++
		}
	}
	return Recall{Relevant: len(relevant), Matched: matched, Value: recallValue(matched, len(relevant))}
}

func recallValue(matched, relevant int) float64 {
	if relevant == 0 {
		return 1
	}
	return float64(matched) / float64(relevant)
}

func symbolKey(symbol Symbol) string { return symbol.Path + "\x00" + symbol.Name }

func sealReport(report Report) (Report, error) {
	report.Cases = append([]CaseReport(nil), report.Cases...)
	for i := range report.Cases {
		var err error
		report.Cases[i].Files, err = normalizePaths(report.Cases[i].Files)
		if err != nil {
			return Report{}, err
		}
		report.Cases[i].Symbols, err = normalizeSymbols(report.Cases[i].Symbols)
		if err != nil {
			return Report{}, err
		}
	}
	sort.Slice(report.Cases, func(i, j int) bool { return report.Cases[i].ID < report.Cases[j].ID })
	report.DeterminismHash = ""
	payload, err := json.Marshal(report)
	if err != nil {
		return Report{}, err
	}
	sum := sha256.Sum256(payload)
	report.DeterminismHash = "sha256:" + hex.EncodeToString(sum[:])
	return report, nil
}
