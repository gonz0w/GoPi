package graph

import (
	"encoding/json"
	"strconv"
	"strings"
)

type State map[string]any

func (s State) Get(path string) any {
	if s == nil {
		return nil
	}
	cur := any(map[string]any(s))
	for _, p := range strings.Split(path, ".") {
		m, ok := asMap(cur)
		if !ok {
			return nil
		}
		cur, ok = m[p]
		if !ok {
			return nil
		}
	}
	return cur
}

func (s State) Set(path string, value any) {
	if s == nil {
		return
	}
	parts := strings.Split(path, ".")
	cur := map[string]any(s)
	for i, p := range parts {
		if i == len(parts)-1 {
			cur[p] = value
			return
		}
		next, ok := asMap(cur[p])
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
}

func (s State) Merge(update State) {
	if update == nil {
		return
	}
	for k, v := range update {
		if existing, ok := asMap(s[k]); ok {
			if incoming, ok := asMap(v); ok {
				State(existing).Merge(incoming)
				s[k] = existing
				continue
			}
		}
		s[k] = v
	}
}

func (s State) Snapshot() State {
	b, err := json.Marshal(s)
	if err != nil {
		return State{}
	}
	var out State
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = State{}
	}
	return out
}

func asMap(v any) (map[string]any, bool) {
	switch t := v.(type) {
	case State:
		return map[string]any(t), true
	case map[string]any:
		return t, true
	default:
		return nil, false
	}
}

func AsBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		b, _ := strconv.ParseBool(t)
		return b
	case float64:
		return t != 0
	case int:
		return t != 0
	default:
		return false
	}
}
