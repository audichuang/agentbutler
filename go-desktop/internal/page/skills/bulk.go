package skills

// components/bulk-delete-dialog.tsx and bulk-manage-group-agents-dialog.tsx,
// for skills.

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

// BulkDelete asks to remove every skill of checked, which is followed; done runs
// once all went.
func (d *Dialogs) BulkDelete(checked func() []page.SkillGroup, projectPath string, done func()) {
	t := d.e.T
	groups := func() []logic.DeleteGroup { return page.SkillsToDelete(checked()) }
	of := page.NewBulkDelete(d.e, projectPath, groups, groups)
	of.Start()

	d.show(func(open *ui.Signal[bool]) {
		run := func() {
			of.Run(func() {
				done()
				open.Set(false)
			})
		}
		kit.WarnModal(open, kit.ModalOptions{Title: t.T("bulkDeleteConfirmTitle"), Close: t.T("menu.close")}, func() {
			// No padding of its own, unlike the page's other dialogs.
			ui.Column().Style(s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
				type shown struct {
					fetching   bool
					why, names string
				}
				kit.DynamicOn(func() shown {
					h := of.Holders()
					v := shown{fetching: h.Reading, names: strings.Join(of.Names(), ", ")}
					if h.Err != nil {
						v.why = h.Err.Error()
					}
					return v
				}, func(v shown) {
					switch {
					case v.fetching:
						ui.Row().Style(s.Padding(kit.Space6+kit.Space2, 0), s.Justify(s.Center)).Children(func() { kit.Spinner(24) })
					case v.why != "":
						d.readFailed(of.Holders().Err, of.Read)
					default:
						kit.Text(t.T("bulkDeleteSkillConfirm", "count", len(ui.Untrack(of.Names))), kit.TextSm, kit.LineSm, kit.Muted)
						// Some may be hidden by the search.
						kit.Text(v.names, kit.TextSm, kit.LineSm, kit.Foreground).Style(s.MarginTop(kit.Space2))
						ui.Show(of.SharedToo, func() {
							kit.Text(t.T("deleteSkillSharedToo"), kit.TextXS, kit.LineXS, kit.Muted).Style(s.MarginTop(kit.Space2))
						})
						ui.Dynamic(func() { d.bulkUnmanaged(of) })
					}
				})
			})
		}, func() {
			kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(of.Pending.Get)
			kit.PendingButton(kit.Destructive, kit.ButtonMd, "", t.T("deleteSelected"), of.Pending.Get, run).Style(s.MinWidth(120)).
				Disabled(func() bool { return of.Pending.Get() || of.Blocked() })
		})
	})
}

func (d *Dialogs) bulkUnmanaged(of *page.BulkDelete) {
	t := d.e.T
	agents := of.Unmanaged()
	if len(agents) == 0 {
		return
	}
	ui.Column().Style(
		s.MarginTop(kit.Space4), s.Padding(kit.Space3), s.Radius(kit.RadiusSm), s.Background(kit.SurfaceSecondary), s.Align(s.Stretch),
	).Children(func() {
		kit.Line(strings.ToUpper(t.T("bulkDeleteUnmanagedTitle")), kit.TextXS, kit.LineXS, kit.Muted).Role(ui.RoleHeading).Level(4).
			Style(s.FontWeight(s.Medium), s.LetterSpacing(.3), s.MarginBottom(kit.Space1))
		kit.Text(t.T("bulkDeleteUnmanagedHint"), kit.TextXS, kit.LineXS, kit.Muted).Style(s.MarginBottom(kit.Space2))
		ui.Column().Style(s.Gap(kit.Space1), s.MarginBottom(kit.Space3), s.Align(s.Stretch)).Children(func() {
			for _, name := range agents {
				kit.Line(name, kit.TextSm, kit.LineSm, kit.Foreground)
			}
		})
		kit.Checkbox(of.Include, t.T("deleteSkillIncludeUnmanaged"), kit.CheckOptions{}).Disabled(of.Pending.Get)
	})
}

