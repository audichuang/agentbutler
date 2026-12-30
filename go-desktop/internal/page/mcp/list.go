package mcp

// components/mcp-list.tsx.

import (
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// list is page.McpList with this page's server on show and its checks.
func (v *view) list() {
	c := ui.Current()
	page.McpList(v.e.T, v.e.Agents(), v.shown(), v.stars.State().Data,
		func(key string) bool { return v.active() == key }, v.sel,
		func(key string, ordered []string) { v.click(key, ordered, c.Modifiers()) })
}
