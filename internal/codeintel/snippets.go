package codeintel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"

	"forge/internal/event"
	"forge/internal/fsx"
	treesitter "github.com/tree-sitter/go-tree-sitter"
)

type declarationSpan struct {
	start, body, end uint
	first, last      int
	nodeType         string
	headerEnd        uint
	nested           bool
}

func spanOf(n *treesitter.Node) declarationSpan {
	s := declarationSpan{start: n.StartByte(), body: n.EndByte(), end: n.EndByte(), first: int(n.StartPosition().Row) + 1, last: int(n.EndPosition().Row) + 1}
	if !n.HasError() && !n.IsMissing() {
		s.nodeType = n.Kind()
	}
	s.headerEnd = s.end
	if parent := n.Parent(); parent != nil {
		s.nested = parent.Parent() != nil
	}
	for _, field := range []string{"body", "value", "type"} {
		if child := n.ChildByFieldName(field); child != nil {
			s.body = child.StartByte()
			if field == "body" {
				s.headerEnd = s.body
			}
			break
		}
	}
	return s
}

// Preserve the exact header (including any receiver) across body edits.
// For nested declarations also bind the enclosing source conservatively.
// Without a grammar-defined body the whole declaration must match.
func (s declarationSpan) identity(language string, src []byte, preamble uint) [32]byte {
	if s.nested {
		preamble = s.start
	}
	key, _ := json.Marshal([]any{language, s.nodeType, s.nested, sha256.Sum256(src[:preamble]), sha256.Sum256(src[s.start:s.headerEnd])})
	return sha256.Sum256(key)
}

// SourceSpan identifies the whole declaration, including its signature.
// Bounds are half-open byte offsets in the exact file identified by Digest.
type SourceSpan struct {
	Path, Language, NodeType string
	Start, End               uint
	Digest                   [32]byte
}

// A card occupies one JSON line so exact token fitting can remove it atomically.
type Card struct {
	Identity  [32]byte   `json:"-"`
	Target    SourceSpan `json:"-"`
	SpanID    string     `json:"span_id,omitempty"`
	NodeType  string     `json:"node_type,omitempty"`
	Symbol    Symbol     `json:"-"`
	Citation  string     `json:"cite"`
	Signature string     `json:"signature"`
	Body      string     `json:"body"`
}

func (c Card) Text() string { b, _ := json.Marshal(c); return string(b) }

type Locator struct {
	SpanAttempt string
	Editable    func(card Card, direct bool) bool
	Catalog     *Catalog
	Allow       func(string) bool
	Graph       interface {
		Callees(context.Context, string, string, int) ([]string, error)
	}
}

var urlCredential = regexp.MustCompile(`//[^/\s"']+@`)

// Locate selects declarations from personalized rank and FTS hits. Expand
// only the highest scoring seeds and reapply policy to every graph neighbor.
func (l Locator) Locate(ctx context.Context, query string, budget int) ([]Card, error) {
	c := l.Catalog
	if c == nil || c.index == nil || l.Allow == nil || budget <= 0 {
		return nil, nil
	}
	if err := c.index.ensureFresh(ctx, c, c.runner); err != nil {
		return nil, err
	}
	if len(query) > 4096 {
		query = query[:4096]
	}
	terms := meaningfulTerms(queryTerms(query))
	if len(terms) == 0 {
		return nil, nil
	}
	terms = terms[:min(len(terms), 32)]
	query = strings.Join(terms, " ")
	hits, err := c.index.search(ctx, query, 32, true)
	if err != nil {
		return nil, err
	}
	ranked, err := c.index.rankFiles(ctx, query)
	if err != nil {
		return nil, err
	}
	type scored struct {
		symbol Symbol
		score  int
	}
	var seeds []scored
	files := 0
	for _, f := range ranked {
		if files == 16 {
			break
		}
		if !l.Allow(f.path) {
			continue
		}
		matched := false
		for _, h := range hits {
			if h.Path == f.path {
				matched = true
				break
			}
		}
		if !matched && queryFileScore(f.path, f.symbols, nil, terms) == 0 {
			continue
		}
		files++
		symbols, err := c.SymbolsFor(ctx, f.path)
		if err != nil {
			return nil, err
		}
		for i, s := range symbols {
			score := symbolQueryScore(s.Name, terms)
			for _, h := range hits {
				if h.Path == s.File && h.Line >= s.Line && (i+1 == len(symbols) || h.Line < symbols[i+1].Line) {
					score++
					break
				}
			}
			if score > 0 {
				seeds = append(seeds, scored{s, score})
			}
		}
	}
	// Rank order breaks ties.
	sort.SliceStable(seeds, func(i, j int) bool { return seeds[i].score > seeds[j].score })
	var candidates []Symbol
	for i, seed := range seeds[:min(len(seeds), 32)] {
		candidates = append(candidates, seed.symbol)
		if i < 2 && l.Graph != nil {
			near, err := l.Graph.Callees(ctx, seed.symbol.File, seed.symbol.Name, seed.symbol.Line)
			if err != nil {
				return nil, err
			}
			for _, name := range near {
				candidates = append(candidates, Symbol{File: seed.symbol.File, Name: name})
			}
		}
	}
	return l.Materialize(ctx, candidates, budget)
}

