package gui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"forge/internal/pack"
)

type argumentProvider string

const (
	argNone    argumentProvider = ""
	argTopic   argumentProvider = "topic"
	argModel   argumentProvider = "model"
	argAgent   argumentProvider = "agent"
	argTheme   argumentProvider = "theme"
	argLayout  argumentProvider = "layout"
	argSession argumentProvider = "session"
	argText    argumentProvider = "text"
)

// CommandSpec is the single description used by dispatch, help, hints, and
// both command discovery surfaces. Execution remains in the Go handlers.
type CommandSpec struct {
	Slash       string
	Aliases     []string
	Title       string
	Description string
	Category    string
	Shortcut    string
	Arguments   argumentProvider
	Hint        bool
	BusyAllowed bool
	Pack        *pack.Command
}

var coreCommandCatalog = []CommandSpec{
	{Slash: "/help", Title: "Help", Description: "Open help or a topic", Category: "General", Arguments: argTopic, Hint: true, BusyAllowed: true},
	{Slash: "/copy", Title: "Copy last output", Description: "Copy the latest transcript block", Category: "General", Shortcut: "Cmd-C", BusyAllowed: true},
	{Slash: "/tools", Title: "Tool status", Description: "Show missing tools and install hints", Category: "General", Hint: true, BusyAllowed: true},
	{Slash: "/setup", Title: "Set up tools", Description: "Inspect offline plans and approve bundled installs", Category: "Workspace"},
	{Slash: "/init", Title: "Initialize project", Description: "Create .forge in this directory", Category: "Workspace"},
	{Slash: "/codevium-verify", Title: "Verify Codevium acceptance", Description: "Check a signed receipt, expected proposals and accepted source", Category: "Workspace"},
	{Slash: "/codevium-submit", Title: "Submit Codevium proposal", Description: "Check Go edits and publish a proposal to Codevium", Category: "Workspace", Hint: true},
	{Slash: "/codevium", Title: "Prepare Codevium workspace", Description: "Check out a verified assignment in a fresh directory", Category: "Workspace", Hint: true},
	{Slash: "/connect", Title: "Connect provider", Description: "Connect a model provider", Category: "Models", Hint: true},
	{Slash: "/model", Title: "Select model", Description: "Pick or select a model", Category: "Models", Arguments: argModel},
	{Slash: "/agent", Title: "Select agent", Description: "List or switch agents", Category: "Models", Arguments: argAgent},
	{Slash: "/settings", Title: "Settings", Description: "Choose theme, layout or reset panels", Category: "Appearance"},
	{Slash: "/theme", Title: "Select theme", Description: "Pick or apply a color theme", Category: "Appearance", Arguments: argTheme},
	{Slash: "/layout", Title: "Select layout", Description: "Pick or apply a window layout", Category: "Appearance", Arguments: argLayout},
	{Slash: "/reload-ui", Title: "Reload interface", Description: "Reload validated themes, layouts, and status bar", Category: "Appearance", BusyAllowed: true},
	{Slash: "/cancel", Title: "Cancel run", Description: "Stop the current run", Category: "Session", Shortcut: "Cmd-C", BusyAllowed: true},
	{Slash: "/session", Aliases: []string{"/sessions"}, Title: "Open session", Description: "List sessions or load one by ID", Category: "Session", Arguments: argSession, Hint: true},
	{Slash: "/new", Title: "New session", Description: "Start a new session", Category: "Session", Shortcut: "Cmd-N"},
	{Slash: "/rename", Title: "Rename session", Description: "Rename the current session", Category: "Session", Arguments: argText},
	{Slash: "/pin", Title: "Pin session", Description: "Pin the current session", Category: "Session"},
	{Slash: "/unpin", Title: "Unpin session", Description: "Unpin the current session", Category: "Session"},
	{Slash: "/delete", Title: "Delete session", Description: "Delete the current session after confirmation", Category: "Session"},
	{Slash: "/exit", Aliases: []string{"/quit"}, Title: "Exit", Description: "Exit Forge", Category: "General", Shortcut: "Cmd-Q", BusyAllowed: true},
}

