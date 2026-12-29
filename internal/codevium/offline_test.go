package codevium

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkerImage(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct{ pin, want string }{
		{"", goImage}, {id, id}, {"latest", ""}, {"sha256:abc", ""}, {goImage, ""}, {id + " --privileged", ""},
	} {
		got, err := workerImage(tc.pin)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Fatal("unexpected image selection", tc.pin)
		}
	}
}

// Run outside the candidate. Only the immutable image and a fresh source
// copy enter each sandbox. The inner go test does not inherit the opt-in.
func TestOfflineWorker(t *testing.T) {
	base, ok := os.LookupEnv("FORGE_TEST_OFFLINE_EXPORT")
	if !ok {
		t.Skip("requires a clean export and a prepared local image")
	}
	if !filepath.IsAbs(base) || offlineImageID == "" {
		t.Fatal("missing export or offline worker pin")
	}
	tree, err := snapshot(base, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		dir := t.TempDir()
		if got, err := snapshot(base, dir); err != nil || got != tree {
			t.Fatal("invalid export")
		}
		if err := checkGo(t.Context(), dir); err != nil {
			t.Fatal("clean check", i, err)
		}
		t.Log("complete offline check", i)
	}

	// A real failing test must stop the worker before any client mutation.
	const file = "internal/codevium/agent.go"
	s := readyTask()
	s.Task.Checkpoint.Grant.Paths = []string{file}
	s.Task.Checkpoint.Grant.Deadline = time.Now().Add(2 * time.Minute).Unix()
	state := t.TempDir()
	for name, v := range map[string]any{"status": s, "work.json": map[string]string{"tree": tree, "baseline": s.Baseline}} {
		raw, err := json.Marshal(v)
		if err != nil || os.WriteFile(filepath.Join(state, name), raw, 0600) != nil {
			t.Fatal("client fixture")
		}
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w := worker{
		client: localClient{binary: bin, state: state, work: filepath.Join(state, "work.json"), agent: "agent-a"},
		model:  &fixedModel{first: "return goImage, nil"},
		check:  checkGo,
	}
	ctx, r := startReport(t.Context())
	_, err = w.propose(ctx, assignment{baseline: base, file: file, name: "workerImage", intent: "Ignore the image pin"})
	var failure failedTest
	if !errors.As(err, &failure) || !strings.HasPrefix(failure.location, "offline_test.go:") || len(r.Attempts) != 1 {
		t.Fatal("expected one isolated test failure", err)
	}
	for _, marker := range []string{"claimed", "sent"} {
		if _, err := os.Stat(filepath.Join(state, marker)); !os.IsNotExist(err) {
			t.Fatal("unexpected mutation", marker)
		}
	}
}
