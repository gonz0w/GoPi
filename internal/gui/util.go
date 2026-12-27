package gui

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"forge/internal/connect"
	"forge/internal/graph"
	"forge/internal/pack"
)

func strField(raw json.RawMessage, key string) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

func meta(m map[string]string, k string) string {
	if m == nil {
		return ""
	}
	return m[k]
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func clipRunes(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

func displayIdentifier(value string) string {
	value = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ", ".", " ").Replace(value))
	if value == "" {
		return ""
	}
	words := strings.Fields(value)
	for i, word := range words {
		if word != "" {
			first, size := utf8.DecodeRuneInString(word)
			words[i] = strings.ToUpper(string(first)) + word[size:]
		}
	}
	return strings.Join(words, " ")
}

func workflowStepLabel(data map[string]any) string {
	node := displayIdentifier(stringValue(data, "node"))
	switch stringValue(data, "type") {
	case "agent":
		if actor := displayIdentifier(stringValue(data, "agent")); actor != "" {
			return actor + " - " + node
		}
	case "tool":
		if toolName := displayIdentifier(stringValue(data, "tool")); toolName != "" {
			return node + " - " + toolName
		}
	}
	return node
}

func commandInput(cmd pack.Command, args string) graph.State {
	id := ""
	if f := strings.Fields(args); len(f) > 0 {
		id = f[0]
	}
	input := graph.State{}
	if len(cmd.Input) > 0 {
		for k, v := range cmd.Input {
			s := strings.ReplaceAll(fmt.Sprint(v), "{{id}}", id)
			s = strings.ReplaceAll(s, "{{args}}", args)
			input[k] = s
		}
		return input
	}
	if args != "" {
		input["id"] = id
		input["args"] = args
		input["task"] = args
	}
	return input
}

func expandNext(tmpl, id string) string {
	if tmpl == "" {
		return ""
	}
	s := strings.ReplaceAll(tmpl, "{{id}}", id)
	if !strings.HasPrefix(strings.ToLower(s), "next:") {
		s = "next: " + s
	}
	return s
}

func stateID(input graph.State) string {
	if input == nil {
		return ""
	}
	for _, k := range []string{"id", "milestone_id", "item_id"} {
		if v, ok := input[k]; ok {
			s := fmt.Sprint(v)
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func idField(v pack.View) string {
	if v.Source.IDField != "" {
		return v.Source.IDField
	}
	return "id"
}

func actionHelp(v pack.View) string {
	var parts []string
	for _, a := range v.Actions {
		if a.Key == "" || a.Key == "enter" {
			continue
		}
		parts = append(parts, a.Key+":"+a.ID)
	}
	return strings.Join(parts, "  ")
}

func authID(a connect.AuthSpec) string {
	if a.ID != "" {
		return a.ID
	}
	return a.Type
}

func authOf(spec connect.Spec, id string) (connect.AuthSpec, error) {
	for _, a := range spec.Auth {
		if a.ID == id || a.Type == id {
			return a, nil
		}
	}
	return connect.AuthSpec{}, fmt.Errorf("unknown auth %s", id)
}

func formatItem(it pack.Item) string {
	var b strings.Builder
	keys := []string{"id", "priority", "title", "status", "done_when", "item_ids", "notes", "created"}
	seen := map[string]bool{}
	for _, k := range keys {
		if v, ok := it[k]; ok {
			fmt.Fprintf(&b, "%s: %v\n", k, v)
			seen[k] = true
		}
	}
	for k, v := range it {
		if !seen[k] {
			fmt.Fprintf(&b, "%s: %v\n", k, v)
		}
	}
	return strings.TrimSpace(b.String())
}
