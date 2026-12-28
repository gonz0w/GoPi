package codeintel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/tool"
)

func TestApplyPatchUpdatesTwoFiles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.txt"), "one\ntwo\n")
	writeTestFile(t, filepath.Join(dir, "b.txt"), "red\nblue\n")

	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n one\n-two\n+three\n" +
		"--- a/b.txt\n+++ b/b.txt\n@@ -1,2 +1,2 @@\n-red\n+green\n blue\n"
	message, err := ApplyPatch(dir, diff)
	if err != nil {
		t.Fatal(err)
	}
	if message != "patched a.txt, b.txt" {
		t.Fatalf("message = %q", message)
	}
	assertTestFile(t, filepath.Join(dir, "a.txt"), "one\nthree\n")
	assertTestFile(t, filepath.Join(dir, "b.txt"), "green\nblue\n")
}

func TestApplyPatchRejectsMalformedHeadersAndCounts(t *testing.T) {
	tests := map[string]string{
		"missing old header":    "+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n",
		"missing new header":    "--- a/a.txt\n@@ -1 +1 @@\n-old\n+new\n",
		"duplicate old header":  "--- a/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n",
		"duplicate new header":  "--- a/a.txt\n+++ b/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n",
		"empty normalized path": "--- a/a.txt\n+++ b/\n@@ -1 +1 @@\n-old\n+new\n",
		"malformed hunk":        "--- a/a.txt\n+++ b/a.txt\n@@ -x +1 @@\n-old\n+new\n",
		"wrong old count":       "--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1 @@\n-old\n+new\n",
		"wrong new count":       "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1,2 @@\n-old\n+new\n",
		"duplicate target":      "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n",
	}

	for name, diff := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := splitDiff(diff); err == nil {
				t.Fatal("expected malformed diff error")
			}
		})
	}
}

func TestApplyPatchRejectsInconsistentNewHunkPosition(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	writeTestFile(t, path, "one\ntwo\n")
	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1 +2 @@\n-one\n+changed\n"

	if _, err := ApplyPatch(dir, diff); err == nil {
		t.Fatal("expected inconsistent new-file position error")
	}
	assertTestFile(t, path, "one\ntwo\n")
}

func TestApplyPatchValidationFailureLeavesAllFilesUnchanged(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.txt")
	bPath := filepath.Join(dir, "b.txt")
	writeTestFile(t, aPath, "old a\n")
	writeTestFile(t, bPath, "old b\n")

	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old a\n+new a\n" +
		"--- a/b.txt\n+++ b/b.txt\n@@ -1 +1 @@\n-not old b\n+new b\n"
	if _, err := ApplyPatch(dir, diff); err == nil {
		t.Fatal("expected stale second-file hunk error")
	}
	assertTestFile(t, aPath, "old a\n")
	assertTestFile(t, bPath, "old b\n")
	assertNoTempFiles(t, dir)
}

func TestApplyPatchCreatesFileAndPreservesExistingMode(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.txt")
	writeTestFile(t, existing, "old\n")
	if err := os.Chmod(existing, 0o600); err != nil {
		t.Fatal(err)
	}

	diff := "--- a/existing.txt\n+++ b/existing.txt\n@@ -1 +1 @@\n-old\n+new\n" +
		"--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1 @@\n+created\n"
	if _, err := ApplyPatch(dir, diff); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("existing mode = %o, want 600", info.Mode().Perm())
	}
	assertTestFile(t, filepath.Join(dir, "new.txt"), "created\n")
	assertNoTempFiles(t, dir)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertTestFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Errorf("temporary file was not cleaned up: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPatchReceiptsUseCommittedBytes(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.txt"), "before\n")
	var got []tool.FileReceipt
	record := func(r tool.FileReceipt) { got = append(got, r) }
	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-before\n+after\n"
	if _, err := applyPatch(dir, diff, record); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != tool.Written("a.txt", []byte("after\n")) {
		t.Fatal(got)
	}
	if _, err := applyPatch(dir, diff, record); err == nil || len(got) != 1 {
		t.Fatal("receipt for unsuccessful patch")
	}
}

func TestPartialPatchKeepsCommittedReceipt(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"a", "b"} {
		writeTestFile(t, filepath.Join(dir, p), "before\n")
	}
	var got []tool.FileReceipt
	diff := "--- a/a\n+++ b/a\n@@ -1 +1 @@\n-before\n+after\n--- a/b\n+++ b/b\n@@ -1 +1 @@\n-before\n+after\n"
	_, err := commitPatch(dir, diff, func(path string) {
		if path != "b" {
			return
		}
		file := filepath.Join(dir, path)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(file, 0755); err != nil {
			t.Fatal(err)
		}
	}, func(r tool.FileReceipt) { got = append(got, r) })
	if err == nil || !strings.Contains(err.Error(), "indeterminate") || len(got) != 1 || got[0] != tool.Written("a", []byte("after\n")) {
		t.Fatal(err, got)
	}
}
