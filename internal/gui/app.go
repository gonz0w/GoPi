package gui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"forge/internal/connect"
	"forge/internal/event"
	"forge/internal/help"
	uilayout "forge/internal/layout"
	"forge/internal/pack"
	"forge/internal/runtime"
	"forge/internal/session"
	"forge/internal/setup"
	"forge/internal/theme"
	"forge/internal/uiyaml"
	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type pickItem struct {
	attachment      *runtime.Attachment
	copyValue       string
	ID, Title, Desc string
	Status          string
	PreviousStatus  string
	HighlightUntil  time.Time
}

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayInference
	overlayPick
	overlayInput
	overlayHelp
	overlayDetail
	overlayInspector
	overlaySessions
)

type pickKind int

const (
	pickProvider pickKind = iota
	pickDiscovered
	pickAttachment
	pickDraft
	pickDraftAction
	pickAuth
	pickModel
	pickTheme
	pickLayout
	pickView
	pickHelp
	pickInit
	pickSetup
	pickSetupConfirm
	pickNeedItem
	pickSession
	pickSessionAction
	pickAttention
	pickSide
	pickAgent
	pickCommand
	pickSettings
	pickStart
	pickCopy
	pickSwitchProject
)

type focusOwner int

const (
	focusNone focusOwner = iota
	focusComposer
	focusOverlay
	focusInput
	focusSessionSearch
)

type inputKind int

const (
	inputSecret inputKind = iota
	inputBaseURL
	inputCommand
	inputViewField
	inputSessionRename
	inputSessionDelete
	inputWorkspace
	inputQuote
	inputDiagnostic
	inputSide
	inputProjectPath
)

type flow struct {
	spec       connect.Spec
	auth       connect.AuthSpec
	baseURL    string
	secret     string
	discovered map[string][]connect.ModelInfo
}

type packView struct {
	spec       pack.View
	path       string
	form       []pack.Field
	formI      int
	values     map[string]string
	picking    bool
	pickField  string
	pickHostID string
	returnSpec pack.View
	returnPath string
}

type noticeTone string

const (
	noticeInfo    noticeTone = "info"
	noticeSuccess noticeTone = "success"
	noticeWarning noticeTone = "warning"
	noticeError   noticeTone = "error"
)

type statusNotice struct {
	Text      string
	Tone      noticeTone
	StartedAt time.Time
	ExpiresAt time.Time
}

