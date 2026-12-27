package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"forge/internal/ferr"
)

type Confidence string

const (
	Ambiguous Confidence = "AMBIGUOUS"
	Inferred  Confidence = "INFERRED"
	Extracted Confidence = "EXTRACTED"
)

const (
	defaultPackHops   = 2
	defaultPackBudget = 4000
	defaultKSeeds     = 5
)

type PackRequest struct {
	Query  string
	Seeds  []string
	Budget int
	Hops   int
}

type PackResult struct {
	Text      string
	Seeds     []string
	TripleIDs []string
	Empty     bool
	Trimmed   bool
	Estimated int
}

var packStopwords = map[string]struct{}{
	"a": {}, "an": {}, "the": {}, "and": {}, "or": {}, "of": {}, "to": {},
	"in": {}, "on": {}, "for": {}, "why": {}, "how": {}, "what": {},
	"is": {}, "are": {}, "did": {}, "does": {}, "do": {},
}

func estimatedTextTokens(text string) int {
	if text == "" {
		return 0
	}
	return (len(text) + 3) / 4
}

func packTerms(query string) []string {
	parts := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	})
	seen := map[string]bool{}
	terms := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) < 2 || seen[part] {
			continue
		}
		if _, stop := packStopwords[part]; stop {
			continue
		}
		seen[part] = true
		terms = append(terms, part)
	}
	return terms
}

type scoredNode struct {
	id    string
	label string
	score int
}

