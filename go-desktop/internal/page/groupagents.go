package page

// The part bulk-manage-group-agents-dialog.tsx has in common for servers and
// skills.

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// GroupAgents sets which agents have each of several resources. A box the user
// left alone, mixed or not, changes nothing.
type GroupAgents struct {
	// Applying is true while it checks or writes.
	Applying *ui.Signal[bool]

	e         *Env
	at        Place
	resources []logic.InstalledSkill
	boxes     map[string]*ui.Signal[ui.CheckState]
	stats     map[string]logic.GroupAgentStat
	removal   *Removal
	done      *ui.Signal[int]
	total     int
}

func NewGroupAgents(e *Env, at Place) *GroupAgents {
	applying := ui.NewSignal(false)
	return &GroupAgents{Applying: applying, e: e, at: at, removal: NewRemoval(e, applying.Set), done: ui.NewSignal(0)}
}

// Start forgets the last choice, for resources as they are now.
func (g *GroupAgents) Start(resources []logic.InstalledSkill) {
	g.resources, g.boxes, g.stats = resources, map[string]*ui.Signal[ui.CheckState]{}, map[string]logic.GroupAgentStat{}
}

var groupStates = map[string]ui.CheckState{"all": ui.CheckOn, "some": ui.CheckMixed, "none": ui.CheckOff}

// Box is an agent's box.
func (g *GroupAgents) Box(id string) *ui.Signal[ui.CheckState] {
	if g.boxes[id] == nil {
		g.stats[id] = logic.ComputeGroupAgentStats(g.resources, []string{id})[0]
		g.boxes[id] = ui.NewSignal(groupStates[g.stats[id].State])
	}
	return g.boxes[id]
}

// Share is how many of the resources an agent has.
func (g *GroupAgents) Share(id string) string {
	g.Box(id)
	return fmt.Sprintf("%d/%d", g.stats[id].Installed, g.stats[id].Total)
}

func (g *GroupAgents) plans(ids []string) []logic.SkillReconcilePlan {
	var changed, desired []string
	for _, id := range ids {
		if now := g.Box(id).Get(); now != groupStates[g.stats[id].State] {
			changed = append(changed, id)
			if now == ui.CheckOn {
				desired = append(desired, id)
			}
		}
	}
	return logic.BuildReconcilePlans(g.resources, changed, desired)
}

// Footer has the dialog's buttons. agents, followed, are those with a box, none
// while they must not be written; written runs off the UI thread after the
// writes, with the queries of the host they went to.
func (g *GroupAgents) Footer(open *ui.Signal[bool], agents func() []api.AgentInfo, written func(*query.Client)) {
	t := g.e.T
	g.removal.View()
	plans := func() []logic.SkillReconcilePlan { return g.plans(AgentIDs(agents())) }
	kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) }).Disabled(g.Applying.Get)
	kit.DynamicOn(func() [2]int {
		if done := g.done.Get(); g.Applying.Get() && g.total > 0 {
			return [2]int{done, g.total}
		}
		return [2]int{}
	}, func(now [2]int) {
		label := t.T("bulkAgentsApply")
		if now[1] > 0 {
			label = t.T("bulkAgentsApplying", "done", now[0], "total", now[1])
		}
		kit.Button(kit.Primary, kit.ButtonMd, "", label, func() { g.press(plans(), open, agents, written) }).
			Disabled(func() bool { return g.Applying.Get() || len(plans()) == 0 })
	})
}

func (g *GroupAgents) press(plans []logic.SkillReconcilePlan, open *ui.Signal[bool], agents func() []api.AgentInfo, written func(*query.Client)) {
	if g.Applying.Peek() || len(plans) == 0 {
		return
	}
	var taken []api.Native
	losers := 0
	var from []string
	for _, p := range plans {
		for _, id := range p.Removed {
			if !slices.Contains(from, id) {
				from = append(from, id)
			}
		}
		taken = append(taken, Taking(p.Name, p.Removed)...)
		if len(p.Removed) > 0 {
			losers++
		}
	}
	body := "bulkAgentsConfirmRemoveBody"
	if g.at.Kind == "mcp" {
		body = "bulkMcpAgentsConfirmRemoveBody"
	}
	t := g.e.T
	g.removal.Ask(g.at, taken, Question{Body: t.T(body, "count", losers, "agents", g.e.Agents().Names(from)), Confirm: t.T("bulkAgentsApply")}, func() { //keys: bulkAgentsConfirmRemoveBody bulkMcpAgentsConfirmRemoveBody
		// They may have become unknown while it asked.
		if len(agents()) > 0 {
			g.write(plans, open, written)
		}
	})
}

func (g *GroupAgents) write(plans []logic.SkillReconcilePlan, open *ui.Signal[bool], written func(*query.Client)) {
	g.total = len(plans)
	g.done.Set(0)
	g.Applying.Set(true)
	// The user may move to another host meanwhile.
	client, queries := g.e.API, g.e.Queries
	go func() {
		failed := 0
		// The first reason is the only part the user can act on.
		var first error
		for i, p := range plans {
			at := g.at
			at.Scope = p.Scope
			res, err := at.Reconcile(context.Background(), client, p.SourceAgent, p.Name, p.Added, p.Removed)
			if err != nil || res.FailedCount > 0 {
				failed++
				first = cmp.Or(first, err, firstFailure(res))
			}
			g.e.Post(func() { g.done.Set(i + 1) })
		}
		written(queries)
		read := queries.ListsRead()
		g.e.Post(func() {
			g.total = 0
			g.Applying.Set(false)
			o := kit.ToastOptions{Status: kit.StatusSuccess}
			done := "bulkAgentsDone"
			if g.at.Kind == "mcp" {
				done = "bulkMcpAgentsDone"
			}
			o.Title = g.e.T.T(done, "count", len(plans)) //keys: bulkAgentsDone bulkMcpAgentsDone
			if failed > 0 {
				o = kit.ToastOptions{Status: kit.StatusDanger, Title: g.e.T.T("bulkAgentsSomeFailed", "success", len(plans)-failed, "failed", failed)}
				if first != nil {
					o.Description = Reason(first)
				}
			}
			open.Set(false)
			go func() {
				<-read
				g.e.Toast(o)
			}()
		})
	}()
}
