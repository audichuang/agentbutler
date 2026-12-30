package page

// components/mcp-list.tsx: servers merged by what they run.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// McpGroup is the servers that run the same thing, one per agent that has it.
type McpGroup struct {
	Key   string
	Items []api.McpResponse
}

// McpKey names one row whatever else runs the same: what it runs, its name and
// the order of its arguments, which the merge key leaves out.
func McpKey(name string, t api.TransportDto) string {
	return logic.McpMergeKey(t) + "\x00" + name + "\x00" + strings.Join(t.Args, "\x00")
}

// Is reports whether key names the group.
func (g McpGroup) Is(key string) bool {
	return g.Key == key || len(g.Items) > 0 && McpKey(g.Items[0].Name, g.Items[0].Transport) == key
}

// GroupMcps drops the servers of agents that are not usable and merges those of
// one name that run the same, in order of first appearance. The first of several
// names has the merge key alone, as the stars of the React build have it.
func GroupMcps(mcps []api.McpResponse, usable func(string) bool) []McpGroup {
	var out []McpGroup
	// The keys do not depend on who is usable: a list of everyone's servers has
	// to mean the same row by them.
	keys, merged := map[string]string{}, map[string]bool{}
	for _, m := range mcps {
		full, key := McpKey(m.Name, m.Transport), logic.McpMergeKey(m.Transport)
		if keys[full] != "" {
			continue
		}
		if keys[full] = key; merged[key] {
			keys[full] = full
		}
		merged[key] = true
	}
	at := map[string]int{}
	for _, m := range mcps {
		if agent := text(m.Agent); agent != "" && !usable(agent) {
			continue
		}
		full := McpKey(m.Name, m.Transport)
		i, ok := at[full]
		if !ok {
			i = len(out)
			at[full] = i
			out = append(out, McpGroup{Key: keys[full]})
		}
		out[i].Items = append(out[i].Items, m)
	}
	return out
}

// ShownMcps is the list as it shows: what the query keeps in Fuse's order, the
// starred first.
func ShownMcps(groups []McpGroup, query string, starred []string) []McpGroup {
	out := slices.Clone(RankMcps(groups, query))
	slices.SortStableFunc(out, func(a, b McpGroup) int {
		x, y := slices.Contains(starred, a.Key), slices.Contains(starred, b.Key)
		switch {
		case x == y:
			return 0
		case x:
			return -1
		}
		return 1
	})
	return out
}

// McpTile tells a server run here from one reached over the network.
func McpTile(t api.TransportDto, size float32) { kit.HueTile(kit.HueMCP, McpIcon(t), size) }

// McpIcon is the glyph of how a server is reached.
func McpIcon(t api.TransportDto) string {
	if t.Type == "stdio" {
		return "CommandLine"
	}
	return "GlobeAlt"
}

// McpList makes a row for each group, or shows empty (defaulting to
// noServersMatch) when there are none. Selected is followed; checks is what is
// checked in the multi-select mode, and click gets the keys in the order shown.
// The caller scrolls.
func McpList(t i18n.Table, a Agents, groups []McpGroup, starred []string, empty string, selected func(key string) bool, checks *Selection, click func(key string, ordered []string)) {
	if len(groups) == 0 {
		if empty == "" {
			empty = t.T("noServersMatch")
		}
		kit.Text(empty, kit.TextSm, kit.LineSm, kit.Muted).Style(s.Padding(kit.Space6, kit.Space3), s.TextAlign(s.Center))
		return
	}
	keys := make([]string, len(groups))
	for i, g := range groups {
		keys[i] = g.Key
	}
	ui.Column().Style(s.Padding(0, kit.Space3, kit.Space3), s.Gap(kit.Space1), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
		for _, g := range groups {
			first := g.Items[0]
			about := first.Transport.URL
			if first.Transport.Type == "stdio" {
				about = first.Transport.Command + " " + strings.Join(first.Transport.Args, " ")
			}
			Entry(first.Name, about, func() bool { return selected(g.Key) }, Choice{In: checks, Key: g.Key}, func() { click(g.Key, keys) }, func() {
				McpTile(first.Transport, 32)
			}, func() {
				if slices.Contains(starred, g.Key) {
					kit.Icon("Star", 12, kit.Warning)
				}
				var agents []string
				for _, m := range g.Items {
					agents = append(agents, text(m.Agent))
				}
				AgentIcons(a, agents)
			}).Key(g.Key)
		}
	})
}
