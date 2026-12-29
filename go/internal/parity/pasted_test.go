package parity

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	aghubskill "github.com/audichuang/agentbutler/go/internal/skill"
)

var (
	backquoted = regexp.MustCompile("`(?:agentbutler|aghub-cli) ([^`]+)`")
	shellWord  = regexp.MustCompile(`"[^"]*"|\S+`)
)

// TestPrintedCommandsWorkForANameWithASpace runs what a refusal says to run, as
// printed, until what the person wanted works.
func TestPrintedCommandsWorkForANameWithASpace(t *testing.T) {
	// printed runs args and gives the command that its output names.
	printed := func(s *sandbox, bin string, args ...string) ([]string, string) {
		r := s.exec(bin, args...)
		found := backquoted.FindStringSubmatch(r.stdout + r.stderr)
		if found == nil {
			return nil, fmt.Sprintf("no command: %+v", r)
		}
		words := shellWord.FindAllString(found[1], -1)
		for i, word := range words {
			words[i] = strings.Trim(word, `"`)
		}
		return words, ""
	}
	then := func(s *sandbox, bin string, args ...string) string {
		if r := s.exec(bin, args...); r.code != 0 {
			return fmt.Sprintf("%q: %+v", args, r)
		}
		return ""
	}
	seed := func(rewrite map[string]string, more ...func(*sandbox)) func(*sandbox) {
		return func(s *sandbox) {
			gitSandbox(s, rewrite)
			s.write(s.at("home/.agentbutler/my-skill/SKILL.md"), skillMD("My Skill", "v1"))
			dirLink(s, s.at("home/.agentbutler/my-skill"), s.at("home/.claude/skills/my-skill"))
			e := entry("My Skill", "g")
			e.path = "skills/one/SKILL.md"
			var err error
			if e.hash, err = aghubskill.FolderHash(s.at("home/.agentbutler/my-skill")); err != nil {
				t.Fatal(err)
			}
			lockGlobal(s, e)
			all(more...)(s)
		}
	}
	t.Run("repair", func(t *testing.T) {
		fork := put("home/.agents/skills/my-skill/SKILL.md", skillMD("My Skill", "v1"))
		fixedDefect(t, seed(nil, fork), func(s *sandbox, bin string) string {
			remove := []string{"delete", "skills", "My Skill", "-g", "--all-agents", "--yes"}
			command, fault := printed(s, bin, "delete", "skills", "My Skill", "-g", "--yes") // for one agent
			if fault != "" {
				return fault
			}
			if fault := then(s, bin, append(command, "--yes")...); fault != "" {
				return fault
			}
			if fault := then(s, bin, remove...); fault != "" || s.has("home/.agentbutler/my-skill") {
				return "not deleted: " + fault
			}
			return ""
		})
	})
	t.Run("accept-rename", func(t *testing.T) {
		upstream := publishes(t, map[string]string{"skills/one/SKILL.md": skillMD("Your Skill", "v2")})
		fixedDefect(t, seed(upstream), func(s *sandbox, bin string) string {
			command, fault := printed(s, bin, line("apply-update skills --outdated -g")...)
			if fault != "" {
				return fault
			}
			if fault := then(s, bin, append(command, "--yes")...); fault != "" || !s.has("home/.agentbutler/your-skill") {
				return "not renamed: " + fault
			}
			return ""
		})
	})
}
