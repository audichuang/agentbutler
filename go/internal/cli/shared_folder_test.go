package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
)

// sharedEnv is a home with claude, codex, cursor and antigravity installed, by
// their folders, and nothing chosen yet.
func sharedEnv(t *testing.T) (home string) {
	t.Helper()
	home, _ = transferEnv(t)
	for _, dir := range []string{".claude", ".codex", ".cursor", ".gemini/antigravity", ".gemini/config"} {
		mkdir(t, filepath.Join(home, filepath.FromSlash(dir)))
	}
	return home
}

// placed are the folders under home that have an entry named foo.
func placed(home string) (out []string) {
	for _, dir := range []string{".agentbutler", ".agents/skills", ".claude/skills", ".codex/skills", ".cursor/skills", ".gemini/config/skills", ".windsurf/skills"} {
		if !gone(filepath.Join(home, filepath.FromSlash(dir), "foo")) {
			out = append(out, dir)
		}
	}
	return out
}

func wants(t *testing.T, when, home string, want ...string) {
	t.Helper()
	if got := placed(home); !slices.Equal(got, want) {
		t.Errorf("%s: foo is in %v, want %v", when, got, want)
	}
}

func does(t *testing.T, args ...string) string {
	t.Helper()
	code, stdout, stderr := runCLI(args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	return stdout + stderr
}

// before0116 is foo as 0.1.15 left it: a link in the folder of each agent.
func before0116(t *testing.T, home string, folders ...string) {
	t.Helper()
	master := masterOf(t, home, "foo")
	for _, dir := range folders {
		symlink(t, master, filepath.Join(home, filepath.FromSlash(dir), "foo"))
	}
}

// Codex and Antigravity each had a link of their own beside .agents/skills, and
// a skill that one of them got was a second copy for the other.
func TestInstallMakesOneLinkForThoseThatShare(t *testing.T) {
	for _, scope := range []string{"-g", "-p"} {
		home := sharedEnv(t)
		root := home
		if scope == "-p" {
			root, _ = os.Getwd()
		}
		source := skillAt(t, filepath.Join(filepath.Dir(home), "src", "foo"), "foo", "One")
		does(t, scope, "-a", "codex,antigravity,claude", "add", "skills", "--from", source)
		wants(t, scope, root, ".agentbutler", ".agents/skills", ".claude/skills")
		for _, agent := range []string{"codex", "antigravity", "claude"} {
			if out := does(t, scope, "-a", agent, "get", "skills", "--json"); strings.Count(out, `"name": "foo"`) != 1 {
				t.Errorf("%s %s sees foo other than once: %s", scope, agent, out)
			}
		}
	}
}

func TestLinksOf0115GoWithTheirAgent(t *testing.T) {
	t.Run("one agent", func(t *testing.T) {
		home := sharedEnv(t)
		before0116(t, home, ".codex/skills", ".gemini/config/skills", ".claude/skills")
		does(t, "-g", "-a", "codex", "delete", "skills", "foo", "--yes")
		wants(t, "codex alone", home, ".agentbutler", ".claude/skills", ".gemini/config/skills")
	})
	t.Run("the group", func(t *testing.T) {
		home := sharedEnv(t)
		before0116(t, home, ".codex/skills", ".agents/skills", ".claude/skills")
		does(t, "-g", "-a", "codex,cursor,antigravity", "delete", "skills", "foo", "--yes")
		wants(t, "those that share", home, ".agentbutler", ".claude/skills")
	})
	t.Run("the last", func(t *testing.T) {
		home := sharedEnv(t)
		before0116(t, home, ".codex/skills")
		does(t, "-g", "-a", "codex", "delete", "skills", "foo", "--yes")
		wants(t, "the only holder", home)
	})
	t.Run("repair", func(t *testing.T) {
		home := sharedEnv(t)
		before0116(t, home, ".codex/skills", ".gemini/config/skills", ".claude/skills")
		does(t, "-g", "repair", "foo", "--yes")
		wants(t, "repair", home, ".agentbutler", ".agents/skills", ".claude/skills")
	})
}

// A folder that is no link of ours stays, whoever is asked about.
func TestARealFolderInAFormerSlotIsKeptByRepair(t *testing.T) {
	home := sharedEnv(t)
	masterOf(t, home, "foo")
	mine := skillAt(t, filepath.Join(home, ".codex", "skills", "foo"), "foo", "Edited by hand")
	was := read(filepath.Join(mine, "SKILL.md"))
	runCLI("-g", "repair", "foo", "--yes")
	if got := read(filepath.Join(mine, "SKILL.md")); got != was {
		t.Errorf("the folder of the user is now %q", got)
	}
}

// The refusal names who else would lose the skill: the agents that are here, not
// all that read the folder. What it says to do then works.
func TestTheRefusalNamesTheInstalledAgents(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".agents/skills", ".claude/skills")
	code, stdout, stderr := runCLI("-g", "-a", "codex", "delete", "skills", "foo", "--yes")
	if out := stdout + stderr; code == 0 || !strings.Contains(out, "agents not in this request: cursor, antigravity.") {
		t.Fatalf("exit %d: %s", code, out)
	}
	wants(t, "refused", home, ".agentbutler", ".agents/skills", ".claude/skills")
	does(t, "-g", "-a", "codex,cursor,antigravity", "delete", "skills", "foo", "--yes")
	wants(t, "all that are here", home, ".agentbutler", ".claude/skills")

	// Who turned an agent on wants it kept, installed or not.
	symlink(t, filepath.Join(home, ".agentbutler", "foo"), filepath.Join(home, ".agents", "skills", "foo"))
	turnOff(t)
	if code, _, _ := runCLI("-g", "-a", "codex,cursor,antigravity", "delete", "skills", "foo", "--yes"); code == 0 {
		t.Error("the agents turned on lost the skill")
	}
}

