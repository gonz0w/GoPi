package graph

const (
	NodeStart    = "START"
	NodeEnd      = "END"
	TypeAgent    = "agent"
	TypeTool     = "tool"
	TypeRouter   = "router"
	TypeParallel = "parallel"
	TypeJoin     = "join"
	TypeSubgraph = "subgraph"
)

type Node struct {
	ID      string
	Type    string
	Agent   string
	Tool    string
	Graph   string
	Prompt  string
	Input   map[string]any
	Output  *OutputSpec
	Nodes   []string
	Timeout string
}

type OutputSpec struct {
	Name           string
	Schema         map[string]any
	RepairAttempts int
}
