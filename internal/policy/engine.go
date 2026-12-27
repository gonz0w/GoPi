package policy

import (
	"path/filepath"
	"regexp"
	"strings"

	"forge/internal/ferr"
	"forge/internal/fsx"
	"forge/internal/tool"
)

var commandToken = regexp.MustCompile(`[A-Za-z0-9_./-]+`)

func (e *Engine) Evaluate(req Request) Decision {
	p, ok := e.policies[req.Policy]
	if !ok {
		return Decision{Allowed: false, Reason: missingPolicyReason(req.Policy)}
	}
	if denied, pattern := matchesAny(p.Tools.Deny, req.ToolID); denied {
		return Decision{Allowed: false, Reason: "tool denied by " + pattern}
	}
	if ok, _ := matchesAny(p.Tools.Allow, req.ToolID); !ok {
		return Decision{Allowed: false, Reason: "tool not in allow list"}
	}
	return Decision{Allowed: true}
}

func (e *Engine) CheckPath(policyName, path, op string) error {
	p, ok := e.policies[policyName]
	if !ok {
		return ferr.Policy("filesystem", missingPolicyReason(policyName))
	}
	var patterns []string
	switch op {
	case "write":
		patterns = p.Filesystem.Write
	default:
		patterns = p.Filesystem.Read
	}
	if len(patterns) == 0 {
		return ferr.Policy("filesystem", op+" denied for "+path)
	}
	clean, err := fsx.AbsJoin(e.workspace, path)
	if err != nil {
		return ferr.Policy("filesystem", err.Error())
	}
	for _, pat := range patterns {
		if matchPath(e.workspace, pat, clean) {
			return nil
		}
	}
	return ferr.Policy("filesystem", op+" denied for "+path)
}

func (e *Engine) CheckCommand(policyName, cmd string) error {
	p, ok := e.policies[policyName]
	if !ok {
		return ferr.Policy("command", missingPolicyReason(policyName))
	}
	fields := commandToken.FindAllString(cmd, -1)
	if len(fields) == 0 {
		return ferr.Policy("command", "empty command")
	}
	for _, tok := range fields {
		base := filepath.Base(tok)
		for _, d := range p.Commands.Deny {
			if tok == d || base == d {
				return ferr.Policy("command", "command denied: "+d)
			}
		}
	}
	return nil
}

func (e *Engine) CheckNetwork(policyName, host string) error {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return ferr.Policy("network", "empty host")
	}
	p, ok := e.policies[policyName]
	if !ok {
		return ferr.Policy("network", "network denied: missing or unknown policy "+policyName)
	}
	if strings.EqualFold(strings.TrimSpace(p.Network.Default), "allow") {
		return nil
	}
	for _, allowed := range p.Network.Allow {
		allowed = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(allowed), "."))
		if allowed == host {
			return nil
		}
		if strings.HasPrefix(allowed, "*.") {
			base := strings.TrimPrefix(allowed, "*.")
			if base != "" && host != base && strings.HasSuffix(host, "."+base) {
				return nil
			}
		}
	}
	return ferr.Policy("network", "network denied for "+host)
}

func (e *Engine) defaultPath(path string) error {
	clean, err := fsx.AbsJoin(e.workspace, path)
	if err != nil {
		return ferr.Policy("filesystem", err.Error())
	}
	if !fsx.Within(e.workspace, clean) {
		return ferr.Policy("filesystem", "path outside workspace: "+path)
	}
	return nil
}

func denyDangerous(cmd string) error {
	for _, d := range []string{"sudo", "mount", "shutdown", "reboot"} {
		for _, tok := range commandToken.FindAllString(cmd, -1) {
			if tok == d || filepath.Base(tok) == d {
				return ferr.Policy("command", "command denied: "+d)
			}
		}
	}
	return nil
}

func missingPolicyReason(name string) string {
	if strings.TrimSpace(name) == "" {
		return "missing policy"
	}
	return "unknown policy " + name
}

func matchesAny(patterns []string, name string) (bool, string) {
	for _, p := range patterns {
		if tool.Match(p, name) {
			return true, p
		}
	}
	return false, ""
}

func matchPath(workspace, pattern, path string) bool {
	pattern = strings.ReplaceAll(pattern, "workspace", workspace)
	pattern = filepath.Clean(pattern)
	if strings.HasSuffix(pattern, string(filepath.Separator)+"**") || strings.HasSuffix(pattern, "/**") {
		base := strings.TrimSuffix(strings.TrimSuffix(pattern, "**"), string(filepath.Separator))
		base = strings.TrimSuffix(base, string(filepath.Separator))
		return fsx.Within(base, path)
	}
	ok, err := filepath.Match(pattern, path)
	return err == nil && ok
}
