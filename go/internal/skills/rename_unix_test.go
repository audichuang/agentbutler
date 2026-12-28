//go:build !windows

package skills_test

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/skills"
)

// Ports of the tests of crates/core/src/skills/rename.rs.

func accept(t *testing.T, m skills.Mutation, root string) error {
	t.Helper()
	wantedNew := wanted(fetched(t, "new-skill", "new"))
	wantedNew.SkillPath = "new-skill/SKILL.md"
	_, _, err := m.AcceptRename(skills.Rename{Old: "old-skill", New: "new-skill", Fetched: wantedNew,
		Unchanged: func() error { return nil }, Scan: holders(root)})
	return err
}

// A Referrer only a disabled agent reads keeps the old Master alive.
func TestRenameKeepsADisabledAgentsMaster(t *testing.T) {
	data := t.TempDir()
	t.Setenv("AGHUB_DATA_DIR", data)
	put(t, filepath.Join(data, "agents.json"), `{"disabled":["kiro"]}`)
	m, root := project(t)
	master := filepath.Join(root, ".agentbutler", "old-skill")
	put(t, filepath.Join(master, "SKILL.md"), skillDoc("old-skill", "original"))
	claude := filepath.Join(root, ".claude", "skills", "old-skill")
	kiro := filepath.Join(root, ".kiro", "skills", "old-skill")
	symlink(t, master, claude)
	symlink(t, master, kiro)
	tracked(t, root, "old-skill")

	if err := accept(t, m, root); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(kiro, "SKILL.md")) != skillDoc("old-skill", "original") {
		t.Error("the disabled agent lost its skill")
	}
	if exists(claude) || !exists(filepath.Join(root, ".claude", "skills", "new-skill", "SKILL.md")) {
		t.Error("the managed agent still has the old link, or lacks the new one")
	}
	if entryOf(root, "old-skill").Source != "" || entryOf(root, "new-skill").Source != "owner/repo" {
		t.Error("lock:", entryOf(root, "new-skill"))
	}
}

