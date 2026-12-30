package page

// components/unified-resource-list.tsx: everything a project has, in one list.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// ResourceData is what a Resources list shows.
type ResourceData struct {
	Mcps      []api.McpResponse
	Skills    []api.SkillResponse
	SubAgents []api.SubAgentResponse
	// Sources is the source the lock records for each skill name.
	Sources                    map[string]string
	Updates                    []api.SkillUpdateResponse
	StarredSkills, StarredMcps []string
	Loading, Refreshing        bool
}

// Resources is the list column of a project: MCP servers, skills and
// sub-agents.
type Resources struct {
	Env   *Env
	Query *ui.Signal[string]
	// Data is read, and followed, as the list is made.
	Data func() ResourceData
	// Mcps and Skills are what is checked, in one mode.
	Mcps, Skills *Selection
	// Shown is what the page shows, followed: an "mcp", a "skill" or a
	// "sub-agent" and its key. OnShow is asked to change it, to "" for nothing.
	Shown  func() (kind, key string)
	OnShow func(kind, key string)
	// OnCreateMcp gets "manual" or "import", OnCreateSkill "local", "import" or
	// "github". A nil OnCreateSubAgent leaves its section out of the menu.
	OnCreateMcp, OnCreateSkill func(kind string)
	OnCreateSubAgent           func()
	OnRefresh                  func()
	// OnDelete, when not nil, offers deleting what is checked.
	OnDelete     func()
	OnViewSource func(source string)

	skills *SkillList
}

type subAgentGroup struct {
	key   string
	items []api.SubAgentResponse
}

// visibleSubAgents merges those that say the same, and keeps the groups a
// usable agent has.
func visibleSubAgents(all []api.SubAgentResponse, usable func(string) bool) []subAgentGroup {
	var out []subAgentGroup
	at := map[string]int{}
	for _, a := range all {
		key := logic.SubAgentMergeKey(a)
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			out = append(out, subAgentGroup{key: key})
		}
		out[i].items = append(out[i].items, a)
	}
	return slices.DeleteFunc(out, func(g subAgentGroup) bool {
		return !slices.ContainsFunc(g.items, func(a api.SubAgentResponse) bool {
			agent := text(a.Agent)
			return agent == "" || usable(agent)
		})
	})
}

// selected is whether the page shows the resource, or a click with a modifier
// checked it before the mode is on, which the check boxes of the mode then say.
func (r *Resources) selected(l *Selection, kind, key string) bool {
	return r.shown(kind) == key || !l.On() && l.Has(key)
}

// shown is the key of what the page shows when it is of kind.
func (r *Resources) shown(kind string) string {
	if of, key := r.Shown(); of == kind {
		return key
	}
	return ""
}

func (r *Resources) click(l *Selection, kind, key string, ordered []string, mods ui.Modifiers, grouped bool) {
	switch chosen, single := l.Click(key, r.shown(kind), ordered, mods, grouped); {
	case !single:
	case len(chosen) == 1:
		r.OnShow(kind, chosen[0])
	default:
		r.OnShow("", "")
	}
}

func (r *Resources) parts() (ResourceData, Agents, []McpGroup, []SkillGroup, []subAgentGroup) {
	d, a := r.Data(), r.Env.Agents()
	return d, a, GroupMcps(d.Mcps, a.Usable), GroupSkills(d.Skills, a.Usable), visibleSubAgents(d.SubAgents, a.Usable)
}

// Show makes the column. Its parent is a row that stretches what it holds.
func (r *Resources) Show() {
	t := r.Env.T
	c := ui.Current()
	r.skills = &SkillList{
		T: t,
		Data: func() SkillListData {
			d, a := r.Data(), r.Env.Agents()
			return SkillListData{
				Groups: GroupSkills(d.Skills, a.Usable), Sources: d.Sources, Updates: d.Updates,
				Starred: d.StarredSkills, Query: r.Query.Get(), Agents: a,
			}
		},
		Selected: func(name string) bool { return r.selected(r.Skills, "skill", name) },
		Checks:   r.Skills,
		Click: func(name string, ordered []string) {
			r.click(r.Skills, "skill", name, ordered, c.Modifiers(), true)
		},
		Changed:      r.Env.Changed,
		OnViewSource: r.OnViewSource,
	}
	TourAnchor(r.Env, "project-resources", ui.Column()).Style(
		s.Width(320), s.NoShrink(true), s.PaddingTop(kit.Space3), s.Align(s.Stretch), s.BorderWidth(0, 1, 0, 0), s.BorderColor(kit.Border),
	).Children(func() {
		TourAnchor(r.Env, "project-search", ui.Column()).Style(s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			SearchHeader(r.Query, t.T("searchResources"), r.actions)
		})
		// Outside the scroll view, which is as high as what it holds.
		kit.DynamicOn(func() bool { return r.Data().Loading }, func(loading bool) {
			if loading {
				kit.SkeletonRows()
				return
			}
			ui.ScrollView().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() { ui.Dynamic(r.body) })
		})
		// As OnDelete finds them: those of agents out of use go too.
		every := func(string) bool { return true }
		checked := func() (mcps []McpGroup, skills []string) {
			// A modifier may check several outside the mode.
			if !r.Mcps.On() {
				return nil, nil
			}
			d := r.Data()
			mcps = slices.DeleteFunc(GroupMcps(d.Mcps, every), func(g McpGroup) bool { return !r.Mcps.Has(g.Key) })
			for _, g := range GroupSkills(d.Skills, every) {
				if r.Skills.Has(g.Name) {
					skills = append(skills, g.Name)
				}
			}
			return mcps, skills
		}
		count := func() int {
			mcps, skills := checked()
			return len(mcps) + len(skills)
		}
		hidden := func() int {
			mcps, skills := checked()
			d, a := r.Data(), r.Env.Agents()
			listed := RankMcps(GroupMcps(d.Mcps, a.Usable), r.Query.Get())
			mcps = slices.DeleteFunc(mcps, func(g McpGroup) bool {
				return slices.ContainsFunc(listed, func(x McpGroup) bool { return x.Key == g.Key })
			})
			return len(mcps) + r.skills.Hidden(skills)
		}
		if r.OnDelete != nil {
			FloatingBar(t, count, hidden, nil, nil, r.OnDelete)
		}
	})
}

