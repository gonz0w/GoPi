package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"forge/internal/codevium"
	"forge/internal/help"
)

var workspacePrompts = [...]string{
	"Trusted Codevium client (absolute path)",
	"Agent profile (absolute path)",
	"Private work file (absolute path)",
	"Agent slot (agent-a or agent-b)",
	"Project ID",
	"Server incarnation",
	"Original import commit",
	"Private output parent (absolute path)",
}

var submitPrompts = [...]string{"Repair task ID or -", "Targets (file.go:Function separated by commas)", "Declared reads (comma-separated paths or -)", "Intent for the local model and Codevium", "Local model ID", "Loopback port", "Type submit to publish after checks"}

type workspaceForm struct {
	submit bool
	values [len(workspacePrompts) + len(submitPrompts)]string
	step   int
}

func outsideProject(root, path string) bool {
	info, err := os.Stat(root)
	if err != nil || !filepath.IsAbs(path) {
		return false
	}
	for {
		entry, err := os.Lstat(path)
		if err != nil || entry.Mode()&os.ModeSymlink != 0 || os.SameFile(entry, info) {
			return false
		}
		if filepath.Dir(path) == path {
			return true
		}
		path = filepath.Dir(path)
	}
}

func (a *App) workspaceInput(val string) {
	f := &a.selection
	if val == "" {
		a.announceWarning("Value required")
		return
	}
	f.values[f.step] = val
	f.step++
	if f.step < len(workspacePrompts) {
		a.openInput(inputWorkspace, workspacePrompts[f.step], false)
		return
	}
	if f.submit && f.step < len(f.values) {
		a.openInput(inputWorkspace, submitPrompts[f.step-len(workspacePrompts)], false)
		return
	}
	submit := f.submit
	v := f.values
	a.closeOverlay()
	p := codevium.Selection{Client: v[0], Config: v[1], Work: v[2], Agent: v[3], Project: v[4], Incarnation: v[5], Commit: v[6], Parent: v[7]}
	for _, path := range []string{p.Client, p.Config, p.Work, p.Parent} {
		if !outsideProject(a.rt.Cfg.Runtime.Workspace, path) {
			a.announceError("Use physical paths outside the active workspace")
			return
		}
	}
	job := codevium.Job{Selection: p}
	if submit {
		extra := v[len(workspacePrompts):]
		if extra[6] != "submit" {
			a.announceWarning("Submission cancelled")
			return
		}
		if extra[0] != "-" {
			job.Repair = extra[0]
		}
		job.Targets = extra[1]
		if extra[2] != "-" {
			job.Reads = extra[2]
		}
		job.Intent = extra[3]
		job.Model = extra[4]
		job.Port, _ = strconv.Atoi(extra[5])
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	a.busy = true
	a.status = "preparing workspace"
	a.worker(func(context.Context) {
		defer cancel()
		var topic help.Topic
		var err error
		if submit {
			result, failure := job.Submit(ctx)
			err = failure
			topic = help.Topic{ID: "codevium", Title: "Codevium proposal awaiting verification", Body: fmt.Sprintf("Project %s\nTask %s\nProposal %s", p.Project, result.Task, result.Revision)}
		} else {
			w, failure := p.Prepare(ctx)
			err = failure
			topic = help.Topic{ID: "codevium", Title: "Verified Codevium workspace", Body: fmt.Sprintf("Project %s\nTask %s\nRevision %s\nTree %s\nSource %s\n\nThe current session stays in its original workspace.", w.Project, w.Task, w.Revision, w.Tree, w.Path)}
		}

		a.post(func() {
			a.busy = false
			a.cancelling = false
			a.cancel = nil
			a.status = ""
			if err != nil {
				a.showHelpTopic(help.Topic{ID: "codevium", Title: "Check Codevium status before retry", Body: err.Error()})
				return
			}
			a.showHelpTopic(topic)
		})
	})
}
