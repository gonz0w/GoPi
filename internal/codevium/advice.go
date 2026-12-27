package codevium

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forge/internal/event"
	"forge/internal/model"
	"forge/internal/provider/openai"
	"gopkg.in/yaml.v3"
)

type approval struct {
	Task      string `yaml:"task"`
	Endpoint  string `yaml:"endpoint"`
	Model     string `yaml:"model"`
	Topic     string `yaml:"topic"`
	MaxTokens int    `yaml:"max_tokens"`
	Expires   int64  `yaml:"expires_unix"`
}

type advisor struct {
	policy  approval
	remote  model.Model
	reserve func() error
	used    bool
}

var denied = errors.New("advice unavailable, expired or outside operator approval")

func (a approval) allowed(s Status) bool {
	u, err := url.Parse(a.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if !s.valid() || a.Task != s.Task.ID || a.MaxTokens < 1 || a.MaxTokens > 512 || strings.TrimSpace(a.Model) == "" || len(a.Model) > 128 || time.Now().Unix() >= a.Expires {
		return false
	}
	switch a.Topic {
	case "integer-boundaries", "string-handling", "collection-order", "error-handling", "concurrency":
		return true
	}
	return false
}

func loadAdvisor() (*advisor, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return nil, denied
	}
	dir := filepath.Join(home, ".forge")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, denied
	}
	path := filepath.Join(dir, "codevium-advice.yaml")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 4096 {
		return nil, denied
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, denied
	}
	defer f.Close()
	var a approval
	dec := yaml.NewDecoder(io.LimitReader(f, 4097))
	dec.KnownFields(true)
	if dec.Decode(&a) != nil || dec.Decode(new(any)) != io.EOF || !id.MatchString(a.Task) {
		return nil, denied
	}
	token := os.Getenv("FORGE_ADVICE_TOKEN")
	if token == "" || token == "none" {
		return nil, denied
	}
	reserve := func() error {
		marker, err := os.OpenFile(filepath.Join(dir, "advice-"+a.Task+".used"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return denied
		}
		return marker.Close()
	}
	return &advisor{policy: a, remote: openai.NewDirect(a.Model, a.Endpoint, token), reserve: reserve}, nil
}

// No dynamic task data enters this request. Reserve before dispatch so even a
// lost response cannot spend a second request on the next process invocation.
func (a *advisor) hint(ctx context.Context, s Status) (string, error) {
	if a == nil || a.used || !a.policy.allowed(s) || ctx.Err() != nil {
		return "", denied
	}
	a.used = true
	ctx, cancel := context.WithDeadline(ctx, time.Unix(a.policy.Expires, 0))
	defer cancel()
	if a.reserve != nil && a.reserve() != nil {
		return "", denied
	}
	stream, err := a.remote.Stream(ctx, model.Request{MaxTokens: a.policy.MaxTokens, Messages: []model.Message{
		{Role: "system", Content: "Give a short Go debugging checklist for the named topic. No tools or code."},
		{Role: "user", Content: a.policy.Topic},
	}})
	if err != nil {
		return "", denied
	}
	var b strings.Builder
	for ev := range stream {
		switch ev.Type {
		case model.TextDelta:
			if b.Len()+len(ev.Text) > 4096 {
				return "", denied
			}
			b.WriteString(ev.Text)
		case model.CompletedEvent:
			if ctx.Err() != nil || b.Len() == 0 {
				return "", denied
			}
			return event.SanitizeText(b.String()), nil
		case model.UsageEvent, model.ReasoningDelta:
		default:
			return "", denied
		}
	}
	return "", denied
}
