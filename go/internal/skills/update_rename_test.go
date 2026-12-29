package skills

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

func renameMutation(t *testing.T, root string) Mutation {
	t.Helper()
	return Mutation{
		Scope: model.WriteScope{ProjectRoot: root},
		Log:   output.Log{},
		Probe: func(model.AgentType) {},
	}
}

func TestRenameRefusesOccupiedReferrerAndKeepsForeignLink(t *testing.T) {
	home := tempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	root := tempDir(t)

	master := writeSkill(t, filepath.Join(root, ".agentbutler", "foo"), "foo")
	ext := writeSkill(t, filepath.Join(root, "ext", "bar"), "bar")
	claudeFoo := filepath.Join(root, ".claude", "skills", "foo")
	sharedFoo := filepath.Join(root, ".agents", "skills", "foo")
	sharedBar := filepath.Join(root, ".agents", "skills", "bar")
	link(t, master, claudeFoo)
	link(t, master, sharedFoo)
	link(t, ext, sharedBar)

	marker := filepath.Join(master, "SKILL.md")
	src := filepath.Join(claudeFoo, "SKILL.md")
	current := model.Skill{Name: "foo", SourcePath: &src, CanonicalPath: &marker}
	bar := "bar"
	_, err := renameMutation(t, root).Update(model.Claude, current, Patch{Name: &bar}, func() []PluginRoot { return nil })
	if err == nil || !strings.Contains(err.Error(), "occupied") {
		t.Fatalf("expected occupied error, got %v", err)
	}
	if !isLink(sharedBar) {
		t.Fatalf("foreign symlink %s was deleted", sharedBar)
	}
	got, err := paths.Canonicalize(sharedBar)
	want, errW := paths.Canonicalize(ext)
	if err != nil || errW != nil || !paths.Same(got, want) {
		t.Fatalf("foreign symlink target changed: got %q (%v), want %q (%v)", got, err, want, errW)
	}
	if !paths.IsDir(master) || paths.Exists(filepath.Join(root, ".agentbutler", "bar")) {
		t.Fatalf("master moved unexpectedly")
	}
	for _, kept := range []string{claudeFoo, sharedFoo} {
		if !isLink(kept) {
			t.Errorf("referrer %s was lost", kept)
		}
	}
}

// An empty folder is what a killed run leaves on Windows; Link takes it over.
func TestRenameOntoAnEmptyFolder(t *testing.T) {
	root := tempDir(t)
	master := writeSkill(t, filepath.Join(root, ".agentbutler", "foo"), "foo")
	slot := filepath.Join(root, ".claude", "skills", "foo")
	link(t, master, slot)
	fresh := filepath.Join(root, ".claude", "skills", "bar")
	if err := os.Mkdir(fresh, 0o755); err != nil {
		t.Fatal(err)
	}
	marker, src, bar := filepath.Join(master, "SKILL.md"), filepath.Join(slot, "SKILL.md"), "bar"
	_, err := renameMutation(t, root).Update(model.Claude, model.Skill{Name: "foo", SourcePath: &src, CanonicalPath: &marker},
		Patch{Name: &bar}, func() []PluginRoot { return nil })
	if err != nil || !isLink(fresh) || !paths.Exists(filepath.Join(fresh, "SKILL.md")) {
		t.Fatalf("not renamed: %v", err)
	}
}