type App struct {
	side                         *sideDialog
	attention                    attentionView
	inference                    inferenceView
	turn                         *turnTicket
	queued                       *followup
	queueBtn                     widget.Clickable
	drafts                       map[draftOwner][]composerDraft
	draftIndex                   int
	draftBtn                     widget.Clickable
	attach                       attachmentPicker
	refs                         []runtime.Attachment
	attachBtn                    widget.Clickable
	feedback                     *feedbackDraft
	feedbackNext, feedbackRemove widget.Clickable
	preview                      *artifactPreview
	previewLoading               bool

	rt     *runtime.Runtime
	sess   *session.Session
	agent  string
	theme  theme.Theme
	themes *theme.Catalog
	lay    uilayout.Layout
	lays   *uilayout.Catalog
	pal    palette
	th     *material.Theme
	bar    uiyaml.StatusBar
	help   *help.Catalog
	setup  *setup.Catalog

	cards           map[string]*artifactCard
	checks          []*artifactCard
	checking        bool
	markdown        markdownCache
	blocks          []block
	activities      []activityItem
	busy            bool
	cancelling      bool
	cancel          context.CancelFunc
	err             string
	status          string
	activeStartedAt time.Time
	notice          statusNotice
	history         []string
	histIdx         int
	histDraft       string
	spin            int
	spinAt          time.Time
	overlayAt       time.Time
	ui              uiSnapshot

	unsub        func()
	jobs         chan func()
	win          atomic.Pointer[app.Window]
	quitting     atomic.Bool
	clipText     string
	newOutput    bool
	legacyToolID string
	ctx          context.Context
	cancelAll    context.CancelFunc
	workers      sync.WaitGroup

	overlay        overlayKind
	pickKind       pickKind
	pickTitle      string
	pickItems      []pickItem
	pickIdx        int
	pickFilter     string
	slashIdx       int
	slashDismissed bool
	slashText      string
	focusOwner     focusOwner
	focusDirty     bool
	selection      workspaceForm
	inputKind      inputKind
	inputPrompt    string
	inputSecret    bool
	helpTopic      help.Topic
	flow           flow
	pview          packView
	pendingMut     func(*pack.ListDoc) string
	setupItems     []setup.Item
	setupPend      setup.Item
	needCmd        pack.Command
	sessions       []*session.Session
	sessionAction  string
	sessionConfirm string
	sessionSearch  bool
	splits         map[string]int

	promptMode           runtime.PromptMode
	modeBtn, profileBtn  widget.Clickable
	editor               widget.Editor
	secretEd             widget.Editor
	chatList             widget.List
	pickList             widget.List
	helpList             widget.List
	sessList             widget.List
	sessionEd            widget.Editor
	settingsBtn          widget.Clickable
	startButtons         [len(taskStarts)]widget.Clickable
	projectBtn           widget.Clickable
	sessionsBtn          widget.Clickable
	panels               panelPrefs
	mode                 paneMode
	nextWorkspace        string
	branch               string
	modelBtn             widget.Clickable
	newBtn               widget.Clickable
	searchBtn            widget.Clickable
	sendBtn              widget.Clickable
	sessClicks           []widget.Clickable
	sessActions          []widget.Clickable
	pickClicks           []widget.Clickable
	slashClicks          []widget.Clickable
	scrimClick           widget.Clickable
	launchClk            []widget.Clickable
	splitDrag            map[string]*splitter
	blockCopy            map[string]*widget.Clickable
	blockToggle          map[string]*widget.Clickable
	codeCopy             map[string][]*widget.Clickable
	textSelect           map[string]*widget.Selectable
	selectionCopy        map[string]string
	latestBtn            widget.Clickable
	inspectBtn           widget.Clickable
	inspectorTabs        [3]widget.Clickable
	inspectorList        widget.List
	inspectorTab         inspectorTab
	inspectorPick        string
	inspectorRun         string
	activityReturnFirst  int
	activityReturnOffset int
	activityClick        map[string]*widget.Clickable
	failureNotified      map[string]bool
	runToggle            map[string]*widget.Clickable
	collapsedRuns        map[string]bool
	turnActivity         map[string]*widget.Clickable
	detailsCopy          widget.Clickable
	detailsDataCopy      widget.Clickable
	detailsBack          widget.Clickable
	evidence             *evidencePanel
	plan                 *planReview
	planOpen             widget.Clickable
	projectReload        widget.Clickable
	project              projectSnapshot
	workCache            []inspectorRow
	projectEpoch         uint64
	projectLoaded        bool
	projectLoading       bool
	projectErr           string
}

func New(rt *runtime.Runtime, sess *session.Session, agentName string) *App {
	return newApp(context.Background(), rt, sess, agentName)
}

