package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"forge/internal/event"
)

func PrintEvents(w io.Writer, ch <-chan event.Event) {
	if w == nil {
		w = os.Stdout
	}
	var open bool
	for ev := range ch {
		ev = event.Sanitize(ev)
		switch ev.Type {
		case event.ModelTextDelta:
			fmt.Fprint(w, strField(ev.Data, "text"))
			open = true
		case event.ModelToolCall, event.ToolStarted:
			if open {
				fmt.Fprintln(w)
				open = false
			}
			name := strField(ev.Data, "name")
			if name == "" {
				name = strField(ev.Data, "tool")
			}
			fmt.Fprintf(w, "\n● %s\n", name)
		case event.ToolOutput:
			text := strings.TrimSpace(strField(ev.Data, "output"))
			if text != "" {
				for _, line := range strings.Split(text, "\n") {
					fmt.Fprintf(w, "  %s\n", line)
				}
			}
		case event.ToolFailed, event.ErrorEvent:
			if open {
				fmt.Fprintln(w)
				open = false
			}
			fmt.Fprintf(w, "✗ %s\n", first(strField(ev.Data, "error"), strField(ev.Data, "reason")))
		case event.PolicyDenied:
			fmt.Fprintf(w, "✗ policy: %s\n", strField(ev.Data, "reason"))
		case event.GraphNodeStarted:
			fmt.Fprintf(w, "● %s\n", strField(ev.Data, "node"))
		case event.GraphRoute:
			fmt.Fprintf(w, "  → %s\n", strField(ev.Data, "to"))
		case event.AgentCompleted, event.GraphCompleted:
			if open {
				fmt.Fprintln(w)
				open = false
			}
		}
	}
	if open {
		fmt.Fprintln(w)
	}
}

func strField(raw json.RawMessage, key string) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

func first(xs ...string) string {
	for _, s := range xs {
		if s != "" {
			return s
		}
	}
	return ""
}
