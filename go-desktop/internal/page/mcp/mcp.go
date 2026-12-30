// Package mcp is the MCP servers page (pages/settings/mcp-servers.tsx), with the
// selection in ?server=.
package mcp

import (
	"context"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// panel is what the right side shows instead of the selected server: "create",
// "import", or "edit" of the group key. The zero panel shows the server.
type panel struct{ kind, key string }

type view struct {
	e      *page.Env
	route  *ui.Route
	mcps   *page.Query[[]api.McpResponse]
	unread *page.Query[[]api.UnreadConfig]
	stars  *page.Query[[]string]
	search *ui.Signal[string]
	sel    *page.Selection
	panel  *ui.Signal[panel]
	// "global" and "", or "project" and its root: where every read and write of
	// the view goes.
	scope, root string
	left        bool // the page is no longer shown
}

func (v *view) place() page.Place { return page.Place{Kind: "mcp", Scope: v.scope, Root: v.root} }

// View shows the page.
func View(e *page.Env, r *ui.Route) {
	v := &view{
		e: e, route: r, scope: "global", search: ui.NewSignal(""), sel: page.NewSelection(),
		panel:  ui.NewSignal(panel{}),
		mcps:   page.Use(e, query.McpList(e.API, "global", "")),
		unread: page.Use(e, query.UnreadMcps(e.API, "global", "")),
		stars:  page.Use(e, query.StarredMCPs(e.Store)),
	}
	ui.OnCleanup(func() { v.left = true })
	ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() {
		// The search field stays through loading, so that typing keeps its focus.
		kit.DynamicOn(func() bool { return v.stage() == "error" }, func(failed bool) {
			if failed {
				v.failed()
				return
			}
			v.body()
		})
	})
}

func (v *view) stage() string {
	a, q := v.e.Agents(), v.mcps.State()
	switch {
	case q.HasData && a.Loaded:
		return "data"
	case a.Err != nil, q.Err != nil && !q.HasData && !q.Fetching:
		return "error"
	}
	return "loading"
}

// failed is the error boundary's card, which says why under its details.
func (v *view) failed() {
	t := v.e.T
	err := v.e.Agents().Err
	if err == nil {
		err = v.mcps.State().Err
	}
	why := ""
	if err != nil {
		why = v.why(err)
	}
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Stretch)).Children(func() {
		kit.ErrorState(kit.ErrorLabels{
			Title: t.T("errorBoundaryTitle"), Description: t.T("errorBoundaryDescription"),
			Retry: t.T("retry"), Details: t.T("errorBoundaryDetailsToggle"),
		}, why, func() {
			v.e.RetryAgents()
			v.mcps.Refetch()
		})
	})
}

// groups are all the servers, merged by what they run. As in React, a write to a
// group reaches every copy, those of disabled or unavailable agents included;
// only the list and the agent chips leave those out.
func (v *view) groups() []page.McpGroup {
	return page.GroupMcps(v.mcps.State().Data, func(string) bool { return true })
}

func (v *view) group(key string) (page.McpGroup, bool) {
	groups := v.groups()
	if i := slices.IndexFunc(groups, func(g page.McpGroup) bool { return g.Is(key) }); i >= 0 {
		return groups[i], true
	}
	return page.McpGroup{}, false
}

// active is the key of the server the right side is about: the one in ?server=,
// or the first one, "" for none.
func (v *view) active() string {
	groups := v.groups()
	key := v.route.Query("server")
	if key == "" {
		if len(groups) == 0 {
			return ""
		}
		return groups[0].Key
	}
	g, _ := v.group(key)
	return g.Key
}

// capable lists the usable agents that take MCP servers.
func (v *view) capable() []api.AgentInfo {
	var out []api.AgentInfo
	for _, a := range ui.Untrack(v.e.Agents).UsableInfo() {
		if logic.SupportsMcp(a) {
			out = append(out, a)
		}
	}
	return out
}

func (v *view) show(key string) {
	// A write that ends later must not take the user from another page.
	if v.left {
		return
	}
	v.panel.Set(panel{})
	v.e.Router.Replace("/mcp?server=" + url.QueryEscape(key))
}

func (v *view) open(kind string) {
	v.sel.Clear()
	v.e.Router.Replace("/mcp")
	v.panel.Set(panel{kind: kind})
}

