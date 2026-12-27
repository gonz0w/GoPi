package graph

type Graph struct {
	Name   string
	State  map[string]StateField
	Nodes  map[string]Node
	Edges  []Edge
	Routes map[string][]Route
}

type StateField struct {
	Type    string
	Default any
}

func (g *Graph) Node(id string) (Node, bool) {
	n, ok := g.Nodes[id]
	return n, ok
}

func (g *Graph) InitState(input State) State {
	st := State{}
	for k, f := range g.State {
		if f.Default != nil {
			st[k] = f.Default
		}
	}
	st.Merge(input)
	return st
}

func (g *Graph) Outgoing(from string) []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range g.Edges {
		if e.From == from && !seen[e.To] {
			out = append(out, e.To)
			seen[e.To] = true
		}
	}
	return out
}

func (g *Graph) Incoming(to string) []string {
	var in []string
	seen := map[string]bool{}
	for _, e := range g.Edges {
		if e.To == to && !seen[e.From] {
			in = append(in, e.From)
			seen[e.From] = true
		}
	}
	for src, routes := range g.Routes {
		for _, r := range routes {
			if r.To == to && !seen[src] {
				in = append(in, src)
				seen[src] = true
			}
		}
	}
	return in
}

func (g *Graph) IsRouter(id string) bool {
	n, ok := g.Nodes[id]
	if ok && n.Type == TypeRouter {
		return true
	}
	_, ok = g.Routes[id]
	return ok
}
