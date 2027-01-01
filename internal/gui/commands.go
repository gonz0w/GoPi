package gui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"forge/internal/event"
	"forge/internal/help"
	"forge/internal/need"
	"forge/internal/project"
	"forge/internal/session"
)

func (a *App) submitEditor() {
	text := strings.TrimSpace(a.editor.Text())
	if a.feedback != nil {
		a.sendFeedback(text)
		return
	}
	if len(a.refs) > 0 {
		a.sendAttachments(text)
		return
	}
	if text == "" {
		return
	}
	if prompt, literal := literalSlashPrompt(text); literal {
		if a.busyReject("prompt") {
			return
		}
		a.editor.SetText("")
		a.recordInput(text)
		a.submit(prompt)
		return
	}
	if strings.HasPrefix(text, "/") {
		if fields := strings.Fields(text); len(fields) > 1 && (strings.EqualFold(fields[0], "/codevium") || strings.EqualFold(fields[0], "/codevium-submit") || strings.EqualFold(fields[0], "/codevium-verify")) {
			a.announceWarning("Use the command alone and enter paths in the form")
			return
		}
		if !a.commandAllowed(text) {
			return
		}
		a.editor.SetText("")
		a.recordInput(text)
		if a.commandBelongsInConversation(text) {
			a.add("user", text)
			a.rt.Events.Publish(event.New(event.WorkflowStarted, "workflow/command", "", a.SessionID(), map[string]any{"command": text}))
		}
		a.command(text)
		return
	}
	if a.busy && a.turn != nil {
		a.queuePrompt()
		return
	}
	if a.busyReject("prompt") {
		return
	}
	a.editor.SetText("")
	a.recordInput(text)
	a.submit(text)
}

func (a *App) submit(text string) bool {
	if a.busyReject("prompt") {
		return false
	}
	ctx, cancel := context.WithCancel(a.ctx)
	return a.submitContext(ctx, cancel, text)
}

func (a *App) submitContext(ctx context.Context, cancel context.CancelFunc, text string) bool {
	a.add("user", text)
	a.busy = true
	a.activeStartedAt = time.Now()
	a.status = "thinking"
	a.err = ""
	a.cancel = cancel
	ag := a.agent
	sess := a.sess
	rt := a.rt
	mode := a.promptMode
	ticket := a.beginTurn()
	a.worker(func(context.Context) {
		err := rt.PromptWithMode(ctx, sess, ag, text, mode)
		stopped := ctx.Err() != nil
		cancel()
		a.post(func() {
			stopped = stopped || a.cancelling
			a.busy = false
			a.cancelling = false
			a.cancel = nil
			if err != nil {
				a.discardIncompleteModelBlocks()
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				a.err = err.Error()
				a.status = "error"
				a.add("error", err.Error())
			} else if errors.Is(err, context.Canceled) {
				a.err = ""
				a.status = "ready"
			} else {
				a.status = "ready"
				a.reconcileTranscriptFromSession()
			}
			a.finishTurn(ticket, err != nil, stopped)
			if !a.busy {
				a.reloadSessionsAsync()
			}
		})
	})
	return true
}

func (a *App) commandAllowed(text string) bool {
	parsed, err := parseCommand(text)
	if err != nil {
		return true
	}
	spec, ok := a.findCommand(parsed.Name)
	if ok && !a.modeAllows(spec) {
		return false
	}
	if !ok || !a.commandBlocked(spec, parsed.Args) {
		return true
	}
	a.busyReject(spec.Slash)
	return false
}

