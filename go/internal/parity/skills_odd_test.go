package parity

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var doctorSyncLine = regexp.MustCompile(`(?m)^\s+(?:agentbutler|aghub-cli) ([^\n]+source sync[^\n]+)$`)

// Bug 2: on a case-insensitive volume, a capitalized Master folder (My-Skill)
// is the same directory as my-skill: doctor must not report invalid-skill and
// deleting an unrelated skill must not prune its lock entry.
func TestCapitalFolderKeptByDoctorAndPrune(t *testing.T) {
	probe := tempBase(t)
	if err := os.Mkdir(filepath.Join(probe, "Case-Check"), 0o755); err != nil {
		t.Fatal(err)
	}
	a, errA := os.Lstat(filepath.Join(probe, "Case-Check"))
	b, errB := os.Lstat(filepath.Join(probe, "case-check"))
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Skip("case-sensitive filesystem")
	}

	seed := func(s *sandbox) {
		mySkill := skillAt(s, s.at("home/"+s.store()+"/My-Skill"), "My Skill")
		other := skillAt(s, s.at("home/"+s.store()+"/other"), "other")
		dirLink(s, mySkill, s.at("home/.claude/skills/My-Skill"))
		dirLink(s, other, s.at("home/.claude/skills/other"))
		lockEntries(s, "My Skill", "acme/repo", "github", "other", "acme/repo", "github")
	}
	fixedDefect(t, seed, func(s *sandbox, bin string) string {
		doc := s.exec(bin, line("-g -a claude doctor --verify-links --fail-on-issues")...)
		if doc.code != 0 || strings.Contains(doc.stdout, "invalid-skill") {
			return fmt.Sprintf("doctor failed: %+v", doc)
		}
		del := s.exec(bin, line("-g delete skills other --all-agents --yes")...)
		if del.code != 0 {
			return fmt.Sprintf("delete other failed: %+v", del)
		}
		lockText := s.text("state/skills/.skill-lock.json")
		if !strings.Contains(lockText, `"My Skill"`) || strings.Contains(lockText, `"other"`) {
			return fmt.Sprintf("lock after delete other: %s", lockText)
		}
		return ""
	})
}

// The commands doctor prints for a link that leads nowhere, run in the order it
// prints them until it is content: with the Master there, and with it gone too.
func TestDoctorDanglingCommandWorksAsPrinted(t *testing.T) {
	rewrite := map[string]string{"https://fixture.invalid/": newUpstream(t).url}
	const source = "https://fixture.invalid/o/r.git"
	fill := strings.NewReplacer("<agent>", "claude", "<source>", source, "<name>", "alpha")
	for _, gone := range []bool{false, true} {
		t.Run(fmt.Sprint("master gone ", gone), func(t *testing.T) {
			fixedDefect(t, func(s *sandbox) { gitSandbox(s, rewrite) }, func(s *sandbox, bin string) string {
				if r := s.exec(bin, line("-g -a claude source sync "+source+" --skill alpha --install-missing --yes")...); r.code != 0 {
					return fmt.Sprintf("initial install failed: %+v", r)
				}
				linkPath := s.at("home/.claude/skills/alpha")
				if err := os.Remove(linkPath); err != nil {
					return err.Error()
				}
				dirLink(s, filepath.Join(s.Root, "olduser", s.store(), "alpha"), linkPath)
				if gone {
					if err := os.RemoveAll(s.at("home/" + s.store() + "/alpha")); err != nil {
						return err.Error()
					}
				}
				doc := s.exec(bin, line("-g -a claude doctor --verify-links")...)
				sync := doctorSyncLine.FindStringSubmatch(doc.stderr)
				_, repair, found := strings.Cut(doc.stderr, "preview `agentbutler ")
				if sync == nil || !found {
					return fmt.Sprintf("doctor printed no commands: %+v", doc)
				}
				repair, _, _ = strings.Cut(repair, "`")
				s.exec(bin, splitShell(fill.Replace(sync[1]))...)
				if r := s.exec(bin, append(splitShell(fill.Replace(repair)), "--yes")...); r.code != 0 {
					return fmt.Sprintf("printed repair failed (%q): %+v", repair, r)
				}
				if after := s.exec(bin, line("-g -a claude doctor --verify-links --fail-on-issues")...); after.code != 0 {
					return fmt.Sprintf("doctor still reports issues: %+v", after)
				}
				return ""
			})
		})
	}
}

