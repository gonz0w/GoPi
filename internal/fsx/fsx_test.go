package fsx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAbsJoinRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	for _, path := range []string{
		"../outside",
		filepath.Join("nested", "..", "..", "outside"),
		outside,
		filepath.Join(outside, "file.txt"),
	} {
		t.Run(path, func(t *testing.T) {
			if got, err := AbsJoin(root, path); err == nil {
				t.Fatalf("AbsJoin(%q) = %q, want error", path, got)
			}
		})
	}
}

func TestAbsJoinRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outFile := filepath.Join(outside, "outside.txt")
	if err := os.WriteFile(outFile, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	fileLink := filepath.Join(root, "file-link")
	dirLink := filepath.Join(root, "dir-link")
	internalDir := filepath.Join(root, "internal")
	if err := os.Mkdir(internalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	internalLink := filepath.Join(root, "internal-link")
	for link, target := range map[string]string{
		fileLink:     outFile,
		dirLink:      outside,
		internalLink: internalDir,
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}

	for _, path := range []string{
		fileLink,
		filepath.Join(dirLink, "missing", "file.txt"),
		filepath.Join(internalLink, "file.txt"),
	} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if got, err := AbsJoin(root, path); err == nil {
				t.Fatalf("AbsJoin(%q) = %q, want symlink error", path, got)
			}
			if Within(root, path) {
				t.Fatalf("Within(%q, %q) = true, want false", root, path)
			}
		})
	}
}

func TestAbsJoinAllowsMissingTargetsUnderSafeRoot(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "existing")
	if err := os.Mkdir(existing, 0o700); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(existing, "missing", "file.txt")

	got, err := AbsJoin(root, filepath.Join("existing", "missing", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("AbsJoin() = %q, want %q", got, want)
	}
	if !Within(root, want) {
		t.Fatalf("Within(%q, %q) = false, want true", root, want)
	}
}

func TestAbsJoinAllowsRootItself(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"", ".", root} {
		t.Run(path, func(t *testing.T) {
			got, err := AbsJoin(root, path)
			if err != nil {
				t.Fatal(err)
			}
			if got != root {
				t.Fatalf("AbsJoin(%q) = %q, want %q", path, got, root)
			}
			if !Within(root, got) {
				t.Fatalf("Within(%q, %q) = false, want true", root, got)
			}
		})
	}
}

func TestWithin(t *testing.T) {
	root := t.TempDir()
	if !Within(root, filepath.Join(root, "a", "b")) {
		t.Fatal("path under root reported outside")
	}
	if Within(root, filepath.Join(root, "..", "outside")) {
		t.Fatal("escaped path reported within root")
	}
}

func TestAtomicWritePreservesModeAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWrite(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new" {
		t.Fatalf("content = %q", data)
	}
	assertNoAtomicTemps(t, dir)
}

func TestStagedWriteCleanupAfterCommitFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	write, err := StageWrite(target, []byte("new"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := write.Commit(); err == nil {
		t.Fatal("expected rename over directory to fail")
	}
	write.Cleanup()
	assertNoAtomicTemps(t, dir)
}

type fakeSyncDir struct {
	syncErr     error
	closeErr    error
	syncCalled  bool
	closeCalled bool
}

func (d *fakeSyncDir) Sync() error {
	d.syncCalled = true
	return d.syncErr
}

func (d *fakeSyncDir) Close() error {
	d.closeCalled = true
	return d.closeErr
}

func TestStagedWriteCommitSyncsAndClosesParent(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	write, err := StageWrite(target, []byte("new"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	handle := &fakeSyncDir{}
	original := openDirForSync
	openDirForSync = func(path string) (syncDirHandle, error) {
		if path != dir {
			t.Fatalf("opened parent %q, want %q", path, dir)
		}
		return handle, nil
	}
	t.Cleanup(func() { openDirForSync = original })

	if err := write.Commit(); err != nil {
		t.Fatal(err)
	}
	if !handle.syncCalled || !handle.closeCalled {
		t.Fatalf("sync called=%v, close called=%v", handle.syncCalled, handle.closeCalled)
	}
	assertFileContent(t, target, "new")
	write.Cleanup()
	assertNoAtomicTemps(t, dir)
}

func TestStagedWriteCommitReportsPostRenameDirectoryFailures(t *testing.T) {
	openFailure := errors.New("open failure")
	syncFailure := errors.New("sync failure")
	closeFailure := errors.New("close failure")
	tests := []struct {
		name     string
		open     func(string) (syncDirHandle, error)
		expected []error
	}{
		{
			name: "open",
			open: func(string) (syncDirHandle, error) {
				return nil, openFailure
			},
			expected: []error{openFailure},
		},
		{
			name: "sync",
			open: func(string) (syncDirHandle, error) {
				return &fakeSyncDir{syncErr: syncFailure}, nil
			},
			expected: []error{syncFailure},
		},
		{
			name: "close",
			open: func(string) (syncDirHandle, error) {
				return &fakeSyncDir{closeErr: closeFailure}, nil
			},
			expected: []error{closeFailure},
		},
		{
			name: "sync and close",
			open: func(string) (syncDirHandle, error) {
				return &fakeSyncDir{syncErr: syncFailure, closeErr: closeFailure}, nil
			},
			expected: []error{syncFailure, closeFailure},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "target")
			write, err := StageWrite(target, []byte("new"), 0o644)
			if err != nil {
				t.Fatal(err)
			}
			original := openDirForSync
			openDirForSync = test.open
			defer func() { openDirForSync = original }()

			err = write.Commit()
			if err == nil || !strings.Contains(err.Error(), "may already be committed") {
				t.Fatalf("Commit() error = %v, want indeterminate replacement error", err)
			}
			for _, expected := range test.expected {
				if !errors.Is(err, expected) {
					t.Fatalf("Commit() error = %v, want wrapped %v", err, expected)
				}
			}
			assertFileContent(t, target, "new")
			write.Cleanup()
			assertNoAtomicTemps(t, dir)
		})
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func assertNoAtomicTemps(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".*.tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary files remain: %v", matches)
	}
}

func TestClip(t *testing.T) {
	if Clip("abcd", 3) != "abc…" {
		t.Fatal(Clip("abcd", 3))
	}
	if got := Clip("a界🙂z", 3); got != "a界🙂…" {
		t.Fatalf("unicode clip = %q", got)
	}
}
