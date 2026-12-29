package logic

import (
	"slices"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
)

func either(s api.ScopeSupportDto) bool { return s.Global || s.Project }

func inScope(s api.ScopeSupportDto, scope string) bool {
	if scope == "project" {
		return s.Project
	}
	return s.Global
}

func SupportsMcp(a api.AgentInfo) bool { return either(a.Capabilities.MCP.Scopes) }

func SupportsMcpScope(a api.AgentInfo, scope string) bool {
	return inScope(a.Capabilities.MCP.Scopes, scope)
}

func SupportsMcpTransport(a api.AgentInfo, t *api.TransportDto) bool {
	switch {
	case t == nil:
		return false
	case t.Type == "stdio":
		return a.Capabilities.MCP.Stdio
	}
	return a.Capabilities.MCP.Remote
}

func SupportsSkill(a api.AgentInfo) bool { return either(a.Capabilities.Skills.Scopes) }

func SupportsSkillScope(a api.AgentInfo, scope string) bool {
	return inScope(a.Capabilities.Skills.Scopes, scope)
}

func SupportsSkillMutation(a api.AgentInfo, scope string) bool {
	if scope == "global" {
		return a.Capabilities.Skills.MutableGlobal
	}
	return a.Capabilities.Skills.MutableProject
}

func SupportsSubAgent(a api.AgentInfo) bool { return either(a.Capabilities.SubAgents.Scopes) }

func SupportsSubAgentScope(a api.AgentInfo, scope string) bool {
	return inScope(a.Capabilities.SubAgents.Scopes, scope)
}

// Coverage is the answer of skills/coverage by agent id.
type Coverage map[string]api.AgentSkillCoverageDto

// SelectionGroup is the agents one checkbox stands for.
type SelectionGroup struct {
	Members []string `json:"members"`
	Shared  bool     `json:"shared"`
}

// GroupAgentsBySlot groups the installable agents that need a link by the slot
// they share.
func GroupAgentsBySlot(installable []string, coverage Coverage) []SelectionGroup {
	linkable := filter(installable, func(id string) bool { return coverage[id].NeedsLink })
	claimed := map[string]bool{}
	groups := []SelectionGroup{}
	for _, id := range linkable {
		if claimed[id] {
			continue
		}
		members := []string{id}
		members = append(members, filter(coverage[id].SharedWith, func(peer string) bool {
			return slices.Contains(linkable, peer) && !claimed[peer]
		})...)
		for _, member := range members {
			claimed[member] = true
		}
		groups = append(groups, SelectionGroup{members, len(members) > 1})
	}
	return groups
}

func skillSlot(a api.AgentInfo, scope string) string {
	slot := a.SkillsPaths.GlobalWrite
	if scope == "project" {
		slot = a.SkillsPaths.ProjectWrite
	}
	if slot == nil {
		return ""
	}
	return *slot
}

// SlotPeers are those of agents that get their skills through the same folder as
// id, itself included: they have a skill together or not at all.
func SlotPeers(agents []api.AgentInfo, id, scope string) []string {
	slot := ""
	for _, a := range agents {
		if a.ID == id {
			slot = skillSlot(a, scope)
		}
	}
	out := []string{}
	for _, a := range agents {
		if a.ID == id || slot != "" && skillSlot(a, scope) == slot {
			out = append(out, a.ID)
		}
	}
	return out
}

// SlotCoverage is what SlotPeers says of agents, for what works on a Coverage.
func SlotCoverage(agents []api.AgentInfo, scope string) Coverage {
	out := Coverage{}
	for _, a := range agents {
		peers := filter(SlotPeers(agents, a.ID, scope), func(id string) bool { return id != a.ID })
		out[a.ID] = api.AgentSkillCoverageDto{NeedsLink: true, SharedWith: peers}
	}
	return out
}

// OncePerSlot keeps the first of ids for each folder written: a request for each
// agent would find the link the one before it made, and fail.
func OncePerSlot(agents []api.AgentInfo, ids []string, scope string) []string {
	out := []string{}
	for _, id := range ids {
		if !slices.ContainsFunc(SlotPeers(agents, id, scope), func(peer string) bool { return slices.Contains(out, peer) }) {
			out = append(out, id)
		}
	}
	return out
}

// ExpandSelection adds the installable agents sharing a slot with a selected one.
func ExpandSelection(selected []string, coverage Coverage, installable []string) []string {
	out := []string{}
	for _, id := range selected {
		out = union(out, []string{id}, filter(coverage[id].SharedWith, func(peer string) bool {
			return slices.Contains(installable, peer)
		}))
	}
	return out
}

// ChangeSharedSelection applies the difference between selected and next to
// whole slots.
func ChangeSharedSelection(selected, next []string, coverage Coverage, ids []string) []string {
	result := map[string]bool{}
	for _, id := range selected {
		result[id] = true
	}
	for _, id := range ids {
		on := slices.Contains(next, id)
		if slices.Contains(selected, id) == on {
			continue
		}
		for _, peer := range ExpandSelection([]string{id}, coverage, ids) {
			result[peer] = on
		}
	}
	return filter(ids, func(id string) bool { return result[id] })
}