func newApp(parent context.Context, rt *runtime.Runtime, sess *session.Session, agentName string) *App {
	ctx, cancelAll := context.WithCancel(parent)
	cat, err := theme.Load(theme.DefaultDirs(rt.Cfg.Runtime.Workspace)...)
	if err != nil || cat == nil {
		cat, _ = theme.Load()
	}
	var th theme.Theme
	if cat != nil {
		th, _ = cat.Get(rt.Cfg.UI.Theme)
	}
	lc, err := uilayout.Load(uilayout.DefaultDirs(rt.Cfg.Runtime.Workspace)...)
	if err != nil || lc == nil {
		lc, _ = uilayout.Load()
	}
	var lay uilayout.Layout
	if lc != nil {
		lay, _ = lc.Get(rt.Cfg.UI.Layout)
	}
	helpDirs := help.DefaultDirs(rt.Cfg.Runtime.Workspace)
	packDirs := []string{}
	if rt.Packs != nil {
		helpDirs = append(helpDirs, rt.Packs.HelpDirs()...)
		packDirs = rt.Packs.PackDirs()
	}
	hc, _ := help.Load(helpDirs...)
	bar := uiyaml.LoadStatusBar(uiyaml.StatusBarPaths(rt.Cfg.Runtime.Workspace, packDirs)...)
	sc := setup.Default(rt.Cfg.Runtime.Workspace)
	a := &App{
		rt: rt, sess: sess, agent: agentName,
		themes: cat, theme: th, lays: lc, lay: lay,
		help: hc, bar: bar, histIdx: -1, setup: sc,
		status: "ready", pal: newPalette(th), ctx: ctx, cancelAll: cancelAll,
		jobs:            make(chan func(), 64),
		splits:          map[string]int{},
		splitDrag:       map[string]*splitter{},
		blockCopy:       map[string]*widget.Clickable{},
		blockToggle:     map[string]*widget.Clickable{},
		codeCopy:        map[string][]*widget.Clickable{},
		textSelect:      map[string]*widget.Selectable{},
		selectionCopy:   map[string]string{},
		activityClick:   map[string]*widget.Clickable{},
		failureNotified: map[string]bool{},
		runToggle:       map[string]*widget.Clickable{},
		collapsedRuns:   map[string]bool{},
		turnActivity:    map[string]*widget.Clickable{},
		focusOwner:      focusComposer,
		focusDirty:      true,
	}
	a.editor.SingleLine = false
	a.editor.Submit = true
	a.secretEd.SingleLine = true
	a.secretEd.Submit = true
	a.secretEd.Mask = '•'
	a.sessionEd.SingleLine = true
	a.chatList.Axis = layout.Vertical
	a.chatList.ScrollToEnd = true
	a.pickList.Axis = layout.Vertical
	a.helpList.Axis = layout.Vertical
	a.sessList.Axis = layout.Vertical
	a.inspectorList.Axis = layout.Vertical
	a.panels = loadPanels()
	a.branch = readBranch(rt.Cfg.Runtime.Workspace)
	a.ui = a.readUISnapshot()
	a.hydrate()
	a.subscribe()
	a.reloadSessions()
	a.watchActivity()
	diagnostics := len(bar.Diagnostics)
	commandDiagnostics := packCommandDiagnostics(rt.Packs)
	diagnostics += len(commandDiagnostics)
	if cat != nil {
		diagnostics += len(cat.Diagnostics())
	}
	if lc != nil {
		diagnostics += len(lc.Diagnostics())
	}
	if diagnostics > 0 {
		a.announceWarning(fmt.Sprintf("UI loaded with %d diagnostics", diagnostics))
		for _, diagnostic := range commandDiagnostics {
			a.add("warning", diagnostic)
		}
	}
	return a
}

func (a *App) SessionID() string {
	if a.sess == nil {
		return ""
	}
	return a.sess.ID
}

func (a *App) post(fn func()) {
	if a.quitting.Load() {
		return
	}
	select {
	case a.jobs <- fn:
	case <-a.ctx.Done():
		return
	}
	if w := a.win.Load(); w != nil {
		w.Invalidate()
	}
}

func (a *App) worker(fn func(context.Context)) {
	if a.quitting.Load() {
		return
	}
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		fn(a.ctx)
	}()
}

func (a *App) drain() {
	for {
		select {
		case fn := <-a.jobs:
			fn()
		default:
			return
		}
	}
}

func (a *App) subscribe() {
	if a.unsub != nil {
		a.unsub()
	}
	if a.sess == nil {
		return
	}
	ch, unsub := a.rt.Events.SubscribeReliable(event.EventFilter{SessionID: a.sess.ID}, 1024)
	a.unsub = unsub
	go func(ch <-chan event.Event) {
		for ev := range ch {
			ev := ev
			a.post(func() { a.apply(ev) })
		}
	}(ch)
}

func (a *App) apply(ev event.Event) {
	if sessionID := a.SessionID(); sessionID != "" && ev.SessionID != sessionID && ev.ConversationSessionID != sessionID {
		return
	}
	a.observeInference(ev)
	if ev.Type != event.ModelTextDelta && ev.Type != event.ModelReasonDelta {
		a.workCache = nil
	}
	if ev.Type == event.WorkflowCompleted || ev.Type == event.GraphCompleted {
		a.invalidateProject()
	}
	if ev.Type == event.ChangeRecorded {
		a.addChange(ev)
		return
	}
	if ev.Type == event.ArtifactRecorded {
		if card := a.addArtifact(ev); card != nil {
			a.checkCard(card)
		}
		return
	}
	if ev.SessionID != a.SessionID() {
		switch ev.Type {
		case event.ModelTextDelta, event.ModelReasonDelta, event.ModelCompleted:
			return
		}
	}
	if !a.activeStartedAt.IsZero() && !ev.Timestamp.IsZero() && ev.Timestamp.Before(a.activeStartedAt) {
		switch ev.Type {
		case event.ModelTextDelta, event.ModelReasonDelta, event.ModelCompleted:
			return
		}
	}
	timelineEvent := ev.Type == event.AgentTurnCompleted || ev.Type == event.WorkflowStarted || ev.Type == event.WorkflowCompleted ||
		ev.Type == event.ModelToolCall || ev.Type == event.ToolStarted || ev.Type == event.ToolOutput ||
		ev.Type == event.ToolCompleted || ev.Type == event.ToolFailed || ev.Type == event.PolicyAllowed || ev.Type == event.PolicyDenied
	if isTranscriptEventType(ev.Type) && (!a.busy || a.cancelling) && !timelineEvent {
		return
	}
	if a.applyTranscriptEvent(ev) {
		return
	}
	if isInspectableEventType(ev.Type) {
		a.recordActivityEvent(ev)
	}
	switch ev.Type {
	case event.GraphStarted:
		a.status = "Starting " + displayIdentifier(strField(ev.Data, "graph"))
	case event.GraphNodeStarted:
		a.status = workflowStepLabel(eventData(ev.Data))
	case event.GraphNodeDone:
		a.completeWorkflowNode(ev)
	case event.GraphCompleted:
		if a.busy {
			a.status = "Preparing next step"
		} else {
			a.status = "ready"
		}
	case event.ErrorEvent:
		a.add("error", strField(ev.Data, "error"))
	}
}

