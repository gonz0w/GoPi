package logging

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/config"
)

func TestConfigureJSONFileAndRedaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "forge.log")
	timestamps := false
	closeLog, err := Configure(config.LogConfig{
		Level: "info", Format: "json", Output: "file", Path: path,
		Timestamps: &timestamps, RedactKeys: []string{"token"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	slog.Info("connected", "token", "secret-value", "provider", "test")
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "secret-value") || !strings.Contains(text, `"token":"***"`) {
		t.Fatalf("log was not redacted: %s", text)
	}
	if strings.Contains(text, `"time"`) {
		t.Fatalf("timestamp was not disabled: %s", text)
	}
}

func TestConfigureRedactsNestedAndFreeTextSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "forge.log")
	timestamps := false
	closeLog, err := Configure(config.LogConfig{
		Level: "info", Format: "json", Output: "file", Path: path,
		Timestamps: &timestamps,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	slog.Info("provider failed: Authorization: Bearer message-secret",
		"response", "API_KEY=response-secret\n\x1b]0;unsafe title\x07details",
		"provider", map[string]any{
			"nested": map[string]any{"access_token": "nested-secret"},
			"stderr": "Password=stderr-secret",
		},
		slog.Group("request", "client-secret", "group-secret"),
	)
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{"message-secret", "response-secret", "nested-secret", "stderr-secret", "group-secret", "unsafe title", "\x1b"} {
		if strings.Contains(text, secret) {
			t.Fatalf("log contains %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, "provider failed") || !strings.Contains(text, "details") {
		t.Fatalf("useful diagnostics were removed: %s", text)
	}
}
