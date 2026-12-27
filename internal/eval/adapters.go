package eval

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"forge/internal/codeintel"
	"forge/internal/knowledge"
)

const (
	StrategyDumped      = "dumped"
	StrategyPacked      = "packed"
	StrategyPackedCards = "packed-cards"
	StrategyPackedSkill = "packed+skill"
	StrategyReact       = "react"
)

const emptyNeighborhood = "Neighborhood is empty."

// Dumped selects repository context from Catalog.Snapshot. Files come from
// SelectedPaths and symbols from SymbolsFor; tokens are EstimatedTokens.
func Dumped(catalog *codeintel.Catalog) Retriever {
	return func(ctx context.Context, c Case) (Selection, error) {
		snap := catalog.Snapshot(ctx, c.Task, c.TokenBudget)
		sel := Selection{Tokens: snap.EstimatedTokens, Files: append([]string(nil), snap.SelectedPaths...)}
		for _, path := range snap.SelectedPaths {
			symbols, err := catalog.SymbolsFor(ctx, path)
			if err != nil {
				return Selection{}, fmt.Errorf("case %q: %w", c.ID, err)
			}
			for _, symbol := range symbols {
				sel.Symbols = append(sel.Symbols, Symbol{Path: path, Name: symbol.Name})
			}
		}
		return sel, nil
	}
}

