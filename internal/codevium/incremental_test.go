package codevium

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"forge/internal/provider/openai"
)

// The receiver holds only a completed, synthetic first turn. The digest
// identifies that turn, never a grant or a provider session.
type seenTurn struct {
	Cursor, Prefix string
}

func firstTurn(g graphTask, s Status, d graphDecision, target string) (seenTurn, error) {
	p, err := g.selectFacts(s, &d, "", false)
	if err != nil || target == "" || g.files["pkg/rules.go"] == "" || !slices.Contains(p.chosen, "decision:v1") {
		return seenTurn{}, denied
	}
	prefix := "v1 assumption: named helpers suffice. Goal: " + g.goal + "\n" + p.fragment
	raw, _ := json.Marshal([]any{target, s.Project, s.Task.ID, s.Task.Objective, s.Baseline, s.Task.Checkpoint.Grant.Paths, d.version, d.digest, prefix})
	return seenTurn{fmt.Sprintf("%x", sha256.Sum256(raw)), prefix}, nil
}

type transfer struct {
	arm, fragment string
	sent, lookup  int
}

const correction = "User v2 supersedes the v1 assumption that named helpers suffice. Use current rules, never LegacyLimit or Previous.\nVerified: pkg/solve.go and pkg/rules.go type-check together. Pending: implement Solve and verify behavior.\n"

// Resolve a requested omission again at expansion. No grade, candidate,
// transcript or raw command output is available to this function.
func expandPrice(g graphTask, s Status, d graphDecision) (string, error) {
	if g.decision(s) != d {
		return "", denied
	}
	g.goal += " Price"
	p, err := g.selectFacts(s, nil, "", false)
	if err == nil {
		for line := range strings.SplitSeq(p.fragment, "\n") {
			if strings.HasPrefix(line, "named rules.go:") && strings.Contains(line, " func Price(") {
				return line + "\n", nil
			}
		}
	}
	return "", denied
}

func resumeTurn(g graphTask, s Status, d graphDecision, target string, seen seenTurn, arm string, window int, complete bool, request string) (transfer, error) {
	if !complete || (request != "" && request != "Price") {
		return transfer{}, denied
	}
	current, err := firstTurn(g, s, d, target)
	if err != nil {
		return transfer{}, err
	}
	switch arm {
	case "history":
		full := current.Prefix + "pkg/solve.go\n" + g.files["pkg/solve.go"] + "pkg/rules.go\n" + g.files["pkg/rules.go"] + correction
		if len(full) <= min(window, 4096) {
			return transfer{arm, full, len(full), 0}, nil
		}
		arm = "summary"
	case "delta":
		if seen != current {
			arm = "summary"
		}
	case "summary", "control":
	default:
		return transfer{}, denied
	}
	update := correction
	if request == "Price" {
		line, err := expandPrice(g, s, d)
		if err != nil {
			return transfer{}, err
		}
		update += line
	}
	compact := current.Prefix + update
	if len(compact) > min(window, 1024) {
		return transfer{}, denied
	}
	x := transfer{arm, compact, len(compact), len(update) - len(correction)}
	if arm == "delta" {
		x.fragment = seen.Prefix + update
		x.sent = len(seen.Cursor) + len(update)
	}
	return x, nil
}

func incrementalCases() []holdoutCase {
	var cases []holdoutCase
	for _, c := range holdouts {
		if c.Level == "hard" {
			cases = append(cases, c)
		}
	}
	return cases
}