func (a *App) add(kind, text string) {
	if !hasVisibleContent(text) {
		return
	}
	if kind == "graph" || kind == "system" {
		a.appendActivity(activityItem{
			ID: fmt.Sprintf("local:%s:%d", kind, len(a.activities)), Kind: kind,
			Title: strings.TrimSpace(text), Text: strings.TrimSpace(text), Status: "complete",
			StartedAt: time.Now(), CompletedAt: time.Now(), Completed: true,
		})
		return
	}
	a.addLegacy(kind, text)
}

func (a *App) announce(text string, tone noticeTone) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	ttl := 2500 * time.Millisecond
	if tone == noticeWarning || tone == noticeError {
		ttl = 4500 * time.Millisecond
	}
	now := time.Now()
	a.notice = statusNotice{Text: text, Tone: tone, StartedAt: now, ExpiresAt: now.Add(ttl)}
}

func (a *App) announceInfo(text string)    { a.announce(text, noticeInfo) }
func (a *App) announceSuccess(text string) { a.announce(text, noticeSuccess) }
func (a *App) announceWarning(text string) { a.announce(text, noticeWarning) }
func (a *App) announceError(text string)   { a.announce(text, noticeError) }

func (a *App) expireNotice(now time.Time) {
	if !a.notice.ExpiresAt.IsZero() && !now.Before(a.notice.ExpiresAt) {
		a.notice = statusNotice{}
	}
}

func (a *App) appendDelta(text string) {
	a.appendStream("assistant", "", "", text, time.Now())
}

func (a *App) appendThink(text string) {
	a.appendStream("thinking", "", "", text, time.Now())
}

func (a *App) lastIsError(s string) bool {
	if len(a.blocks) == 0 || s == "" {
		return false
	}
	last := a.blocks[len(a.blocks)-1]
	return last.Kind == "error" && (last.Text == s || strings.Contains(last.Text, s) || strings.Contains(s, last.Text))
}

func (a *App) lastCopyable() string {
	for i := len(a.blocks) - 1; i >= 0; i-- {
		if a.blocks[i].Text != "" {
			return a.blocks[i].Text
		}
	}
	return ""
}

func (a *App) hasChat() bool {
	for _, section := range a.blocks {
		if isConversationBlock(section) && hasVisibleContent(section.Text) {
			return true
		}
	}
	return false
}

func (a *App) setTheme(th theme.Theme) {
	a.useTheme(th)
	saveUIPref(th.ID, a.lay.ID)
}

func (a *App) useTheme(th theme.Theme) {
	a.theme = th
	a.pal = newPalette(th)
	a.rt.Cfg.UI.Theme = th.ID
	if a.th != nil {
		a.th.Palette.Fg = a.pal.Fg
		a.th.Palette.Bg = a.pal.Bg
		a.th.Palette.ContrastBg = a.pal.Accent
		a.th.Palette.ContrastFg = a.pal.OnAccent
	}
}

func (a *App) setLayout(l uilayout.Layout) {
	a.useLayout(l)
	saveUIPref(a.theme.ID, l.ID)
}

func (a *App) useLayout(l uilayout.Layout) {
	a.lay = l
	a.rt.Cfg.UI.Layout = l.ID
	if !l.Conversation.ShowGraphEvents {
		out := a.blocks[:0]
		for _, section := range a.blocks {
			if section.Kind != "graph" {
				out = append(out, section)
			}
		}
		a.blocks = out
	}
	for i := range a.blocks {
		applyCollapseDefault(&a.blocks[i], l.Conversation)
	}
}