func (a *App) commandCatalog() []CommandSpec {
	out := append([]CommandSpec(nil), coreCommandCatalog...)
	seen := make(map[string]bool, len(out))
	for _, spec := range out {
		seen[strings.ToLower(spec.Slash)] = true
		for _, alias := range spec.Aliases {
			seen[strings.ToLower(alias)] = true
		}
	}
	if a == nil || a.rt == nil || a.rt.Packs == nil {
		return out
	}
	for _, cmd := range a.rt.Packs.Commands() {
		slash := normalizeCommandSlash(cmd.Slash)
		if slash == "" || seen[strings.ToLower(slash)] {
			continue
		}
		cmd := cmd
		title := commandTitle(cmd.ID)
		if title == "" {
			title = slash
		}
		out = append(out, CommandSpec{
			Slash: slash, Title: title, Description: cmd.Description,
			Category: "Packs", Arguments: argText, Hint: launchHint(a, slash), BusyAllowed: cmd.Kind == pack.KindView, Pack: &cmd,
		})
		seen[strings.ToLower(slash)] = true
	}
	return out
}

func packCommandDiagnostics(registry *pack.Registry) []string {
	if registry == nil {
		return nil
	}
	out := registry.Diagnostics()
	reserved := map[string]bool{}
	for _, spec := range coreCommandCatalog {
		reserved[strings.ToLower(spec.Slash)] = true
		for _, alias := range spec.Aliases {
			reserved[strings.ToLower(alias)] = true
		}
	}
	for _, command := range registry.Commands() {
		slash := strings.ToLower(normalizeCommandSlash(command.Slash))
		if reserved[slash] {
			out = append(out, fmt.Sprintf("pack command %s ignored; reserved by a core command", slash))
		}
	}
	return out
}

func literalSlashPrompt(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "//") {
		return text, false
	}
	return text[1:], true
}

func normalizeCommandSlash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return s
}

func commandTitle(id string) string {
	id = strings.TrimSpace(strings.ReplaceAll(id, "-", " "))
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			return r
		}
		return ' '
	}, id)
}

func launchHint(a *App, slash string) bool {
	for _, item := range a.launchItems() {
		if strings.EqualFold(item.Slash, slash) {
			return true
		}
	}
	return false
}

func (a *App) findCommand(name string) (CommandSpec, bool) {
	for _, spec := range a.commandCatalog() {
		if strings.EqualFold(spec.Slash, name) {
			return spec, true
		}
		for _, alias := range spec.Aliases {
			if strings.EqualFold(alias, name) {
				return spec, true
			}
		}
	}
	return CommandSpec{}, false
}

func (a *App) commandBelongsInConversation(text string) bool {
	parsed, err := parseCommand(text)
	if err != nil {
		return false
	}
	spec, ok := a.findCommand(parsed.Name)
	return ok && spec.Pack != nil && spec.Pack.Kind == pack.KindWorkflow
}

type parsedCommand struct {
	Name string
	Args []string
}

func parseCommand(text string) (parsedCommand, error) {
	fields, err := splitCommandFields(strings.TrimSpace(text))
	if err != nil {
		return parsedCommand{}, err
	}
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return parsedCommand{}, fmt.Errorf("not a slash command")
	}
	return parsedCommand{Name: fields[0], Args: fields[1:]}, nil
}

// splitCommandFields is intentionally small: whitespace separates fields,
// single and double quotes group them, and backslash escapes the next rune.
func splitCommandFields(text string) ([]string, error) {
	var fields []string
	var field strings.Builder
	var quote rune
	escaped := false
	started := false
	flush := func() {
		if started {
			fields = append(fields, field.String())
			field.Reset()
			started = false
		}
	}
	for _, r := range text {
		if escaped {
			field.WriteRune(r)
			started = true
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			started = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				field.WriteRune(r)
			}
			started = true
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			started = true
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		field.WriteRune(r)
		started = true
	}
	if escaped {
		return nil, fmt.Errorf("unfinished escape")
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote")
	}
	flush()
	return fields, nil
}