// Materialize only reads named declarations. Skip ambiguous names if the
// caller cannot provide a source line.
func (l Locator) Materialize(ctx context.Context, refs []Symbol, budget int) ([]Card, error) {
	c := l.Catalog
	if c == nil || c.index == nil || l.Allow == nil || budget <= 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(c.workspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	type position struct {
		name string
		line int
	}
	type document struct {
		language    string
		digest      [32]byte
		occurrences map[position]int
		src         []byte
		parsed      parsedFile
		counts      map[string]int
	}
	docs := map[string]document{}
	// A graph neighbor can precede the same declaration's ranked seed.
	// Decide eligibility before deduplication without changing card order.
	direct := make(map[Symbol]bool)
	for _, ref := range refs {
		if ref.Name != "" && ref.Line > 0 {
			direct[Symbol{File: ref.File, Name: ref.Name, Line: ref.Line}] = true
		}
	}
	seen := map[Symbol]bool{}
	var cards []Card
	used := 0
	for _, ref := range refs {
		// An unnamed positive line selects the innermost enclosing declaration.
		byLine := ref.Name == "" && ref.Line > 0
		if !byLine && ref.Name == "" || len(ref.Name) > 256 || event.SanitizeText(ref.File) != ref.File || !fs.ValidPath(ref.File) || len(ref.File) > 512 || !l.Allow(ref.File) {
			continue
		}
		doc, ok := docs[ref.File]
		if !ok {
			if len(docs) >= 16 {
				continue
			}
			var lang string
			if err := c.index.db.QueryRowContext(ctx, "SELECT language FROM files WHERE path=?", ref.File).Scan(&lang); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return nil, err
			}
			if grammarFor(lang, ref.File) == nil {
				continue
			}
			docs[ref.File] = document{}
			doc.src = currentSource(root, ref.File, int64(c.index.maxFileBytes))
			if len(doc.src) == 0 {
				continue
			}
			doc.parsed, err = parseTreeSitter(ctx, lang, ref.File, doc.src)
			if err != nil {
				return nil, err
			}
			doc.counts = map[string]int{}
			if l.SpanAttempt != "" && l.Editable != nil {
				doc.language = lang
				doc.digest = sha256.Sum256(doc.src)
				doc.occurrences = make(map[position]int)
			}
			for _, s := range doc.parsed.Symbols {
				doc.counts[s.Name]++
				if doc.occurrences != nil {
					doc.occurrences[position{s.Name, s.Line}]++
				}
			}
			docs[ref.File] = doc
		}
		if byLine {
			line := ref.Line
			best := ^uint(0)
			for i, span := range doc.parsed.spans {
				if span.first <= line && line <= span.last && span.end-span.start < best {
					best = span.end - span.start
					ref = doc.parsed.Symbols[i]
				}
			}
			if ref.Name == "" {
				continue
			}
		}
		if ref.Line == 0 && doc.counts[ref.Name] != 1 {
			continue
		}
		for i, s := range doc.parsed.Symbols {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if len(cards) >= 32 {
				return cards, nil
			}
			if seen[s] || ref.Name != s.Name || ref.Line != 0 && ref.Line != s.Line {
				continue
			}
			seen[s] = true
			span := doc.parsed.spans[i]
			if span.end-span.start > 16384 || span.body < span.start || span.body > span.end {
				continue
			}
			raw := string(doc.src[span.start:span.end])
			// The diagnostic sanitizer recognizes assignment with = or :.
			scan := strings.ReplaceAll(raw, ":=", "=")
			if !utf8.ValidString(raw) || urlCredential.MatchString(scan) || event.SanitizeText(scan) != scan {
				continue
			}
			card := Card{Symbol: s, Citation: fmt.Sprintf("%s:%d-%d", ref.File, span.first, span.last), Signature: strings.TrimSpace(string(doc.src[span.start:span.body])), Body: string(doc.src[span.body:span.end])}
			// Distinguish direct seeds from context-only graph neighbors.
			if doc.occurrences[position{s.Name, s.Line}] == 1 && span.nodeType != "" {
				card.Identity = span.identity(doc.language, doc.src, doc.parsed.spans[0].start)
				if l.Editable(card, direct[Symbol{File: s.File, Name: s.Name, Line: s.Line}]) {
					path, err := fsx.AbsJoin(root.Name(), s.File)
					if err != nil {
						continue
					}
					card.Target = SourceSpan{Path: path, Language: doc.language, NodeType: span.nodeType, Start: span.start, End: span.end, Digest: doc.digest}
					card.NodeType = span.nodeType
					key, _ := json.Marshal([]any{l.SpanAttempt, s, card.Target})
					card.SpanID = fmt.Sprintf("%x", sha256.Sum256(key))
				}
			}
			size := len(card.Text())
			if len(cards) > 0 {
				size++
			}
			if (used+size+3)/4 > budget {
				continue
			}
			cards = append(cards, card)
			used += size
		}
	}
	return cards, nil
}

// Read once per selected file. Index metadata may survive a same-size edit.
func currentSource(root *os.Root, path string, limit int64) []byte {
	if _, err := fsx.AbsJoin(root.Name(), path); err != nil {
		return nil
	}
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	src, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(src)) != info.Size() || !utf8.Valid(src) || bytes.IndexByte(src, 0) >= 0 {
		return nil
	}
	return src
}
