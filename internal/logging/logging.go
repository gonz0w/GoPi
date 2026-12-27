package logging

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/config"
	"forge/internal/event"
)

func Configure(cfg config.LogConfig, overrideLevel string) (func() error, error) {
	levelName := cfg.Level
	if overrideLevel != "" {
		levelName = overrideLevel
	}
	level, err := parseLevel(levelName)
	if err != nil {
		return nil, err
	}

	var writer io.Writer = os.Stderr
	cleanup := func() error { return nil }
	switch cfg.Output {
	case "", "stderr":
	case "stdout":
		writer = os.Stdout
	case "file":
		path := expandHome(cfg.Path)
		if path == "" {
			return nil, fmt.Errorf("log.path is required when log.output is file")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create log directory: %w", err)
		}
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open log file: %w", err)
		}
		writer = file
		cleanup = file.Close
	default:
		return nil, fmt.Errorf("unsupported log.output %q", cfg.Output)
	}

	redacted := map[string]bool{}
	for _, key := range cfg.RedactKeys {
		redacted[strings.ToLower(key)] = true
	}
	timestamps := cfg.Timestamps == nil || *cfg.Timestamps
	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: cfg.Source,
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if !timestamps && attr.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return attr
		},
	}
	var handler slog.Handler
	switch cfg.Format {
	case "", "text":
		handler = slog.NewTextHandler(writer, opts)
	case "json":
		handler = slog.NewJSONHandler(writer, opts)
	default:
		_ = cleanup()
		return nil, fmt.Errorf("unsupported log.format %q", cfg.Format)
	}
	handler = &sanitizingHandler{next: handler, redacted: redacted}
	slog.SetDefault(slog.New(handler))
	return cleanup, nil
}

type sanitizingHandler struct {
	next     slog.Handler
	redacted map[string]bool
}

func (h *sanitizingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *sanitizingHandler) Handle(ctx context.Context, record slog.Record) error {
	clean := slog.NewRecord(record.Time, record.Level, event.SanitizeText(record.Message), record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		clean.AddAttrs(h.sanitizeAttr(attr))
		return true
	})
	return h.next.Handle(ctx, clean)
}

func (h *sanitizingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		clean[i] = h.sanitizeAttr(attr)
	}
	return &sanitizingHandler{next: h.next.WithAttrs(clean), redacted: h.redacted}
}

func (h *sanitizingHandler) WithGroup(name string) slog.Handler {
	return &sanitizingHandler{next: h.next.WithGroup(event.StripTerminalControls(name)), redacted: h.redacted}
}

func (h *sanitizingHandler) sanitizeAttr(attr slog.Attr) slog.Attr {
	key := event.StripTerminalControls(attr.Key)
	if h.redacted[strings.ToLower(attr.Key)] || event.IsSensitiveKey(attr.Key) {
		return slog.String(key, "***")
	}
	value := attr.Value.Resolve()
	switch value.Kind() {
	case slog.KindString:
		return slog.String(key, event.SanitizeField(attr.Key, value.String()))
	case slog.KindGroup:
		group := value.Group()
		for i := range group {
			group[i] = h.sanitizeAttr(group[i])
		}
		return slog.GroupAttrs(key, group...)
	case slog.KindAny:
		return slog.Any(key, sanitizeAny(attr.Key, value.Any()))
	default:
		return slog.Attr{Key: key, Value: value}
	}
}

func sanitizeAny(key string, value any) any {
	if err, ok := value.(error); ok {
		return event.SanitizeField(key, err.Error())
	}
	data, err := json.Marshal(value)
	if err != nil {
		return event.SanitizeField(key, fmt.Sprint(value))
	}
	data = event.SanitizeData(data)
	var clean any
	if err := json.Unmarshal(data, &clean); err != nil {
		return "[redacted: log value could not be sanitized]"
	}
	return clean
}

func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(value) {
	case "", "warn", "warning":
		return slog.LevelWarn, nil
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unsupported log.level %q", value)
	}
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

// Enabled is a small seam for tests and callers that need to avoid expensive
// debug attributes when debug logging is disabled.
func Enabled(ctx context.Context, level slog.Level) bool {
	return slog.Default().Enabled(ctx, level)
}
