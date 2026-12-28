package mcp

// components/bulk-delete-dialog.tsx and bulk-manage-group-agents-dialog.tsx,
// for servers.

import (
	"context"
	"slices"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

type bulk struct {
	manage, remove func()
	dialogs        func()
}

// selected are the checked groups that are still there.
func (v *view) selected() []page.McpGroup {
	return slices.DeleteFunc(v.groups(), func(g page.McpGroup) bool { return !v.sel.Has(g.Key) })
}

func (v *view) newBulk() bulk {
	removeOpen, removeDialog := v.bulkDelete()
	manageOpen, manageDialog := v.bulkAgents()
	return bulk{manage: manageOpen, remove: removeOpen, dialogs: func() {
		removeDialog()
		manageDialog()
	}}
}

func (v *view) bulkDelete() (show, dialog func()) {
	t := v.e.T
	open, pending := ui.NewSignal(false), ui.NewSignal(false)
	remove := func() {
		var groups []logic.DeleteGroup
		names := map[string]string{}
		for _, g := range v.selected() {
			group := logic.DeleteGroup{Key: g.Key}
			for _, m := range g.Items {
				item := logic.DeleteItem{Name: m.Name, Agent: deref(m.Agent)}
				if m.Source != nil {
					item.Source = string(*m.Source)
				}
				group.Items = append(group.Items, item)
			}
			names[g.Key] = g.Items[0].Name
			groups = append(groups, group)
		}
		if len(groups) == 0 || pending.Peek() {
			return
		}
		plan := logic.BuildBulkDeleteRequests(groups, "mcp", logic.Holders{}, false, v.root)
		errs := make([]error, len(plan.Requests))
		pending.Set(true)
		v.run(func(ctx context.Context) {
			var wg sync.WaitGroup
			for i, r := range plan.Requests {
				wg.Go(func() { errs[i] = v.e.API.DeleteMcp(ctx, r.Name, r.Agent, r.Scope, r.ProjectRoot, r.Agents) })
			}
			wg.Wait()
		}, func() {
			pending.Set(false)
			var failures []logic.BulkFailedItem
			for i, err := range errs {
				if err != nil {
					r := plan.Requests[i]
					failures = append(failures, logic.BulkFailedItem{Name: r.Name, Agent: r.Agent, Error: v.why(err)})
				}
			}
			for _, key := range plan.SkippedGroupKeys {
				failures = append(failures, logic.BulkFailedItem{Name: names[key], Error: t.T("bulkDeleteKept")})
			}
			if len(failures) > 0 {
				count, items := logic.BulkFailureItemsLabel(failures)
				v.toast(kit.StatusDanger, t.T("bulkDeleteFailedItems", "count", count, "items", items), "")
				return
			}
			open.Set(false)
			v.sel.Set()
			v.multi.Set(false)
		})
	}
	dialog = func() {
		kit.WarnModal(open, kit.ModalOptions{Title: t.T("bulkDeleteConfirmTitle"), Close: t.T("menu.close")}, func() {
			ui.Text(func() string {
				v.e.Version()
				// Some may be hidden by the search.
				var names []string
				for _, g := range v.selected() {
					names = append(names, g.Items[0].Name)
				}
				return t.T("bulkDeleteMcpConfirm", "count", len(names)) + "\n" + strings.Join(names, ", ")
			})
		}, func() {
			kit.Button(kit.Secondary, 44, "", t.T("cancel"), func() { open.Set(false) }).Disabled(pending.Get)
			kit.PendingButton(kit.Destructive, 44, "", t.T("deleteSelected"), pending.Get, remove).Style(s.MinWidth(120))
		})
	}
	return func() { open.Set(true) }, dialog
}

func (v *view) bulkAgents() (show, dialog func()) {
	t := v.e.T
	open, of := ui.NewSignal(false), page.NewGroupAgents(v.e, v.place())
	var agents []api.AgentInfo
	count := 0
	show = func() {
		var resources []logic.InstalledSkill
		for _, g := range v.selected() {
			r := logic.InstalledSkill{Name: g.Items[0].Name}
			for _, m := range g.Items {
				if deref(m.Agent) != "" {
					r.Items = append(r.Items, logic.Install{Agent: *m.Agent, Source: v.scope})
				}
			}
			resources = append(resources, r)
		}
		agents = v.capableIn(v.scope, nil)
		count = len(resources)
		of.Start(resources)
		open.Set(true)
	}
	dialog = func() {
		kit.Modal(open, kit.ModalOptions{Title: t.T("bulkManageMcpAgents"), Close: t.T("menu.close"), Width: dialogWidth}, func() {
			padded(kit.Space3, func() {
				ui.Text(t.T("bulkManageMcpAgentsHint", "count", count))
				if len(agents) == 0 {
					ui.Text(t.T("noTargetAgents"))
					return
				}
				ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch)).Children(func() {
					for _, a := range agents {
						ui.Row().Style(s.PaddingX(kit.Space2), s.PaddingY(kit.Space1_5), s.Gap(kit.Space3), s.Align(s.Center), s.Radius(kit.RadiusSm)).Children(func() {
							box := kit.CheckboxMixed(of.Box(a.ID), a.DisplayName, kit.CheckOptions{Secondary: true})
							box.Style(s.Grow(1)).Disabled(of.Applying.Get)
							kit.Text(of.Share(a.ID), kit.TextXS, kit.LineXS, kit.Muted)
						})
					}
				})
			})
		}, func() {
			of.Footer(open, func() []api.AgentInfo { return agents }, v.written)
		})
		of.View()
	}
	return show, dialog
}
