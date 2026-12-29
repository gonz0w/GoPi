package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/config"
)

func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != "docker" {
		os.Exit(m.Run())
	}
	dir := os.Getenv("FAKE_CONTAINER_DIR")
	if os.WriteFile(filepath.Join(dir, os.Args[1]), []byte(strings.Join(os.Args[2:], " ")), 0600) != nil {
		os.Exit(1)
	}
	if os.Args[1] == "run" {
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}
func TestExecuteDeadlineCleanup(t *testing.T) {
	dir := t.TempDir()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(bin, filepath.Join(dir, "docker")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FAKE_CONTAINER_DIR", dir)
	box := NewContainer("fixture", config.Sandbox{Image: "sha256:" + strings.Repeat("a", 64)}, dir)
	_, err = box.Execute(t.Context(), ExecutionSpec{Timeout: time.Second})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	run, _ := os.ReadFile(filepath.Join(dir, "run"))
	rm, _ := os.ReadFile(filepath.Join(dir, "rm"))
	name := strings.TrimPrefix(string(rm), "-f ")
	if !strings.HasPrefix(name, "forge-") || !strings.Contains(string(run), "--name "+name+" --pull=never --network none ") {
		t.Fatalf("run %s cleanup %s", run, rm)
	}
}
