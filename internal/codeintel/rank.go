package codeintel

import (
	"context"
	"fmt"
	"math"
	"path"
	"sort"
	"strings"
	"unicode"
)

const pageRankDamping = 0.85
const pageRankIterations = 24

type MapOptions struct {
	Query     string
	MaxLines  int
	MaxTokens int
}

type rankedFile struct {
	path     string
	language string
	score    float64
	symbols  []Symbol
	refs     []string
}

func (c *Catalog) RepositoryMap(ctx context.Context, options MapOptions) string {
	if options.MaxLines <= 0 {
		options.MaxLines = 80
	}
	if c.index == nil || c.index.ensureFresh(ctx, c, c.runner) != nil {
		return c.mapLegacy(c.workspace, options.MaxLines)
	}
	files, err := c.index.rankFiles(ctx, options.Query)
	if err != nil {
		return c.mapLegacy(c.workspace, options.MaxLines)
	}
	return renderRankedMap(files, options)
}

func (i *Index) rankFiles(ctx context.Context, query string) ([]rankedFile, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return nil, fmt.Errorf("code index is closed")
	}
	files := map[string]*rankedFile{}
	rows, err := i.db.QueryContext(ctx, "SELECT path,language FROM files ORDER BY path")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		file := &rankedFile{}
		if err := rows.Scan(&file.path, &file.language); err != nil {
			rows.Close()
			return nil, err
		}
		files[file.path] = file
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	rows, err = i.db.QueryContext(ctx, "SELECT path,name,kind,line FROM symbols ORDER BY path,ordinal")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var symbol Symbol
		if err := rows.Scan(&symbol.File, &symbol.Name, &symbol.Kind, &symbol.Line); err != nil {
			rows.Close()
			return nil, err
		}
		file := files[symbol.File]
		if file == nil {
			continue
		}
		file.symbols = append(file.symbols, symbol)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	rows, err = i.db.QueryContext(ctx, "SELECT path,name FROM refs ORDER BY path,ordinal")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var path, name string
		if err := rows.Scan(&path, &name); err != nil {
			rows.Close()
			return nil, err
		}
		if file := files[path]; file != nil {
			file.refs = append(file.refs, name)
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, nil
	}

	definitions := map[string]map[string]struct{}{}
	for path, file := range files {
		for _, symbol := range file.symbols {
			if definitions[symbol.Name] == nil {
				definitions[symbol.Name] = map[string]struct{}{}
			}
			definitions[symbol.Name][path] = struct{}{}
		}
	}
	edges, edgeBudget := buildReferenceEdges(files, definitions)

	personalization := map[string]float64{}
	terms := queryTerms(query)
	totalPersonalization := 0.0
	for path, file := range files {
		score := queryFileScore(path, file.symbols, file.refs, terms)
		personalization[path] = score
		totalPersonalization += score
	}
	if totalPersonalization == 0 {
		for path := range files {
			personalization[path] = 1 / float64(len(files))
		}
	} else {
		for path := range personalization {
			personalization[path] /= totalPersonalization
		}
	}
	rank := map[string]float64{}
	for path, score := range personalization {
		rank[path] = score
	}
	for range pageRankIterations {
		next := map[string]float64{}
		for path, score := range personalization {
			next[path] = (1 - pageRankDamping) * score
		}
		for source, sourceRank := range rank {
			outgoing := edges[source]
			budget := edgeBudget[source]
			resolved := 0.0
			for _, weight := range outgoing {
				resolved += weight
			}
			if budget > 0 {
				for target, weight := range outgoing {
					next[target] += pageRankDamping * sourceRank * weight / budget
				}
			}
			residual := 1.0
			if budget > 0 {
				residual -= math.Min(1, resolved/budget)
			}
			if residual > 0 {
				for target, score := range personalization {
					next[target] += pageRankDamping * sourceRank * residual * score
				}
			}
		}
		rank = next
	}

	out := make([]rankedFile, 0, len(files))
	for path, file := range files {
		file.score = rank[path]
		file.symbols = rankSymbols(file.symbols, terms)
		out = append(out, *file)
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].score == out[b].score {
			return out[a].path < out[b].path
		}
		return out[a].score > out[b].score
	})
	return out, nil
}