func TestRenameRollbackUnlinksOnlyCreatedLinks(t *testing.T) {
	home := tempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	root := tempDir(t)

	master := writeSkill(t, filepath.Join(root, ".agentbutler", "foo"), "foo")
	ext := writeSkill(t, filepath.Join(root, "ext", "bar"), "bar")
	claudeFoo := filepath.Join(root, ".claude", "skills", "foo")
	sharedFoo := filepath.Join(root, ".agents", "skills", "foo")
	claudeBar := filepath.Join(root, ".claude", "skills", "bar")
	sharedBar := filepath.Join(root, ".agents", "skills", "bar")
	link(t, master, claudeFoo)
	link(t, master, sharedFoo)

	// Simulate a foreign link appearing after the pre-check so relink creates
	// claude/bar and then hits occupied on .agents/skills/bar.
	prev := beforeRelink
	beforeRelink = func() { link(t, ext, sharedBar) }
	t.Cleanup(func() { beforeRelink = prev })

	marker := filepath.Join(master, "SKILL.md")
	src := filepath.Join(claudeFoo, "SKILL.md")
	current := model.Skill{Name: "foo", SourcePath: &src, CanonicalPath: &marker}
	bar := "bar"
	if _, err := renameMutation(t, root).Update(model.Claude, current, Patch{Name: &bar}, func() []PluginRoot { return nil }); err == nil || !strings.Contains(err.Error(), "occupied") {
		t.Fatalf("expected occupied error, got %v", err)
	}
	if isLink(claudeBar) {
		t.Errorf("newly created link %s was not rolled back", claudeBar)
	}
	if !isLink(sharedBar) {
		t.Fatalf("foreign symlink %s was deleted during rollback", sharedBar)
	}
	got, err := paths.Canonicalize(sharedBar)
	want, errW := paths.Canonicalize(ext)
	if err != nil || errW != nil || !paths.Same(got, want) {
		t.Fatalf("foreign symlink target changed: got %q (%v), want %q (%v)", got, err, want, errW)
	}
	if !paths.IsDir(master) || paths.Exists(filepath.Join(root, ".agentbutler", "bar")) {
		t.Fatalf("master was not restored")
	}
	for _, kept := range []string{claudeFoo, sharedFoo} {
		if !isLink(kept) {
			t.Errorf("referrer %s was not restored", kept)
		}
	}
}

func TestRenameRollbackOnUnlinkFailureRestoresEverything(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("unix non-root only")
	}
	home := tempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	root := tempDir(t)

	master := writeSkill(t, filepath.Join(root, ".agentbutler", "foo"), "foo")
	claudeFoo := filepath.Join(root, ".claude", "skills", "foo")
	cursorFoo := filepath.Join(root, ".cursor", "skills", "foo")
	link(t, master, claudeFoo)
	link(t, master, cursorFoo)

	// Make whichever agent dir comes second in AgentSkillDirs read-only so the
	// first link is unlinked and the second fails, triggering rollback.
	dirs := AgentSkillDirs(model.WriteScope{ProjectRoot: root})
	var matched []string
	for _, d := range dirs {
		if paths.Same(d, filepath.Dir(claudeFoo)) || paths.Same(d, filepath.Dir(cursorFoo)) {
			matched = append(matched, d)
		}
	}
	if len(matched) < 2 {
		t.Fatalf("expected both agent dirs in %v", agents.All)
	}
	lockedDir := matched[1]
	if err := os.Chmod(lockedDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o755) })

	marker := filepath.Join(master, "SKILL.md")
	src := filepath.Join(claudeFoo, "SKILL.md")
	current := model.Skill{Name: "foo", SourcePath: &src, CanonicalPath: &marker}
	bar := "bar"
	if _, err := renameMutation(t, root).Update(model.Claude, current, Patch{Name: &bar}, func() []PluginRoot { return nil }); err == nil {
		t.Fatal("expected error when referrer dir is read-only")
	}
	if !paths.IsDir(master) || paths.Exists(filepath.Join(root, ".agentbutler", "bar")) {
		t.Fatalf("master was not rolled back")
	}
	for _, kept := range []string{claudeFoo, cursorFoo} {
		target, err := paths.Canonicalize(kept)
		want, _ := paths.Canonicalize(master)
		if !isLink(kept) || err != nil || !paths.Same(target, want) {
			t.Errorf("referrer %s was not restored: link=%v target=%q err=%v", kept, isLink(kept), target, err)
		}
	}
}
