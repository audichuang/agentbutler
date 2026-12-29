package parity

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
)

// dotfiles is a home whose Claude skills folder leads into the shared one, which
// belongs to a repository of the user.
func dotfiles(s *sandbox) {
	put("home/.agents/skills/xlsx/SKILL.md", manifest("xlsx"))(s)
	put("home/.agents/skills/pdf/SKILL.md", manifest("pdf"))(s)
	link("home/.agents/skills", "home/.claude/skills")(s)
	gitAt(s, "home/.agents", "init", "-q", "--template=")
	gitAt(s, "home/.agents", "add", "skills")
	gitAt(s, "home/.agents", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "mine")
}

// forked is dotfiles with another copy of the skill in the store, which Codex links.
func forked(s *sandbox) {
	dotfiles(s)
	put("home/.agentbutler/xlsx/SKILL.md", manifest("xlsx", "other: 1"))(s)
	link("home/.agentbutler/xlsx", "home/.codex/skills/xlsx")(s)
}

func gitAt(s *sandbox, dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", s.at(dir), "-c", "core.autocrlf=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// Who asks for a skill to be deleted gets it deleted, whatever git knows of it.
func TestDeleteTakesWhatGitTracks(t *testing.T) {
	var everyone []string
	for _, d := range agents.All {
		if len(d.SkillReadPaths("", model.GlobalOnly)) > 0 {
			everyone = append(everyone, string(d.ID))
		}
	}
	home := func(s *sandbox) string {
		if got := gitAt(s, "home/.agents", "status", "--porcelain"); got != " D skills/xlsx/SKILL.md\n" {
			return "git status: " + got
		}
		if s.text("home/.claude/skills/pdf/SKILL.md") != manifest("pdf") {
			return "the other skill is gone"
		}
		return ""
	}
	both := func(s *sandbox) string {
		for _, path := range []string{"home/.agentbutler/xlsx", "home/.codex/skills/xlsx"} {
			if s.has(path) {
				return path + " is left"
			}
		}
		return home(s)
	}
	hangs := func(s *sandbox) {
		s.write(s.at("bin/git"), "#!/bin/sh\ntouch '"+s.at("asked")+"'\nexec sleep 30\n")
		if err := os.Chmod(s.at("bin/git"), 0o755); err != nil {
			t.Fatal(err)
		}
		s.Vars["PATH"] = s.at("bin") + ":" + os.Getenv("PATH")
	}
	project := func(s *sandbox) string { return "" }
	for name, c := range map[string]struct {
		seed     func(*sandbox)
		args     string
		gone     string
		after    func(*sandbox) string
		unixOnly bool
	}{
		"every agent":                     {dotfiles, "-g delete skills xlsx --all-agents", "home/.agents/skills/xlsx", home, false},
		"every agent named, some are off": {all(dotfiles, settings(`{"disabled":["codex","cursor"]}`)), "-g -a " + strings.Join(everyone, ",") + " delete skills xlsx", "home/.agents/skills/xlsx", home, false},
		"two copies":                      {forked, "-g delete skills xlsx --all-agents", "home/.agents/skills/xlsx", both, false},
		"two copies, every agent named":   {forked, "-g -a " + strings.Join(everyone, ",") + " delete skills xlsx", "home/.agents/skills/xlsx", both, false},
		"a hanging git":                   {all(dotfiles, hangs), "-g delete skills xlsx --all-agents", "home/.agents/skills/xlsx", home, true},
		"a project":                       {projectGit, "-p delete skills s --all-agents", "proj/.agents/skills/s", project, false},
		"a broken repository": {all(inProjectDir, put("proj/.agents/skills/s/SKILL.md", manifest("s")), put("proj/.git", "not a gitfile\n")),
			"-p delete skills s --all-agents", "proj/.agents/skills/s", project, false},
	} {
		if c.unixOnly && runtime.GOOS == "windows" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			fixedDefect(t, c.seed, func(s *sandbox, bin string) string {
				for _, more := range []string{" --json", " --yes --json"} {
					r := s.exec(bin, line(c.args+more)...)
					if r.code != 0 || strings.Contains(r.stdout+r.stderr, "git tracks") || strings.Contains(r.stderr, "by git") ||
						strings.Contains(r.stdout, `"kept"`) || strings.Count(r.stdout, `"skipped": []`) != strings.Count(r.stdout, `"skipped"`) {
						return fmt.Sprintf("%s: %+v", more, r)
					}
					if there := s.has(c.gone); there != (more == " --json") {
						return fmt.Sprintf("%s: there is %v", more, there)
					}
				}
				if s.has("asked") {
					return "git was asked"
				}
				return c.after(s)
			})
		})
	}
}

// For one agent two copies are refused; what the message says to do then works.
func TestForkedCopyRefusalSaysWhatWorks(t *testing.T) {
	fixedDefect(t, forked, func(s *sandbox, bin string) string {
		r := s.exec(bin, line("-g delete skills xlsx --yes")...)
		if r.code == 0 || !strings.Contains(r.stderr, "a forked copy at") || !s.has("home/.agents/skills/xlsx") || !s.has("home/.agentbutler/xlsx") {
			return fmt.Sprintf("one agent: %+v", r)
		}
		if !strings.Contains(r.stderr, "for every agent (--all-agents)") {
			return "it does not say what works: " + r.stderr
		}
		if r = s.exec(bin, line("-g delete skills xlsx --yes --all-agents")...); r.code != 0 || s.has("home/.agents/skills/xlsx") || s.has("home/.agentbutler/xlsx") {
			return fmt.Sprintf("every agent: %+v", r)
		}
		return ""
	})
}
