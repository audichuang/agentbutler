package plugins

// components/plugin-market-dialog.tsx and plugin-market/market-table.tsx and
// market-plugin-row.tsx.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

const allCategories = "__all__"

// installQueue tracks market installs and waiting batches across tab switches
// on the plugins page. It is used on the UI thread.
type installQueue struct {
	installs logic.PluginInstalls
	// floor is the earliest the clock reads once a timer of installs has fired.
	floor time.Time
	// batches are the queues waiting for earlier installs to finish, so a
	// confirmed uninstall can drop its plugin from every one of them.
	batches []*installBatch
	// installing are the plugins whose install request is currently in flight.
	installing map[string]bool
	// timers cancel pending "installed" check-mark timers.
	timers map[string]func()
}

type installBatch struct {
	queue []api.CCPluginMarketResponse
}

// fired notes that the timer due at end went off. Timers need not fire in the
// order of their deadlines: the clock never goes back.
func (q *installQueue) fired(end time.Time) {
	if end.After(q.floor) {
		q.floor = end
	}
}

func (q *installQueue) now() time.Time {
	if now := time.Now(); now.After(q.floor) {
		return now
	}
	return q.floor
}

func (q *installQueue) state(id string) string { return q.installs.State(id, q.now()) }

func (q *installQueue) addBatch(queue []api.CCPluginMarketResponse) *installBatch {
	b := &installBatch{queue: queue}
	q.batches = append(q.batches, b)
	return b
}

func (q *installQueue) dropBatch(b *installBatch) {
	q.batches = slices.DeleteFunc(q.batches, func(x *installBatch) bool { return x == b })
}

func (q *installQueue) cancelTimer(id string) {
	if cancel := q.timers[id]; cancel != nil {
		cancel()
		delete(q.timers, id)
	}
}

func (q *installQueue) start(p api.CCPluginMarketResponse) {
	if q.installing == nil {
		q.installing = map[string]bool{}
	}
	q.cancelTimer(p.ID)
	q.installing[p.ID] = true
	q.installs.MarkInstalling(p, q.now())
}

func (q *installQueue) fail(id string) {
	delete(q.installing, id)
	q.cancelTimer(id)
	q.installs.Clear(id)
}

func (q *installQueue) succeed(id string, window *ui.Context, changed func()) {
	delete(q.installing, id)
	done := q.now()
	wait := q.installs.MarkInstalled(id, done)
	q.cancelTimer(id)
	if q.timers == nil {
		q.timers = map[string]func(){}
	}
	q.timers[id] = window.After(wait, func() {
		delete(q.timers, id)
		q.fired(done.Add(wait))
		changed()
	})
}

func (q *installQueue) uninstalled(id string) {
	for _, b := range q.batches {
		b.queue = slices.DeleteFunc(b.queue, func(p api.CCPluginMarketResponse) bool { return p.ID == id })
	}
	if !q.installing[id] {
		q.cancelTimer(id)
		q.installs.Clear(id)
	}
}

// market is the dialog's state, which outlives the dialog being closed.
type market struct {
	open             *ui.Signal[bool]
	tab              *ui.Signal[int]
	search, category *ui.Signal[string]
	// ticked are the plugins checked to install, each a signal that stays.
	ticked map[string]*ui.Signal[bool]
	// manual are the groups the user left open, nil until they touched one.
	manual []string
	queue  *installQueue

	sources sources
}

func (m *market) init(q *installQueue) {
	m.open, m.tab = ui.NewSignal(false), ui.NewSignal(0)
	m.search, m.category = ui.NewSignal(""), ui.NewSignal(allCategories)
	m.ticked = map[string]*ui.Signal[bool]{}
	m.queue = q
	m.sources.init()
}

func (m *market) q() *installQueue {
	if m.queue == nil {
		m.queue = &installQueue{}
	}
	return m.queue
}

// reset is what closing the dialog forgets. Installs go on.
func (m *market) reset() {
	m.search.Set("")
	m.category.Set(allCategories)
	m.manual = nil
	clear(m.ticked)
	m.sources.text.Set("")
}

func (m *market) fired(end time.Time) { m.q().fired(end) }

func (m *market) now() time.Time { return m.q().now() }

func (m *market) state(id string) string { return m.q().state(id) }

func (m *market) uninstalled(id string) {
	m.q().uninstalled(id)
	if tick := m.ticked[id]; tick != nil {
		tick.Set(false)
	}
}

func (m *market) tick(id string) *ui.Signal[bool] {
	if m.ticked[id] == nil {
		m.ticked[id] = ui.NewSignal(false).OwnedWrite()
	}
	return m.ticked[id]
}

