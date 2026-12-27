package connect

type Spec struct {
	ID         string            `yaml:"id"`
	Name       string            `yaml:"name"`
	Protocol   string            `yaml:"protocol"`
	BaseURL    string            `yaml:"base_url"`
	AskBaseURL bool              `yaml:"ask_base_url"`
	Docs       string            `yaml:"docs"`
	Auth       []AuthSpec        `yaml:"auth"`
	Models     ModelSpec         `yaml:"models"`
	Headers    map[string]string `yaml:"headers"`
}

type AuthSpec struct {
	ID             string            `yaml:"id"`
	Type           string            `yaml:"type"`
	Env            string            `yaml:"env"`
	Prompt         string            `yaml:"prompt"`
	Path           string            `yaml:"path"`
	JSONKey        string            `yaml:"json_key"`
	Command        string            `yaml:"command"`
	Timeout        string            `yaml:"timeout"`
	MaxOutputBytes int               `yaml:"max_output_bytes"`
	Optional       bool              `yaml:"optional"`
	Headers        map[string]string `yaml:"headers"`
}

type ModelSpec struct {
	List     string   `yaml:"list"`
	Defaults []string `yaml:"defaults"`
}

type ModelInfo struct {
	ID   string
	Name string
}

type Endpoint struct {
	BaseURL string
	APIKey  string
	Headers map[string]string
}