// done leaves a create or import panel, for the server it made if any.
// keyOf is where the server just written, was before, will be listed.
func (v *view) keyOf(was, name string, t api.TransportDto) string {
	key := logic.McpMergeKey(t)
	for _, g := range v.groups() {
		if first := g.Items[0]; first.Name != name && !g.Is(was) && logic.McpMergeKey(first.Transport) == key {
			return page.McpKey(name, t)
		}
	}
	return key
}

func (v *view) done(key string) {
	if key != "" {
		v.sel.Clear()
		v.show(key)
		return
	}
	v.panel.Set(panel{})
}

// run does work off the UI thread, then refreshes the lists, as a failed write
// may have written part of it, and calls then on the UI thread.
func (v *view) run(work func(ctx context.Context), then func()) {
	queries := v.e.Queries
	go func() {
		work(context.Background())
		queries.McpsReread()
		v.e.Post(then)
	}()
}

func (v *view) toast(status kit.Status, title, description string) {
	v.e.Toast(kit.ToastOptions{Status: status, Title: title, Description: description})
}

func (v *view) body() {
	bulk := v.newBulk()
	loading := func() bool { return v.stage() == "loading" }
	ui.Row().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Style(
			s.Width(320), s.NoShrink(true), s.PaddingTop(kit.Space3), s.Align(s.Stretch), s.BorderWidth(0, 1, 0, 0), s.BorderColor(kit.Border),
		).Children(func() {
			page.SearchHeader(v.search, v.e.T.T("searchServers"), v.actions)
			v.staleNotice()
			v.unreadNotice()
			kit.DynamicOn(loading, func(on bool) {
				if on {
					kit.SkeletonRows()
					return
				}
				ui.ScrollView().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() { ui.Dynamic(v.list) })
			})
			page.FloatingBar(v.e.T, func() int { return len(v.selected()) }, v.hidden, bulk.manage, nil, bulk.remove)
		})
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			kit.DynamicOn(v.panel.Get, func(p panel) {
				switch p.kind {
				case "create":
					v.createPanel()
				case "import":
					v.importPanel()
				case "edit":
					v.editPanel(p.key)
				default:
					kit.DynamicOn(loading, func(on bool) {
						if on {
							kit.SkeletonDetail()
							return
						}
						v.detailPane()
					})
				}
			})
		})
	})
	bulk.dialogs()
}

// staleNotice says that the list could not be refreshed, which the list alone
// would not show.
func (v *view) staleNotice() {
	why := func() string {
		if q := v.mcps.State(); q.Err != nil && !q.Fetching {
			return page.Reason(q.Err)
		}
		return ""
	}
	kit.DynamicOn(why, func(message string) {
		if message == "" {
			return
		}
		t := v.e.T
		ui.Column().Style(s.PaddingX(kit.Space3), s.PaddingBottom(kit.Space2), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			kit.Notice(kit.NoticeOptions{
				Status: kit.StatusDanger, Title: t.T("errorBoundaryTitle"), Description: message,
				Action: func() { kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("retry"), v.mcps.Refetch) },
			})
		})
	})
}

// unreadNotice names the configs whose servers the list lacks.
func (v *view) unreadNotice() {
	kit.DynamicOn(func() string {
		a := v.e.Agents()
		var lines []string
		for _, u := range v.unread.State().Data {
			if a.Usable(u.Agent) {
				lines = append(lines, v.e.T.T("unreadMcpTitle", "agent", a.Name(u.Agent))+"\x00"+
					v.e.T.T("unreadMcpBody", "path", u.Path, "error", u.Error))
			}
		}
		return strings.Join(lines, "\x01")
	}, func(all string) {
		if all == "" {
			return
		}
		ui.Column().Style(s.PaddingX(kit.Space3), s.PaddingBottom(kit.Space2), s.Gap(kit.Space2), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			for _, one := range strings.Split(all, "\x01") {
				title, body, _ := strings.Cut(one, "\x00")
				kit.Notice(kit.NoticeOptions{Status: kit.StatusDanger, Title: title, Description: body})
			}
		})
	})
}

// refresh reads the list again, and what is missing from it.
func (v *view) refresh() {
	v.mcps.Refetch()
	v.unread.Refetch()
}

