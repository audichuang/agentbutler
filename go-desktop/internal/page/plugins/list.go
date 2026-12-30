package plugins

// components/plugin-list.tsx.

import (
	"cmp"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

func (v *view) listColumn() {
	t := v.e.T
	ui.Column().Style(
		s.Width(320), s.NoShrink(true), s.PaddingTop(tabsHeight), s.Align(s.Stretch), s.BorderWidth(0, 1, 0, 0), s.BorderColor(kit.Border),
	).Children(func() {
		page.SearchHeader(v.search, t.T("searchPlugins"), v.actions)
		// A refresh that failed keeps what was read, and says why.
		ui.Dynamic(func() {
			if err := v.list.State().Err; err != nil {
				ui.Column().Style(s.Padding(0, kit.Space3, kit.Space2, kit.Space3), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
					v.failure(err, v.list.Refetch)
				})
			}
		})
		kit.DynamicOn(v.loading, func(on bool) {
			if on {
				kit.SkeletonRows()
				return
			}
			ui.ScrollView().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() { ui.Dynamic(v.groups) })
		})
		page.FloatingBar(t, func() int {
			v.e.Version()
			return len(v.chosen())
		}, func() int {
			shown, n := v.shown(v.search.Get()), 0
			for _, p := range v.chosen() {
				if _, ok := find(shown, p.ID); !ok {
					n++
				}
			}
			return n
		}, nil, nil, v.askBulk)
	})
}

func (v *view) actions() {
	t := v.e.T
	v.checked.Button(t)
	kit.IconButton("Plus", 16, 32, kit.Muted, t.T("installFromMarket"), func() { v.market.open.Set(true) }).
		// The market marks what is installed.
		Disabled(v.loading)
	kit.IconButtonBusy("ArrowPath", 16, 32, kit.Muted, t.T("refreshPlugins"), func() bool { return v.list.State().Fetching }, func() {
		v.e.Queries.Refetch([]string{"plugins"})
		v.e.Queries.Refetch([]string{"skills"})
	})
}

// shown are the plugins matching the search.
//
// shortcut: the matches keep the list's order, where Fuse ranks them by score;
// port its scoring into logic when the order within a group matters.
func (v *view) shown(q string) []api.CCPluginResponse {
	all := v.sorted()
	if q == "" {
		return all
	}
	return slices.DeleteFunc(all, func(p api.CCPluginResponse) bool {
		description := ""
		if p.Description != nil {
			description = *p.Description
		}
		return !(logic.Matches(q, p.Name) || logic.Matches(q, p.ID) || logic.Matches(q, description))
	})
}

func (v *view) groups() {
	t := v.e.T
	q := v.search.Get()
	shown := v.shown(q)
	if len(shown) == 0 {
		ui.Column().Style(s.Padding(kit.Space6, kit.Space3), s.Gap(kit.Space1), s.Align(s.Center)).Children(func() {
			if q == "" {
				kit.Text(t.T("noPluginsInstalled"), kit.TextSm, kit.LineSm, kit.Muted)
				return
			}
			kit.Text(t.T("noPluginsMatch"), kit.TextSm, kit.LineSm, kit.Muted)
			kit.Text("\""+q+"\"", kit.TextXS, kit.LineXS, kit.Muted)
		})
		return
	}
	groups := logic.GroupByMarketplace(shown,
		func(p api.CCPluginResponse) string { return logic.PluginMarketplaceKey(p.ID) },
		func(p api.CCPluginResponse) (string, bool) {
			return cmp.Or(p.SourceInfo.Label, logic.PluginMarketplaceKey(p.ID), p.Source, "—"), p.SourceInfo.IsGithub
		})
	var ordered [][]string
	folds := make([]kit.FoldItem, len(groups))
	for i, g := range groups {
		ids := make([]string, len(g.Items))
		for j, p := range g.Items {
			ids[j] = p.ID
		}
		ordered = append(ordered, ids)
		folds[i] = kit.FoldItem{
			Title: g.Label, Bare: true,
			// A search opens every group, and a press on a title is ignored.
			Open: openSignal(q != "" || !v.collapsed[g.Key], func(open bool) bool {
				if q != "" {
					return true
				}
				v.collapsed[g.Key] = !open
				return open
			}),
			Head: func() { groupHead(g.Label, len(g.Items)) },
			Body: func() {
				ui.Column().Style(s.PaddingY(kit.Space1), s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
					for _, p := range g.Items {
						v.row(p, ordered[i])
					}
				})
			},
		}
	}
	ui.Column().Style(s.Padding(0, kit.Space3, kit.Space3), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
		kit.PlainAccordion(folds).Style(s.Gap(kit.Space2))
	})
}

// openSignal starts as open and lets apply decide what a toggle leaves.
func openSignal(open bool, apply func(open bool) bool) *ui.Signal[bool] {
	signal := ui.NewSignal(open)
	ui.Watch(signal.Get, func(now, _ bool) {
		if keep := apply(now); keep != now {
			signal.Set(keep)
		}
	})
	return signal
}

func groupHead(label string, count int) {
	kit.Line(label, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(s.Medium), s.Shrink(1), s.MinWidth(s.Px(0)))
	kit.Line(fmt.Sprint(count), kit.TextXS, kit.LineXS, kit.Muted).Style(s.NoShrink(true))
}

func (v *view) row(p api.CCPluginResponse, ordered []string) {
	t := v.e.T
	c := ui.Current()
	page.Entry(p.Name, deref(p.Description), func() bool { return v.activeID() == p.ID }, page.Choice{In: v.checked, Key: p.ID, Fixed: p.BuiltIn}, func() {
		if !p.BuiltIn || !v.checked.On() {
			v.click(p.ID, ordered, c.Modifiers())
		}
	}, func() {
		kit.Monogram(kit.HuePlugin, p.Name, 32)
	}, func() {
		color, state := kit.Muted, t.T("disabled")
		if p.Enabled {
			color, state = kit.Success, t.T("enabled")
		}
		ui.Box().Style(s.Width(kit.Space2), s.Height(kit.Space2), s.Radius(kit.Space1), s.NoShrink(true), s.Background(color), s.MarginLeft(kit.Space1)).
			Role(ui.RoleImage).Label(state).Tooltip(state)
	}).Key(p.ID)
}

func (v *view) click(id string, ordered []string, mods ui.Modifiers) {
	if _, single := v.checked.Click(id, v.activeID(), ordered, mods, true); single {
		v.current.Set(id)
	}
	v.e.Changed()
}
