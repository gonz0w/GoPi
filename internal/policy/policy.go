package policy

import "forge/internal/config"

type Decision struct {
	Allowed bool
	Reason  string
}

type Request struct {
	AgentID   string
	ToolID    string
	Arguments []byte
	Policy    string
	SessionID string
	RunID     string
}

type Engine struct {
	policies  map[string]config.Policy
	workspace string
}

func New(policies map[string]config.Policy, workspace string) *Engine {
	if policies == nil {
		policies = map[string]config.Policy{}
	}
	return &Engine{policies: policies, workspace: workspace}
}

func (e *Engine) Get(name string) (config.Policy, bool) {
	p, ok := e.policies[name]
	return p, ok
}

func (e *Engine) Workspace() string { return e.workspace }
