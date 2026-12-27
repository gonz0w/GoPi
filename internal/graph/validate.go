package graph

import (
	"fmt"
	"time"
)

func (g *Graph) Validate() error {
	validNode := func(id string) bool {
		if id == NodeStart || id == NodeEnd {
			return true
		}
		if _, ok := g.Nodes[id]; ok {
			return true
		}
		_, ok := g.Routes[id]
		return ok
	}
	for id, node := range g.Nodes {
		if id == NodeStart || id == NodeEnd {
			return fmt.Errorf("node ID %q is reserved", id)
		}
		typ := node.Type
		if typ == "" {
			switch {
			case node.Agent != "":
				typ = TypeAgent
			case node.Tool != "":
				typ = TypeTool
			case g.IsRouter(id):
				typ = TypeRouter
			}
		}
		switch typ {
		case TypeAgent:
			if node.Agent == "" {
				return fmt.Errorf("node %q: agent is required", id)
			}
			if node.Output != nil {
				if node.Output.Name == "" {
					return fmt.Errorf("node %q: output name is required", id)
				}
				if len(node.Output.Schema) == 0 {
					return fmt.Errorf("node %q: output schema is required", id)
				}
				if node.Output.RepairAttempts < 0 || node.Output.RepairAttempts > 2 {
					return fmt.Errorf("node %q: output repair_attempts must be between 0 and 2", id)
				}
			}
		case TypeTool:
			if node.Tool == "" {
				return fmt.Errorf("node %q: tool is required", id)
			}
		case TypeSubgraph:
			if node.Graph == "" {
				return fmt.Errorf("node %q: graph is required", id)
			}
		case TypeParallel:
			if len(node.Nodes) == 0 {
				return fmt.Errorf("node %q: parallel nodes are required", id)
			}
			for _, child := range node.Nodes {
				if _, ok := g.Nodes[child]; !ok {
					return fmt.Errorf("node %q: unknown parallel child %q", id, child)
				}
			}
		case TypeRouter, TypeJoin:
		case "":
			return fmt.Errorf("node %q: type cannot be inferred", id)
		default:
			return fmt.Errorf("node %q: unsupported type %q", id, typ)
		}
		if node.Timeout != "" {
			if duration, err := time.ParseDuration(node.Timeout); err != nil || duration <= 0 {
				return fmt.Errorf("node %q: invalid timeout %q", id, node.Timeout)
			}
		}
	}
	for _, edge := range g.Edges {
		if !validNode(edge.From) || !validNode(edge.To) {
			return fmt.Errorf("edge %q -> %q references an unknown node", edge.From, edge.To)
		}
		if edge.To == NodeStart || edge.From == NodeEnd {
			return fmt.Errorf("invalid edge %q -> %q", edge.From, edge.To)
		}
	}
	for source, routes := range g.Routes {
		if !validNode(source) {
			return fmt.Errorf("routes for unknown node %q", source)
		}
		otherwise := false
		for _, route := range routes {
			if route.To == "" || !validNode(route.To) {
				return fmt.Errorf("route from %q references unknown node %q", source, route.To)
			}
			if route.Otherwise {
				if otherwise {
					return fmt.Errorf("routes for %q contain multiple otherwise branches", source)
				}
				otherwise = true
			} else if route.When == "" {
				return fmt.Errorf("route from %q requires when or otherwise", source)
			}
		}
	}
	for name, field := range g.State {
		if !validStateType(field.Type) {
			return fmt.Errorf("state %q has unsupported type %q", name, field.Type)
		}
		if field.Default != nil && !stateTypeMatches(field.Type, field.Default) {
			return fmt.Errorf("state %q default does not match type %q", name, field.Type)
		}
	}
	return nil
}

func (g *Graph) ValidateState(input State) error {
	for name, value := range input {
		if field, ok := g.State[name]; ok && value != nil && !stateTypeMatches(field.Type, value) {
			return fmt.Errorf("state %q input does not match type %q", name, field.Type)
		}
	}
	return nil
}

func validStateType(typ string) bool {
	switch typ {
	case "", "any", "string", "boolean", "number", "integer", "object", "array":
		return true
	default:
		return false
	}
}

func stateTypeMatches(typ string, value any) bool {
	switch typ {
	case "", "any":
		return true
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		switch value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
			return true
		}
	case "integer":
		switch value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			return true
		}
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	}
	return false
}
