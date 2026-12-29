package logic

// lib/group-agent-plan.ts and lib/skill-agent-filter.ts.

import "slices"

// Install is one agent's copy of a skill; Source is "global" or "project".
type Install struct {
	Agent  string `json:"agent"`
	Source string `json:"source,omitzero"`
}

// InstalledSkill is a skill and where it is installed.
type InstalledSkill struct {
	Name  string    `json:"name"`
	Items []Install `json:"items"`
}

func (s InstalledSkill) agents() []string {
	return union(mapped(s.Items, func(i Install) string { return i.Agent }))
}

// GroupAgentStat counts the skills of a group an agent has; State is all, some
// or none.
type GroupAgentStat struct {
	AgentID   string `json:"agentId"`
	Installed int    `json:"installed"`
	Total     int    `json:"total"`
	State     string `json:"state"`
}

func ComputeGroupAgentStats(skills []InstalledSkill, usable []string) []GroupAgentStat {
	total := len(skills)
	return mapped(usable, func(id string) GroupAgentStat {
		n := len(filter(skills, func(s InstalledSkill) bool { return slices.Contains(s.agents(), id) }))
		state := "some"
		switch n {
		case 0:
			state = "none"
		case total:
			state = "all"
		}
		return GroupAgentStat{id, n, total, state}
	})
}

// SkillAgentDiff compares the checked agents of one skill with the installed
// ones; Labels are adding, removing or installed.
type SkillAgentDiff struct {
	Selected []string          `json:"selected"`
	Added    []string          `json:"added"`
	Removed  []string          `json:"removed"`
	Labels   map[string]string `json:"labels"`
}

// ComputeSkillAgentDiff takes the boxes the user touched in desired; the others
// stay as installed.
func ComputeSkillAgentDiff(usable, installed []string, desired map[string]bool) SkillAgentDiff {
	has := func(id string) bool { return slices.Contains(installed, id) }
	selected := filter(usable, func(id string) bool {
		if on, ok := desired[id]; ok {
			return on
		}
		return has(id)
	})
	on := func(id string) bool { return slices.Contains(selected, id) }
	d := SkillAgentDiff{
		Selected: selected,
		Added:    filter(selected, func(id string) bool { return !has(id) }),
		Removed:  filter(usable, func(id string) bool { return has(id) && !on(id) }),
		Labels:   map[string]string{},
	}
	for _, id := range usable {
		switch {
		case on(id) && !has(id):
			d.Labels[id] = "adding"
		case !on(id) && has(id):
			d.Labels[id] = "removing"
		case on(id):
			d.Labels[id] = "installed"
		}
	}
	return d
}

// WouldOrphanSkill reports a change that removes every current install while
// adding others: the source of the copy would be gone.
func WouldOrphanSkill(installed, added, removed []string) bool {
	return len(added) > 0 && !slices.ContainsFunc(installed, func(id string) bool { return !slices.Contains(removed, id) })
}

type SkillReconcilePlan struct {
	Name        string   `json:"name"`
	SourceAgent string   `json:"sourceAgent"`
	Scope       string   `json:"scope"`
	Added       []string `json:"added"`
	Removed     []string `json:"removed"`
}

// BuildReconcilePlans makes each skill's installs equal to desired.
func BuildReconcilePlans(skills []InstalledSkill, usable, desired []string) []SkillReconcilePlan {
	plans := []SkillReconcilePlan{}
	for _, skill := range skills {
		has := skill.agents()
		added := filter(usable, func(id string) bool { return slices.Contains(desired, id) && !slices.Contains(has, id) })
		removed := filter(usable, func(id string) bool { return !slices.Contains(desired, id) && slices.Contains(has, id) })
		if len(added) == 0 && len(removed) == 0 {
			continue
		}
		plan := SkillReconcilePlan{skill.Name, "claude", "global", added, removed}
		if len(skill.Items) > 0 {
			plan.SourceAgent = skill.Items[0].Agent
			if skill.Items[0].Source == "project" {
				plan.Scope = "project"
			}
		}
		plans = append(plans, plan)
	}
	return plans
}

// FilterByAgent keeps the groups agent holds; "" keeps all.
func FilterByAgent[T any](groups []T, agent string, agents func(T) []string) []T {
	return filter(groups, func(g T) bool { return agent == "" || slices.Contains(agents(g), agent) })
}
