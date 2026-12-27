package graph

import (
	"encoding/json"
	"strconv"
	"strings"
)

func EvalRoute(routes []Route, st State) string {
	var otherwise string
	for _, r := range routes {
		if r.Otherwise {
			otherwise = r.To
			continue
		}
		if evalExpr(r.When, st) {
			return r.To
		}
	}
	return otherwise
}

func evalExpr(expr string, st State) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false
	}
	for _, op := range []string{"==", "!=", "<=", ">=", "<", ">"} {
		if i := strings.Index(expr, op); i >= 0 {
			left := strings.TrimSpace(expr[:i])
			right := strings.TrimSpace(expr[i+len(op):])
			lv := resolveVal(left, st)
			rv := parseLiteral(right, st)
			cmp := compare(lv, rv)
			switch op {
			case "==":
				return cmp == 0
			case "!=":
				return cmp != 0
			case "<":
				return cmp < 0
			case ">":
				return cmp > 0
			case "<=":
				return cmp <= 0
			case ">=":
				return cmp >= 0
			}
		}
	}
	return AsBool(resolveVal(expr, st))
}

func resolveVal(expr string, st State) any {
	expr = strings.TrimSpace(expr)
	if strings.HasPrefix(expr, "state.") {
		return st.Get(strings.TrimPrefix(expr, "state."))
	}
	return parseLiteral(expr, st)
}

func parseLiteral(s string, st State) any {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "state.") {
		return st.Get(strings.TrimPrefix(s, "state."))
	}
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	if strings.HasPrefix(s, "\"") && strings.HasSuffix(s, "\"") {
		return strings.Trim(s, "\"")
	}
	if strings.HasPrefix(s, "'") && strings.HasSuffix(s, "'") {
		return strings.Trim(s, "'")
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return n
	}
	return s
}

func compare(a, b any) int {
	if af, ok := asFloat(a); ok {
		if bf, ok := asFloat(b); ok {
			switch {
			case af < bf:
				return -1
			case af > bf:
				return 1
			default:
				return 0
			}
		}
	}
	if ab, ok := a.(bool); ok {
		if bb, ok := b.(bool); ok {
			if ab == bb {
				return 0
			}
			if !ab {
				return -1
			}
			return 1
		}
	}
	as := stringify(a)
	bs := stringify(b)
	return strings.Compare(as, bs)
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case string:
		n, err := strconv.ParseFloat(t, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func stringify(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
