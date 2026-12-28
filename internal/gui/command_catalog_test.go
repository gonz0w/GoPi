package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"forge/internal/pack"
	forgeruntime "forge/internal/runtime"
	"gioui.org/io/key"
)

func TestCoreCommandCatalogUniqueAndComplete(t *testing.T) {
	want := map[string]bool{
		"/codevium-verify": true, "/codevium-submit": true, "/codevium": true, "/help": true, "/copy": true, "/tools": true, "/setup": true,
		"/init": true, "/connect": true, "/model": true, "/agent": true,
		"/settings": true, "/theme": true, "/layout": true, "/reload-ui": true, "/cancel": true, "/session": true,
		"/new": true, "/rename": true, "/pin": true, "/unpin": true,
		"/delete": true, "/exit": true,
	}
	seen := map[string]string{}
	for _, spec := range coreCommandCatalog {
		if !want[spec.Slash] {
			t.Fatalf("catalog contains command without a core handler: %s", spec.Slash)
		}
		delete(want, spec.Slash)
		if spec.Title == "" || spec.Description == "" || spec.Category == "" {
			t.Fatalf("incomplete metadata for %s: %+v", spec.Slash, spec)
		}
		for _, name := range append([]string{spec.Slash}, spec.Aliases...) {
			key := strings.ToLower(name)
			if previous := seen[key]; previous != "" {
				t.Fatalf("command name %s belongs to both %s and %s", name, previous, spec.Slash)
			}
			seen[key] = spec.Slash
		}
	}
	if len(want) != 0 {
		t.Fatalf("core handlers missing catalog entries: %v", want)
	}
}

func TestCommandCatalogIncludesLoadedPackCommands(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sample")
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pack.yaml"), []byte("id: sample\nname: Sample\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := "id: inspect-work\nslash: /inspect-work\ndescription: Inspect work items\nkind: view\nview: work\n"
	if err := os.WriteFile(filepath.Join(dir, "commands", "inspect.yaml"), []byte(command), 0o644); err != nil {
		t.Fatal(err)
	}
	workflow := "id: go\nslash: /go\ndescription: Continue work\nkind: workflow\nworkflow: project\n"
	if err := os.WriteFile(filepath.Join(dir, "commands", "go.yaml"), []byte(workflow), 0o644); err != nil {
		t.Fatal(err)
	}
	registry, err := pack.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{rt: &forgeruntime.Runtime{Packs: registry}}
	spec, ok := a.findCommand("/INSPECT-WORK")
	if !ok || spec.Pack == nil || spec.Category != "Packs" || spec.Arguments != argText {
		t.Fatalf("pack command metadata missing: %+v, found=%v", spec, ok)
	}
	if !a.commandBelongsInConversation("/go") || a.commandBelongsInConversation("/inspect-work") || a.commandBelongsInConversation("/theme") {
		t.Fatal("only workflow commands should be conversation-visible")
	}
	seen := map[string]bool{}
	for _, item := range a.commandCatalog() {
		key := strings.ToLower(item.Slash)
		if seen[key] {
			t.Fatalf("duplicate catalog slash %s", item.Slash)
		}
		seen[key] = true
	}
}

func TestPackCommandDiagnosticsReportsCoreCollision(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "conflict")
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pack.yaml"), []byte("id: conflict\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commands", "help.yaml"), []byte("id: help\nslash: /help\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	registry, err := pack.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	diagnostics := packCommandDiagnostics(registry)
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0], "reserved") {
		t.Fatalf("diagnostics = %v", diagnostics)
	}
}