// listing is what the dialog shows of the market.
type listing struct {
	all, filtered []api.CCPluginMarketResponse
	more          bool // than filtered match, which only Codex's market has
	installed     map[string]bool
}

func (v *view) listing(all []api.CCPluginMarketResponse) listing {
	m := &v.market
	category := m.category.Get()
	if category == allCategories {
		category = ""
	}
	l := listing{
		all:       all,
		installed: map[string]bool{},
	}
	if v.codex() {
		l.filtered, l.more = logic.FilterCodexMarket(all, m.search.Get(), m.q().installs.Transient())
	} else {
		l.filtered = logic.FilterMarketPlugins(all, m.search.Get(), category, m.q().installs.Transient())
	}
	for _, p := range v.plugins() {
		l.installed[p.ID] = true
	}
	return l
}

func (v *view) marketDialog() {
	m, t := &v.market, v.e.T
	ui.Watch(m.open.Get, func(open, _ bool) {
		if !open {
			m.reset()
		}
	})
	// sm:max-w-5xl, h-[80vh]
	kit.SheetModal(m.open, t.T("pluginMarket"), t.T("menu.close"), 1024, 80, func() {
		all := page.Use(v.e, query.PluginMarket(v.api))
		ui.Column().Style(
			s.PaddingTop(kit.Space3), s.Gap(kit.Space3), s.Align(s.Stretch),
			s.Grow(1), s.Basis(s.Px(0)), s.MinHeight(s.Px(0)),
		).Children(func() {
			kit.FullTabs(m.tab, t.T("pluginMarketTabs"), t.T("pluginMarketTabPlugins"), t.T("pluginMarketTabMarketplaces"))
			ui.Column().Style(s.Align(s.Stretch), s.Grow(1), s.Basis(s.Px(0)), s.MinHeight(s.Px(0))).Children(func() {
				kit.DynamicOn(m.tab.Get, func(tab int) {
					if tab == 1 {
						v.sourcesTab()
						return
					}
					v.pluginsTab(all)
				})
			})
		})
		v.marketFooter(all)
	})
}

type marketSets struct {
	filtered    []api.CCPluginMarketResponse
	installable []string
	selected    []string
	more        bool
}

// marketInstallSets computes the filtered list and the exact ID sets that
// "install all" and "install selected" send.
func (v *view) marketInstallSets(st query.State[[]api.CCPluginMarketResponse]) marketSets {
	if !st.HasData {
		return marketSets{}
	}
	m := &v.market
	l := v.listing(st.Data)
	// Exclude already-installing IDs as install() does, so button counts match
	// the exact sets sent on click.
	installable := slices.DeleteFunc(logic.InstallablePlugins(l.filtered, l.installed, m.state), func(id string) bool {
		return m.state(id) != ""
	})
	var selected []string
	for _, id := range installable {
		if m.tick(id).Get() {
			selected = append(selected, id)
		}
	}
	return marketSets{filtered: l.filtered, installable: installable, selected: selected, more: l.more}
}

func (v *view) marketFooter(all *page.Query[[]api.CCPluginMarketResponse]) {
	m, t := &v.market, v.e.T
	type footerKey struct {
		tab int
		// The ids the buttons install, so that they are made anew with the list.
		installable, selected string
		more                  bool
	}
	const sep = "\x00"
	// The market may hold others by now than were listed as the button was made.
	install := func(listed []string) {
		sets := ui.Untrack(func() marketSets { return v.marketInstallSets(all.State()) })
		ids := slices.DeleteFunc(slices.Clone(listed), func(id string) bool { return !slices.Contains(sets.installable, id) })
		for _, id := range ids {
			m.tick(id).Set(false)
		}
		v.install(sets.filtered, ids)
	}
	ui.Row().Style(
		s.PaddingTop(kit.Space3), s.MinHeight(kit.Space3+kit.ButtonMd), s.Gap(kit.Space2), s.Align(s.Center), s.NoShrink(true),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(kit.Separator),
	).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(s.Px(0)), s.Gap(kit.Space2), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				if m.tab.Get() != 0 {
					return
				}
				st := all.State()
				// Nothing read yet is not "0 available".
				if !st.HasData {
					return
				}
				l := v.listing(st.Data)
				shown := t.T("availablePluginsCount", "count", len(l.all))
				if len(l.filtered) != len(l.all) {
					shown = t.T("showingPluginsCount", "filtered", len(l.filtered), "total", len(l.all))
				}
				kit.Text(shown, kit.TextXS, kit.LineXS, kit.Muted)
				kit.Text("·", kit.TextXS, kit.LineXS, kit.Muted)
				kit.Text(t.T("installedPluginsCount", "count", logic.InstalledPluginsCount(l.all, v.installScope())),
					kit.TextXS, kit.LineXS, kit.Muted)
			})
		})
		kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("menu.close"), func() { v.market.open.Set(false) })
		kit.DynamicOn(func() footerKey {
			v.e.Version()
			tab := m.tab.Get()
			if tab != 0 {
				return footerKey{tab: tab}
			}
			sets := v.marketInstallSets(all.State())
			return footerKey{tab: 0, installable: strings.Join(sets.installable, sep), selected: strings.Join(sets.selected, sep), more: sets.more}
		}, func(k footerKey) {
			if k.tab != 0 {
				return
			}
			button := func(variant kit.Variant, label, joined string) {
				ids := strings.FieldsFunc(joined, func(r rune) bool { return r == 0 })                                                // none for ""
				kit.Button(variant, kit.ButtonMd, "", t.T(label, "count", len(ids)), func() { install(ids) }).Disabled(len(ids) == 0) //keys: pluginInstallAllCount pluginInstallSelectedCount
			}
			if !k.more { // else it is not all
				button(kit.Secondary, "pluginInstallAllCount", k.installable)
			}
			button(kit.Primary, "pluginInstallSelectedCount", k.selected)
		})
	})
}

