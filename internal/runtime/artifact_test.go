package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/agent"
	"forge/internal/config"
	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/policy"
	"forge/internal/session"
	"forge/internal/tool"
	"forge/internal/tool/files"
)

func TestArtifactWriteAndRecheck(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	ws := rt.Cfg.Runtime.Workspace
	files.Register(rt.Tools, files.Options{})
	ag := agent.Agent{Name: "author", Policy: "work", Tools: []string{"files.*"}}
	rt.Agents.Register(ag)
	rules := config.Policy{Tools: config.ToolRules{Allow: []string{"files.*"}}, Filesystem: config.FSRules{Read: []string{"workspace/**"}, Write: []string{"workspace/**"}}}
	rt.Cfg.Policies["work"] = rules
	rt.Policies = policy.New(rt.Cfg.Policies, ws)
	ch, stop := rt.Events.Subscribe(event.EventFilter{Types: []string{event.ArtifactRecorded}})
	defer stop()
	sess := session.New("author", "fake")
	_, err := rt.executeTool(t.Context(), ag, sess, "turn", model.ToolCall{Name: "files.write", ID: "write", Arguments: json.RawMessage(`{"path":"out.txt","content":"sample bytes"}`)})
	if err != nil {
		t.Fatal(err)
	}
	var ev event.Event
	select {
	case ev = <-ch:
	case <-time.After(time.Second):
		t.Fatal("missing receipt")
	}
	a, ok := ArtifactFromEvent(event.Sanitize(ev))
	if !ok || ev.RunID != "turn" || a.Reference != "out.txt" || a.Status != "draft" || strings.Contains(string(ev.Data), "sample bytes") {
		t.Fatal(ev, a)
	}
	check := func(viewer, want string) {
		t.Helper()
		data, state := rt.ReadArtifact(t.Context(), viewer, a)
		if state != want || want != "matches recorded digest" && len(data) != 0 {
			t.Fatalf("state %s, bytes %d", state, len(data))
		}
	}
	check("author", "matches recorded digest")
	check("worker", "inaccessible")
	rt.Cfg.Tools.Files.MaxReadBytes = 1
	check("author", "too large")
	rt.Cfg.Tools.Files.MaxReadBytes = 1024
	file := filepath.Join(ws, "out.txt")
	if err := os.WriteFile(file, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("author", "changed")
	if err := os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	check("author", "missing")
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), file); err != nil {
		t.Fatal(err)
	}
	check("author", "inaccessible")
	a.Reference = "../outside"
	check("author", "inaccessible")
	a.Reference = "https://example.org/file"
	check("author", "inaccessible")
	a.Reference = "out.txt.old"
	rules.Tools.Deny = []string{"files.read"}
	rt.Cfg.Policies["work"] = rules
	rt.Policies = policy.New(rt.Cfg.Policies, ws)
	check("author", "inaccessible")
	rt.Cfg.Runtime.Workspace = t.TempDir()
	check("author", "other workspace")
}

func TestOnlyRecordedChecksCanVerifyArtifacts(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	for _, tc := range []struct{ name, data, want string }{
		{"lifecycle.checks", `{"check_report":{"task_id":"t","all_ran":true,"all_pass":true,"evidence":[{"content":"private"}]}}`, ""},
		{"lifecycle.checks", `{"check_report":{"task_id":"t","all_ran":false,"all_pass":true,"evidence":[{}]}}`, ""},
		{"lifecycle.checks", `{"check_report":{"task_id":"t","all_ran":true,"all_pass":true,"evidence":[]}}`, "missing"},
		{"lifecycle.verify", `{"id":"v","milestone_id":"m","current":true,"verdict":"pass"}`, "awaiting approval"},
		{"lifecycle.verify", `{"id":"v","task_id":"t","verdict":"pass"}`, "recorded"},
		{"lifecycle.task", `{"id":"a","settlement":{"summary":"verified private"}}`, "draft"},
		{"lifecycle.research", `{"id":"r","summary":"private"}`, "draft"},
		{"model", `{"status":"verified"}`, ""},
	} {
		r := rt.artifactReceipts("agent", tc.name, tool.Result{Data: json.RawMessage(tc.data), Content: "verified"})
		if tc.want == "" {
			if len(r) != 0 {
				t.Fatal(tc.name, r)
			}
			continue
		}
		raw, _ := json.Marshal(r)
		if len(r) != 1 || r[0].Status != tc.want || strings.Contains(string(raw), "private") {
			t.Fatal(tc.name, r)
		}
	}
}

func TestArtifactCheckDetails(t *testing.T) {
	rt, _ := testRuntime(t, &trackingModel{})
	for _, tc := range []struct {
		counts tool.CheckSummary
		want   string
	}{
		{tool.CheckSummary{Passed: 2}, "verified"},
		{tool.CheckSummary{Passed: 1, Failed: 1, FirstFailure: 2, Name: "password=private"}, "failed"},
		{tool.CheckSummary{Skipped: 1, Failed: 1, FirstFailure: 2}, "partial"},
		{tool.CheckSummary{Skipped: 2}, "skipped"},
		{tool.CheckSummary{Passed: 1, Cancelled: true}, "cancelled"},
		{tool.CheckSummary{Passed: 3}, ""},
	} {
		data, _ := json.Marshal(map[string]any{"check_report": map[string]any{"task_id": "task", "all_ran": true, "all_pass": tc.want == "verified", "evidence": []any{map[string]string{"content": "private"}, map[string]string{"uri": "private"}}}})
		got := rt.artifactReceipts("worker", "lifecycle.checks", tool.Result{Checks: &tc.counts, Data: data})
		if tc.want == "" && len(got) == 0 {
			continue
		}
		if len(got) != 1 || got[0].Status != tc.want {
			t.Fatal(tc, got)
		}
		ev := event.Sanitize(event.New(event.ArtifactRecorded, "runtime/artifact", "run", "s", got[0]))
		if _, ok := ArtifactFromEvent(ev); !ok || strings.Contains(string(ev.Data), "private") {
			t.Fatal(string(ev.Data))
		}
		got[0].Checks.Passed = 200
		if got[0].valid() {
			t.Fatal("inconsistent totals")
		}
	}
	got := rt.artifactReceipts("worker", "lifecycle.verify", tool.Result{Data: json.RawMessage(`{"id":"v","task_id":"t","notes":"Mismatch password=private","verdict":"fail","evidence":[{"id":"e","uri":"private","attempt_id":"a","acceptance_criterion_id":"c","content":"private"}]}`)})
	raw, _ := json.Marshal(got)
	if len(got) != 1 || strings.Contains(string(raw), "private") || got[0].Decision.Links[0] != (EvidenceLink{"e", "a", "c"}) || !strings.Contains(got[0].Decision.Reason, "Mismatch") {
		t.Fatal(string(raw))
	}
}