// A removal that fails half way, after the new skill is in place, undoes the
// install and puts the old skill back.
func TestRenameRollsBackAFailedRemoval(t *testing.T) {
	if os.Geteuid() == 0 {
		return // root ignores the read-only bit
	}
	m, root := project(t)
	copies := []string{
		filepath.Join(root, ".claude", "skills", "old-skill"),
		filepath.Join(root, ".cursor", "skills", "old-skill"),
		// Found by its declared name, not by the folder's: removed, so it has
		// to be in the snapshot too.
		filepath.Join(root, ".claude", "skills", "team", "legacy"),
	}
	for _, dir := range copies {
		put(t, filepath.Join(dir, "SKILL.md"), skillDoc("old-skill", "original"))
	}
	tracked(t, root, "old-skill")
	if err := os.Chmod(copies[1], 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(copies[1], 0o755)

	if err := accept(t, m, root); err == nil {
		t.Fatal("the old copy cannot be removed")
	}
	os.Chmod(copies[1], 0o755)
	for _, dir := range copies {
		if read(t, filepath.Join(dir, "SKILL.md")) != skillDoc("old-skill", "original") {
			t.Error("not restored:", dir)
		}
	}
	for _, left := range []string{".agentbutler/new-skill", ".claude/skills/new-skill", ".cursor/skills/new-skill"} {
		if exists(filepath.Join(root, filepath.FromSlash(left))) {
			t.Error("left behind:", left)
		}
	}
	if entryOf(root, "old-skill").ComputedHash != "old" || entryOf(root, "new-skill").Source != "" {
		t.Error("lock changed")
	}
}

// treeOf is every file and link under root with its content or text. Without the
// folders: the empty ones that an install made for its links stay.
func treeOf(t *testing.T, root string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() == ".git" {
			return cmp.Or(err, filepath.SkipDir)
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		text := ""
		if d.Type()&fs.ModeSymlink != 0 {
			text, err = os.Readlink(path)
		} else {
			text = read(t, path)
		}
		fmt.Fprintf(&out, "%s %q\n", rel, text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// renameWorld is the old skill in every shape a rename meets.
func renameWorld(t *testing.T) (m skills.Mutation, root string, said *strings.Builder) {
	t.Helper()
	data := t.TempDir()
	t.Setenv("AGHUB_DATA_DIR", data)
	put(t, filepath.Join(data, "agents.json"), `{"disabled":["kiro"]}`)
	m, root = project(t)
	said = &strings.Builder{}
	m.Log.W = said
	old := skillDoc("old-skill", "original")
	put(t, filepath.Join(root, ".agentbutler", "old-skill", "SKILL.md"), old)
	symlink(t, "../../.agentbutler/old-skill", filepath.Join(root, ".claude", "skills", "old-skill"))
	symlink(t, "nowhere", filepath.Join(root, ".windsurf", "skills", "old-skill"))
	put(t, filepath.Join(root, ".claude", "skills", "team", "legacy", "SKILL.md"), old)
	// Not the old skill, not ours, or somebody else's.
	put(t, filepath.Join(root, ".cursor", "skills", "old-skill", "SKILL.md"), skillDoc("another", "mine"))
	put(t, filepath.Join(root, ".agents", "skills", "authored", "SKILL.md"), old)
	put(t, filepath.Join(root, ".kiro", "skills", "team", "own", "SKILL.md"), old)
	for _, args := range [][]string{{"init", "-q"}, {"add", "--", ".agents/skills/authored/SKILL.md"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	tracked(t, root, "old-skill")
	return m, root, said
}

func TestRenameTakesTheOldSkillAndNothingElse(t *testing.T) {
	m, root, said := renameWorld(t)
	if err := accept(t, m, root); err != nil {
		t.Fatal(err)
	}
	for path, stays := range map[string]bool{
		".agentbutler/old-skill":            false,
		".claude/skills/old-skill":          false,
		".claude/skills/team/legacy":        false,
		".windsurf/skills/old-skill":        false,
		".cursor/skills/old-skill/SKILL.md": true,
		".agents/skills/authored/SKILL.md":  true,
		".kiro/skills/team/own/SKILL.md":    true,
		".claude/skills/new-skill/SKILL.md": true,
		".agentbutler/new-skill/SKILL.md":   true,
	} {
		if exists(filepath.Join(root, filepath.FromSlash(path))) != stays {
			t.Errorf("%s: stays is to be %v", path, stays)
		}
	}
	if strings.Count(said.String(), "is tracked by git") != 1 {
		t.Error("why the authored copy stays: ", said)
	}
}

// Whatever a rename took is back after a failure, links as they were written.
func TestRenamePutsEverythingBack(t *testing.T) {
	if os.Geteuid() == 0 {
		return // root ignores the read-only bit
	}
	m, root, _ := renameWorld(t)
	before := treeOf(t, root)
	// Nothing can be moved out of it, while the new skill goes in beside it.
	team := filepath.Join(root, ".claude", "skills", "team")
	if err := os.Chmod(team, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(team, 0o755)
	if err := accept(t, m, root); err == nil || !strings.Contains(err.Error(), "Partial removal failure") {
		t.Fatal(err)
	}
	if after := treeOf(t, root); after != before {
		t.Errorf("before\n%s\nafter\n%s", before, after)
	}
}

// The link of an agent that is turned off can lead through one of another agent.
func TestRenameKeepsWhatADisabledAgentReachesThroughALink(t *testing.T) {
	data := t.TempDir()
	t.Setenv("AGHUB_DATA_DIR", data)
	put(t, filepath.Join(data, "agents.json"), `{"disabled":["kiro"]}`)
	m, root := project(t)
	said := &strings.Builder{}
	m.Log.W = said
	master := filepath.Join(root, ".agentbutler", "old-skill")
	put(t, filepath.Join(master, "SKILL.md"), skillDoc("old-skill", "original"))
	claude := filepath.Join(root, ".claude", "skills", "old-skill")
	kiro := filepath.Join(root, ".kiro", "skills", "old-skill")
	symlink(t, master, claude)
	symlink(t, claude, kiro)
	tracked(t, root, "old-skill")
	if err := accept(t, m, root); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said.String(), "was kept, so its agent still has 'old-skill'") {
		t.Error("nothing says that claude still has it: ", said)
	}
	if text, err := os.ReadFile(filepath.Join(kiro, "SKILL.md")); err != nil || string(text) != skillDoc("old-skill", "original") {
		t.Error("the disabled agent lost its skill: ", err)
	}
}

// Agent settings that cannot be read turn nobody off, and are said to be ignored.
func TestRenameSaysThatItIgnoresTheAgentSettings(t *testing.T) {
	m, root, said := renameWorld(t)
	put(t, filepath.Join(os.Getenv("AGHUB_DATA_DIR"), "agents.json"), "{bad")
	if err := accept(t, m, root); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(root, ".kiro", "skills", "team", "own")) || !strings.Contains(said.String(), "ignoring unreadable agent settings") {
		t.Error(said)
	}
}