func (v *view) categoryLabel(category string) string {
	t := v.e.T
	if category == allCategories {
		return t.T("all")
	}
	key, fallback := logic.PluginCategoryLabel(category)
	if label := t.T(key); label != key { //keys: pluginCategories.automation pluginCategories.database pluginCategories.deployment pluginCategories.design pluginCategories.development pluginCategories.learning pluginCategories.location pluginCategories.math pluginCategories.migration pluginCategories.monitoring pluginCategories.productivity pluginCategories.search pluginCategories.security pluginCategories.testing pluginCategories.utility pluginCategories.writing
		return label
	}
	return fallback
}

func (v *view) pluginsTab(all *page.Query[[]api.CCPluginMarketResponse]) {
	m, t := &v.market, v.e.T
	ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinHeight(s.Px(0)), s.Gap(kit.Space3), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(kit.Space2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			kit.SearchFieldSecondary(m.search, t.T("searchPlugins"))
			if v.codex() {
				return // its marketplaces name no categories
			}
			// The options of a SelectBox are fixed as it is made.
			kit.DynamicOn(func() string {
				return strings.Join(logic.PluginCategories(all.State().Data), "\x00")
			}, func(joined string) {
				options := []string{allCategories}
				if joined != "" {
					options = append(options, strings.Split(joined, "\x00")...)
				}
				// min-w-32 max-w-40
				ui.Box().Style(s.MinWidth(128), s.MaxWidth(160), s.NoShrink(true), s.Align(s.Stretch)).Children(func() {
					kit.SelectBox(m.category, options, kit.SelectOptions{Secondary: true, NoMark: true, Name: v.categoryLabel}).
						Label(t.T("pluginMarketCategory"))
				})
			})
		})
		// The scroll view stays while what it holds is made anew, or every answer
		// would scroll back to the top. Keyed without what a row follows by
		// itself (on or off, installing), so that it stays and finishes moving.
		ui.ScrollView().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinHeight(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			kit.DynamicOn(func() string { return v.tableKey(all) }, func(string) {
				v.table(all)
			})
		})
	})
}

func (v *view) tableKey(all *page.Query[[]api.CCPluginMarketResponse]) string {
	v.e.Version()
	st := all.State()
	var b strings.Builder
	errText := ""
	if st.Err != nil {
		errText = st.Err.Error()
	}
	fmt.Fprintf(&b, "%t|%s|", st.HasData, errText)
	if !st.HasData {
		return b.String()
	}
	m := &v.market
	l := v.listing(st.Data)
	plugins, scope := v.plugins(), v.installScope()
	fmt.Fprintf(&b, "%t|%s|%s|", l.more, scope, m.search.Get())
	for _, entry := range l.filtered {
		if p, ok := find(plugins, entry.ID); ok {
			fmt.Fprintf(&b, "I:%s:%s:%s:%d:%t:%t:%s|", entry.ID, entry.Name, entry.Description, entry.Installs, p.BuiltIn, p.SourceInfo.CanReinstall, displayScope(p))
		} else {
			fmt.Fprintf(&b, "A:%s:%s:%s:%d|", entry.ID, entry.Name, entry.Description, entry.Installs)
		}
	}
	return b.String()
}

