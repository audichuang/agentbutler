package agents

import (
	"os"
	"slices"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

func TestRosterMatchesModel(t *testing.T) {
	var ids []model.AgentType
	for _, d := range All {
		ids = append(ids, d.ID)
		if d.DisplayName == "" || d.DataDir == nil {
			t.Errorf("%s: incomplete descriptor", d.ID)
		}
		if (d.MCP == nil) != (d.MCPGlobalPath == nil && d.MCPProjectPath == nil) {
			t.Errorf("%s: MCP dialect and MCP paths disagree", d.ID)
		}
	}
	if !slices.Equal(ids, model.AllAgents) {
		t.Errorf("descriptor order %v != model roster %v", ids, model.AllAgents)
	}
}

// As the official documents of each agent have it: who reads .agents/skills gets
// skills there, and only the others have a folder of their own.
func TestSkillFoldersAreShared(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(key, home)
	}
	for _, key := range append([]string{"XDG_CONFIG_HOME"}, PathOverrideVars...) {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	home, root := paths.Home(), paths.Join(home, "p")
	ownGlobal := map[model.AgentType]string{model.Claude: ".claude/skills", model.Trae: ".trae/skills", model.Openclaw: ".openclaw/skills",
		model.Hermes: ".hermes/skills", model.Kimi: ".config/agents/skills", model.Amp: ".config/agents/skills"}
	ownProject := map[model.AgentType]string{model.Claude: ".claude/skills", model.Trae: ".trae/skills"}
	for _, d := range All {
		for scope, own := range map[model.ResourceScope]map[model.AgentType]string{model.GlobalOnly: ownGlobal, model.ProjectOnly: ownProject} {
			base := home
			if scope == model.ProjectOnly {
				base = root
			}
			got, want := d.SkillWritePath(root, scope), paths.Join(base, ".agents/skills")
			if folder := own[d.ID]; folder != "" {
				want = paths.Join(base, folder)
			}
			if got == "" { // no skills in this scope
				continue
			}
			if !paths.Same(got, want) {
				t.Errorf("%s, scope %v: writes %s, want %s", d.ID, scope, got, want)
			}
			former := d.SkillFormerPath(root, scope)
			if former != "" && (former == got || !slices.Contains(d.SkillReadPaths(root, scope), former)) {
				t.Errorf("%s, scope %v: a link of 0.1.15 in %s is not read", d.ID, scope, former)
			}
		}
	}
}
