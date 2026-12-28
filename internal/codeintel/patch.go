package codeintel

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"forge/internal/fsx"
	"forge/internal/tool"
)

func ApplyPatch(root, diff string) (string, error) {
	return applyPatch(root, diff, nil)
}
func applyPatch(root, diff string, record func(tool.FileReceipt)) (string, error) {
	return commitPatch(root, diff, nil, record)
}
func commitPatch(root, diff string, observe func(string), record func(tool.FileReceipt)) (string, error) {
	files, err := splitDiff(diff)
	if err != nil {
		return "", err
	}

	type replacement struct {
		file diffFile
		path string
		data []byte
	}
	replacements := make([]replacement, 0, len(files))
	for _, file := range files {
		path, err := fsx.AbsJoin(root, file.path)
		if err != nil {
			return "", err
		}
		if !fsx.Within(root, path) {
			return "", fmt.Errorf("path outside workspace: %s", file.path)
		}
		old, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		next, err := applyHunks(string(old), file.hunks)
		if err != nil {
			return "", fmt.Errorf("%s: %w", file.path, err)
		}
		replacements = append(replacements, replacement{file: file, path: path, data: []byte(next)})
	}

	for _, replacement := range replacements {
		if err := os.MkdirAll(filepath.Dir(replacement.path), 0o755); err != nil {
			return "", err
		}
	}
	staged := make([]*fsx.StagedWrite, 0, len(replacements))
	defer func() {
		for _, write := range staged {
			write.Cleanup()
		}
	}()
	for _, replacement := range replacements {
		write, err := fsx.StageWrite(replacement.path, replacement.data, 0o644)
		if err != nil {
			return "", fmt.Errorf("stage %s: %w", replacement.file.path, err)
		}
		staged = append(staged, write)
	}
	for i, write := range staged {
		r := replacements[i]
		if observe != nil {
			observe(r.file.path)
		}
		if err := write.Commit(); err != nil {
			if i > 0 {
				return "", fmt.Errorf("patch commit indeterminate: committed %d of %d files before failure: %w", i, len(staged), err)
			}
			return "", fmt.Errorf("commit patch: %w", err)
		}
		if record != nil {
			record(tool.Written(r.file.path, r.data))
		}
	}
	done := make([]string, 0, len(files))
	for _, file := range files {
		done = append(done, file.path)
	}
	return "patched " + strings.Join(done, ", "), nil
}

type diffFile struct {
	path  string
	hunks []hunk
}

type hunk struct {
	oldStart, oldCount int
	newStart, newCount int
	lines              []string
}

type parsedDiffFile struct {
	diffFile
	oldPath string
	hasNew  bool
}

func splitDiff(diff string) ([]diffFile, error) {
	diff = strings.ReplaceAll(diff, "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(diff, "\n"), "\n")
	var files []diffFile
	var current *parsedDiffFile
	seen := make(map[string]bool)

	finish := func() error {
		if current == nil {
			return nil
		}
		if !current.hasNew {
			return fmt.Errorf("missing +++ header for %s", current.oldPath)
		}
		if len(current.hunks) == 0 {
			return fmt.Errorf("file %s has no hunks", current.path)
		}
		for _, h := range current.hunks {
			if err := validateHunkCounts(h); err != nil {
				return fmt.Errorf("%s: %w", current.path, err)
			}
		}
		if seen[current.path] {
			return fmt.Errorf("duplicate file headers for %s", current.path)
		}
		seen[current.path] = true
		files = append(files, current.diffFile)
		current = nil
		return nil
	}

	for lineNumber, line := range lines {
		if current != nil && len(current.hunks) > 0 && !hunkComplete(current.hunks[len(current.hunks)-1]) {
			h := &current.hunks[len(current.hunks)-1]
			if line == `\ No newline at end of file` {
				if len(h.lines) == 0 {
					return nil, fmt.Errorf("line %d: newline marker without hunk line", lineNumber+1)
				}
				continue
			}
			if line == "" || !strings.ContainsRune(" +-", rune(line[0])) {
				return nil, fmt.Errorf("line %d: malformed hunk body", lineNumber+1)
			}
			h.lines = append(h.lines, line)
			if err := validateHunkMaximums(*h); err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNumber+1, err)
			}
			continue
		}

		switch {
		case strings.HasPrefix(line, "--- "):
			if current != nil {
				if !current.hasNew {
					return nil, fmt.Errorf("line %d: duplicate --- header", lineNumber+1)
				}
				if err := finish(); err != nil {
					return nil, err
				}
			}
			oldPath, err := parseDiffPath(strings.TrimPrefix(line, "--- "), "a/")
			if err != nil {
				return nil, fmt.Errorf("line %d: malformed --- header: %w", lineNumber+1, err)
			}
			current = &parsedDiffFile{oldPath: oldPath}
		case strings.HasPrefix(line, "+++ "):
			if current == nil {
				return nil, fmt.Errorf("line %d: +++ header without --- header", lineNumber+1)
			}
			if current.hasNew {
				return nil, fmt.Errorf("line %d: duplicate +++ header", lineNumber+1)
			}
			newPath, err := parseDiffPath(strings.TrimPrefix(line, "+++ "), "b/")
			if err != nil {
				return nil, fmt.Errorf("line %d: malformed +++ header: %w", lineNumber+1, err)
			}
			if newPath == "/dev/null" {
				return nil, fmt.Errorf("line %d: file deletion is not supported", lineNumber+1)
			}
			if current.oldPath != "/dev/null" && current.oldPath != newPath {
				return nil, fmt.Errorf("line %d: file rename is not supported: %s to %s", lineNumber+1, current.oldPath, newPath)
			}
			current.path = newPath
			current.hasNew = true
		case strings.HasPrefix(line, "@@ "):
			if current == nil || !current.hasNew {
				return nil, fmt.Errorf("line %d: hunk without complete file headers", lineNumber+1)
			}
			h, err := parseHunkHeader(line)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNumber+1, err)
			}
			current.hunks = append(current.hunks, h)
		case line == `\ No newline at end of file`:
			if current == nil || len(current.hunks) == 0 {
				return nil, fmt.Errorf("line %d: newline marker without hunk", lineNumber+1)
			}
		case strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "@@"):
			return nil, fmt.Errorf("line %d: malformed diff header", lineNumber+1)
		case line != "" && len(line) > 0 && strings.ContainsRune(" +-", rune(line[0])):
			return nil, fmt.Errorf("line %d: hunk line outside declared counts", lineNumber+1)
		}
	}
	if err := finish(); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no diff files")
	}
	return files, nil
}

