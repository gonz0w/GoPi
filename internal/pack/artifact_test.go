package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArtifactViews(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "reports")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	load := func(section string) *Registry {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "pack.yaml"), []byte("id: reports\nname: Reports\n"+section), 0o644); err != nil {
			t.Fatal(err)
		}
		r, err := Load(root)
		if err != nil || len(r.Packs()) != 1 {
			t.Fatalf("pack lost: %v", err)
		}
		return r
	}
	const valid = "artifact_views:\n  version: 1\n  mappings:\n    - {kind: verification, title: Verification report, icon: report, viewer: evidence, actions: [copy, activity]}\n"
	r := load(valid)
	v, ok := r.ArtifactView("verification")
	if !ok || v.Title != "Verification report" || !v.Allows("copy") || v.Allows("restore") || len(r.Diagnostics()) != 0 {
		t.Fatal(v, r.Diagnostics())
	}
	for _, tc := range [][3]string{
		{"version: 1", "version: 2", "version"},
		{"evidence", "web", "viewer"},
		{"evidence", "preview", "viewer"},
		{"copy", "recheck", "requires a file"},
		{"copy", "restore", "unknown action"},
		{"copy", "activity", "unique"},
		{"icon: report", "icon: unknown", "icon"},
		{"title: Verification report", "title: [x]", "title"},
		{"Verification report", "https://example.com", "title"},
		{"kind: verification", "kind: verification, script: no", "expected only"},
		{"mappings:", "other:", "mappings"},
	} {
		bad := load(strings.Replace(valid, tc[0], tc[1], 1))
		_, found := bad.ArtifactView("verification")
		if found || len(bad.Diagnostics()) != 1 || !strings.Contains(bad.Diagnostics()[0], tc[2]) {
			t.Fatal(tc, bad.Diagnostics())
		}
	}
	dup := load(valid + "    - {kind: verification, title: Other, icon: list, viewer: activity, actions: []}\n")
	first, _ := dup.ArtifactView("verification")
	if first.Title != v.Title || len(dup.Diagnostics()) != 1 {
		t.Fatal(first, dup.Diagnostics())
	}
	legacy := load("")
	if _, ok := legacy.ArtifactView("verification"); ok || len(legacy.Diagnostics()) != 0 {
		t.Fatal(legacy)
	}
}
