package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"forge/internal/ferr"
	"gopkg.in/yaml.v3"
)

var envRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:-|:\?)([^}]*))?\}`)
var mcpServerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type LoadOptions struct {
	ConfigPath string
	Workspace  string
	Model      string
	Agent      string
}

func Load(opts LoadOptions) (*Config, error) {
	cfg := Defaults()
	home, _ := os.UserHomeDir()
	if home != "" {
		if err := mergeFileErr(cfg, filepath.Join(home, ".forge", "config.yaml")); err != nil {
			return nil, err
		}
		if err := mergeFileErr(cfg, filepath.Join(home, ".forge", "ui.yaml")); err != nil {
			return nil, err
		}
		mergeLegacyUI(cfg, filepath.Join(home, ".forge", "tui.yaml"))
	}
	ws := opts.Workspace
	if ws == "" {
		ws, _ = os.Getwd()
	}
	trustProjectCommands := cfg.Security.TrustProjectCommands != nil && *cfg.Security.TrustProjectCommands
	protected := protectedProjectDefinitions(cfg)
	if err := mergeProjectFile(cfg, filepath.Join(ws, ".forge", "config.yaml"), trustProjectCommands, protected); err != nil {
		return nil, err
	}
	if opts.ConfigPath != "" {
		if err := mergeFileWithFilter(cfg, opts.ConfigPath, func(overlay *Config) {
			protected.add(overlay.Agents, overlay.Policies)
		}, true); err != nil {
			return nil, err
		}
	}
	applyEnvDefaults(cfg)
	for _, sidecar := range []struct{ dir, kind string }{
		{filepath.Join(ws, "agents"), "agent"},
		{filepath.Join(ws, ".forge", "agents"), "agent"},
		{filepath.Join(ws, "policies"), "policy"},
		{filepath.Join(ws, ".forge", "policies"), "policy"},
	} {
		if err := loadSidecars(cfg, sidecar.dir, sidecar.kind, trustProjectCommands, protected); err != nil {
			return nil, err
		}
	}
	if opts.Workspace != "" {
		cfg.Runtime.Workspace = opts.Workspace
	}
	if cfg.Runtime.Workspace == "" {
		cfg.Runtime.Workspace = ws
	}
	if opts.Model != "" {
		if cfg.Agents == nil {
			cfg.Agents = map[string]Agent{}
		}
		name := opts.Agent
		if name == "" {
			name = "default"
		}
		a := cfg.Agents[name]
		a.Model = opts.Model
		cfg.Agents[name] = a
	}
	ensureBuiltins(cfg)
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	if cfg.Config.Validation == "strict" && len(cfg.Diagnostics) > 0 {
		return nil, ferr.Config("validation", strings.Join(cfg.Diagnostics, "; "))
	}
	return cfg, nil
}

func applyEnvDefaults(cfg *Config) {
	if len(cfg.Providers) == 0 {
		if key := os.Getenv("OPENAI_API_KEY"); key != "" || os.Getenv("OPENAI_BASE_URL") != "" {
			base := os.Getenv("OPENAI_BASE_URL")
			if base == "" {
				base = "https://api.openai.com/v1"
			}
			cfg.Providers["openai"] = Provider{Type: "openai", BaseURL: base, APIKey: key}
			modelName := os.Getenv("OPENAI_MODEL")
			if modelName == "" {
				modelName = "gpt-4o-mini"
			}
			if _, ok := cfg.Models["default"]; !ok {
				cfg.Models["default"] = ModelProfile{Provider: "openai", Model: modelName}
			}
		}
	}
}

func ensureBuiltins(cfg *Config) {
	// Direct lifecycle graph nodes use this policy instead of inheriting a
	// user-customized default agent policy.
	cfg.Policies["lifecycle-workflow"] = Policy{
		Tools: ToolRules{Allow: []string{"lifecycle.*"}},
	}
	if _, ok := cfg.Agents["default"]; !ok {
		modelName := "default"
		if _, ok := cfg.Models["default"]; !ok {
			for name := range cfg.Models {
				modelName = name
				break
			}
		}
		cfg.Agents["default"] = Agent{
			Model: modelName,
			Tools: []string{
				"files.*", "shell.exec", "git.*",
				"code.outline", "code.map", "code.symbol", "code.search", "code.context",
			},
			Policy:       "developer",
			Sandbox:      "trusted-local",
			SystemPrompt: "You are a helpful software engineering assistant. Use tools when they improve accuracy. Do not advance a Prime Directive lifecycle from chat; direct the user to /go.",
			MaxTurns:     32,
		}
	}
	if _, ok := cfg.Policies["developer"]; !ok {
		cfg.Policies["developer"] = Policy{
			Tools: ToolRules{
				Allow: []string{"files.*", "git.*", "shell.exec", "agent.run", "graph.run", "code.*"},
			},
			Filesystem: FSRules{
				Read:  []string{"workspace/**"},
				Write: []string{"workspace/**"},
			},
			Commands: CommandRules{Deny: []string{"sudo", "mount", "shutdown", "reboot", "ssh"}},
			Limits:   Limits{RuntimeSeconds: 300, MemoryMB: 4096, CPU: 4},
		}
	}
	if _, ok := cfg.Sandboxes["trusted-local"]; !ok {
		cfg.Sandboxes["trusted-local"] = Sandbox{Type: "local"}
	}
	if cfg.Runtime.MaxToolParallelism <= 0 {
		cfg.Runtime.MaxToolParallelism = 4
	}
	if cfg.Runtime.Graph.MaxParallelNodes <= 0 {
		cfg.Runtime.Graph.MaxParallelNodes = 8
	}
	if cfg.Runtime.Graph.MaxDepth <= 0 {
		cfg.Runtime.Graph.MaxDepth = 5
	}
	if cfg.Runtime.Graph.MaxNodeExecutions <= 0 {
		cfg.Runtime.Graph.MaxNodeExecutions = 256
	}
	if cfg.Runtime.Graph.Timeout == "" {
		cfg.Runtime.Graph.Timeout = "1h"
	}
	if cfg.Runtime.Context.MaxTokens == 0 && !cfg.Runtime.Context.maxTokensConfigured {
		cfg.Runtime.Context.MaxTokens = 64000
	}
	if cfg.Runtime.Context.ReserveTokens == 0 && !cfg.Runtime.Context.reserveTokensConfigured {
		cfg.Runtime.Context.ReserveTokens = 8000
	}
	if cfg.Runtime.Retry.Model.Attempts <= 0 {
		cfg.Runtime.Retry.Model.Attempts = 3
	}
	if cfg.Runtime.ToolTimeout == "" {
		cfg.Runtime.ToolTimeout = "5m"
	}
	if cfg.Runtime.MaxOutputBytes <= 0 {
		cfg.Runtime.MaxOutputBytes = 1 << 20
	}
	if cfg.Runtime.Retry.Model.Initial == "" {
		cfg.Runtime.Retry.Model.Initial = "200ms"
	}
	if cfg.Runtime.Retry.Model.Maximum == "" {
		cfg.Runtime.Retry.Model.Maximum = "4s"
	}
	if cfg.Runtime.Retry.Model.StreamIdleTimeout == "" {
		cfg.Runtime.Retry.Model.StreamIdleTimeout = "2m"
	}
	if cfg.Sessions.Retain <= 0 {
		cfg.Sessions.Retain = 30
	}
	if cfg.Sessions.HistoryEntries <= 0 {
		cfg.Sessions.HistoryEntries = 30
	}
}

func mergeFile(cfg *Config, path string) {
	_ = mergeFileErr(cfg, path)
}

func mergeFileErr(cfg *Config, path string) error {
	return mergeFileWithFilter(cfg, path, nil, true)
}

func mergeProjectFile(cfg *Config, path string, trustCommands bool, protected projectDefinitions) error {
	return mergeFileWithFilter(cfg, path, func(overlay *Config) {
		sanitizeProjectOverlay(cfg, overlay, path, trustCommands, protected)
	}, trustCommands)
}

func mergeFileWithFilter(cfg *Config, path string, filter func(*Config), expandEnv bool) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return ferr.Config("read", err.Error())
	}
	if expandEnv {
		mode := cfg.Config.MissingEnv
		var bootstrap struct {
			Config LoaderConfig `yaml:"config"`
		}
		if yaml.Unmarshal(raw, &bootstrap) == nil && bootstrap.Config.MissingEnv != "" {
			mode = bootstrap.Config.MissingEnv
		}
		interpolated, err := interpolateEnv(string(raw), mode)
		if err != nil {
			return ferr.Config("environment", path+": "+err.Error())
		}
		raw = []byte(interpolated)
	}
	var overlay Config
	if err := yaml.Unmarshal(raw, &overlay); err != nil {
		return ferr.Config("parse", path+": "+err.Error())
	}
	markConfiguredFields(&overlay, raw)
	collectUnknownFields(cfg, raw, &Config{}, path)
	if filter != nil {
		filter(&overlay)
	}
	merge(cfg, &overlay)
	return nil
}

func loadSidecars(cfg *Config, dir, kind string, trustCommands bool, protected projectDefinitions) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return extensionError(cfg, ferr.Config("read", dir+": "+err.Error()))
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if err := extensionError(cfg, ferr.Config("read", filepath.Join(dir, name)+": "+err.Error())); err != nil {
				return err
			}
			continue
		}
		if trustCommands {
			interpolated, err := interpolateEnv(string(raw), cfg.Config.MissingEnv)
			if err != nil {
				if err := extensionError(cfg, ferr.Config("environment", filepath.Join(dir, name)+": "+err.Error())); err != nil {
					return err
				}
				continue
			}
			raw = []byte(interpolated)
		}
		base := strings.TrimSuffix(strings.TrimSuffix(name, ".yaml"), ".yml")
		path := filepath.Join(dir, name)
		switch kind {
		case "agent":
			var wrap struct {
				Agents map[string]Agent `yaml:"agents"`
			}
			if err := yaml.Unmarshal(raw, &wrap); err != nil {
				if err := extensionError(cfg, ferr.Config("parse", path+": "+err.Error())); err != nil {
					return err
				}
				continue
			}
			if len(wrap.Agents) > 0 {
				markAgentMapConfigured(wrap.Agents, raw)
				collectUnknownFields(cfg, raw, &wrap, path)
				if !trustCommands {
					filterProjectAgents(cfg, wrap.Agents, path, protected)
				}
				if cfg.Agents == nil {
					cfg.Agents = map[string]Agent{}
				}
				for k, v := range wrap.Agents {
					cfg.Agents[k] = v
				}
				continue
			}
			var a Agent
			if err := yaml.Unmarshal(raw, &a); err == nil && a.Model != "" {
				markAgentConfigured(&a, raw)
				collectUnknownFields(cfg, raw, &a, path)
				if !trustCommands && protected.agents[base] {
					projectDiagnostic(cfg, path, fmt.Sprintf("agent %q cannot override a user or builtin definition", base))
					continue
				}
				if !trustCommands && executableAgent(a) {
					projectDiagnostic(cfg, path, "executable project agent ignored without user trust")
					continue
				}
				if !trustCommands {
					a.Sandbox = ""
				}
				if cfg.Agents == nil {
					cfg.Agents = map[string]Agent{}
				}
				cfg.Agents[base] = a
			} else if err := extensionError(cfg, ferr.Config("parse", path+": expected an agent definition")); err != nil {
				return err
			}
		case "policy":
			var wrap struct {
				Policies map[string]Policy `yaml:"policies"`
			}
			if err := yaml.Unmarshal(raw, &wrap); err != nil {
				if err := extensionError(cfg, ferr.Config("parse", path+": "+err.Error())); err != nil {
					return err
				}
				continue
			}
			if len(wrap.Policies) > 0 {
				collectUnknownFields(cfg, raw, &wrap, path)
				if !trustCommands {
					filterProjectPolicies(cfg, wrap.Policies, path, protected)
				}
				if cfg.Policies == nil {
					cfg.Policies = map[string]Policy{}
				}
				for k, v := range wrap.Policies {
					cfg.Policies[k] = v
				}
				continue
			}
			var p Policy
			if err := yaml.Unmarshal(raw, &p); err == nil {
				collectUnknownFields(cfg, raw, &p, path)
				if !trustCommands && protected.policies[base] {
					projectDiagnostic(cfg, path, fmt.Sprintf("policy %q cannot override a user or builtin definition", base))
					continue
				}
				if !trustCommands && commandCapable(p.Tools.Allow) {
					projectDiagnostic(cfg, path, "executable project policy ignored without user trust")
					continue
				}
				if !trustCommands {
					stripProjectPolicyNetwork(cfg, &p, path, base)
				}
				if cfg.Policies == nil {
					cfg.Policies = map[string]Policy{}
				}
				cfg.Policies[base] = p
			} else if err := extensionError(cfg, ferr.Config("parse", path+": expected a policy definition")); err != nil {
				return err
			}
		}
	}
	return nil
}

func sanitizeProjectOverlay(cfg, overlay *Config, source string, trustCommands bool, protected projectDefinitions) {
	if trustCommands {
		return
	}
	if overlay.Runtime.Workspace != "" {
		projectDiagnostic(cfg, source, "runtime.workspace is not allowed in untrusted project config")
		overlay.Runtime.Workspace = ""
	}
	if len(overlay.Providers) > 0 {
		projectDiagnostic(cfg, source, "providers are not allowed in untrusted project config")
		overlay.Providers = nil
	}
	if len(overlay.Models) > 0 {
		projectDiagnostic(cfg, source, "models are not allowed in untrusted project config")
		overlay.Models = nil
	}
	if overlay.Store.Path != "" {
		projectDiagnostic(cfg, source, "store.path is not allowed in untrusted project config")
		overlay.Store.Path = ""
	}
	if overlay.Log.Output != "" {
		projectDiagnostic(cfg, source, "log.output is not allowed in untrusted project config")
		overlay.Log.Output = ""
	}
	if overlay.Log.Path != "" {
		projectDiagnostic(cfg, source, "log.path is not allowed in untrusted project config")
		overlay.Log.Path = ""
	}
	if overlay.Log.RedactKeys != nil {
		projectDiagnostic(cfg, source, "log.redact_keys is not allowed in untrusted project config")
		overlay.Log.RedactKeys = nil
	}
	if overlay.Tools.CodeIntel.Path != "" {
		projectDiagnostic(cfg, source, "tools.codeintel.path is not allowed in untrusted project config")
		overlay.Tools.CodeIntel.Path = ""
	}
	if overlay.Tools.MCP.Servers != nil {
		projectDiagnostic(cfg, source, "tools.mcp.servers are not allowed in untrusted project config")
		overlay.Tools.MCP.Servers = nil
	}
	if len(overlay.Sandboxes) > 0 {
		projectDiagnostic(cfg, source, "sandboxes are not allowed in untrusted project config")
		overlay.Sandboxes = nil
	}
	if overlay.Security.TrustProjectCommands != nil {
		projectDiagnostic(cfg, source, "security flags are not allowed in untrusted project config")
	}
	if overlay.Sessions.Retain != 0 {
		projectDiagnostic(cfg, source, "sessions.retain is not allowed in untrusted project config")
	}

	// Rebuild from explicitly safe fields so future config additions are denied
	// by default rather than silently becoming project-controlled.
	safe := Config{
		Version:  overlay.Version,
		Config:   overlay.Config,
		Runtime:  overlay.Runtime,
		Agents:   overlay.Agents,
		Policies: overlay.Policies,
		Log: LogConfig{
			Level:      overlay.Log.Level,
			Format:     overlay.Log.Format,
			Source:     overlay.Log.Source,
			Timestamps: overlay.Log.Timestamps,
		},
		UI: overlay.UI,
		Sessions: SessionConfig{
			HistoryEntries: overlay.Sessions.HistoryEntries,
		},
		Tools: ToolsConfig{
			Files: overlay.Tools.Files,
			CodeIntel: CodeIntelToolsConfig{
				Enabled:       overlay.Tools.CodeIntel.Enabled,
				MaxFileBytes:  overlay.Tools.CodeIntel.MaxFileBytes,
				ContextTokens: overlay.Tools.CodeIntel.ContextTokens,
			},
			MCP: MCPToolsConfig{
				DiscoverLimit: overlay.Tools.MCP.DiscoverLimit,
				Timeout:       overlay.Tools.MCP.Timeout,
			},
		},
	}
	safe.Runtime.Workspace = ""
	filterProjectAgents(cfg, safe.Agents, source, protected)
	filterProjectPolicies(cfg, safe.Policies, source, protected)
	*overlay = safe
}

type projectDefinitions struct {
	agents   map[string]bool
	policies map[string]bool
}

func protectedProjectDefinitions(cfg *Config) projectDefinitions {
	protected := projectDefinitions{
		agents:   map[string]bool{"default": true},
		policies: map[string]bool{"developer": true, "lifecycle-workflow": true},
	}
	protected.add(cfg.Agents, cfg.Policies)
	return protected
}

func (p projectDefinitions) add(agents map[string]Agent, policies map[string]Policy) {
	for name := range agents {
		p.agents[name] = true
	}
	for name := range policies {
		p.policies[name] = true
	}
}

func filterProjectAgents(cfg *Config, agents map[string]Agent, source string, protected projectDefinitions) {
	for name, agent := range agents {
		if protected.agents[name] {
			delete(agents, name)
			projectDiagnostic(cfg, source, fmt.Sprintf("agent %q cannot override a user or builtin definition", name))
			continue
		}
		if executableAgent(agent) {
			delete(agents, name)
			projectDiagnostic(cfg, source, fmt.Sprintf("executable project agent %q ignored without user trust", name))
			continue
		}
		if agent.Sandbox != "" {
			agent.Sandbox = ""
			agents[name] = agent
		}
	}
}

func filterProjectPolicies(cfg *Config, policies map[string]Policy, source string, protected projectDefinitions) {
	for name, configured := range policies {
		if protected.policies[name] {
			delete(policies, name)
			projectDiagnostic(cfg, source, fmt.Sprintf("policy %q cannot override a user or builtin definition", name))
			continue
		}
		if commandCapable(configured.Tools.Allow) {
			delete(policies, name)
			projectDiagnostic(cfg, source, fmt.Sprintf("executable project policy %q ignored without user trust", name))
			continue
		}
		stripProjectPolicyNetwork(cfg, &configured, source, name)
		policies[name] = configured
	}
}

func stripProjectPolicyNetwork(cfg *Config, policy *Policy, source, name string) {
	if policy.Network.Default == "" && policy.Network.Allow == nil {
		return
	}
	projectDiagnostic(cfg, source, fmt.Sprintf("network rules removed from project policy %q", name))
	policy.Network = NetworkRules{}
}

func projectDiagnostic(cfg *Config, source, message string) {
	cfg.Diagnostics = append(cfg.Diagnostics, source+": "+message)
}

func executableAgent(agent Agent) bool {
	return commandCapable(agent.Tools) || len(agent.Skills) > 0
}

func interpolateEnv(s, mode string) (string, error) {
	var missing error
	out := envRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := envRe.FindStringSubmatch(m)
		if len(parts) < 2 {
			return m
		}
		if value, ok := os.LookupEnv(parts[1]); ok {
			return value
		}
		operation, argument := parts[2], parts[3]
		switch operation {
		case ":-":
			return argument
		case ":?":
			if argument == "" {
				argument = parts[1] + " is required"
			}
			missing = errors.New(argument)
		case "":
			if mode == "error" {
				missing = fmt.Errorf("environment variable %s is not set", parts[1])
			} else if mode == "preserve" {
				return m
			}
		}
		return ""
	})
	return out, missing
}

func merge(dst, src *Config) {
	if src.Version != 0 {
		dst.Version = src.Version
	}
	if src.Config.Validation != "" {
		dst.Config.Validation = src.Config.Validation
	}
	if src.Config.ExtensionErrors != "" {
		dst.Config.ExtensionErrors = src.Config.ExtensionErrors
	}
	if src.Config.MissingEnv != "" {
		dst.Config.MissingEnv = src.Config.MissingEnv
	}
	if src.Runtime.MaxToolParallelism != 0 {
		dst.Runtime.MaxToolParallelism = src.Runtime.MaxToolParallelism
	}
	if src.Runtime.ToolTimeout != "" {
		dst.Runtime.ToolTimeout = src.Runtime.ToolTimeout
	}
	if src.Runtime.MaxOutputBytes != 0 {
		dst.Runtime.MaxOutputBytes = src.Runtime.MaxOutputBytes
	}
	if src.Runtime.Workspace != "" {
		dst.Runtime.Workspace = src.Runtime.Workspace
	}
	if src.Runtime.Graph.MaxParallelNodes != 0 {
		dst.Runtime.Graph.MaxParallelNodes = src.Runtime.Graph.MaxParallelNodes
	}
	if src.Runtime.Graph.MaxDepth != 0 {
		dst.Runtime.Graph.MaxDepth = src.Runtime.Graph.MaxDepth
	}
	if src.Runtime.Graph.MaxNodeExecutions != 0 {
		dst.Runtime.Graph.MaxNodeExecutions = src.Runtime.Graph.MaxNodeExecutions
	}
	if src.Runtime.Graph.Timeout != "" {
		dst.Runtime.Graph.Timeout = src.Runtime.Graph.Timeout
	}
	if src.Runtime.Context.MaxTokens != 0 || src.Runtime.Context.maxTokensConfigured {
		dst.Runtime.Context.MaxTokens = src.Runtime.Context.MaxTokens
		dst.Runtime.Context.maxTokensConfigured = src.Runtime.Context.maxTokensConfigured
	}
	if src.Runtime.Context.ReserveTokens != 0 || src.Runtime.Context.reserveTokensConfigured {
		dst.Runtime.Context.ReserveTokens = src.Runtime.Context.ReserveTokens
		dst.Runtime.Context.reserveTokensConfigured = src.Runtime.Context.reserveTokensConfigured
	}
	if src.Runtime.Retry.Model.Attempts != 0 {
		dst.Runtime.Retry.Model.Attempts = src.Runtime.Retry.Model.Attempts
	}
	if src.Runtime.Retry.Model.Backoff != "" {
		dst.Runtime.Retry.Model.Backoff = src.Runtime.Retry.Model.Backoff
	}
	if src.Runtime.Retry.Model.Initial != "" {
		dst.Runtime.Retry.Model.Initial = src.Runtime.Retry.Model.Initial
	}
	if src.Runtime.Retry.Model.Maximum != "" {
		dst.Runtime.Retry.Model.Maximum = src.Runtime.Retry.Model.Maximum
	}
	if src.Runtime.Retry.Model.StreamIdleTimeout != "" {
		dst.Runtime.Retry.Model.StreamIdleTimeout = src.Runtime.Retry.Model.StreamIdleTimeout
	}
	if src.Runtime.Retry.Model.Jitter != nil {
		dst.Runtime.Retry.Model.Jitter = src.Runtime.Retry.Model.Jitter
	}
	dst.Models = mergeMap(dst.Models, src.Models)
	dst.Providers = mergeMap(dst.Providers, src.Providers)
	dst.Agents = mergeMap(dst.Agents, src.Agents)
	dst.Policies = mergeMap(dst.Policies, src.Policies)
	dst.Sandboxes = mergeMap(dst.Sandboxes, src.Sandboxes)
	if src.Store.Path != "" {
		dst.Store.Path = src.Store.Path
	}
	if src.Log.Level != "" {
		dst.Log.Level = src.Log.Level
	}
	if src.Log.Format != "" {
		dst.Log.Format = src.Log.Format
	}
	if src.Log.Output != "" {
		dst.Log.Output = src.Log.Output
	}
	if src.Log.Path != "" {
		dst.Log.Path = src.Log.Path
	}
	if src.Log.Source {
		dst.Log.Source = true
	}
	if src.Log.Timestamps != nil {
		dst.Log.Timestamps = src.Log.Timestamps
	}
	if src.Log.RedactKeys != nil {
		dst.Log.RedactKeys = append([]string(nil), src.Log.RedactKeys...)
	}
	if src.UI.Theme != "" {
		dst.UI.Theme = src.UI.Theme
	}
	if src.UI.Layout != "" {
		dst.UI.Layout = src.UI.Layout
	}
	if src.Sessions.Retain != 0 {
		dst.Sessions.Retain = src.Sessions.Retain
	}
	if src.Sessions.HistoryEntries != 0 {
		dst.Sessions.HistoryEntries = src.Sessions.HistoryEntries
	}
	if src.Security.TrustProjectCommands != nil {
		dst.Security.TrustProjectCommands = src.Security.TrustProjectCommands
	}
	if src.Tools.Files.MaxReadBytes != 0 {
		dst.Tools.Files.MaxReadBytes = src.Tools.Files.MaxReadBytes
	}
	if src.Tools.Files.Search.MaxMatches != 0 {
		dst.Tools.Files.Search.MaxMatches = src.Tools.Files.Search.MaxMatches
	}
	if src.Tools.Files.Search.MaxFileBytes != 0 {
		dst.Tools.Files.Search.MaxFileBytes = src.Tools.Files.Search.MaxFileBytes
	}
	if src.Tools.Files.Search.Exclude != nil {
		dst.Tools.Files.Search.Exclude = append([]string(nil), src.Tools.Files.Search.Exclude...)
	}
	if src.Tools.CodeIntel.Enabled != nil {
		dst.Tools.CodeIntel.Enabled = src.Tools.CodeIntel.Enabled
	}
	if src.Tools.CodeIntel.Path != "" {
		dst.Tools.CodeIntel.Path = src.Tools.CodeIntel.Path
	}
	if src.Tools.CodeIntel.MaxFileBytes != 0 {
		dst.Tools.CodeIntel.MaxFileBytes = src.Tools.CodeIntel.MaxFileBytes
	}
	if src.Tools.CodeIntel.ContextTokens != 0 {
		dst.Tools.CodeIntel.ContextTokens = src.Tools.CodeIntel.ContextTokens
	}
	if src.Tools.MCP.Servers != nil {
		dst.Tools.MCP.Servers = mergeMap(dst.Tools.MCP.Servers, src.Tools.MCP.Servers)
	}
	if src.Tools.MCP.DiscoverLimit != 0 {
		dst.Tools.MCP.DiscoverLimit = src.Tools.MCP.DiscoverLimit
	}
	if src.Tools.MCP.Timeout != "" {
		dst.Tools.MCP.Timeout = src.Tools.MCP.Timeout
	}
}

func collectUnknownFields(cfg *Config, raw []byte, out any, source string) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		cfg.Diagnostics = append(cfg.Diagnostics, source+": "+err.Error())
	}
}

func markConfiguredFields(cfg *Config, raw []byte) {
	root := yamlRoot(raw)
	if runtimeNode := yamlMappingValue(root, "runtime"); runtimeNode != nil {
		if contextNode := yamlMappingValue(runtimeNode, "context"); contextNode != nil {
			cfg.Runtime.Context.maxTokensConfigured = yamlMappingValue(contextNode, "max_tokens") != nil
			cfg.Runtime.Context.reserveTokensConfigured = yamlMappingValue(contextNode, "reserve_tokens") != nil
		}
	}
	if agentsNode := yamlMappingValue(root, "agents"); agentsNode != nil {
		markAgentNodesConfigured(cfg.Agents, agentsNode)
	}
}

func markAgentMapConfigured(agents map[string]Agent, raw []byte) {
	markAgentNodesConfigured(agents, yamlMappingValue(yamlRoot(raw), "agents"))
}

func markAgentNodesConfigured(agents map[string]Agent, node *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name, agentNode := node.Content[i].Value, node.Content[i+1]
		agent, ok := agents[name]
		if !ok {
			continue
		}
		agent.temperatureConfigured = yamlMappingValue(agentNode, "temperature") != nil
		agents[name] = agent
	}
}

func markAgentConfigured(agent *Agent, raw []byte) {
	agent.temperatureConfigured = yamlMappingValue(yamlRoot(raw), "temperature") != nil
}

func yamlRoot(raw []byte) *yaml.Node {
	var document yaml.Node
	if yaml.Unmarshal(raw, &document) != nil || len(document.Content) == 0 {
		return nil
	}
	return document.Content[0]
}

func yamlMappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func extensionError(cfg *Config, err error) error {
	if cfg.Config.ExtensionErrors == "error" {
		return err
	}
	if cfg.Config.ExtensionErrors != "ignore" {
		cfg.Diagnostics = append(cfg.Diagnostics, err.Error())
	}
	return nil
}

func Validate(cfg *Config) error {
	var errs []error
	if cfg.Version != 1 {
		errs = append(errs, fmt.Errorf("unsupported config version %d", cfg.Version))
	}
	if cfg.Config.Validation != "warn" && cfg.Config.Validation != "strict" {
		errs = append(errs, fmt.Errorf("config.validation must be warn or strict"))
	}
	if cfg.Config.ExtensionErrors != "warn" && cfg.Config.ExtensionErrors != "error" && cfg.Config.ExtensionErrors != "ignore" {
		errs = append(errs, fmt.Errorf("config.extension_errors must be warn, error, or ignore"))
	}
	if cfg.Config.MissingEnv != "empty" && cfg.Config.MissingEnv != "error" && cfg.Config.MissingEnv != "preserve" {
		errs = append(errs, fmt.Errorf("config.missing_env must be empty, error, or preserve"))
	}
	if cfg.Runtime.Context.MaxTokens <= 0 {
		errs = append(errs, fmt.Errorf("runtime.context.max_tokens must be positive"))
	}
	if cfg.Runtime.Context.ReserveTokens < 0 {
		errs = append(errs, fmt.Errorf("runtime.context.reserve_tokens must be nonnegative"))
	}
	if cfg.Runtime.Context.MaxTokens > 0 && cfg.Runtime.Context.ReserveTokens >= cfg.Runtime.Context.MaxTokens {
		errs = append(errs, fmt.Errorf("runtime.context.reserve_tokens must be less than max_tokens"))
	}
	if _, err := time.ParseDuration(cfg.Runtime.ToolTimeout); err != nil {
		errs = append(errs, fmt.Errorf("runtime.tool_timeout: %w", err))
	}
	for name, provider := range cfg.Providers {
		if provider.BaseURL != "" {
			if err := ValidateEndpointURL(provider.BaseURL, hasCredential(provider.APIKey)); err != nil {
				errs = append(errs, fmt.Errorf("provider %q base_url: %w", name, err))
			}
		}
	}
	if cfg.Runtime.Graph.MaxNodeExecutions <= 0 {
		errs = append(errs, fmt.Errorf("runtime.graph.max_node_executions must be positive"))
	}
	if timeout, err := time.ParseDuration(cfg.Runtime.Graph.Timeout); err != nil || timeout <= 0 {
		errs = append(errs, fmt.Errorf("runtime.graph.timeout must be a positive duration"))
	}
	for field, value := range map[string]string{
		"runtime.retry.model.initial":             cfg.Runtime.Retry.Model.Initial,
		"runtime.retry.model.maximum":             cfg.Runtime.Retry.Model.Maximum,
		"runtime.retry.model.stream_idle_timeout": cfg.Runtime.Retry.Model.StreamIdleTimeout,
	} {
		duration, err := time.ParseDuration(value)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", field, err))
		} else if duration <= 0 {
			errs = append(errs, fmt.Errorf("%s must be a positive duration", field))
		}
	}
	if cfg.Runtime.Retry.Model.Backoff != "constant" && cfg.Runtime.Retry.Model.Backoff != "exponential" {
		errs = append(errs, fmt.Errorf("runtime.retry.model.backoff must be constant or exponential"))
	}
	if cfg.Runtime.Retry.Model.Jitter != nil && (*cfg.Runtime.Retry.Model.Jitter < 0 || *cfg.Runtime.Retry.Model.Jitter > 1) {
		errs = append(errs, fmt.Errorf("runtime.retry.model.jitter must be between 0 and 1"))
	}
	if cfg.Tools.Files.MaxReadBytes <= 0 || cfg.Tools.Files.Search.MaxMatches <= 0 || cfg.Tools.Files.Search.MaxFileBytes <= 0 {
		errs = append(errs, fmt.Errorf("tools.files limits must be positive"))
	}
	if cfg.Tools.CodeIntel.MaxFileBytes <= 0 || cfg.Tools.CodeIntel.ContextTokens <= 0 {
		errs = append(errs, fmt.Errorf("tools.codeintel limits must be positive"))
	}
	if cfg.Tools.MCP.DiscoverLimit <= 0 || cfg.Tools.MCP.DiscoverLimit > 20 {
		errs = append(errs, fmt.Errorf("tools.mcp.discover_limit must be between 1 and 20"))
	}
	if timeout, err := time.ParseDuration(cfg.Tools.MCP.Timeout); err != nil || timeout <= 0 {
		errs = append(errs, fmt.Errorf("tools.mcp.timeout must be a positive duration"))
	}
	for name, server := range cfg.Tools.MCP.Servers {
		if !mcpServerNameRe.MatchString(name) {
			errs = append(errs, fmt.Errorf("tools.mcp.servers contains invalid name %q", name))
		}
		switch server.Transport {
		case "http":
			if err := ValidateEndpointURL(server.URL, len(server.Headers) > 0); err != nil {
				errs = append(errs, fmt.Errorf("tools.mcp.servers.%s.url: %w", name, err))
			}
			if len(server.Command) > 0 {
				errs = append(errs, fmt.Errorf("tools.mcp.servers.%s.command is only valid for stdio", name))
			}
		case "stdio":
			if len(server.Command) == 0 || strings.TrimSpace(server.Command[0]) == "" {
				errs = append(errs, fmt.Errorf("tools.mcp.servers.%s.command is required for stdio", name))
			}
			if server.URL != "" {
				errs = append(errs, fmt.Errorf("tools.mcp.servers.%s.url is only valid for http", name))
			}
		case "":
			errs = append(errs, fmt.Errorf("tools.mcp.servers.%s.transport is required", name))
		default:
			errs = append(errs, fmt.Errorf("tools.mcp.servers.%s.transport must be http or stdio", name))
		}
	}
	for name, model := range cfg.Models {
		provider, ok := cfg.Providers[model.Provider]
		if !ok {
			errs = append(errs, fmt.Errorf("model %q references unknown provider %q", name, model.Provider))
		} else if model.BaseURL != "" {
			if err := ValidateEndpointURL(model.BaseURL, hasCredential(provider.APIKey)); err != nil {
				errs = append(errs, fmt.Errorf("model %q base_url: %w", name, err))
			}
		}
	}
	for name, agent := range cfg.Agents {
		if agent.MaxTokens < 0 {
			errs = append(errs, fmt.Errorf("agent %q max_tokens must be nonnegative", name))
		} else if agent.MaxTokens > cfg.Runtime.Context.ReserveTokens {
			errs = append(errs, fmt.Errorf("agent %q max_tokens must not exceed runtime.context.reserve_tokens", name))
		}
		if agent.Model != "" && len(cfg.Models) > 0 {
			if _, ok := cfg.Models[agent.Model]; !ok {
				errs = append(errs, fmt.Errorf("agent %q references unknown model %q", name, agent.Model))
			}
		}
		configuredPolicy, hasPolicy := cfg.Policies[agent.Policy]
		if len(agent.Tools) > 0 && agent.Policy == "" {
			errs = append(errs, fmt.Errorf("agent %q exposes tools but has no policy", name))
		} else if agent.Policy != "" && !hasPolicy {
			errs = append(errs, fmt.Errorf("agent %q references unknown policy %q", name, agent.Policy))
		} else if hasPolicy {
			for _, exposed := range agent.Tools {
				if !coveredByAny(configuredPolicy.Tools.Allow, exposed) {
					errs = append(errs, fmt.Errorf("agent %q exposes tool pattern %q not allowed by policy %q", name, exposed, agent.Policy))
				}
			}
		}
		if commandCapable(agent.Tools) && agent.Sandbox == "" {
			errs = append(errs, fmt.Errorf("agent %q exposes command-capable tools but has no sandbox", name))
		} else if agent.Sandbox != "" {
			if _, ok := cfg.Sandboxes[agent.Sandbox]; !ok {
				errs = append(errs, fmt.Errorf("agent %q references unknown sandbox %q", name, agent.Sandbox))
			}
		}
		if agent.Timeout != "" {
			if timeout, err := time.ParseDuration(agent.Timeout); err != nil {
				errs = append(errs, fmt.Errorf("agent %q timeout: %w", name, err))
			} else if timeout <= 0 {
				errs = append(errs, fmt.Errorf("agent %q timeout must be a positive duration", name))
			}
		}
	}
	if len(errs) > 0 {
		return ferr.Config("validation", errors.Join(errs...).Error())
	}
	return nil
}

func ValidateEndpointURL(raw string, credentialed bool) error {
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" || target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("must be an http or https URL")
	}
	if target.User != nil && target.Scheme == "https" {
		return fmt.Errorf("must not contain user credentials")
	}
	if target.Scheme == "https" {
		return nil
	}
	if !verifiedLoopbackHost(target.Hostname()) {
		return fmt.Errorf("must use HTTPS unless it is a verified loopback URL")
	}
	if credentialed || target.User != nil || target.RawQuery != "" {
		return fmt.Errorf("credentials require HTTPS")
	}
	return nil
}

func verifiedLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hasCredential(value string) bool {
	return value != "" && value != "none"
}

func commandCapable(exposed []string) bool {
	commandTools := []string{
		"shell.exec", "git.status", "git.diff",
		"files.write", "files.patch",
		"code.outline", "code.map", "code.symbol", "code.search", "code.context", "code.format", "code.diagnose",
		"mcp.discover", "mcp.call",
		"agent.run", "graph.run",
	}
	for _, pattern := range exposed {
		for _, name := range commandTools {
			if coveredByAny([]string{pattern}, name) {
				return true
			}
		}
	}
	return false
}

func coveredByAny(allowed []string, exposed string) bool {
	for _, pattern := range allowed {
		if pattern == "*" || pattern == exposed {
			return true
		}
		if strings.HasSuffix(pattern, ".*") {
			prefix := strings.TrimSuffix(pattern, ".*")
			if exposed == prefix || strings.HasPrefix(exposed, prefix+".") {
				return true
			}
		}
		if strings.HasSuffix(pattern, "*") && !strings.HasSuffix(exposed, "*") && strings.HasPrefix(exposed, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}

func mergeLegacyUI(cfg *Config, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var legacy struct {
		TUI struct {
			Theme string `yaml:"theme"`
		} `yaml:"tui"`
		UI UIConfig `yaml:"ui"`
	}
	if yaml.Unmarshal(raw, &legacy) != nil {
		return
	}
	if cfg.UI.Theme == "" && legacy.UI.Theme != "" {
		cfg.UI.Theme = legacy.UI.Theme
	}
	if cfg.UI.Layout == "" && legacy.UI.Layout != "" {
		cfg.UI.Layout = legacy.UI.Layout
	}
	if cfg.UI.Theme == "" && legacy.TUI.Theme != "" {
		cfg.UI.Theme = legacy.TUI.Theme
	}
}

func mergeMap[K comparable, V any](dst, src map[K]V) map[K]V {
	if src == nil {
		return dst
	}
	if dst == nil {
		dst = map[K]V{}
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
