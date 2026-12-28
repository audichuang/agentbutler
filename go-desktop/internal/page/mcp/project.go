package mcp

// The server panels of a project's page (pages/project/detail.tsx).

import (
	"context"
	"net/url"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// Project shows the servers of one project.
type Project struct {
	e     *page.Env
	root  string
	list  *page.Query[[]api.McpResponse]
	stars *page.Query[[]string]
	empty func()

	unread *page.Query[[]api.UnreadConfig]
}

// NewProject is called in the body of the page. empty is drawn where the
// chosen server has gone.
func NewProject(e *page.Env, root string, empty func()) *Project {
	o := query.McpList(e.API, "all", root)
	// As React, of every scope the answer holds only the project's are kept.
	o.Key = append(o.Key, "project")
	fetch := o.Fetch
	o.Fetch = func(ctx context.Context) ([]api.McpResponse, error) {
		all, err := fetch(ctx)
		return slices.DeleteFunc(all, func(m api.McpResponse) bool { return m.Source == nil || *m.Source != api.ConfigSourceProject }), err
	}
	return &Project{e: e, root: root, list: page.Use(e, o), unread: page.Use(e, query.UnreadMcps(e.API, "project", root)), stars: page.Use(e, query.StarredMCPs(e.Store)), empty: empty}
}

// Query is the page's read of the servers.
func (p *Project) Query() *page.Query[[]api.McpResponse] { return p.list }

// Refresh reads the servers again, and what is missing from them.
func (p *Project) Refresh() {
	p.list.Refetch()
	p.unread.Refetch()
}

// Unread says which configs of the project could not be read, one a line.
func (p *Project) Unread() []string {
	a := p.e.Agents()
	var out []string
	for _, u := range p.unread.State().Data {
		if a.Usable(u.Agent) {
			out = append(out, a.Name(u.Agent)+": "+u.Path+": "+u.Error)
		}
	}
	return out
}

func (p *Project) view() *view {
	return &view{
		e: p.e.Scoped(), scope: "project", root: p.root, mcps: p.list, stars: p.stars, search: ui.NewSignal(""), sel: page.NewSelection(),
		multi: ui.NewSignal(false), panel: ui.NewSignal(panel{}),
	}
}

// Show draws the server of key, and its edit form. moved gets the new key when
// an edit changes what the server runs.
func (p *Project) Show(key string, moved func(key string)) {
	v := p.view()
	ui.Watch(v.panel.Get, func(now, before panel) {
		// Leaving the edit form, the page asks for the server it saved.
		if before.kind != "edit" || now.kind != "" {
			return
		}
		at, err := url.Parse(v.e.Router.Location())
		if err == nil && at.Query().Get("server") != key {
			moved(at.Query().Get("server"))
		}
	})
	kit.DynamicOn(v.panel.Get, func(now panel) {
		if now.kind == "edit" {
			v.editPanel(now.key)
			return
		}
		kit.DynamicOn(func() bool { _, ok := v.group(key); return ok }, func(there bool) {
			if !there {
				p.empty()
				return
			}
			v.detail(key)
		})
	})
}

// Create draws the create form, or with imports the JSON import, and calls done
// when it is left.
func (p *Project) Create(imports bool, done func()) {
	v := p.view()
	kind := "create"
	if imports {
		kind = "import"
	}
	v.panel.Set(panel{kind: kind})
	ui.Watch(v.panel.Get, func(now, _ panel) {
		if now.kind != kind {
			done()
		}
	})
	if imports {
		v.importPanel()
		return
	}
	v.createPanel()
}
