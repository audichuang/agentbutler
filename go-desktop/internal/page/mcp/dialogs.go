package mcp

// components/manage-agents-dialog.tsx and transfer-dialog.tsx, for servers.

import (
	"context"
	"maps"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

const dialogWidth = 512

func supports(a api.AgentInfo, scope string) bool { return logic.SupportsMcpScope(a, scope) }

func newResults() *ui.Signal[map[string]result] {
	return ui.NewSignalFunc(map[string]result{}, maps.Equal[map[string]result, map[string]result])
}

func installScope(scope string) api.InstallScopeDto { return api.InstallScopeDto(scope) }

func outcomes(rows []api.OperationResultDto) map[string]result {
	out := map[string]result{}
	for _, r := range rows {
		action := ""
		switch r.Action {
		case api.OperationActionDtoCopy:
			action = "add"
		case api.OperationActionDtoDelete:
			action = "remove"
		}
		now := result{status: "success", action: action}
		if !r.Success {
			now = result{status: "error", action: action, why: deref(r.Error)}
		}
		// An agent with a refused row stays refused.
		if out[r.Agent].status != "error" {
			out[r.Agent] = now
		}
	}
	return out
}

func failedResults(added, removed []string, why string) map[string]result {
	out := map[string]result{}
	for _, a := range added {
		out[a] = result{status: "error", action: "add", why: why}
	}
	for _, a := range removed {
		out[a] = result{status: "error", action: "remove", why: why}
	}
	return out
}

func pendingResults(agents []string) map[string]result {
	out := map[string]result{}
	for _, a := range agents {
		out[a] = result{status: "pending"}
	}
	return out
}

type dialog struct {
	show   func()
	dialog func()
}

func (v *view) newManage(group func() page.McpGroup) dialog {
	t := v.e.T
	open, applying := ui.NewSignal(false), ui.NewSignal(false)
	removal := page.NewRemoval(v.e, applying.Set)
	results := newResults()
	// What it opened for, whatever the page shows by now; name is target's.
	var target page.McpGroup
	name := ui.NewSignal("")
	var agents []api.AgentInfo
	var choice *page.AgentChoice

	installed := func() []string {
		items := group().Items
		if len(items) == 0 {
			items = target.Items
		}
		var out []string
		for _, m := range items {
			if id := orDefault(m.Agent, "default"); !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	apply := func(added, removed []string) {
		touched := append(slices.Clone(added), removed...)
		results.Set(pendingResults(touched))
		applying.Set(true)
		source, client := target.Items[0], v.e.API
		var res api.OperationBatchResponse
		var err error
		v.run(func(ctx context.Context) {
			res, err = v.place().Reconcile(ctx, client, orDefault(source.Agent, "claude"), source.Name, added, removed)
		}, func() {
			applying.Set(false)
			switch {
			case err != nil:
				results.Set(failedResults(added, removed, v.why(err)))
				v.toast(kit.StatusDanger, v.why(err), "")
			case res.FailedCount > 0:
				results.Set(outcomes(res.Results))
				v.toast(kit.StatusDanger, t.T("agentChangesFailed", "success", res.SuccessCount, "failed", res.FailedCount), "")
			default:
				v.toast(kit.StatusSuccess, t.T("agentChangesApplied", "count", res.SuccessCount), "")
				open.Set(false)
			}
		})
	}
	press := func() {
		d := choice.Diff()
		if applying.Peek() || len(d.Added)+len(d.Removed) == 0 {
			return
		}
		removal.Ask(v.place(), page.Taking(target.Items[0].Name, d.Removed), page.Question{}, func() { apply(d.Added, d.Removed) })
	}
	return dialog{
		show: func() {
			g := group()
			if len(g.Items) == 0 {
				return
			}
			target = g
			name.Set(g.Items[0].Name)
			agents = v.capableIn(v.scope, logic.SupportsMcp)
			choice = page.NewAgentChoice(func() []api.AgentInfo { return agents }, installed)
			results.Set(map[string]result{})
			open.Set(true)
		},
		dialog: func() {
			kit.DynamicOn(name.Get, func(name string) {
				title := t.T("manageAgents")
				if name != "" {
					title = t.T("manageAgentsOf", "name", name)
				}
				kit.Modal(open, kit.ModalOptions{Title: title, Close: t.T("menu.close"), Width: dialogWidth}, func() {
					padded(0, func() {
						agentRows(t.T("selectAgentsForMcp"), func() {
							for _, a := range agents {
								on := func() bool { return slices.Contains(choice.Diff().Selected, a.ID) }
								checked := ui.NewSignal(on())
								ui.Watch(on, func(now, _ bool) { checked.Set(now) })
								v.agentRow(a, checked, applying.Get, func() result { return results.Get()[a.ID] }, func() string { return choice.Diff().Labels[a.ID] }).
									OnChange(func() { choice.Toggle(a.ID, checked.Peek()) })
							}
						})
					})
				}, func() {
					removal.View()
					kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(applying.Get)
					kit.DynamicOn(applying.Get, func(on bool) {
						label := t.T("applyChanges")
						if on {
							label = t.T("applying")
						}
						kit.Button(kit.Primary, kit.ButtonMd, "", label, press).Disabled(func() bool {
							d := choice.Diff()
							return applying.Get() || len(d.Added)+len(d.Removed) == 0
						})
					})
				})
			})
		},
	}
}

func (v *view) newTransfer(group func() page.McpGroup) dialog {
	t := v.e.T
	open, applying := ui.NewSignal(false), ui.NewSignal(false)
	destination := ui.NewSignal("")
	chosen := ui.NewSignalFunc[[]string](nil, slices.Equal[[]string])
	results := newResults()
	var source api.McpResponse
	// The servers of the chosen destination, nil until one is chosen.
	var there *page.Query[[]api.McpResponse]
	holds := func(agent string) bool {
		return slices.ContainsFunc(there.State().Data, func(m api.McpResponse) bool {
			return m.Name == source.Name && deref(m.Agent) == agent
		})
	}
	// blocked is when there is nothing to send, or it is not yet known.
	blocked := func() bool {
		if destination.Get() == "" || len(chosen.Get()) == 0 || applying.Get() || there == nil {
			return true
		}
		q := there.State()
		return !q.HasData || q.Fetching || !slices.ContainsFunc(chosen.Get(), func(a string) bool { return !holds(a) })
	}

	// A project's page also offers the global scope, as the value "global",
	// which no project's path is.
	const global = "global"
	transfer := func() {
		path, agents := destination.Peek(), chosen.Peek()
		if applying.Peek() || path == "" || len(agents) == 0 {
			return
		}
		req := api.TransferRequest{Source: v.place().Locator(orDefault(source.Agent, "claude"), source.Name)}
		for _, a := range agents {
			to := api.TargetDto{Agent: a, Scope: installScope("global")}
			if path != global {
				to.Scope, to.ProjectRoot = installScope("project"), &path
			}
			req.Destinations = append(req.Destinations, to)
		}
		results.Set(pendingResults(agents))
		applying.Set(true)
		client, queries := v.e.API, v.e.Queries
		var res api.OperationBatchResponse
		var err error
		v.run(func(ctx context.Context) {
			res, err = client.TransferMcp(ctx, req)
			queries.SkillsWritten()
			queries.SubAgentsWritten()
		}, func() {
			applying.Set(false)
			switch {
			case err != nil:
				results.Set(failedResults(agents, nil, v.why(err)))
				v.toast(kit.StatusDanger, v.why(err), "")
			case res.FailedCount > 0:
				results.Set(outcomes(res.Results))
				v.toast(kit.StatusDanger, t.T("agentChangesFailed", "success", res.SuccessCount, "failed", res.FailedCount), "")
			default:
				v.toast(kit.StatusSuccess, t.T("transferApplied", "count", res.SuccessCount), "")
				open.Set(false)
			}
		})
	}

	// nameOf is what a destination is called.
	nameOf := func(path string) string {
		if path == global {
			return t.T("globalScope")
		}
		projects := ui.Untrack(v.e.Projects)
		if i := slices.IndexFunc(projects, func(p logic.Project) bool { return p.Path == path }); i >= 0 {
			return projects[i].Name
		}
		return path
	}
	// agentsAt is the choice of agents for the destination at path.
	agentsAt := func(path string) {
		name, scope, root := nameOf(path), "project", path
		if path == global {
			scope, root = "global", ""
		}
		there = page.Use(v.e, query.McpList(v.e.API, scope, root))
		label := t.T("selectAgentsForCopy", "destination", name)
		kit.Label(label)
		type state struct {
			loading bool
			why     string
		}
		kit.DynamicOn(func() state {
			q := there.State()
			switch {
			case q.Err != nil && !q.Fetching:
				return state{why: page.Reason(q.Err)}
			case !q.HasData || q.Fetching && !applying.Get():
				return state{loading: true}
			}
			return state{}
		}, func(now state) {
			switch {
			case now.loading:
				ui.Column().Style(s.PaddingY(32), s.Align(s.Center)).Label(t.T("loadingDestinations")).Children(func() {
					kit.Spin(kit.Icon("ArrowPath", 20, kit.Muted), time.Second)
				})
				return
			case now.why != "":
				// An unread destination must not pass for an empty one.
				kit.Notice(kit.NoticeOptions{
					Status: kit.StatusDanger, Title: t.T("errorBoundaryTitle"), Description: now.why,
					Action: func() { kit.Button(kit.Secondary, kit.ButtonSm, "", t.T("retry"), there.Refetch) },
				})
				return
			}
			transport := source.Transport
			agents := v.capableIn(scope, func(a api.AgentInfo) bool { return logic.SupportsMcpTransport(a, &transport) })
			if len(agents) == 0 {
				ui.Text(t.T("noTargetAgents"))
				return
			}
			agentRows(label, func() {
				for _, a := range agents {
					has := func() bool { return holds(a.ID) }
					checked := ui.NewSignal(slices.Contains(chosen.Peek(), a.ID))
					ui.Watch(checked.Get, func(on, _ bool) {
						keys := slices.DeleteFunc(slices.Clone(chosen.Peek()), func(k string) bool { return k == a.ID })
						if on {
							keys = append(keys, a.ID)
						}
						chosen.Set(keys)
					})
					v.agentRow(a, checked, func() bool { return applying.Get() || has() },
						func() result { return results.Get()[a.ID] }, func() string {
							switch {
							case has():
								return "installed"
							case checked.Get():
								return "adding"
							}
							return "unconfigured"
						})
				}
			})
		})
	}

	return dialog{
		show: func() {
			source = group().Items[0]
			destination.Set("")
			there = nil
			chosen.Set(nil)
			results.Set(map[string]result{})
			open.Set(true)
		},
		dialog: func() {
			kit.Modal(open, kit.ModalOptions{Title: t.T("transfer"), Close: t.T("menu.close"), Width: dialogWidth}, func() {
				padded(kit.Space4, func() {
					ui.Text(t.T("transferDescription", "name", source.Name))
					// From a project: the global scope and the other projects.
					var paths []string
					if v.root != "" {
						paths = []string{global}
					}
					for _, p := range ui.Untrack(v.e.Projects) {
						if p.Path != v.root {
							paths = append(paths, p.Path)
						}
					}
					if len(paths) == 0 {
						ui.Text(t.T("noTransferDestinations"))
						return
					}
					ui.Watch(destination.Get, func(now, before string) {
						if now != before {
							chosen.Set(nil)
							results.Set(map[string]result{})
						}
					})
					ui.Column().Style(s.Align(s.Stretch)).Children(func() {
						kit.Label(t.T("selectDestinationScope"))
						kit.SelectBox(destination, paths, kit.SelectOptions{
							Secondary: true, NoMark: true, Placeholder: t.T("selectScopePlaceholder"),
							Name: nameOf,
						}).Label(t.T("selectDestinationScope"))
					})
					kit.DynamicOn(destination.Get, func(path string) {
						if path == "" {
							return
						}
						ui.Column().Style(s.Align(s.Stretch)).Children(func() { agentsAt(path) })
					})
					ui.Show(applying.Get, func() {
						ui.Text(t.T("copyingToTargets", "count", len(chosen.Peek())))
					})
				})
			}, func() {
				kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) })
				kit.PendingButton(kit.Primary, kit.ButtonMd, "", t.T("transfer"), applying.Get, transfer).Disabled(blocked)
			})
		},
	}
}

// padded is a dialog body whose parts are gap apart.
func padded(gap float32, body func()) {
	ui.Column().Style(s.PaddingY(kit.Space2), s.Gap(gap), s.Align(s.Stretch)).Children(body)
}
