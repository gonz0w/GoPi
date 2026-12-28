package codevium

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/provider/openai"
)

// Only approved inputs cross this boundary. In particular the picker has no
// handle to the driver, expected results, grade history or working directory.
type graphTask struct {
	goal, class, diagnostic string
	files                   map[string]string
}

type graphDecision struct {
	project, revision string
	version           int
	digest            [32]byte
}

func (g graphTask) decision(s Status) graphDecision {
	raw, _ := json.Marshal([]any{g.goal, g.class, g.files, g.diagnostic, conventions[g.class]})
	return graphDecision{s.Project, s.Baseline, 1, sha256.Sum256(raw)}
}

// Synthetic conventions apply uniformly by domain, including calibration.
// They contain no observed candidate, failed holdout or grading example.
var conventions = map[string]string{
	"capacity": "Count only occupied resources. Rejected counting an empty remainder as another allocation.",
	"ledger":   "Keep values in integer units. Rejected floating point because conversions can lose precision.",
	"schedule": "Check interval endpoints. Rejected assuming the first event happens at time zero.",
	"encoding": "Use the declared representation. Rejected assuming all digit operations use base ten.",
	"signal":   "Check the specified range before transforming a value. Rejected assuming signals are always positive.",
}

type graphFact struct{ kind, cite, text string }
type graphPick struct {
	fragment        string
	chosen, omitted []string
}

