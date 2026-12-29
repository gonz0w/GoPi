package codevium

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"testing"
	"time"

	"forge/internal/model"
)

func TestColdProcess(t *testing.T) {
	if os.Getenv("FORGE_TEST_COLD_CHILD") == "1" {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		defer signal.Stop(stop)
		fmt.Println("MTPLX is ready.")
		listener, err := net.Listen("tcp4", os.Getenv("FORGE_TEST_ADDR"))
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		select {
		case <-stop:
		case <-time.After(10 * time.Second):
			t.Fatal("no stop")
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr := listener.Addr().(*net.TCPAddr)
	m := &coldModel{port: uint16(addr.Port)}
	if _, err := m.Stream(t.Context(), model.Request{}); !errors.Is(err, coldServerError) || m.cmd != nil {
		t.Fatal("accepted occupied port")
	}
	listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	defer m.stop()
	for range 2 {
		cmd := exec.Command(exe, "-test.run=^TestColdProcess$")
		cmd.Env = append(os.Environ(), "FORGE_TEST_COLD_CHILD=1", "FORGE_TEST_ADDR="+addr.String())
		if err := m.start(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		if err := m.stop(); err != nil || !cmd.ProcessState.Success() {
			t.Fatal("child not reaped", err)
		}
	}
}

// One owned process per Stream, including a pre-claim repair. The normal
// loopback client and the worker still process all inference events.
type coldModel struct {
	model.Model
	port uint16
	cmd  *exec.Cmd
	done chan error
}

var coldServerError = errors.New("cold model lifecycle unverified")

func (m *coldModel) Stream(ctx context.Context, req model.Request) (<-chan model.ModelEvent, error) {
	if m.cmd != nil || ctx.Err() != nil {
		return nil, coldServerError
	}
	port := strconv.Itoa(int(m.port))
	// Refuse to send a prompt to an existing listener.
	probe, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil || probe.Close() != nil {
		return nil, coldServerError
	}
	cmd := exec.Command(os.Getenv("FORGE_COLD_MTPLX"), "serve",
		"--host", "127.0.0.1", "--port", port, "--model", os.Getenv("FORGE_COLD_MODEL_DIR"),
		"--profile", "stable", "--generation-mode", "ar", "--reasoning", "off",
		"--context-window", "8192", "--ssd-session-cache", "off", "--memory-limit", "56G")
	cmd.Dir = os.TempDir()
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "TMPDIR=" + cmd.Dir,
		"HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "PYTHONUNBUFFERED=1"}
	startup, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := m.start(startup, cmd); err != nil {
		return nil, err
	}
	return m.Model.Stream(ctx, req)
}

func (m *coldModel) start(ctx context.Context, cmd *exec.Cmd) error {
	output, err := cmd.StdoutPipe()
	if err != nil {
		return coldServerError
	}
	cmd.Stderr = cmd.Stdout
	if cmd.Start() != nil {
		return coldServerError
	}
	m.cmd = cmd
	done := make(chan error, 1)
	m.done = done
	ready := make(chan struct{})
	go func() {
		scan := bufio.NewScanner(output)
		for scan.Scan() {
			if scan.Text() == "MTPLX is ready." {
				close(ready)
				break
			}
		}
		// Drain diagnostics privately. No server or model output enters test logs.
		_, _ = io.Copy(io.Discard, output)
		done <- cmd.Wait()
	}()
	// MTPLX announces model readiness before its HTTP socket opens.
	select {
	case <-ready:
	case <-done:
		m.cmd = nil
		return coldServerError
	case <-ctx.Done():
		return coldServerError
	}
	addr := "127.0.0.1:" + strconv.Itoa(int(m.port))
	for {
		select {
		case <-done:
			m.cmd = nil
			return coldServerError
		case <-ctx.Done():
			return coldServerError
		case <-time.After(100 * time.Millisecond):
			conn, err := net.DialTimeout("tcp4", addr, time.Second)
			if err == nil {
				conn.Close()
				return nil
			}
		}
	}
}

func (m *coldModel) stop() error {
	if m.cmd == nil {
		return nil
	}
	cmd := m.cmd
	m.cmd = nil
	err := cmd.Process.Signal(os.Interrupt)
	select {
	case exit := <-m.done:
		if err == nil && exit == nil {
			return nil
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-m.done
	}
	return coldServerError
}
