package gui

import (
	"context"
	"encoding/json"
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

var verifyPrompts = [...]string{"Trusted Codevium client (absolute path)", "Private deployment state (absolute path)", "Private work file (absolute path)", "Accepted source (absolute path)", "Project ID", "Accepted revision", "Acceptance receipt", "Expected proposal IDs (comma-separated)"}

type workspaceForm struct {
	verify bool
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
	if f.verify && f.step < len(verifyPrompts) {
		a.openInput(inputWorkspace, verifyPrompts[f.step], false)
		return
	}
	if !f.verify && f.step < len(workspacePrompts) {
		a.openInput(inputWorkspace, workspacePrompts[f.step], false)
		return
	}
	if f.submit && f.step < len(f.values) {
		a.openInput(inputWorkspace, submitPrompts[f.step-len(workspacePrompts)], false)
		return
	}
	verify, submit := f.verify, f.submit
	v := f.values
	a.closeOverlay()
	p := codevium.Selection{Client: v[0], Config: v[1], Work: v[2], Agent: v[3], Project: v[4], Incarnation: v[5], Commit: v[6], Parent: v[7]}
	paths := []string{p.Client, p.Config, p.Work, p.Parent}
	if verify {
		paths = v[:4]
	}
	for _, path := range paths {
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
	if verify {
		a.status = "verifying acceptance"
	}
	a.worker(func(context.Context) {
		defer cancel()
		var topic help.Topic
		var err error
		var timings string
		if verify {
			request := codevium.Verification{Client: v[0], State: v[1], Work: v[2], Source: v[3], Project: v[4], Revision: v[5], Receipt: v[6], Members: v[7]}
			result, display, failure := request.VerifyWithTimings(ctx)
			timings = display
			err = failure
			body, _ := json.MarshalIndent(result, "", "  ")
			topic = help.Topic{ID: "codevium", Title: "Verified Codevium acceptance", Body: string(body)}
		} else if submit {
			result, display, failure := job.SubmitWithTimings(ctx)
			timings = display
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
			a.showHelpTopic(workspaceResult(topic, err, timings))
		})
	})
}

func workspaceResult(topic help.Topic, err error, timings string) help.Topic {
	if err != nil {
		topic = help.Topic{ID: "codevium", Title: "Check Codevium status before retry", Body: err.Error()}
	}
	if timings != "" {
		topic.Body += "\n\n" + timings
	}
	return topic
}
