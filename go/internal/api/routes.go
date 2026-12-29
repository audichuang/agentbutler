package api

import (
	"slices"
	"strings"
)

// route is one entry of the HTTP surface, under /api/v1.
type route struct {
	method, pattern string
	// json routes answer 404 to any other Content-Type, as Rocket's
	// `format = "json"` does.
	json bool
	// stream routes read the body themselves, under their own bound.
	stream bool
}

// table is every route the Rust server mounts. A route without a handler
// answers 501, and every route sits behind the trusted-origin guard (see
// serve), so a surface only has to call handle.
var table = []route{
	// Go only, see archive.go.
	{method: "POST", pattern: "/archives", stream: true},
	{method: "DELETE", pattern: "/archives/{id}"},
	{method: "POST", pattern: "/doctor/network"},
	{method: "GET", pattern: "/mcps/unread"},
	{method: "GET", pattern: "/mcps/native"},
	{method: "GET", pattern: "/sub-agents/native"},
	{method: "GET", pattern: "/skills/unread"},

	{method: "GET", pattern: "/agents"},
	{method: "GET", pattern: "/agents/availability"},
	{method: "GET", pattern: "/agents/disabled"},
	{method: "PUT", pattern: "/agents/disabled", json: true},

	{method: "GET", pattern: "/skills/coverage"},

	{method: "GET", pattern: "/credentials"},
	{method: "GET", pattern: "/credentials/source-bindings"},
	{method: "PUT", pattern: "/credentials/source-bindings"},
	{method: "POST", pattern: "/credentials"},
	{method: "DELETE", pattern: "/credentials/{id}"},

	{method: "GET", pattern: "/integrations/code-editors"},
	{method: "POST", pattern: "/integrations/open-with-editor", json: true},
	{method: "GET", pattern: "/integrations/preferences"},

	{method: "GET", pattern: "/skills-market/search"},

	{method: "GET", pattern: "/agents/all/mcps"},
	{method: "GET", pattern: "/agents/{agent}/mcps"},
	{method: "POST", pattern: "/agents/{agent}/mcps"},
	{method: "GET", pattern: "/agents/{agent}/mcps/{name}"},
	{method: "PUT", pattern: "/agents/{agent}/mcps/{name}"},
	{method: "DELETE", pattern: "/agents/{agent}/mcps/{name}"},
	{method: "POST", pattern: "/agents/{agent}/mcps/{name}/enable"},
	{method: "POST", pattern: "/agents/{agent}/mcps/{name}/disable"},
	{method: "POST", pattern: "/mcps/batch"},
	{method: "POST", pattern: "/mcps/transfer"},
	{method: "POST", pattern: "/mcps/reconcile"},

	{method: "GET", pattern: "/agents/all/sub-agents"},
	{method: "GET", pattern: "/agents/{agent}/sub-agents"},
	{method: "POST", pattern: "/agents/{agent}/sub-agents"},
	{method: "GET", pattern: "/agents/{agent}/sub-agents/{name}"},
	{method: "PUT", pattern: "/agents/{agent}/sub-agents/{name}"},
	{method: "DELETE", pattern: "/agents/{agent}/sub-agents/{name}"},
	{method: "POST", pattern: "/sub-agents/transfer"},
	{method: "POST", pattern: "/sub-agents/reconcile"},

	{method: "GET", pattern: "/agents/all/skills"},
	{method: "GET", pattern: "/agents/{agent}/skills"},
	{method: "POST", pattern: "/agents/{agent}/skills"},
	{method: "POST", pattern: "/agents/{agent}/skills/import"},
	{method: "GET", pattern: "/agents/{agent}/skills/{name}"},
	{method: "PUT", pattern: "/agents/{agent}/skills/{name}"},
	{method: "DELETE", pattern: "/agents/{agent}/skills/{name}"},
	{method: "POST", pattern: "/agents/{agent}/skills/{name}/enable"},
	{method: "POST", pattern: "/agents/{agent}/skills/{name}/disable"},
	{method: "GET", pattern: "/skills/usage"},
	{method: "GET", pattern: "/skills/withheld"},
	{method: "GET", pattern: "/skills/health"},
	{method: "GET", pattern: "/skills/{name}/holders"},
	{method: "GET", pattern: "/skills/content"},
	{method: "GET", pattern: "/skills/tree"},
	{method: "GET", pattern: "/skills/lock/global"},
	{method: "GET", pattern: "/skills/lock/project"},
	{method: "POST", pattern: "/skills/transfer"},
	{method: "POST", pattern: "/skills/reconcile"},
	{method: "DELETE", pattern: "/skills/by-path"},
	{method: "DELETE", pattern: "/skills/by-name"},
	{method: "POST", pattern: "/skills/prune-lock"},
	{method: "POST", pattern: "/skills/repair", json: true},
	{method: "POST", pattern: "/skills/open", json: true},
	{method: "POST", pattern: "/skills/edit", json: true},

	{method: "POST", pattern: "/skills/install"},
	{method: "GET", pattern: "/skills/git/credential-status"},
	{method: "POST", pattern: "/skills/git/scan"},
	{method: "POST", pattern: "/skills/git/install"},
	{method: "POST", pattern: "/skills/git/sync"},
	{method: "GET", pattern: "/skills/check-updates"},
	{method: "POST", pattern: "/skills/apply-update"},
	{method: "POST", pattern: "/skills/apply-updates"},
	{method: "POST", pattern: "/skills/accept-rename"},
	{method: "GET", pattern: "/skills/sources"},
	{method: "GET", pattern: "/skills/sources/diff"},

	// Go only, see codexplugins.go. Paths of their own: a server without them
	// answers 404, where one ignoring a parameter would change claude's plugins.
	{method: "GET", pattern: "/codex-plugins"},
	{method: "GET", pattern: "/codex-plugins/detail"},
	{method: "POST", pattern: "/codex-plugins/enable"},
	{method: "POST", pattern: "/codex-plugins/disable"},
	{method: "POST", pattern: "/codex-plugins/install"},
	{method: "POST", pattern: "/codex-plugins/uninstall"},
	{method: "POST", pattern: "/codex-plugins/update"},
	{method: "POST", pattern: "/codex-plugins/open-folder"},
	{method: "POST", pattern: "/codex-plugins/open-skill-in-editor"},
	{method: "GET", pattern: "/codex-plugins/cli/status"},
	{method: "GET", pattern: "/codex-plugins/marketplaces"},
	{method: "POST", pattern: "/codex-plugins/marketplaces"},
	{method: "DELETE", pattern: "/codex-plugins/marketplaces/{name}"},
	{method: "POST", pattern: "/codex-plugins/marketplaces/{name}/update"},
	{method: "GET", pattern: "/codex-plugins-market"},

	{method: "GET", pattern: "/plugins"},
	{method: "GET", pattern: "/plugins/detail"},
	{method: "POST", pattern: "/plugins/enable"},
	{method: "POST", pattern: "/plugins/disable"},
	{method: "POST", pattern: "/plugins/install"},
	{method: "POST", pattern: "/plugins/uninstall"},
	{method: "POST", pattern: "/plugins/update"},
	{method: "GET", pattern: "/plugins/config"},
	{method: "POST", pattern: "/plugins/config"},
	{method: "DELETE", pattern: "/plugins/config"},
	{method: "POST", pattern: "/plugins/open-folder"},
	{method: "POST", pattern: "/plugins/open-skill-in-editor"},
	{method: "POST", pattern: "/plugins/prune"},
	{method: "POST", pattern: "/plugins/validate"},
	{method: "GET", pattern: "/plugins/cli/status"},
	{method: "GET", pattern: "/plugins/marketplaces"},
	{method: "POST", pattern: "/plugins/marketplaces"},
	{method: "DELETE", pattern: "/plugins/marketplaces/{name}"},
	{method: "POST", pattern: "/plugins/marketplaces/{name}/update"},
	{method: "GET", pattern: "/plugins-market"},
	{method: "POST", pattern: "/plugins-market/update"},
}