// BulkManage sets which agents have the skills of source.
func (d *Dialogs) BulkManage(source string, groups []page.SkillGroup, scope, projectPath string) {
	e, t := d.e, d.e.T
	resources := make([]logic.InstalledSkill, len(groups))
	var holding []string
	for i, g := range groups {
		resources[i] = logic.InstalledSkill{Name: g.Name}
		for _, sk := range g.Items {
			if a := deref(sk.Agent); a != "" {
				resources[i].Items = append(resources[i].Items, logic.Install{Agent: a, Source: sourceOf(sk)})
				holding = append(holding, a)
			}
		}
	}
	// An unavailable holder stays listed so it can be removed; a disabled one
	// is not aghub's to manage.
	usable := func() []api.AgentInfo {
		var out []api.AgentInfo
		for _, a := range e.Agents().List {
			if logic.SupportsSkillMutation(a.AgentInfo, scope) && (a.IsUsable || !a.IsDisabled && slices.Contains(holding, a.ID)) {
				out = append(out, a.AgentInfo)
			}
		}
		return out
	}
	ids := func() []string { return page.AgentIDs(usable()) }

	d.show(func(open *ui.Signal[bool]) {
		coverage := page.Use(e, query.SkillCoverage(e.API, scope, projectPath))
		ready := func() bool { st := coverage.State(); return st.HasData && st.Err == nil }
		of := page.NewGroupAgents(e, page.Place{Kind: "skill", Scope: scope, Root: projectPath})
		of.Start(resources)
		kit.Modal(open, kit.ModalOptions{Title: t.T("bulkManageGroupAgents"), Width: dialogWidth, Close: t.T("menu.close")}, func() {
			ui.Column().Style(bodyInset, s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
				kit.Text(t.T("bulkManageGroupAgentsHint", "source", source, "count", len(resources)), kit.TextSm, kit.LineSm, kit.Muted).
					Style(s.MarginBottom(kit.Space3))
				kit.DynamicOn(func() string {
					if err := coverage.State().Err; err != nil {
						return err.Error()
					}
					return ""
				}, func(why string) {
					if why != "" {
						d.loadFailed(coverage.State().Err, func() { coverage.Refetch() })
					}
				})
				kit.DynamicOn(func() string { return strings.Join(ids(), " ") }, func(string) {
					agents := usable()
					if len(agents) == 0 {
						kit.Text(t.T("noTargetAgents"), kit.TextSm, kit.LineSm, kit.Muted)
						return
					}
					ui.Column().Style(s.Gap(kit.Space1), s.Align(s.Stretch), s.When(of.Applying.Get, s.Opacity(.5))).Children(func() {
						for _, a := range agents {
							state := of.Box(a.ID)
							ui.Row().Style(s.PaddingX(kit.Space2), s.PaddingY(kit.Space1_5), s.Gap(kit.Space3), s.Align(s.Center), s.Radius(kit.RadiusSm), s.Hover(s.Background(kit.SurfaceSecondary))).Children(func() {
								ui.Column().Style(s.Grow(1), s.Align(s.Start)).Children(func() {
									kit.CheckboxMixed(state, a.DisplayName, kit.CheckOptions{Secondary: true}).
										Disabled(func() bool { return of.Applying.Get() || !ready() }).
										OnChange(func() {
											// An agent that shares a slot goes with it.
											next := state.Peek()
											for _, id := range logic.ExpandSelection([]string{a.ID}, coverageByAgent(coverage.State().Data), ids()) {
												of.Box(id).Set(next)
											}
										})
									ui.Show(func() bool {
										return len(logic.ExpandSelection([]string{a.ID}, coverageByAgent(coverage.State().Data), ids())) > 1
									}, func() {
										kit.Text(t.T("sourceSharedAgentGroup"), kit.TextXS, kit.LineXS, kit.Muted).Style(s.PaddingLeft(kit.Space6 + kit.Space1))
									})
								})
								kit.Text(of.Share(a.ID), kit.TextXS, kit.LineXS, kit.Muted)
							})
						}
					})
				})
			})
		}, func() {
			of.Footer(open, func() []api.AgentInfo {
				if !ready() {
					return nil
				}
				return usable()
			}, (*query.Client).SkillsWritten)
		})
	})
}
