package parity

import (
	"slices"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/testhome"
)

// The differential suite compares complete stdout, HTTP responses and file
// trees, including every holder of a shared skill. Give both engines the
// oracle's roster as input, without filtering their results. Tests in cli,
// api and skills exercise the shipping roster, including shared deletions.
func oracleRoster() {
	home := func(rel string) func() string { return func() string { return paths.Join(paths.Home(), rel) } }
	project := func(rel string) func(string) string { return func(root string) string { return paths.Join(root, rel) } }
	testhome.SplitFolders()
	agents.Get(model.Factory).MCPEnableDisable = false
	d := agents.Get(model.Antigravity)
	d.CLIName = "antigravity"
	d.DataDir = home(".gemini/antigravity")
	d.GlobalSkills.AlsoReads = func() []string {
		return []string{paths.Join(paths.Home(), ".gemini/antigravity/skills"), paths.Join(paths.Home(), ".gemini/antigravity-cli/skills")}
	}
	d.SubAgents.Format.Suffix = ""
	dialect := *agents.Get(model.Claude).MCP
	dialect.HTTPURLKey = "httpUrl"
	legacy := &agents.Descriptor{
		ID: "gemini", DisplayName: "Gemini CLI", CLIName: "gemini", ValidateArgs: []string{"--version"},
		MCP: &dialect, MCPGlobalPath: home(".gemini/settings.json"), MCPProjectPath: project(".gemini/settings.json"),
		DataDir: home(".gemini"), MCPStdio: true, MCPRemote: true,
		GlobalSkills:   &agents.GlobalSkills{Write: home(".gemini/skills")},
		ProjectSkills:  &agents.ProjectSkills{Write: project(".gemini/skills"), AlsoReads: func(root string) []string { return []string{paths.Join(root, ".agents/skills")} }},
		ProjectMarkers: []string{".gemini"}, SkillsCLIName: "gemini-cli",
	}
	i := slices.Index(model.AllAgents, model.Cline)
	agents.All = slices.Insert(agents.All, i, legacy)
	model.AllAgents = slices.Insert(model.AllAgents, i, legacy.ID)
}
