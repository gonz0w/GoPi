package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestFinishApplicationPropagatesCloseErrors(t *testing.T) {
	tests := []struct {
		name       string
		runErr     error
		runtimeErr error
		loggingErr error
		wantOutput string
	}{
		{
			name:       "runtime close failure changes successful run to failure",
			runtimeErr: errors.New("runtime close failed"),
			wantOutput: "runtime close failed\n",
		},
		{
			name:       "log close failure changes successful run to failure",
			loggingErr: errors.New("log close failed"),
			wantOutput: "log close failed\n",
		},
		{
			name:       "close failures join run failure",
			runErr:     errors.New("GUI run failed"),
			runtimeErr: errors.New("runtime close failed"),
			loggingErr: errors.New("log close failed"),
			wantOutput: "GUI run failed\nruntime close failed\nlog close failed\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			closeCalls := 0
			logCloseCalls := 0
			var closeOrder []string
			closeRuntime := sync.OnceValue(func() error {
				closeCalls++
				closeOrder = append(closeOrder, "runtime")
				return tt.runtimeErr
			})
			closeLogging := sync.OnceValue(func() error {
				logCloseCalls++
				closeOrder = append(closeOrder, "logging")
				return tt.loggingErr
			})
			output := captureStderr(t, func() {
				if code := finishApplication(tt.runErr, closeRuntime, closeLogging); code != 1 {
					t.Errorf("finishApplication() code = %d, want 1", code)
				}
			})
			if closeCalls != 1 {
				t.Errorf("runtime close calls = %d, want 1", closeCalls)
			}
			if logCloseCalls != 1 {
				t.Errorf("log close calls = %d, want 1", logCloseCalls)
			}
			if got := strings.Join(closeOrder, ","); got != "runtime,logging" {
				t.Errorf("close order = %q, want runtime,logging", got)
			}
			if output != tt.wantOutput {
				t.Errorf("finishApplication() stderr = %q, want %q", output, tt.wantOutput)
			}
		})
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = original }()

	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestLaunchWorkspace(t *testing.T) {
	if got := launchWorkspace("/original", "", []string{"--workspace", "/chosen folder"}); got != "/chosen folder" {
		t.Fatal(got)
	}
	for _, args := range [][]string{nil, {"--workspace", "relative"}, {"--workspace", "/other", "extra"}} {
		if got := launchWorkspace("/original", "", args); got != "/original" {
			t.Fatal(got)
		}
	}
}
