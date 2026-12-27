package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type syncDirHandle interface {
	Sync() error
	Close() error
}

var openDirForSync = func(path string) (syncDirHandle, error) {
	return os.Open(path)
}

// StagedWrite is a synced temporary file ready to atomically replace its target.
type StagedWrite struct {
	target string
	temp   string
}

// StageWrite writes data to a same-directory temporary file. Existing file
// permissions are preserved; defaultMode is used when target does not exist.
func StageWrite(target string, data []byte, defaultMode fs.FileMode) (*StagedWrite, error) {
	mode := defaultMode
	if info, err := os.Stat(target); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("atomic write target is not a regular file: %s", target)
		}
		mode = info.Mode()
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect atomic write target %q: %w", target, err)
	}

	temp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return nil, fmt.Errorf("create atomic write temp for %q: %w", target, err)
	}
	tempName := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if err := temp.Chmod(mode); err != nil {
		cleanup()
		return nil, fmt.Errorf("set atomic write mode for %q: %w", target, err)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return nil, fmt.Errorf("write atomic temp for %q: %w", target, err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return nil, fmt.Errorf("sync atomic temp for %q: %w", target, err)
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return nil, fmt.Errorf("close atomic temp for %q: %w", target, err)
	}
	return &StagedWrite{target: target, temp: tempName}, nil
}

// Commit atomically renames the staged file over its target.
func (w *StagedWrite) Commit() error {
	if w.temp == "" {
		return fmt.Errorf("atomic write for %q is no longer staged", w.target)
	}
	if err := os.Rename(w.temp, w.target); err != nil {
		return fmt.Errorf("rename atomic temp over %q: %w", w.target, err)
	}
	w.temp = ""
	if err := syncDir(filepath.Dir(w.target)); err != nil {
		return fmt.Errorf("atomic replacement of %q may already be committed: %w", w.target, err)
	}
	return nil
}

// Cleanup removes an uncommitted temporary file.
func (w *StagedWrite) Cleanup() {
	if w != nil && w.temp != "" {
		_ = os.Remove(w.temp)
		w.temp = ""
	}
}

// AtomicWrite stages and atomically replaces one file.
func AtomicWrite(target string, data []byte, defaultMode fs.FileMode) error {
	w, err := StageWrite(target, data, defaultMode)
	if err != nil {
		return err
	}
	defer w.Cleanup()
	return w.Commit()
}

func syncDir(path string) error {
	dir, err := openDirForSync(path)
	if err != nil {
		return fmt.Errorf("open parent directory %q for sync: %w", path, err)
	}
	syncErr := dir.Sync()
	closeErr := dir.Close()
	if syncErr != nil && closeErr != nil {
		return fmt.Errorf("sync and close parent directory %q: %w", path, errors.Join(syncErr, closeErr))
	}
	if syncErr != nil {
		return fmt.Errorf("sync parent directory %q: %w", path, syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close parent directory %q after sync: %w", path, closeErr)
	}
	return nil
}