func (s *Store) Pack(ctx context.Context, req PackRequest) (PackResult, error) {
	if s == nil || s.db == nil {
		return PackResult{}, ferr.New(ferr.KindRuntime, "knowledge", "store is closed")
	}
	hops := req.Hops
	if hops <= 0 {
		hops = defaultPackHops
	}
	budget := req.Budget
	if budget <= 0 {
		budget = defaultPackBudget
	}

	labels, err := s.nodeLabels(ctx)
	if err != nil {
		return PackResult{}, fmt.Errorf("knowledge: load nodes: %w", err)
	}

	seeds := uniqueStrings(req.Seeds)
	inSeeds := map[string]struct{}{}
	for _, id := range seeds {
		inSeeds[id] = struct{}{}
	}

	scored := scoreNodes(labels, packTerms(req.Query))
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if len(scored[i].label) != len(scored[j].label) {
			return len(scored[i].label) < len(scored[j].label)
		}
		return scored[i].id < scored[j].id
	})
	top := 0
	for _, n := range scored {
		if n.score <= 0 {
			continue
		}
		if top >= defaultKSeeds {
			break
		}
		top++
		if _, ok := inSeeds[n.id]; ok {
			continue
		}
		seeds = append(seeds, n.id)
		inSeeds[n.id] = struct{}{}
	}

	nodes := map[string]struct{}{}
	for _, id := range seeds {
		nodes[id] = struct{}{}
		neighbors, err := s.Neighborhood(ctx, id, hops)
		if err != nil {
			return PackResult{}, fmt.Errorf("knowledge: neighborhood: %w", err)
		}
		for _, n := range neighbors {
			nodes[n.ID] = struct{}{}
		}
	}
	idList := make([]string, 0, len(nodes))
	for id := range nodes {
		idList = append(idList, id)
	}
	sort.Strings(idList)

	among, err := s.TriplesAmong(ctx, idList)
	if err != nil {
		return PackResult{}, fmt.Errorf("knowledge: triples among: %w", err)
	}

	var paths []PathResult
	if len(seeds) >= 2 {
		top := seeds
		if len(top) > 3 {
			top = top[:3]
		}
		pairs := 0
		for i := 0; i < len(top) && pairs < 3; i++ {
			for j := i + 1; j < len(top) && pairs < 3; j++ {
				pairs++
				pr, err := s.Path(ctx, top[i], top[j], hops+2)
				if err != nil {
					continue
				}
				if len(pr.Hops) == 0 {
					continue
				}
				paths = append(paths, pr)
				among = append(among, pr.Hops...)
			}
		}
	}

	seenT := map[string]Hop{}
	order := make([]string, 0, len(among))
	for _, h := range among {
		tid := TripleID(h.S, h.P, h.O)
		if _, ok := seenT[tid]; ok {
			continue
		}
		seenT[tid] = h
		order = append(order, tid)
	}
	sort.Strings(order)
	triples := make([]Hop, 0, len(order))
	for _, tid := range order {
		triples = append(triples, seenT[tid])
	}

	if len(triples) == 0 && len(paths) == 0 {
		text := "Neighborhood is empty."
		return PackResult{
			Seeds:     seeds,
			Empty:     true,
			Text:      text,
			Estimated: estimatedTextTokens(text),
		}, nil
	}

	confidence := make(map[string]Confidence, len(order))
	evidence := make(map[string][]citation, len(order))
	for _, id := range order {
		var sites []citation
		if err := json.Unmarshal([]byte(seenT[id].provenance), &sites); err != nil {
			return PackResult{}, fmt.Errorf("knowledge: decode provenance: %w", err)
		}
		evidence[id] = sites
		tier := Extracted
		for _, site := range sites {
			switch site.Confidence {
			case Ambiguous:
				tier = Ambiguous
			case Inferred:
				if tier != Ambiguous {
					tier = Inferred
				}
			case Extracted:
			default:
				return PackResult{}, fmt.Errorf("knowledge: invalid confidence")
			}
		}
		confidence[id] = tier
	}
	recs := hopsToRecs(triples)
	nBefore := len(recs)
	recs = applyBudget(recs, inSeeds, budget, confidence, func(ts []tripleRec) string {
		hops := recsToHops(ts)
		byID := make(map[string]Hop, len(hops))
		ids := make([]string, 0, len(hops))
		for _, h := range hops {
			tid := TripleID(h.S, h.P, h.O)
			byID[tid] = h
			ids = append(ids, tid)
		}
		sort.Strings(ids)
		return renderPack(seeds, labels, hops, paths, byID, ids, evidence)
	})
	trimmed := len(recs) < nBefore
	triples = recsToHops(recs)
	order = make([]string, 0, len(recs))
	seenT = make(map[string]Hop, len(recs))
	for _, r := range recs {
		seenT[r.id] = Hop{S: r.s, P: r.p, O: r.o}
		order = append(order, r.id)
	}
	sort.Strings(order)

	text := renderPack(seeds, labels, triples, paths, seenT, order, evidence)
	return PackResult{
		Text:      text,
		Seeds:     seeds,
		TripleIDs: order,
		Estimated: estimatedTextTokens(text),
		Trimmed:   trimmed,
	}, nil
}

func hopsToRecs(hops []Hop) []tripleRec {
	out := make([]tripleRec, 0, len(hops))
	for _, h := range hops {
		out = append(out, tripleRec{id: TripleID(h.S, h.P, h.O), s: h.S, p: h.P, o: h.O})
	}
	return out
}

func recsToHops(recs []tripleRec) []Hop {
	out := make([]Hop, 0, len(recs))
	for _, r := range recs {
		out = append(out, Hop{S: r.s, P: r.p, O: r.o})
	}
	return out
}

func applyBudget(triples []tripleRec, seedSet map[string]struct{}, budget int, conf map[string]Confidence, render func([]tripleRec) string) []tripleRec {
	if budget <= 0 || render == nil {
		return triples
	}
	if estimatedTextTokens(render(triples)) <= budget {
		return triples
	}
	// Retain the longest fitting prefix. Within a tier, prefer seed edges,
	// then the stable input order. Adding a hop can only add rendered text.
	rank := func(t tripleRec) int {
		score := 0
		switch tripleConfidence(conf, t.id) {
		case Extracted:
			score = 4
		case Inferred:
			score = 2
		}
		if seedIncident(t, seedSet) {
			score++
		}
		return score
	}
	ordered := append([]tripleRec(nil), triples...)
	sort.SliceStable(ordered, func(i, j int) bool { return rank(ordered[i]) > rank(ordered[j]) })
	keep := sort.Search(len(ordered), func(i int) bool {
		return estimatedTextTokens(render(ordered[:i+1])) > budget
	})
	return ordered[:keep]
}