// Bug 5: a project delete must not unlink a global skill's referrer in a global
// folder reached through a symlinked project .claude/skills, while a link there
// pointing to the project's own .agentbutler still goes.
func TestProjectDeleteKeepsLinkInGlobalFolder(t *testing.T) {
	seed := func(s *sandbox) {
		inProjectDir(s)
		globalMaster := skillAt(s, s.at("home/"+s.store()+"/s"), "s")
		globalClaude := s.at("home/.claude/skills")
		dirLink(s, globalMaster, filepath.Join(globalClaude, "s"))
		dirLink(s, globalClaude, s.at("proj/.claude/skills"))

		projMaster := skillAt(s, s.at("proj/"+s.store()+"/p"), "p")
		dirLink(s, projMaster, filepath.Join(globalClaude, "p"))
	}
	fixedDefect(t, seed, func(s *sandbox, bin string) string {
		// Preview and commit must keep the global link and master.
		prev := s.exec(bin, line("-p -a claude delete skills s --json")...)
		if prev.code != 0 || !strings.Contains(prev.stdout, `"kept"`) || strings.Contains(prev.stdout, `"preview"`) {
			return fmt.Sprintf("preview should be kept: %+v", prev)
		}
		commit := s.exec(bin, line("-p -a claude delete skills s --yes --json")...)
		if !s.has("home/.claude/skills/s") || !s.has("home/"+s.store()+"/s") {
			return fmt.Sprintf("global link or master was removed: %+v", commit)
		}
		if commit.code == 0 && !strings.Contains(commit.stdout, `"kept"`) {
			return fmt.Sprintf("commit neither refused nor kept: %+v", commit)
		}
		// A link in that same global folder pointing to the project's own store still goes.
		delProj := s.exec(bin, line("-p -a claude delete skills p --yes --json")...)
		if delProj.code != 0 || s.has("home/.claude/skills/p") || s.has("proj/"+s.store()+"/p") {
			return fmt.Sprintf("project-owned link in global folder did not go: %+v", delProj)
		}
		if !s.has("home/.claude/skills/s") {
			return "global link s vanished while removing p"
		}
		// Every answer names the command that does delete it.
		var advice string
		for _, args := range []string{"-p -a claude delete skills s", "-p -a claude delete skills s --yes",
			"-p delete skills s --all-agents", "-p delete skills s --all-agents --yes"} {
			r := s.exec(bin, line(args)...)
			_, after, found := strings.Cut(r.stdout+r.stderr, "run `agentbutler ")
			if !found {
				return fmt.Sprintf("%s: no command: %+v", args, r)
			}
			advice, _, _ = strings.Cut(after, "`")
		}
		if r := s.exec(bin, splitShell(advice)...); r.code != 0 || s.has("home/.claude/skills/s") || s.has("home/"+s.store()+"/s") {
			return fmt.Sprintf("as printed, %q: %+v", advice, r)
		}
		return ""
	})
}