func TestIncrementalBoundaries(t *testing.T) {
	checkHoldouts(t)
	cases := incrementalCases()
	if len(cases) != 5 {
		t.Fatal(len(cases))
	}
	for i, c := range cases {
		if c.ID != []string{"spill", "refund", "rotate", "runs", "sample"}[i] {
			t.Fatal(c.ID)
		}
		g, s := graphInput(c), readyTask()
		d := g.decision(s)
		seen, err := firstTurn(g, s, d, "A")
		if err != nil {
			t.Fatal(err)
		}
		request := ""
		if c.ID == "refund" {
			request = "Price"
		}
		get := func(arm string, prior seenTurn, window int) transfer {
			x, err := resumeTurn(g, s, d, "A", prior, arm, window, true, request)
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
		h, a, b := get("history", seen, 4096), get("summary", seen, 1024), get("delta", seen, 1024)
		if h.arm != "history" || a.arm != "summary" || b.arm != "delta" || a.fragment != b.fragment || b.sent >= a.sent {
			t.Fatal("unexpected transfer", c.ID)
		}
		if !strings.Contains(h.fragment, correction) || !strings.Contains(a.fragment, correction) || strings.Contains(a.fragment, "func LegacyLimit") || strings.Contains(a.fragment, "func Previous") {
			t.Fatal("incorrect selection", c.ID)
		}
		if get("history", seen, len(a.fragment)) != a {
			t.Fatal("failed to rebuild within smaller window")
		}
		if request != "" && (strings.Contains(seen.Prefix, "Price") || !strings.Contains(a.fragment, "named rules.go:2:29 func Price() int {return 7}")) {
			t.Fatal("missing dependency")
		}
		t.Log(c.ID, h.sent, a.sent, b.sent, b.lookup)
		for _, stale := range []seenTurn{{}, {"old", seen.Prefix}, {seen.Cursor, "partial"}} {
			if get("delta", stale, 1024) != a {
				t.Fatal("stale prefix reused")
			}
		}
		other, err := resumeTurn(g, s, d, "B", seen, "delta", 1024, true, request)
		if err != nil || other != a {
			t.Fatal("wrong receiver")
		}
		for _, mode := range []string{"partial", "small", "revoked", "narrow", "changed", "missing"} {
			status, input, size := readyTask(), graphInput(c), 1024
			switch mode {
			case "small":
				size = len(a.fragment) - 1
			case "revoked":
				status.Task.Cancelled = true
			case "narrow":
				status.Task.Checkpoint.Grant.Paths = []string{"pkg/solve.go"}
			case "changed":
				input.files["pkg/rules.go"] += "\n"
			case "missing":
				delete(input.files, "pkg/rules.go")
			}
			x, err := resumeTurn(input, status, d, "A", seen, "delta", size, mode != "partial", request)
			if err == nil || x != (transfer{}) {
				t.Fatal(mode)
			}
			if request != "" && mode != "partial" && mode != "small" {
				if line, err := expandPrice(input, status, d); err == nil || line != "" {
					t.Fatal("expansion", mode)
				}
			}
		}
	}
}

func trialOrder(i int, side, phase, id string) []string {
	if phase == "seed" {
		return []string{"seed"}
	}
	if side == "B" {
		i++
	}
	arms := []string{"history", "summary", "delta"}
	order := append(arms[i%3:], arms[:i%3]...)
	if id == "refund" {
		order = append(order, "control")
	}
	return order
}

func trialTransfer(c holdoutCase, target, arm string, prior seenTurn) (transfer, seenTurn, error) {
	g, s := graphInput(c), readyTask()
	d := g.decision(s)
	seen, err := firstTurn(g, s, d, target)
	if err != nil {
		return transfer{}, seenTurn{}, err
	}
	if arm == "seed" {
		return transfer{"seed", seen.Prefix, len(seen.Prefix), 0}, seen, nil
	}
	if prior != seen {
		return transfer{}, seenTurn{}, denied
	}
	request := ""
	if c.ID == "refund" && arm != "control" {
		request = "Price"
	}
	x, err := resumeTurn(g, s, d, target, prior, arm, 4096, true, request)
	return x, seen, err
}

func TestIncrementalIsolation(t *testing.T) {
	for i, c := range incrementalCases() {
		_, seen, err := trialTransfer(c, "A", "seed", seenTurn{})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := trialTransfer(c, "B", "delta", seen); err == nil {
			t.Fatal("trial accepted a receipt from another target")
		}
		for _, arm := range trialOrder(i, "A", "return", c.ID) {
			want, _, err := trialTransfer(c, "A", arm, seen)
			if err != nil || want.arm != arm {
				t.Fatal(c.ID, arm, err)
			}
			other := c
			other.Inputs, other.Want = [4]int{}, [4]int{}
			got, _, err := trialTransfer(other, "A", arm, seen)
			if err != nil || got != want || other.prompt() != c.prompt() {
				t.Fatal("grader affected model input", c.ID, arm)
			}
			if arm == "control" && (got.lookup != 0 || strings.Contains(got.fragment, "Price")) {
				t.Fatal("control received omitted fact")
			}
		}
	}
}

// Keep the edit fingerprint on the grading side of the experiment.
type seedReceipt struct {
	Seen seenTurn
	Edit string
}

func TestIncrementalTrial(t *testing.T) {
	name := os.Getenv("FORGE_INCREMENTAL_MODEL")
	if name == "" {
		t.Skip("requires offline checkpoint and Docker")
	}
	side, phase := os.Getenv("FORGE_INCREMENTAL_SIDE"), os.Getenv("FORGE_INCREMENTAL_PHASE")
	if (side != "A" && side != "B") || (phase != "seed" && phase != "return") {
		t.Fatal("invalid block")
	}
	root, err := os.OpenRoot(os.Getenv("FORGE_INCREMENTAL_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	checkHoldouts(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	m := teamLimit{openai.NewLoopback(name, 49283), 1024}
	for i, c := range incrementalCases() {
		file := side + "-" + c.ID + ".json"
		var prior seedReceipt
		if phase == "return" {
			raw, err := root.ReadFile(file)
			if err != nil || json.Unmarshal(raw, &prior) != nil {
				t.Fatal("missing receipt")
			}
		}
		for _, arm := range trialOrder(i, side, phase, c.ID) {
			start := time.Now()
			x, seen, err := trialTransfer(c, name, arm, prior.Seen)
			if err != nil || x.arm != arm {
				t.Fatal("incomplete transfer")
			}
			prep := time.Since(start).Microseconds()
			run := holdoutSandbox(t)
			edit := ""
			score, err := scoreFragment(ctx, m, c, x.fragment, func(ctx context.Context, c holdoutCase, src []byte) (string, error) {
				edit = fmt.Sprintf("%x", sha256.Sum256(src))
				return run(ctx, c, src)
			})
			if err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(start).Microseconds()
			if arm == "seed" {
				f, err := root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					t.Fatal(err)
				}
				err = json.NewEncoder(f).Encode(seedReceipt{seen, edit})
				if closeErr := f.Close(); err != nil || closeErr != nil {
					t.Fatal("receipt write failed")
				}
			}
			t.Logf("handoff:%s,%s,%s,%s,%t,%d,%d,%d,%s,%s,%s,%s,%d,%d,%d,%d,%d", side, c.ID, arm, score.outcome, edit != "" && edit == prior.Edit, x.sent, len(x.fragment), x.lookup, score.input, score.cached, score.uncached, score.output, prep, score.modelUS, score.sandboxUS, score.verifyUS, elapsed)
		}
	}
}
