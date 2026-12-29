package parity

import (
	"fmt"
	"os"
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
	t.Run("project text file in place of a link", func(t *testing.T) {
		textFile := all(inProjectDir,
			put("proj/.agentbutler/foo/SKILL.md", skillMD("foo", "v1")),
			put("proj/.claude/skills/foo", "../../.agentbutler/foo"),
		)
		fixedDefect(t, textFile, func(s *sandbox, bin string) string {
			r := s.exec(bin, "-p", "repair", "foo")
			allCmds := backquoted.FindAllStringSubmatch(r.stdout+r.stderr, -1)
			if len(allCmds) == 0 {
				return fmt.Sprintf("no printed command: %+v", r)
			}
			// Move the text file aside as instructed, then run the printed repair command.
			if err := s.rename("proj/.claude/skills/foo", "proj/foo.aside"); err != nil {
				return err.Error()
			}
			repairCmd := splitShell(allCmds[0][1])
			if fault := then(s, bin, append(repairCmd, "--yes")...); fault != "" {
				return "printed repair failed: " + fault
			}
			// Follow the printed re-grant command (add skills --from <dir>) to get the skill back.
			var grantCmd []string
			for _, m := range allCmds[1:] {
				if strings.Contains(m[1], "add skills --from") {
					filled := strings.NewReplacer(
						"<agent>", "claude",
						"<dir>", s.at("proj/"+s.store()+"/foo"),
					).Replace(m[1])
					grantCmd = splitShell(filled)
					break
				}
			}
			if len(grantCmd) == 0 {
				return fmt.Sprintf("no re-grant command printed: %+v", r)
			}
			if fault := then(s, bin, grantCmd...); fault != "" {
				return "printed re-grant failed: " + fault
			}
			got := s.exec(bin, "-p", "-a", "claude", "get", "skills")
			if got.code != 0 || !strings.Contains(got.stdout, "foo") {
				return fmt.Sprintf("claude still does not read foo: %+v", got)
			}
			return ""
		})
	})
}

func splitShell(cmd string) []string {
	words := shellWord.FindAllString(cmd, -1)
	for i, w := range words {
		words[i] = strings.Trim(w, `"`)
	}
	return words
}

func (s *sandbox) rename(from, to string) error {
	return os.Rename(s.at(from), s.at(to))
}
