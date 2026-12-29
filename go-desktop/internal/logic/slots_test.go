package logic

import (
	"slices"
	"testing"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
)

func slotAgents() []api.AgentInfo {
	var out []api.AgentInfo
	for _, a := range [][3]string{{"claude", "/h/.claude/skills", ".claude/skills"}, {"codex", "/h/.agents/skills", ".agents/skills"},
		{"kimi", "/h/.config/agents/skills", ".agents/skills"}, {"antigravity", "/h/.agents/skills", ".agents/skills"}, {"zed", "", ""}, {"other", "", ""}} {
		info := api.AgentInfo{ID: a[0]}
		if a[1] != "" {
			info.SkillsPaths = api.SkillsPathsDto{GlobalWrite: &a[1], ProjectWrite: &a[2]}
		}
		out = append(out, info)
	}
	return out
}

func TestSlotPeers(t *testing.T) {
	agents := slotAgents()
	for _, c := range []struct {
		id, scope string
		want      []string
	}{
		{"claude", "global", []string{"claude"}},
		{"codex", "global", []string{"codex", "antigravity"}},
		{"codex", "project", []string{"codex", "kimi", "antigravity"}},
		// No folder is not a shared folder.
		{"zed", "global", []string{"zed"}},
	} {
		if got := SlotPeers(agents, c.id, c.scope); !slices.Equal(got, c.want) {
			t.Errorf("%s in %s: %v, want %v", c.id, c.scope, got, c.want)
		}
	}
	if got := OncePerSlot(agents, []string{"antigravity", "claude", "codex", "kimi"}, "global"); !slices.Equal(got, []string{"antigravity", "claude", "kimi"}) {
		t.Errorf("one for each folder: %v", got)
	}
}