// What a project owns goes, also where its skills folder is a link to the global
// one: installed there and then deleted, or linked by hand from .agents/skills.
func TestProjectSkillThroughALinkedFolder(t *testing.T) {
	start := func(t *testing.T) *sandbox {
		s := newSandbox(t, tempBase(t), "g")
		t.Cleanup(s.wipe)
		inProjectDir(s)
		if err := os.MkdirAll(s.at("home/.claude/skills"), 0o755); err != nil {
			t.Fatal(err)
		}
		dirLink(s, s.at("home/.claude/skills"), s.at("proj/.claude/skills"))
		return s
	}
	for _, args := range []string{"-p delete skills s --all-agents --yes", "-p -a claude delete skills s --yes"} {
		t.Run("installed, "+args, func(t *testing.T) {
			s := start(t)
			src := skillAt(s, filepath.Join(s.Root, "src", "s"), "s")
			if r := s.exec(goBin, "-p", "-a", "claude", "add", "skills", "--from", src); r.code != 0 {
				t.Fatalf("not installed: %+v", r)
			}
			if _, err := os.Stat(s.at("home/.claude/skills/s/SKILL.md")); err != nil {
				t.Error("the new link leads nowhere: ", err)
			}
			if r := s.exec(goBin, line(args)...); r.code != 0 || s.has("proj/"+s.store()+"/s") || s.has("home/.claude/skills/s") {
				t.Errorf("not deleted: %+v", r)
			}
		})
	}
	t.Run("a link an older version left broken", func(t *testing.T) {
		s := start(t)
		skillAt(s, s.at("proj/"+s.store()+"/s"), "s")
		dirLink(s, s.at("home/nowhere/s"), s.at("home/.claude/skills/s"))
		if r := s.exec(goBin, line("-p delete skills s --all-agents --yes")...); r.code != 0 || s.has("proj/"+s.store()+"/s") {
			t.Errorf("not deleted: %+v", r)
		}
	})
	printed := func(r result) string {
		_, advice, _ := strings.Cut(r.stdout+r.stderr, "run `agentbutler ")
		advice, _, _ = strings.Cut(advice, "`")
		return advice
	}
	t.Run("asked for a disabled agent", func(t *testing.T) {
		s := start(t)
		master := skillAt(s, s.at("home/"+s.store()+"/s"), "s")
		dirLink(s, master, s.at("home/.cursor/skills/s"))
		dirLink(s, s.at("home/.cursor/skills"), s.at("proj/.cursor/skills"))
		if r := s.exec(goBin, "agents", "disable", "cursor"); r.code != 0 {
			t.Fatalf("not disabled: %+v", r)
		}
		advice := printed(s.exec(goBin, line("-p -a cursor delete skills s --yes")...))
		if r := s.exec(goBin, line(advice)...); r.code != 0 || s.has("home/.cursor/skills/s") {
			t.Errorf("as printed, %q: %+v", advice, r)
		}
	})
	t.Run("a project link to a global master", func(t *testing.T) {
		s := newSandbox(t, tempBase(t), "g")
		t.Cleanup(s.wipe)
		inProjectDir(s)
		dirLink(s, skillAt(s, s.at("home/"+s.store()+"/s"), "s"), s.at("proj/.agents/skills/s"))
		if advice := printed(s.exec(goBin, line("-p -a codex delete skills s --yes")...)); strings.HasPrefix(advice, "-g") {
			t.Errorf("only the link was asked for, not %q", advice)
		}
	})
	t.Run("a global skill, with .agents linked too", func(t *testing.T) {
		s := start(t)
		dirLink(s, skillAt(s, s.at("home/.agents/skills/s"), "s"), s.at("home/.claude/skills/s"))
		dirLink(s, s.at("home/.agents"), s.at("proj/.agents"))
		for _, args := range []string{"-p -a claude delete skills s --yes", "-p delete skills s --all-agents --yes"} {
			if r := s.exec(goBin, line(args)...); !s.has("home/.claude/skills/s") || !s.has("home/.agents/skills/s/SKILL.md") {
				t.Fatalf("%s took it from every project: %+v", args, r)
			}
		}
	})
	t.Run("in .agents/skills", func(t *testing.T) {
		s := start(t)
		dirLink(s, skillAt(s, s.at("proj/.agents/skills/s"), "s"), s.at("home/.claude/skills/s"))
		if r := s.exec(goBin, line("-p delete skills s --all-agents --yes")...); r.code != 0 || s.has("proj/.agents/skills/s") {
			t.Errorf("not deleted: %+v", r)
		}
	})
}
