package gui

import (
	"context"
	"strings"

	"forge/internal/pack"
	"forge/internal/project"
)

type uiSnapshot struct {
	initialized bool
	intelLangs  string
	intelCtags  string
	intelLSP    string
	packCounts  map[string]int
}

func (a *App) readUISnapshot() uiSnapshot {
	snapshot := uiSnapshot{
		initialized: project.Initialized(a.rt.Cfg.Runtime.Workspace),
		packCounts:  map[string]int{},
	}
	if a.rt.Intel != nil {
		status := a.rt.Intel.Status()
		snapshot.intelLangs = strings.Join(status.Langs, ",")
		if snapshot.intelLangs == "" {
			snapshot.intelLangs = "off"
		}
		snapshot.intelCtags = onOff(status.Ctags)
		snapshot.intelLSP = strings.Join(status.LSP, ",")
	}
	if a.rt.Packs != nil {
		for _, viewName := range []string{"backlog", "milestone"} {
			view, ok := a.rt.Packs.View(viewName)
			if !ok {
				continue
			}
			path := pack.ResolvePath(a.rt.Cfg.Runtime.Workspace, view.Source.Path)
			if doc, err := pack.LoadList(path); err == nil {
				key := viewName
				if key == "milestone" {
					key = "milestones"
				}
				snapshot.packCounts[key] = len(doc.Items)
			}
		}
	}
	return snapshot
}

func (a *App) refreshUISnapshotAsync() {
	a.worker(func(context.Context) {
		snapshot := a.readUISnapshot()
		a.post(func() { a.ui = snapshot; a.invalidateProject() })
	})
}
