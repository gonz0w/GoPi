package specloop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/ferr"
	"forge/internal/planning"
)

func TestCatalogEmptyIsNoop(t *testing.T) {
	packDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packDir, "checks.yaml"), []byte("checks: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(cat.ForStage("produce")); n != 0 {
		t.Fatalf("ForStage(produce) len=%d", n)
	}
	if n := len(cat.ForStage("verify")); n != 0 {
		t.Fatalf("ForStage(verify) len=%d", n)
	}
}

func TestCatalogMissingFilesOK(t *testing.T) {
	home := t.TempDir()
	cat, err := Load(LoadOptions{
		PackDirs:  []string{t.TempDir()},
		Home:      home,
		Workspace: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(cat.ForStage("produce")); n != 0 {
		t.Fatalf("ForStage(produce) len=%d", n)
	}
	if n := len(cat.ForStage("verify")); n != 0 {
		t.Fatalf("ForStage(verify) len=%d", n)
	}
	homeChecks := filepath.Join(home, ".forge", "checks.yaml")
	if _, err := os.Stat(homeChecks); !os.IsNotExist(err) {
		t.Fatalf("home checks.yaml exists: %v", err)
	}
}

func TestCatalogUntrustedProjectIgnored(t *testing.T) {
	workspace := t.TempDir()
	forgeDir := filepath.Join(workspace, ".forge")
	if err := os.MkdirAll(forgeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	projectPath := filepath.Join(forgeDir, "checks.yaml")
	body := "checks:\n  - id: false\n    argv: [false]\n    stage: produce\n"
	if err := os.WriteFile(projectPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var warned []struct {
		msg  string
		args []any
	}
	cat, err := Load(LoadOptions{
		Workspace:            workspace,
		TrustProjectCommands: false,
		Warn: func(msg string, args ...any) {
			warned = append(warned, struct {
				msg  string
				args []any
			}{msg, args})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warned) == 0 {
		t.Fatal("expected Warn for untrusted project checks.yaml")
	}
	if warned[0].msg != "checks catalog ignored" {
		t.Fatalf("warn msg=%q", warned[0].msg)
	}
	if got := slogAttr(warned[0].args, "path"); got != projectPath {
		t.Fatalf("warn path=%v want %s", got, projectPath)
	}
	if got := slogAttr(warned[0].args, "reason"); got != "security.trust_project_commands is off" {
		t.Fatalf("warn reason=%v", got)
	}
	got := cat.ForStage("produce")
	if len(got) != 0 {
		t.Fatalf("ForStage(produce) len=%d", len(got))
	}
	for _, check := range got {
		if check.Name == "false" {
			t.Fatal("untrusted project id false was loaded")
		}
	}
}

func TestCatalogTrustedMalformedFailsClosed(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".forge"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".forge", "checks.yaml")
	if err := os.WriteFile(path, []byte("checks: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(LoadOptions{Home: home})
	if err == nil {
		t.Fatal("expected malformed trusted catalog error")
	}
	if !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("err=%v kind want config", err)
	}
}

func TestCatalogMissingChecksKeyFailsClosed(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".forge"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".forge", "checks.yaml")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(LoadOptions{Home: home})
	if err == nil {
		t.Fatal("expected missing checks key error")
	}
	if !ferr.IsKind(err, ferr.KindConfig) {
		t.Fatalf("err=%v kind want config", err)
	}
}

func slogAttr(args []any, key string) any {
	for i := 0; i+1 < len(args); i += 2 {
		if args[i] == key {
			return args[i+1]
		}
	}
	return nil
}

func TestQualityClassFollowsTrustedReplacement(t *testing.T) {
	pack, workspace := t.TempDir(), t.TempDir()
	writePackChecks(t, pack, "checks: [{id: unit, argv: [go, test], stage: produce, class: quality}]\n")
	writeForgeChecks(t, workspace, "checks: [{id: unit, argv: [go, test], stage: produce}]\n")
	for _, trusted := range []bool{false, true} {
		cat, err := Load(LoadOptions{PackDirs: []string{pack}, Workspace: workspace, TrustProjectCommands: trusted})
		if err != nil {
			t.Fatal(err)
		}
		if cat.produceQualityIDs()["unit"] == trusted {
			t.Fatalf("trust=%v, expected only the trusted replacement to clear the class", trusted)
		}
	}
}

func TestCatalogOverlayLaterWins(t *testing.T) {
	t.Run("later layer replaces whole row", func(t *testing.T) {
		packDir := t.TempDir()
		writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, pack]\n    stage: both\n  - id: other\n    argv: [echo, other]\n    stage: produce\n")
		home := t.TempDir()
		writeForgeChecks(t, home, "checks:\n  - id: unit\n    argv: [echo, home]\n    stage: produce\n")
		cat, err := Load(LoadOptions{PackDirs: []string{packDir}, Home: home})
		if err != nil {
			t.Fatal(err)
		}
		got := cat.ForStage("produce")
		if len(got) != 2 {
			t.Fatalf("ForStage(produce) len=%d want 2", len(got))
		}
		if got[0].Name != "unit" || !slices.Equal(got[0].Command, []string{"echo", "home"}) {
			t.Fatalf("produce[0]=%+v want unit [echo home]", got[0])
		}
		if got[1].Name != "other" || !slices.Equal(got[1].Command, []string{"echo", "other"}) {
			t.Fatalf("produce[1]=%+v want other [echo other]", got[1])
		}
		for _, check := range cat.ForStage("verify") {
			if check.Name == "unit" {
				t.Fatal("replaced unit stage produce leaked into verify")
			}
		}
	})

	t.Run("new id appends after earlier rows", func(t *testing.T) {
		packDir := t.TempDir()
		writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, pack]\n    stage: produce\n")
		home := t.TempDir()
		writeForgeChecks(t, home, "checks:\n  - id: extra\n    argv: [echo, extra]\n    stage: produce\n")
		cat, err := Load(LoadOptions{PackDirs: []string{packDir}, Home: home})
		if err != nil {
			t.Fatal(err)
		}
		got := cat.ForStage("produce")
		if len(got) != 2 {
			t.Fatalf("ForStage(produce) len=%d want 2", len(got))
		}
		if got[0].Name != "unit" {
			t.Fatalf("produce[0].Name=%q want unit", got[0].Name)
		}
		if got[1].Name != "extra" || !slices.Equal(got[1].Command, []string{"echo", "extra"}) {
			t.Fatalf("produce[1]=%+v want extra [echo extra]", got[1])
		}
	})

	t.Run("pack dirs overlay in sorted basename order", func(t *testing.T) {
		root := t.TempDir()
		zDir := filepath.Join(root, "z-pack")
		aDir := filepath.Join(root, "a-pack")
		writePackChecks(t, aDir, "checks:\n  - id: first\n    argv: [echo, a]\n    stage: produce\n  - id: shared\n    argv: [echo, a-shared]\n    stage: produce\n")
		writePackChecks(t, zDir, "checks:\n  - id: second\n    argv: [echo, z]\n    stage: produce\n  - id: shared\n    argv: [echo, z-shared]\n    stage: produce\n")
		cat, err := Load(LoadOptions{PackDirs: []string{zDir, aDir}})
		if err != nil {
			t.Fatal(err)
		}
		got := cat.ForStage("produce")
		if len(got) != 3 {
			t.Fatalf("ForStage(produce) len=%d want 3", len(got))
		}
		if got[0].Name != "first" || !slices.Equal(got[0].Command, []string{"echo", "a"}) {
			t.Fatalf("produce[0]=%+v want first [echo a]", got[0])
		}
		if got[1].Name != "shared" || !slices.Equal(got[1].Command, []string{"echo", "z-shared"}) {
			t.Fatalf("produce[1]=%+v want shared [echo z-shared]", got[1])
		}
		if got[2].Name != "second" || !slices.Equal(got[2].Command, []string{"echo", "z"}) {
			t.Fatalf("produce[2]=%+v want second [echo z]", got[2])
		}
	})

	t.Run("duplicate id in one file rejects layer", func(t *testing.T) {
		packDir := t.TempDir()
		path := filepath.Join(packDir, "checks.yaml")
		writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, a]\n    stage: produce\n  - id: other\n    argv: [echo, b]\n    stage: produce\n  - id: unit\n    argv: [echo, c]\n    stage: produce\n")
		cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
		if err == nil {
			t.Fatal("expected duplicate id error")
		}
		if !ferr.IsKind(err, ferr.KindConfig) {
			t.Fatalf("err=%v kind want config", err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("err=%v want path %s", err, path)
		}
		if cat != nil {
			t.Fatal("partial catalog leaked")
		}
	})
}

func TestCatalogInvalidRowRejectsLayer(t *testing.T) {
	validSibling := "  - id: unit\n    argv: [echo, ok]\n    stage: produce\n"
	cases := []struct {
		name string
		body string
	}{
		{"unknown class", "checks:\n" + validSibling + "    class: lint\n"},
		{"empty class", "checks:\n" + validSibling + "    class: \"\"\n"},
		{"null class", "checks:\n" + validSibling + "    class: null\n"},
		{"missing id", "checks:\n" + validSibling + "  - argv: [echo, bad]\n    stage: produce\n"},
		{"empty argv nil", "checks:\n" + validSibling + "  - id: other\n    stage: produce\n"},
		{"empty argv", "checks:\n" + validSibling + "  - id: other\n    argv: []\n    stage: produce\n"},
		{"argv empty token", "checks:\n" + validSibling + "  - id: other\n    argv: [\"\"]\n    stage: produce\n"},
		{"argv null token", "checks:\n" + validSibling + "  - id: other\n    argv: [null]\n    stage: produce\n"},
		{"missing stage", "checks:\n" + validSibling + "  - id: other\n    argv: [echo, bad]\n"},
		{"unknown stage", "checks:\n" + validSibling + "  - id: other\n    argv: [echo, bad]\n    stage: lint\n"},
		{"unknown row key", "checks:\n" + validSibling + "  - id: other\n    argv: [echo, bad]\n    stage: produce\n    timeout: 1\n"},
		{"unknown document key", "version: 1\nchecks:\n" + validSibling},
		{"hosts empty token", "checks:\n" + validSibling + "  - id: other\n    argv: [echo, bad]\n    stage: produce\n    hosts: [\"\"]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeForgeChecks(t, home, tc.body)
			cat, err := Load(LoadOptions{Home: home})
			if err == nil {
				t.Fatal("expected invalid layer error")
			}
			if !ferr.IsKind(err, ferr.KindConfig) {
				t.Fatalf("err=%v kind want config", err)
			}
			if cat != nil {
				t.Fatal("partial catalog leaked")
			}
		})
	}

	t.Run("valid rows succeed", func(t *testing.T) {
		home := t.TempDir()
		writeForgeChecks(t, home, "checks:\n  - id: unit\n    argv: [echo, ok]\n    stage: produce\n")
		cat, err := Load(LoadOptions{Home: home})
		if err != nil {
			t.Fatal(err)
		}
		got := cat.ForStage("produce")
		if len(got) != 1 || got[0].Name != "unit" {
			t.Fatalf("got=%+v", got)
		}
	})

	t.Run("empty checks still loads", func(t *testing.T) {
		packDir := t.TempDir()
		writePackChecks(t, packDir, "checks: []\n")
		cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(cat.ForStage("produce")); n != 0 {
			t.Fatalf("ForStage(produce) len=%d", n)
		}
	})
}

func TestCatalogForStage(t *testing.T) {
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: prod\n    argv: [echo, produce]\n    stage: produce\n  - id: ver\n    argv: [echo, verify]\n    stage: verify\n  - id: all\n    argv: [echo, both]\n    stage: both\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	produce := cat.ForStage("produce")
	if len(produce) != 2 {
		t.Fatalf("ForStage(produce) len=%d want 2", len(produce))
	}
	if produce[0].Name != "prod" || !slices.Equal(produce[0].Command, []string{"echo", "produce"}) {
		t.Fatalf("produce[0]=%+v want prod [echo produce]", produce[0])
	}
	if produce[1].Name != "all" || !slices.Equal(produce[1].Command, []string{"echo", "both"}) {
		t.Fatalf("produce[1]=%+v want all [echo both]", produce[1])
	}
	for _, check := range produce {
		if check.Name == "ver" {
			t.Fatal("verify-only row in ForStage(produce)")
		}
	}
	verify := cat.ForStage("verify")
	if len(verify) != 2 {
		t.Fatalf("ForStage(verify) len=%d want 2", len(verify))
	}
	if verify[0].Name != "ver" || !slices.Equal(verify[0].Command, []string{"echo", "verify"}) {
		t.Fatalf("verify[0]=%+v want ver [echo verify]", verify[0])
	}
	if verify[1].Name != "all" || !slices.Equal(verify[1].Command, []string{"echo", "both"}) {
		t.Fatalf("verify[1]=%+v want all [echo both]", verify[1])
	}
	if n := len(cat.ForStage("both")); n != 0 {
		t.Fatalf("ForStage(both) len=%d want 0", n)
	}
	if n := len(cat.ForStage("other")); n != 0 {
		t.Fatalf("ForStage(other) len=%d want 0", n)
	}
}

func TestCatalogTrustedProjectOverlays(t *testing.T) {
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, pack]\n    stage: produce\n")
	home := t.TempDir()
	writeForgeChecks(t, home, "checks:\n  - id: unit\n    argv: [echo, home]\n    stage: produce\n")
	workspace := t.TempDir()
	writeForgeChecks(t, workspace, "checks:\n  - id: unit\n    argv: [echo, project]\n    stage: produce\n")
	cat, err := Load(LoadOptions{
		PackDirs:             []string{packDir},
		Home:                 home,
		Workspace:            workspace,
		TrustProjectCommands: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := cat.ForStage("produce")
	if len(got) != 1 {
		t.Fatalf("ForStage(produce) len=%d want 1", len(got))
	}
	if got[0].Name != "unit" || !slices.Equal(got[0].Command, []string{"echo", "project"}) {
		t.Fatalf("got=%+v want unit [echo project]", got[0])
	}
}

func TestUnionRequiresMatchingDefinitions(t *testing.T) {
	catalog := []planning.PlannedCheck{
		{Name: "gofmt", Command: []string{"make", "check-format"}},
		{Name: "vet", Command: []string{"go", "vet", "./..."}},
	}
	task := []planning.PlannedCheck{
		{Name: "gofmt", Command: []string{"echo", "task"}},
		{Name: "unit", Command: []string{"go", "test"}},
	}
	if _, err := Union(catalog, task); err == nil {
		t.Fatal("conflicting command accepted")
	}
	task[0] = catalog[0]
	task[0].Hosts = []string{"example.invalid"}
	if _, err := Union(catalog, task); err == nil {
		t.Fatal("changed hosts accepted")
	}
	task[0] = catalog[0]
	got, err := Union(catalog, task)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len=%d want 3", len(got))
	}
	if got[0].Name != "gofmt" || !slices.Equal(got[0].Command, catalog[0].Command) {
		t.Fatalf("got[0]=%+v want original command", got[0])
	}
	if got[1].Name != "vet" || !slices.Equal(got[1].Command, []string{"go", "vet", "./..."}) {
		t.Fatalf("got[1]=%+v want vet [go vet ./...]", got[1])
	}
	if got[2].Name != "unit" || !slices.Equal(got[2].Command, []string{"go", "test"}) {
		t.Fatalf("got[2]=%+v want unit [go test]", got[2])
	}

	t.Run("nil catalog copies task command", func(t *testing.T) {
		task := []planning.PlannedCheck{
			{Name: "unit", Command: []string{"echo", "task"}},
		}
		got, err := Union(nil, task)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 {
			t.Fatalf("len=%d want 1", len(got))
		}
		if got[0].Name != "unit" || !slices.Equal(got[0].Command, []string{"echo", "task"}) {
			t.Fatalf("got[0]=%+v", got[0])
		}
		got[0].Command[0] = "mutated"
		if task[0].Command[0] != "echo" {
			t.Fatalf("task Command[0]=%q want echo after mutate", task[0].Command[0])
		}
	})
}

func TestCatalogValidHostsRow(t *testing.T) {
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, ok]\n    stage: verify\n    hosts: [example.invalid]\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	got := cat.ForStage("verify")
	if len(got) != 1 {
		t.Fatalf("ForStage(verify) len=%d want 1", len(got))
	}
	if got[0].Name != "unit" {
		t.Fatalf("Name=%q want unit", got[0].Name)
	}
	if !slices.Equal(got[0].Hosts, []string{"example.invalid"}) {
		t.Fatalf("Hosts=%v want [example.invalid]", got[0].Hosts)
	}
}

func TestCatalogForStageCopiesArgv(t *testing.T) {
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, original]\n    stage: produce\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	got := cat.ForStage("produce")
	if len(got) != 1 || len(got[0].Command) == 0 {
		t.Fatalf("ForStage(produce)=%+v", got)
	}
	got[0].Command[0] = "mutated"
	again := cat.ForStage("produce")
	if len(again) != 1 || len(again[0].Command) == 0 {
		t.Fatalf("second ForStage=%+v", again)
	}
	if again[0].Command[0] != "echo" {
		t.Fatalf("Command[0]=%q want echo after mutate", again[0].Command[0])
	}
}

