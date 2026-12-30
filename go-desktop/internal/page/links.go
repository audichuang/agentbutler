package page

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
)

// KnownAgents stand for all agents where nothing is known of the user's.
var KnownAgents = []string{"claude", "codex", "gemini", "cursor", "opencode", "copilot"}

// Links is kit.Links to the agents of ids that have a mark, and the plain tile
// of m when none has.
func Links(m Mark, ids []string, began *time.Time) ui.Element {
	var marks []*ui.SVG
	for _, id := range ids {
		if svg := agentSVG(id); svg != nil {
			marks = append(marks, svg)
		}
	}
	if len(marks) == 0 {
		return kit.HueTile(m.Hue, m.Icon, 48)
	}
	return kit.Links(m.Hue, m.Icon, marks, began)
}

// EmptyLinks is Links on the empty page of the sidebar's entry id, to the usable
// agents that take what it holds. Its lines are drawn on the first visit only.
func (e *Env) EmptyLinks(id string, takes func(api.AgentInfo) bool) {
	if e.linked == nil {
		e.linked = map[string]*time.Time{}
	}
	if e.linked[id] == nil {
		e.linked[id] = new(time.Time)
	}
	began := e.linked[id]
	kit.DynamicOn(func() string {
		var ids []string
		for _, a := range e.Agents().UsableInfo() {
			if takes(a) {
				ids = append(ids, a.ID)
			}
		}
		return strings.Join(ids, " ")
	}, func(ids string) { Links(Marks[id], strings.Fields(ids), began) })
}
