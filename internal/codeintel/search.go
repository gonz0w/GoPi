package codeintel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"forge/internal/execution"
)

type TextMatch struct {
	Path  string
	Line  int
	Text  string
	Score int
}

type RepositorySnapshot struct {
	Text            string   `json:"text"`
	IndexGeneration string   `json:"index_generation,omitempty"`
	Hash            string   `json:"hash"`
	SelectedPaths   []string `json:"selected_paths,omitempty"`
	EstimatedTokens int      `json:"estimated_tokens"`
}

func (c *Catalog) Search(ctx context.Context, query string, limit int) ([]TextMatch, error) {
	return c.SearchWithRunner(ctx, c.runner, query, limit)
}

func (c *Catalog) SearchWithRunner(ctx context.Context, runner execution.Runner, query string, limit int) ([]TextMatch, error) {
	if limit <= 0 {
		limit = 20
	}
	if c.index == nil {
		return nil, nil
	}
	if err := c.index.ensureFresh(ctx, c, runner); err != nil {
		return nil, err
	}
	return c.index.search(ctx, query, limit, false)
}

func (c *Catalog) Context(ctx context.Context, query string, tokenBudget int) string {
	return c.Snapshot(ctx, query, tokenBudget).Text
}

func (c *Catalog) Snapshot(ctx context.Context, query string, tokenBudget int) RepositorySnapshot {
	if tokenBudget <= 0 {
		tokenBudget = 4000
	}
	mapBudget := tokenBudget * 3 / 4
	if mapBudget < 1 {
		mapBudget = tokenBudget
	}
	mapText := c.RepositoryMap(ctx, MapOptions{Query: query, MaxLines: 200, MaxTokens: mapBudget})
	var output strings.Builder
	output.WriteString("Repository map:\n")
	output.WriteString(mapText)
	if !strings.HasSuffix(mapText, "\n") {
		output.WriteByte('\n')
	}
	if c.index == nil {
		return NewRepositorySnapshot(fitTextBudget(output.String(), tokenBudget), "")
	}
	matches, err := c.index.search(ctx, query, 24, true)
	if err != nil || len(matches) == 0 {
		return NewRepositorySnapshot(fitTextBudget(output.String(), tokenBudget), c.Generation(ctx))
	}
	heading := "\nRelevant excerpts:\n"
	if estimatedTextTokens(output.String()+heading) > tokenBudget {
		return NewRepositorySnapshot(fitTextBudget(output.String(), tokenBudget), c.Generation(ctx))
	}
	output.WriteString(heading)
	for _, match := range matches {
		line := match.Path + ":" + strconv.Itoa(match.Line) + ":" + strings.TrimSpace(match.Text) + "\n"
		if estimatedTextTokens(output.String()+line) > tokenBudget {
			break
		}
		output.WriteString(line)
	}
	return NewRepositorySnapshot(output.String(), c.Generation(ctx))
}

func NewRepositorySnapshot(text, generation string) RepositorySnapshot {
	sum := sha256.Sum256([]byte(text))
	return RepositorySnapshot{
		Text: text, IndexGeneration: generation, Hash: "sha256:" + hex.EncodeToString(sum[:]),
		SelectedPaths: selectedContextPaths(text), EstimatedTokens: estimatedTextTokens(text),
	}
}

func selectedContextPaths(text string) []string {
	seen := map[string]bool{}
	var paths []string
	section := ""
	for _, line := range strings.Split(text, "\n") {
		switch line {
		case "Repository map:":
			section = "map"
			continue
		case "Relevant excerpts:":
			section = "excerpts"
			continue
		}
		candidate := ""
		if section == "map" && line != "" && line != "(no outline)" && !strings.HasPrefix(line, "  ") {
			candidate = line
		}
		if section == "excerpts" {
			if at := strings.IndexByte(line, ':'); at > 0 {
				candidate = line[:at]
			}
		}
		if candidate != "" && !seen[candidate] {
			seen[candidate] = true
			paths = append(paths, candidate)
		}
	}
	return paths
}

func (i *Index) search(ctx context.Context, query string, limit int, relevant bool) ([]TextMatch, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	terms := queryTerms(query)
	if relevant {
		terms = meaningfulTerms(terms)
	}
	paths, err := i.ftsCandidates(ctx, terms)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 && !relevant {
		rows, err := i.db.QueryContext(ctx, "SELECT path FROM files WHERE instr(content, ?) > 0 ORDER BY path", query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				rows.Close()
				return nil, err
			}
			paths = append(paths, path)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	var matches []TextMatch
	for _, path := range paths {
		var content string
		if err := i.db.QueryRowContext(ctx, "SELECT content FROM files WHERE path=?", path).Scan(&content); err != nil {
			return nil, err
		}
		for lineNumber, line := range strings.Split(content, "\n") {
			score := 0
			if relevant {
				lower := strings.ToLower(line)
				for _, term := range terms {
					if strings.Contains(lower, term) {
						score++
					}
				}
				if score == 0 {
					continue
				}
			} else if !strings.Contains(line, query) {
				continue
			}
			matches = append(matches, TextMatch{Path: path, Line: lineNumber + 1, Text: line, Score: score})
		}
	}
	if relevant {
		sort.SliceStable(matches, func(a, b int) bool {
			if matches[a].Score != matches[b].Score {
				return matches[a].Score > matches[b].Score
			}
			if matches[a].Path != matches[b].Path {
				return matches[a].Path < matches[b].Path
			}
			return matches[a].Line < matches[b].Line
		})
	}
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

func (i *Index) ftsCandidates(ctx context.Context, terms []string) ([]string, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		quoted = append(quoted, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	rows, err := i.db.QueryContext(ctx, "SELECT path FROM content_fts WHERE content_fts MATCH ? ORDER BY rank", strings.Join(quoted, " OR "))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	return paths, rows.Err()
}

func meaningfulTerms(terms []string) []string {
	stop := map[string]bool{
		"and": true, "are": true, "but": true, "change": true, "for": true, "from": true,
		"into": true, "that": true, "the": true, "this": true, "with": true,
	}
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		if len(term) >= 3 && !stop[term] {
			out = append(out, term)
		}
	}
	return out
}

func fitTextBudget(text string, budget int) string {
	if budget <= 0 || estimatedTextTokens(text) <= budget {
		return text
	}
	maxBytes := budget * 4
	if maxBytes >= len(text) {
		return text
	}
	for maxBytes > 0 && !utf8.ValidString(text[:maxBytes]) {
		maxBytes--
	}
	return strings.TrimSpace(text[:maxBytes]) + "\n"
}