func TestParseCommandQuotesAndEscapes(t *testing.T) {
	got, err := parseCommand(`/AGENT "review agent" 'two words' bare\ value ""`)
	if err != nil {
		t.Fatal(err)
	}
	want := parsedCommand{Name: "/AGENT", Args: []string{"review agent", "two words", "bare value", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseCommand() = %#v, want %#v", got, want)
	}
	for _, input := range []string{`/agent "open`, `/agent trailing\`} {
		if _, err := parseCommand(input); err == nil {
			t.Fatalf("parseCommand(%q) unexpectedly succeeded", input)
		}
	}
}

func TestLiteralSlashPrompt(t *testing.T) {
	tests := []struct {
		input, want string
		literal     bool
	}{
		{"//help", "/help", true},
		{"  //leading slash  ", "/leading slash", true},
		{"/help", "/help", false},
		{"hello", "hello", false},
	}
	for _, test := range tests {
		got, literal := literalSlashPrompt(test.input)
		if got != test.want || literal != test.literal {
			t.Errorf("literalSlashPrompt(%q) = (%q, %v), want (%q, %v)", test.input, got, literal, test.want, test.literal)
		}
	}
}

func TestRankCommandsExactPrefixSubstring(t *testing.T) {
	catalog := []CommandSpec{
		{Slash: "/session", Aliases: []string{"/sessions"}, Title: "Open session", Description: "Load history"},
		{Slash: "/setup", Title: "Set up", Description: "Install tools"},
		{Slash: "/tools", Title: "Tool status", Description: "Inspect setup"},
	}
	got := rankCommands(catalog, "setup")
	if len(got) < 2 || got[0].Slash != "/setup" || got[1].Slash != "/tools" {
		t.Fatalf("exact match was not ranked before substring match: %+v", got)
	}
	got = rankCommands(catalog, "/se")
	if len(got) < 2 || got[0].Slash != "/session" || got[1].Slash != "/setup" {
		t.Fatalf("prefix ranking = %+v", got)
	}
	got = rankCommands(catalog, "/sessions")
	if len(got) == 0 || got[0].Slash != "/session" {
		t.Fatalf("alias ranking = %+v", got)
	}
}

func TestPackMutationClassification(t *testing.T) {
	cmd := pack.Command{Kind: pack.KindView, Subs: map[string]pack.SubCmd{
		"add":  {Type: "add"},
		"list": {Type: "list"},
	}}
	if !packCommandMutates(cmd, []string{"add", "item"}) {
		t.Fatal("add subcommand was not classified as a mutation")
	}
	if packCommandMutates(cmd, []string{"list"}) {
		t.Fatal("list subcommand was classified as a mutation")
	}
	if !packCommandMutates(pack.Command{Kind: pack.KindWorkflow}, nil) {
		t.Fatal("workflow command can start a second run while busy")
	}
}

func TestBusyCancelAndBlockedBoundaries(t *testing.T) {
	cancelled := false
	a := &App{busy: true, cancel: func() { cancelled = true }}
	if !a.command("/CANCEL") || !cancelled || !a.busy || !a.cancelling || a.cancel != nil {
		t.Fatalf("cancel state: cancelled=%v busy=%v cancelling=%v cancel=%v", cancelled, a.busy, a.cancelling, a.cancel != nil)
	}

	if a.command("/ThEmE dark") {
		t.Fatal("theme command passed the busy boundary")
	}
	if len(a.blocks) != 0 || !strings.Contains(a.notice.Text, "blocked /theme") || a.notice.Tone != noticeWarning {
		t.Fatalf("blocked command feedback: blocks=%+v notice=%+v", a.blocks, a.notice)
	}

	a.pview.formI = 7
	a.dispatchViewAction(pack.Action{Type: pack.ActionForm})
	if a.pview.formI != 7 {
		t.Fatal("direct pack action bypassed the busy boundary")
	}
}

func TestHistoryRestoresPreTraversalDraft(t *testing.T) {
	a := &App{history: []string{"first", "second"}, histIdx: -1}
	a.editor.SetText("unfinished draft")
	a.histPrev()
	if got := a.editor.Text(); got != "second" {
		t.Fatalf("previous history = %q", got)
	}
	a.histPrev()
	a.histNext()
	a.histNext()
	if got := a.editor.Text(); got != "unfinished draft" {
		t.Fatalf("restored draft = %q", got)
	}
}

func TestCommandSelectionInsertsWithoutExecuting(t *testing.T) {
	a := &App{histIdx: 4}
	spec := CommandSpec{Slash: "/session", Arguments: argSession}
	a.insertCommand(spec)
	if got := a.editor.Text(); got != "/session " {
		t.Fatalf("inserted command = %q", got)
	}
	if a.histIdx != -1 || !a.slashDismissed || a.focusOwner != focusComposer {
		t.Fatalf("selection state = hist:%d dismissed:%v focus:%v", a.histIdx, a.slashDismissed, a.focusOwner)
	}

	a = &App{}
	a.editor.SetText("/")
	if !a.handleSlashKey(key.NameTab) {
		t.Fatal("Tab did not complete a slash suggestion")
	}
	if got := a.editor.Text(); got != "/help " {
		t.Fatalf("Tab completion = %q", got)
	}
}
