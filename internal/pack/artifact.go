package pack

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// ArtifactView narrows presentation choices. It conveys no access to a receipt.
type ArtifactView struct {
	Kind, Title, Icon, Viewer string
	actions                   []string
}

func (v ArtifactView) Allows(action string) bool {
	return slices.Contains(v.actions, action)
}

func (r *Registry) ArtifactView(kind string) (ArtifactView, bool) {
	if r == nil {
		return ArtifactView{}, false
	}
	v, ok := r.artifactViews[kind]
	return v, ok
}

var artifactTitle = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,47}$`)

func artifactFields(n *yaml.Node, names ...string) (map[string]*yaml.Node, bool) {
	if n.Kind != yaml.MappingNode || len(n.Content) != 2*len(names) {
		return nil, false
	}
	fields := map[string]*yaml.Node{}
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.ShortTag() != "!!str" || !slices.Contains(names, key.Value) || fields[key.Value] != nil {
			return nil, false
		}
		fields[key.Value] = n.Content[i+1]
	}
	return fields, true
}

func parseArtifact(n *yaml.Node) (ArtifactView, string) {
	var v ArtifactView
	f, ok := artifactFields(n, "kind", "title", "icon", "viewer", "actions")
	if !ok {
		return v, "expected only kind, title, icon, viewer and actions"
	}
	for _, key := range []string{"kind", "title", "icon", "viewer"} {
		if f[key].Kind != yaml.ScalarNode || f[key].ShortTag() != "!!str" {
			return v, key + " must be text"
		}
	}
	v.Kind, v.Title, v.Icon, v.Viewer = f["kind"].Value, f["title"].Value, f["icon"].Value, f["viewer"].Value
	native := "evidence"
	switch v.Kind {
	case "file":
		native = "preview"
	case "checks", "verification", "validation", "research", "attempt", "pack result":
	default:
		return v, "unknown artifact kind"
	}
	if v.Viewer != native && v.Viewer != "activity" {
		return v, "viewer must be " + native + " or activity"
	}
	if !artifactTitle.MatchString(v.Title) || strings.TrimSpace(v.Title) != v.Title {
		return v, "invalid title (use 1–48 letters, digits, spaces, dots, underscores or hyphens)"
	}
	switch v.Icon {
	case "report", "file", "list":
	default:
		return v, "icon must be report, file or list"
	}
	if f["actions"].Kind != yaml.SequenceNode {
		return v, "actions must be a list"
	}
	for _, a := range f["actions"].Content {
		if a.Kind != yaml.ScalarNode || a.ShortTag() != "!!str" || v.Allows(a.Value) {
			return v, "expected unique action names"
		}
		switch a.Value {
		case "copy":
		case "activity":
			if v.Viewer == "activity" {
				return v, "activity already selected as viewer"
			}
		case "recheck":
			if v.Kind != "file" {
				return v, "recheck requires a file"
			}
		default:
			return v, "unknown action (expected copy, activity or recheck)"
		}
		v.actions = append(v.actions, a.Value)
	}
	return v, ""
}

func (r *Registry) registerArtifacts(id string, n *yaml.Node) {
	if n.Kind == 0 {
		return
	}
	warn := func(node *yaml.Node, reason string) {
		r.diagnostics = append(r.diagnostics, fmt.Sprintf("pack %q artifact_views line %d ignored: %s", id, node.Line, reason))
	}
	f, ok := artifactFields(n, "version", "mappings")
	if !ok || f["version"].ShortTag() != "!!int" || f["version"].Value != "1" || f["mappings"].Kind != yaml.SequenceNode {
		warn(n, "expected version 1 and a mappings list")
		return
	}
	if r.artifactViews == nil {
		r.artifactViews = make(map[string]ArtifactView)
	}
	for _, entry := range f["mappings"].Content {
		v, reason := parseArtifact(entry)
		if reason != "" {
			warn(entry, reason)
			continue
		}
		if _, exists := r.artifactViews[v.Kind]; exists {
			warn(entry, "already mapped kind "+v.Kind)
			continue
		}
		r.artifactViews[v.Kind] = v
	}
}
