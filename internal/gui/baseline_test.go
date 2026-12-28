//go:build giobaseline && (darwin || linux)

package gui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"forge/internal/config"
	"forge/internal/event"
	core "forge/internal/runtime"
	"forge/internal/session"

	"gioui.org/font/gofont"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

func processSample(t *testing.T) (time.Duration, int64) {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	rss := u.Maxrss
	if runtime.GOOS == "darwin" {
		rss /= 1024
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano()), rss
}

// Use a new test process per width. Include renderer initialization and
// readback in the first-frame timing. Never load the operator's workspace.
func TestGioBaseline(t *testing.T) {
	dir := os.Getenv("FORGE_GIO_CAPTURE")
	if dir == "" {
		t.Skip("select a private capture directory")
	}
	if fi, err := os.Lstat(dir); err != nil || !filepath.IsAbs(dir) || !fi.IsDir() {
		t.Fatal("capture directory required")
	}
	for _, size := range []image.Point{{720, 480}, {1120, 740}, {1440, 900}} {
		t.Run(fmt.Sprintf("%dx%d", size.X, size.Y), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", home)
			t.Setenv("XDG_CACHE_HOME", home)
			workspace := t.TempDir()
			t.Chdir(workspace)
			start := time.Now()
			cfg := config.Defaults()
			cfg.Runtime.Workspace = workspace
			cfg.Store.Path = filepath.Join(home, "forge.db")
			rt, err := core.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			sess := session.New("worker", "fixture")
			a := newApp(t.Context(), rt, sess, "worker")
			defer a.finalize(nil)
			a.th = material.NewTheme()
			a.th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
			a.useTheme(a.theme)
			w, err := headless.NewWindow(size.X, size.Y)
			if err != nil {
				t.Fatal(err)
			}
			defer w.Release()
			img := image.NewRGBA(image.Rectangle{Max: size})
			var ops op.Ops
			var router input.Router
			frame := func() {
				ops.Reset()
				a.drain()
				a.Layout(layout.Context{Ops: &ops, Source: router.Source(), Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)})
				router.Frame(&ops)
				if err := w.Frame(&ops); err != nil {
					t.Fatal(err)
				}
				if err := w.Screenshot(img); err != nil {
					t.Fatal(err)
				}
			}
			save := func(which string) {
				f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("%d-%s.png", size.X, which)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, img)
				if closeErr := f.Close(); err != nil || closeErr != nil {
					t.Fatal("capture failed")
				}
			}
			frame()
			first := time.Since(start)
			save("launch")
			frame()
			before, _ := processSample(t)
			idle := time.Now()
			for time.Since(idle) < time.Second {
				wake, ok := router.WakeupTime()
				if !ok || wake.After(idle.Add(time.Second)) {
					time.Sleep(time.Until(idle.Add(time.Second)))
					break
				}
				time.Sleep(time.Until(wake))
				frame()
			}
			after, _ := processSample(t)
			cpu := 100 * float64(after-before) / float64(time.Since(idle))
			for i := 1; i <= 200; i++ {
				a.add("user", fmt.Sprintf("Check the parser behavior for sample %03d.", i))
				a.add("assistant", fmt.Sprintf("Sample %03d accepts the expected input. The empty value still needs a regression test.", i))
			}
			frame()
			time.Sleep(250 * time.Millisecond)
			frame()
			save("long")
			var scroll, stream []time.Duration
			prev := a.chatList.Position.First
			for range 30 {
				start = time.Now()
				a.chatList.ScrollBy(-1)
				frame()
				scroll = append(scroll, time.Since(start))
			}
			if a.chatList.Position.First >= prev {
				t.Fatal("transcript did not scroll")
			}
			a.chatList.Position.BeforeEnd = false
			a.chatList.ScrollToEnd = true
			a.busy = true
			a.status = "running"
			a.add("user", "Verify the proposed change.")
			apply := func(typ, data string) {
				a.apply(event.Event{SessionID: sess.ID, RunID: "trial", Type: typ, Timestamp: time.Now(), Data: []byte(data)})
			}
			apply(event.ToolStarted, `{"call_id":"test","tool":"go.test"}`)
			for range 30 {
				start = time.Now()
				apply(event.ModelTextDelta, `{"request_id":"trial","text":"Checking the next case. "}`)
				frame()
				stream = append(stream, time.Since(start))
			}
			save("busy")
			if len(a.blocks) != 402 || !isBufferedModelBlock(a.blocks[401]) {
				t.Fatal("expected buffered response")
			}
			start = time.Now()
			apply(event.ModelCompleted, `{"request_id":"trial"}`)
			frame()
			completed := time.Since(start)
			if !a.blocks[401].Completed {
				t.Fatal("incomplete response")
			}
			apply(event.ToolFailed, `{"call_id":"test","tool":"go.test","status":"failed","error":"Expected 2, got 1"}`)
			a.busy = false
			a.status = "failed"
			frame()
			if a.blocks[len(a.blocks)-1].Kind != "error" {
				t.Fatal("missing tool failure")
			}
			time.Sleep(250 * time.Millisecond)
			frame()
			save("failed")
			_, rss := processSample(t)
			slices.Sort(scroll)
			slices.Sort(stream)
			t.Logf("width=%d startup_us=%d idle_pct=%.2f peak_kib=%d scroll50_us=%d scroll95_us=%d stream50_us=%d stream95_us=%d complete_us=%d", size.X, first.Microseconds(), cpu, rss, scroll[14].Microseconds(), scroll[28].Microseconds(), stream[14].Microseconds(), stream[28].Microseconds(), completed.Microseconds())
		})
	}
}
