package codevium

import (
	"encoding/csv"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Check block completeness, role-specific labels, rubric grades and usage
// before summing results. Missing telemetry must never look like a zero.
func TestPoolRoleScores(t *testing.T) {
	// Pin the published counts independently of the rubric.
	want := []map[string]int{
		{"pass": 5, "false-pass": 1},
		{"pass": 6},
		{"match": 2, "other": 2, "invalid": 2},
		{"match": 3, "other": 3},
		{"match": 1, "other": 2, "invalid": 3},
		{"match": 2, "other": 4},
	}
	checkRoleScores(t, "pool-scores.csv", roleCases, roleBlocks, want)
}

func TestGemmaScores(t *testing.T) {
	checkGemmaScores(t)
}

func checkGemmaScores(t *testing.T) [][]string {
	t.Helper()
	return checkExpandedScores(t, "gemma-scores.csv", "B", map[string]int{"pass": 19, "false-pass": 2, "failed": 3},
		[4][2]int{{5, 3}, {5, 5}, {6, 6}, {5, 5}})
}

func TestQwenScores(t *testing.T) {
	qwen := checkExpandedScores(t, "qwen-scores.csv", "A", map[string]int{"pass": 14, "false-pass": 8, "failed": 2},
		[4][2]int{{6, 4}, {6, 4}, {4, 3}, {6, 3}})
	gemma := checkGemmaScores(t)
	// Both tables have already matched the same ordered fixture IDs.
	var both int
	var qwenOnly, gemmaOnly, neither []string
	for i, row := range qwen {
		q, g := row[3] == "pass", gemma[i][3] == "pass"
		switch {
		case q && g:
			both++
		case q:
			qwenOnly = append(qwenOnly, row[2])
		case g:
			gemmaOnly = append(gemmaOnly, row[2])
		default:
			neither = append(neither, row[2])
		}
	}
	if both != 13 || !slices.Equal(qwenOnly, []string{"signed-even"}) ||
		!slices.Equal(gemmaOnly, []string{"cost-bundle", "time-shift", "time-bus", "time-rest", "digit-gray", "digit-flips"}) ||
		!slices.Equal(neither, []string{"signed-floor", "signed-ceil", "cost-seats", "digit-alt"}) {
		t.Fatal("paired outcomes changed", both, qwenOnly, gemmaOnly, neither)
	}
}

func checkExpandedScores(t *testing.T, file, side string, counts map[string]int, families [4][2]int) [][]string {
	t.Helper()
	cases := gemmaCases()
	rows := checkRoleScores(t, file, cases, []roleBlock{{"implementation", side}}, []map[string]int{counts})
	// Compare first-example and full acceptance within each family.
	for i, want := range families {
		var got [2]int
		for _, row := range rows[i*6 : i*6+6] {
			switch row[3] {
			case "pass":
				got[1]++
				fallthrough
			case "false-pass":
				got[0]++
			}
		}
		if got != want {
			t.Fatal("family scores changed", cases[i*6].id, got)
		}
	}
	return rows
}

func checkRoleScores(t *testing.T, file string, cases []roleCase, blocks []roleBlock, want []map[string]int) [][]string {
	t.Helper()
	f, err := os.Open("../../docs/testing/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 1+len(cases)*len(blocks) || strings.Join(rows[0], ",") != "role,side,id,result,label,input,cached,output,model_us,check_us,peak_bytes" {
		t.Fatal("incomplete role comparison", err)
	}
	for i, b := range blocks {
		var totals [6]int64
		counts := map[string]int{}
		for j, c := range cases {
			n := 1 + i*len(cases) + j
			row := rows[n]
			if row[0] != b.role || row[1] != b.side || row[2] != c.id {
				t.Fatal("block order", n)
			}
			result, label := row[3], row[4]
			limit := int64(64)
			if b.role == "implementation" {
				limit = 1024
				if label != "" || !slices.Contains([]string{"failed", "false-pass", "invalid", "pass"}, result) {
					t.Fatal("invalid edit grade", n)
				}
			} else {
				labels := []string{"", "unknown", "boundary", "invalid-input", "regression"}
				if b.role == "review" {
					labels = []string{"", "unknown", "correctness", "compatibility", "maintainability"}
				}
				if !slices.Contains(labels, label) || result != c.grade(b.role, label) {
					t.Fatal("unexpected advisory grade", n)
				}
			}
			counts[result]++
			var values [6]int64
			for k, field := range row[5:] {
				if field == "unknown" && (k < 3 || k == 5) {
					values[k], totals[k] = -1, -1
					continue
				}
				v, err := strconv.ParseInt(field, 10, 64)
				if err != nil || v < 0 {
					t.Fatal("invalid measurement", n)
				}
				values[k] = v
				if totals[k] >= 0 {
					if k == 5 {
						totals[k] = max(totals[k], v)
					} else {
						totals[k] += v
					}
				}
			}
			if values[0] >= 0 && values[1] > values[0] || values[2] > limit || values[3] == 0 || b.role != "implementation" && values[4] != 0 {
				t.Fatal("inconsistent role measurements", n)
			}
		}
		if !maps.Equal(counts, want[i]) {
			t.Fatal("published counts changed", b, counts)
		}
		t.Log(b, counts, totals)
	}
	return rows[1:]
}