func (a *App) command(text string) bool {
	parsed, err := parseCommand(text)
	if err != nil {
		a.announceError(err.Error())
		return false
	}
	spec, ok := a.findCommand(parsed.Name)
	if !ok {
		a.announceWarning("Unknown command " + parsed.Name)
		return false
	}
	if !a.modeAllows(spec) {
		return false
	}
	if a.commandBlocked(spec, parsed.Args) {
		a.busyReject(spec.Slash)
		return false
	}
	arg := strings.Join(parsed.Args, " ")
	switch spec.Slash {
	case "/help":
		a.startHelp(arg)
	case "/copy":
		if t := a.lastCopyable(); t != "" {
			a.copyText(t)
		} else {
			a.announceWarning("Nothing to copy")
		}
	case "/tools":
		a.startTools()
	case "/setup":
		a.startSetup()
	case "/cancel":
		if a.cancelRun() {
			return true
		}
		a.announceInfo("Nothing to cancel")
	case "/init":
		a.runInit()
	case "/settings":
		a.startSettings()
	case "/theme":
		if arg == "" {
			a.startThemePick()
			return true
		}
		a.applyTheme(arg)
	case "/layout":
		if arg == "" {
			a.startLayoutPick()
			return true
		}
		a.applyLayout(arg)
	case "/reload-ui":
		a.reloadUI()
	case "/codevium-verify":
		a.selection = workspaceForm{verify: true}
		a.openInput(inputWorkspace, verifyPrompts[0], false)
	case "/codevium", "/codevium-submit":
		a.selection = workspaceForm{submit: parsed.Name == "/codevium-submit"}
		a.openInput(inputWorkspace, workspacePrompts[0], false)
	case "/connect":
		a.startConnect()
	case "/model":
		if arg == "" {
			a.startModelPick()
			return true
		}
		if err := a.rt.SelectModel(a.ctx, arg); err != nil {
			a.announceError(err.Error())
		} else {
			a.inference.reset()
			a.sess.Model = arg
			a.announceSuccess("Model: " + arg)
		}
	case "/agent":
		if arg == "" {
			names := a.rt.Agents.Names()
			items := make([]pickItem, 0, len(names))
			for _, name := range names {
				items = append(items, pickItem{ID: name, Title: name, Desc: "agent"})
			}
			a.openPick(pickAgent, "Select agent", items)
		} else {
			if _, err := a.rt.Agents.Get(arg); err != nil {
				a.announceError(err.Error())
			} else {
				a.inference.reset()
				a.agent = arg
				a.sess.Agent = arg
				a.announceSuccess("Agent: " + arg)
			}
		}
	case "/session":
		if arg != "" {
			a.loadSessionID(arg)
			return true
		}
		a.startSessionPick()
	case "/new":
		a.newSessionAsync()
	case "/rename":
		if a.sess == nil {
			a.announceError("No current session")
		} else if arg == "" {
			a.announceWarning("Usage: /rename <title>")
		} else {
			a.renameSession(a.sess.ID, arg)
		}
	case "/pin":
		if a.sess == nil {
			a.announceError("No current session")
		} else {
			a.setSessionPinned(a.sess.ID, true)
		}
	case "/unpin":
		if a.sess == nil {
			a.announceError("No current session")
		} else {
			a.setSessionPinned(a.sess.ID, false)
		}
	case "/delete":
		if a.sess == nil {
			a.announceError("No current session")
		} else {
			a.openSessionDelete(a.sess.ID)
		}
	case "/exit":
		a.quit()
	default:
		if spec.Pack != nil {
			a.dispatchPackCommand(*spec.Pack, strings.Join(parsed.Args, " "))
			return true
		}
		a.announceWarning("Unknown command " + parsed.Name)
		return false
	}
	return true
}

func (a *App) startThemePick() {
	if a.busyReject("theme") {
		return
	}
	if a.themes == nil {
		a.announceError("No themes loaded")
		return
	}
	items := make([]pickItem, 0)
	for _, t := range a.themes.List() {
		desc := t.ID
		if t.ID == a.theme.ID {
			desc = "active"
		}
		items = append(items, pickItem{ID: t.ID, Title: t.Name, Desc: desc})
	}
	a.openPick(pickTheme, "Select theme", items)
}

func (a *App) startLayoutPick() {
	if a.busyReject("layout") {
		return
	}
	if a.lays == nil {
		a.announceError("No layouts loaded")
		return
	}
	items := make([]pickItem, 0)
	for _, l := range a.lays.List() {
		desc := l.Description
		if l.ID == a.lay.ID {
			desc = "active"
		}
		items = append(items, pickItem{ID: l.ID, Title: l.Name, Desc: desc})
	}
	a.openPick(pickLayout, "Select layout", items)
}

func (a *App) applyTheme(id string) {
	if a.busyReject("theme") {
		return
	}
	if a.themes == nil {
		a.announceError("No themes loaded")
		return
	}
	th, ok := exactTheme(a.themes, id)
	if !ok {
		a.announceError("Theme not found: " + id)
		a.closeOverlay()
		return
	}
	a.setTheme(th)
	a.announceSuccess("Theme: " + th.Name)
	a.closeOverlay()
}

func (a *App) applyLayout(id string) {
	if a.busyReject("layout") {
		return
	}
	if a.lays == nil {
		a.announceError("No layouts loaded")
		return
	}
	l, ok := exactLayout(a.lays, id)
	if !ok {
		a.announceError("Layout not found: " + id)
		a.closeOverlay()
		return
	}
	a.setLayout(l)
	a.announceSuccess("Layout: " + l.Name)
	a.closeOverlay()
}

func (a *App) startHelp(topic string) {
	if a.help == nil {
		a.showHelpTopic(help.Topic{ID: "commands", Title: "Commands", Body: a.helpText()})
		return
	}
	topic = strings.TrimSpace(strings.ToLower(topic))
	if topic == "commands" {
		a.showHelpTopic(a.commandHelpTopic())
		return
	}
	if topic == "tools" {
		a.startTools()
		return
	}
	if topic != "" {
		if t, ok := a.help.Get(topic); ok {
			a.showHelpTopic(t)
			return
		}
		a.announceWarning("Unknown help topic " + topic)
		return
	}
	items := make([]pickItem, 0)
	for _, t := range a.help.List() {
		items = append(items, pickItem{ID: t.ID, Title: t.Title, Desc: t.Summary})
	}
	a.openPick(pickHelp, "Help", items)
}

