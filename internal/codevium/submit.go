package codevium

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"forge/internal/provider/openai"
)

// Job describes explicit operator input. It never comes from a workspace or a model.
type Job struct {
	Selection
	Targets, Reads, ContextFiles, Intent, Model string
	Port                                        int
}

type target struct{ file, name string }

func (j Job) Submit(ctx context.Context) (proposal, error) {
	if j.Port < 1 || j.Port > 65535 || strings.TrimSpace(j.Model) == "" {
		return proposal{}, errors.New("local model, port and intent required")
	}
	return j.submit(ctx, worker{model: openai.NewLoopback(j.Model, uint16(j.Port))})
}

func (j Job) submit(ctx context.Context, w worker) (proposal, error) {
	var empty proposal
	if strings.TrimSpace(j.Intent) == "" || len(j.Intent) > 512 {
		return empty, errors.New("intent required")
	}
	var targets []target
	seen := map[string]bool{}
	for _, pair := range strings.Split(j.Targets, ",") {
		file, name, ok := strings.Cut(pair, ":")
		if !ok || name == "" || file == "" || seen[file] || len(targets) >= 4 {
			return empty, errors.New("select one to four distinct file.go:Function targets")
		}
		seen[file] = true
		targets = append(targets, target{file, name})
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	workspace, err := j.Prepare(ctx)
	if err != nil {
		return empty, err
	}
	// Submit owns this fresh checkout. Client request journals live elsewhere.
	defer os.RemoveAll(filepath.Dir(workspace.Path))
	w.client = localClient{agent: j.Agent, work: j.Work, selection: &j.Selection, prepared: workspace}
	w.check = checkGo
	return w.propose(ctx, assignment{baseline: workspace.Path, file: targets[0].file, name: targets[0].name, others: targets[1:], reads: j.Reads, contextFiles: j.ContextFiles, intent: j.Intent})
}

func (w worker) stillReady(ctx context.Context, s Status, unchanged func() bool) bool {
	current, err := w.client.inspect(ctx)
	return err == nil && reflect.DeepEqual(current, s) && unchanged() && current.ready(w.client.role()) && ctx.Err() == nil
}

func (w worker) editOthers(ctx context.Context, a assignment, s Status, files map[string]bool, dir string, unchanged func() bool) error {
	// Validate every requested path and symbol before disclosing the first fragment.
	for _, t := range append([]target{{a.file, a.name}}, a.others...) {
		if !files[t.file] || !s.allowed(w.client.role(), t.file) {
			return denied
		}
		src, err := os.ReadFile(filepath.Join(dir, t.file))
		if err != nil {
			return badSource
		}
		if _, err := timedContext(ctx, src, t.name, t.file); err != nil {
			return err
		}
	}
	for _, t := range a.others {
		path := filepath.Join(dir, t.file)
		src, err := os.ReadFile(path)
		if err != nil {
			return badSource
		}
		fragment, err := timedContext(ctx, src, t.name, t.file)
		if err != nil {
			return err
		}
		if !w.stillReady(ctx, s, unchanged) {
			return denied
		}
		body, err := fill(ctx, w.model, editGoal(t.name, a.intent), fragment)
		if err != nil {
			return err
		}
		edited, err := replaceBody(src, t.name, body)
		if err != nil {
			return err
		}
		if os.WriteFile(path, edited, 0644) != nil {
			return badSource
		}
		nextAttempt(ctx, "initial")
	}
	return nil
}
