package gui

import (
	"context"
	"fmt"
	"time"

	"forge/internal/connect"
)

const discoverLocalID = "__discover_local__"

func (a *App) startConnect() {
	if a.rt.Connect == nil {
		a.announceError("Connection manager unavailable")
		return
	}
	specs := a.rt.Connect.Providers()
	items := make([]pickItem, 0, len(specs)+1)
	items = append(items, pickItem{
		ID:    discoverLocalID,
		Title: "Discover local OpenAI APIs",
		Desc:  "Scan this network",
	})
	for _, s := range specs {
		desc := s.Protocol
		if s.BaseURL != "" {
			desc = s.BaseURL
		}
		items = append(items, pickItem{ID: s.ID, Title: s.Name, Desc: desc})
	}
	a.flow = flow{}
	a.openPick(pickProvider, "Connect a provider", items)
}

func (a *App) startModelPick() {
	a.flow = flow{}
	if a.rt.Connect == nil {
		names := a.rt.Models.Names()
		items := make([]pickItem, 0, len(names))
		for _, name := range names {
			items = append(items, pickItem{ID: name, Title: name, Desc: "profile"})
		}
		a.openPick(pickModel, "Select model profile", items)
		return
	}
	c, secret, ok := a.rt.Connect.Store.Active()
	if !ok {
		names := a.rt.Models.Names()
		if len(names) == 0 {
			a.announceWarning("No connection; /connect first")
			return
		}
		items := make([]pickItem, 0, len(names))
		for _, n := range names {
			items = append(items, pickItem{ID: n, Title: n, Desc: "profile"})
		}
		a.openPick(pickModel, "Select model profile", items)
		return
	}
	a.flow = flow{baseURL: c.BaseURL, secret: secret}
	a.openPick(pickModel, "Loading models…", nil)
	a.listModels(c, secret)
}

func (a *App) listModels(c connect.Connection, secret string) {
	mgr := a.rt.Connect
	a.worker(func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 15*time.Second)
		defer cancel()
		ms, err := mgr.ListModels(ctx, c, secret)
		a.post(func() {
			a.applyModels(ms, err)
		})
	})
}

func (a *App) applyModels(models []connect.ModelInfo, err error) {
	if err != nil && len(models) == 0 {
		a.closeOverlay()
		a.announceError(err.Error())
		return
	}
	items := make([]pickItem, 0, len(models))
	for _, md := range models {
		items = append(items, pickItem{ID: md.ID, Title: md.ID, Desc: md.Name})
	}
	a.openPick(pickModel, "Select model", items)
}

func (a *App) discoverLocal() {
	mgr := a.rt.Connect
	a.openPick(pickDiscovered, "Discovering local servers…", nil)
	a.worker(func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 8*time.Second)
		defer cancel()
		found := mgr.DiscoverLocal(ctx)
		a.post(func() {
			if len(found) == 0 {
				a.closeOverlay()
				a.announceInfo("No local OpenAI APIs found")
				return
			}
			a.flow.discovered = make(map[string][]connect.ModelInfo, len(found))
			items := make([]pickItem, 0, len(found))
			for _, endpoint := range found {
				a.flow.discovered[endpoint.BaseURL] = endpoint.Models
				items = append(items, pickItem{
					ID:    endpoint.BaseURL,
					Title: endpoint.BaseURL,
					Desc:  fmt.Sprintf("%d models", len(endpoint.Models)),
				})
			}
			a.openPick(pickDiscovered, "Select local server", items)
		})
	})
}