func (a *App) showHelpTopic(t help.Topic) {
	a.helpTopic = t
	a.overlay = overlayHelp
	a.overlayAt = time.Now()
	a.helpList.ScrollToEnd = false
	a.requestFocus(focusOverlay)
}

func (a *App) showPackDetail(t help.Topic) {
	a.helpTopic = t
	a.overlay = overlayDetail
	a.overlayAt = time.Now()
	a.helpList.ScrollToEnd = false
	a.requestFocus(focusOverlay)
}

func (a *App) startTools() {
	var b strings.Builder
	if a.setup != nil {
		for _, it := range a.setup.Inventory(a.rt.Cfg.Runtime.Workspace, a.rt.Intel) {
			b.WriteString(it.String() + "\n")
		}
	}
	b.WriteString("Core bins\n")
	for _, bin := range []string{"ctags", "git"} {
		if msg := need.Missing(bin); msg != "" {
			b.WriteString("  miss  " + msg + "\n")
		} else {
			b.WriteString("  ok    " + bin + "\n")
		}
	}
	if a.rt.Intel != nil {
		st := a.rt.Intel.Status()
		b.WriteString("\nCode intel\n")
		b.WriteString("  langs  " + strings.Join(st.Langs, ", ") + "\n")
		if st.Ctags {
			b.WriteString("  ctags  ok\n")
		} else {
			b.WriteString("  ctags  " + need.Install("ctags") + "\n")
		}
		b.WriteString("  Language server presence does not start a session.\n")
	}
	if a.rt.Packs != nil {
		reqs := a.rt.Packs.Requires()
		if len(reqs) > 0 {
			b.WriteString("\nPacks asked for\n")
			for _, r := range reqs {
				why := r.Why
				if why == "" {
					why = r.Bin
				}
				hint := r.Hint
				if hint == "" {
					hint = need.Install(r.Bin)
				}
				if _, err := exec.LookPath(r.Bin); err == nil {
					b.WriteString("  ok    " + r.Bin + " — " + why + "\n")
				} else {
					b.WriteString("  miss  " + r.Bin + " — " + why + "\n         " + hint + "\n")
				}
			}
		}
	}
	b.WriteString("\nOverride commands in .forge/codeintel.yaml")
	a.showHelpTopic(help.Topic{ID: "tools", Title: "Tools", Body: b.String()})
}

func (a *App) helpText() string {
	var commands []string
	for _, spec := range a.commandCatalog() {
		commands = append(commands, spec.Slash)
	}
	return "commands: " + strings.Join(commands, " ")
}

func isExitCommand(text string) bool {
	parsed, err := parseCommand(text)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Name, "/exit") || strings.EqualFold(parsed.Name, "/quit")
}

func (a *App) commandHelpTopic() help.Topic {
	var b strings.Builder
	for _, spec := range a.commandCatalog() {
		fmtSlash := spec.Slash
		if spec.Arguments != argNone {
			fmtSlash += " [argument]"
		}
		b.WriteString(fmt.Sprintf("%-22s %s", fmtSlash, spec.Description))
		if len(spec.Aliases) > 0 {
			b.WriteString(" (aliases: " + strings.Join(spec.Aliases, ", ") + ")")
		}
		if spec.Shortcut != "" {
			b.WriteString("  " + spec.Shortcut)
		}
		b.WriteByte('\n')
	}
	b.WriteString("\nCmd-K searches commands. Enter sends; Shift+Enter inserts a newline.")
	return help.Topic{ID: "commands", Title: "Commands", Body: b.String()}
}

func (a *App) runInit() {
	if a.busyReject("init") {
		return
	}
	ws := a.rt.Cfg.Runtime.Workspace
	if err := project.Init(ws); err != nil {
		a.announceError(err.Error())
	} else {
		a.refreshUISnapshotAsync()
		a.announceSuccess("Initialized " + ws + "/.forge")
	}
}

