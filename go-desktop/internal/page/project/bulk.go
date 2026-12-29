package project

// components/bulk-delete-dialog.tsx for servers and skills together.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// groups are the servers and skills there are.
func (d *detail) groups() ([]page.McpGroup, []page.SkillGroup) {
	every := func(string) bool { return true }
	return page.GroupMcps(d.mcps(), every), page.GroupSkills(d.projectSkills(), every)
}

func (d *detail) listed() []logic.DeleteGroup {
	mcps, skills := d.groups()
	return append(page.McpsToDelete(mcps), page.SkillsToDelete(skills)...)
}

// checked are the groups checked and still there, servers before skills.
func (d *detail) checked() []logic.DeleteGroup {
	mcps, skills := d.groups()
	mcps = slices.DeleteFunc(mcps, func(g page.McpGroup) bool { return !d.mcpSel.Has(g.Key) })
	skills = slices.DeleteFunc(skills, func(g page.SkillGroup) bool { return !d.skillSel.Has(g.Name) })
	return append(page.McpsToDelete(mcps), page.SkillsToDelete(skills)...)
}

func (d *detail) bulkDelete() {
	t, open := d.e.T, d.bulkOpen
	of := page.NewBulkDelete(d.e, d.project.Path, d.checked, d.listed)
	ui.Watch(open.Get, func(on, _ bool) {
		if on {
			of.Start()
		}
	})
	remove := func() {
		of.Run(func() {
			open.Set(false)
			d.mcpSel.Clear()
			d.choose("", "")
		})
	}

	kit.WarnModal(open, kit.ModalOptions{Title: t.T("bulkDeleteConfirmTitle"), Close: t.T("menu.close")}, func() {
		kit.DynamicOn(func() [2]string {
			switch h := of.Holders(); {
			case h.Reading:
				return [2]string{"loading"}
			case h.Err != nil:
				return [2]string{"", h.Err.Error()}
			}
			return [2]string{}
		}, func(now [2]string) {
			switch {
			case now[0] != "":
				ui.Column().Style(s.PaddingY(32), s.Align(s.Center)).Children(func() { kit.Spinner(24) })
			case now[1] != "":
				ui.Column().Style(
					s.Padding(kit.Space3), s.Radius(kit.RadiusSm), s.Background(kit.DangerSoft), s.Align(s.Stretch),
				).Role(ui.RoleAlert).Label(now[1]).Children(func() {
					kit.Text(now[1], kit.TextSm, kit.LineSm, kit.Danger)
				})
			default:
				ui.Text(func() string {
					names := of.Names()
					return t.T("bulkDeleteMixedConfirm", "count", len(names)) + "\n" + strings.Join(names, ", ")
				})
				ui.Show(of.SharedToo, func() {
					kit.Text(t.T("deleteSkillSharedToo"), kit.TextXS, kit.LineXS, kit.Muted).Style(s.MarginTop(kit.Space2))
				})
				ui.Dynamic(func() {
					names := of.Unmanaged()
					if len(names) == 0 {
						return
					}
					ui.Column().Style(
						s.MarginTop(kit.Space4), s.Padding(kit.Space3), s.Gap(kit.Space2), s.Radius(kit.RadiusSm),
						s.Background(kit.SurfaceSecondary), s.Align(s.Stretch),
					).Children(func() {
						kit.Text(t.T("bulkDeleteUnmanagedTitle"), kit.TextXS, kit.LineXS, kit.Muted).Style(s.FontWeight(s.Medium))
						kit.Text(t.T("bulkDeleteUnmanagedHint"), kit.TextXS, kit.LineXS, kit.Muted)
						for _, name := range names {
							kit.Text(name, kit.TextSm, kit.LineSm, kit.Foreground)
						}
						kit.Checkbox(of.Include, t.T("deleteSkillIncludeUnmanaged"), kit.CheckOptions{}).Disabled(of.Pending.Get)
					})
				})
			}
		})
	}, func() {
		kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(of.Pending.Get)
		kit.PendingButton(kit.Destructive, kit.ButtonMd, "", t.T("deleteSelected"), of.Pending.Get, remove).
			Style(s.MinWidth(120)).Disabled(of.Blocked)
	})
}
