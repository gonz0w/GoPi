package event

// ContextSummary contains counts only. It must never carry prompt material,
// paths, skill names, source identifiers or model-provided descriptions.
type ContextSummary struct {
	SkillBodies int                `json:"skill_bodies"`
	SkillMenu   int                `json:"skill_menu"`
	Messages    int                `json:"messages"`
	Excluded    int                `json:"excluded"`
	Tools       int                `json:"tools"`
	Files       int                `json:"files"`
	Symbols     int                `json:"symbols"`
	Tasks       int                `json:"tasks"`
	Artifacts   int                `json:"artifacts"`
	Excerpts    int                `json:"excerpts,omitempty"`
	Repository  *RepositorySources `json:"repository,omitempty"`
}

type RepositorySources struct {
	Symbols        int  `json:"symbols"`
	Lifecycle      int  `json:"lifecycle"`
	Graph          bool `json:"graph"`
	SymbolSeeds    int  `json:"symbol_seeds"`
	LifecycleSeeds int  `json:"lifecycle_seeds"`
	Seeds          int  `json:"seeds"`
	Relationships  int  `json:"relationships"`
	Trimmed        bool `json:"trimmed"`
}
