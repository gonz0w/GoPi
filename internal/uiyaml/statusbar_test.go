package uiyaml

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMergeAndReplace(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "statusbar.yaml")
	if err := os.WriteFile(p, []byte(`
segments:
  - id: extra
    text: "{{backlog.count}}"
    align: right
`), 0o644); err != nil {
		t.Fatal(err)
	}
	bar := LoadStatusBar(p)
	if len(bar.Segments) != 6 {
		t.Fatalf("%d", len(bar.Segments))
	}
	if bar.Segments[len(bar.Segments)-1].ID != "extra" {
		t.Fatalf("%+v", bar.Segments[len(bar.Segments)-1])
	}
}

func TestDefaultStatusBarIsEssentialOnly(t *testing.T) {
	bar := DefaultStatusBar()
	want := []string{"model", "agent", "tokens", "notice", "status"}
	if len(bar.Segments) != len(want) {
		t.Fatalf("got %d default segments, want %d", len(bar.Segments), len(want))
	}
	for i, id := range want {
		if bar.Segments[i].ID != id {
			t.Fatalf("segment %d = %q, want %q", i, bar.Segments[i].ID, id)
		}
	}
}

func TestMalformedStatusBarKeepsDefaultsAndDiagnostics(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "statusbar.yaml")
	if err := os.WriteFile(path, []byte(`
replace: true
segments:
  - id: broken
    text: ""
    align: middle
`), 0o644); err != nil {
		t.Fatal(err)
	}
	bar := LoadStatusBar(path)
	if len(bar.Segments) != len(DefaultStatusBar().Segments) {
		t.Fatalf("default segments were lost: %+v", bar.Segments)
	}
	if len(bar.Diagnostics) != 2 {
		t.Fatalf("diagnostics=%+v", bar.Diagnostics)
	}
	for _, diagnostic := range bar.Diagnostics {
		if diagnostic.Source != path {
			t.Fatalf("missing source: %+v", diagnostic)
		}
	}
}

func TestStatusBarReplaceSupportsCenteredResponsiveSegments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "statusbar.yaml")
	if err := os.WriteFile(path, []byte(`
replace: true
font_size: 14
padding: 0
segments:
  - id: message
    text: "{{notice.text}}"
    style: "{{notice.style}}"
    align: center
    hide_on_compact: true
`), 0o644); err != nil {
		t.Fatal(err)
	}
	bar := LoadStatusBar(path)
	if len(bar.Diagnostics) != 0 || len(bar.Segments) != 1 {
		t.Fatalf("bar=%+v", bar)
	}
	segment := bar.Segments[0]
	if bar.FontSize != 14 || bar.Padding != 0 || !bar.PaddingSet || !segment.Center() || !segment.HideOnCompact {
		t.Fatalf("bar=%+v segment=%+v", bar, segment)
	}
}

func TestStatusBarRejectsInvalidPresentationValues(t *testing.T) {
	diagnostics := ValidateStatusBar(StatusBar{
		FontSize: -1,
		Padding:  -2,
		Segments: []Segment{{ID: "bad", Text: "value", Align: "middle"}},
	}, "bad.yaml")
	if len(diagnostics) != 3 {
		t.Fatalf("diagnostics=%+v", diagnostics)
	}
}

func TestStatusBarCanReplaceDefaultsWithEmptyBarAndSeparator(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "statusbar.yaml")
	if err := os.WriteFile(path, []byte("replace: true\nsep: \"\"\nsegments: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bar := LoadStatusBar(path)
	if !bar.Replace || len(bar.Segments) != 0 || !bar.SepSet || bar.Sep != "" {
		t.Fatalf("bar=%+v", bar)
	}
}
