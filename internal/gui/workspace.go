package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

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

type workspaceForm struct {
	values [len(workspacePrompts)]string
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
	if f.step < len(f.values) {
		a.openInput(inputWorkspace, workspacePrompts[f.step], false)
		return
	}
	v := f.values
	a.closeOverlay()
	p := codevium.Selection{Client: v[0], Config: v[1], Work: v[2], Agent: v[3], Project: v[4], Incarnation: v[5], Commit: v[6], Parent: v[7]}
	for _, path := range []string{p.Client, p.Config, p.Work, p.Parent} {
		if !outsideProject(a.rt.Cfg.Runtime.Workspace, path) {
			a.announceError("Use physical paths outside the active workspace")
			return
		}
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	a.busy = true
	a.status = "preparing workspace"
	a.worker(func(context.Context) {
		defer cancel()
		w, err := p.Prepare(ctx)
		a.post(func() {
			a.busy = false
			a.cancelling = false
			a.cancel = nil
			a.status = ""
			if err != nil {
				a.announceError(err.Error())
				return
			}
			a.showHelpTopic(help.Topic{ID: "codevium", Title: "Verified Codevium workspace", Body: fmt.Sprintf("Project %s\nTask %s\nRevision %s\nTree %s\nSource %s\n\nThe current session stays in its original workspace.", w.Project, w.Task, w.Revision, w.Tree, w.Path)})
		})
	})
}