// The preview said the Master stays, as agents that only read the shared folder
// counted as holding it, and the run then deleted it.
func TestTheLastDeleteShowsTheMaster(t *testing.T) {
	for _, chosen := range []bool{false, true} {
		home := sharedEnv(t)
		before0116(t, home, ".agents/skills", ".claude/skills")
		if chosen {
			turnOff(t, slices.DeleteFunc(slices.Clone(model.AllAgents), func(a model.AgentType) bool { return a == model.Codex || a == model.Claude })...)
		}
		agents := map[bool]string{false: "codex,cursor,antigravity,claude", true: "codex,claude"}[chosen]
		out := does(t, "-g", "-a", agents, "delete", "skills", "foo")
		// Windows prints the long form of the path, so its end is compared.
		if master := filepath.Join(".agentbutler", "foo"); !strings.Contains(out, master) || strings.Contains(out, "kept") {
			t.Errorf("chosen %v: the preview: %s", chosen, out)
		}
		does(t, "-g", "-a", agents, "delete", "skills", "foo", "--yes")
		wants(t, "all holders", home)
	}
}

// The shared link hid Cursor's own folder from the preview, and it was deleted
// once that link had gone.
func TestAFolderTheSharedLinkHidStays(t *testing.T) {
	for _, agents := range []string{"codex,cursor,antigravity", "cursor,antigravity,codex"} {
		for _, others := range [][]string{nil, {".claude/skills"}} {
			home := sharedEnv(t)
			before0116(t, home, append([]string{".agents/skills"}, others...)...)
			mine := skillAt(t, filepath.Join(home, ".cursor", "skills", "foo"), "foo", "Edited by hand")
			_, preview, _ := runCLI("-g", "-a", agents, "delete", "skills", "foo", "--dry-run", "--json")
			code, stdout, stderr := runCLI("-g", "-a", agents, "delete", "skills", "foo", "--yes")
			if code != 0 || strings.Contains(preview, `"ok":false`) || others == nil && strings.Contains(stdout, "Master listed above") {
				t.Errorf("%s %v: exit %d: %s%s\npreview: %s", agents, others, code, stdout, stderr, preview)
			}
			if gone(mine) || !strings.Contains(read(filepath.Join(mine, "SKILL.md")), "Edited by hand") {
				t.Fatalf("%s %v: the folder went: %s%s", agents, others, stdout, stderr)
			}
			if out := stdout + stderr; !strings.Contains(out, mine) {
				t.Errorf("%s %v: nothing names the folder: %s", agents, others, out)
			}
			// The rest of what was asked for went.
			wants(t, agents, home, append(append([]string{}, map[bool][]string{true: {".agentbutler"}}[others != nil]...), append(slices.Clone(others), ".cursor/skills")...)...)
		}
	}
}

func TestARefusedDeleteDoesNotSayDeleteAgain(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".agents/skills")
	skillAt(t, filepath.Join(home, ".cursor", "skills", "foo"), "foo", "Edited by hand")
	_, stdout, stderr := runCLI("-g", "-a", "cursor", "delete", "skills", "foo", "--dry-run")
	if out := stdout + stderr; !strings.Contains(out, "was NOT removed") || strings.Contains(out, "delete 'foo' again") {
		t.Error(out)
	}
}

// With a real folder in the shared slot both copies go, and none is said to stay.
func TestARealSharedFolderGoesWithTheAgentsOwn(t *testing.T) {
	home := sharedEnv(t)
	shared := skillAt(t, filepath.Join(home, ".agents", "skills", "foo"), "foo", "one")
	own := skillAt(t, filepath.Join(home, ".cursor", "skills", "foo"), "foo", "two")
	_, preview, _ := runCLI("-g", "-a", "cursor,codex,antigravity", "delete", "skills", "foo", "--dry-run")
	code, stdout, stderr := runCLI("-g", "-a", "cursor,codex,antigravity", "delete", "skills", "foo", "--yes")
	if code != 0 || !gone(shared) || !gone(own) || strings.Contains(stdout+stderr, "kept") || !strings.Contains(preview, own) {
		t.Errorf("exit %d: %s%s\npreview: %s", code, stdout, stderr, preview)
	}
}