func (g graphTask) selectFacts(s Status, d *graphDecision, drop string, compact bool) (graphPick, error) {
	var out graphPick
	if !s.allowed("agent-a", "pkg/solve.go") || g.files["pkg/solve.go"] == "" {
		return out, denied
	}
	for path := range g.files {
		if !fs.ValidPath(path) || !strings.HasSuffix(path, ".go") || !s.covers(path) {
			return out, denied
		}
	}
	if d != nil && (*d != g.decision(s) || conventions[g.class] == "") {
		return out, denied
	}

	// Resolve object identity before ranking. Keep same-name locals out of
	// package edges. The closed fixtures never import external packages.
	set := token.NewFileSet()
	var files []*ast.File
	for path, src := range g.files {
		f, err := parser.ParseFile(set, path, src, 0)
		if err != nil {
			return out, badSource
		}
		files = append(files, f)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	pkg, err := new(types.Config).Check("fixture/pkg", set, files, info)
	if err != nil {
		return out, ambiguousContext
	}
	target := pkg.Scope().Lookup("Solve")
	if target == nil || set.Position(target.Pos()).Filename != "pkg/solve.go" {
		return out, badSource
	}

	nodes := map[types.Object]ast.Node{}
	for _, f := range files {
		for _, decl := range f.Decls {
			switch n := decl.(type) {
			case *ast.FuncDecl:
				nodes[info.Defs[n.Name]] = n
			case *ast.GenDecl:
				for _, spec := range n.Specs {
					if t, ok := spec.(*ast.TypeSpec); ok {
						nodes[info.Defs[t.Name]] = n
					}
				}
			}
		}
	}
	edges := map[types.Object]map[types.Object]bool{}
	for obj, n := range nodes {
		edges[obj] = map[types.Object]bool{}
		ast.Inspect(n, func(node ast.Node) bool {
			if id, ok := node.(*ast.Ident); ok {
				if used := info.Uses[id]; nodes[used] != nil {
					edges[obj][used] = true
				}
			}
			return true
		})
	}
	terms := strings.FieldsFunc(g.goal, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') })
	kinds := map[types.Object]string{target: "target"}
	for obj, refs := range edges {
		if obj == target {
			continue
		}
		if refs[target] {
			kinds[obj] = "caller"
			if strings.HasSuffix(set.Position(obj.Pos()).Filename, "_test.go") && strings.HasPrefix(obj.Name(), "Test") {
				kinds[obj] = "test"
			}
		} else if slices.Contains(terms, obj.Name()) {
			kinds[obj] = "named"
		}
	}
	for changed := true; changed; {
		changed = false
		for obj := range kinds {
			for use := range edges[obj] {
				if kinds[use] == "" {
					kinds[use] = "dependency"
					if _, ok := use.(*types.TypeName); ok {
						kinds[use] = "type"
					}
					changed = true
				}
			}
		}
	}
	ranked := []string{"target", "named", "dependency", "type", "caller", "test", "diagnostic", "decision"}
	var facts []graphFact
	for obj, n := range nodes {
		start, end := set.Position(n.Pos()), set.Position(n.End())
		cite := fmt.Sprintf("%s:%d:%d", strings.TrimPrefix(start.Filename, "pkg/"), start.Line, start.Column)
		if kinds[obj] == "" {
			out.omitted = append(out.omitted, "unlinked:"+obj.Name())
			continue
		}
		facts = append(facts, graphFact{kinds[obj], cite, g.files[start.Filename][start.Offset:end.Offset]})
	}
	if g.diagnostic != "" {
		loc := witness(g.diagnostic)
		path, line, ok := strings.Cut(loc, ":")
		num, err := strconv.Atoi(line)
		src := g.files["pkg/"+path]
		if !ok || err != nil || src == "" || num > len(strings.Split(strings.TrimSpace(src), "\n")) || strings.Contains(g.diagnostic, "\n") {
			return graphPick{}, denied
		}
		msg := g.diagnostic
		if compact {
			msg = "failed"
		}
		facts = append(facts, graphFact{"diagnostic", loc, msg})
	}
	if d != nil {
		facts = append(facts, graphFact{"decision", "v1", conventions[g.class]})
	}
	slices.SortFunc(facts, func(a, b graphFact) int {
		if a.kind != b.kind {
			return slices.Index(ranked, a.kind) - slices.Index(ranked, b.kind)
		}
		return strings.Compare(a.cite+" "+a.text, b.cite+" "+b.text)
	})
	for _, k := range ranked {
		present := false
		for _, f := range facts {
			if f.kind != k {
				continue
			}
			present = true
			line := k + " " + f.cite + " " + f.text + "\n"
			if k == drop || len(out.fragment)+len(line) > 512 {
				out.omitted = append(out.omitted, k+":"+f.cite)
				continue
			}
			out.fragment += line
			out.chosen = append(out.chosen, k+":"+f.cite)
		}
		if !present {
			out.omitted = append(out.omitted, "absent:"+k)
		}
	}
	slices.Sort(out.omitted)
	return out, nil
}

func graphInput(c holdoutCase) graphTask {
	return graphTask{goal: c.Goal, class: c.Class, files: map[string]string{"pkg/solve.go": solveSource, "pkg/rules.go": c.rules()}}
}

func graphArm(c holdoutCase, arm string) (graphPick, error) {
	g := graphInput(c)
	s := readyTask()
	switch arm {
	case "graph":
		return g.selectFacts(s, nil, "", false)
	case "evidence":
		d := g.decision(s)
		return g.selectFacts(s, &d, "", false)
	}
	return graphPick{}, denied
}

func TestGraphSelections(t *testing.T) {
	checkHoldouts(t)
	for _, c := range holdouts {
		a, err := graphArm(c, "graph")
		if err != nil {
			t.Fatal(err)
		}
		b, err := graphArm(c, "evidence")
		if err != nil || b.fragment != a.fragment+"decision v1 "+conventions[c.Class]+"\n" || len(b.fragment) > 512 || strings.Contains(b.fragment, "LegacyLimit") || strings.Contains(b.fragment, "Previous") {
			t.Fatal(c.ID, err, b)
		}
		if !strings.Contains(a.fragment, "target ") || !strings.Contains(a.fragment, "named ") {
			t.Fatal("target or seed missing", c.ID, a)
		}
		t.Logf("selection:%s,%d,%d,%s,%s,%d", c.ID, len(a.fragment), len(b.fragment), strings.Join(a.chosen, "|"), strings.Join(a.omitted, "|"), len(c.source()))
	}
}

func TestGraphTrial(t *testing.T) {
	name := os.Getenv("FORGE_GRAPH_MODEL")
	if name == "" {
		t.Skip("requires local model and Docker")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_GRAPH_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid port")
	}
	checkHoldouts(t)
	arm := os.Getenv("FORGE_GRAPH_ARM")
	m := openai.NewLoopback(name, uint16(port))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
	defer cancel()
	for round := 1; round <= 3; round++ {
		for _, c := range holdouts {
			start := time.Now()
			pick, err := graphArm(c, arm)
			if err != nil {
				t.Fatal(err)
			}
			prep := time.Since(start).Microseconds()
			score, err := scoreFragment(ctx, m, c, pick.fragment, holdoutSandbox(t))
			t.Logf("row:%s,%s,%d,%s,%s,%s,%s,%s,%d,%d,%d,%d,%d", arm, c.ID, round, score.outcome, score.input, score.cached, score.uncached, score.output, prep, score.modelUS, score.sandboxUS, score.verifyUS, time.Since(start).Microseconds())
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestGraphCalibration(t *testing.T) {
	for _, domain := range []string{"ledger", "signal"} {
		g := graphTask{class: domain, goal: "Use Unit", files: map[string]string{
			"pkg/solve.go":      "package p\nfunc Solve(n int)int{return adjust(n)}",
			"pkg/lib.go":        "package p\ntype Count int\nfunc Unit()int{return 2}\nfunc adjust(n int)int{return int(Count(n))}\nfunc Call()int{return Solve(3)}",
			"pkg/check_test.go": "package p\nfunc TestUnit(){if Solve(3)!=6{panic(0)}}",
		}, diagnostic: "check_test.go:2: got 3 want 6"}
		if domain == "signal" {
			g.files["pkg/lib.go"] = strings.Replace(g.files["pkg/lib.go"], "return 2", "return 4", 1)
			g.files["pkg/check_test.go"] = strings.Replace(g.files["pkg/check_test.go"], "!=6", "!=12", 1)
			g.diagnostic = "check_test.go:2: got 3 want 12"
		}
		s := readyTask()
		d := g.decision(s)
		full, err := g.selectFacts(s, &d, "", false)
		if err != nil || len(full.chosen) != 8 {
			t.Fatal(domain, err, full)
		}
		for _, k := range []string{"target", "named", "dependency", "type", "caller", "test", "diagnostic", "decision"} {
			p, err := g.selectFacts(s, &d, k, false)
			if err != nil || len(p.chosen) != 7 || strings.Contains("\n"+p.fragment, "\n"+k+" ") {
				t.Fatal(k, err, p)
			}
			t.Logf("drop=%s class=%s bytes=%d", k, domain, len(p.fragment))
		}
		compact, err := g.selectFacts(s, &d, "", true)
		if err != nil || strings.Contains(compact.fragment, "got 3") || !strings.Contains(compact.fragment, "check_test.go:2 failed") {
			t.Fatal(compact, err)
		}
		t.Logf("class=%s exact=%d compact=%d", domain, len(full.fragment), len(compact.fragment))
		for _, mode := range []string{"duplicate", "stale", "dependency", "project", "revoke", "narrow", "ungranted", "traversal", "badDiagnostic"} {
			bad := g
			bad.files = map[string]string{}
			for p, b := range g.files {
				bad.files[p] = b
			}
			record, status := d, readyTask()
			switch mode {
			case "duplicate":
				bad.files["pkg/more.go"] = "package p\nfunc Unit()int{return 3}"
				record = bad.decision(status)
			case "stale":
				record.version++
			case "dependency":
				bad.files["pkg/lib.go"] += "\n"
			case "project":
				status.Project = "other"
			case "revoke":
				status.Task.Cancelled = true
			case "narrow":
				status.Task.Checkpoint.Grant.Paths = []string{"pkg/solve.go"}
			case "traversal":
				bad.files["pkg/../unapproved.go"] = "package p\nfunc Hidden(){}"
				record = bad.decision(status)
			case "badDiagnostic":
				bad.diagnostic = "absent.go:1: not in scope"
				record = bad.decision(status)
			case "ungranted":
				bad.files["other/hidden.go"] = "package p\nfunc Hidden(){}"
				record = bad.decision(status)
			}
			pick, err := bad.selectFacts(status, &record, "", false)
			if err == nil || pick.fragment != "" || len(pick.chosen)+len(pick.omitted) > 0 {
				t.Fatal(mode)
			}
		}
	}
}

func TestGraphScoreTable(t *testing.T) {
	raw, err := os.ReadFile("../../docs/testing/graph-scores.csv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(rows) != 121 || rows[0] != "arm,id,round,result,input,cached,uncached,output,selection_us,model_us,sandbox_us,verify_us,total_us" {
		t.Fatal("incomplete comparison")
	}
	for i, row := range rows[1:] {
		f := strings.Split(row, ",")
		if len(f) != 13 || f[0] != []string{"graph", "evidence"}[i/60] || f[1] != holdouts[i%20].ID || f[2] != strconv.Itoa(1+i%60/20) {
			t.Fatal("row order", i)
		}
		switch f[3] {
		case "pass", "failed", "invalid", "false-pass":
		default:
			t.Fatal("unexpected grade", i)
		}
		for _, v := range f[4:] {
			if _, err := strconv.ParseUint(v, 10, 64); err != nil {
				t.Fatal("missing measured value", i)
			}
		}
		in, _ := strconv.Atoi(f[4])
		cached, _ := strconv.Atoi(f[5])
		uncached, _ := strconv.Atoi(f[6])
		if in != cached+uncached {
			t.Fatal("inconsistent token count", i)
		}
	}
}
