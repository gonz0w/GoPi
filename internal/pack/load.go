package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forge/internal/config"
	"gopkg.in/yaml.v3"
)

type Registry struct {
	artifactViews map[string]ArtifactView
	packs         []*Pack
	skills        map[string]Skill
	commands      map[string]Command
	commandPacks  map[string]string
	views         map[string]View
	cmdOrder      []string
	diagnostics   []string
}

func Load(dirs ...string) (*Registry, error) {
	r := &Registry{
		skills:       map[string]Skill{},
		commands:     map[string]Command{},
		commandPacks: map[string]string{},
		views:        map[string]View{},
	}
	seen := map[string]string{}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p, err := loadPack(filepath.Join(dir, e.Name()))
			if err != nil && !os.IsNotExist(err) {
				r.diagnostics = append(r.diagnostics, fmt.Sprintf("pack %q ignored: cannot read or decode pack.yaml", e.Name()))
			}
			if err != nil || p == nil || p.Manifest.ID == "" {
				continue
			}
			if first := seen[p.Manifest.ID]; first != "" {
				r.diagnostics = append(r.diagnostics, fmt.Sprintf("pack %q from %s ignored; already loaded from %s", p.Manifest.ID, p.Dir, first))
				continue
			}
			seen[p.Manifest.ID] = p.Dir
			r.add(p)
		}
	}
	return r, nil
}

func (r *Registry) add(p *Pack) {
	r.packs = append(r.packs, p)
	r.registerArtifacts(p.Manifest.ID, &p.artifacts)
	p.artifacts = yaml.Node{}
	for id, s := range p.Skills {
		r.skills[id] = s
	}
	commandIDs := make([]string, 0, len(p.Commands))
	for id := range p.Commands {
		commandIDs = append(commandIDs, id)
	}
	sort.Strings(commandIDs)
	for _, id := range commandIDs {
		c := p.Commands[id]
		slash := normalizeSlash(c.Slash)
		if slash == "" {
			slash = "/" + c.ID
		}
		c.Slash = slash
		if owner := r.commandPacks[slash]; owner != "" {
			r.diagnostics = append(r.diagnostics, fmt.Sprintf("command %s from pack %q ignored; already provided by pack %q", slash, p.Manifest.ID, owner))
			continue
		}
		r.commands[slash] = c
		r.commandPacks[slash] = p.Manifest.ID
		r.cmdOrder = append(r.cmdOrder, slash)
	}
	for id, v := range p.Views {
		r.views[id] = v
	}
}

func (r *Registry) Packs() []*Pack                { return r.packs }
func (r *Registry) Skill(id string) (Skill, bool) { s, ok := r.skills[id]; return s, ok }
func (r *Registry) View(id string) (View, bool)   { v, ok := r.views[id]; return v, ok }
func (r *Registry) Diagnostics() []string         { return append([]string(nil), r.diagnostics...) }
func (r *Registry) Command(slash string) (Command, bool) {
	c, ok := r.commands[normalizeSlash(slash)]
	return c, ok
}

func (r *Registry) Commands() []Command {
	out := make([]Command, 0, len(r.cmdOrder))
	seen := map[string]bool{}
	for _, s := range r.cmdOrder {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, r.commands[s])
	}
	return out
}

func (r *Registry) LaunchItems() []LaunchItem {
	var out []LaunchItem
	if r == nil {
		return out
	}
	for _, p := range r.packs {
		for _, l := range p.Launch {
			if l.Slash == "" {
				continue
			}
			if !strings.HasPrefix(l.Slash, "/") {
				l.Slash = "/" + l.Slash
			}
			out = append(out, l)
		}
	}
	return out
}

func (r *Registry) Requires() []Require {
	var out []Require
	if r == nil {
		return out
	}
	for _, p := range r.packs {
		out = append(out, p.Requires...)
	}
	return out
}

func (r *Registry) ApplySkills(base string, names []string) string {
	text, _ := r.ApplySkillsWithCount(base, names)
	return text
}

func (r *Registry) ApplySkillsWithCount(base string, names []string) (string, int) {
	var parts []string
	if strings.TrimSpace(base) != "" {
		parts = append(parts, base)
	}
	added := map[string]bool{}
	add := func(s Skill) {
		if added[s.ID] || strings.TrimSpace(s.Prompt) == "" {
			return
		}
		added[s.ID] = true
		parts = append(parts, s.Prompt)
	}
	ids := make([]string, 0, len(r.skills))
	for id := range r.skills {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		s := r.skills[id]
		if s.Always {
			add(s)
		}
	}
	for _, name := range names {
		if s, ok := r.skills[name]; ok {
			add(s)
		}
	}
	return strings.Join(parts, "\n\n"), len(added)
}

