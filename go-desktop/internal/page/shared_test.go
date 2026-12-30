package page_test

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
	"github.com/audichuang/agentbutler/go-desktop/internal/page/pagetest"
	"github.com/audichuang/agentbutler/go-desktop/internal/stub"
)

func ptr[T any](v T) *T { return &v }

func TestResources(t *testing.T) {
	mcps, query := page.NewSelection(), ui.NewSignal("")
	skills := mcps.Beside()
	server := api.TransportDto{Type: "stdio", Command: "npx"}
	data := page.ResourceData{
		Mcps: []api.McpResponse{
			{Name: "github", Transport: server, Agent: ptr("claude")},
			{Name: "github", Transport: server, Agent: ptr("codex")},
			{Name: "nobody", Transport: api.TransportDto{Type: "sse", URL: "http://x"}, Agent: ptr("no-such-agent")},
		},
		Skills:    []api.SkillResponse{{Name: "pdf", Agent: ptr("claude")}, {Name: "docx", Agent: ptr("claude")}},
		SubAgents: []api.SubAgentResponse{{Name: "reviewer", Agent: ptr("claude")}},
	}
	var deleted bool
	var shown [2]string
	p := pagetest.Open(t, "/", func(e *page.Env, _ *ui.Route) {
		r := &page.Resources{
			Env: e, Query: query, Data: func() page.ResourceData { return data },
			Mcps: mcps, Skills: skills,
			Shown: func() (kind, key string) { return shown[0], shown[1] }, OnShow: func(kind, key string) { shown = [2]string{kind, key} },
			OnDelete: func() { deleted = true },
		}
		// As a page lays it out: the list stretches to its row's height.
		ui.Row().Style(s.Grow(1), s.Align(s.Stretch)).Children(r.Show)
	}, stub.Options{}, nil)
	click := func(label string) {
		t.Helper()
		if err := p.Click(label); err != nil {
			t.Fatal(err)
		}
		p.Advance(time.Second)
	}
	for _, want := range []string{"github", "pdf", "docx", "reviewer"} {
		if !p.HasText(want) {
			t.Errorf("missing %q: %q", want, p.Texts())
		}
	}
	if p.HasText("nobody") {
		t.Error("a server of an agent that is not usable shows")
	}
	click("pdf")
	if shown != [2]string{"skill", "pdf"} {
		t.Errorf("chosen %q", shown)
	}
	click(p.Env.T.T("multiSelect"))
	if len(skills.Keys()) != 0 {
		t.Errorf("the one on show was checked: %q", skills.Keys())
	}
	click("pdf")
	click("docx")
	click("github")
	if len(skills.Keys()) != 2 || len(mcps.Keys()) != 1 {
		t.Errorf("checked %q %q", skills.Keys(), mcps.Keys())
	}
	if !p.HasText("已選 3") {
		t.Errorf("no floating bar: %q", p.Texts())
	}
	click(p.Env.T.T("deleteSelected"))
	if !deleted {
		t.Error("delete was not asked for")
	}
	click(p.Env.T.T("doneSelecting"))
	if len(skills.Keys())+len(mcps.Keys()) != 0 || p.HasText("已選 3") {
		t.Errorf("leaving multi-select keeps %q %q", skills.Keys(), mcps.Keys())
	}
	click("reviewer")
	if shown[0] != "sub-agent" || shown[1] == "" {
		t.Error("the sub-agent was not chosen")
	}
	query.Set("pdf")
	p.Advance(time.Second)
	if p.HasText("docx") || p.HasText("reviewer") {
		t.Errorf("the search keeps %q", p.Texts())
	}
}

