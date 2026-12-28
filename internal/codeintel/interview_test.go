package codeintel

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterviewBoundaries(t *testing.T) {
	root := t.TempDir()
	c := Load(root)
	allow := func(path string) bool { return path != "hidden.go" }
	for _, file := range []string{"test_app.py", "app.test.ts", "hidden.go", "vendor/tool.go", ".forge/private.go"} {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "gates")
	if err := os.WriteFile(outside, []byte("check:\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "Makefile")); err != nil {
		t.Fatal(err)
	}
	card, err := c.Interview(t.Context(), allow)
	if err != nil || card.Makefile || len(card.Targets) != 0 || len(card.Languages) != 2 || card.Languages["python"] != 1 || card.Languages["typescript"] != 1 || card.TestFiles != 2 {
		t.Fatal(card, err)
	}
	if _, err := c.Interview(t.Context(), func(string) bool { return false }); !errors.Is(err, fs.ErrPermission) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Interview(ctx, allow); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if got := makeGates("build := something\n# smoke:\n\tbuild:\ncheck test: prep\ntest:\n"); strings.Join(got, ",") != "check,test" {
		t.Fatal(got)
	}
}
