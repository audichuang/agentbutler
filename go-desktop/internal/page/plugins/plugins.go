// Package plugins is the plugins page (pages/plugins/index.tsx and the plugin
// components it shows), for Claude Code and, unlike there, Codex.
package plugins

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// view is what the page remembers while it shows. It is used on the UI thread.
type view struct {
	e      *page.Env
	api    *api.Client // of Claude Code's plugins or Codex's
	window *ui.Context
	list   *page.Query[api.CCPluginListResponse]

	search  *ui.Signal[string]
	current *ui.Signal[string] // the plugin last clicked
	checked *page.Selection
	// collapsed are the marketplace groups closed by hand.
	collapsed map[string]bool
	// scope is the one picked in the detail of the plugin scopeOf.
	scopeOf, scope string
	// busy holds the writes in flight, as "update id".
	busy map[string]bool
	// expanded are the lists of variables and headers unfolded.
	expanded map[string]bool
	// copied is the server and mode whose copy button says so.
	copied       copyMark
	cancelCopied func()

	asking  *ui.Signal[*confirmation]
	askOpen *ui.Signal[bool]

	market market
}

// confirmation is one question of the confirm dialog.
type confirmation struct {
	title, confirm string
	body           func() string
	status         kit.Status
	run            func()
	// pending and disabled may be nil.
	pending, disabled func() bool
}

// codex reports that v shows Codex's plugins.
func (v *view) codex() bool { return v.api.IsCodex() }

// tabsHeight is what the left column leaves for the tabs.
const tabsHeight = kit.Space3 + kit.ButtonSm + 2*kit.TrackInset

// View makes the page.
func View(e *page.Env, _ *ui.Route) {
	var queues [2]installQueue
	ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch), s.Position(s.Relative)).Children(func() {
		// Over the page and not remade with it, so that the focus stays in them.
		ui.Column().Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(320), s.Padding(kit.Space3, kit.Space4, 0, kit.Space3), s.ZIndex(1), s.Align(s.Stretch),
		).Children(func() { kit.FullTabs(e.PluginsOf, e.T.T("claudeCodePlugins"), "Claude Code", "Codex") })
		kit.DynamicOn(e.PluginsOf.Get, func(tab int) {
			client, queue := e.API, &queues[0]
			if tab == 1 {
				client, queue = client.Codex(), &queues[1]
			}
			show(e, client, queue)
		})
	})
}

// show makes the page of the plugins client reads.
func show(e *page.Env, client *api.Client, queue *installQueue) {
	v := &view{
		e: e, api: client, window: ui.Current(), search: ui.NewSignal(""), current: ui.NewSignal(""), checked: page.NewSelection(),
		collapsed: map[string]bool{}, busy: map[string]bool{}, expanded: map[string]bool{},
		asking: ui.NewSignal[*confirmation](nil), askOpen: ui.NewSignal(false),
	}
	v.market.init(queue)
	v.list = page.Use(e, query.Plugins(client))
	ui.Row().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() {
		// The search field stays through loading, so that typing keeps its focus.
		kit.DynamicOn(func() bool { st := v.list.State(); return !st.HasData && st.Err != nil }, func(failed bool) {
			switch {
			case failed:
				// The list fails without the claude CLI, and only this route says so.
				cli := page.Use(e, query.PluginCliStatus(client))
				ui.Column().Style(s.Grow(1), s.Align(s.Stretch), s.Justify(s.Center)).Children(func() {
					ui.Dynamic(func() {
						if err := v.list.State().Err; err != nil {
							why := e.T.T("errorBoundaryDescription")
							switch st := cli.State(); {
							case st.HasData && !st.Data.Installed && v.codex():
								why = e.T.T("codexNotInstalled")
							case st.HasData && !st.Data.Installed && st.Data.Error != nil:
								why = *st.Data.Error
							case v.codex() && api.IsStatus(err, 404):
								why = e.T.T("codexPluginsTooOld")
							}
							kit.ErrorState(kit.ErrorLabels{
								Title: e.T.T("errorBoundaryTitle"), Description: why,
								Retry: e.T.T("retry"), Details: e.T.T("errorBoundaryDetailsToggle"),
							}, err.Error(), func() {
								cli.Refetch()
								v.list.Refetch()
							})
						}
					})
				})
			default:
				v.listColumn()
				kit.DynamicOn(v.loading, func(on bool) {
					if on {
						kit.SkeletonDetail()
						return
					}
					v.detailPane()
				})
				v.marketDialog()
				// After the market: the last opened is on top.
				v.confirmDialog()
			}
		})
	})
}

// writing reports that the write key names is in flight, and is followed.
func (v *view) writing(key string) func() bool {
	return func() bool { v.e.Version(); return v.busy[key] }
}

// loading reports that there is no answer yet.
func (v *view) loading() bool { return !v.list.State().HasData }

// failure is the card of something that could not be read, with its reason.
func (v *view) failure(err error, retry func()) {
	kit.Notice(kit.NoticeOptions{
		Status: kit.StatusDanger, Title: v.e.T.T("errorBoundaryTitle"), Description: err.Error(),
		Action: func() { kit.Button(kit.Secondary, kit.ButtonSm, "", v.e.T.T("retry"), retry) },
	})
}

