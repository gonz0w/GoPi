package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"forge/internal/config"
	"forge/internal/gui"
	"forge/internal/logging"
	"forge/internal/runtime"
)

func main() {
	os.Exit(run())
}

func launchWorkspace(ws, home string, args []string) string {
	if len(args) == 2 && args[0] == "--workspace" && filepath.IsAbs(args[1]) {
		return args[1]
	}
	if home != "" && ws == "/" {
		if docs := filepath.Join(home, "Documents"); dirExists(docs) {
			return docs
		}
	}
	return ws
}

func run() int {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	ws := launchWorkspace(cwd, home, os.Args[1:])
	cfg, err := config.Load(config.LoadOptions{Workspace: ws})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	closeLog, err := logging.Configure(cfg.Log, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	closeLogging := sync.OnceValue(closeLog)
	for _, diagnostic := range cfg.Diagnostics {
		slog.Warn("configuration warning", "detail", diagnostic)
	}
	rt, err := runtime.New(cfg)
	if err != nil {
		return finishApplication(err, nil, closeLogging)
	}
	closeRuntime := sync.OnceValue(rt.Close)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sess, err := rt.NewSession(ctx, "default")
	if err != nil {
		return finishApplication(err, closeRuntime, closeLogging)
	}
	gui.Run(ctx, rt, sess, "default", func(result gui.ExitResult) {
		stop()
		code := finishApplication(result.Err, closeRuntime, closeLogging)
		if code == 0 && result.Restart() != nil {
			fmt.Fprintln(os.Stderr, "Cannot reopen project")
			code = 1
		}
		os.Exit(code)
	})
	return finishApplication(nil, closeRuntime, closeLogging)
}

func finishApplication(runErr error, closeRuntime, closeLogging func() error) int {
	var runtimeErr error
	if closeRuntime != nil {
		runtimeErr = closeRuntime()
	}
	var loggingErr error
	if closeLogging != nil {
		loggingErr = closeLogging()
	}
	err := errors.Join(runErr, runtimeErr, loggingErr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
