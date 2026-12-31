package codevium

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSingleGoAssignment(t *testing.T) {
	w := workRecord{
		Schema: singleGoWork, Project: strings.Repeat("a", 32), A: strings.Repeat("b", 32),
		Objective: strings.Repeat("c", 32), Baseline: strings.Repeat("d", 64), Tree: strings.Repeat("e", 64),
	}
	path := filepath.Join(t.TempDir(), "work.json")
	for _, tc := range []struct {
		role, repair, second string
		ok                   bool
	}{
		{"agent-a", "", "", true},
		{"agent-b", "", "", false},
		{"agent-a", w.Objective, "", false},
		{"agent-a", "", w.Objective, false},
	} {
		w.B = tc.second
		raw, err := json.Marshal(w)
		if err != nil || os.WriteFile(path, raw, 0600) != nil {
			t.Fatal("write work fixture")
		}
		p := Selection{Work: path, Project: w.Project, Incarnation: w.Tree, Agent: tc.role, Repair: tc.repair}
		_, _, task, err := p.assignment()
		if (err == nil) != tc.ok || tc.ok && task != w.A {
			t.Fatalf("selection %+v returned %q, %v", tc, task, err)
		}
	}
}

func fakeCheckout(arg func(string) string) {
	out := arg("--out")
	if arg("--import-commit") != strings.Repeat("f", 40) || os.Mkdir(out, 0700) != nil {
		os.Exit(2)
	}
	data := []byte("package p\n")
	file := filepath.Join(out, "x.go")
	if os.WriteFile(file, data, 0644) != nil {
		os.Exit(2)
	}
	tree, err := snapshot(out, "")
	if err != nil {
		os.Exit(2)
	}
	inc := arg("--incarnation")
	mode, _ := os.ReadFile("mode")
	switch string(mode) {
	case "revoked":
		if os.Remove("status") != nil {
			os.Exit(2)
		}
	case "changed server":
		inc = strings.Repeat("1", 64)
	case "altered baseline":
		if os.WriteFile(file, []byte("package other\n"), 0644) != nil {
			os.Exit(2)
		}
	case "changed work":
		if os.WriteFile("work", []byte("{}"), 0600) != nil {
			os.Exit(2)
		}
	}
	json.NewEncoder(os.Stdout).Encode(map[string]string{"revision_id": arg("--revision"), "current_incarnation": inc, "tree_id": tree, "output_directory": out})
}

func TestPrepare(t *testing.T) {
	physical := func(path string) string {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return real
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	parent := physical(t.TempDir())
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "x.go"), []byte("package p\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tree, err := snapshot(base, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"first", "second", "revoked", "changed server", "altered baseline", "wrong task", "wrong project", "changed work", "expired"} {
		t.Run(mode, func(t *testing.T) {
			state := physical(t.TempDir())
			write := func(name string, data []byte) string {
				path := filepath.Join(state, name)
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				return path
			}
			write("mode", []byte(mode))
			s := readyTask()
			s.Task.Checkpoint.Grant.Actions = append(s.Task.Checkpoint.Grant.Actions, "inspect")
			s.Task.Checkpoint.Grant.Paths = []string{"x.go"}
			if mode == "second" {
				s.Project = strings.Repeat("0", 32)
			}
			project, task := s.Project, s.Task.ID
			work, _ := json.Marshal(map[string]string{"schema": "codevium.local-work/v1", "project": project, "objective": s.Task.Objective, "task_a": task, "tree": tree, "baseline": s.Baseline})
			switch mode {
			case "wrong task":
				s.Task.ID = strings.Repeat("1", 32)
			case "wrong project":
				s.Project = strings.Repeat("1", 32)
			case "expired":
				s.Task.Checkpoint.Grant.Deadline = 1
			}
			status, _ := json.Marshal(s)
			write("status", status)
			args := []string{"prepare", "--client", physical(exe), "--work", write("work", work), "--config", write("profile", []byte("private")), "--project", project, "--incarnation", strings.Repeat("a", 64), "--agent", "agent-a", "--import-commit", strings.Repeat("f", 40), "--parent", parent}
			before, _ := os.ReadDir(parent)
			var buf bytes.Buffer
			err := Run(t.Context(), args, &buf)
			after, _ := os.ReadDir(parent)
			if mode != "first" && mode != "second" {
				if err == nil || buf.Len() != 0 || len(after) != len(before) {
					t.Fatalf("unexpected workspace: %v %s", err, &buf)
				}
				return
			}
			var w Workspace
			if err != nil || json.Unmarshal(buf.Bytes(), &w) != nil || w.Project != project || w.Task != task || w.Revision != s.Baseline || w.Tree != tree || len(after) != len(before)+1 || strings.Contains(buf.String(), state) {
				t.Fatalf("invalid result %v %s", err, &buf)
			}
			if got, err := snapshot(w.Path, ""); err != nil || got != tree {
				t.Fatal("unexpected files")
			}
		})
	}
}
