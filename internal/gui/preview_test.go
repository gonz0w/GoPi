package gui

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"forge/internal/event"
	uilayout "forge/internal/layout"
	"forge/internal/runtime"
	"forge/internal/session"
	"forge/internal/tool"
	"gioui.org/io/key"
	"gioui.org/widget"
)

func TestPreviewFormatsAndBounds(t *testing.T) {
	cases := []struct{ name, text, kind, notice string }{
		{"guide.md", "# Title\n\n[link](https://example.org)", "heading", ""},
		{"test.go", "func test() {}", "source", ""},
		{"plan.yml", "key: true", "yaml", ""},
		{"plan.yaml", "key: [", "yaml", ""},
		{"data.json", `{"n":1234567890123456789}`, "json", ""},
		{"nested.json", strings.Repeat("[", 40) + "0" + strings.Repeat("]", 40), "text", "deeply nested"},
		{"bad.json", "{", "text", "Invalid"},
		{"script.html", "<script>example()</script>", "text", "Plain text"},
		{"raw.bin", "a\x00b", "", "Binary"},
		{"raw.txt", "\xff", "", "Binary"},
		{"raw.bin", "\x01\x02", "", "Binary"},
		{"empty", "", "", "Empty"},
		{"broken.png", "invalid", "", "Invalid"},
		{"large.go", strings.Repeat("λ", previewBytes), "source", "Truncated"},
		{"many.txt", strings.Repeat("a\n", previewRows+1), "text", "Truncated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := decodePreview(tc.name, []byte(tc.text))
			if !strings.Contains(p.notice, tc.notice) || len(p.parts) > previewRows {
				t.Fatalf("notice %q, parts %d", p.notice, len(p.parts))
			}
			if tc.kind == "" {
				if len(p.parts) != 0 || p.image != nil {
					t.Fatal("unexpected content")
				}
				return
			}
			if len(p.parts) == 0 || p.parts[0].Kind != tc.kind || !utf8.ValidString(p.parts[0].Text) {
				t.Fatal("wrong preview type")
			}
			if tc.name == "data.json" && !strings.Contains(p.parts[1].Text, "1234567890123456789") {
				t.Fatal("rounded JSON number")
			}
			if (tc.name == "test.go" || tc.name == "plan.yml") && len(p.parts[0].marks) == 0 {
				t.Fatal("missing highlighting")
			}
		})
	}
}

func TestImageHeaderLimits(t *testing.T) {
	for _, size := range []image.Point{{4, 4}, {4097, 1}, {2001, 2000}} {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewGray(image.Rectangle{Max: size})); err != nil {
			t.Fatal(err)
		}
		p := decodePreview("image.png", buf.Bytes())
		if size.X == 4 {
			if p.image == nil || p.image.Src.Size() != size {
				t.Fatal("PNG")
			}
			if decodePreview("image.png", buf.Bytes()[:36]).image != nil {
				t.Fatal("short image")
			}
		} else if p.image != nil || !strings.Contains(p.notice, "exceeds") {
			t.Fatal("decoded oversized image")
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	if decodePreview("image.jpg", buf.Bytes()).image == nil {
		t.Fatal("JPEG")
	}
}

func TestPreviewSwitchResizeAndClose(t *testing.T) {
	a, ev := artifactFixture(t, "one.md", []byte("# First"))
	cat, err := uilayout.Load()
	if err != nil {
		t.Fatal(err)
	}
	a.lay, err = cat.Get("codex")
	if err != nil {
		t.Fatal(err)
	}
	first := a.addArtifact(ev)
	r, _ := runtime.ArtifactFromEvent(ev)
	r.Reference = "next.txt"
	data := []byte("second")
	r.Digest = tool.Written(r.Reference, data).Digest
	if err := os.WriteFile(filepath.Join(a.rt.Cfg.Runtime.Workspace, r.Reference), data, 0o644); err != nil {
		t.Fatal(err)
	}
	last := a.addArtifact(event.New(event.ArtifactRecorded, "runtime/artifact", "next", a.SessionID(), r))
	a.editor.SetText("draft")
	a.editor.SetCaret(4, 1)
	a.chatList.Position.First = 13
	a.chatList.Position.Offset = 9
	a.updatePanes(panelContext(720, 1))
	a.openPreview(first)
	original := a.preview
	for range 25 {
		a.openPreview(first)
		a.openPreview(last)
	}
	if original.ctx.Err() == nil || a.overlay != overlayInspector {
		t.Fatal("stale preview was not cancelled")
	}
	drainSessionWorkers(a)
	if a.preview == nil || a.preview.card != last || a.previewLoading || len(a.preview.data.parts) != 1 || a.preview.data.parts[0].Text != "second" {
		t.Fatal("stale decode")
	}
	a.updatePanes(panelContext(1180, 1))
	if a.overlay != overlayNone || a.preview == nil {
		t.Fatal("did not move into dock")
	}
	a.updatePanes(panelContext(1179, 1))
	if a.overlay != overlayInspector {
		t.Fatal("did not move back to drawer")
	}
	a.textSelect = map[string]*widget.Selectable{"chat": {}, previewID + ":line:1": {}}
	a.onKey(key.Event{Name: key.NameEscape})
	start, end := a.editor.Selection()
	if a.preview != nil || a.overlay != overlayNone || a.focusOwner != focusComposer || a.editor.Text() != "draft" || start != 4 || end != 1 || a.chatList.Position.First != 13 || a.chatList.Position.Offset != 9 || len(a.textSelect) != 1 || a.textSelect["chat"] == nil {
		t.Fatal("chat state changed or preview retained", start, end)
	}
}

func TestPreviewReauthorizesEachOpen(t *testing.T) {
	a, ev := artifactFixture(t, "test.txt", []byte("original"))
	c := a.addArtifact(ev)
	name := filepath.Join(a.rt.Cfg.Runtime.Workspace, c.receipt.Reference)
	check := func(want string) {
		t.Helper()
		a.openPreview(c)
		drainSessionWorkers(a)
		if a.preview == nil || len(a.preview.data.parts) != 0 || a.preview.data.image != nil || !strings.Contains(a.preview.data.notice, want) {
			t.Fatal("unexpected preview", want)
		}
	}
	a.agent = "worker"
	check("denied")
	a.agent = "reader"
	a.rt.Cfg.Tools.Files.MaxReadBytes = 1
	check("exceeds")
	a.rt.Cfg.Tools.Files.MaxReadBytes = 1024
	if err := os.WriteFile(name, []byte("different"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("changed")
	if err := os.Rename(name, name+".old"); err != nil {
		t.Fatal(err)
	}
	check("missing")
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), name); err != nil {
		t.Fatal(err)
	}
	check("denied")
	a.openPreview(c)
	a.sess = session.New("reader", "fake")
	a.hydrate()
	drainSessionWorkers(a)
	if a.preview != nil {
		t.Fatal("preview retained across sessions")
	}
}
