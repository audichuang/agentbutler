// Package paste writes the command lines that a message tells people to run.
package paste

import (
	"cmp"
	"regexp"
	"strings"
)

// Names and sources come from other people's repositories, and a command line is
// made to be pasted into a shell. Letters of every script are harmless there.
var (
	plain  = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{M}\p{N}._:/@+-]*$`)
	quoted = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{M}\p{N}._:/@+~ -]*$`)
)

// Plain reports a value that every shell takes as one word, as it is.
func Plain(value string) bool { return plain.MatchString(value) }

// word is value as one word, or <PLACEHOLDER>, in quotes: a shell would take the
// brackets for a redirection.
func word(value, placeholder string) string {
	switch {
	case Plain(value):
		return value
	case quoted.MatchString(value):
		return `"` + value + `"`
	}
	return `"<` + placeholder + `>"`
}

func name(value string) string { return word(value, "NAME") }

// Repair previews the repair of a skill.
func Repair(scope, skill string) string { return "agentbutler " + scope + " repair " + name(skill) }

// AcceptRename previews the rename of a skill.
func AcceptRename(from, to string) string {
	return "agentbutler source accept-rename " + name(from) + " " + word(to, "NEW_NAME")
}

// DeleteSkill deletes a skill.
func DeleteSkill(skill string) string { return "agentbutler delete skills " + name(skill) + " --yes" }

// DeleteSubAgent deletes a sub-agent from several agents, which `delete` does not take.
func DeleteSubAgent(project bool, subAgent string, agents []string) string {
	scope := "-g"
	if project {
		scope = "-p"
	}
	return "agentbutler " + scope + " reconcile sub-agent --from-agent " + agents[0] + " --name " + name(subAgent) +
		" --remove " + strings.Join(agents, ",") + " --yes"
}

// DeleteGlobalSkill deletes a skill of the global scope from every enabled agent
// and from those named.
func DeleteGlobalSkill(skill string, agents []string) string {
	named := ""
	if len(agents) > 0 {
		named = " -a " + strings.Join(agents, ",")
	}
	return "agentbutler -g" + named + " delete skills " + name(skill) + " --all-agents --yes"
}

// ToggleGlobalMCP enables or disables an MCP server in an agent's global config.
func ToggleGlobalMCP(agent, server string, enabled bool) string {
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	return "agentbutler -g -a " + agent + " " + verb + " mcps " + name(server)
}

// UpdateSkill changes the metadata of a skill.
func UpdateSkill(skill string) string { return "agentbutler update skills " + name(skill) }

// OverwriteEdits updates a skill from its source in spite of its edits.
func OverwriteEdits(global, skill string) string {
	return "agentbutler " + global + " apply-update skills " + name(skill) + " --yes --overwrite-edits"
}

// Sync is a `source sync`.
type Sync struct {
	Global          string // -g or -p and -a, "" when not known
	Source          string
	Archive         bool // a ZIP that the user has or downloads
	Ref             *string
	Install, Update bool // neither only shows what the source offers
	Names           []string
	// What the user said yes to.
	Yes, OverwriteEdits, AcceptFindings bool
}

func (s Sync) String() string {
	out := "agentbutler " + cmp.Or(s.Global, "<-g|-p>") + " source sync " + word(s.Source, "SOURCE")
	flag := func(set bool, text string) {
		if set {
			out += text
		}
	}
	flag(s.Archive, " --archive <file.zip>")
	if s.Ref != nil {
		out += " --ref " + word(*s.Ref, "REF")
	}
	flag(s.Install, " --install-missing")
	flag(s.Update, " --update")
	for _, skill := range s.Names {
		out += " --skill " + name(skill)
	}
	flag(s.Yes, " --yes")
	flag(s.OverwriteEdits, " --overwrite-edits")
	flag(s.AcceptFindings, " --accept-findings")
	return out
}

// AddMarketplace adds a marketplace of plugins from a downloaded ZIP. scope is ""
// or a flag, as in InstallPlugin.
func AddMarketplace(source, ref, scope string) string {
	out := word(source, "SOURCE")
	if ref != "" {
		if out += "#" + ref; !Plain(source) || !Plain(ref) {
			out = word("", "SOURCE")
		}
	}
	return "agentbutler plugin marketplace add " + out + scope + " --archive <file.zip>"
}

// UpdateMarketplace updates a marketplace from a downloaded ZIP.
func UpdateMarketplace(marketplace string) string {
	return "agentbutler plugin marketplace update " + name(marketplace) + " --archive <file.zip>"
}

// InstallPlugin installs a plugin, named as plugin@marketplace.
func InstallPlugin(id, scope string) string {
	return "agentbutler plugin install " + word(id, "PLUGIN") + scope
}