func tripleConfidence(conf map[string]Confidence, id string) Confidence {
	if conf == nil {
		return Extracted
	}
	c, ok := conf[id]
	if !ok || c == "" {
		return Extracted
	}
	return c
}

func seedIncident(t tripleRec, seedSet map[string]struct{}) bool {
	if seedSet == nil {
		return false
	}
	_, s := seedSet[t.s]
	_, o := seedSet[t.o]
	return s || o
}

func (s *Store) nodeLabels(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, label FROM nodes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, label string
		if err := rows.Scan(&id, &label); err != nil {
			return nil, err
		}
		out[id] = label
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func scoreNodes(labels map[string]string, terms []string) []scoredNode {
	out := make([]scoredNode, 0, len(labels))
	for id, label := range labels {
		score := 0
		normLabel := strings.ToLower(label)
		normID := strings.ToLower(id)
		for _, term := range terms {
			if strings.Contains(normLabel, term) {
				score += 3
			}
			if strings.Contains(normID, term) {
				score += 2
			}
		}
		out = append(out, scoredNode{id: id, label: label, score: score})
	}
	return out
}

func uniqueStrings(ids []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func renderPack(seeds []string, labels map[string]string, triples []Hop, paths []PathResult, byID map[string]Hop, tripleIDs []string, evidence map[string][]citation) string {
	var b strings.Builder
	b.WriteString("Seeds:\n")
	for _, id := range seeds {
		if label := labels[id]; label != "" {
			b.WriteString(id)
			b.WriteByte(' ')
			b.WriteString(label)
			b.WriteByte('\n')
		} else {
			b.WriteString(id)
			b.WriteByte('\n')
		}
	}
	sorted := append([]Hop(nil), triples...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].S != sorted[j].S {
			return sorted[i].S < sorted[j].S
		}
		if sorted[i].P != sorted[j].P {
			return sorted[i].P < sorted[j].P
		}
		return sorted[i].O < sorted[j].O
	})
	b.WriteString("\nRelationships:\n")
	for _, h := range sorted {
		fmt.Fprintf(&b, "%s --%s--> %s\n", h.S, h.P, h.O)
	}
	printed := false
pathsLoop:
	for _, p := range paths {
		for _, h := range p.Hops {
			if _, ok := byID[TripleID(h.S, h.P, h.O)]; !ok {
				continue pathsLoop
			}
		}
		if !printed {
			b.WriteString("\nPaths:\n")
			printed = true
		}
		b.WriteString(renderPath(p.Hops))
		b.WriteByte('\n')
	}
	if len(tripleIDs) > 0 {
		b.WriteString("\nCitations:\n")
		for _, tid := range tripleIDs {
			h := byID[tid]
			fmt.Fprintf(&b, "%s %s %s %s", tid, h.S, h.P, h.O)
			for _, site := range evidence[tid] {
				fmt.Fprintf(&b, " [%s", site.Source)
				if site.Line > 0 {
					fmt.Fprintf(&b, ":%d", site.Line)
				}
				fmt.Fprintf(&b, " %s]", site.Confidence)
			}
			b.WriteByte('\n')
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func renderPath(hops []Hop) string {
	if len(hops) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(hops[0].S)
	fmt.Fprintf(&b, " --%s--> %s", hops[0].P, hops[0].O)
	cur := hops[0].O
	for _, h := range hops[1:] {
		switch {
		case h.S == cur:
			fmt.Fprintf(&b, " --%s--> %s", h.P, h.O)
			cur = h.O
		case h.O == cur:
			fmt.Fprintf(&b, " --%s--> %s", h.P, h.S)
			cur = h.S
		default:
			fmt.Fprintf(&b, " %s --%s--> %s", h.S, h.P, h.O)
			cur = h.O
		}
	}
	return b.String()
}
