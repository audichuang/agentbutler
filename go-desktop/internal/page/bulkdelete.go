package page

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// BulkDelete deletes the servers and skills checked in a list, for the page's
// dialog. What goes is fixed as the dialog opens: what is gone from the list
// since drops out, and nothing is added.
type BulkDelete struct {
	e       *Env
	root    string
	checked func() []logic.DeleteGroup
	listed  func() []logic.DeleteGroup
	fixed   *ui.Signal[[]logic.DeleteGroup]
	holders *ui.Signal[BulkHolders]
	asked   int
	// first is the first answer since the dialog opened, by group: who got a
	// skill later was not in what the user confirmed.
	first map[string]*logic.Holders
	// The host the dialog opened on; the user may move to another meanwhile.
	client  *api.Client
	queries *query.Client
	// Include also deletes for the agents that are not managed here.
	Include, Pending *ui.Signal[bool]
}

// BulkHolders is the read of who has the skills. Nothing is deleted without it.
type BulkHolders struct {
	Reading bool
	Err     error
	held    logic.Holders
}

// NewBulkDelete deletes in the global scope and, when root is not empty, in its
// project. checked are the page's checked groups as they are now, each with its
// ResourceType, and listed all of the page's, followed: once some went, what is
// left may no longer be checked, as a server's key can pass to another name.
func NewBulkDelete(e *Env, root string, checked, listed func() []logic.DeleteGroup) *BulkDelete {
	return &BulkDelete{
		e: e, root: root, checked: checked, listed: listed,
		fixed:   ui.NewSignalFunc[[]logic.DeleteGroup](nil, func(a, b []logic.DeleteGroup) bool { return false }),
		holders: ui.NewSignalFunc(BulkHolders{}, func(a, b BulkHolders) bool { return false }),
		Include: ui.NewSignal(false), Pending: ui.NewSignal(false),
	}
}

// Start fixes what is deleted, as the dialog opens.
func (b *BulkDelete) Start() {
	b.fixed.Set(ui.Untrack(b.checked))
	b.Include.Set(false)
	b.first, b.client, b.queries = nil, b.e.API, b.e.Queries
	b.Read()
}

// Read asks again who has the skills.
func (b *BulkDelete) Read() {
	b.asked++
	mine, groups, client := b.asked, b.fixed.Peek(), b.client
	b.holders.Set(BulkHolders{Reading: true})
	go func() {
		held, err := logic.FetchBulkHolders(context.Background(), client.SkillHolders, groups, "mixed", b.root)
		b.e.Post(func() {
			if mine != b.asked {
				return
			}
			if err == nil && b.first == nil {
				b.first = held.ByGroup
			}
			for key, h := range held.ByGroup {
				was := b.first[key]
				h.Managed = slices.DeleteFunc(slices.Clone(h.Managed), func(id string) bool { return !slices.Contains(was.Managed, id) })
				h.Unlisted = slices.DeleteFunc(slices.Clone(h.Unlisted), func(x logic.DeleteItem) bool { return !slices.Contains(was.Unlisted, x) })
				h.Absent = slices.DeleteFunc(slices.Clone(h.Absent), func(x logic.DeleteItem) bool { return !slices.Contains(was.Absent, x) })
			}
			b.holders.Set(BulkHolders{Err: err, held: held})
		})
	}()
}

// Holders is the state of that read, followed.
func (b *BulkDelete) Holders() BulkHolders { return b.holders.Get() }