func (r *Registry) ApplySkillTools(base []string, names []string) []string {
	out := append([]string(nil), base...)
	seen := map[string]bool{}
	for _, name := range out {
		seen[name] = true
	}
	add := func(skill Skill) {
		for _, name := range skill.Tools {
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	ids := make([]string, 0, len(r.skills))
	for id := range r.skills {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if skill := r.skills[id]; skill.Always {
			add(skill)
		}
	}
	for _, name := range names {
		if skill, ok := r.skills[name]; ok {
			add(skill)
		}
	}
	return out
}

func (r *Registry) MergeInto(cfg *config.Config) {
	if cfg.Agents == nil {
		cfg.Agents = map[string]config.Agent{}
	}
	if cfg.Policies == nil {
		cfg.Policies = map[string]config.Policy{}
	}
	for _, p := range r.packs {
		for name, a := range p.Agents {
			if _, exists := cfg.Agents[name]; !exists {
				cfg.Agents[name] = a
			}
		}
		for name, pol := range p.Policies {
			if _, exists := cfg.Policies[name]; !exists {
				cfg.Policies[name] = pol
			}
		}
	}
}

func (r *Registry) WorkflowPath(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	base := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(name), ".yaml"), ".yml")
	for _, p := range r.packs {
		if path, ok := p.Workflows[base]; ok {
			return path
		}
		if path, ok := p.Workflows[name]; ok {
			return path
		}
	}
	return ""
}

func (r *Registry) HelpDirs() []string {
	var dirs []string
	for _, p := range r.packs {
		if p.HelpDir != "" {
			dirs = append(dirs, p.HelpDir)
		}
	}
	return dirs
}

func (r *Registry) PackDirs() []string {
	var dirs []string
	for _, p := range r.packs {
		dirs = append(dirs, p.Dir)
	}
	return dirs
}

func loadPack(dir string) (*Pack, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "pack.yaml"))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Manifest  `yaml:",inline"`
		Artifacts yaml.Node `yaml:"artifact_views"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	man := doc.Manifest
	if man.ID == "" {
		man.ID = filepath.Base(dir)
	}
	p := &Pack{
		Manifest:  man,
		artifacts: doc.Artifacts,
		Dir:       dir,
		Agents:    map[string]config.Agent{},
		Policies:  map[string]config.Policy{},
		Skills:    map[string]Skill{},
		Commands:  map[string]Command{},
		Views:     map[string]View{},
		Workflows: map[string]string{},
		HelpDir:   filepath.Join(dir, "help"),
		Launch:    man.Launch,
		Requires:  man.Requires,
	}
	loadYAMLMap(filepath.Join(dir, "agents"), func(id string, raw []byte) {
		var a config.Agent
		if yaml.Unmarshal(raw, &a) == nil && a.Model != "" {
			p.Agents[id] = a
		}
	})
	loadYAMLMap(filepath.Join(dir, "policies"), func(id string, raw []byte) {
		var pol config.Policy
		if yaml.Unmarshal(raw, &pol) == nil {
			p.Policies[id] = pol
		}
	})
	loadYAMLMap(filepath.Join(dir, "skills"), func(id string, raw []byte) {
		var s Skill
		if yaml.Unmarshal(raw, &s) == nil {
			if s.ID == "" {
				s.ID = id
			}
			p.Skills[s.ID] = s
		}
	})
	loadYAMLMap(filepath.Join(dir, "commands"), func(id string, raw []byte) {
		var c Command
		if yaml.Unmarshal(raw, &c) == nil {
			if c.ID == "" {
				c.ID = id
			}
			p.Commands[c.ID] = c
		}
	})
	loadYAMLMap(filepath.Join(dir, "views"), func(id string, raw []byte) {
		var v View
		if yaml.Unmarshal(raw, &v) == nil {
			if v.ID == "" {
				v.ID = id
			}
			if v.Source.Key == "" {
				v.Source.Key = "items"
			}
			if v.Source.IDField == "" {
				v.Source.IDField = "id"
			}
			p.Views[v.ID] = v
		}
	})
	wfDir := filepath.Join(dir, "workflows")
	entries, err := os.ReadDir(wfDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !isYAML(e.Name()) {
				continue
			}
			id := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".yml")
			p.Workflows[id] = filepath.Join(wfDir, e.Name())
		}
	}
	return p, nil
}

func loadYAMLMap(dir string, fn func(id string, raw []byte)) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		id := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".yml")
		fn(id, raw)
	}
}

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

func normalizeSlash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return strings.ToLower(s)
}
