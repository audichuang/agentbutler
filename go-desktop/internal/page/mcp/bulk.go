package mcp

// components/bulk-delete-dialog.tsx and bulk-manage-group-agents-dialog.tsx,
// for servers.

import (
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

type bulk struct {
	manage, remove func()
	dialogs        func()
}

// selected are the checked groups that are still there.
func (v *view) selected() []page.McpGroup {
	return slices.DeleteFunc(v.groups(), func(g page.McpGroup) bool { return !v.sel.Has(g.Key) })
}

// hidden counts those of them the search leaves out of the list.
func (v *view) hidden() int {
	shown, n := v.shown(), 0
	for _, g := range v.selected() {
		if !slices.ContainsFunc(shown, func(x page.McpGroup) bool { return x.Key == g.Key }) {
			n++
		}
	}
	return n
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
	open := ui.NewSignal(false)
	of := page.NewBulkDelete(v.e, v.root,
		func() []logic.DeleteGroup { return page.McpsToDelete(v.selected()) },
		func() []logic.DeleteGroup { return page.McpsToDelete(v.groups()) })
	remove := func() {
		of.Run(func() {
			open.Set(false)
			v.sel.Clear()
		})
	}
	dialog = func() {
		kit.WarnModal(open, kit.ModalOptions{Title: t.T("bulkDeleteConfirmTitle"), Close: t.T("menu.close")}, func() {
			ui.Text(func() string {
				// Some may be hidden by the search.
				names := of.Names()
				return t.T("bulkDeleteMcpConfirm", "count", len(names)) + "\n" + strings.Join(names, ", ")
			})
		}, func() {
			kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(of.Pending.Get)
			kit.PendingButton(kit.Destructive, kit.ButtonMd, "", t.T("deleteSelected"), of.Pending.Get, remove).Style(s.MinWidth(120)).
				Disabled(func() bool { return of.Pending.Get() || of.Blocked() })
		})
	}
	return func() {
		of.Start()
		open.Set(true)
	}, dialog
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
						ui.Row().Style(s.PaddingX(kit.Space2), s.PaddingY(kit.Space2), s.Gap(kit.Space3), s.Align(s.Center), s.Radius(kit.RadiusSm)).Children(func() {
							box := kit.CheckboxMixed(of.Box(a.ID), a.DisplayName, kit.CheckOptions{Secondary: true})
							box.Style(s.Grow(1)).Disabled(of.Applying.Get)
							kit.Text(of.Share(a.ID), kit.TextXS, kit.LineXS, kit.Muted)
						})
					}
				})
			})
		}, func() {
			of.Footer(open, func() []api.AgentInfo { return agents }, (*query.Client).McpsReread)
		})
	}
	return show, dialog
}
