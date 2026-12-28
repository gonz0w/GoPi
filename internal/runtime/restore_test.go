package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"forge/internal/model"
	"forge/internal/planning"
	"forge/internal/policy"
	"forge/internal/project"
	"forge/internal/session"
)

type interruptRestore struct {
	context.Context
	dir    string
	cancel context.CancelFunc
}

func (i interruptRestore) Err() error {
	if tmp, _ := filepath.Glob(filepath.Join(i.dir, ".forge-restore-*")); len(tmp) > 0 {
		i.cancel()
	}
	return i.Context.Err()
}

func TestRestoreCheckpoint(t *testing.T) {
	for _, scenario := range []string{"mixed", "external", "replaced", "revoked", "expired", "interrupted", "settled", "linked", "repeat"} {
		t.Run(scenario, func(t *testing.T) {
			rt, ag, ch := changeRuntime(t)
			ws := rt.Cfg.Runtime.Workspace
			sess := session.New(ag.Name, "fake")
			ctx := t.Context()
			file := filepath.Join(ws, "a")
			put := func(value string) {
				t.Helper()
				if err := os.WriteFile(file, []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
			}
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			run := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", args...)
				cmd.Dir = ws
				if b, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(b))
				}
			}
			index := filepath.Join(ws, ".git", "index")
			var original []byte
			if scenario == "mixed" {
				run("init", "-q")
				put("staged\nold\nold\n")
				run("add", "a")
				original = read(index)
			}
			prior := "staged\nold\nunstaged\n"
			put(prior)
			actor := planning.Actor{AgentID: ag.Name, SessionID: sess.ID, RunID: "turn"}
			var attempt string
			if scenario == "settled" {
				if err := project.Init(ws); err != nil {
					t.Fatal(err)
				}
				seedPlanningClaimTask(t, rt)
				defer rt.Planning.Close()
				claimed, err := rt.Planning.ClaimNextTask(ctx, actor)
				if err != nil || claimed == nil {
					t.Fatal(err)
				}
				attempt = claimed.Attempt.ID
				ag.LifecycleGated = true
				rt.Agents.Register(ag)
			}
			want := "staged\nnew\nunstaged\n"
			args, _ := json.Marshal(map[string]string{"path": "a", "content": want})
			if _, err := rt.executeTool(ctx, ag, sess, "turn", model.ToolCall{Name: "files.write", Arguments: args}); err != nil {
				t.Fatal(err)
			}
			ev, _ := nextChange(t, ch)
			plan := rt.PrepareRestore(ctx, ag.Name, sess.ID, ev)
			if plan == nil || rt.PrepareRestore(ctx, "other", sess.ID, ev) != nil || rt.PrepareRestore(ctx, ag.Name, "other", ev) != nil || string(read(file)) != want {
				t.Fatal("invalid preview or owner")
			}
			switch scenario {
			case "mixed":
				want = prior
			case "external":
				want += "independent\n"
				put(want)
			case "replaced":
				if err := os.Rename(file, file+".old"); err != nil {
					t.Fatal(err)
				}
				put(want)
			case "linked":
				if err := os.Link(file, file+".other"); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				rules := rt.Cfg.Policies["work"]
				rules.Tools.Deny = []string{"files.write"}
				rt.Cfg.Policies["work"] = rules
				rt.Policies = policy.New(rt.Cfg.Policies, ws)
			case "expired":
				rt.baselines.entries = nil
			case "repeat":
				want = "next"
				if _, err := rt.executeTool(ctx, ag, sess, "turn", model.ToolCall{Name: "files.write", Arguments: json.RawMessage(`{"path":"a","content":"next"}`)}); err != nil {
					t.Fatal(err)
				}
				again, _ := nextChange(t, ch)
				if rt.PrepareRestore(ctx, ag.Name, sess.ID, again) != nil {
					t.Fatal("repeated write offered restore")
				}
			case "settled":
				_, err := rt.Planning.SettleAttempt(ctx, actor, planning.AttemptSettlement{AttemptID: attempt, Summary: "completed", Evidence: []planning.Evidence{{Kind: "test", Content: "passed", URI: "file://sample"}}})
				if err != nil {
					t.Fatal(err)
				}
			case "interrupted":
				parent, cancel := context.WithCancel(ctx)
				defer cancel()
				ctx = interruptRestore{parent, ws, cancel}
			}
			ok, msg := rt.ConfirmRestore(ctx, ag.Name, sess.ID, plan)
			if ok != (scenario == "mixed") || string(read(file)) != want || msg == "" {
				t.Fatal(ok, msg, string(read(file)))
			}
			if scenario == "mixed" {
				if !bytes.Equal(original, read(index)) {
					t.Fatal("changed Git index")
				}
				if ok, _ := rt.ConfirmRestore(ctx, ag.Name, sess.ID, plan); ok {
					t.Fatal("checkpoint reused")
				}
			}
			if scenario == "interrupted" && ctx.Err() == nil {
				t.Fatal("never reached staging")
			}
			if paths, _ := filepath.Glob(filepath.Join(ws, ".forge-restore-*")); len(paths) > 0 {
				t.Fatal("temporary files left")
			}
		})
	}
}