func parseDiffPath(value, prefix string) (string, error) {
	value = strings.TrimSpace(strings.SplitN(value, "\t", 2)[0])
	if value == "" {
		return "", fmt.Errorf("missing path")
	}
	if value == "/dev/null" {
		return value, nil
	}
	value = strings.TrimPrefix(value, prefix)
	if value == "" || value == "." {
		return "", fmt.Errorf("missing path")
	}
	return value, nil
}

func parseHunkHeader(line string) (hunk, error) {
	if !strings.HasPrefix(line, "@@ ") {
		return hunk{}, fmt.Errorf("malformed hunk header %q", line)
	}
	end := strings.Index(line[3:], " @@")
	if end < 0 {
		return hunk{}, fmt.Errorf("malformed hunk header %q", line)
	}
	ranges := strings.Fields(line[3 : 3+end])
	if len(ranges) != 2 || !strings.HasPrefix(ranges[0], "-") || !strings.HasPrefix(ranges[1], "+") {
		return hunk{}, fmt.Errorf("malformed hunk header %q", line)
	}
	oldStart, oldCount, err := parseHunkRange(ranges[0][1:])
	if err != nil {
		return hunk{}, fmt.Errorf("malformed old hunk range: %w", err)
	}
	newStart, newCount, err := parseHunkRange(ranges[1][1:])
	if err != nil {
		return hunk{}, fmt.Errorf("malformed new hunk range: %w", err)
	}
	return hunk{oldStart: oldStart, oldCount: oldCount, newStart: newStart, newCount: newCount}, nil
}

func parseHunkRange(value string) (int, int, error) {
	parts := strings.Split(value, ",")
	if len(parts) > 2 || parts[0] == "" {
		return 0, 0, fmt.Errorf("invalid range %q", value)
	}
	start, err := strconv.Atoi(parts[0])
	if err != nil || start < 0 {
		return 0, 0, fmt.Errorf("invalid range %q", value)
	}
	count := 1
	if len(parts) == 2 {
		count, err = strconv.Atoi(parts[1])
		if err != nil || count < 0 {
			return 0, 0, fmt.Errorf("invalid range %q", value)
		}
	}
	if count > 0 && start == 0 {
		return 0, 0, fmt.Errorf("invalid range %q", value)
	}
	return start, count, nil
}

func hunkCounts(h hunk) (old, new int) {
	for _, line := range h.lines {
		switch line[0] {
		case ' ':
			old++
			new++
		case '-':
			old++
		case '+':
			new++
		}
	}
	return old, new
}

func hunkComplete(h hunk) bool {
	old, new := hunkCounts(h)
	return old == h.oldCount && new == h.newCount
}

func validateHunkMaximums(h hunk) error {
	old, new := hunkCounts(h)
	if old > h.oldCount || new > h.newCount {
		return fmt.Errorf("hunk line counts exceed header: got -%d +%d, want -%d +%d", old, new, h.oldCount, h.newCount)
	}
	return nil
}

func validateHunkCounts(h hunk) error {
	old, new := hunkCounts(h)
	if old != h.oldCount || new != h.newCount {
		return fmt.Errorf("hunk line counts do not match header: got -%d +%d, want -%d +%d", old, new, h.oldCount, h.newCount)
	}
	return nil
}

func applyHunks(old string, hunks []hunk) (string, error) {
	src := strings.Split(strings.ReplaceAll(old, "\r\n", "\n"), "\n")
	var out []string
	cursor := 1
	for _, h := range hunks {
		target := h.oldStart
		if h.oldCount == 0 {
			target++
		}
		if target < cursor {
			return "", fmt.Errorf("overlapping or out-of-order hunk at %d", h.oldStart)
		}
		if target > len(src)+1 {
			return "", fmt.Errorf("hunk starts beyond end of file at %d", h.oldStart)
		}
		for cursor < target && cursor <= len(src) {
			out = append(out, src[cursor-1])
			cursor++
		}
		newTarget := h.newStart
		if h.newCount == 0 {
			newTarget++
		}
		if newTarget != len(out)+1 {
			return "", fmt.Errorf("inconsistent new-file hunk position at %d", h.newStart)
		}
		for _, line := range h.lines {
			switch line[0] {
			case ' ':
				if cursor > len(src) || src[cursor-1] != line[1:] {
					return "", fmt.Errorf("context mismatch at %d", cursor)
				}
				out = append(out, line[1:])
				cursor++
			case '-':
				if cursor > len(src) || src[cursor-1] != line[1:] {
					return "", fmt.Errorf("deletion mismatch at %d", cursor)
				}
				cursor++
			case '+':
				out = append(out, line[1:])
			}
		}
	}
	for cursor <= len(src) {
		out = append(out, src[cursor-1])
		cursor++
	}
	return strings.Join(out, "\n"), nil
}
