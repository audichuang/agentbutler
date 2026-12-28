package page

// Changing which agents hold a resource: what every dialog that does it has to
// know, whatever it draws.

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// Place is where one kind of resource is kept. Kind is "mcp", "skill" or
// "sub-agent"; Scope is "global", or "project" with its Root.
type Place struct{ Kind, Scope, Root string }

// Locator names the copy a reconcile or a transfer starts from.
func (at Place) Locator(agent, name string) api.ResourceLocatorDto {
	l := api.ResourceLocatorDto{Agent: agent, Scope: api.InstallScopeDto(at.Scope), Name: name}
	if at.Root != "" {
		l.ProjectRoot = &at.Root
	}
	return l
}

// Reconcile copies name from the agent source to those of added, and takes it
// from those of removed: Removal asks before.
func (at Place) Reconcile(ctx context.Context, c *api.Client, source, name string, added, removed []string) (api.OperationBatchResponse, error) {
	confirm := true
	req := api.ReconcileRequest{Source: at.Locator(source, name), Confirm: &confirm}
	if len(added) > 0 {
		req.Added = &added
	}
	if len(removed) > 0 {
		req.Removed = &removed
	}
	switch at.Kind {
	case "mcp":
		return c.ReconcileMcp(ctx, req)
	case "sub-agent":
		return c.ReconcileSubAgent(ctx, req)
	}
	return c.ReconcileSkill(ctx, req)
}

// Taking is name taken from each of agents.
func Taking(name string, agents []string) []api.Native {
	out := make([]api.Native, len(agents))
	for i, id := range agents {
		out[i] = api.Native{Agent: id, Name: name}
	}
	return out
}

// Losing are those of taken that no other agent has as they are: a skill folder
// that is no link to the store, a server set up differently, a server or a
// sub-agent with settings no list shows.
//
// It reads the files again: what a list showed may be another program's old
// text, and a copy that has become the agent's own would go unasked.
func Losing(ctx context.Context, c *api.Client, at Place, taken []api.Native) ([]api.Native, error) {
	keep := func(lost func(api.Native) bool) []api.Native {
		return slices.DeleteFunc(slices.Clone(taken), func(x api.Native) bool { return !lost(x) })
	}
	switch at.Kind {
	case "skill":
		list, err := c.ListSkills(ctx, at.Scope, at.Root, false)
		return keep(func(x api.Native) bool {
			return slices.ContainsFunc(list, func(sk api.SkillResponse) bool {
				return sk.Name == x.Name && text(sk.Agent) == x.Agent && text(sk.CanonicalPath) == ""
			})
		}), err
	case "sub-agent":
		native, err := c.NativeSubAgents(ctx, at.Scope, at.Root)
		return keep(func(x api.Native) bool { return slices.Contains(native, x) }), err
	}
	native, err := c.NativeMcps(ctx, at.Scope, at.Root)
	if err != nil {
		return nil, err
	}
	list, err := c.ListMcps(ctx, at.Scope, at.Root)
	if err != nil {
		return nil, err
	}
	// Both leave out a config that cannot be read, and answer all the same.
	unread, err := c.UnreadMcps(ctx, at.Scope, at.Root)
	if err != nil {
		return nil, err
	}
	for _, u := range unread {
		if slices.ContainsFunc(taken, func(x api.Native) bool { return x.Agent == u.Agent }) {
			return nil, errors.New(u.Path + ": " + u.Error)
		}
	}
	return keep(func(x api.Native) bool {
		if slices.Contains(native, x) {
			return true
		}
		i := slices.IndexFunc(list, func(m api.McpResponse) bool { return m.Name == x.Name && text(m.Agent) == x.Agent })
		stays, same := false, false
		for _, m := range list {
			if m.Name == x.Name && !slices.Contains(taken, api.Native{Agent: text(m.Agent), Name: m.Name}) {
				stays = true
				same = same || i >= 0 && reflect.DeepEqual(m.Transport, list[i].Transport)
			}
		}
		return i >= 0 && stays && !same
	}), nil
}

// Question is what a dialog asks before any removal, and the button that says
// yes. The zero one asks only when something is lost.
type Question struct{ Body, Confirm string }

// Removal asks before resources are taken from agents, naming what is lost.
type Removal struct {
	// Failed says why a check could not be made; a toast does when nil.
	Failed func(why string)

	e        *Env
	busy     func(bool)
	open     *ui.Signal[bool]
	asked    kit.AlertOptions
	turn     int // goes up as what asks closes
	checking bool
}

// NewRemoval calls busy around the check, which reads files.
func NewRemoval(e *Env, busy func(bool)) *Removal {
	return &Removal{e: e, busy: busy, open: ui.NewSignal(false)}
}