func TestAgentSelectorAndResultStatus(t *testing.T) {
	chosen := ui.NewSignalFunc[[]string](nil, slices.Equal[[]string])
	agents := []api.AgentInfo{{ID: "claude", DisplayName: "Claude Code"}, {ID: "codex", DisplayName: "Codex"}}
	p := pagetest.Open(t, "/", func(e *page.Env, _ *ui.Route) {
		page.AgentSelector(e.T, agents, chosen, page.AgentSelectorOptions{Label: "agents", Error: "pick one"})
		page.AgentSelector(e.T, nil, chosen, page.AgentSelectorOptions{EmptyHelp: "install one"})
		page.ResultStatus("Codex", "error", "done", "no permission")
	}, stub.Options{}, nil)
	if err := p.Click("Codex"); err != nil {
		t.Fatal(err)
	}
	p.Advance(time.Second)
	if got := chosen.Peek(); !slices.Equal(got, []string{"codex"}) {
		t.Errorf("chosen %q", got)
	}
	for _, want := range []string{"pick one", p.Env.T.T("noAgentsAvailable"), "install one", "no permission"} {
		if !p.HasText(want) {
			t.Errorf("missing %q: %q", want, p.Texts())
		}
	}
	if p.HasText("done") {
		t.Error("the status text shows beside the reason")
	}
}

// The tags of the install dialogs draw their own text, which has to follow the
// fill of a chosen one.
func TestChosenAgentCanBeRead(t *testing.T) {
	chosen := ui.NewSignalFunc([]string{"codex"}, slices.Equal[[]string])
	p := pagetest.Open(t, "/", func(e *page.Env, _ *ui.Route) {
		page.AgentSelector(e.T, []api.AgentInfo{{ID: "codex", DisplayName: "Codex"}}, chosen, page.AgentSelectorOptions{MarkSelected: true})
	}, stub.Options{}, nil)
	p.SetDark(false)
	p.Advance(time.Second)
	info, ok := p.AccessNamed("Codex")
	if !ok {
		t.Fatal("no tag")
	}
	img, b := p.Image(), info.Bounds
	scale := float32(img.Bounds().Dx()) / 1200
	light := 0
	for y := int((b.Y + 4) * scale); y < int((b.Y+b.H-4)*scale); y++ {
		for x := int((b.X + 6) * scale); x < int((b.X+b.W-6)*scale); x++ {
			if img.RGBAAt(x, y).G > 180 {
				light++
			}
		}
	}
	if light == 0 {
		t.Error("the text of a chosen agent has the color of its fill")
	}
}

// A server that only an agent out of use shares with the search is not listed,
// so the bar counts it as not shown.
func TestBarCountsWhatTheListLeavesOut(t *testing.T) {
	query := ui.NewSignal("")
	mcps := page.NewSelection()
	run := api.TransportDto{Type: "stdio", Command: "npx"}
	data := page.ResourceData{Mcps: []api.McpResponse{
		{Name: "github", Agent: ptr("claude"), Transport: run}, {Name: "github", Agent: ptr("nobody"), Transport: run},
	}}
	p := pagetest.Open(t, "/", func(e *page.Env, _ *ui.Route) {
		r := &page.Resources{
			Env: e, Query: query, Data: func() page.ResourceData { return data }, Mcps: mcps, Skills: mcps.Beside(),
			Shown: func() (kind, key string) { return "", "" }, OnShow: func(kind, key string) {}, OnDelete: func() {},
		}
		ui.Row().Style(s.Grow(1), s.Align(s.Stretch)).Children(r.Show)
	}, stub.Options{}, nil)
	for _, label := range []string{p.Env.T.T("multiSelect"), "github"} {
		if err := p.Click(label); err != nil {
			t.Fatal(err)
		}
		p.Advance(time.Second)
	}
	query.Set("nobody")
	p.Advance(time.Second)
	if !p.HasText(p.Env.T.T("selectedCountHidden", "count", 1, "hidden", 1)) {
		t.Errorf("the bar does not say that it is not shown: %q", p.Texts())
	}
}

// English is the longest: the count and the buttons still take two lines.
func TestBarTakesTwoLinesInEnglish(t *testing.T) {
	many := func() int { return 12 }
	p := pagetest.Open(t, "/", func(*page.Env, *ui.Route) {
		ui.Column().Style(s.Width(320), s.Height(400)).Children(func() {
			page.FloatingBar(i18n.Load("en"), many, many, func() {}, nil, func() {})
		})
	}, stub.Options{}, nil)
	for _, a := range p.AccessAll() {
		if a.Role == ui.RoleToolbar && a.Bounds.H > kit.LineSm+kit.Space1+kit.ButtonSm+2*kit.Space2 {
			t.Errorf("the bar is %v high", a.Bounds.H)
		}
	}
}