func (v *view) plugins() []api.CCPluginResponse { return v.list.State().Data.Plugins }

func find(plugins []api.CCPluginResponse, id string) (api.CCPluginResponse, bool) {
	i := slices.IndexFunc(plugins, func(p api.CCPluginResponse) bool { return p.ID == id })
	if i < 0 {
		return api.CCPluginResponse{}, false
	}
	return plugins[i], true
}

// activeID is the plugin the detail shows, the first of the answer when the one
// clicked is gone, "" without plugins.
func (v *view) activeID() string {
	plugins, id := v.plugins(), v.current.Get()
	if _, ok := find(plugins, id); ok {
		return id
	}
	if len(plugins) == 0 {
		return ""
	}
	return plugins[0].ID
}

// sorted is the list's order: the enabled ones first, then by name.
func (v *view) sorted() []api.CCPluginResponse {
	c := collate.New(language.Und)
	out := slices.Clone(v.plugins())
	slices.SortStableFunc(out, func(a, b api.CCPluginResponse) int {
		if a.Enabled != b.Enabled {
			if a.Enabled {
				return -1
			}
			return 1
		}
		return c.CompareString(a.Name, b.Name)
	})
	return out
}

// chosen are the checked plugins still installed that can go.
func (v *view) chosen() []api.CCPluginResponse {
	var out []api.CCPluginResponse
	for _, p := range v.plugins() {
		if v.checked.Has(p.ID) && !p.BuiltIn {
			out = append(out, p)
		}
	}
	return out
}

func scopeNames(p api.CCPluginResponse) []string {
	out := make([]string, len(p.Scopes))
	for i, s := range p.Scopes {
		out[i] = s.Scope
	}
	return out
}

// displayScope is the scope a plugin shows when none was picked.
func displayScope(p api.CCPluginResponse) string {
	names := scopeNames(p)
	if p.DisplayScope != nil && slices.Contains(names, *p.DisplayScope) {
		return *p.DisplayScope
	}
	if len(names) > 0 {
		return names[0]
	}
	return "global"
}

// scopeFor is the picked scope while p is installed there, else its own.
func (v *view) scopeFor(p api.CCPluginResponse) string {
	if v.scopeOf == p.ID && slices.Contains(scopeNames(p), v.scope) {
		return v.scope
	}
	return displayScope(p)
}

func (v *view) scopeLabel(scope string) string {
	switch scope {
	case "global":
		return v.e.T.T("scopeSwitchGlobal")
	case "project":
		return v.e.T.T("scopeSwitchProject")
	case "local":
		return v.e.T.T("scopeSwitchLocal")
	}
	return scope
}

// installScope is where the market installs: the scope shown in the detail.
func (v *view) installScope() string {
	if p, ok := find(v.plugins(), v.activeID()); ok {
		return v.scopeFor(p)
	}
	return "global"
}

func (v *view) ask(c *confirmation) {
	v.asking.Set(c)
	v.askOpen.Set(true)
}

func (v *view) confirmDialog() {
	type shown struct {
		c    *confirmation
		body string
	}
	kit.DynamicOn(func() shown {
		c := v.asking.Get()
		if c == nil {
			return shown{}
		}
		v.e.Version() // the body counts what is chosen
		return shown{c, c.body()}
	}, func(q shown) {
		if q.c == nil {
			return
		}
		kit.AlertDialog(v.askOpen, kit.AlertOptions{
			Title: q.c.title, Body: q.body, Width: 420,
			Danger: q.c.status == kit.StatusDanger, Circle: q.c.status,
			Cancel: v.e.T.T("cancel"), Confirm: q.c.confirm,
			OnConfirm: q.c.run, Pending: q.c.pending, Disabled: q.c.disabled,
		})
	})
}

func (v *view) askBulk() {
	const key = "bulk"
	t := v.e.T
	v.ask(&confirmation{
		title: t.T("bulkDeleteConfirmTitle"), confirm: t.T("deleteSelected"), status: kit.StatusDanger,
		body: func() string {
			var names []string
			for _, p := range v.chosen() {
				names = append(names, p.Name)
			}
			return t.T("bulkUninstallPluginsConfirm", "count", len(names)) + "\n" + strings.Join(names, ", ")
		},
		pending:  func() bool { v.e.Version(); return v.busy[key] },
		disabled: func() bool { v.e.Version(); return len(v.chosen()) == 0 },
		run: func() {
			chosen := v.chosen()
			var removed []string
			v.run(key, func(ctx context.Context) error {
				var err error
				removed, err = v.api.UninstallPlugins(ctx, chosen)
				v.e.Queries.PluginsRemoved()
				return err
			}, func(err error) {
				for _, id := range removed {
					v.market.uninstalled(id)
				}
				if err != nil {
					v.danger(t.T("bulkUninstallPluginsFailed", "error", err.Error()), "")
					return
				}
				v.success(t.T("pluginsUninstalled", "count", len(chosen)), "")
				current := v.current.Peek()
				if slices.ContainsFunc(chosen, func(p api.CCPluginResponse) bool { return p.ID == current }) {
					v.current.Set("")
				}
				v.checked.Clear()
				v.scopeOf = ""
				v.askOpen.Set(false)
			})
		},
	})
}