func (v *view) table(all *page.Query[[]api.CCPluginMarketResponse]) {
	m, t := &v.market, v.e.T
	middle := func(body func()) {
		ui.Column().Style(s.MinHeight(s.Fill), s.Padding(kit.Space12, 0), s.Gap(kit.Space3), s.Align(s.Center), s.Justify(s.Center)).Children(body)
	}
	st := ui.Untrack(all.State)
	if !st.HasData {
		if st.Err == nil {
			middle(func() {
				kit.Spinner(32)
				if v.codex() {
					kit.Text(t.T("codexMarketLoading"), kit.TextSm, kit.LineSm, kit.Muted)
				}
			})
			return
		}
		middle(func() {
			kit.Icon("ExclamationCircle", 40, kit.Danger)
			kit.Text(st.Err.Error(), kit.TextSm, kit.LineSm, kit.Muted).Role(ui.RoleAlert).Label(st.Err.Error())
			kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("retry"), all.Refetch)
		})
		return
	}
	l := ui.Untrack(func() listing { return v.listing(st.Data) })
	if len(l.filtered) == 0 && st.Err == nil {
		middle(func() { kit.Text(t.T("noPluginsFound"), kit.TextSm, kit.LineSm, kit.Muted) })
		return
	}
	ui.Column().Style(s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
		// A refresh that failed keeps what was read, and says why.
		if st.Err != nil {
			v.failure(st.Err, all.Refetch)
		}
		if len(l.filtered) == 0 {
			middle(func() { kit.Text(t.T("noPluginsFound"), kit.TextSm, kit.LineSm, kit.Muted) })
			return
		}
		groups := logic.GroupMarketPlugins(l.filtered)
		// Read here: an accordion's body runs where nothing is followed.
		plugins, scope := ui.Untrack(v.plugins), ui.Untrack(v.installScope)
		search := m.search.Peek()
		expanded := logic.ExpandedMarketGroups(groups, search, m.manual, l.installed)
		folds := make([]kit.FoldItem, len(groups))
		for i, g := range groups {
			folds[i] = kit.FoldItem{
				Title: g.Label, Bare: true,
				Open: openSignal(slices.Contains(expanded, g.Key), func(open bool) bool {
					if search != "" {
						return true
					}
					if open != slices.Contains(expanded, g.Key) {
						m.manual = logic.ToggleSelection(expanded, g.Key)
					}
					return open
				}),
				Head: func() { groupHead(g.Label, len(g.Items)) },
				Body: func() {
					ui.Column().Style(s.Align(s.Stretch)).Children(func() {
						for _, entry := range g.Items {
							if installed, ok := find(plugins, entry.ID); ok {
								v.installedRow(entry, installed, scope)
							} else {
								v.availableRow(entry)
							}
						}
					})
				},
			}
		}
		kit.PlainAccordion(folds)
		if l.more {
			kit.Text(t.T("pluginMarketMore", "count", len(l.filtered)), kit.TextXS, kit.LineXS, kit.Muted).Style(s.Padding(kit.Space3), s.TextAlign(s.Center))
		}
	})
}

// install installs one after another, as concurrent `claude plugin install`
// runs contend. Each says how it went; one failure stops none of the rest.
// Waiting batches live on the tab's installQueue so a confirmed uninstall drops
// the plugin from every waiting batch before clearing its install state and
// tick.
func (v *view) install(listed []api.CCPluginMarketResponse, ids []string) {
	m, t := &v.market, v.e.T
	q := m.q()
	scope := v.installScope()
	var queue []api.CCPluginMarketResponse
	for _, p := range listed {
		if slices.Contains(ids, p.ID) && q.state(p.ID) == "" {
			queue = append(queue, p)
		}
	}
	if len(queue) == 0 {
		return
	}
	batch := q.addBatch(queue)
	// next is the UI thread's part between two installs.
	var next func()
	next = func() {
		for len(batch.queue) > 0 && q.state(batch.queue[0].ID) != "" {
			batch.queue = batch.queue[1:]
		}
		if len(batch.queue) == 0 {
			q.dropBatch(batch)
			return
		}
		p := batch.queue[0]
		batch.queue = batch.queue[1:]
		q.start(p)
		v.e.Changed()
		go func() {
			var via api.ZIPNote
			_, err := v.api.InstallPlugin(via.Context(context.Background()), api.CCPluginInstallRequest{PluginID: p.ID, Scope: scope})
			if err == nil {
				v.e.Queries.PluginsWritten()
			}
			v.e.Post(func() {
				if err != nil {
					q.fail(p.ID)
					v.danger(err.Error(), "")
				} else {
					v.success(page.ViaZIP(t, t.T("pluginInstalled", "id", p.ID), &via), "")
					q.succeed(p.ID, v.window, v.e.Changed)
				}
				next()
			})
		}()
	}
	next()
}