func buildReferenceEdges(files map[string]*rankedFile, definitions map[string]map[string]struct{}) (map[string]map[string]float64, map[string]float64) {
	edges := map[string]map[string]float64{}
	budgets := map[string]float64{}
	for path, file := range files {
		for _, ref := range file.refs {
			targetSet := definitions[ref]
			targets := make([]string, 0, len(targetSet))
			for target := range targetSet {
				if target != path {
					targets = append(targets, target)
				}
			}
			if len(targets) == 0 {
				continue
			}
			sameLanguage := targets[:0]
			for _, target := range targets {
				if files[target].language == file.language {
					sameLanguage = append(sameLanguage, target)
				}
			}
			if len(sameLanguage) > 0 {
				targets = sameLanguage
			}
			sort.Strings(targets)
			confidence := 1.0
			if len(targets) > 1 {
				local := make([]string, 0, len(targets))
				for _, target := range targets {
					if pathpkg(target) == pathpkg(path) {
						local = append(local, target)
					}
				}
				if len(local) == 1 {
					targets = local
					confidence = 0.8
				} else {
					confidence = 0.25 / math.Sqrt(float64(len(targets)))
				}
			}
			budgets[path]++
			weight := confidence / float64(len(targets))
			for _, target := range targets {
				if edges[path] == nil {
					edges[path] = map[string]float64{}
				}
				edges[path][target] += weight
			}
		}
	}
	return edges, budgets
}

func pathpkg(file string) string { return path.Dir(file) }

func renderRankedMap(files []rankedFile, options MapOptions) string {
	var output strings.Builder
	lines, tokens := 0, 0
	for _, file := range files {
		if len(file.symbols) == 0 {
			continue
		}
		heading := file.path + "\n"
		selected := make([]string, 0, len(file.symbols))
		selectedTokens := 0
		for _, symbol := range file.symbols {
			line := fmt.Sprintf("  %s %s\n", symbol.Kind, symbol.Name)
			lineTokens := estimatedTextTokens(line)
			if options.MaxLines > 0 && lines+1+len(selected)+1 > options.MaxLines {
				break
			}
			if options.MaxTokens > 0 && tokens+estimatedTextTokens(heading)+selectedTokens+lineTokens > options.MaxTokens {
				break
			}
			selected = append(selected, line)
			selectedTokens += lineTokens
		}
		if len(selected) == 0 {
			continue
		}
		output.WriteString(heading)
		for _, line := range selected {
			output.WriteString(line)
		}
		lines += 1 + len(selected)
		tokens += estimatedTextTokens(heading) + selectedTokens
		if options.MaxLines > 0 && lines >= options.MaxLines {
			break
		}
		if options.MaxTokens > 0 && tokens >= options.MaxTokens {
			break
		}
	}
	if output.Len() == 0 {
		return "(no outline)"
	}
	return output.String()
}

func queryTerms(query string) []string {
	parts := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	})
	seen := map[string]bool{}
	terms := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) < 2 || seen[part] {
			continue
		}
		seen[part] = true
		terms = append(terms, part)
	}
	return terms
}

func queryFileScore(path string, symbols []Symbol, refs, terms []string) float64 {
	if len(terms) == 0 {
		return 0
	}
	lowerPath := strings.ToLower(path)
	score := 0.0
	for _, term := range terms {
		if strings.Contains(lowerPath, term) {
			score += 8
		}
		for _, symbol := range symbols {
			name := strings.ToLower(symbol.Name)
			switch {
			case name == term:
				score += 16
			case strings.Contains(name, term):
				score += 6
			}
		}
		for _, ref := range refs {
			if strings.Contains(strings.ToLower(ref), term) {
				score++
			}
		}
	}
	return score
}

func rankSymbols(symbols []Symbol, terms []string) []Symbol {
	out := append([]Symbol(nil), symbols...)
	sort.SliceStable(out, func(a, b int) bool {
		aScore := symbolQueryScore(out[a].Name, terms)
		bScore := symbolQueryScore(out[b].Name, terms)
		if aScore != bScore {
			return aScore > bScore
		}
		if out[a].Line != out[b].Line {
			return out[a].Line < out[b].Line
		}
		return out[a].Name < out[b].Name
	})
	return out
}

func symbolQueryScore(name string, terms []string) int {
	lower := strings.ToLower(name)
	score := 0
	for _, term := range terms {
		if lower == term {
			score += 2
		} else if strings.Contains(lower, term) {
			score++
		}
	}
	return score
}

func estimatedTextTokens(text string) int {
	if text == "" {
		return 0
	}
	return (len(text) + 3) / 4
}
