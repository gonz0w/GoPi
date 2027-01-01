package codevium

import (
	"encoding/csv"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Replay the transfer sizes independently of the measured model and sandbox.
func TestIncrementalScores(t *testing.T) {
	checkHoldouts(t)
	f, err := os.Open("../../docs/testing/incremental-scores.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 43 || strings.Join(rows[0], ",") != "side,id,arm,result,repeat,sent_bytes,fragment_bytes,lookup_bytes,input,cached,uncached,output,prep_us,model_us,sandbox_us,verify_us,total_us" {
		t.Fatal("incomplete campaign", err)
	}
	type totals struct {
		pairGrades
		repeats  int
		counters [12]int64
	}
	sums := map[string]totals{}
	row := 0
	for block, side := range []string{"A", "B", "A", "B"} {
		for i, c := range incrementalCases() {
			_, seen, err := trialTransfer(c, side, "seed", seenTurn{})
			if err != nil {
				t.Fatal(err)
			}
			phase := "seed"
			if block >= 2 {
				phase = "return"
			}
			for _, arm := range trialOrder(i, side, phase, c.ID) {
				row++
				r := rows[row]
				if r[0] != side || r[1] != c.ID || r[2] != arm {
					t.Fatal("unexpected order", row)
				}
				sum := sums[arm]
				switch r[3] {
				case "pass", "false-pass", "failed", "invalid":
					sum.add(r[3])
				default:
					t.Fatal("ungraded", row)
				}
				if r[4] == "true" && arm != "seed" && r[3] != "invalid" {
					sum.repeats++
				} else if r[4] != "false" {
					t.Fatal("invalid repeat", row)
				}
				var n [12]int64
				for j, field := range r[5:] {
					v, err := strconv.ParseInt(field, 10, 64)
					if err != nil || v < 0 {
						t.Fatal("invalid counter", row, field)
					}
					n[j] = v
					sum.counters[j] += v
				}
				x, _, err := trialTransfer(c, side, arm, seen)
				if err != nil || x.arm != arm || n[0] != int64(x.sent) || n[1] != int64(len(x.fragment)) || n[2] != int64(x.lookup) {
					t.Fatal("transfer drift", row)
				}
				if n[3] != n[4]+n[5] || n[6] > 1024 || n[3]+n[6] > 8192 || n[11] < n[7]+n[8]+n[9]+n[10] {
					t.Fatal("inconsistent usage", row)
				}
				sums[arm] = sum
			}
		}
	}
	want := map[string][4]int{
		"seed":    {8, 1, 1, 0},
		"history": {9, 0, 1, 3},
		"summary": {9, 1, 0, 4},
		"delta":   {9, 1, 0, 4},
		"control": {0, 1, 1, 1},
	}
	for arm, sum := range sums {
		if [4]int{sum.passes, sum.falsePasses, sum.invalid, sum.repeats} != want[arm] {
			t.Fatal("report differs from receipts", arm)
		}
		t.Logf("%s %+v", arm, sum)
	}
}
