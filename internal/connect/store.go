package connect

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

type Connection struct {
	ID       string            `yaml:"-"`
	Provider string            `yaml:"provider"`
	Auth     string            `yaml:"auth"`
	BaseURL  string            `yaml:"base_url"`
	Model    string            `yaml:"model"`
	Headers  map[string]string `yaml:"headers,omitempty"`
}

type File struct {
	Active      string                `yaml:"active"`
	ActiveModel string                `yaml:"active_model"`
	Connections map[string]Connection `yaml:"connections"`
}

type secretsFile struct {
	Connections map[string]string `yaml:"connections"`
}

type Store struct {
	mu      sync.Mutex
	path    string
	secrets string
	file    File
	keys    map[string]string
}

func OpenStore(dir string) (*Store, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, ".forge")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		path:    filepath.Join(dir, "connections.yaml"),
		secrets: filepath.Join(dir, "secrets.yaml"),
		file:    File{Connections: map[string]Connection{}},
		keys:    map[string]string{},
	}
	if raw, err := os.ReadFile(s.path); err == nil {
		if err := yaml.Unmarshal(raw, &s.file); err != nil {
			return nil, fmt.Errorf("parse %s: %w", s.path, err)
		}
		if s.file.Connections == nil {
			s.file.Connections = map[string]Connection{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if raw, err := os.ReadFile(s.secrets); err == nil {
		var sec secretsFile
		if err := yaml.Unmarshal(raw, &sec); err != nil {
			return nil, fmt.Errorf("parse %s: %w", s.secrets, err)
		}
		if sec.Connections != nil {
			s.keys = sec.Connections
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *Store) List() []Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Connection, 0, len(s.file.Connections))
	for id, c := range s.file.Connections {
		c.ID = id
		out = append(out, c)
	}
	return out
}

func (s *Store) Get(id string) (Connection, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.file.Connections[id]
	if !ok {
		return Connection{}, "", false
	}
	c.ID = id
	return c, s.keys[id], true
}

func (s *Store) Active() (Connection, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.file.Active
	if id == "" {
		return Connection{}, "", false
	}
	c, ok := s.file.Connections[id]
	if !ok {
		return Connection{}, "", false
	}
	c.ID = id
	if s.file.ActiveModel != "" {
		c.Model = s.file.ActiveModel
	}
	return c, s.keys[id], true
}

func (s *Store) Save(c Connection, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.ID == "" {
		c.ID = c.Provider
	}
	if s.file.Connections == nil {
		s.file.Connections = map[string]Connection{}
	}
	id := c.ID
	c.ID = ""
	s.file.Connections[id] = c
	s.file.Active = id
	s.file.ActiveModel = c.Model
	if secret != "" {
		s.keys[id] = secret
	}
	return s.flush()
}

func (s *Store) SetActive(id, modelID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file.Active = id
	if modelID != "" {
		s.file.ActiveModel = modelID
		if c, ok := s.file.Connections[id]; ok {
			c.Model = modelID
			s.file.Connections[id] = c
		}
	}
	return s.flush()
}

func (s *Store) flush() error {
	raw, err := yaml.Marshal(s.file)
	if err != nil {
		return err
	}
	if err := atomicWriteSecure(s.path, raw); err != nil {
		return err
	}
	sec, err := yaml.Marshal(secretsFile{Connections: s.keys})
	if err != nil {
		return err
	}
	return atomicWriteSecure(s.secrets, sec)
}

func atomicWriteSecure(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".forge-secret-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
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
	return os.Rename(tmpPath, path)
}
