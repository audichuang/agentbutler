package skills

// components/manage-skill-agents-dialog.tsx.

import (
	"context"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

const dialogWidth = 512 // sm:max-w-lg

func coverageByAgent(rows []api.AgentSkillCoverageDto) logic.Coverage {
	c := logic.Coverage{}
	for _, r := range rows {
		c[r.ID] = r
	}
	return c
}

// installed are the agents that have a row of g.
func installed(g page.SkillGroup) []string {
	var ids []string
	for _, sk := range g.Items {
		if id := deref(sk.Agent); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// ManageAgents adds and removes the agents that have a skill. group is read
// again after every write, so the boxes follow what is installed by then.
func (d *Dialogs) ManageAgents(group func() (page.SkillGroup, bool), projectPath string) {
	e, t := d.e, d.e.T
	g, ok := group()
	if !ok {
		return
	}
	primary := g.Items[0]
	scope := sourceOf(primary)
	states, applying := newStates(), ui.NewSignal(false)

	has := func() []string {
		// The page redraws when its lists are read again.
		now, ok := group()
		if !ok {
			return nil
		}
		return installed(now)
	}
	// usable also lists a skill's agent that cannot be used now, or it could
	// not be removed; one switched off is not aghub's to manage.
	usable := func() []api.AgentInfo {
		on := has()
		var out []api.AgentInfo
		for _, a := range e.Agents().List {
			if logic.SupportsSkillMutation(a.AgentInfo, scope) && (a.IsUsable || !a.IsDisabled && slices.Contains(on, a.ID)) {
				out = append(out, a.AgentInfo)
			}
		}
		return out
	}
	choice := page.NewAgentChoice(usable, has)

	d.show(func(open *ui.Signal[bool]) {
		coverage := page.Use(e, query.SkillCoverage(e.API, scope, projectPath))
		ready := func() bool { st := coverage.State(); return st.HasData && st.Err == nil }
		// orphans says why the plan cannot run: nothing would be left to copy from.
		orphans := func(c logic.SkillAgentDiff) bool {
			if !logic.WouldOrphanSkill(has(), c.Added, c.Removed) {
				return false
			}
			d.toast(kit.StatusDanger, t.T("manageAgentsAddThenRemove"))
			return true
		}
		at := page.Place{Kind: "skill", Scope: scope, Root: projectPath}
		run := func(c logic.SkillAgentDiff) {
			// What is installed, or known, may have changed while it asked.
			if !ready() || orphans(c) {
				return
			}
			source := deref(primary.Agent)
			if source == "" {
				source = "claude"
			}
			touched := append(slices.Clone(c.Added), c.Removed...)
			applying.Set(true)
			states.Set(each(touched, agentState{pending: true}))
			client, queries := e.API, e.Queries
			go func() {
				res, err := at.Reconcile(context.Background(), client, source, primary.Name, c.Added, c.Removed)
				// A request that failed may have written part of its work.
				queries.SkillsWritten()
				e.Post(func() {
					applying.Set(false)
					if err != nil {
						d.toast(kit.StatusDanger, err.Error())
						states.Set(each(touched, agentState{failed: true}))
						return
					}
					states.Set(results(res.Results))
					d.batch(res, "agentChangesApplied", open)
				})
			}()
		}
		removal := page.NewRemoval(e, applying.Set)
		apply := func() {
			c := choice.Diff()
			if applying.Peek() || !ready() || len(c.Added)+len(c.Removed) == 0 || orphans(c) {
				return
			}
			removal.Ask(at, page.Taking(primary.Name, c.Removed), page.Question{
				Body: t.T("manageAgentsConfirmRemoveBody", "agents", e.Agents().Names(c.Removed)), Confirm: t.T("applyChanges"),
			}, func() { run(c) })
		}
		kit.Modal(open, kit.ModalOptions{Title: t.T("manageAgentsOf", "name", primary.Name), Width: dialogWidth, Close: t.T("menu.close")}, func() {
			ui.Column().Style(bodyInset, s.Gap(kit.Space4), s.Align(s.Stretch), s.NoShrink(true), s.When(applying.Get, s.Opacity(.5))).Children(func() {
				// React leaves the boxes dead and says nothing when the coverage
				// cannot be read.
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
				ui.Dynamic(func() {
					d.agentList(agentList{
						agents: usable(), states: states, coverage: coverageByAgent(coverage.State().Data),
						name: t.T("selectAgentsForSkill"), empty: t.T("noTargetAgents"),
						selected: func() []string { return choice.Diff().Selected },
						change: func(next []string) {
							rows := coverageByAgent(coverage.State().Data)
							choice.Check(logic.ChangeSharedSelection(choice.Diff().Selected, next, rows, page.AgentIDs(usable())))
						},
						diff:     func(id string) string { return choice.Diff().Labels[id] },
						disabled: func() bool { return applying.Get() || !ready() },
					})
				})
			})
		}, func() {
			removal.View()
			kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(applying.Get)
			kit.DynamicOn(applying.Get, func(busy bool) {
				label := t.T("applyChanges")
				if busy {
					label = t.T("applying")
				}
				kit.Button(kit.Primary, kit.ButtonMd, "", label, apply).Disabled(func() bool {
					c := choice.Diff()
					return applying.Get() || !ready() || len(c.Added)+len(c.Removed) == 0
				})
			})
		})
	})
}

// batch says how a transfer or a reconcile went, and closes on a full success.
func (d *Dialogs) batch(res api.OperationBatchResponse, applied string, open *ui.Signal[bool]) {
	t := d.e.T
	if res.FailedCount == 0 {
		open.Set(false)
		read := d.e.Queries.ListsRead()
		go func() {
			<-read
			d.toast(kit.StatusSuccess, t.T(applied, "count", res.SuccessCount)) //keys: agentChangesApplied transferApplied
		}()
		return
	}
	d.toast(kit.StatusDanger, t.T("agentChangesFailed", "success", res.SuccessCount, "failed", res.FailedCount))
}