func TestCatalogForStageCopiesHosts(t *testing.T) {
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, ok]\n    stage: verify\n    hosts: [example.invalid]\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}})
	if err != nil {
		t.Fatal(err)
	}
	got := cat.ForStage("verify")
	if len(got) != 1 || len(got[0].Hosts) == 0 {
		t.Fatalf("ForStage(verify)=%+v", got)
	}
	got[0].Hosts[0] = "mutated"
	again := cat.ForStage("verify")
	if len(again) != 1 || len(again[0].Hosts) == 0 {
		t.Fatalf("second ForStage=%+v", again)
	}
	if again[0].Hosts[0] != "example.invalid" {
		t.Fatalf("Hosts[0]=%q want example.invalid after mutate", again[0].Hosts[0])
	}
}

func TestCatalogHasNoBakedToolNames(t *testing.T) {
	packDir := t.TempDir()
	writePackChecks(t, packDir, "checks:\n  - id: unit\n    argv: [echo, pack]\n    stage: produce\n  - id: false\n    argv: [echo, pack-false]\n    stage: produce\n")
	home := t.TempDir()
	writeForgeChecks(t, home, "checks:\n  - id: unit\n    argv: [echo, swapped]\n    stage: produce\n  - id: false\n    argv: [echo, swapped-false]\n    stage: produce\n")
	cat, err := Load(LoadOptions{PackDirs: []string{packDir}, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	got := cat.ForStage("produce")
	if len(got) != 2 {
		t.Fatalf("ForStage(produce) len=%d want 2", len(got))
	}
	if got[0].Name != "unit" || !slices.Equal(got[0].Command, []string{"echo", "swapped"}) {
		t.Fatalf("unit=%+v want [echo swapped]", got[0])
	}
	if got[1].Name != "false" || !slices.Equal(got[1].Command, []string{"echo", "swapped-false"}) {
		t.Fatalf("false=%+v want [echo swapped-false]", got[1])
	}

	source, err := os.ReadFile("catalog.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	// Forbidden literals stay in this test file so catalog.go stays data-only.
	for _, name := range []string{"gofmt", "govulncheck", "staticcheck", "gosec"} {
		if strings.Contains(body, name) {
			t.Fatalf("catalog.go special-cases host binary %q", name)
		}
	}
}

func writePackChecks(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeForgeChecks(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, ".forge")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "checks.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