// Packed seeds knowledge.Pack from Snapshot (and Search if Snapshot is empty)
// file node IDs, then parses file: and symbol: IDs from Pack text.
func Packed(catalog *codeintel.Catalog, store *knowledge.Store) Retriever {
	return func(ctx context.Context, c Case) (Selection, error) {
		snap := catalog.Snapshot(ctx, c.Task, c.TokenBudget)
		paths := uniquePaths(snap.SelectedPaths)
		if len(paths) == 0 {
			matches, err := catalog.Search(ctx, c.Task, 24)
			if err != nil {
				return Selection{}, fmt.Errorf("case %q: %w", c.ID, err)
			}
			for _, match := range matches {
				paths = appendUnique(paths, match.Path)
			}
		}
		seeds := make([]string, 0, len(paths))
		for _, path := range paths {
			seeds = append(seeds, knowledge.NodeID("file", path))
		}
		packed, err := store.Pack(ctx, knowledge.PackRequest{
			Query:  c.Task,
			Seeds:  seeds,
			Budget: c.TokenBudget,
			Hops:   2,
		})
		if err != nil {
			return Selection{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		if packed.Empty || packed.Text == emptyNeighborhood {
			return Selection{Tokens: packed.Estimated}, nil
		}
		files, symbols := parsePackNodes(packed.Text)
		return Selection{Tokens: packed.Estimated, Files: files, Symbols: symbols}, nil
	}
}

// PackedCards is a locate Selection: Snapshot paths union Search paths plus
// SymbolsFor names. Tokens are estimated from concatenated path and symbol-name
// text and trimmed to the case budget by dropping trailing paths.
func PackedCards(catalog *codeintel.Catalog) Retriever {
	return func(ctx context.Context, c Case) (Selection, error) {
		snap := catalog.Snapshot(ctx, c.Task, c.TokenBudget)
		paths := uniquePaths(snap.SelectedPaths)
		matches, err := catalog.Search(ctx, c.Task, 24)
		if err != nil {
			return Selection{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		for _, match := range matches {
			paths = appendUnique(paths, match.Path)
		}
		for len(paths) > 0 {
			symbols, err := symbolsForPaths(ctx, catalog, paths, c.ID)
			if err != nil {
				return Selection{}, err
			}
			tokens := estimatedTextTokens(locateText(paths, symbols))
			if tokens <= c.TokenBudget {
				return Selection{Tokens: tokens, Files: paths, Symbols: symbols}, nil
			}
			paths = paths[:len(paths)-1]
		}
		return Selection{}, nil
	}
}

// PackedSkill adds skillPrompt token cost to a packed Selection and trims
// files until Tokens is within TokenBudget. A skill prompt that alone exceeds
// the budget is an error, not a scored under-count.
func PackedSkill(packed Retriever, skillPrompt string) Retriever {
	return func(ctx context.Context, c Case) (Selection, error) {
		skillTokens := estimatedTextTokens(skillPrompt)
		if skillTokens > c.TokenBudget {
			return Selection{}, fmt.Errorf("case %q skill prompt uses %d tokens, budget is %d", c.ID, skillTokens, c.TokenBudget)
		}
		sel, err := packed(ctx, c)
		if err != nil {
			return Selection{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		sel.Tokens += skillTokens
		if sel.Tokens <= c.TokenBudget {
			return sel, nil
		}
		relevant := make(map[string]bool, len(c.RelevantFiles))
		for _, file := range c.RelevantFiles {
			relevant[file] = true
		}
		sel = dropPackedSkillFiles(sel, skillTokens, c.TokenBudget, func(path string) bool {
			return !relevant[path]
		})
		if sel.Tokens > c.TokenBudget {
			sel = dropPackedSkillFiles(sel, skillTokens, c.TokenBudget, func(string) bool { return true })
		}
		if sel.Tokens > c.TokenBudget {
			sel.Files = nil
			sel.Symbols = nil
			sel.Tokens = skillTokens
		}
		return sel, nil
	}
}

// React scans workspace files read-only for alphanumeric task terms of length
// at least 2. Tokens are estimated from concatenated relative paths.
func React(workspace string) Retriever {
	return func(ctx context.Context, c Case) (Selection, error) {
		if err := ctx.Err(); err != nil {
			return Selection{}, err
		}
		terms := alphanumericTerms(c.Task, 2)
		var files []string
		err := filepath.WalkDir(workspace, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(workspace, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if rel == "." || strings.HasPrefix(rel, "/") || rel == ".." || strings.HasPrefix(rel, "../") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content := string(body)
			for _, term := range terms {
				if strings.Contains(content, term) {
					files = append(files, rel)
					break
				}
			}
			return nil
		})
		if err != nil {
			return Selection{}, fmt.Errorf("case %q: %w", c.ID, err)
		}
		for len(files) > 0 {
			tokens := estimatedTextTokens(strings.Join(files, "\n"))
			if tokens <= c.TokenBudget {
				return Selection{Tokens: tokens, Files: files}, nil
			}
			files = files[:len(files)-1]
		}
		return Selection{}, nil
	}
}

func estimatedTextTokens(text string) int {
	if text == "" {
		return 0
	}
	return (len(text) + 3) / 4
}

func parsePackNodes(text string) ([]string, []Symbol) {
	var files []string
	var symbols []Symbol
	seenFile := map[string]bool{}
	seenSymbol := map[string]bool{}
	addID := func(id string) {
		switch {
		case strings.HasPrefix(id, "file:"):
			path := strings.TrimPrefix(id, "file:")
			if path == "" || seenFile[path] {
				return
			}
			seenFile[path] = true
			files = append(files, path)
		case strings.HasPrefix(id, "symbol:"):
			rest := strings.TrimPrefix(id, "symbol:")
			hash := strings.IndexByte(rest, '#')
			at := strings.LastIndexByte(rest, '@')
			if hash <= 0 || at <= hash+1 {
				return
			}
			path := rest[:hash]
			name := rest[hash+1 : at]
			if path == "" || name == "" {
				return
			}
			key := path + "\x00" + name
			if seenSymbol[key] {
				return
			}
			seenSymbol[key] = true
			symbols = append(symbols, Symbol{Path: path, Name: name})
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, ":") {
			continue
		}
		if s, o, ok := splitRelationship(line); ok {
			addID(s)
			addID(o)
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			addID(fields[0])
		}
	}
	return files, symbols
}

func splitRelationship(line string) (s, o string, ok bool) {
	const arrow = "--> "
	mid := strings.Index(line, " --")
	if mid <= 0 {
		return "", "", false
	}
	rest := line[mid:]
	arrowAt := strings.Index(rest, arrow)
	if arrowAt < 0 {
		return "", "", false
	}
	s = line[:mid]
	o = rest[arrowAt+len(arrow):]
	if s == "" || o == "" {
		return "", "", false
	}
	return s, o, true
}

func uniquePaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	return out
}

func appendUnique(paths []string, path string) []string {
	if path == "" {
		return paths
	}
	for _, existing := range paths {
		if existing == path {
			return paths
		}
	}
	return append(paths, path)
}

func symbolsForPaths(ctx context.Context, catalog *codeintel.Catalog, paths []string, caseID string) ([]Symbol, error) {
	var symbols []Symbol
	for _, path := range paths {
		found, err := catalog.SymbolsFor(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("case %q: %w", caseID, err)
		}
		for _, symbol := range found {
			symbols = append(symbols, Symbol{Path: path, Name: symbol.Name})
		}
	}
	return symbols, nil
}

func locateText(paths []string, symbols []Symbol) string {
	var b strings.Builder
	for _, path := range paths {
		b.WriteString(path)
		b.WriteByte('\n')
	}
	for _, symbol := range symbols {
		b.WriteString(symbol.Name)
		b.WriteByte('\n')
	}
	return b.String()
}

func dropPackedSkillFiles(sel Selection, skillTokens, budget int, drop func(string) bool) Selection {
	files := append([]string(nil), sel.Files...)
	symbols := append([]Symbol(nil), sel.Symbols...)
	tokens := sel.Tokens
	i := 0
	for tokens > budget && i < len(files) {
		if !drop(files[i]) {
			i++
			continue
		}
		path := files[i]
		files = append(files[:i], files[i+1:]...)
		kept := symbols[:0]
		for _, symbol := range symbols {
			if symbol.Path != path {
				kept = append(kept, symbol)
			}
		}
		symbols = append([]Symbol(nil), kept...)
		if len(files) == 0 {
			tokens = skillTokens
			break
		}
		tokens = skillTokens + estimatedTextTokens(locateText(files, symbols))
	}
	sel.Files = files
	sel.Symbols = symbols
	sel.Tokens = tokens
	if len(files) == 0 {
		sel.Tokens = skillTokens
	}
	return sel
}

func alphanumericTerms(task string, minLen int) []string {
	parts := strings.FieldsFunc(task, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) < minLen || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}
