package config

type Config struct {
	Version     int                     `yaml:"version"`
	Config      LoaderConfig            `yaml:"config"`
	Runtime     RuntimeConfig           `yaml:"runtime"`
	Models      map[string]ModelProfile `yaml:"models"`
	Providers   map[string]Provider     `yaml:"providers"`
	Agents      map[string]Agent        `yaml:"agents"`
	Policies    map[string]Policy       `yaml:"policies"`
	Sandboxes   map[string]Sandbox      `yaml:"sandboxes"`
	Store       StoreConfig             `yaml:"store"`
	Log         LogConfig               `yaml:"log"`
	UI          UIConfig                `yaml:"ui"`
	Sessions    SessionConfig           `yaml:"sessions"`
	Security    SecurityConfig          `yaml:"security"`
	Tools       ToolsConfig             `yaml:"tools"`
	Diagnostics []string                `yaml:"-"`
}

type LoaderConfig struct {
	Validation      string `yaml:"validation"`
	ExtensionErrors string `yaml:"extension_errors"`
	MissingEnv      string `yaml:"missing_env"`
}

type RuntimeConfig struct {
	MaxToolParallelism int           `yaml:"max_tool_parallelism"`
	ToolTimeout        string        `yaml:"tool_timeout"`
	MaxOutputBytes     int           `yaml:"max_output_bytes"`
	Workspace          string        `yaml:"workspace"`
	Graph              GraphRuntime  `yaml:"graph"`
	Context            ContextConfig `yaml:"context"`
	Retry              RetryConfig   `yaml:"retry"`
}

type GraphRuntime struct {
	MaxParallelNodes  int    `yaml:"max_parallel_nodes"`
	MaxDepth          int    `yaml:"max_depth"`
	MaxNodeExecutions int    `yaml:"max_node_executions"`
	Timeout           string `yaml:"timeout"`
}

type ContextConfig struct {
	MaxTokens     int `yaml:"max_tokens"`
	ReserveTokens int `yaml:"reserve_tokens"`

	maxTokensConfigured     bool
	reserveTokensConfigured bool
}

type RetryConfig struct {
	Model RetryPolicy `yaml:"model"`
}

type RetryPolicy struct {
	Attempts          int      `yaml:"attempts"`
	Backoff           string   `yaml:"backoff"`
	Initial           string   `yaml:"initial"`
	Maximum           string   `yaml:"maximum"`
	StreamIdleTimeout string   `yaml:"stream_idle_timeout"`
	Jitter            *float64 `yaml:"jitter"`
}

type ModelProfile struct {
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
	BaseURL  string `yaml:"base_url"`
}

type Provider struct {
	Type    string `yaml:"type"`
	Dialect string `yaml:"dialect"`
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
}

type Agent struct {
	Model          string   `yaml:"model"`
	SystemPrompt   string   `yaml:"system_prompt"`
	Tools          []string `yaml:"tools"`
	Policy         string   `yaml:"policy"`
	Sandbox        string   `yaml:"sandbox"`
	LifecycleGated bool     `yaml:"lifecycle_gated"`
	Temperature    float64  `yaml:"temperature"`
	MaxTokens      int      `yaml:"max_tokens"`
	Timeout        string   `yaml:"timeout"`
	MaxTurns       int      `yaml:"max_turns"`
	Skills         []string `yaml:"skills"`

	temperatureConfigured bool
}

func (a Agent) TemperatureConfigured() bool { return a.temperatureConfigured }

type Policy struct {
	Tools      ToolRules    `yaml:"tools"`
	Filesystem FSRules      `yaml:"filesystem"`
	Commands   CommandRules `yaml:"commands"`
	Network    NetworkRules `yaml:"network"`
	Limits     Limits       `yaml:"limits"`
}

type ToolRules struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

type FSRules struct {
	Read  []string `yaml:"read"`
	Write []string `yaml:"write"`
}

type CommandRules struct {
	Deny []string `yaml:"deny"`
}

type NetworkRules struct {
	Default string   `yaml:"default"`
	Allow   []string `yaml:"allow"`
}

type Limits struct {
	RuntimeSeconds int     `yaml:"runtime_seconds"`
	MemoryMB       int     `yaml:"memory_mb"`
	CPU            float64 `yaml:"cpu"`
}

