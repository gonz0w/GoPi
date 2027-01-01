package codevium

import (
	"encoding/csv"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestMultiFileScores(t *testing.T) {
	f, err := os.Open("../../docs/testing/multi-file-scores.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 13 || len(multiCases) != 6 || strings.Join(rows[0], ",") != "model,id,result,calls,input,cached,output,model_us,check_us,peak_bytes" {
		t.Fatal("incomplete comparison", err)
	}
	for i, side := range []string{"qwen", "gemma"} {
		var totals [7]int64
		for j, c := range multiCases {
			row := rows[1+i*6+j]
			wantGrade := "pass"
			if side == "gemma" && c.id == "bits" {
				wantGrade = "behavior"
			}
			if row[0] != side || row[1] != c.id || row[2] != wantGrade {
				t.Fatal("unexpected grade or task", side, c.id)
			}
			var values [7]int64
			for k, field := range row[3:] {
				v, err := strconv.ParseInt(field, 10, 64)
				if err != nil || v < 0 {
					t.Fatal("invalid measurement", side, c.id)
				}
				values[k] = v
				if k == 6 {
					totals[k] = max(totals[k], v)
				} else {
					totals[k] += v
				}
			}
			if values[0] != 2 || values[1] == 0 || values[2] > values[1] || values[3] > 2048 || values[4] == 0 || values[5] == 0 || values[6] == 0 {
				t.Fatal("inconsistent measurements", side, c.id)
			}
		}
		want := [][7]int64{{12, 2194, 0, 442, 8798841, 15169951, 41812355530}, {12, 2110, 0, 469, 30090226, 15749627, 20053821210}}
		if totals != want[i] {
			t.Fatal("published usage changed", side, totals)
		}
	}
}
