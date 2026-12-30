package codevium

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"syscall"
	"time"
)

// Selection is supplied only by the operator. Never load it from project configuration.
type Selection struct {
	Client, Config, Work, Agent, Project, Incarnation, Commit, Parent, Repair string
}

type Workspace struct {
	Project  string `json:"project"`
	Task     string `json:"task"`
	Revision string `json:"revision"`
	Tree     string `json:"tree"`
	Path     string `json:"path"`
}

var gitCommit = regexp.MustCompile("^[0-9a-f]{40}$")

func (p Selection) call(ctx context.Context, work, action string, out any, args ...string) error {
	if p.Repair != "" && action != "checkout" {
		args = append(args, "--repair", p.Repair)
	}
	argv := []string{"local", action, "--config", p.Config, "--project", p.Project, "--incarnation", p.Incarnation, "--work", work}
	return executeClient(ctx, p.Client, filepath.Dir(p.Config), action, out, append(argv, args...))
}

// Prepare creates a fresh baseline without claiming work or starting a session.
func (p Selection) Prepare(ctx context.Context) (Workspace, error) {
	var empty Workspace
	invalid := errors.New("invalid Codevium selection or work file")
	for _, path := range []string{p.Client, p.Config, p.Work, p.Parent} {
		real, err := filepath.EvalSymlinks(path)
		if err != nil || !filepath.IsAbs(path) || real != path {
			return empty, invalid
		}
	}
	parent, err := os.Stat(p.Parent)
	if err != nil || !parent.IsDir() || parent.Mode().Perm()&0077 != 0 {
		return empty, errors.New("private workspace parent required")
	}
	owner, ok := parent.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) {
		return empty, invalid
	}
	if !gitCommit.MatchString(p.Commit) {
		return empty, invalid
	}
	raw, w, task, err := p.assignment()
	if err != nil {
		return empty, err
	}
	tmp, err := os.MkdirTemp("", "forge-selection-")
	if err != nil {
		return empty, invalid
	}
	defer os.RemoveAll(tmp)
	pin := filepath.Join(tmp, "work.json")
	if os.WriteFile(pin, raw, 0600) != nil {
		return empty, invalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	inspect := func() (Status, error) {
		var s Status
		if err := p.call(ctx, pin, "task-status", &s, "--agent", p.Agent, "--as", p.Agent); err != nil {
			return Status{}, err
		}
		if !s.ready(p.role()) || !slices.Contains(s.Task.Checkpoint.Grant.Actions, "inspect") || s.Project != p.Project || s.Task.ID != task || s.Task.Objective != w.Objective || s.Baseline != w.Baseline {
			return Status{}, errors.New("Codevium assignment unavailable or changed")
		}
		return s, nil
	}
	before, err := inspect()
	if err != nil {
		return empty, err
	}
	dir, err := os.MkdirTemp(p.Parent, "forge-"+p.Project+"-")
	if err != nil {
		return empty, errors.New("cannot create private workspace")
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "source")
	var checkout struct {
		Incarnation string `json:"current_incarnation"`
		Path        string `json:"output_directory"`
		Revision    string `json:"revision_id"`
		Tree        string `json:"tree_id"`
	}
	if err := p.call(ctx, pin, "checkout", &checkout, "--revision", w.Baseline, "--import-commit", p.Commit, "--out", path); err != nil {
		return empty, err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || checkout.Incarnation != p.Incarnation || checkout.Path != path || checkout.Revision != w.Baseline || checkout.Tree != w.Tree {
		return empty, errors.New("Codevium checkout identity mismatch")
	}
	if tree, err := snapshot(path, ""); err != nil || tree != w.Tree {
		return empty, badSource
	}
	after, err := inspect()
	current, readErr := readWork(p.Work)
	if err != nil || readErr != nil || !reflect.DeepEqual(before, after) || !bytes.Equal(current, raw) || ctx.Err() != nil {
		return empty, errors.New("Codevium assignment changed during checkout")
	}
	keep = true
	return Workspace{p.Project, task, w.Baseline, w.Tree, path}, nil
}

func (p Selection) role() string {
	if p.Repair != "" {
		return "repair"
	}
	return p.Agent
}

type workRecord struct {
	Schema, Project, Baseline, Tree, Objective string
	A                                          string `json:"task_a"`
	B                                          string `json:"task_b"`
}

const singleGoWork = "codevium.local-go-work/v1"

func (w workRecord) supported() bool {
	return w.Schema == "codevium.local-work/v1" ||
		w.Schema == singleGoWork && w.B == "" && id.MatchString(w.A) &&
			id.MatchString(w.Objective) && revision.MatchString(w.Baseline) && revision.MatchString(w.Tree)
}

func (p Selection) assignment() ([]byte, workRecord, string, error) {
	var w workRecord
	invalid := errors.New("invalid Codevium work selection")
	if p.Repair != "" && !id.MatchString(p.Repair) {
		return nil, w, "", invalid
	}
	if !id.MatchString(p.Project) || !revision.MatchString(p.Incarnation) || (p.Agent != "agent-a" && p.Agent != "agent-b") {
		return nil, w, "", invalid
	}
	raw, err := readWork(p.Work)

	if err != nil || json.Unmarshal(raw, &w) != nil || !w.supported() || w.Project != p.Project || !revision.MatchString(w.Tree) {
		return nil, w, "", invalid
	}
	if w.Schema == singleGoWork && p.role() != "agent-a" {
		return nil, w, "", invalid
	}
	task := w.A
	if p.Agent == "agent-b" {
		task = w.B
	}
	if p.Repair != "" {
		task = p.Repair
	}

	if !id.MatchString(task) {
		return nil, w, "", invalid
	}
	return raw, w, task, nil
}
func (p Selection) lookup(ctx context.Context, receipt string) (proposal, error) {
	for _, path := range []string{p.Client, p.Config, p.Work} {
		if real, err := filepath.EvalSymlinks(path); err != nil || real != path || !filepath.IsAbs(path) {
			return proposal{}, unresolved
		}
	}
	raw, _, task, err := p.assignment()
	if err != nil {
		return proposal{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	c := localClient{agent: p.Agent, work: p.Work, selection: &p}
	result, err := c.recover(ctx, receipt)
	current, readErr := readWork(p.Work)
	if err != nil || result.Task != task || readErr != nil || !bytes.Equal(raw, current) {
		return proposal{}, unresolved
	}
	return result, nil
}
