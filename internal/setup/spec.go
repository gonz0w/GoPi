package setup

type ManagersFile struct {
	Managers []Manager `yaml:"managers"`
}

type Manager struct {
	ID     string   `yaml:"id"`
	Files  []string `yaml:"files"`
	Bin    string   `yaml:"bin"`
	OS     []string `yaml:"os"`
	Prefer int      `yaml:"prefer"`
}

type Recipe struct {
	bundled bool
	ID      string         `yaml:"id"`
	Detect  Detect         `yaml:"detect"`
	Tools   []Tool         `yaml:"tools"`
	Intel   map[string]any `yaml:"intel"`
}

type Detect struct {
	Files    []string `yaml:"files"`
	Globs    []string `yaml:"globs"`
	Keywords []string `yaml:"keywords"`
}

type Tool struct {
	Bin     string            `yaml:"bin"`
	Why     string            `yaml:"why"`
	Install map[string]string `yaml:"install"`
}

type Item struct {
	Stack                                   string
	Bin                                     string
	Why                                     string
	Have                                    bool
	State, Source, Version, Reason, Enabled string
	argv                                    []string
	Manager                                 string
	Command                                 string
	Intel                                   map[string]any
}