// Ask runs then once taken may go: at once when nothing is taken or lost, else
// when the user says so. What it could not check stays. With the zero Question,
// taken is of one resource.
func (r *Removal) Ask(at Place, taken []api.Native, always Question, then func()) {
	if len(taken) == 0 {
		then()
		return
	}
	r.check(true)
	mine, client := r.turn, r.e.API
	go func() {
		lost, err := Losing(context.Background(), client, at, taken)
		r.e.Post(func() {
			if mine != r.turn { // the user moved on
				return
			}
			r.check(false)
			switch {
			case err != nil && r.Failed != nil:
				r.Failed(Reason(err))
			case err != nil:
				r.e.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: Reason(err)})
			case len(lost) == 0 && always == Question{}:
				then()
			default:
				r.asked = r.question(lost, always)
				r.asked.OnConfirm = func() { r.open.Set(false); then() }
				r.open.Set(true)
			}
		})
	}()
}

func (r *Removal) check(on bool) {
	r.checking = on
	r.busy(on)
}

func (r *Removal) question(lost []api.Native, always Question) kit.AlertOptions {
	t := r.e.T
	var ids, names []string
	of := map[string][]string{} // what each agent loses
	for _, x := range lost {
		if of[x.Agent] == nil {
			ids, names = append(ids, x.Agent), append(names, r.e.Agents().Name(x.Agent))
		}
		of[x.Agent] = append(of[x.Agent], x.Name)
	}
	o := kit.AlertOptions{Danger: true, Cancel: t.T("cancel"), Close: t.T("menu.close")}
	if always == (Question{}) {
		agents := strings.Join(names, ", ")
		o.Title, o.Confirm = t.T("coverageRemoveOwnTitle", "resource", lost[0].Name, "agent", agents), t.T("remove")
		o.Body = t.T("coverageRemoveOwnBody", "agent", agents)
		return o
	}
	o.Title, o.Body, o.Confirm, o.Width = t.T("bulkAgentsConfirmRemoveTitle"), always.Body, always.Confirm, 420
	for i, id := range ids {
		o.Body += "\n\n" + strings.Join(of[id], ", ") + ": " + t.T("coverageRemoveOwnBody", "agent", names[i])
	}
	return o
}

// View draws the question. It goes once inside what asks, as in the dialog's
// footer: a check still running as that closes is forgotten.
func (r *Removal) View() {
	ui.OnCleanup(func() {
		r.turn++
		r.open.Set(false)
		if r.checking {
			r.check(false)
		}
	})
	kit.DynamicOn(r.open.Get, func(on bool) {
		if on {
			kit.AlertDialog(r.open, r.asked)
		}
	})
}

// AgentChoice is the agents' boxes of one resource. Only a box that differs from
// what is installed is remembered: the others follow what other programs do, so
// that none of it is undone.
type AgentChoice struct {
	agents    func() []api.AgentInfo
	installed func() []string
	changed   *ui.Signal[map[string]bool]
}

// NewAgentChoice has a box for each of agents; both functions are followed.
func NewAgentChoice(agents func() []api.AgentInfo, installed func() []string) *AgentChoice {
	return &AgentChoice{agents, installed, ui.NewSignalFunc(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool])}
}

// Diff is what is checked and what applying it would do.
func (c *AgentChoice) Diff() logic.SkillAgentDiff {
	return logic.ComputeSkillAgentDiff(AgentIDs(c.agents()), c.installed(), c.changed.Get())
}

// Check leaves exactly ids checked.
func (c *AgentChoice) Check(ids []string) {
	changed, has := map[string]bool{}, c.installed()
	for _, id := range AgentIDs(c.agents()) {
		if on := slices.Contains(ids, id); on != slices.Contains(has, id) {
			changed[id] = on
		}
	}
	c.changed.Set(changed)
}

// Toggle checks or unchecks one box.
func (c *AgentChoice) Toggle(id string, on bool) {
	ids := slices.DeleteFunc(slices.Clone(c.Diff().Selected), func(x string) bool { return x == id })
	if on {
		ids = append(ids, id)
	}
	c.Check(ids)
}

// AgentIDs are the ids of agents, in their order.
func AgentIDs(agents []api.AgentInfo) []string {
	out := make([]string, len(agents))
	for i, a := range agents {
		out[i] = a.ID
	}
	return out
}

// firstFailure is why the first of a batch's agents was refused.
func firstFailure(res api.OperationBatchResponse) error {
	for _, x := range res.Results {
		if !x.Success && x.Error != nil {
			return errors.New(x.Agent + ": " + *x.Error)
		}
	}
	return nil
}
