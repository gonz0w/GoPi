package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"forge/internal/ferr"
)

// lifecycleTypes are replaced by MaintainLife. file/symbol/package stay.
var lifecycleTypes = []string{
	"project",
	"brief",
	"research_report",
	"milestone",
	"phase",
	"task",
	"acceptance_criterion",
	"claim",
	"attempt",
	"evidence",
	"verification_result",
	"decision",
}

func lifecycleTypeIN() (placeholders string, args []any) {
	ph := make([]string, len(lifecycleTypes))
	args = make([]any, len(lifecycleTypes))
	for i, t := range lifecycleTypes {
		ph[i] = "?"
		args[i] = t
	}
	return strings.Join(ph, ","), args
}

func isCodeType(typ string) bool {
	return typ == "file" || typ == "symbol" || typ == "package" || typ == "reference" || typ == "module"
}

const (
	maxNodes   = 50000
	maxTriples = 200000
)

type CodeSource interface {
	Generation(context.Context) string
	Files(context.Context) ([]IndexedFile, error)
	Symbols(context.Context) ([]CodeSymbol, error)
}

type LifeSource interface {
	Snapshot(context.Context) (LifeSnapshot, error)
}

type IndexedFile struct {
	Path     string
	Language string
	Hash     string
	Facts    []CodeFact
}

type CodeSymbol struct {
	Name string
	Kind string
	File string
	Line int
}

type LifeBrief struct {
	ID    string
	Label string
}

type LifeReport struct {
	ID    string
	Label string
}

type LifeMilestone struct {
	ID    string
	Title string
}

type LifePhase struct {
	ID          string
	MilestoneID string
	Title       string
}

type LifeTask struct {
	ID        string
	PhaseID   string
	Title     string
	Status    string
	DependsOn []string
}

type LifeCriterion struct {
	ID     string
	TaskID string
	Text   string
}

type LifeClaim struct {
	ID        string
	TaskID    string
	AttemptID string
	Settled   bool
}

type LifeAttempt struct {
	ID      string
	ClaimID string
	TaskID  string
}

type LifeEvidence struct {
	ID          string
	TaskID      string
	AttemptID   string
	CriterionID string
	Kind        string
	URI         string
}

type LifeVerification struct {
	ID     string
	TaskID string
}

type LifeJournal struct {
	ID         string
	EntityType string
	EntityID   string
	ToStatus   string
}

type LifeSnapshot struct {
	ProjectID     string
	Briefs        []LifeBrief
	Reports       []LifeReport
	Milestones    []LifeMilestone
	Phases        []LifePhase
	Tasks         []LifeTask
	Criteria      []LifeCriterion
	Claims        []LifeClaim
	Attempts      []LifeAttempt
	Evidence      []LifeEvidence
	Verifications []LifeVerification
	Journal       []LifeJournal
}

type nodeRec struct {
	id, typ, label, attrs string
}

type tripleRec struct {
	id, s, p, o string
	evidence    []citation
}

type graph struct {
	nodes   map[string]nodeRec
	triples map[string]tripleRec
}

func newGraph() *graph {
	return &graph{
		nodes:   map[string]nodeRec{},
		triples: map[string]tripleRec{},
	}
}

func (g *graph) addNode(typ, id, label string) {
	if !AllowedType(typ) || id == "" {
		return
	}
	if label == "" {
		label = id
	}
	nid := NodeID(typ, id)
	if _, ok := g.nodes[nid]; ok {
		return
	}
	g.nodes[nid] = nodeRec{id: nid, typ: typ, label: label, attrs: "{}"}
}

func (g *graph) addTriple(sType, sID, p, oType, oID string, evidence ...citation) {
	if !AllowedPredicate(p) || !AllowedType(sType) || !AllowedType(oType) {
		return
	}
	if sID == "" || oID == "" {
		return
	}
	s := NodeID(sType, sID)
	o := NodeID(oType, oID)
	if _, ok := g.nodes[s]; !ok {
		return
	}
	if _, ok := g.nodes[o]; !ok {
		return
	}
	tid := TripleID(s, p, o)
	if len(evidence) == 0 {
		evidence = []citation{{Source: s, Confidence: Extracted}}
	}
	tr := g.triples[tid]
	if tr.id == "" {
		tr = tripleRec{id: tid, s: s, p: p, o: o}
	}
	for _, ev := range evidence {
		if len(tr.evidence) >= 16 {
			break
		}
		if n := len(tr.evidence); n == 0 || tr.evidence[n-1] != ev {
			tr.evidence = append(tr.evidence, ev)
		}
	}
	g.triples[tid] = tr
}