// rowFrame is a row of the market: a 16px column, the plugin, its installs and
// its actions.
func (v *view) rowFrame(entry api.CCPluginMarketResponse, lead, badge, actions func()) {
	ui.Row().Style(s.Padding(kit.Space2, kit.Space3), s.Gap(kit.Space2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(kit.Space4), s.NoShrink(true)).Children(lead)
		ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Align(s.Stretch)).Children(func() {
			ui.Row().Style(s.Gap(kit.Space2), s.Align(s.Center)).Children(func() {
				kit.Line(entry.Name, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.FontWeight(s.Medium), s.Shrink(1), s.MinWidth(s.Px(0)))
				badge()
			})
			if entry.Description != "" {
				kit.Text(entry.Description, kit.TextXS, kit.LineXS, kit.Muted).Style(s.MaxLines(2), s.MarginTop(kit.Space1))
			}
		})
		if !v.codex() { // which does not say
			kit.Line(compactCount(entry.Installs, v.language()), kit.TextXS, kit.LineXS, kit.Muted).
				Style(s.Width(56), s.NoShrink(true), s.TextAlign(s.End))
		}
		ui.Row().Style(s.Width(112), s.NoShrink(true), s.Gap(kit.Space1), s.Align(s.Center), s.Justify(s.End)).Children(actions)
	})
}

// installedRow acts on p where it is installed, or where the market installs
// when it names no scope.
func (v *view) installedRow(entry api.CCPluginMarketResponse, p api.CCPluginResponse, installScope string) {
	t := v.e.T
	scope := displayScope(p)
	if len(p.Scopes) == 0 {
		scope = installScope
	}
	v.rowFrame(entry, func() {}, func() {
		kit.TextChip(kit.Default, t.T("pluginStateInstalled"))
		// The list may have it before the install has turned its time.
		ui.Show(func() bool { v.e.Version(); return v.market.state(entry.ID) == "installed" }, func() {
			kit.Icon("CheckCircle", 16, kit.Success).Role(ui.RoleImage).Label(t.T("installed") + " " + entry.Name).Style(kit.CheckMotion)
		})
	}, func() {
		if p.SourceInfo.CanReinstall {
			kit.IconButtonBusy("ArrowPath", 16, 32, kit.Muted, t.T("updatePlugin"), v.writing("update "+p.ID), func() { v.update(p, scope) }).
				Label(t.T("updatePlugin") + " " + entry.Name)
		}
		v.enableSwitch(p.ID, entry.Name)
		if !p.BuiltIn {
			trash := trashButton(32, t.T("uninstallPlugin"), func() { v.askUninstall(p, scope, entry.Name) }).
				Label(t.T("uninstallPlugin") + " " + entry.Name)
			trash.Disabled(func() bool { v.e.Version(); return v.busy["uninstall "+p.ID] })
		} else {
			// Keep the trash slot so switches align across built-in and removable rows.
			ui.Box().Style(s.Width(kit.Control), s.Height(kit.Control), s.NoShrink(true))
		}
	})
}

func (v *view) availableRow(entry api.CCPluginMarketResponse) {
	m, t := &v.market, v.e.T
	state := func() string { v.e.Version(); return m.state(entry.ID) }
	v.rowFrame(entry, func() {
		box := kit.Checkbox(m.tick(entry.ID), "", kit.CheckOptions{}).Label(t.T("select") + " " + entry.Name)
		box.Disabled(func() bool { return state() == "installed" })
	}, func() {}, func() {
		kit.DynamicOn(state, func(state string) {
			if state == "installed" {
				kit.Icon("CheckCircle", 20, kit.Success).Role(ui.RoleImage).Label(t.T("installed") + " " + entry.Name).Style(kit.CheckMotion)
				return
			}
			installing := state == "installing"
			icon := "ArrowDownTray"
			if installing {
				icon = "Spinner"
			}
			kit.BusyButton(kit.Secondary, kit.ButtonSm, icon, t.T("install"), func() bool { return installing }, func() {
				v.install([]api.CCPluginMarketResponse{entry}, []string{entry.ID})
			}).Label(t.T("install") + " " + entry.Name).Style(s.Grow(1)).Disabled(installing)
		})
	})
}
