package uiyaml

import "strings"

// Diagnostic identifies a declarative UI problem without discarding its source.
type Diagnostic struct {
	Source  string
	Path    string
	Message string
}

func (d Diagnostic) Error() string {
	location := strings.TrimSpace(d.Source)
	if d.Path != "" {
		if location != "" {
			location += ":"
		}
		location += d.Path
	}
	if location == "" {
		return d.Message
	}
	return location + ": " + d.Message
}
