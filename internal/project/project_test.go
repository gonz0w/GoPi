package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInitAndRequire(t *testing.T) {
	dir := t.TempDir()
	if Initialized(dir) {
		t.Fatal("fresh directory reported as initialized")
	}
	if err := RequireWrite(dir); err == nil {
		t.Fatal("RequireWrite accepted an uninitialized directory")
	}

	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	if !Initialized(dir) {
		t.Fatal("initialized project was not recognized")
	}
	if err := RequireWrite(dir); err != nil {
		t.Fatal(err)
	}

	meta, err := LoadMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Version != CurrentVersion {
		t.Fatalf("version = %d, want %d", meta.Version, CurrentVersion)
	}
	if len(meta.ID) != 16 {
		t.Fatalf("ID %q is not a long generated ID", meta.ID)
	}
	if meta.Name != filepath.Base(dir) {
		t.Fatalf("name = %q, want %q", meta.Name, filepath.Base(dir))
	}
	if _, err := time.Parse(time.RFC3339, meta.Created); err != nil {
		t.Fatalf("created = %q: %v", meta.Created, err)
	}
}

func TestLoadMetaUpgradesLegacyMarker(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, ".forge", Marker)
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := "name: existing-project\ncreated: 2025-01-02T03:04:05Z\n"
	if err := os.WriteFile(marker, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	meta, err := LoadMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Version != CurrentVersion || len(meta.ID) != 16 {
		t.Fatalf("legacy marker was not versioned: %+v", meta)
	}
	if meta.Name != "existing-project" || meta.Created != "2025-01-02T03:04:05Z" {
		t.Fatalf("legacy metadata changed during upgrade: %+v", meta)
	}

	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "version: 1\n") || !strings.Contains(string(raw), "id: ") {
		t.Fatalf("upgraded marker is missing identity fields:\n%s", raw)
	}
	again, err := LoadMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again != meta {
		t.Fatalf("metadata changed after upgrade: first=%+v again=%+v", meta, again)
	}
}

func TestMalformedMarkersAreRejected(t *testing.T) {
	tests := map[string]string{
		"invalid YAML":        "version: [\n",
		"unknown field":       "name: test\ncreated: 2025-01-02T03:04:05Z\nother: true\n",
		"partial identity":    "version: 1\nname: test\ncreated: 2025-01-02T03:04:05Z\n",
		"unsupported version": "version: 2\nid: 0123456789abcdef\nname: test\ncreated: 2025-01-02T03:04:05Z\n",
		"invalid ID":          "version: 1\nid: not-an-id\nname: test\ncreated: 2025-01-02T03:04:05Z\n",
		"missing name":        "created: 2025-01-02T03:04:05Z\n",
		"invalid created":     "version: 1\nid: 0123456789abcdef\nname: test\ncreated: yesterday\n",
		"multiple documents":  "name: test\ncreated: 2025-01-02T03:04:05Z\n---\nname: other\ncreated: 2025-01-02T03:04:05Z\n",
	}

	for name, contents := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, ".forge", Marker)
			if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(marker, []byte(contents), 0o644); err != nil {
				t.Fatal(err)
			}

			if _, err := LoadMeta(dir); err == nil {
				t.Fatal("LoadMeta accepted malformed marker")
			}
			if Initialized(dir) {
				t.Fatal("Initialized accepted malformed marker")
			}
			if err := RequireWrite(dir); err == nil {
				t.Fatal("RequireWrite accepted malformed marker")
			}
			if err := Init(dir); err == nil {
				t.Fatal("Init replaced malformed marker")
			}
			raw, err := os.ReadFile(marker)
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != contents {
				t.Fatal("malformed marker was modified")
			}
		})
	}
}

func TestIdentityStableAcrossRepeatedCalls(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	first, err := LoadMeta(dir)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		if err := Init(filepath.Join(dir, ".")); err != nil {
			t.Fatal(err)
		}
		meta, err := LoadMeta(dir)
		if err != nil {
			t.Fatal(err)
		}
		if meta != first {
			t.Fatalf("metadata changed on call %d: first=%+v current=%+v", i+1, first, meta)
		}
	}
}
