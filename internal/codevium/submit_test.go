package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeRepair(arg func(string) string) {
	s := readyTask()
	receipt := strings.Repeat("e", 32)
	version := 2
	switch os.Args[2] {
	case "claim":
	case "checkpoint":
		if arg("--resume-claim") != receipt {
			os.Exit(2)
		}
		receipt = strings.Repeat("f", 32)
		version++
		if _, err := os.Stat("stale"); err == nil {
			version--
		}
	case "propose":
		want := "pkg/data.go"
		if _, err := os.Stat("scoped"); err == nil {
			want = "pkg/data.go,pkg/y.go"
		}
		if arg("--resume-claim") != strings.Repeat("f", 32) || arg("--reads") != want {
			os.Exit(2)
		}
		if os.WriteFile("sent", []byte("once"), 0600) != nil {
			os.Exit(2)
		}
		json.NewEncoder(os.Stdout).Encode(map[string]string{"revision": strings.Repeat("1", 64)})
		return
	default:
		os.Exit(2)
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"receipt": receipt, "task": s.Task.ID, "baseline": s.Baseline, "version": version, "owner_epoch": 1, "lease_until_unix": 4102444800})
}

func TestRepairProposal(t *testing.T) {
	for _, mode := range []string{"ok", "scoped", "changed baseline", "restricted", "stale", "outside", "duplicate", "failed check"} {
		t.Run(mode, func(t *testing.T) {
			state, base := t.TempDir(), t.TempDir()
			write := func(path string, b []byte, mode os.FileMode) {
				if err := os.WriteFile(path, b, mode); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(base, "pkg"), 0755); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"x", "y", "data"} {
				write(filepath.Join(base, "pkg", name+".go"), []byte("package p\nfunc "+name+"(n int) int { return n }\n"), 0644)
			}
			scoped := mode == "scoped" || mode == "changed baseline" || mode == "restricted"
			if scoped {
				write(filepath.Join(state, "scoped"), nil, 0600)
				write(filepath.Join(base, "pkg/x.go"), []byte("package p\nfunc x(n int) int { return y(n) }\n"), 0644)
				write(filepath.Join(base, "pkg/unused.go"), []byte("package p\nfunc Hidden(){}"), 0644)
			}
			tree, err := snapshot(base, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			s := readyTask()
			if mode == "restricted" {
				s.Task.Checkpoint.Grant.Paths = []string{"pkg/x.go", "pkg/data.go", "pkg/unused.go"}
			}
			if mode == "changed baseline" {
				write(filepath.Join(base, "pkg/y.go"), []byte("package p"), 0644)
			}
			s.Task.Checkpoint.Role = "repair"
			s.Task.Checkpoint.Grant.Actions = append(s.Task.Checkpoint.Grant.Actions, "inspect", "checkpoint")
			raw, _ := json.Marshal(s)
			write(filepath.Join(state, "status"), raw, 0600)
			raw, _ = json.Marshal(map[string]string{"baseline": s.Baseline, "tree": tree})
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			p := Selection{Client: exe, Config: filepath.Join(state, "profile"), Agent: "agent-b", Project: s.Project, Repair: s.Task.ID, Work: filepath.Join(state, "work")}
			write(p.Work, raw, 0600)
			c := localClient{selection: &p, agent: p.Agent, work: p.Work, prepared: Workspace{Project: s.Project, Task: s.Task.ID, Revision: s.Baseline, Tree: tree}}
			mdl := &fixedModel{}
			w := worker{model: mdl, client: c, check: func(_ context.Context, dir string) error {
				for _, file := range []string{"pkg/x.go", "pkg/y.go"} {
					if scoped && file == "pkg/y.go" {
						continue
					}
					b, err := os.ReadFile(filepath.Join(dir, file))
					if err != nil || !bytes.Contains(b, []byte("n * 2")) {
						t.Fatal("incomplete candidate")
					}
				}
				if mode == "failed check" {
					return badSource
				}
				return nil
			}}
			a := assignment{baseline: base, file: "pkg/x.go", name: "x", intent: "double", others: []target{{"pkg/y.go", "y"}}, reads: "pkg/data.go"}
			if scoped {
				a.others = nil
				a.contextFiles = "pkg/y.go,pkg/unused.go"
			}
			switch mode {
			case "outside":
				a.others[0].file = "other.go"
			case "stale":
				write(filepath.Join(state, "stale"), nil, 0600)
			case "duplicate":
				if _, err := (Job{Model: "fixture", Port: 8000, Intent: "double", Targets: "pkg/x.go:x,pkg/x.go:x"}).Submit(t.Context()); err == nil || !strings.Contains(err.Error(), "distinct") {
					t.Fatal(err)
				}
				return
			}
			result, err := w.propose(t.Context(), a)
			_, sent := os.Stat(filepath.Join(state, "sent"))
			if scoped {
				if mode != "scoped" {
					if err == nil || len(mdl.requests) != 0 || !os.IsNotExist(sent) {
						t.Fatal("unexpected disclosure")
					}
					return
				}
				if err != nil || sent != nil || len(mdl.requests) != 1 {
					t.Fatal("scoped proposal failed", err)
				}
				prompt := mdl.requests[0].Messages[1].Content
				if !strings.Contains(prompt, "func y(") || strings.Contains(prompt, "unused.go") || strings.Contains(prompt, "Hidden") || strings.Contains(prompt, "data.go") {
					t.Fatal("wrong prompt scope")
				}
				return
			}
			if mode == "ok" {
				if err != nil || result.Task != s.Task.ID || sent != nil || len(mdl.requests) != 2 {
					t.Fatalf("repair failed: %v", err)
				}
				for i, name := range []string{"y", "x"} {
					if !strings.Contains(mdl.requests[i].Messages[1].Content, "complete body of "+name+".") {
						t.Fatal("wrong model target")
					}
				}
			} else if err == nil || !os.IsNotExist(sent) || mode == "outside" && len(mdl.requests) != 0 {
				t.Fatal("unsafe repair")
			}
			if mode == "stale" && !strings.Contains(err.Error(), "checkpoint unconfirmed") {
				t.Fatal(err)
			}
		})
	}
}
