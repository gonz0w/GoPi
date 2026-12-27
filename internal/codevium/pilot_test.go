package codevium

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"forge/internal/config"
	"forge/internal/provider/openai"
	"forge/internal/sandbox"
)

// The model sees only the request and source. The host adds the oracle after
// inference and never loads or executes generated Go in the test process.
var pilotCases = []struct {
	goal             string
	inputs, expected [3]int
}{
	{"Return the absolute value of n.", [3]int{-9, 0, 8}, [3]int{9, 0, 8}},
	{"Clamp n to [0,10].", [3]int{-5, 4, 12}, [3]int{0, 4, 10}},
	{"Return -1, 0 or 1 according to the sign of n.", [3]int{-3, 0, 70}, [3]int{-1, 0, 1}},
	{"Return 1 for even integers, otherwise 0.", [3]int{-3, 0, 4}, [3]int{0, 1, 1}},
	{"Return the square of n.", [3]int{-5, 0, 7}, [3]int{25, 0, 49}},
	{"Return the number of decimal digits, excluding the sign.", [3]int{-100, 0, 99}, [3]int{3, 1, 2}},
	{"Return the sum of integers from 1 through n. Return 0 for n below 1.", [3]int{-1, 1, 10}, [3]int{0, 1, 55}},
	{"Return factorial of n, or zero for negative inputs.", [3]int{-1, 0, 6}, [3]int{0, 1, 720}},
	{"Return the sum of decimal digits ignoring the sign.", [3]int{-70, 0, 123}, [3]int{7, 0, 6}},
	{"Reverse decimal digits and preserve the sign.", [3]int{-120, 0, 315}, [3]int{-21, 0, 513}},
	{"Count one bits in nonnegative n.", [3]int{0, 8, 15}, [3]int{0, 1, 4}},
	{"Return the nonnegative remainder modulo seven.", [3]int{-8, 0, 12}, [3]int{6, 0, 5}},
	{"Return ceiling of n divided by 3 for all signed inputs.", [3]int{-7, 0, 10}, [3]int{-2, 0, 4}},
	{"Return 1 for positive powers of two, otherwise 0.", [3]int{0, 1, 15}, [3]int{0, 1, 0}},
	{"Return 1 for Gregorian leap years, otherwise 0.", [3]int{1900, 2000, 2024}, [3]int{0, 1, 1}},
	{"Return the nth Fibonacci number starting with F(0)=0.", [3]int{0, 1, 10}, [3]int{0, 1, 55}},
	{"Round nonnegative n up to the next multiple of eight, leaving multiples unchanged.", [3]int{0, 8, 17}, [3]int{0, 8, 24}},
	{"Return integer floor of square root for nonnegative n. Use no imports.", [3]int{0, 10, 81}, [3]int{0, 3, 9}},
	{"Return 1 if n is prime, otherwise 0.", [3]int{1, 2, 49}, [3]int{0, 1, 0}},
	{"Return minutes since midnight modulo one day for any signed minute offset.", [3]int{-1, 1440, 1500}, [3]int{1439, 0, 60}},
}

func TestLocalPilot(t *testing.T) {
	name := os.Getenv("FORGE_PILOT_MODEL")
	if name == "" {
		t.Skip("requires an operator-selected local server and Docker")
	}
	port, err := strconv.ParseUint(os.Getenv("FORGE_PILOT_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid loopback port")
	}
	m := openai.NewLoopback(name, uint16(port))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module pilot\n\ngo 1.26.0\n")
	const fn = "func Solve(n int) int { return 0 }"
	const src = "package pilot\n\nfunc Unrelated(n int) int { return n * 2 }\n\n" + fn + "\n"
	type score struct {
		elapsed           []time.Duration
		generated, passes [20]int
	}
	var scores [2]score
	slots := map[string][2]int{}
	for rep := range 3 {
		for i, tc := range pilotCases {
			for turn := range 2 {
				strategy := (turn + i + rep) % 2
				record := &scores[strategy]
				start := time.Now()
				body, err := fill(ctx, m, tc.goal, []string{src, fn}[strategy])
				record.elapsed = append(record.elapsed, time.Since(start))
				if err != nil && err != badEdit {
					t.Fatal(err)
				}
				if err != nil {
					continue
				}
				candidate, err := replaceBody([]byte(src), "Solve", body)
				if err != nil {
					continue
				}
				record.generated[i]++
				dir := fmt.Sprintf("s%dcase%02dr%d", strategy, i, rep)
				if err := os.Mkdir(filepath.Join(root, dir), 0755); err != nil {
					t.Fatal(err)
				}
				write(dir+"/solve.go", string(candidate))
				write(dir+"/solve_test.go", fmt.Sprintf("package pilot\nimport \"testing\"\nfunc TestOracle(t *testing.T){for i,n:=range %#v{if Solve(n)!=(%#v)[i]{t.Fail()}}}\n", tc.inputs, tc.expected))
				slots["pilot/"+dir] = [2]int{strategy, i}
			}
		}
		t.Logf("completed inference round %d", rep+1)
	}
	box := sandbox.NewContainer("pilot", config.Sandbox{Image: goImage}, root)
	result, err := box.Execute(ctx, sandbox.ExecutionSpec{Command: []string{"go", "test", "-json", "-p=4", "-count=1", "-timeout=3s", "./..."}, Env: map[string]string{"GOPROXY": "off", "GOTOOLCHAIN": "local"}, CPU: 4, MemoryMB: 4096, MaxOutputBytes: 4 << 20, Timeout: 4 * time.Minute})
	if err != nil || result.StdoutTruncated || result.ExitCode > 1 {
		t.Fatal("pilot runner unavailable or truncated")
	}
	for _, line := range strings.Split(result.Stdout, "\n") {
		var ev struct{ Action, Package, Test string }
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Test != "" {
			continue
		}
		slot, ok := slots[ev.Package]
		if !ok {
			continue
		}
		if ev.Action == "pass" {
			scores[slot[0]].passes[slot[1]]++
		}
		if ev.Action == "pass" || ev.Action == "fail" {
			delete(slots, ev.Package)
		}
	}
	if len(slots) > 0 {
		t.Fatal("incomplete validation", len(slots))
	}
	for i, s := range scores {
		slices.Sort(s.elapsed)
		total, all, generated := 0, 0, 0
		for j, n := range s.passes {
			total += n
			generated += s.generated[j]
			if n == 3 {
				all++
			}
		}
		t.Logf("strategy=%s generated=%d/60 passed=%d/60 all-three=%d/20 inference p50=%s p95=%s per-case=%v", []string{"file", "function"}[i], generated, total, all, s.elapsed[29], s.elapsed[56], s.passes)
	}
}
