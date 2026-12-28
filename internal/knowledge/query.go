package knowledge

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/ferr"
)

type Hop struct {
	S          string
	P          string
	O          string
	provenance string
}

type PathResult struct {
	Hops []Hop
}

type Neighbor struct {
	ID    string
	Depth int
}

type Stats struct {
	Nodes   int
	Triples int
}

// maxWalkNodes is the unique-node cap after a visited BFS. Hitting it
// fail-closes with path walk hit limit or neighborhood walk hit limit.
const maxWalkNodes = 10000

type walkItem struct {
	id    string
	depth int
}

func (s *Store) Path(ctx context.Context, from, to string, maxHops int) (PathResult, error) {
	if maxHops <= 0 {
		maxHops = 4
	}
	if from == to {
		return PathResult{}, nil
	}
	seen := map[string]int{from: 0}
	parent := map[string]Hop{}
	queue := []walkItem{{from, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxHops {
			continue
		}
		adj, err := s.undirectedAdjacent(ctx, cur.id)
		if err != nil {
			return PathResult{}, err
		}
		for _, h := range adj {
			nbr := h.O
			if h.S != cur.id {
				nbr = h.S
			}
			if nbr == "" {
				continue
			}
			if _, ok := seen[nbr]; ok {
				continue
			}
			if len(seen) >= maxWalkNodes {
				return PathResult{}, ferr.New(ferr.KindRuntime, "knowledge", "path walk hit limit")
			}
			seen[nbr] = cur.depth + 1
			parent[nbr] = h
			if nbr == to {
				return reconstructPath(from, to, maxHops, parent)
			}
			queue = append(queue, walkItem{nbr, cur.depth + 1})
		}
	}
	return PathResult{}, ferr.New(ferr.KindRuntime, "knowledge", "path not found")
}

func reconstructPath(from, to string, maxHops int, parent map[string]Hop) (PathResult, error) {
	var hops []Hop
	cur := to
	guard := 0
	for cur != from {
		h, ok := parent[cur]
		if !ok {
			return PathResult{}, ferr.New(ferr.KindRuntime, "knowledge", "path not found")
		}
		hops = append(hops, h)
		if h.S == cur {
			cur = h.O
		} else {
			cur = h.S
		}
		guard++
		if guard > maxHops+1 {
			return PathResult{}, ferr.New(ferr.KindRuntime, "knowledge", "path not found")
		}
	}
	for i, j := 0, len(hops)-1; i < j; i, j = i+1, j-1 {
		hops[i], hops[j] = hops[j], hops[i]
	}
	return PathResult{Hops: hops}, nil
}

func (s *Store) undirectedAdjacent(ctx context.Context, id string) ([]Hop, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s, p, o, provenance FROM triples WHERE s = ? OR o = ? ORDER BY s,p,o`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hop
	for rows.Next() {
		var h Hop
		if err := rows.Scan(&h.S, &h.P, &h.O, &h.provenance); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) Neighborhood(ctx context.Context, id string, maxHops int) ([]Neighbor, error) {
	if maxHops <= 0 {
		maxHops = 2
	}
	seen := map[string]int{id: 0}
	queue := []walkItem{{id, 0}}
	out := []Neighbor{{ID: id, Depth: 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxHops {
			continue
		}
		neighbors, err := s.undirectedNeighborIDs(ctx, cur.id)
		if err != nil {
			return nil, err
		}
		for _, nbr := range neighbors {
			if nbr == "" {
				continue
			}
			if _, ok := seen[nbr]; ok {
				continue
			}
			if len(seen) >= maxWalkNodes {
				return nil, ferr.New(ferr.KindRuntime, "knowledge", "neighborhood walk hit limit")
			}
			depth := cur.depth + 1
			seen[nbr] = depth
			out = append(out, Neighbor{ID: nbr, Depth: depth})
			queue = append(queue, walkItem{nbr, depth})
		}
	}
	return out, nil
}

func (s *Store) undirectedNeighborIDs(ctx context.Context, id string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT CASE WHEN s = ? THEN o ELSE s END FROM triples WHERE s = ? OR o = ?`,
		id, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var nbr string
		if err := rows.Scan(&nbr); err != nil {
			return nil, err
		}
		out = append(out, nbr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes`).Scan(&st.Nodes); err != nil {
		return Stats{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM triples`).Scan(&st.Triples); err != nil {
		return Stats{}, err
	}
	return st, nil
}

func (s *Store) TriplesAmong(ctx context.Context, ids []string) ([]Hop, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := strings.Repeat("?,", len(ids))
	placeholders = placeholders[:len(placeholders)-1]
	query := `SELECT id, s, p, o, provenance FROM triples WHERE s IN (` + placeholders + `) AND o IN (` + placeholders + `) ORDER BY id`
	args := make([]any, 0, len(ids)*2)
	for i := 0; i < 2; i++ {
		for _, id := range ids {
			args = append(args, id)
		}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hop
	for rows.Next() {
		var id string
		var h Hop
		if err := rows.Scan(&id, &h.S, &h.P, &h.O, &h.provenance); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Callees follows at most two named call edges. The extractor only binds
// unique definitions in the caller's file. References have no binding.
func (s *Store) Callees(ctx context.Context, path, name string, line int) ([]string, error) {
	id := NodeID("symbol", symbolID(path, name, line))
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE calls(id,depth) AS (
SELECT ?,0 UNION SELECT t.o,c.depth+1 FROM calls c JOIN triples t ON t.s=c.id
WHERE t.p='calls' AND c.depth<2 AND t.o LIKE 'symbol:%')
SELECT n.label FROM calls c JOIN nodes n ON n.id=c.id
WHERE c.depth>0 AND n.id<>? AND instr(n.id,?)=1 GROUP BY n.id ORDER BY min(c.depth),n.id LIMIT 8`, id, id, NodeID("symbol", path+"#"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// Suggestions reads existing graph identities without triggering a rebuild.
type Suggestion struct{ Kind, ID, Label string }

func Suggestions(ctx context.Context, workspace, q string) ([]Suggestion, error) {
	path := DefaultPath(workspace)
	for _, p := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || p == path && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("unavailable graph")
		}
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT type,id,label FROM nodes WHERE type IN ('file','symbol') AND length(id)<=768 AND length(label)<=512 AND instr(lower(id),lower(?))>0 ORDER BY type,id LIMIT 48`, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Suggestion
	for rows.Next() {
		var v Suggestion
		if err := rows.Scan(&v.Kind, &v.ID, &v.Label); err != nil {
			return nil, err
		}
		v.ID = strings.TrimPrefix(v.ID, v.Kind+":")
		out = append(out, v)
	}
	return out, rows.Err()
}