func (s *Store) Rebuild(ctx context.Context, code CodeSource, life LifeSource) error {
	files, err := code.Files(ctx)
	if err != nil {
		return fmt.Errorf("knowledge: code files: %w", err)
	}
	symbols, err := code.Symbols(ctx)
	if err != nil {
		return fmt.Errorf("knowledge: code symbols: %w", err)
	}
	snap, err := life.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("knowledge: life snapshot: %w", err)
	}
	g := newGraph()
	extractCode(g, files, symbols)
	extractLife(g, snap, files)
	if len(g.nodes) > maxNodes || len(g.triples) > maxTriples {
		return ferr.New(ferr.KindRuntime, "knowledge", "cap exceeded")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("knowledge: begin rebuild: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM triples`); err != nil {
		return fmt.Errorf("knowledge: clear triples: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM nodes`); err != nil {
		return fmt.Errorf("knowledge: clear nodes: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_fts`); err != nil {
		return fmt.Errorf("knowledge: clear node_fts: %w", err)
	}
	for _, n := range g.nodes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes(id, type, label, attrs) VALUES(?,?,?,?)`, n.id, n.typ, n.label, n.attrs); err != nil {
			return fmt.Errorf("knowledge: insert node: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_fts(id, label) VALUES(?,?)`, n.id, n.label); err != nil {
			return fmt.Errorf("knowledge: insert node_fts: %w", err)
		}
	}
	for _, tr := range g.triples {
		if _, err := tx.ExecContext(ctx, `INSERT INTO triples(id, s, p, o, provenance) VALUES(?,?,?,?,?)`, tr.id, tr.s, tr.p, tr.o, provenance(tr.evidence)); err != nil {
			return fmt.Errorf("knowledge: insert triple: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO graph_features(name) VALUES('syntax-v2')"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("knowledge: commit rebuild: %w", err)
	}
	slog.Info("knowledge rebuilt", "nodes", len(g.nodes), "triples", len(g.triples))
	return nil
}

func (s *Store) MaintainCode(ctx context.Context, files []IndexedFile, symbols []CodeSymbol, dirty []string) error {
	if len(dirty) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("knowledge: begin maintain code: %w", err)
	}
	defer tx.Rollback()

	for _, path := range dirty {
		if path == "" {
			continue
		}
		fileID := NodeID("file", path)
		symbolPrefix := NodeID("symbol", path+"#")
		if _, err := tx.ExecContext(ctx, `DELETE FROM triples WHERE s = ? OR o = ? OR instr(s, ?) = 1 OR instr(o, ?) = 1`, fileID, fileID, symbolPrefix, symbolPrefix); err != nil {
			return fmt.Errorf("knowledge: delete code triples: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_fts WHERE id = ? OR instr(id, ?) = 1`, fileID, symbolPrefix); err != nil {
			return fmt.Errorf("knowledge: delete code node_fts: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ? OR (type = 'symbol' AND instr(id, ?) = 1)`, fileID, symbolPrefix); err != nil {
			return fmt.Errorf("knowledge: delete code nodes: %w", err)
		}
	}

	// Shared references survive while any unchanged file still points to them.
	const orphan = "type IN ('module','reference','package') AND NOT EXISTS (SELECT 1 FROM triples WHERE o=nodes.id)"
	if _, err := tx.ExecContext(ctx, "DELETE FROM node_fts WHERE id IN (SELECT id FROM nodes WHERE "+orphan+")"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM nodes WHERE "+orphan); err != nil {
		return err
	}

	dirtySet := make(map[string]struct{}, len(dirty))
	for _, path := range dirty {
		if path != "" {
			dirtySet[path] = struct{}{}
		}
	}
	keepFiles := make([]IndexedFile, 0, len(files))
	for _, f := range files {
		if _, ok := dirtySet[f.Path]; ok {
			keepFiles = append(keepFiles, f)
		}
	}
	keepSymbols := make([]CodeSymbol, 0, len(symbols))
	for _, sy := range symbols {
		if _, ok := dirtySet[sy.File]; ok {
			keepSymbols = append(keepSymbols, sy)
		}
	}

	g := newGraph()
	extractCode(g, keepFiles, keepSymbols)
	for _, n := range g.nodes {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO nodes(id, type, label, attrs) VALUES(?,?,?,?)`, n.id, n.typ, n.label, n.attrs); err != nil {
			return fmt.Errorf("knowledge: insert node: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_fts WHERE id=?`, n.id); err != nil {
			return fmt.Errorf("knowledge: refresh node_fts: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_fts(id, label) VALUES(?,?)`, n.id, n.label); err != nil {
			return fmt.Errorf("knowledge: insert node_fts: %w", err)
		}
	}
	for _, tr := range g.triples {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO triples(id, s, p, o, provenance) VALUES(?,?,?,?,?)`, tr.id, tr.s, tr.p, tr.o, provenance(tr.evidence)); err != nil {
			return fmt.Errorf("knowledge: insert triple: %w", err)
		}
	}

	var nodeCount, tripleCount int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM nodes`).Scan(&nodeCount); err != nil {
		return fmt.Errorf("knowledge: count nodes: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM triples`).Scan(&tripleCount); err != nil {
		return fmt.Errorf("knowledge: count triples: %w", err)
	}
	if nodeCount > maxNodes || tripleCount > maxTriples {
		return ferr.New(ferr.KindRuntime, "knowledge", "cap exceeded")
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("knowledge: commit maintain code: %w", err)
	}
	slog.Info("knowledge code maintained", "paths", len(dirty))
	return nil
}

func (s *Store) MaintainLife(ctx context.Context, snap LifeSnapshot, files []IndexedFile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("knowledge: begin maintain life: %w", err)
	}
	defer tx.Rollback()

	inList, typeArgs := lifecycleTypeIN()
	tripleArgs := append(append([]any{}, typeArgs...), typeArgs...)
	if _, err := tx.ExecContext(ctx, `DELETE FROM triples WHERE s IN (SELECT id FROM nodes WHERE type IN (`+inList+`)) OR o IN (SELECT id FROM nodes WHERE type IN (`+inList+`))`, tripleArgs...); err != nil {
		return fmt.Errorf("knowledge: delete life triples: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_fts WHERE id IN (SELECT id FROM nodes WHERE type IN (`+inList+`))`, typeArgs...); err != nil {
		return fmt.Errorf("knowledge: delete life node_fts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE type IN (`+inList+`)`, typeArgs...); err != nil {
		return fmt.Errorf("knowledge: delete life nodes: %w", err)
	}

	g := newGraph()
	for _, f := range files {
		if f.Path != "" {
			g.addNode("file", f.Path, f.Path)
		}
	}
	extractLife(g, snap, files)

	n := 0
	for _, rec := range g.nodes {
		if isCodeType(rec.typ) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO nodes(id, type, label, attrs) VALUES(?,?,?,?)`, rec.id, rec.typ, rec.label, rec.attrs); err != nil {
			return fmt.Errorf("knowledge: insert node: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_fts WHERE id=?`, rec.id); err != nil {
			return fmt.Errorf("knowledge: refresh node_fts: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_fts(id, label) VALUES(?,?)`, rec.id, rec.label); err != nil {
			return fmt.Errorf("knowledge: insert node_fts: %w", err)
		}
		n++
	}
	for _, tr := range g.triples {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO triples(id, s, p, o, provenance) VALUES(?,?,?,?,?)`, tr.id, tr.s, tr.p, tr.o, provenance(tr.evidence)); err != nil {
			return fmt.Errorf("knowledge: insert triple: %w", err)
		}
	}

	var nodeCount, tripleCount int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM nodes`).Scan(&nodeCount); err != nil {
		return fmt.Errorf("knowledge: count nodes: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM triples`).Scan(&tripleCount); err != nil {
		return fmt.Errorf("knowledge: count triples: %w", err)
	}
	if nodeCount > maxNodes || tripleCount > maxTriples {
		return ferr.New(ferr.KindRuntime, "knowledge", "cap exceeded")
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("knowledge: commit maintain life: %w", err)
	}
	slog.Info("knowledge life maintained", "nodes", n)
	return nil
}

func (s *Store) RelinkURIFiles(ctx context.Context, snap LifeSnapshot, files []IndexedFile) error {
	if len(snap.Evidence) == 0 {
		return nil
	}
	indexed := make(map[string]struct{}, len(files))
	for _, f := range files {
		if f.Path != "" {
			indexed[f.Path] = struct{}{}
		}
	}
	for _, e := range snap.Evidence {
		if e.ID == "" || e.URI == "" {
			continue
		}
		if _, ok := indexed[e.URI]; !ok {
			continue
		}
		subj := NodeID("evidence", e.ID)
		obj := NodeID("file", e.URI)
		tid := TripleID(subj, "uri_file", obj)
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO triples(id, s, p, o, provenance) VALUES(?,?,?,?,?)`, tid, subj, "uri_file", obj, provenance([]citation{{Source: subj, Confidence: Extracted}})); err != nil {
			return fmt.Errorf("knowledge: relink uri_file: %w", err)
		}
	}
	return nil
}

type citation struct {
	Source     string     `json:"source"`
	Line       int        `json:"line,omitempty"`
	Confidence Confidence `json:"confidence"`
}

func provenance(evidence []citation) string {
	data, _ := json.Marshal(evidence) // Only strings and integers.
	return string(data)
}
