package agent

import "time"

type Agent struct {
	SkillBodies    int `json:"-" yaml:"-"`
	SkillMenu      int `json:"-" yaml:"-"`
	Name           string
	Model          string
	SystemPrompt   string
	Tools          []string
	Policy         string
	Sandbox        string
	LifecycleGated bool
	Temperature    float64
	MaxTokens      int
	Timeout        time.Duration
	MaxTurns       int
	Skills         []string
}
