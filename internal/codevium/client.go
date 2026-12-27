// Package codevium handles operator-initiated local assignments. The model
// receives no client tools, profile, deployment state or authority to publish.
package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Status struct {
	Project  string `json:"project"`
	Baseline string `json:"baseline"`
	Task     struct {
		ID         string `json:"task_id"`
		Objective  string `json:"objective_id"`
		Base       string `json:"source_revision"`
		State      string `json:"state"`
		Version    int    `json:"version"`
		Epoch      int    `json:"owner_epoch"`
		Cancelled  bool   `json:"cancelled"`
		Checkpoint struct {
			Schema string `json:"schema"`
			Role   string `json:"role"`
			Grant  struct {
				Paths    []string `json:"paths"`
				Actions  []string `json:"actions"`
				Budget   int      `json:"budget"`
				Deadline int64    `json:"deadline"`
			} `json:"grant"`
		} `json:"checkpoint"`
	} `json:"task"`
}

var (
	id             = regexp.MustCompile("^[a-f0-9]{32}$")
	revision       = regexp.MustCompile("^[a-f0-9]{64}$")
	pathPattern    = regexp.MustCompile("^[-a-zA-Z0-9_./]+$")
	claimPattern   = regexp.MustCompile("^claim: command outcome unresolved; query the original receipt ([0-9a-f]{32})\\n?$")
	receiptPattern = regexp.MustCompile("publication receipt ([0-9a-f]{32}) ")
	unresolved     = errors.New("publication unresolved: inspect original request before any retry")
)

func (s Status) valid() bool {
	t := s.Task
	return id.MatchString(s.Project) && id.MatchString(t.ID) && id.MatchString(t.Objective) && revision.MatchString(s.Baseline) && t.Base == s.Baseline && t.Checkpoint.Schema == "codevium.checkpoint/v1"
}

func (s Status) allowed(agent, file string) bool {
	if !s.ready(agent) {
		return false
	}
	if !fs.ValidPath(file) || !pathPattern.MatchString(file) || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
		return false
	}
	return s.covers(file)
}

func (s Status) ready(agent string) bool {
	t := s.Task
	g := t.Checkpoint.Grant
	if !s.valid() || t.Checkpoint.Role != agent || t.State != "ready" || t.Version != 1 || t.Epoch != 0 || t.Cancelled || g.Budget <= 0 || g.Deadline <= time.Now().Unix() || !slices.Contains(g.Actions, "claim") || !slices.Contains(g.Actions, "publish-revision") {
		return false
	}
	return len(g.Paths) > 0
}

func (s Status) covers(file string) bool {
	for _, p := range s.Task.Checkpoint.Grant.Paths {
		if p == "." || p == file || strings.HasPrefix(file, p+"/") {
			return true
		}
	}
	return false
}

type localClient struct {
	binary, state, work, agent string
	selection                  *Selection
	prepared                   Workspace
}

func (c localClient) role() string {
	if c.selection != nil {
		return c.selection.role()
	}
	return c.agent
}

func (c localClient) call(ctx context.Context, action string, out any, args ...string) error {
	if c.selection != nil {
		return c.selection.call(ctx, c.work, action, out, append([]string{"--agent", c.agent}, args...)...)
	}
	argv := []string{"local", action, "--state", c.state, "--work", c.work, "--agent", c.agent}
	return executeClient(ctx, c.binary, c.state, action, out, append(argv, args...))
}

func executeClient(ctx context.Context, binary, dir, action string, out any, argv []string) error {
	if a := currentAttempt(ctx); a != nil {
		start := time.Now()
		defer func() { a.ClientUS += time.Since(start).Microseconds() }()
	}
	cmd := exec.CommandContext(ctx, binary, argv...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil || json.Unmarshal(stdout.Bytes(), out) != nil {
		if action == "claim" {
			if m := claimPattern.FindSubmatch(stderr.Bytes()); m != nil {
				return &claimUnresolved{request: string(m[1])}
			}
		}
		if action == "propose" {
			if m := receiptPattern.FindSubmatch(stderr.Bytes()); m != nil {
				return fmt.Errorf("%w (receipt %s)", unresolved, m[1])
			}
			return unresolved
		}
		return fmt.Errorf("Codevium %s failed or returned an invalid response", action)
	}
	return nil
}

func (c localClient) inspect(ctx context.Context) (Status, error) {
	var s Status
	if err := c.call(ctx, "task-status", &s, "--as", c.agent); err != nil {
		return s, err
	}
	if !s.valid() || s.Task.Checkpoint.Role != c.role() || (c.selection != nil && (!slices.Contains(s.Task.Checkpoint.Grant.Actions, "inspect") || !slices.Contains(s.Task.Checkpoint.Grant.Actions, "checkpoint") || s.Task.ID != c.prepared.Task || s.Project != c.prepared.Project || s.Baseline != c.prepared.Revision)) {
		return Status{}, errors.New("invalid assignment")
	}
	return s, nil
}

// Preserve only the installed client's exact request ID. A request is not proof of ownership.
type claimUnresolved struct{ request string }

func (e *claimUnresolved) Error() string {
	return fmt.Sprintf("claim unconfirmed (request %s). Forge publication not attempted. Inspect the original receipt and outstanding project work before further action", e.request)
}

// Claim has no publication side effect. Only a verified reply permits the
// separate propose command, which rechecks ownership with Codevium.
func (c localClient) claim(ctx context.Context, s Status) (string, error) {
	type fence struct {
		Receipt  string `json:"receipt"`
		Task     string `json:"task"`
		Baseline string `json:"baseline"`
		Version  int    `json:"version"`
		Epoch    int    `json:"owner_epoch"`
		Until    int64  `json:"lease_until_unix"`
	}
	var lease fence
	err := c.call(ctx, "claim", &lease)
	var pending *claimUnresolved
	if errors.As(err, &pending) {
		return "", pending
	}
	if err != nil || !id.MatchString(lease.Receipt) ||
		lease.Task != s.Task.ID || lease.Baseline != s.Baseline || lease.Version != s.Task.Version+1 ||
		lease.Epoch != s.Task.Epoch+1 || lease.Until <= time.Now().Unix() {
		return "", errors.New("claim unconfirmed. Forge publication not attempted. Inspect task status, original requests and outstanding project work before further action")
	}
	if c.selection != nil {
		prior := lease
		lease = fence{}
		if err := c.call(ctx, "checkpoint", &lease, "--resume-claim", prior.Receipt, "--progress", "Combined candidate passed local checks"); err != nil || !id.MatchString(lease.Receipt) || lease.Receipt == prior.Receipt || lease.Task != prior.Task || lease.Baseline != prior.Baseline || lease.Version != prior.Version+1 || lease.Epoch != prior.Epoch || lease.Until != prior.Until || lease.Until <= time.Now().Unix() {
			return "", fmt.Errorf("checkpoint unconfirmed after claim %s. Inspect the original requests before further action", prior.Receipt)
		}
	}
	return lease.Receipt, nil
}

type proposal struct {
	Revision string `json:"revision"`
	Task     string `json:"task"`
	Receipt  string `json:"receipt,omitempty"`
}

func (c localClient) recover(ctx context.Context, receipt string) (proposal, error) {
	var p proposal
	if !id.MatchString(receipt) {
		return p, errors.New("original publication receipt required")
	}
	if err := c.call(ctx, "recover-proposal", &p, "--receipt", receipt); err != nil || p.Receipt != receipt || !revision.MatchString(p.Revision) || !id.MatchString(p.Task) {
		return proposal{}, unresolved
	}
	return p, nil
}
