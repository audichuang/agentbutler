package page_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

// What a removal loses, of every kind of resource, without a screen.
func TestLosing(t *testing.T) {
	const (
		db     = `{"name":"db","enabled":true,"transport":{"type":"stdio","command":"`
		skill  = `{"name":"twin","enabled":true,"tools":[],"agent":"`
		native = `[{"agent":"claude","name":"db"},{"agent":"claude","name":"other"}]`
	)
	server := func(agent, command string) string { return db + command + `"},"agent":"` + agent + `"}` }
	at := func(kind string) page.Place { return page.Place{Kind: kind, Scope: "project", Root: "/p"} }
	for name, c := range map[string]struct {
		at      page.Place
		answers map[string]string // by the end of the path; a missing one is refused
		taken   []string
		lost    []string
		fails   bool
	}{
		"a link to the store": {at("skill"), map[string]string{"all/skills": "[" + skill + `claude","canonical_path":"/store/SKILL.md"}]`}, []string{"claude"}, nil, false},
		"a skill of its own":  {at("skill"), map[string]string{"all/skills": "[" + skill + `claude"},` + skill + `codex","canonical_path":"/store/SKILL.md"}]`}, []string{"claude", "codex"}, []string{"claude"}, false},
		"skills unread":       {at("skill"), nil, []string{"claude"}, nil, true},
		"a shared server":     {at("mcp"), map[string]string{"mcps/native": "[]", "all/mcps": "[" + server("claude", "a") + "," + server("codex", "a") + "]"}, []string{"claude"}, nil, false},
		"set up differently":  {at("mcp"), map[string]string{"mcps/native": "[]", "all/mcps": "[" + server("claude", "mine") + "," + server("codex", "a") + "]"}, []string{"claude"}, []string{"claude"}, false},
		// The other one that has it goes too.
		"both of two alike":       {at("mcp"), map[string]string{"mcps/native": "[]", "all/mcps": "[" + server("claude", "a") + "," + server("codex", "a") + "," + server("gemini", "b") + "]"}, []string{"claude", "codex"}, []string{"claude", "codex"}, false},
		"from everyone":           {at("mcp"), map[string]string{"mcps/native": "[]", "all/mcps": "[" + server("claude", "a") + "," + server("codex", "a") + "]"}, []string{"claude", "codex"}, nil, false},
		"settings not shown":      {at("mcp"), map[string]string{"mcps/native": native, "all/mcps": "[" + server("claude", "a") + "," + server("codex", "a") + "]"}, []string{"claude", "codex"}, []string{"claude"}, false},
		"native unread":           {at("mcp"), map[string]string{"all/mcps": "[]"}, []string{"claude"}, nil, true},
		"servers unread":          {at("mcp"), map[string]string{"mcps/native": "[]"}, []string{"claude"}, nil, true},
		"its config unread":       {at("mcp"), map[string]string{"mcps/native": "[]", "all/mcps": "[]", "mcps/unread": `[{"agent":"claude","path":"/p/.mcp.json","error":"line 2"}]`}, []string{"claude"}, nil, true},
		"another's config unread": {at("mcp"), map[string]string{"mcps/native": "[]", "all/mcps": "[]", "mcps/unread": `[{"agent":"codex","path":"/p/.mcp.json","error":"line 2"}]`}, []string{"claude"}, nil, false},
		"a sub-agent's own":       {at("sub-agent"), map[string]string{"sub-agents/native": native}, []string{"claude", "codex"}, []string{"claude"}, false},
		"sub-agents not read":     {at("sub-agent"), nil, []string{"claude"}, nil, true},
		"nothing of this place":   {at("sub-agent"), map[string]string{"sub-agents/native": "[]"}, []string{"claude"}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if q := r.URL.Query(); q.Get("scope") != "project" || q.Get("project_root") != "/p" {
					t.Errorf("asked of another place: %s", r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				if _, told := c.answers["mcps/unread"]; !told && strings.HasSuffix(r.URL.Path, "/mcps/unread") {
					io.WriteString(w, "[]")
					return
				}
				for path, body := range c.answers {
					if strings.HasSuffix(r.URL.Path, path) {
						io.WriteString(w, body)
						return
					}
				}
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, `{"error":"disk on fire"}`)
			}))
			defer s.Close()
			resource := "db"
			if c.at.Kind == "skill" {
				resource = "twin"
			}
			lost, err := page.Losing(t.Context(), api.New(s.URL+"/api/v1"), c.at, page.Taking(resource, c.taken))
			if c.fails {
				if err == nil {
					t.Fatal("what could not be read passes for nothing lost")
				}
				return
			}
			if err != nil || !slices.Equal(lost, page.Taking(resource, c.lost)) {
				t.Errorf("lost %v, %v; want %v", lost, err, c.lost)
			}
		})
	}
}

// Other programs add and remove while a dialog shows: a box the user left as it
// was, or put back, follows them.
func TestAgentChoiceFollowsWhatWasLeftAlone(t *testing.T) {
	agents := []api.AgentInfo{{ID: "claude"}, {ID: "codex"}, {ID: "gemini"}}
	installed := ui.NewSignalFunc([]string{"claude", "hidden"}, slices.Equal[[]string])
	c := page.NewAgentChoice(func() []api.AgentInfo { return agents }, installed.Get)
	expect := func(when string, added, removed []string) {
		t.Helper()
		if d := c.Diff(); !slices.Equal(d.Added, added) || !slices.Equal(d.Removed, removed) {
			t.Errorf("%s: adds %v, removes %v; want %v, %v", when, d.Added, d.Removed, added, removed)
		}
	}
	expect("untouched", nil, nil)
	c.Toggle("gemini", true)
	c.Toggle("codex", true)
	c.Toggle("codex", false)
	expect("one checked", []string{"gemini"}, nil)
	installed.Set([]string{"claude", "codex", "hidden"})
	expect("codex added elsewhere", []string{"gemini"}, nil)
	installed.Set([]string{"codex", "hidden"})
	expect("claude removed elsewhere", []string{"gemini"}, nil)
	c.Toggle("codex", false)
	installed.Set([]string{"codex", "gemini", "hidden"})
	expect("codex unchecked", nil, []string{"codex"})
}

// A write that timed out may have worked, which net/http's own words leave out.
func TestReasonOfATimeout(t *testing.T) {
	const at = "http://x/skills?token=secret"
	late := &api.TimeoutError{Method: "POST", URL: at, Err: &url.Error{Op: "Post", URL: at, Err: context.DeadlineExceeded}}
	if got := page.Reason(late); got != "Request timed out" {
		t.Errorf("says %q", got)
	}
}
