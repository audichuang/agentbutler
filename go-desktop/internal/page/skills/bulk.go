package skills

// components/bulk-delete-dialog.tsx and bulk-manage-group-agents-dialog.tsx,
// for skills.

import (
	"context"
	"errors"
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

// BulkDelete asks to remove every skill of groups; done runs once all went.
func (d *Dialogs) BulkDelete(groups []page.SkillGroup, projectPath string, done func()) {
	e, t := d.e, d.e.T
	targets := make([]logic.DeleteGroup, len(groups))
	key := query.Key{"bulk-holders", projectPath}
	for i, g := range groups {
		targets[i] = logic.DeleteGroup{Key: g.Name, Items: deleteItems(g.Items)}
		key = append(key, g.Name)
		for _, item := range targets[i].Items {
			key = append(key, item.Source, item.Agent)
		}
	}
	pending, include := ui.NewSignal(false), ui.NewSignal(false)

	d.show(func(open *ui.Signal[bool]) {
		holders := page.Use(e, query.Holders(key, func(ctx context.Context) (logic.Holders, error) {
			return logic.FetchBulkHolders(ctx, e.API.SkillHolders, targets, "skill", projectPath)
		}))
		// plan is empty until the server said who manages what.
		plan := func() logic.BulkDeletePlan {
			st := holders.State()
			if !st.HasData || st.Err != nil || st.Fetching {
				return logic.BulkDeletePlan{}
			}
			return logic.BuildBulkDeleteRequests(targets, "skill", st.Data, include.Get(), projectPath)
		}
		run := func() {
			p, unmanaged := plan(), include.Peek()
			if pending.Peek() || len(p.SkillDeletes) == 0 {
				return
			}
			pending.Set(true)
			go func() {
				var failures []logic.BulkFailedItem
				// One at a time: every delete takes the server's mutation lock.
				for _, del := range p.SkillDeletes {
					res, err := logic.DeleteSkill(context.Background(), e.API, logic.DeleteSkillOptions{
						Name: del.Name, Scopes: del.Scopes, Context: "bulk", Text: d.text, Invalidate: e.Queries.SkillsWritten,
						Intent: logic.DeleteIntent{Kind: "from-agents", Agents: del.Agents, IncludeUnmanaged: unmanaged},
					})
					if err == nil && !res.Success {
						why := res.Message
						if why == "" {
							why = t.T("failedToDeleteSkill")
						}
						err = errors.New(why)
					}
					if err != nil {
						failures = append(failures, logic.BulkFailedItem{Name: del.Name, Error: err.Error()})
					}
				}
				for _, name := range p.SkippedGroupKeys {
					failures = append(failures, logic.BulkFailedItem{Name: name, Error: t.T("bulkDeleteKept")})
				}
				e.Post(func() {
					pending.Set(false)
					if len(failures) > 0 {
						count, items := logic.BulkFailureItemsLabel(failures)
						d.toast(kit.StatusDanger, t.T("bulkDeleteFailedItems", "count", count, "items", items))
						return
					}
					done()
					open.Set(false)
				})
			}()
		}
		kit.WarnModal(open, kit.ModalOptions{Title: t.T("bulkDeleteConfirmTitle"), Close: t.T("menu.close")}, func() {
			// No padding of its own, unlike the page's other dialogs.
			ui.Column().Style(s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
				type shown struct {
					fetching bool
					why      string
				}
				kit.DynamicOn(func() shown {
					st := holders.State()
					v := shown{fetching: st.Fetching}
					if st.Err != nil {
						v.why = st.Err.Error()
					}
					return v
				}, func(v shown) {
					switch {
					case v.fetching:
						ui.Row().Style(s.Padding(kit.Space6+kit.Space2, 0), s.Justify(s.Center)).Children(func() { kit.Spinner(24) })
					case v.why != "":
						d.readFailed(holders.State().Err, func() { holders.Refetch() })
					default:
						kit.Text(t.T("bulkDeleteSkillConfirm", "count", len(targets)), kit.TextSm, kit.LineSm, kit.Muted)
						// Some may be hidden by the search.
						names := make([]string, len(targets))
						for i, g := range targets {
							names[i] = g.Key
						}
						kit.Text(strings.Join(names, ", "), kit.TextSm, kit.LineSm, kit.Foreground).Style(s.MarginTop(kit.Space2))
						d.bulkUnmanaged(targets, holders.State().Data, include, pending.Get)
					}
				})
			})
		}, func() {
			kit.Button(kit.Secondary, 44, "", t.T("cancel"), func() { open.Set(false) }).Disabled(pending.Get)
			kit.PendingButton(kit.Destructive, 44, "", t.T("deleteSelected"), pending.Get, run).Style(s.MinWidth(120)).
				Disabled(func() bool { return pending.Get() || len(plan().SkillDeletes) == 0 })
		})
	})
}

func (d *Dialogs) bulkUnmanaged(targets []logic.DeleteGroup, holders logic.Holders, include *ui.Signal[bool], pending func() bool) {
	t := d.e.T
	var agents []string
	for _, item := range logic.CollectUnmanagedDeleteTargets(targets, holders, "skill") {
		if item.Agent != "" && !slices.Contains(agents, item.Agent) {
			agents = append(agents, item.Agent)
		}
	}
	if len(agents) == 0 {
		return
	}
	names := d.e.Agents()
	ui.Column().Style(
		s.MarginTop(kit.Space4), s.Padding(kit.Space3), s.Radius(kit.RadiusSm), s.Background(kit.SurfaceSecondary), s.Align(s.Stretch),
	).Children(func() {
		kit.Line(strings.ToUpper(t.T("bulkDeleteUnmanagedTitle")), kit.TextXS, kit.LineXS, kit.Muted).Role(ui.RoleHeading).Level(4).
			Style(s.FontWeight(s.Medium), s.LetterSpacing(.3), s.MarginBottom(kit.Space1))
		kit.Text(t.T("bulkDeleteUnmanagedHint"), kit.TextXS, kit.LineXS, kit.Muted).Style(s.MarginBottom(kit.Space2))
		ui.Column().Style(s.Gap(kit.Space1), s.MarginBottom(kit.Space3), s.Align(s.Stretch)).Children(func() {
			for _, id := range agents {
				kit.Line(names.Name(id), kit.TextSm, kit.LineSm, kit.Foreground)
			}
		})
		kit.Checkbox(include, t.T("deleteSkillIncludeUnmanaged"), kit.CheckOptions{}).Disabled(pending)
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
									ui.Show(func() bool { return len(coverageByAgent(coverage.State().Data)[a.ID].SharedWith) > 0 }, func() {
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
			}, e.Queries.SkillsWritten)
		})
		of.View()
	})
}