type Sandbox struct {
	Type      string  `yaml:"type"`
	Image     string  `yaml:"image"`
	Network   *bool   `yaml:"network"`
	MemoryMB  int     `yaml:"memory_mb"`
	CPU       float64 `yaml:"cpu"`
	Workspace string  `yaml:"workspace"`
}

type StoreConfig struct {
	Path string `yaml:"path"`
}

type LogConfig struct {
	Level      string   `yaml:"level"`
	Format     string   `yaml:"format"`
	Output     string   `yaml:"output"`
	Path       string   `yaml:"path"`
	Source     bool     `yaml:"source"`
	Timestamps *bool    `yaml:"timestamps"`
	RedactKeys []string `yaml:"redact_keys"`
}

type SessionConfig struct {
	Retain         int `yaml:"retain"`
	HistoryEntries int `yaml:"history_entries"`
}

type SecurityConfig struct {
	TrustProjectCommands *bool `yaml:"trust_project_commands"`
}

type ToolsConfig struct {
	Files     FileToolsConfig      `yaml:"files"`
	CodeIntel CodeIntelToolsConfig `yaml:"codeintel"`
	MCP       MCPToolsConfig       `yaml:"mcp"`
}

type MCPToolsConfig struct {
	Servers       map[string]MCPServer `yaml:"servers"`
	DiscoverLimit int                  `yaml:"discover_limit"`
	Timeout       string               `yaml:"timeout"`
}

type MCPServer struct {
	Transport string            `yaml:"transport"`
	URL       string            `yaml:"url"`
	Command   []string          `yaml:"command"`
	WorkDir   string            `yaml:"workdir"`
	Env       map[string]string `yaml:"env"`
	Headers   map[string]string `yaml:"headers"`
}

type CodeIntelToolsConfig struct {
	Enabled       *bool  `yaml:"enabled"`
	Path          string `yaml:"path"`
	MaxFileBytes  int    `yaml:"max_file_bytes"`
	ContextTokens int    `yaml:"context_tokens"`
}

type FileToolsConfig struct {
	MaxReadBytes int              `yaml:"max_read_bytes"`
	Search       FileSearchConfig `yaml:"search"`
}

type FileSearchConfig struct {
	MaxMatches   int      `yaml:"max_matches"`
	MaxFileBytes int      `yaml:"max_file_bytes"`
	Exclude      []string `yaml:"exclude"`
}

type UIConfig struct {
	Theme  string `yaml:"theme"`
	Layout string `yaml:"layout"`
}

func Defaults() *Config {
	return &Config{
		Version: 1,
		Config:  LoaderConfig{Validation: "warn", ExtensionErrors: "warn", MissingEnv: "empty"},
		Runtime: RuntimeConfig{
			MaxToolParallelism: 4,
			ToolTimeout:        "5m",
			MaxOutputBytes:     1 << 20,
			Graph:              GraphRuntime{MaxParallelNodes: 8, MaxDepth: 5, MaxNodeExecutions: 256, Timeout: "1h"},
			Context:            ContextConfig{MaxTokens: 64000, ReserveTokens: 8000},
			Retry:              RetryConfig{Model: RetryPolicy{Attempts: 3, Backoff: "exponential", Initial: "200ms", Maximum: "4s", StreamIdleTimeout: "2m", Jitter: floatPtr(0.2)}},
		},
		Models:    map[string]ModelProfile{},
		Providers: map[string]Provider{},
		Agents:    map[string]Agent{},
		Policies:  map[string]Policy{},
		Sandboxes: map[string]Sandbox{},
		Log:       LogConfig{Level: "warn", Format: "text", Output: "stderr", RedactKeys: []string{"api_key", "authorization", "token", "password", "secret"}},
		Sessions:  SessionConfig{Retain: 30, HistoryEntries: 30},
		Security:  SecurityConfig{TrustProjectCommands: boolPtr(false)},
		Tools: ToolsConfig{
			Files: FileToolsConfig{
				MaxReadBytes: 1 << 20,
				Search:       FileSearchConfig{MaxMatches: 50, MaxFileBytes: 1 << 20, Exclude: []string{".git", "node_modules", "vendor", "dist", "__pycache__", ".venv", "venv"}},
			},
			CodeIntel: CodeIntelToolsConfig{Enabled: boolPtr(true), MaxFileBytes: 2 << 20, ContextTokens: 4000},
			MCP:       MCPToolsConfig{Servers: map[string]MCPServer{}, DiscoverLimit: 8, Timeout: "30s"},
		},
	}
}

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }
