package codeintel

type Config struct {
	Languages map[string]Lang `yaml:"languages"`
}

type Lang struct {
	Globs    []string `yaml:"globs"`
	Outline  string   `yaml:"outline"`
	Command  []string `yaml:"outline_cmd"`
	Format   []string `yaml:"format"`
	Diagnose []string `yaml:"diagnose"`
	LSP      string   `yaml:"lsp"`
	Ctags    string   `yaml:"ctags_lang"`
}

type Symbol struct {
	Name string
	Kind string
	File string
	Line int
}

type Status struct {
	Langs   []string
	Ctags   bool
	LSP     []string
	Indexed bool
}
