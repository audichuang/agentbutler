package mcp

// components/mcp-list.tsx.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// list is page.McpList with this page's server on show and its checks.
func (v *view) list() {
	c := ui.Current()
	listed := v.listed()
	shown := page.ShownMcps(listed, v.search.Get(), v.stars.State().Data)
	empty := ""
	if len(listed) == 0 && strings.TrimSpace(v.search.Get()) == "" {
		empty = v.e.T.T("noServersInstalled")
	}
	page.McpList(v.e.T, v.e.Agents(), shown, v.stars.State().Data, empty,
		func(key string) bool { return v.active() == key }, v.sel,
		func(key string, ordered []string) { v.click(key, ordered, c.Modifiers()) })
}
