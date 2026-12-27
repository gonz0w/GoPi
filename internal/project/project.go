package project

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forge/internal/ferr"
	"forge/internal/id"
	"gopkg.in/yaml.v3"
)

const (
	Marker         = "project.yaml"
	CurrentVersion = 1
)

type Meta struct {
	Version int    `yaml:"version"`
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Created string `yaml:"created"`
}

type markerMeta struct {
	Version *int    `yaml:"version"`
	ID      *string `yaml:"id"`
	Name    *string `yaml:"name"`
	Created *string `yaml:"created"`
}

func Dir(root string) string {
	return filepath.Join(canonicalRoot(root), ".forge")
}

func Initialized(root string) bool {
	_, err := LoadMeta(root)
	return err == nil
}

func Init(root string) error {
	dir := Dir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if _, err := LoadMeta(root); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}

	meta := Meta{
		Version: CurrentVersion,
		ID:      id.NewLong(),
		Name:    filepath.Base(canonicalRoot(root)),
		Created: time.Now().UTC().Format(time.RFC3339),
	}
	return writeMeta(root, meta)
}

func RequireWrite(root string) error {
	if _, err := LoadMeta(root); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return ferr.Config("project", "invalid project marker: "+err.Error())
	}
	return ferr.Config("project", "not initialized; run /init in this directory")
}

func LoadMeta(root string) (Meta, error) {
	path := filepath.Join(Dir(root), Marker)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Meta{}, err
	}

	meta, legacy, err := decodeMeta(raw)
	if err != nil {
		return Meta{}, fmt.Errorf("%s: %w", path, err)
	}
	if legacy {
		if err := writeMeta(root, meta); err != nil {
			return Meta{}, err
		}
	}
	return meta, nil
}

func decodeMeta(raw []byte) (Meta, bool, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)

	var marker markerMeta
	if err := dec.Decode(&marker); err != nil {
		if err == io.EOF {
			return Meta{}, false, fmt.Errorf("empty marker")
		}
		return Meta{}, false, fmt.Errorf("invalid YAML: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return Meta{}, false, fmt.Errorf("multiple YAML documents")
		}
		return Meta{}, false, fmt.Errorf("invalid YAML: %w", err)
	}

	if marker.Name == nil || marker.Created == nil {
		return Meta{}, false, fmt.Errorf("name and created are required")
	}
	meta := Meta{Name: *marker.Name, Created: *marker.Created}

	legacy := marker.Version == nil && marker.ID == nil
	if !legacy {
		if marker.Version == nil || marker.ID == nil {
			return Meta{}, false, fmt.Errorf("version and id must both be present")
		}
		meta.Version = *marker.Version
		meta.ID = *marker.ID
	} else {
		meta.Version = CurrentVersion
		meta.ID = id.NewLong()
	}

	if err := validateMeta(meta); err != nil {
		return Meta{}, false, err
	}
	return meta, legacy, nil
}

func validateMeta(meta Meta) error {
	if meta.Version != CurrentVersion {
		return fmt.Errorf("unsupported version %d", meta.Version)
	}
	decodedID, err := hex.DecodeString(meta.ID)
	if err != nil || len(decodedID) != 8 {
		return fmt.Errorf("id must be a 16-character hexadecimal value")
	}
	if strings.TrimSpace(meta.Name) == "" {
		return fmt.Errorf("name must not be empty")
	}
	if _, err := time.Parse(time.RFC3339, meta.Created); err != nil {
		return fmt.Errorf("created must be an RFC3339 timestamp: %w", err)
	}
	return nil
}

func writeMeta(root string, meta Meta) error {
	if err := validateMeta(meta); err != nil {
		return err
	}
	raw, err := yaml.Marshal(meta)
	if err != nil {
		return err
	}

	dir := Dir(root)
	tmp, err := os.CreateTemp(dir, ".project.yaml-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, Marker)); err != nil {
		return err
	}
	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return nil
}

func canonicalRoot(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = filepath.Clean(root)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}
