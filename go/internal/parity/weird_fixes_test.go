package parity

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noopSeed(*sandbox) {}

// Antigravity and Copilot honor frontmatter names like CodeReviewer and
// "Code Reviewer" across add, describe, update, delete, duplicate refusal and
// reconcile, and never overwrite a broken-frontmatter file.
func TestSubAgentNamesWithUpperAndSpaces(t *testing.T) {
	for _, agent := range []struct {
		id, path string
	}{
		{"antigravity", "home/.gemini/config/agents/codereviewer/agent.md"},
		{"copilot", "home/.copilot/agents/codereviewer.agent.md"},
	} {
		t.Run(agent.id+" CodeReviewer", func(t *testing.T) {
			fixedDefect(t, noopSeed, func(s *sandbox, bin string) string {
				run := func(args ...string) result { return s.exec(bin, args...) }
				if r := run("-g", "-a", agent.id, "add", "sub-agents", "-n", "CodeReviewer", "-d", "first", "--instruction", "keep me"); r.code != 0 {
					return fmt.Sprintf("add failed: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "describe", "sub-agents", "CodeReviewer"); r.code != 0 || !strings.Contains(r.stdout, "keep me") {
					return fmt.Sprintf("describe failed: %+v", r)
				}
				// Duplicate add must fail with RESOURCE_EXISTS and leave the file intact.
				if r := run("-g", "-a", agent.id, "add", "sub-agents", "-n", "CodeReviewer", "-d", "second", "--instruction", "OVERWRITTEN", "--json"); r.code == 0 || !strings.Contains(r.stdout+r.stderr, "RESOURCE_EXISTS") {
					return fmt.Sprintf("duplicate add was not refused: %+v", r)
				}
				if got := s.text(agent.path); !strings.Contains(got, "keep me") || strings.Contains(got, "OVERWRITTEN") {
					return fmt.Sprintf("file was overwritten: %q", got)
				}
				// Adding a colliding sanitized name must also be refused.
				if r := run("-g", "-a", agent.id, "add", "sub-agents", "-n", "codereviewer", "-d", "third", "--instruction", "COLLIDED", "--json"); r.code == 0 || !strings.Contains(r.stdout+r.stderr, "RESOURCE_EXISTS") {
					return fmt.Sprintf("colliding add was not refused: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "update", "sub-agents", "CodeReviewer", "-d", "updated", "--instruction", "new body"); r.code != 0 {
					return fmt.Sprintf("update failed: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "describe", "sub-agents", "CodeReviewer"); r.code != 0 || !strings.Contains(r.stdout, "updated") || !strings.Contains(r.stdout, "new body") {
					return fmt.Sprintf("describe after update failed: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "delete", "sub-agents", "CodeReviewer", "--yes"); r.code != 0 {
					return fmt.Sprintf("delete failed: %+v", r)
				}
				if s.has(agent.path) {
					return "file still exists after delete"
				}
				return ""
			})
		})

		t.Run(agent.id+" spaced name", func(t *testing.T) {
			fixedDefect(t, noopSeed, func(s *sandbox, bin string) string {
				run := func(args ...string) result { return s.exec(bin, args...) }
				if r := run("-g", "-a", agent.id, "add", "sub-agents", "-n", "Code Reviewer", "-d", "spaced", "--instruction", "body"); r.code != 0 {
					return fmt.Sprintf("add failed: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "describe", "sub-agents", "Code Reviewer"); r.code != 0 || !strings.Contains(r.stdout, "body") {
					return fmt.Sprintf("describe failed: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "update", "sub-agents", "Code Reviewer", "-d", "updated"); r.code != 0 {
					return fmt.Sprintf("update failed: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "delete", "sub-agents", "Code Reviewer", "--yes"); r.code != 0 {
					return fmt.Sprintf("delete failed: %+v", r)
				}
				return ""
			})
		})

		t.Run("reconcile claude to "+agent.id, func(t *testing.T) {
			fixedDefect(t, noopSeed, func(s *sandbox, bin string) string {
				run := func(args ...string) result { return s.exec(bin, args...) }
				if r := run("-g", "-a", "claude", "add", "sub-agents", "-n", "CodeReviewer", "-d", "from-claude", "--instruction", "claude-inst"); r.code != 0 {
					return fmt.Sprintf("seed claude failed: %+v", r)
				}
				if r := run("-g", "reconcile", "sub-agent", "--from-agent", "claude", "--name", "CodeReviewer", "--add", agent.id, "--remove", "claude", "--yes"); r.code != 0 {
					return fmt.Sprintf("reconcile failed: %+v", r)
				}
				if s.has("home/.claude/agents/codereviewer.md") {
					return "source claude file was not removed"
				}
				if r := run("-g", "-a", agent.id, "describe", "sub-agents", "CodeReviewer"); r.code != 0 || !strings.Contains(r.stdout, "claude-inst") {
					return fmt.Sprintf("describe target after reconcile failed: %+v", r)
				}
				return ""
			})
		})

		t.Run(agent.id+" broken frontmatter never overwritten", func(t *testing.T) {
			const broken = "---\nname: [broken\ndescription: Use when: x\n---\nkeep my notes\n"
			seed := func(s *sandbox) {
				s.write(s.at(agent.path), broken)
			}
			fixedDefect(t, seed, func(s *sandbox, bin string) string {
				run := func(args ...string) result { return s.exec(bin, args...) }
				if r := run("-g", "-a", agent.id, "add", "sub-agents", "-n", "CodeReviewer", "-d", "d", "--instruction", "OVERWRITTEN"); r.code == 0 {
					return fmt.Sprintf("add over broken frontmatter succeeded: %+v", r)
				}
				if r := run("-g", "-a", agent.id, "update", "sub-agents", "codereviewer", "-d", "new"); r.code == 0 {
					return fmt.Sprintf("update of broken frontmatter succeeded: %+v", r)
				}
				if got := s.text(agent.path); got != broken {
					return fmt.Sprintf("broken frontmatter file changed: %q", got)
				}
				return ""
			})
		})
	}
}

// Global sub-agent directories linked into dotfiles work for read,
// add, update and delete across Markdown and Codex; project directories that
// lead out of the project stay refused.
func TestLinkedGlobalSubAgentDirs(t *testing.T) {
	t.Run("claude and codex dotfiles symlinks", func(t *testing.T) {
		seed := func(s *sandbox) {
			s.write(s.at("home/dotfiles/claude-agents/rev.md"), "---\nname: rev\ndescription: d\n---\nbody\n")
			s.write(s.at("home/dotfiles/codex-agents/rev.toml"), "name = \"rev\"\ndescription = \"d\"\ndeveloper_instructions = \"body\"\n")
			s.write(s.at("home/secret.md"), "TOP_SECRET")
			s.symlink(s.at("home/secret.md"), s.at("home/dotfiles/claude-agents/leak.md"))
			dirLink(s, s.at("home/dotfiles/claude-agents"), s.at("home/.claude/agents"))
			dirLink(s, s.at("home/dotfiles/codex-agents"), s.at("home/.codex/agents"))
		}
		fixedDefect(t, seed, func(s *sandbox, bin string) string {
			run := func(args ...string) result { return s.exec(bin, args...) }
			for _, agent := range []struct {
				id, revFile, addedFile string
			}{
				{"claude", "home/dotfiles/claude-agents/rev.md", "home/dotfiles/claude-agents/added.md"},
				{"codex", "home/dotfiles/codex-agents/rev.toml", "home/dotfiles/codex-agents/added.toml"},
			} {
				if r := run("-g", "-a", agent.id, "get", "sub-agents", "--json"); r.code != 0 || !strings.Contains(r.stdout, `"rev"`) || strings.Contains(r.stdout, `"leak"`) {
					return fmt.Sprintf("%s get failed: %+v", agent.id, r)
				}
				if r := run("-g", "-a", agent.id, "add", "sub-agents", "-n", "added", "-d", "desc", "--instruction", "inst"); r.code != 0 {
					return fmt.Sprintf("%s add failed: %+v", agent.id, r)
				}
				if !s.has(agent.addedFile) {
					return fmt.Sprintf("%s add did not write through symlink to %s", agent.id, agent.addedFile)
				}
				if r := run("-g", "-a", agent.id, "update", "sub-agents", "rev", "-d", "updated"); r.code != 0 || !strings.Contains(s.text(agent.revFile), "updated") {
					return fmt.Sprintf("%s update failed: %+v", agent.id, r)
				}
				if r := run("-g", "-a", agent.id, "delete", "sub-agents", "added", "--yes"); r.code != 0 || s.has(agent.addedFile) {
					return fmt.Sprintf("%s delete failed: %+v", agent.id, r)
				}
				if _, err := os.Readlink(s.at("home/." + agent.id + "/agents")); err != nil {
					return fmt.Sprintf("%s agents dir is no longer a link: %v", agent.id, err)
				}
			}
			// A symlinked file inside the symlinked dir stays refused.
			if r := run("-g", "-a", "claude", "add", "sub-agents", "-n", "leak", "-d", "d", "--instruction", "OVERWRITE"); r.code == 0 || s.text("home/secret.md") != "TOP_SECRET" {
				return fmt.Sprintf("symlinked file inside linked dir was overwritten: %+v", r)
			}
			return ""
		})
	})

	t.Run("shared linked global sub-agent dirs reconcile", func(t *testing.T) {
		seed := func(s *sandbox) {
			s.write(s.at("home/.claude/agents/x.md"), "---\nname: x\ndescription: d\n---\n\nbody\n")
			dirLink(s, s.at("home/.claude/agents"), s.at("home/.config/opencode/agents"))
		}
		fixedDefect(t, seed, func(s *sandbox, bin string) string {
			run := func(args ...string) result { return s.exec(bin, args...) }
			if r := run("reconcile", "sub-agent", "--from-agent", "claude", "--name", "x", "--remove", "opencode"); r.code == 0 {
				return fmt.Sprintf("removing shared target without source was not refused: %+v", r)
			}
			if r := run("reconcile", "sub-agent", "--from-agent", "claude", "--name", "x", "--add", "opencode", "--remove", "claude", "--yes"); r.code == 0 || !s.has("home/.claude/agents/x.md") {
				return fmt.Sprintf("removing source that shares backing with added target was not refused: %+v", r)
			}
			if r := run("reconcile", "sub-agent", "--from-agent", "claude", "--name", "x", "--remove", "claude,opencode", "--yes"); r.code != 0 || s.has("home/.claude/agents/x.md") {
				return fmt.Sprintf("removing both holders failed: %+v", r)
			}
			return ""
		})
	})

	t.Run("one of two readers of a folder", func(t *testing.T) {
		s := newSandbox(t, tempBase(t), "g")
		defer s.wipe()
		const file = "home/.claude/agents/x.md"
		s.write(s.at(file), "---\nname: x\ndescription: d\n---\nbody\n")
		dirLink(s, s.at("home/.claude/agents"), s.at("home/.config/opencode/agents"))
		for _, confirm := range []string{"--dry-run", "--yes"} {
			if r := s.exec(goBin, "-g", "-a", "opencode", "delete", "sub-agents", "x", confirm); r.code == 0 || !strings.Contains(r.stderr, "claude") || !s.has(file) {
				t.Errorf("%s took it from Claude: %+v", confirm, r)
			}
		}
		_, advice, _ := strings.Cut(s.exec(goBin, "-g", "-a", "opencode", "delete", "sub-agents", "x", "--yes").stderr, "run `agentbutler ")
		advice, _, _ = strings.Cut(advice, "`")
		if r := s.exec(goBin, strings.Fields(advice)...); r.code != 0 || s.has(file) {
			t.Errorf("as printed, %q: %+v", advice, r)
		}
	})

	// Grok lists nothing through such a link, so Claude's delete takes nothing from it.
	t.Run("a project folder another agent only links to", func(t *testing.T) {
		s := newSandbox(t, tempBase(t), "g")
		defer s.wipe()
		s.write(s.at("proj/.claude/agents/x.md"), "---\nname: x\ndescription: d\n---\nbody\n")
		dirLink(s, s.at("proj/.claude/agents"), s.at("proj/.grok/agents"))
		s.Dir = s.Project
		if r := s.exec(goBin, "-p", "-a", "claude", "delete", "sub-agents", "x", "--yes"); r.code != 0 || s.has("proj/.claude/agents/x.md") {
			t.Errorf("not deleted: %+v", r)
		}
	})

	t.Run("a link inside the project", func(t *testing.T) {
		s := newSandbox(t, tempBase(t), "g")
		defer s.wipe()
		s.write(s.at("proj/shared/r.toml"), "name = \"r\"\ndescription = \"d\"\ndeveloper_instructions = \"b\"\n")
		dirLink(s, s.at("proj/shared"), s.at("proj/.codex/agents"))
		s.Dir = s.Project
		if r := s.exec(goBin, "-p", "-a", "codex", "get", "sub-agents", "--json"); r.code != 0 || !strings.Contains(r.stdout, `"r"`) {
			t.Errorf("not listed: %+v", r)
		}
		if r := s.exec(goBin, "-p", "-a", "codex", "delete", "sub-agents", "r", "--yes"); r.code != 0 || s.has("proj/shared/r.toml") {
			t.Errorf("not deleted: %+v", r)
		}
	})

	t.Run("project symlink outside project stays refused", func(t *testing.T) {
		seed := func(s *sandbox) {
			s.write(s.at("outside/claude/leak.md"), "---\nname: leak\ndescription: d\n---\nsecret\n")
			s.write(s.at("outside/codex/leak.toml"), "name = \"leak\"\ndescription = \"d\"\ndeveloper_instructions = \"secret\"\n")
			dirLink(s, s.at("outside/claude"), s.at("proj/.claude/agents"))
			dirLink(s, s.at("outside/codex"), s.at("proj/.codex/agents"))
			s.Dir = s.Project
		}
		fixedDefect(t, seed, func(s *sandbox, bin string) string {
			run := func(args ...string) result { return s.exec(bin, args...) }
			for _, agent := range []string{"claude", "codex"} {
				if r := run("-p", "-a", agent, "get", "sub-agents", "--json"); r.code != 0 || strings.Contains(r.stdout, "leak") {
					return fmt.Sprintf("%s project symlink leaked outside sub-agent: %+v", agent, r)
				}
				if r := run("-p", "-a", agent, "add", "sub-agents", "-n", "escaped", "-d", "d", "--instruction", "i"); r.code == 0 {
					return fmt.Sprintf("%s project add through outside symlink succeeded: %+v", agent, r)
				}
				if s.has("outside/"+agent+"/escaped.md") || s.has("outside/"+agent+"/escaped.toml") {
					return fmt.Sprintf("%s wrote outside project", agent)
				}
			}
			return ""
		})
	})
}

// What is wrong in settings.json stops no plugin command, and the guard of
// plugin files holds without it and without an answer of claude, for those files
// alone: every other skill can still be changed and deleted.
func TestPluginGuardAndSettingsJSONC(t *testing.T) {
	const skillBody = "---\nname: plug-skill\ndescription: original plugin skill\n---\nbody\n"
	const jsoncSettings = "{\n  // my theme note\n  \"enabledPlugins\": {\"demo-plug@demo-mkt\": true},\n}\n"

	seedPlugin := func(settings string, says map[string]string) func(*sandbox) {
		return func(s *sandbox) {
			cacheSkill := s.at("home/.claude/plugins/cache/demo-mkt/demo-plug/1.0.0/skills/plug-skill")
			s.write(filepath.Join(cacheSkill, "SKILL.md"), skillBody)
			dirLink(s, cacheSkill, s.at("home/.claude/skills/plug-skill"))
			pluginRoot := filepath.ToSlash(s.at("home/.claude/plugins/cache/demo-mkt/demo-plug/1.0.0"))
			s.write(s.at("home/.claude/plugins/installed_plugins.json"),
				`{"version":2,"plugins":{"demo-plug@demo-mkt":[{"scope":"user","installPath":"`+pluginRoot+`","version":"1.0.0"}]}}`)
			if settings != "" {
				s.write(s.at("home/.claude/settings.json"), settings)
			}
			if says != nil {
				// The home of the Windows suite is not under <ROOT>.
				for file, text := range says {
					says[file] = strings.ReplaceAll(text, "<PLUGIN>", pluginRoot)
				}
				installFakeClaude(s, says)
			} else {
				// Remove the sandbox's default claude stub so claude is genuinely absent.
				os.Remove(filepath.Join(s.Root, "bin", "claude"))
				os.Remove(filepath.Join(s.Root, "bin", "claude.exe"))
			}
		}
	}
	listReply := `[{"id":"demo-plug@demo-mkt","version":"1.0.0","scope":"user","enabled":true,"installPath":"<PLUGIN>"}]`

	for name, settings := range map[string]string{
		"jsonc settings.json":  jsoncSettings,
		"broken settings.json": "{",
	} {
		t.Run(name, func(t *testing.T) {
			fixedDefect(t, seedPlugin(settings, map[string]string{"list": listReply}), func(s *sandbox, bin string) string {
				run := func(args ...string) result { return s.exec(bin, args...) }
				if r := run("plugin", "list"); r.code != 0 || !strings.Contains(r.stdout, "demo-plug@demo-mkt") {
					return fmt.Sprintf("plugin list failed: %+v", r)
				}
				if r := run("plugin", "enable", "demo-plug@demo-mkt"); r.code != 0 {
					return fmt.Sprintf("plugin enable failed: %+v", r)
				}
				if r := run("plugin", "disable", "demo-plug@demo-mkt"); r.code != 0 {
					return fmt.Sprintf("plugin disable failed: %+v", r)
				}
				if r := run("-g", "-a", "claude", "update", "skills", "plug-skill", "-d", "tampered", "--json"); r.code == 0 || !strings.Contains(r.stdout+r.stderr, "MANAGED_RESOURCE") {
					return fmt.Sprintf("update bypassed plugin guard: %+v", r)
				}
				if got := s.text("home/.claude/plugins/cache/demo-mkt/demo-plug/1.0.0/skills/plug-skill/SKILL.md"); got != skillBody {
					return fmt.Sprintf("plugin skill file was modified: %q", got)
				}
				if r := run("-g", "-a", "claude", "delete", "skills", "plug-skill", "--yes", "--json"); r.code == 0 || !strings.Contains(r.stdout+r.stderr, "MANAGED_RESOURCE") {
					return fmt.Sprintf("delete bypassed plugin guard: %+v", r)
				}
				if r := run("-g", "reconcile", "skill", "--from-agent", "claude", "--name", "plug-skill", "--remove", "claude", "--yes", "--json"); r.code == 0 || !strings.Contains(r.stdout+r.stderr, "MANAGED_RESOURCE") {
					return fmt.Sprintf("reconcile bypassed plugin guard: %+v", r)
				}
				return ""
			})
		})
	}

	t.Run("claude fails -> plugin files stay, other skills go", func(t *testing.T) {
		fixedDefect(t, seedPlugin(`{}`, map[string]string{"list.err": "✘ boom\n"}), func(s *sandbox, bin string) string {
			run := func(args ...string) result { return s.exec(bin, args...) }
			if r := run("-g", "-a", "claude", "update", "skills", "plug-skill", "-d", "tampered"); r.code == 0 {
				return fmt.Sprintf("update wrote despite claude failure: %+v", r)
			}
			if got := s.text("home/.claude/plugins/cache/demo-mkt/demo-plug/1.0.0/skills/plug-skill/SKILL.md"); got != skillBody {
				return fmt.Sprintf("plugin skill file was modified: %q", got)
			}
			if r := run("-g", "-a", "claude", "delete", "skills", "plug-skill", "--yes"); r.code == 0 {
				return fmt.Sprintf("delete succeeded despite claude failure: %+v", r)
			}
			if r := run("-g", "reconcile", "skill", "--from-agent", "claude", "--name", "plug-skill", "--remove", "claude", "--yes"); r.code == 0 {
				return fmt.Sprintf("reconcile succeeded despite claude failure: %+v", r)
			}
			s.write(s.at("home/.codex/skills/plain/SKILL.md"), "---\nname: plain\ndescription: old\n---\nbody\n")
			if r := run("-g", "-a", "codex", "update", "skills", "plain", "-d", "new"); r.code != 0 {
				return fmt.Sprintf("an ordinary skill cannot be updated when claude fails: %+v", r)
			}
			if r := run("-g", "-a", "codex", "delete", "skills", "plain", "--yes"); r.code != 0 {
				return fmt.Sprintf("an ordinary skill cannot be deleted when claude fails: %+v", r)
			}
			return ""
		})
	})

	t.Run("claude missing with plugin state -> plugin files stay, other skills go", func(t *testing.T) {
		fixedDefect(t, seedPlugin(`{}`, nil), func(s *sandbox, bin string) string {
			run := func(args ...string) result { return s.exec(bin, args...) }
			if r := run("-g", "-a", "claude", "update", "skills", "plug-skill", "-d", "tampered"); r.code == 0 {
				return fmt.Sprintf("update wrote despite missing claude with plugin state: %+v", r)
			}
			if got := s.text("home/.claude/plugins/cache/demo-mkt/demo-plug/1.0.0/skills/plug-skill/SKILL.md"); got != skillBody {
				return fmt.Sprintf("plugin skill file was modified: %q", got)
			}
			if r := run("-g", "-a", "claude", "delete", "skills", "plug-skill", "--yes"); r.code == 0 {
				return fmt.Sprintf("delete succeeded despite missing claude with plugin state: %+v", r)
			}
			s.write(s.at("home/.codex/skills/plain/SKILL.md"), "---\nname: plain\ndescription: old\n---\nbody\n")
			if r := run("-g", "-a", "codex", "update", "skills", "plain", "-d", "new"); r.code != 0 {
				return fmt.Sprintf("an ordinary skill cannot be updated without claude: %+v", r)
			}
			if r := run("-g", "-a", "codex", "delete", "skills", "plain", "--yes"); r.code != 0 {
				return fmt.Sprintf("an ordinary skill cannot be deleted without claude: %+v", r)
			}
			return ""
		})
	})

	t.Run("no claude at all -> skill mutations pass without warning", func(t *testing.T) {
		s := newSandbox(t, tempBase(t), "g")
		defer s.wipe()
		os.Remove(filepath.Join(s.Root, "bin", "claude"))
		os.Remove(filepath.Join(s.Root, "bin", "claude.exe"))
		s.write(s.at("home/.codex/skills/plain/SKILL.md"), "---\nname: plain\ndescription: old\n---\nbody\n")
		if r := s.exec(goBin, "-g", "-a", "codex", "update", "skills", "plain", "-d", "new"); r.code != 0 || r.stderr != "" {
			t.Fatalf("update without claude: %+v", r)
		}
		if r := s.exec(goBin, "-g", "-a", "codex", "delete", "skills", "plain", "--yes"); r.code != 0 || r.stderr != "" {
			t.Fatalf("delete without claude: %+v", r)
		}
	})

	t.Run("really missing claude keeps refusal text", func(t *testing.T) {
		check(t, parityCase{
			name: "missing claude plugin list",
			args: line("plugin list"),
			fixture: func(s *sandbox) {
				os.Remove(filepath.Join(s.Root, "bin", "claude"))
				os.Remove(filepath.Join(s.Root, "bin", "claude.exe"))
			},
		})
	})
}
