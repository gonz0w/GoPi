// Package checkrun executes named checks through the restricted tool runtime.
package checkrun

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"forge/internal/ferr"
	"forge/internal/tool"
)

const checkOutputLimit = 8 << 10

type Definition struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	Hosts   []string `json:"hosts,omitempty"`
}

// Union preserves catalog order and rejects changes to an existing check.
func Union(catalog, task []Definition) ([]Definition, error) {
	var out []Definition
	seen := make(map[string]Definition)
	for _, group := range [][]Definition{catalog, task} {
		for _, row := range group {
			if prior, ok := seen[row.Name]; ok {
				if !slices.Equal(prior.Command, row.Command) || !slices.Equal(prior.Hosts, row.Hosts) {
					return nil, ferr.Lifecycle("checks", "conflicting named checks")
				}
				continue
			}
			row.Command = slices.Clone(row.Command)
			row.Hosts = slices.Clone(row.Hosts)
			seen[row.Name] = row
			out = append(out, row)
		}
	}
	return out, nil
}

type Result struct {
	Ran, Passed           bool
	Content, URI, Failure string
	Pass                  *Pass
}

// Pass binds the evidence to the command the harness actually ran. Only a
// successful run can produce one. Neither JSON nor stored text carries it.
type Pass struct {
	attemptID    string
	check        Definition
	content, uri string
}

func (p *Pass) Name() string { return p.check.Name }

func (p *Pass) Matches(attemptID string, check Definition, content, uri string) bool {
	return p != nil && attemptID != "" && p.attemptID == attemptID &&
		p.check.Name == check.Name && slices.Equal(p.check.Command, check.Command) &&
		slices.Equal(p.check.Hosts, check.Hosts) && p.content == content && p.uri == uri
}

var (
	rfcLikeTimestamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?`)
	durationToken    = regexp.MustCompile(`\b\d+(?:\.\d+)?s\b`)
	whitespaceSeq    = regexp.MustCompile(`\s+`)
)

// Run records a pass only for a successful attempt check. Verification uses
// an empty attempt ID and receives the same diagnostics without a pass.
func Run(ctx context.Context, rt tool.Runtime, attemptID string, check Definition) Result {
	check.Command = slices.Clone(check.Command)
	check.Hosts = slices.Clone(check.Hosts)
	if len(check.Command) == 0 {
		return result(check.Name, 1, "empty command")
	}
	if err := rt.AllowCommand(strings.Join(check.Command, " ")); err != nil {
		return result(check.Name, 1, err.Error())
	}
	for _, host := range check.Hosts {
		if err := rt.AllowNetwork(host); err != nil {
			return result(check.Name, 1, err.Error())
		}
	}
	if _, err := exec.LookPath(check.Command[0]); err != nil {
		return result(check.Name, 1, err.Error())
	}
	res, err := rt.Run(ctx, append([]string(nil), check.Command...), tool.ExecOpts{WorkDir: rt.Workspace()})
	if errors.Is(err, exec.ErrNotFound) {
		return result(check.Name, 1, err.Error())
	}
	out := combinedOutput(res)
	exit := res.ExitCode
	if err != nil {
		if exit == 0 {
			exit = 1
		}
		if out == "" {
			out = err.Error()
		}
	}
	r := result(check.Name, exit, out)
	r.Ran = true
	if err != nil || exit != 0 {
		r.Failure = failingHash(check.Name, exit, out)
		return r
	}
	r.Passed = true
	if attemptID != "" && ctx.Err() == nil {
		r.Pass = &Pass{attemptID: attemptID, check: check, content: r.Content, uri: r.URI}
	}
	return r
}

func normalizeOutput(s string) string {
	s = strings.TrimSpace(s)
	s = rfcLikeTimestamp.ReplaceAllString(s, " ")
	s = durationToken.ReplaceAllString(s, " ")
	s = whitespaceSeq.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func failingHash(name string, exit int, out string) string {
	payload := name + "\x00" + strconv.Itoa(exit) + "\x00" + normalizeOutput(out)
	sum := sha256.Sum256([]byte(payload))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func result(name string, exit int, out string) Result {
	out = truncate(out, checkOutputLimit)
	content := name + " exit " + strconv.Itoa(exit) + "\n" + out
	return Result{
		Content: content,
		URI:     failingHash(name, exit, out),
	}
}

func combinedOutput(res tool.ExecResult) string {
	switch {
	case res.Stdout == "":
		return res.Stderr
	case res.Stderr == "":
		return res.Stdout
	default:
		return res.Stdout + "\n" + res.Stderr
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
