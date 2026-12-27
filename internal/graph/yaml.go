package graph

import (
	"encoding/json"
	"os"

	"forge/internal/ferr"
	"gopkg.in/yaml.v3"
)

type yamlGraph struct {
	Name   string                    `yaml:"name"`
	State  map[string]yamlStateField `yaml:"state"`
	Nodes  map[string]yamlNode       `yaml:"nodes"`
	Edges  []yamlEdge                `yaml:"edges"`
	Routes map[string][]yamlRoute    `yaml:"routes"`
}

type yamlStateField struct {
	Type    string `yaml:"type"`
	Default any    `yaml:"default"`
}

type yamlNode struct {
	Type    string          `yaml:"type"`
	Agent   string          `yaml:"agent"`
	Tool    string          `yaml:"tool"`
	Graph   string          `yaml:"graph"`
	Prompt  string          `yaml:"prompt"`
	Input   map[string]any  `yaml:"input"`
	Output  *yamlOutputSpec `yaml:"output"`
	Nodes   []string        `yaml:"nodes"`
	Timeout string          `yaml:"timeout"`
}

type yamlOutputSpec struct {
	Name           string         `yaml:"name"`
	Schema         map[string]any `yaml:"schema"`
	RepairAttempts int            `yaml:"repair_attempts"`
}

type yamlEdge struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

type yamlRoute struct {
	When      string `yaml:"when"`
	Otherwise any    `yaml:"otherwise"`
	To        string `yaml:"to"`
}

func LoadFile(path string) (*Graph, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, ferr.Graph("load", err.Error())
	}
	return Parse(raw)
}

func Parse(raw []byte) (*Graph, error) {
	var y yamlGraph
	if err := yaml.Unmarshal(raw, &y); err != nil {
		return nil, ferr.Graph("parse", err.Error())
	}
	g := &Graph{
		Name:   y.Name,
		State:  map[string]StateField{},
		Nodes:  map[string]Node{},
		Routes: map[string][]Route{},
	}
	for k, f := range y.State {
		g.State[k] = StateField{Type: f.Type, Default: f.Default}
	}
	for id, n := range y.Nodes {
		var output *OutputSpec
		if n.Output != nil {
			output = &OutputSpec{Name: n.Output.Name, Schema: n.Output.Schema, RepairAttempts: n.Output.RepairAttempts}
		}
		g.Nodes[id] = Node{
			ID:      id,
			Type:    n.Type,
			Agent:   n.Agent,
			Tool:    n.Tool,
			Graph:   n.Graph,
			Prompt:  n.Prompt,
			Input:   n.Input,
			Output:  output,
			Nodes:   n.Nodes,
			Timeout: n.Timeout,
		}
	}
	for _, e := range y.Edges {
		g.Edges = append(g.Edges, Edge{From: e.From, To: e.To})
	}
	for src, rs := range y.Routes {
		for _, r := range rs {
			rt := Route{When: r.When, To: r.To}
			if r.Otherwise != nil {
				rt.Otherwise = true
				if rt.To == "" {
					rt.To = extractTo(r.Otherwise)
				}
			}
			g.Routes[src] = append(g.Routes[src], rt)
		}
	}
	if err := g.Validate(); err != nil {
		return nil, ferr.Graph("validation", err.Error())
	}
	return g, nil
}

func extractTo(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		if to, ok := t["to"].(string); ok {
			return to
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var m map[string]string
	if json.Unmarshal(b, &m) == nil {
		return m["to"]
	}
	return ""
}