func (a *App) hydrate() {
	a.inference.reset()
	a.releasePreview()
	a.clearFeedback()
	a.refs = nil
	a.attach.stop()
	a.cards = nil
	a.evidence = nil
	a.checks = nil
	a.markdown = markdownCache{}
	a.textSelect = nil
	a.selectionCopy = nil
	if a.pickKind == pickCopy {
		a.pickItems = nil
	}
	a.blocks = nil
	a.activities = nil
	a.failureNotified = map[string]bool{}
	a.inspectorPick = ""
	a.inspectorRun = ""
	a.inspectorTab = inspectorWork
	a.invalidateProject()
	a.collapsedRuns = map[string]bool{}
	a.inspectorList.Position.First = 0
	a.inspectorList.Position.Offset = 0
	a.activityReturnFirst = 0
	a.activityReturnOffset = 0
	a.histIdx = -1
	a.histDraft = ""
	a.history = nil
	a.activeStartedAt = time.Time{}
	if a.sess == nil {
		return
	}
	a.history = a.sess.InputHistory()
	if len(a.sess.History) == 0 && len(a.history) > 0 {
		a.sess.History = append([]string{}, a.history...)
	}
	a.blocks = hydrateTranscript(a.sess.Messages, a.lay.Conversation)
	messageActivities := hydrateActivities(a.sess.Messages)
	a.activities = messageActivities
	if events, err := a.rt.Store.ListConversationEvents(a.ctx, a.sess.ID); err == nil && len(events) > 0 {
		a.activities = mergeHydratedActivities(messageActivities, a.hydrateActivityEvents(events))
		a.hydrateWorkflowBlocks(events)
	}
	a.chatList.ScrollToEnd = true
	a.chatList.Position.BeforeEnd = false
	a.newOutput = false
}

func mergeHydratedActivities(messages, events []activityItem) []activityItem {
	merged := append([]activityItem(nil), events...)
	for _, messageItem := range messages {
		matched := false
		for i := range merged {
			if messageItem.CallID == "" || merged[i].CallID != messageItem.CallID {
				continue
			}
			matched = true
			if !hasVisibleContent(merged[i].Text) {
				merged[i].Text = messageItem.Text
			}
			if messageItem.Completed {
				merged[i].Completed = true
				if merged[i].Status == "" || merged[i].Status == "queued" || merged[i].Status == "running" {
					merged[i].Status = "complete"
				}
			}
			break
		}
		if !matched {
			merged = append(merged, messageItem)
		}
	}
	return merged
}

func (a *App) hydrateWorkflowBlocks(events []event.Event) {
	var files []*artifactCard
	for _, ev := range events {
		data := eventData(ev.Data)
		switch ev.Type {
		case event.ChangeRecorded:
			a.addChange(ev)
		case event.ArtifactRecorded:
			if c := a.addArtifact(ev); c != nil && c.receipt.Kind == "file" {
				files = append(files, c)
			}
		case event.WorkflowStarted:
			a.addWorkflowCommand(stringValue(data, "command"))
		case event.AgentTurnCompleted:
			a.completeAgentTurn(ev, data)
		case event.WorkflowCompleted:
			if a.addPackOutput(ev, data) {
				continue
			}
			a.completeWorkflow(data, ev.Timestamp)
		case event.GraphNodeDone:
			a.completeWorkflowNode(ev)
		}
	}
	// Older cards remain available for manual checks.
	for i := len(files) - 1; i >= 0 && i >= len(files)-32; i-- {
		a.checkCard(files[i])
	}
}

func (a *App) hydrateActivityEvents(events []event.Event) []activityItem {
	replay := &App{
		sess: a.sess, lay: a.lay,
		failureNotified: map[string]bool{},
	}
	for _, ev := range events {
		switch ev.Type {
		case event.ModelToolCall, event.ToolStarted, event.ToolOutput, event.ToolCompleted, event.ToolFailed, event.PolicyAllowed, event.PolicyDenied:
			replay.applyTranscriptEvent(ev)
		default:
			if isInspectableEventType(ev.Type) {
				replay.recordActivityEvent(ev)
			}
		}
	}
	for i := range replay.activities {
		replay.activities[i].Historical = true
		if !replay.activities[i].Completed && replay.activities[i].Status == "running" {
			replay.activities[i].Status = "last seen running"
		}
	}
	return replay.activities
}

func (a *App) switchSession(sess *session.Session) {
	if a.busyReject("session") {
		return
	}
	if a.sess != nil && ownerOf(a.sess) != ownerOf(sess) {
		if a.feedback != nil {
			a.announceWarning("Finish or remove review feedback before switching sessions.")
			return
		}
		if a.editor.Text() == "" && len(a.refs) == 0 {
			a.setDraft(composerDraft{})
		} else if !a.changeDraft("stash", 0) {
			return
		}
	}
	refs := a.refs
	if a.queued != nil && a.queued.owner.sess != sess {
		a.queued.paused = "Session changed"
	}
	if a.side != nil {
		a.closeOverlay()
	}
	a.sess = sess
	a.readCompletion(sess.ID)
	if sess.Agent != "" {
		a.agent = sess.Agent
	}
	a.hydrate()
	a.refs = refs
	a.subscribe()
	a.closeOverlay()
	a.reloadSessionsAsync()
	a.status = "ready"
}