var handlers = map[route]handler{}

// handle gives the table's route "METHOD /pattern" its handler. Requests run
// concurrently: a flow that writes agent config or skills takes the mutation
// lock (internal/skill/lock), which also keeps two requests apart.
func handle(key string, h handler) {
	method, pattern, _ := strings.Cut(key, " ")
	i := slices.IndexFunc(table, func(r route) bool { return r.method == method && r.pattern == pattern })
	if i < 0 {
		panic("api: no route " + key)
	}
	if _, dup := handlers[table[i]]; dup {
		panic("api: two handlers for " + key)
	}
	handlers[table[i]] = h
}

// match finds the route of a request path, already split and decoded. A static
// segment beats a parameter, as in Rocket.
func match(method string, segments []string) (route, map[string]string, bool) {
	var best route
	var params map[string]string
	bestRank := ""
	for _, r := range table {
		if r.method != method {
			continue
		}
		pattern := strings.Split(r.pattern[1:], "/")
		if len(pattern) != len(segments) {
			continue
		}
		found, rank, ok := map[string]string{}, "", true
		for i, part := range pattern {
			switch {
			case strings.HasPrefix(part, "{"):
				found[part[1:len(part)-1]] = segments[i]
				rank += "0"
			case part == segments[i]:
				rank += "1"
			default:
				ok = false
			}
		}
		if ok && rank > bestRank {
			best, params, bestRank = r, found, rank
		}
	}
	return best, params, bestRank != ""
}