func (a *App) recordInput(text string) {
	text = strings.TrimSpace(text)
	if text == "" || isExitCommand(text) {
		return
	}
	limit := a.rt.Cfg.Sessions.HistoryEntries
	a.history = session.PushHistoryLimit(a.history, text, limit)
	if a.sess != nil {
		a.sess.History = session.PushHistoryLimit(a.sess.History, text, limit)
	}
	a.histIdx = -1
	a.histDraft = ""
}

func (a *App) launchItems() []pack.LaunchItem {
	if a.rt.Packs == nil {
		return nil
	}
	return a.rt.Packs.LaunchItems()
}

func (a *App) closeOverlay() {
	if a.side != nil {
		a.side.cancel()
		a.side = nil
		a.helpTopic = help.Topic{}
		a.secretEd = widget.Editor{SingleLine: true, Submit: true}
	}
	a.attach.stop()
	if a.overlay == overlayInspector {
		a.evidence = nil
		a.plan = nil
		a.releasePreview()
	}
	if a.pickKind == pickCopy || a.pickKind == pickAttachment || a.pickKind == pickDraft || a.pickKind == pickDraftAction || a.pickKind == pickAttention {
		a.pickItems = nil
		a.pickTitle = ""
	}
	if a.overlay == overlaySessions {
		a.sessionSearch = false
		a.sessionEd.SetText("")
	}
	if a.overlay == overlayInput && (a.inputKind == inputWorkspace || a.inputKind == inputQuote || a.inputKind == inputDiagnostic) {
		a.secretEd = widget.Editor{SingleLine: true, Submit: true}
	}
	if a.helpTopic.ID == "excerpt" {
		a.helpTopic = help.Topic{}
	}
	a.selection = workspaceForm{}
	a.overlay = overlayNone
	a.pickFilter = ""
	a.secretEd.SetText("")
	a.requestFocus(focusComposer)
}

func (a *App) returnToPick() {
	a.overlay = overlayPick
	a.overlayAt = time.Now()
	a.requestFocus(focusOverlay)
}

func (a *App) ensureClicks(dst *[]widget.Clickable, n int) {
	for len(*dst) < n {
		*dst = append(*dst, widget.Clickable{})
	}
}

func (a *App) filteredPicks() []pickItem {
	if a.pickKind == pickSwitchProject || a.pickKind == pickAttachment {
		return a.pickItems
	}
	if a.pickKind == pickCommand {
		matches := rankCommands(a.commandCatalog(), a.pickFilter)
		out := make([]pickItem, 0, len(matches))
		for _, spec := range matches {
			desc := spec.Description
			if spec.Shortcut != "" {
				desc += "  " + spec.Shortcut
			}
			out = append(out, pickItem{ID: spec.Slash, Title: spec.Slash + "  " + spec.Title, Desc: desc})
		}
		return out
	}
	q := strings.ToLower(strings.TrimSpace(a.pickFilter))
	if q == "" {
		return a.pickItems
	}
	var out []pickItem
	for _, it := range a.pickItems {
		if strings.Contains(strings.ToLower(it.Title), q) || strings.Contains(strings.ToLower(it.ID), q) || strings.Contains(strings.ToLower(it.Desc), q) {
			out = append(out, it)
		}
	}
	return out
}

func (a *App) openPick(kind pickKind, title string, items []pickItem) {
	a.overlay = overlayPick
	a.overlayAt = time.Now()
	a.pickKind = kind
	a.pickTitle = title
	a.pickItems = items
	a.pickIdx = 0
	a.pickFilter = ""
	a.pickList.ScrollToEnd = false
	a.pickList.Position.First = 0
	a.pickList.Position.Offset = 0
	a.requestFocus(focusOverlay)
}

func (a *App) openInput(kind inputKind, prompt string, secret bool) {
	a.overlay = overlayInput
	a.overlayAt = time.Now()
	a.inputKind = kind
	a.inputPrompt = prompt
	a.inputSecret = secret
	a.secretEd.SetText("")
	if secret {
		a.secretEd.Mask = '•'
	} else {
		a.secretEd.Mask = 0
	}
	a.requestFocus(focusInput)
}

func (a *App) requestFocus(owner focusOwner) {
	a.focusOwner = owner
	a.focusDirty = true
}