func TestReconcileKeepsAFolderTheSharedLinkHid(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".agents/skills", ".claude/skills")
	mine := skillAt(t, filepath.Join(home, ".cursor", "skills", "foo"), "foo", "Edited by hand")
	code, stdout, stderr := runCLI("-g", "reconcile", "skill", "--from-agent", "claude", "--name", "foo", "--remove", "claude,codex,cursor,antigravity", "--yes")
	if code != 0 || gone(mine) || !strings.Contains(stdout+stderr, mine) {
		t.Errorf("exit %d: %s%s", code, stdout, stderr)
	}
	wants(t, "after reconcile", home, ".cursor/skills")
}

func TestAFormerFolderLinkedToTheStoreIsGuarded(t *testing.T) {
	home := sharedEnv(t)
	master := masterOf(t, home, "foo")
	symlink(t, filepath.Dir(master), filepath.Join(home, ".codex", "skills"))
	if code, stdout, stderr := runCLI("-g", "-a", "codex", "delete", "skills", "foo", "--yes"); code == 0 || gone(master) {
		t.Errorf("exit %d: %s%s", code, stdout, stderr)
	}
}

// Cursor would go over to the other text in its own folder.
func TestAnAgentIsNotSwitchedToItsOwnCopy(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".agents/skills", ".gemini/config/skills")
	skillAt(t, filepath.Join(home, ".cursor", "skills", "foo"), "foo", "Other text")
	code, stdout, stderr := runCLI("-g", "-a", "codex", "delete", "skills", "foo", "--yes")
	if out := stdout + stderr; code == 0 || !strings.Contains(out, "cursor") {
		t.Errorf("exit %d: %s", code, out)
	}
	wants(t, "cursor reads it", home, ".agentbutler", ".agents/skills", ".cursor/skills", ".gemini/config/skills")
}

func TestRepairGivesNothingOfADisabledAgentAway(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".codex/skills")
	turnOff(t, model.Codex)
	does(t, "-g", "repair", "foo", "--yes")
	wants(t, "codex is off", home, ".agentbutler", ".codex/skills")
}

// An absolute link still leads to the first project once that is copied.
func TestRepairedProjectLinksAreRelative(t *testing.T) {
	sharedEnv(t)
	root, _ := os.Getwd()
	before0116(t, root, ".codex/skills", ".claude/skills")
	does(t, "-p", "repair", "foo", "--yes")
	wants(t, "repaired", root, ".agentbutler", ".agents/skills", ".claude/skills")
	link := filepath.Join(root, ".agents", "skills", "foo")
	if to, err := os.Readlink(link); runtime.GOOS != "windows" && (err != nil || filepath.IsAbs(to)) {
		t.Errorf("the link stores %q %v", to, err)
	}
	if _, err := os.Stat(filepath.Join(link, "SKILL.md")); err != nil {
		t.Error(err)
	}
}

func TestALinkOf0115CountsAsInstalled(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".codex/skills", ".cursor/skills", ".claude/skills")
	does(t, "-g", "-a", "codex", "add", "skills", "--from", filepath.Join(home, ".agentbutler", "foo"))
	does(t, "-g", "reconcile", "skill", "--from-agent", "claude", "--name", "foo", "--add", "codex", "--yes")
	wants(t, "added again", home, ".agentbutler", ".claude/skills", ".codex/skills", ".cursor/skills")
	does(t, "-g", "reconcile", "skill", "--from-agent", "codex", "--name", "foo", "--remove", "cursor", "--yes")
	wants(t, "cursor's own link", home, ".agentbutler", ".claude/skills", ".codex/skills")
}

// Copilot as an editor's extension leaves nothing this can find it by.
func TestDeleteSaysWhoCannotBeSeen(t *testing.T) {
	home := sharedEnv(t)
	before0116(t, home, ".agents/skills", ".claude/skills")
	for _, more := range [][]string{nil, {"--yes"}} {
		out := does(t, append([]string{"-g", "-a", "codex,cursor,antigravity", "delete", "skills", "foo"}, more...)...)
		if !strings.Contains(out, "was not found on this machine loses 'foo' too") {
			t.Errorf("%v: %s", more, out)
		}
	}
}

// "-a all" linked every agent there is, on a machine with four.
func TestAllAgentsAreTheInstalledOnesUntilChosen(t *testing.T) {
	sharedEnv(t)
	c := &Context{Agents: model.AgentSelection{All: true}}
	global := model.WriteScope{}
	want := list(model.Claude, model.Codex, model.Cursor, model.Antigravity)
	if got := syncTargets(c, global); !slices.Equal(got, want) {
		t.Errorf("nothing chosen: %v, want %v", got, want)
	}
	turnOff(t, model.Codex)
	got := syncTargets(c, global)
	if slices.Contains(got, model.Codex) || !slices.Contains(got, model.Windsurf) {
		t.Errorf("only codex turned off: %v", got)
	}
}