func (v *view) actions() {
	t := v.e.T
	v.sel.Button(t)
	add := kit.IconButton("Plus", 16, 32, kit.Muted, t.T("addMcpServer"), nil)
	// While the first answer is awaited a failure would take the form, and what
	// was typed, away.
	add.Disabled(func() bool { v.e.Agents(); return v.stage() == "loading" || len(v.capable()) == 0 })
	kit.Dropdown(add, []kit.MenuItem{
		{Label: t.T("manualCreation"), OnClick: func() { v.open("create") }},
		{Label: t.T("importFromJson"), OnClick: func() { v.open("import") }},
	})
	kit.IconButtonBusy("ArrowPath", 16, 32, kit.Muted, t.T("refreshServers"), func() bool { return v.mcps.State().Fetching }, v.refresh)
}

// empty reports that there is genuinely no MCP server: no server of any agent
// (disabled or unavailable ones included) and no config that could not be read.
func (v *view) empty() bool {
	if len(v.groups()) > 0 {
		return false
	}
	u := v.unread.State()
	return u.HasData && u.Err == nil && len(u.Data) == 0
}

// listed are the groups of usable agents.
func (v *view) listed() []page.McpGroup {
	return page.GroupMcps(v.mcps.State().Data, v.e.Agents().Usable)
}

// shown are the groups the list shows, in Fuse's order with the starred first.
func (v *view) shown() []page.McpGroup {
	return page.ShownMcps(v.listed(), v.search.Get(), v.stars.State().Data)
}

func (v *view) click(key string, ordered []string, mods ui.Modifiers) {
	if _, single := v.sel.Click(key, v.active(), ordered, mods, false); single {
		v.show(key)
	}
}

// detailPane is the selected server, or what to do when there is none.
func (v *view) detailPane() {
	// What the user has shown of a server, until another is chosen. Its key may
	// change as it is read anew, being made of the values too.
	var server string
	revealed := page.Reveals{}
	kit.DynamicOn(v.active, func(key string) {
		chosen := v.route.Query("server")
		if g, ok := v.group(key); ok {
			chosen += "\x00" + deref(g.Items[0].Agent) + "\x00" + g.Items[0].Name
		}
		if chosen != server {
			server, revealed = chosen, page.Reveals{}
		}
		if key == "" {
			v.noSelection()
			return
		}
		outside := func() bool {
			q := strings.TrimSpace(v.search.Get())
			return q != "" && !slices.ContainsFunc(page.RankMcps(v.groups(), q), func(g page.McpGroup) bool { return g.Key == key })
		}
		ui.Show(outside, func() {
			ui.Column().Style(
				s.Padding(kit.Space3), s.Align(s.Stretch), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(kit.Border),
			).Children(func() {
				kit.Notice(kit.NoticeOptions{
					Status: kit.StatusAccent, Description: v.e.T.T("mcpOutsideSearchResults"),
					Action: func() {
						kit.Button(kit.Secondary, kit.ButtonSm, "", v.e.T.T("clearSearch"), func() { v.search.Set("") }).
							Style(s.MarginTop(-kit.Space1)) // mt-2 here, not the Notice's 12
					},
				})
			})
		})
		v.detail(key, revealed)
	})
}

func (v *view) noSelection() {
	t := v.e.T
	type state struct{ capable, empty bool }
	kit.DynamicOn(func() state {
		return state{capable: len(v.capable()) > 0, empty: v.empty()}
	}, func(st state) {
		kit.Centered().Style(s.Grow(1)).Children(func() {
			if !st.capable {
				kit.Text(t.T("noTargetAgents"), kit.TextSm, kit.LineSm, kit.Muted)
				return
			}
			if !st.empty {
				kit.HueTile(kit.HueMCP, "Server", 48)
				ui.Column().Style(s.Align(s.Center), s.Gap(kit.Space2)).Children(func() {
					kit.Text(t.T("selectServer"), kit.TextSm, kit.LineSm, kit.Muted)
					kit.Text(t.T("orCreateNew"), kit.TextXS, kit.LineXS, kit.Muted)
				})
				kit.Button(kit.Primary, kit.ButtonMd, "Plus", t.T("addMcpServer"), func() { v.open("create") })
				return
			}
			v.e.EmptyLinks("mcp", logic.SupportsMcp)
			ui.Column().Style(s.Align(s.Center), s.Gap(kit.Space2)).Children(func() {
				kit.Text(t.T("mcpEmptyTitle"), kit.TextBase, kit.LineBase, kit.Foreground).Style(s.FontWeight(s.Medium))
				kit.Text(t.T("mcpEmptyDescription"), kit.TextSm, kit.LineSm, kit.Muted)
			})
			kit.Button(kit.Primary, kit.ButtonMd, "Plus", t.T("addMcpServer"), func() { v.open("create") })
		})
	})
}
