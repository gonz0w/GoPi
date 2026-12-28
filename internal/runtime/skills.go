package runtime

import (
	"crypto/sha256"
	"strings"

	"forge/internal/agent"
	"forge/internal/eval"
)

// Additional bodies require reviewed evidence for this role and prompt.
// Project config and model output cannot supply scores.
type skillKey struct {
	agent, profile, provider, model, id string
	prompt                              [32]byte
}
type skillEvidence map[skillKey]eval.SkillAttachEvidence

func (rt *Runtime) candidateKey(ag agent.Agent, id, body string) skillKey {
	provider, model := rt.modelTelemetry(ag)
	return skillKey{ag.Name, ag.Model, provider, model, id, sha256.Sum256([]byte(ag.SystemPrompt + "\n\n" + body))}
}

func (rt *Runtime) applySkills(ag *agent.Agent) {
	for _, p := range rt.Packs.Packs() {
		if p.Manifest.ID != "prime-directive" {
			continue
		}
		role, ok := p.Agents[ag.Name]
		if !ok {
			continue
		}
		// Prime Directive tools come only from the agent declaration.
		var menu []string
		var primary string
		seen := map[string]bool{}
		for _, id := range ag.Skills {
			skill, ok := p.Skills[id]
			if !ok || seen[id] || skill.Always || strings.TrimSpace(skill.Prompt) == "" {
				continue
			}
			seen[id] = true
			menu = append(menu, id+" - "+strings.Join(strings.Fields(skill.Description), " "))
			if len(role.Skills) > 0 && id == role.Skills[0] {
				primary = skill.Prompt
			}
		}
		if len(menu) == 0 {
			return
		}
		ag.SkillMenu = len(menu)
		ag.SystemPrompt += "\n\nRole skills\n" + strings.Join(menu, "\n")
		if primary == "" {
			return
		}
		ag.SkillBodies++
		ag.SystemPrompt += "\n\n" + primary
		for _, id := range ag.Skills {
			if !seen[id] || id == role.Skills[0] {
				continue
			}
			body := p.Skills[id].Prompt
			key := rt.candidateKey(*ag, id, body)
			if eval.SkillAttach(rt.skillEvidence[key]).Attach {
				ag.SkillBodies++
				ag.SystemPrompt += "\n\n" + body
				break
			}
		}
		return
	}
	ag.SystemPrompt, ag.SkillBodies = rt.Packs.ApplySkillsWithCount(ag.SystemPrompt, ag.Skills)
	ag.Tools = rt.Packs.ApplySkillTools(ag.Tools, ag.Skills)
}
