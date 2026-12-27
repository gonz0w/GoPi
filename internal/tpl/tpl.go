package tpl

import (
	"fmt"
	"regexp"
	"strings"
)

var token = regexp.MustCompile(`\{\{\s*([^}]+?)\s*\}\}`)

func Expand(s string, vars map[string]any) string {
	if s == "" || vars == nil {
		return s
	}
	return token.ReplaceAllStringFunc(s, func(m string) string {
		parts := token.FindStringSubmatch(m)
		if len(parts) < 2 {
			return m
		}
		v, ok := Lookup(vars, strings.TrimSpace(parts[1]))
		if !ok || v == nil {
			return ""
		}
		return fmt.Sprint(v)
	})
}

func Lookup(vars map[string]any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, false
	}
	cur := any(vars)
	for _, p := range strings.Split(path, ".") {
		m, ok := asMap(cur)
		if !ok {
			return nil, false
		}
		cur, ok = m[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func Merge(dst map[string]any, src map[string]any) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	for k, v := range src {
		if existing, ok := asMap(dst[k]); ok {
			if incoming, ok := asMap(v); ok {
				dst[k] = Merge(existing, incoming)
				continue
			}
		}
		dst[k] = v
	}
	return dst
}

func asMap(v any) (map[string]any, bool) {
	switch t := v.(type) {
	case map[string]any:
		return t, true
	default:
		return nil, false
	}
}