// groups are what is left of the fixed ones, followed.
func (b *BulkDelete) groups() []logic.DeleteGroup {
	b.e.Version()
	now := b.listed()
	var out []logic.DeleteGroup
	for _, g := range b.fixed.Get() {
		i := slices.IndexFunc(now, func(x logic.DeleteGroup) bool { return x.Key == g.Key && x.ResourceType == g.ResourceType })
		if i < 0 {
			continue
		}
		g.Items = slices.DeleteFunc(slices.Clone(g.Items), func(item logic.DeleteItem) bool { return !slices.Contains(now[i].Items, item) })
		if len(g.Items) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// Names are what the dialog has to name, followed.
func (b *BulkDelete) Names() []string {
	var out []string
	for _, g := range b.groups() {
		out = append(out, g.Items[0].Name)
	}
	return out
}

// Unmanaged are the names of the agents only Include deletes for, followed.
func (b *BulkDelete) Unmanaged() []string {
	var ids, out []string
	for _, item := range logic.CollectUnmanagedDeleteTargets(b.groups(), b.holders.Get().held, "mixed") {
		if item.Agent != "" && !slices.Contains(ids, item.Agent) {
			ids = append(ids, item.Agent)
			out = append(out, b.e.Agents().Name(item.Agent))
		}
	}
	return out
}

// SharedToo reports that skills also go from the shared folder, where no agent on
// this machine reads them, followed.
func (b *BulkDelete) SharedToo() bool {
	held := b.holders.Get().held
	return slices.ContainsFunc(b.groups(), func(g logic.DeleteGroup) bool {
		h := held.ByGroup[g.Key]
		return g.ResourceType == "skill" && h != nil && len(logic.SplitDeleteTargets(g.Items, *h, b.Include.Get()).Absent) > 0
	})
}

// plan is empty until the server said who manages what.
func (b *BulkDelete) plan() logic.BulkDeletePlan {
	h := b.holders.Get()
	if h.Reading || h.Err != nil {
		return logic.BulkDeletePlan{}
	}
	return logic.BuildBulkDeleteRequests(b.groups(), "mixed", h.held, b.Include.Get(), b.root)
}

// Blocked is that there is nothing to delete, or no knowing what, followed.
func (b *BulkDelete) Blocked() bool {
	p := b.plan()
	return len(p.Requests)+len(p.SkillDeletes) == 0
}

// Run deletes, and calls done once all went. Else it says what stayed and why,
// and what is left can be tried again.
func (b *BulkDelete) Run(done func()) {
	if b.Pending.Peek() || b.Blocked() {
		return
	}
	e, t := b.e, b.e.T
	groups, p, unmanaged := b.groups(), b.plan(), b.Include.Peek()
	b.Pending.Set(true)
	client, queries := b.client, b.queries
	go func() {
		ctx := context.Background()
		var failures []logic.BulkFailedItem
		var deleted []string
		// One at a time: every delete takes the server's mutation lock.
		for _, r := range p.Requests {
			if err := client.DeleteMcp(ctx, r.Name, r.Agent, r.Scope, r.ProjectRoot, r.Agents); err != nil {
				failures = append(failures, logic.BulkFailedItem{Name: r.Name, Agent: r.Agent, Error: e.Why(api.ErrorCode(err), Reason(err))})
			}
		}
		for _, del := range p.SkillDeletes {
			res, err := logic.DeleteSkill(ctx, client, logic.DeleteSkillOptions{
				Name: del.Name, Scopes: del.Scopes, Context: "bulk", Text: e.DeleteText, Invalidate: queries.SkillsWritten,
				Intent: logic.DeleteIntent{Kind: "from-agents", Agents: del.Agents, IncludeUnmanaged: unmanaged},
			})
			if err == nil && !res.Success {
				err = errors.New(cmp.Or(res.Message, t.T("failedToDeleteSkill")))
			}
			if err != nil {
				failures = append(failures, logic.BulkFailedItem{Name: del.Name, Error: err.Error()})
				continue
			}
			deleted = append(deleted, del.Name)
		}
		for _, key := range p.SkippedGroupKeys {
			i := slices.IndexFunc(groups, func(g logic.DeleteGroup) bool { return g.Key == key })
			failures = append(failures, logic.BulkFailedItem{Name: groups[i].Items[0].Name, Error: t.T("bulkDeleteKept")})
		}
		if len(p.Requests) > 0 {
			queries.McpsReread()
		}
		e.Post(func() {
			b.Pending.Set(false)
			if len(failures) == 0 {
				done()
				return
			}
			count, items := logic.BulkFailureItemsLabel(failures)
			e.Toast(kit.ToastOptions{Status: kit.StatusDanger, Title: t.T("bulkDeleteFailedItems", "count", count, "items", items)})
			b.fixed.Set(slices.DeleteFunc(slices.Clone(b.fixed.Peek()), func(g logic.DeleteGroup) bool {
				return g.ResourceType == "skill" && slices.Contains(deleted, g.Key)
			}))
			// Part of it may have gone, so who has the rest is no longer known.
			b.Read()
		})
	}()
}

// DeleteText is logic.Text over the locale files.
func (e *Env) DeleteText(key string, values map[string]string) string {
	return e.T.T(key, "name", values["name"], "path", values["path"], "reason", values["reason"], "writtenScope", values["writtenScope"], "failedScope", values["failedScope"]) //keys: deleteSkillKeptGit deleteSkillRetryWithUnmanaged bulkDeleteKept bulkDeletePartial deleteSkillKeptSharedMaster deleteSkillPartial sourceRemovedCleanLockOnly failedToDeleteSkill deleteSkillCrossScopePartial scopeProject scopeGlobal
}

// SkillsToDelete are the groups of a list's skills.
func SkillsToDelete(groups []SkillGroup) []logic.DeleteGroup {
	out := make([]logic.DeleteGroup, len(groups))
	for i, g := range groups {
		out[i] = logic.DeleteGroup{Key: g.Name, ResourceType: "skill"}
		for _, x := range g.Items {
			out[i].Items = append(out[i].Items, logic.DeleteItem{Name: x.Name, Agent: text(x.Agent), Source: source(x.Source), SourcePath: text(x.SourcePath)})
		}
	}
	return out
}

// McpsToDelete are the groups of a list's servers. The list's own key of one
// changes as another that runs the same goes.
func McpsToDelete(groups []McpGroup) []logic.DeleteGroup {
	out := make([]logic.DeleteGroup, len(groups))
	for i, g := range groups {
		out[i] = logic.DeleteGroup{Key: McpKey(g.Items[0].Name, g.Items[0].Transport), ResourceType: "mcp"}
		for _, x := range g.Items {
			out[i].Items = append(out[i].Items, logic.DeleteItem{Name: x.Name, Agent: text(x.Agent), Source: source(x.Source)})
		}
	}
	return out
}

func source(from *api.ConfigSource) string {
	if from == nil {
		return ""
	}
	return string(*from)
}
