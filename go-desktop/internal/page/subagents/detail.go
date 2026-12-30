package subagents

// components/sub-agent-detail.tsx and the delete the page does for it.

import (
	"context"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

func (v *view) detail(key string) {
	t := v.e.T
	confirm := ui.NewSignal(false)
	manage := v.manageDialog(key)
	transfer := v.transferDialog(key)
	// name is the one asked about, as it was when the dialog opened.
	name := ""
	ask := func() {
		if g, ok := v.data.Peek().group(key); ok {
			name = g.primary().Name
			confirm.Set(true)
		}
	}
	ui.Column().Style(s.Grow(1), s.Basis(s.Px(0)), s.MinHeight(s.Px(0)), s.Align(s.Stretch)).Children(func() {
		ui.Dynamic(func() {
			d := v.data.Get()
			g, ok := d.group(key)
			if !ok {
				v.nothingChosen()
				return
			}
			first := g.primary()
			shown := slices.DeleteFunc(slices.Clone(g.items), func(item api.SubAgentResponse) bool {
				return item.Agent != nil && !d.agents.Usable(*item.Agent)
			})
			agent := func(item api.SubAgentResponse) string {
				if item.Agent == nil {
					return "default"
				}
				return *item.Agent
			}
			var roster, ids []string
			for _, a := range d.agents.Info {
				roster = append(roster, a.ID)
			}
			for _, item := range shown {
				ids = append(ids, agent(item))
			}
			ids = logic.SortAgents(ids, roster)
			ui.ScrollView().Style(s.Grow(1), s.Basis(s.Px(0)), s.Align(s.Stretch)).Children(func() {
				ui.Column().Style(s.Padding(kit.Space6), s.Gap(kit.Space6), s.MaxWidth(848), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
					ui.Column().Style(s.Gap(kit.Space8), s.MaxWidth(800), s.Align(s.Stretch)).Children(func() {
						page.DetailHead(func() { kit.Monogram(kit.HueSubAgent, first.Name, 48) }, first.Name, func() {
							if first.Description != nil && *first.Description != "" {
								kit.Text(*first.Description, kit.TextSm, kit.LineSm, kit.Muted)
							}
							page.DetailButtons(func() {
								kit.Button(kit.Primary, kit.ButtonMd, "Cog6Tooth", t.T("manageAgents"), manage.show)
								kit.Button(kit.Secondary, kit.ButtonMd, "DocumentDuplicate", t.T("transfer"), func() {
									// Without an agent there is nothing to copy from.
									if first.Agent != nil {
										transfer.show()
									}
								})
							})
						}, func() {
							kit.IconButton("Pencil", 16, 32, kit.Muted, t.T("editSubAgent"), func() { v.panel.Set(panel{editPanel, key}) })
							kit.IconButton("Trash", 16, 32, s.Color{}, t.T("deleteSubAgent"), ask).
								Style(s.TextColor(kit.Muted), s.Hover(s.Background(kit.DangerSoft), s.TextColor(kit.DangerSoftForeground)))
						})
						if len(ids) > 0 {
							kit.Section(t.T("agents"), func() {
								ui.Row().Style(s.Wrap(true), s.Gap(kit.Space2)).Children(func() {
									for _, id := range ids {
										agentChip(id, d.agents.Name(id))
									}
								})
							})
						}
					})
					if first.Instruction == nil || *first.Instruction == "" {
						v.instruction.Set(false)
					} else {
						label := t.T("subAgentInstruction")
						kit.AccordionGroup([]kit.FoldItem{{Title: label, Open: v.instruction, Body: func() {
							ui.Box().Style(
								s.Padding(kit.Space3), s.Radius(kit.RadiusSm), s.Background(kit.SurfaceSecondary), s.Align(s.Stretch),
							).Children(func() {
								ui.Text(*first.Instruction).Style(
									s.Font("monospace"), s.FontSize(kit.TextXS), s.FixedLineHeight(kit.LineXS), s.TextColor(kit.Foreground),
								).Selectable()
							})
						}}})
					}
				})
			})
		})
	})

	kit.WarningModal(confirm, kit.ModalOptions{Title: t.T("deleteSubAgent"), Close: t.T("menu.close")}, func() {
		ui.Text(t.T("deleteSubAgentConfirm", "name", name))
	}, func() {
		kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { confirm.Set(false) }).Disabled(v.deleting.Get)
		kit.PendingButton(kit.Destructive, kit.ButtonMd, "", t.T("deleteSubAgent"), v.deleting.Get, func() {
			v.delete(key, func() { confirm.Set(false) })
		}).Style(s.MinWidth(s.Px(120)))
	})
	manage.build()
	transfer.build()
}

// agentChip is HeroUI's soft chip holding an agent's mark and name.
func agentChip(id, name string) {
	kit.Chip(kit.DefaultSoft, 32).Style(s.PaddingLeft(kit.Space1), s.PaddingRight(kit.Space3), s.Gap(kit.Space1)).Children(func() {
		page.AgentIcon(id, name, page.IconSM, false)
		kit.Line(name, kit.TextXS, kit.LineXS, kit.DefaultForeground).Style(s.FontWeight(s.Medium))
	})
}

// delete removes the sub-agent from every agent that has it.
func (v *view) delete(key string, done func()) {
	t := v.e.T
	g, ok := v.data.Peek().group(key)
	if !ok || v.deleting.Peek() {
		return
	}
	items := slices.DeleteFunc(slices.Clone(g.items), func(item api.SubAgentResponse) bool { return item.Agent == nil })
	if why := v.twins(items); why != "" {
		done()
		v.danger(why, "")
		return
	}
	v.deleting.Set(true)
	go func() {
		var agents []string
		for _, item := range items {
			agents = append(agents, *item.Agent)
		}
		_, errs := each(items, func(item api.SubAgentResponse) (struct{}, error) {
			return struct{}{}, v.client.DeleteSubAgent(context.Background(), item.Name, *item.Agent, scopeOf(item), v.root, agents...)
		})
		var failures []logic.BulkFailedItem
		for i, item := range items {
			if errs[i] != nil {
				failures = append(failures, logic.BulkFailedItem{Name: item.Name, Agent: *item.Agent, Error: errs[i].Error()})
			}
		}
		// As React, the outcome does not wait for the lists to be read again.
		defer v.queries.SubAgentsWritten()
		v.e.Post(func() {
			v.deleting.Set(false)
			done()
			if len(failures) > 0 {
				count, names := logic.BulkFailureItemsLabel(failures)
				v.danger(t.T("bulkDeleteFailedItems", "count", count, "items", names), "")
				return
			}
			// The project's page says nothing, as React.
			if v.root == "" {
				v.success(t.T("subAgentDeleted"))
			}
			if p := v.panel.Peek(); p.key == key {
				v.panel.Set(panel{})
			}
		})
	}()
}
