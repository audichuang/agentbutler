package page_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/i18n"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

func strPtr(s string) *string { return &s }

// The agent count tooltip lists the counted agents by name in roster order,
// leaving out unusable ones, in both SkillList and TaggedSkillList.
func TestSkillListAgentCountTooltip(t *testing.T) {
	tr := i18n.Load("zh-Hant")
	info := []api.AgentInfo{
		{ID: "claude", DisplayName: "Claude Code"},
		{ID: "codex", DisplayName: "Codex"},
		{ID: "cursor", DisplayName: "Cursor"},
	}
	agents := page.Agents{
		Info: info,
		List: []logic.AvailableAgent{
			{AgentInfo: info[0], IsUsable: true},
			{AgentInfo: info[1], IsUsable: true},
			{AgentInfo: info[2], IsUsable: false},
		},
		Loaded: true,
	}
	// Items given in reverse roster order, plus an unusable agent.
	skills := []api.SkillResponse{
		{Name: "pdf", Agent: strPtr("codex")},
		{Name: "pdf", Agent: strPtr("cursor")},
		{Name: "pdf", Agent: strPtr("claude")},
	}
	groups := page.GroupSkills(skills, agents.Usable)

	for _, tc := range []struct {
		name   string
		tagged bool
	}{
		{"SkillList", false},
		{"TaggedSkillList", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agentFilter := ui.NewSignal("")
			list := &page.SkillList{
				T: tr,
				Data: func() page.SkillListData {
					return page.SkillListData{
						Groups: groups,
						Agent:  agentFilter.Get(),
						Agents: agents,
					}
				},
				Selected: func(string) bool { return false },
				Click:    func(string, []string) {},
				Changed:  func() {},
			}
			tt := ui.NewTester(func() {
				kit.Themes(ui.Current())
				if tc.tagged {
					(&page.TaggedSkillList{SkillList: list, Tags: func(string) []string { return nil }}).Virtual("Skills")
					return
				}
				list.Virtual("Skills")
			}, 320, 300)
			defer tt.Close()
			tt.Advance(200 * time.Millisecond)

			bounds, ok := tt.Find("2")
			if !ok {
				t.Fatalf("count '2' not found in %q", tt.Texts())
			}
			tt.MoveTo(bounds.Center())
			tt.Advance(2 * time.Second)
			want := tr.T("skillInstalledAgentCount", "count", 2) + "\nClaude Code\nCodex"
			if !tt.HasText(want) {
				t.Errorf("tooltip %q not shown; texts: %q", want, tt.Texts())
			}
			if tt.HasText("Cursor") {
				t.Errorf("unusable agent Cursor shown in tooltip: %q", tt.Texts())
			}

			// Filtering by one agent hides the count.
			agentFilter.Set("claude")
			tt.Advance(200 * time.Millisecond)
			if tt.HasText("2") {
				t.Errorf("count still shown when filtered by agent: %q", tt.Texts())
			}
		})
	}
}
