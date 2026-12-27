package codeintel

import (
	"context"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

// InterviewCard describes names and conventional targets, never source or recipes.
type InterviewCard struct {
	Languages map[string]int `json:"languages"`
	TestFiles int            `json:"test_files"`
	Makefile  bool           `json:"makefile"`
	Targets   []string       `json:"make_targets,omitempty"`
	Partial   bool           `json:"partial,omitempty"`
}

var languageID = regexp.MustCompile(`^[a-zA-Z0-9_+#.-]{1,32}$`)

func (c *Catalog) Interview(ctx context.Context, allow func(string) bool) (InterviewCard, error) {
	card := InterviewCard{Languages: map[string]int{}}
	if c == nil || c.workspace == "" || allow == nil || !allow(".") {
		return card, fs.ErrPermission
	}
	if err := ctx.Err(); err != nil {
		return card, err
	}
	root, err := os.OpenRoot(c.workspace)
	if err != nil {
		return card, err
	}
	defer root.Close()
	if allow("Makefile") {
		if info, err := root.Lstat("Makefile"); err == nil && info.Mode().IsRegular() {
			card.Makefile = true
			if data := currentSource(root, "Makefile", 64<<10); data != nil {
				card.Targets = makeGates(string(data))
			} else {
				card.Partial = true
			}
		}
	}
	remaining := 4096
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if remaining == 0 {
			card.Partial = true
			return fs.SkipAll
		}
		remaining--
		if err != nil {
			card.Partial = true
			return nil
		}
		if name == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || excludedIndexDir(d.Name()) || !allow(name) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		lang, _, ok := c.LangFor(name)
		if !ok || !languageID.MatchString(lang) {
			return nil
		}
		card.Languages[lang]++
		stem := strings.TrimSuffix(d.Name(), path.Ext(name))
		if strings.HasSuffix(stem, "_test") || strings.HasPrefix(stem, "test_") || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || strings.HasPrefix(name, "tests/") || strings.Contains(name, "/tests/") {
			card.TestFiles++
		}
		return nil
	})
	return card, err
}

// Accept only literal, familiar rule names. Never evaluate Make syntax.
func makeGates(text string) []string {
	seen := map[string]bool{}
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "\t") {
			continue
		}
		names, tail, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(tail, "=") || strings.ContainsAny(names, "#$=") {
			continue
		}
		for _, name := range strings.Fields(names) {
			switch name {
			case "build", "check", "test", "race", "smoke", "lint", "vet", "verify", "check-format", "mod-check":
				if !seen[name] {
					out = append(out, name)
					seen[name] = true
				}
			}
		}
	}
	sort.Strings(out)
	return out
}
