package knowledge

func extractLife(g *graph, snap LifeSnapshot, files []IndexedFile) {
	indexed := make(map[string]struct{}, len(files))
	for _, f := range files {
		if f.Path != "" {
			indexed[f.Path] = struct{}{}
		}
	}
	if snap.ProjectID != "" {
		g.addNode("project", snap.ProjectID, snap.ProjectID)
	}
	for _, b := range snap.Briefs {
		g.addNode("brief", b.ID, b.Label)
		if snap.ProjectID != "" {
			g.addTriple("project", snap.ProjectID, "has_brief", "brief", b.ID)
		}
	}
	for _, r := range snap.Reports {
		g.addNode("research_report", r.ID, r.Label)
		if snap.ProjectID != "" {
			g.addTriple("project", snap.ProjectID, "records", "research_report", r.ID)
		}
	}
	for _, m := range snap.Milestones {
		g.addNode("milestone", m.ID, m.Title)
		if snap.ProjectID != "" {
			g.addTriple("milestone", m.ID, "part_of", "project", snap.ProjectID)
		}
	}
	for _, p := range snap.Phases {
		g.addNode("phase", p.ID, p.Title)
		if p.MilestoneID != "" {
			g.addTriple("phase", p.ID, "part_of", "milestone", p.MilestoneID)
		}
	}
	for _, t := range snap.Tasks {
		g.addNode("task", t.ID, t.Title)
		if t.PhaseID != "" {
			g.addTriple("task", t.ID, "part_of", "phase", t.PhaseID)
		}
		for _, dep := range t.DependsOn {
			g.addTriple("task", t.ID, "depends_on", "task", dep)
		}
	}
	for _, c := range snap.Criteria {
		g.addNode("acceptance_criterion", c.ID, c.Text)
		g.addTriple("acceptance_criterion", c.ID, "part_of", "task", c.TaskID)
		g.addTriple("task", c.TaskID, "has_criterion", "acceptance_criterion", c.ID)
	}
	for _, c := range snap.Claims {
		g.addNode("claim", c.ID, c.ID)
		if c.TaskID != "" {
			g.addTriple("claim", c.ID, "claims", "task", c.TaskID)
		}
	}
	attempts := make(map[string]LifeAttempt, len(snap.Attempts))
	for _, a := range snap.Attempts {
		attempts[a.ID] = a
		g.addNode("attempt", a.ID, a.ID)
		if a.ClaimID != "" {
			g.addTriple("attempt", a.ID, "attempted", "claim", a.ClaimID)
		}
	}
	for _, e := range snap.Evidence {
		label := e.Kind
		if label == "" {
			label = e.ID
		}
		g.addNode("evidence", e.ID, label)
		if e.AttemptID != "" {
			if a, ok := attempts[e.AttemptID]; ok && a.ClaimID != "" {
				g.addTriple("evidence", e.ID, "on_attempt", "claim", a.ClaimID)
			}
		}
		if e.CriterionID != "" {
			g.addTriple("evidence", e.ID, "supports", "acceptance_criterion", e.CriterionID)
		}
		if e.TaskID != "" {
			g.addTriple("evidence", e.ID, "about_task", "task", e.TaskID)
		}
		if e.URI != "" {
			if _, ok := indexed[e.URI]; ok {
				g.addTriple("evidence", e.ID, "uri_file", "file", e.URI)
			}
		}
	}
	for _, v := range snap.Verifications {
		g.addNode("verification_result", v.ID, v.ID)
		if v.TaskID != "" {
			g.addTriple("verification_result", v.ID, "verifies", "task", v.TaskID)
		}
	}
	for _, j := range snap.Journal {
		g.addNode("decision", j.ID, j.ToStatus)
		if j.EntityType != "" && j.EntityID != "" {
			g.addTriple("decision", j.ID, "decides", j.EntityType, j.EntityID)
		}
	}
}
