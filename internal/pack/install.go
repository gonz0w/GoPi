package pack

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

func UserPacksDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".forge", "packs")
}

func DefaultDirs() []string {
	if d := UserPacksDir(); d != "" {
		return []string{d}
	}
	return nil
}

func InstallStock(sourceRoots ...string) error {
	dstRoot := UserPacksDir()
	if dstRoot == "" {
		return nil
	}
	return installStock(dstRoot, sourceRoots...)
}

func installStock(dstRoot string, sourceRoots ...string) error {
	type installation struct {
		src string
		dst string
	}

	var installations []installation
	var preflightErrs []error
	for _, srcRoot := range sourceRoots {
		if srcRoot == "" {
			continue
		}
		entries, err := os.ReadDir(srcRoot)
		if err != nil {
			if !os.IsNotExist(err) {
				preflightErrs = append(preflightErrs, fmt.Errorf("inspect stock pack source root %q: %w", srcRoot, err))
			}
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			src := filepath.Join(srcRoot, e.Name())
			manifestPath := filepath.Join(src, "pack.yaml")
			if _, err := os.Stat(manifestPath); err != nil {
				if !os.IsNotExist(err) {
					preflightErrs = append(preflightErrs, fmt.Errorf("inspect stock pack source %q manifest: %w", src, err))
				}
				continue
			}
			var source Manifest
			if err := readYAML(manifestPath, &source); err != nil {
				preflightErrs = append(preflightErrs, fmt.Errorf("read stock pack source %q manifest: %w", src, err))
				continue
			}
			if !source.Managed {
				continue
			}
			dst := filepath.Join(dstRoot, e.Name())
			installations = append(installations, installation{src: src, dst: dst})
		}
	}

	for _, installation := range installations {
		src, dst := installation.src, installation.dst
		if _, err := os.Lstat(dst); err == nil {
			var destination Manifest
			if err := readYAML(filepath.Join(dst, "pack.yaml"), &destination); err != nil {
				preflightErrs = append(preflightErrs, fmt.Errorf("stock pack source %q collides with existing destination %q: inspect destination manifest: %w", src, dst, err))
				continue
			}
			if !destination.Managed {
				preflightErrs = append(preflightErrs, fmt.Errorf("stock pack source %q collides with unmanaged destination %q", src, dst))
			}
		} else if !os.IsNotExist(err) {
			preflightErrs = append(preflightErrs, fmt.Errorf("inspect destination %q for stock pack source %q: %w", dst, src, err))
		}
	}
	if err := errors.Join(preflightErrs...); err != nil {
		return err
	}

	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		return fmt.Errorf("create stock pack destination root %q: %w", dstRoot, err)
	}
	for _, installation := range installations {
		if err := replacePack(installation.src, installation.dst); err != nil {
			return fmt.Errorf("install stock pack source %q at destination %q: %w", installation.src, installation.dst, err)
		}
	}
	return nil
}

func replacePack(src, dst string) error {
	return replacePackWithRename(src, dst, os.Rename)
}

func replacePackWithRename(src, dst string, rename func(string, string) error) error {
	parent := filepath.Dir(dst)
	stage, err := os.MkdirTemp(parent, "."+filepath.Base(dst)+".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := copyDir(src, stage); err != nil {
		return err
	}
	if _, err := os.Stat(dst); os.IsNotExist(err) {
		return rename(stage, dst)
	}
	backupRoot, err := os.MkdirTemp(parent, "."+filepath.Base(dst)+".backup-")
	if err != nil {
		return err
	}
	backup := filepath.Join(backupRoot, filepath.Base(dst))
	if err := rename(dst, backup); err != nil {
		if cleanupErr := os.RemoveAll(backupRoot); cleanupErr != nil {
			return fmt.Errorf("stage existing pack %q: %w; clean backup directory %q: %v", dst, err, backupRoot, cleanupErr)
		}
		return fmt.Errorf("stage existing pack %q: %w", dst, err)
	}
	if err := rename(stage, dst); err != nil {
		if rollbackErr := rename(backup, dst); rollbackErr != nil {
			return fmt.Errorf("activate replacement pack %q: %w; rollback failed, original retained at %q: %v", dst, err, backup, rollbackErr)
		}
		if cleanupErr := os.RemoveAll(backupRoot); cleanupErr != nil {
			return fmt.Errorf("activate replacement pack %q: %w; rollback succeeded but clean backup directory %q: %v", dst, err, backupRoot, cleanupErr)
		}
		return fmt.Errorf("activate replacement pack %q: %w; rolled back", dst, err)
	}
	if err := os.RemoveAll(backupRoot); err != nil {
		return fmt.Errorf("clean replaced pack backup %q: %w", backupRoot, err)
	}
	return nil
}

func readYAML(path string, out any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(raw, out)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		return copyFile(path, out)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