func rankCommands(catalog []CommandSpec, query string) []CommandSpec {
	q := strings.ToLower(strings.TrimSpace(query))
	type ranked struct {
		spec  CommandSpec
		rank  int
		order int
	}
	var matches []ranked
	for i, spec := range catalog {
		slash := strings.ToLower(spec.Slash)
		name := strings.TrimPrefix(slash, "/")
		title := strings.ToLower(spec.Title)
		desc := strings.ToLower(spec.Description)
		exactName := q == slash || q == name
		prefixName := strings.HasPrefix(slash, q) || strings.HasPrefix(name, strings.TrimPrefix(q, "/"))
		containsName := strings.Contains(slash, q) || strings.Contains(name, strings.TrimPrefix(q, "/"))
		for _, alias := range spec.Aliases {
			alias = strings.ToLower(alias)
			aliasName := strings.TrimPrefix(alias, "/")
			exactName = exactName || q == alias || q == aliasName
			prefixName = prefixName || strings.HasPrefix(alias, q) || strings.HasPrefix(aliasName, strings.TrimPrefix(q, "/"))
			containsName = containsName || strings.Contains(alias, q) || strings.Contains(aliasName, strings.TrimPrefix(q, "/"))
		}
		rank := -1
		switch {
		case q == "":
			rank = 3
		case exactName:
			rank = 0
		case prefixName:
			rank = 1
		case containsName || strings.Contains(title, q) || strings.Contains(desc, q):
			rank = 2
		}
		if rank >= 0 {
			matches = append(matches, ranked{spec: spec, rank: rank, order: i})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		return matches[i].order < matches[j].order
	})
	out := make([]CommandSpec, len(matches))
	for i := range matches {
		out[i] = matches[i].spec
	}
	return out
}

func (a *App) slashSuggestions() []CommandSpec {
	text := strings.TrimSpace(a.editor.Text())
	if a.slashDismissed || text == "" || text == "//" || !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \t\r\n") {
		return nil
	}
	items := rankCommands(a.commandCatalog(), text)
	if len(items) > 5 {
		items = items[:5]
	}
	return items
}

func (a *App) insertCommand(spec CommandSpec) {
	text := spec.Slash
	if spec.Arguments != argNone {
		text += " "
	}
	a.editor.SetText(text)
	a.editor.SetCaret(len([]rune(text)), len([]rune(text)))
	a.histIdx = -1
	a.slashDismissed = true
	a.slashText = text
	a.requestFocus(focusComposer)
}

func (a *App) startCommandPick() {
	items := make([]pickItem, 0, len(a.commandCatalog()))
	for _, spec := range a.commandCatalog() {
		desc := spec.Description
		if spec.Shortcut != "" {
			desc += "  " + spec.Shortcut
		}
		items = append(items, pickItem{ID: spec.Slash, Title: spec.Slash + "  " + spec.Title, Desc: desc})
	}
	a.openPick(pickCommand, "Commands", items)
}

func (a *App) busyReject(action string) bool {
	if !a.busy {
		return false
	}
	a.announceWarning("Busy; /cancel first (blocked " + action + ")")
	return true
}

func (a *App) commandBlocked(spec CommandSpec, args []string) bool {
	if !a.busy {
		return false
	}
	if !spec.BusyAllowed {
		return true
	}
	return spec.Pack != nil && packCommandMutates(*spec.Pack, args)
}

func packCommandMutates(cmd pack.Command, args []string) bool {
	if cmd.Kind == pack.KindAgent || cmd.Kind == pack.KindPrompt || cmd.Kind == pack.KindWorkflow {
		return true
	}
	if len(args) == 0 || cmd.Subs == nil {
		return false
	}
	sub, ok := cmd.Subs[args[0]]
	return ok && sub.Type != "echo" && sub.Type != "list"
}

func (a *App) dispatchViewAction(act pack.Action) bool {
	if a.busy {
		switch act.Type {
		case pack.ActionApprove, pack.ActionForm, pack.ActionAdd, pack.ActionDelete, pack.ActionReorder, pack.ActionSet, pack.ActionPick, pack.ActionSpawn, pack.ActionWorkflow:
			a.busyReject("pack action")
			return false
		case pack.ActionDetail:
			if a.pview.picking {
				a.busyReject("pack mutation")
				return false
			}
		}
	}
	a.runViewAction(act)
	return true
}

func (a *App) pickBlockedWhileBusy() bool {
	if !a.busy {
		return false
	}
	switch a.pickKind {
	case pickHelp, pickCommand, pickView, pickCopy:
		return false
	default:
		a.busyReject("selection")
		return true
	}
}