func (a *App) picked(it pickItem) {
	switch a.pickKind {
	case pickProvider:
		if it.ID == discoverLocalID {
			a.discoverLocal()
			return
		}
		spec, err := a.rt.Connect.Catalog.Get(it.ID)
		if err != nil {
			a.closeOverlay()
			a.announceError(err.Error())
			return
		}
		a.flow.spec = spec
		a.flow.baseURL = spec.BaseURL
		if len(spec.Auth) > 1 {
			items := make([]pickItem, 0, len(spec.Auth))
			for _, auth := range spec.Auth {
				id := auth.ID
				if id == "" {
					id = auth.Type
				}
				items = append(items, pickItem{ID: id, Title: id, Desc: auth.Type})
			}
			a.openPick(pickAuth, "Auth method", items)
			return
		}
		if len(spec.Auth) == 1 {
			a.flow.auth = spec.Auth[0]
		}
		a.afterAuth()
	case pickDiscovered:
		spec, err := a.rt.Connect.Catalog.Get("custom")
		if err != nil {
			a.closeOverlay()
			a.announceError(err.Error())
			return
		}
		auth, err := authOf(spec, "none")
		if err != nil {
			a.closeOverlay()
			a.announceError(err.Error())
			return
		}
		models := a.flow.discovered[it.ID]
		a.flow.spec = spec
		a.flow.auth = auth
		a.flow.baseURL = it.ID
		a.applyModels(models, nil)
	case pickAuth:
		auth, err := authOf(a.flow.spec, it.ID)
		if err != nil {
			a.announceError(err.Error())
			a.closeOverlay()
			return
		}
		a.flow.auth = auth
		a.afterAuth()
	case pickModel:
		a.finishModel(it.ID)
	case pickTheme:
		a.applyTheme(it.ID)
	case pickCopy:
		a.closeOverlay()
		a.copyTranscript(it.copyValue)
	case pickStart:
		a.closeOverlay()
		a.startTaskAction(it.ID)
	case pickSettings:
		switch it.ID {
		case "theme":
			a.startThemePick()
		case "layout":
			a.startLayoutPick()
		case "reset":
			a.panels = panelPrefs{}
			a.savePanels()
			a.closeOverlay()
		}
	case pickSwitchProject:
		a.closeOverlay()
		if it.ID == "open" && !a.busy && a.editor.Text() == "" {
			a.nextWorkspace = it.Desc
			a.quit()
		}
	case pickLayout:
		a.applyLayout(it.ID)
	case pickAgent:
		if _, err := a.rt.Agents.Get(it.ID); err != nil {
			a.announceError(err.Error())
		} else {
			a.inference.reset()
			a.agent = it.ID
			a.sess.Agent = it.ID
			a.announceSuccess("Agent: " + it.ID)
			a.closeOverlay()
		}
	case pickHelp:
		if t, ok := a.help.Get(it.ID); ok {
			a.showHelpTopic(t)
		}
	case pickInit:
		a.finishInit(it.ID)
	case pickSetup:
		a.setupPicked(it.ID)
	case pickSetupConfirm:
		a.setupConfirm(it.ID)
	case pickNeedItem:
		a.dispatchPackCommand(a.needCmd, it.ID)
	case pickSession:
		a.loadSessionID(it.ID)
	case pickSessionAction:
		switch it.ID {
		case "rename":
			a.openSessionRename(a.sessionAction)
		case "pin":
			a.setSessionPinned(a.sessionAction, true)
		case "unpin":
			a.setSessionPinned(a.sessionAction, false)
		case "delete":
			a.openSessionDelete(a.sessionAction)
		}
	}
}

func (a *App) afterAuth() {
	if a.flow.spec.AskBaseURL && a.flow.baseURL == "" {
		a.openInput(inputBaseURL, "Base URL", false)
		return
	}
	if a.flow.auth.Type == "command" && a.flow.auth.Command == "" {
		a.openInput(inputCommand, "Auth command", false)
		return
	}
	if connect.NeedsSecret(a.flow.auth) {
		prompt := a.flow.auth.Prompt
		if prompt == "" {
			prompt = "API key"
		}
		a.openInput(inputSecret, prompt, true)
		return
	}
	a.loadModels()
}

func (a *App) loadModels() {
	c := connect.Connection{
		ID:       a.flow.spec.ID,
		Provider: a.flow.spec.ID,
		Auth:     authID(a.flow.auth),
		BaseURL:  a.flow.baseURL,
	}
	a.openPick(pickModel, "Loading models…", nil)
	a.listModels(c, a.flow.secret)
}

func (a *App) finishModel(modelID string) {
	if a.flow.spec.ID == "" {
		if err := a.rt.SelectModel(a.ctx, modelID); err != nil {
			a.announceError(err.Error())
		} else {
			a.inference.reset()
			a.sess.Model = modelID
			a.announceSuccess("Model: " + modelID)
		}
		a.closeOverlay()
		return
	}
	specID := a.flow.spec.ID
	auth := authID(a.flow.auth)
	base := a.flow.baseURL
	secret := a.flow.secret
	rt := a.rt
	a.closeOverlay()
	a.status = "connecting"
	a.worker(func(ctx context.Context) {
		c, err := rt.Activate(ctx, specID, auth, base, secret, modelID)
		a.post(func() {
			a.status = "ready"
			if err != nil {
				a.err = ""
				a.announceError(err.Error())
				return
			}
			a.err = ""
			a.inference.reset()
			a.sess.Model = c.Model
			a.announceSuccess("Connected · " + c.Model)
		})
	})
}

func joinNames(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}
