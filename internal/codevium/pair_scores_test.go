package codevium

import (
	"encoding/csv"
	"os"
	"strconv"
	"strings"
	"testing"
)

type pairScore struct {
	result string
	rank   visibleResult
}

type pairGrades struct {
	passes, falsePasses, invalid int
}

func (p *pairGrades) add(result string) {
	switch result {
	case "pass":
		p.passes++
	case "false-pass":
		p.falsePasses++
	case "invalid":
		p.invalid++
	}
}

// Recompute the published comparison from redacted receipts. Never pair a
// partial run, a different task order or a missing checkpoint with a control.
func TestPairScores(t *testing.T) {
	checkHoldouts(t)
	f, err := os.Open("../../docs/testing/pair-scores.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	n := len(holdouts) * 3
	if err != nil || len(rows) != 4*n+1 || strings.Join(rows[0], ",") != "arm,id,round,result,uncached_input,output,model_us,sandbox_us,total_us,visible" {
		t.Fatal("incomplete comparison", err)
	}
	var sides [2][]pairScore
	for block, arm := range []string{"writer", "review", "A", "B"} {
		var total pairGrades
		var counters [5]int64
		for i, r := range rows[1+block*n : 1+(block+1)*n] {
			if r[0] != arm || r[1] != holdouts[i%len(holdouts)].ID || r[2] != strconv.Itoa(1+i/len(holdouts)) {
				t.Fatal("unmatched row", arm, i)
			}
			switch r[3] {
			case "pass", "false-pass", "failed", "invalid":
			default:
				t.Fatal("incomplete grade", arm, i)
			}
			total.add(r[3])
			for j, field := range r[4:9] {
				if j < 2 && field == "unknown" {
					counters[j] = -1
					continue
				}
				v, err := strconv.ParseInt(field, 10, 64)
				if err != nil || v < 0 {
					t.Fatal("bad counter", arm, i)
				}
				if counters[j] >= 0 {
					counters[j] += v
				}
			}
			if block < 2 {
				if r[9] != "" {
					t.Fatal("control has a selection rank")
				}
				continue
			}
			rank, err := strconv.Atoi(r[9])
			if err != nil || rank < 0 || rank > int(matched) || (r[3] == "invalid" && rank != 0) {
				t.Fatal("bad visible rank", arm, i)
			}
			sides[block-2] = append(sides[block-2], pairScore{r[3], visibleResult(rank)})
		}
		want := pairGrades{passes: 48, falsePasses: 3}
		if arm == "review" {
			want = pairGrades{passes: 45, falsePasses: 9, invalid: 3}
		}
		if arm == "B" {
			want = pairGrades{passes: 51, falsePasses: 3, invalid: 3}
		}
		if total != want {
			t.Fatalf("%s grades differ from the report: %+v", arm, total)
		}
		t.Logf("%s %+v uncached=%d output=%d model_us=%d sandbox_us=%d total_us=%d", arm, total, counters[0], counters[1], counters[2], counters[3], counters[4])
	}
	result, ok := comparePair(sides[0], sides[1])
	want := pairComparison{both: 39, onlyA: 9, onlyB: 12, best: 60, missed: 3, pickedB: 9, ties: 45, selected: pairGrades{passes: 57, falsePasses: 3}}
	if !ok || result != want {
		t.Fatalf("paired results differ from the report: %+v", result)
	}
	t.Logf("pair %+v", result)
	for i, a := range sides[0] {
		b := sides[1][i]
		pick := choosePair(a.rank, b.rank)
		if a.result != "pass" || b.result != "pass" {
			t.Logf("%s round %d A=%s B=%s selected=%s", holdouts[i%len(holdouts)].ID, i/len(holdouts)+1, a.result, b.result, []string{"A", "B"}[pick])
		}
	}
}

type pairComparison struct {
	both, onlyA, onlyB, neither, best, missed, pickedB, ties int
	selected                                                 pairGrades
}

func comparePair(a, b []pairScore) (pairComparison, bool) {
	var result pairComparison
	if len(a) == 0 || len(a) != len(b) {
		return result, false
	}
	for i, left := range a {
		right := b[i]
		pick := choosePair(left.rank, right.rank)
		result.pickedB += pick
		if left.rank == right.rank {
			result.ties++
		}
		chosen := [2]pairScore{left, right}[pick]
		result.selected.add(chosen.result)
		switch {
		case left.result == "pass" && right.result == "pass":
			result.both++
		case left.result == "pass":
			result.onlyA++
		case right.result == "pass":
			result.onlyB++
		default:
			result.neither++
		}
	}
	result.best = len(a) - result.neither
	result.missed = result.best - result.selected.passes
	return result, true
}

func TestPairComparison(t *testing.T) {
	a := []pairScore{{"false-pass", matched}, {"invalid", noResult}, {"failed", executable}, {"pass", matched}}
	b := []pairScore{{"pass", matched}, {"pass", matched}, {"failed", executable}, {"pass", matched}}
	for _, partial := range [][]pairScore{nil, b[:3]} {
		if _, ok := comparePair(a, partial); ok {
			t.Fatal("scored missing checkpoint or incomplete block")
		}
	}
	got, ok := comparePair(a, b)
	if !ok || got.best != 3 || got.missed != 1 || got.neither != 1 || got.selected.passes != 2 || got.selected.falsePasses != 1 || got.pickedB != 1 || got.ties != 3 {
		t.Fatal(got)
	}
}