func (r *Resources) actions() {
	t := r.Env.T
	TourAnchor(r.Env, "project-multi-select", ui.Row()).Children(func() { r.Mcps.Button(t) })
	items := []kit.MenuItem{
		{Header: t.T("mcpServers"), Icon: "Server"},
		{Label: t.T("manualCreation"), Icon: "Plus", Indent: true, OnClick: func() { r.OnCreateMcp("manual") }},
		{Label: t.T("importFromJson"), Icon: "ArrowDownTray", Indent: true, OnClick: func() { r.OnCreateMcp("import") }},
		{Separator: true},
		{Header: t.T("skills"), Icon: "BookOpen"},
		{Label: t.T("createCustomSkill"), Icon: "CommandLine", Indent: true, OnClick: func() { r.OnCreateSkill("local") }},
		{Label: t.T("importFromFile"), Icon: "ArrowDownTray", Indent: true, OnClick: func() { r.OnCreateSkill("import") }},
		{Label: t.T("importRemoteSource"), Icon: "GitHub", Indent: true, OnClick: func() { r.OnCreateSkill("github") }},
	}
	if r.OnCreateSubAgent != nil {
		items = append(items,
			kit.MenuItem{Separator: true},
			kit.MenuItem{Header: t.T("subAgents"), Icon: "CpuChip"},
			kit.MenuItem{Label: t.T("createSubAgent"), Icon: "Plus", Indent: true, OnClick: r.OnCreateSubAgent},
		)
	}
	kit.Dropdown(TourAnchor(r.Env, "project-add-resource", kit.IconButton("Plus", 16, 32, kit.Muted, t.T("add"), nil)), items)
	kit.IconButtonBusy("ArrowPath", 16, 32, kit.Muted, t.T("refreshResources"), func() bool { return r.Data().Refreshing }, r.OnRefresh)
}

func (r *Resources) body() {
	t := r.Env.T
	d, a, mcps, skills, subAgents := r.parts()
	query := r.Query.Get()
	if len(mcps) > 0 {
		SectionHeader(kit.HueMCP, "Server", t.T("mcpServers"), len(mcps))
		c := ui.Current()
		McpList(t, a, ShownMcps(mcps, query, d.StarredMcps), d.StarredMcps, "", func(key string) bool { return r.selected(r.Mcps, "mcp", key) }, r.Mcps, func(key string, ordered []string) {
			r.click(r.Mcps, "mcp", key, ordered, c.Modifiers(), false)
		})
	}
	if len(skills) > 0 {
		SectionHeader(kit.HueSkill, "BookOpen", t.T("skills"), len(skills))
		r.skills.Inline()
	}
	if len(subAgents) > 0 {
		SectionHeader(kit.HueSubAgent, "CpuChip", t.T("subAgents"), len(subAgents))
		ui.Column().Style(s.Padding(0, kit.Space3, kit.Space3), s.Gap(kit.Space1), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			for _, g := range subAgents {
				name := g.items[0].Name
				if !strings.Contains(strings.ToLower(name), strings.ToLower(query)) {
					continue
				}
				Entry(name, text(g.items[0].Description), func() bool { return r.shown("sub-agent") == g.key }, Choice{}, func() {
					r.Mcps.Clear()
					r.OnShow("sub-agent", g.key)
				}, func() {
					kit.Monogram(kit.HueSubAgent, name, 32)
				}, func() {}).Key(g.key)
			}
		})
	}
	if len(mcps)+len(skills)+len(subAgents) == 0 {
		ui.Column().Style(s.Padding(kit.Space6, kit.Space3), s.Gap(kit.Space1), s.Align(s.Center)).Children(func() {
			if query == "" {
				kit.Text(t.T("noProjectResources"), kit.TextSm, kit.LineSm, kit.Muted)
				return
			}
			kit.Text(t.T("noResourcesMatch"), kit.TextSm, kit.LineSm, kit.Muted)
			kit.Text("“"+query+"”", kit.TextXS, kit.LineXS, kit.Muted)
		})
	}
}
