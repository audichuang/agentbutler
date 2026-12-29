package skills

// Unit tests ported from crates/core/src/skills/{update,resync,rename,install_fetched}.rs
// and crates/cli/src/commands/apply_update.rs that need unexported parts.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/skill"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
	"github.com/audichuang/agentbutler/go/internal/testhome"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func contentOf(path string) string {
	content, _ := os.ReadFile(path)
	return string(content)
}

func present(path string) bool { _, err := os.Lstat(path); return err == nil }

// scoped is an isolated project scope.
func scoped(t *testing.T) (Mutation, string) {
	t.Helper()
	home := t.TempDir()
	for name, value := range map[string]string{"HOME": home, "USERPROFILE": home,
		"XDG_STATE_HOME": filepath.Join(home, "state"), "AGHUB_DATA_DIR": filepath.Join(home, "data")} {
		t.Setenv(name, value)
	}
	root := t.TempDir()
	return Mutation{Scope: model.WriteScope{ProjectRoot: root}}, root
}

func TestSwapReplacesTheTargetAndSkipsLinks(t *testing.T) {
	m, root := scoped(t)
	source, target := filepath.Join(root, "source"), filepath.Join(root, "missing-parent", "target")
	writeFile(t, filepath.Join(source, "SKILL.md"), "new")
	writeFile(t, filepath.Join(source, "nested", "file.txt"), "nested")
	linked := os.Symlink(filepath.Join(root, "outside"), filepath.Join(source, "link")) == nil
	for _, old := range []bool{false, true} {
		if old {
			writeFile(t, filepath.Join(target, "old.txt"), "old")
		}
		swaps, err := m.prepareSwaps(source, []string{target})
		if err != nil {
			t.Fatal(err)
		}
		if err := swaps[0].commit(); err != nil {
			t.Fatal(err)
		}
		m.cleanup(swaps[0].backupRoot)
		m.cleanup(swaps[0].stageRoot)
		if contentOf(filepath.Join(target, "SKILL.md")) != "new" || !present(filepath.Join(target, "nested", "file.txt")) ||
			present(filepath.Join(target, "old.txt")) || linked && present(filepath.Join(target, "link")) {
			t.Fatal("the target does not hold the source")
		}
	}
}

// installed lays out two targets holding "old" and a source holding "new".
func installedPair(t *testing.T, root string) (source, first, second string) {
	source, first, second = filepath.Join(root, "source"), filepath.Join(root, "first", "skill"), filepath.Join(root, "second", "skill")
	writeFile(t, filepath.Join(source, "SKILL.md"), "new")
	writeFile(t, filepath.Join(first, "SKILL.md"), "old")
	writeFile(t, filepath.Join(second, "SKILL.md"), "old")
	return source, first, second
}

func TestSwapCommitFailureRollsBackAnEarlierSwap(t *testing.T) {
	m, root := scoped(t)
	source, first, second := installedPair(t, root)
	swaps, err := m.prepareSwaps(source, []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	// The second target cannot move into an occupied backup.
	writeFile(t, filepath.Join(swaps[1].backup, "occupied"), "x")
	if err := swaps[0].commit(); err != nil {
		t.Fatal(err)
	}
	if swaps[1].commit() == nil || contentOf(filepath.Join(first, "SKILL.md")) != "new" {
		t.Fatal("the fixture must fail after an earlier swap")
	}
	if failed := m.rollbackSwaps(swaps); failed != "" {
		t.Fatal(failed)
	}
	if contentOf(filepath.Join(first, "SKILL.md")) != "old" || contentOf(filepath.Join(second, "SKILL.md")) != "old" {
		t.Error("not restored")
	}
}

func TestSwapRollbackFailureKeepsAndNamesTheBackup(t *testing.T) {
	m, root := scoped(t)
	source, first, _ := installedPair(t, root)
	swaps, err := m.prepareSwaps(source, []string{first})
	if err != nil {
		t.Fatal(err)
	}
	if err := swaps[0].commit(); err != nil {
		t.Fatal(err)
	}
	backup := swaps[0].backup
	// Every filesystem refuses a NUL, so the rollback itself fails.
	swaps[0].target = "invalid\x00target"
	failed := m.rollbackSwaps(swaps)
	if !strings.Contains(failed, "original retained at "+backup) || contentOf(filepath.Join(backup, "SKILL.md")) != "old" {
		t.Fatalf("%q, backup %q", failed, contentOf(filepath.Join(backup, "SKILL.md")))
	}
}

func TestUpdateLockHash(t *testing.T) {
	m, root := scoped(t)
	err := lock.ModifyGlobal(func(f *lock.GlobalFile) {
		f.Skills["legacy"] = lock.GlobalEntry{Source: "owner/repo", SourceType: "github", SkillFolderHash: "tree-v1"}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.ModifyLocal(root, func(f *lock.LocalFile) {
		f.Skills["legacy"] = lock.LocalEntry{Source: "owner/repo", SourceType: "github", ComputedHash: "old"}
	}); err != nil {
		t.Fatal(err)
	}
	commit := "deadbeefcafef00d"
	if err := updateLockHash("legacy", model.WriteScope{}, "content-v2", "", &commit, nil); err != nil {
		t.Fatal(err)
	}
	g := lock.ReadGlobal().Skills["legacy"]
	// The npx folder hash no longer describes the content.
	if g.ContentHash == nil || *g.ContentHash != "content-v2" || g.SkillFolderHash != "" || g.RefCommit == nil || *g.RefCommit != commit {
		t.Errorf("global %+v", g)
	}
	if err := updateLockHash("legacy", m.Scope, "content-v2", "", &commit, nil); err != nil {
		t.Fatal(err)
	}
	if e := lock.ReadLocal(root).Skills["legacy"]; e.ComputedHash != "content-v2" || e.RefCommit == nil || *e.RefCommit != commit {
		t.Errorf("project %+v", e)
	}
	if err := updateLockHash("absent", m.Scope, "h", "", nil, nil); err == nil || err.Error() != "skill is not in project lock" {
		t.Error(err)
	}
}

// Every refusal carries the code both surfaces publish.
func TestResyncCodes(t *testing.T) {
	code := func(err error) (string, bool) {
		var e *ResyncError
		if !errors.As(err, &e) {
			return "", false
		}
		return e.Code, e.Retryable()
	}
	for _, c := range []struct {
		err       error
		code      string
		retryable bool
	}{
		{lockBusy(&lock.Error{Kind: lock.KindWouldBlock, Msg: "busy"}), "SKILL_MUTATION_LOCK_BUSY", true},
		{lockBusy(os.ErrPermission), "IO_ERROR", false},
		{hashFailed("x"), "SKILL_SYNC_ERROR", false},
		{swapFailed("x"), "SKILL_SYNC_ERROR", false},
		{parseFailed("x"), "SKILL_PARSE_FAILED", false},
	} {
		if got, retryable := code(c.err); got != c.code || retryable != c.retryable {
			t.Errorf("%v: %q %v", c.err, got, retryable)
		}
	}
}

func TestRenameRefusals(t *testing.T) {
	var refused *RenameError
	if err := DistinctNames("old skill", "old-skill"); !errors.As(err, &refused) || refused.Code != CodeRenameTargetExists {
		t.Error("names sharing a directory passed:", err)
	}
	if err := DistinctNames("old-skill", "new-skill"); err != nil {
		t.Error(err)
	}
	if err := TargetExists("newname"); !errors.As(err, &refused) || refused.Code != CodeRenameTargetExists ||
		!strings.Contains(refused.Message, "newname") {
		t.Error(err)
	}
	if msg := RenamedMessage("old", "new"); !strings.Contains(msg, "'old'") || !strings.Contains(msg, "'new'") {
		t.Error(msg)
	}
}

// After the old skill is gone, a rollback restores it, its Referrer as a link,
// and takes out only what the install created.
func TestRenameRestoresTheReferrerAndKeepsWhatItFound(t *testing.T) {
	m, root := scoped(t)
	store, claude := filepath.Join(root, ".agentbutler"), filepath.Join(root, ".claude", "skills")
	old := filepath.Join(store, "old-skill")
	original := "---\nname: old-skill\ndescription: d\n---\n"
	writeFile(t, filepath.Join(old, "SKILL.md"), original)
	link := filepath.Join(claude, "old-skill")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(old, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	fresh := filepath.Join(store, "new-skill")
	writeFile(t, filepath.Join(fresh, "SKILL.md"), "new")
	other := filepath.Join(root, ".other", "skills")
	for _, dir := range []string{claude, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(fresh, filepath.Join(dir, "new-skill")); err != nil {
			t.Fatal(err)
		}
	}
	gone := take([]string{link, old}, allowedRoots([]string{claude}, root), moveAside)
	if len(gone.failed) > 0 || present(link) || present(old) {
		t.Fatal("not removed: ", gone.failed)
	}

	// A Master and a Referrer the install only found stay.
	Rollback("new-skill", m.Scope, []string{claude}, false)
	if present(filepath.Join(claude, "new-skill")) || !present(filepath.Join(other, "new-skill")) ||
		contentOf(filepath.Join(fresh, "SKILL.md")) != "new" {
		t.Error("the rollback took the wrong paths")
	}
	Rollback("new-skill", m.Scope, []string{other}, true)
	gone.putBack(m.Log)
	if present(fresh) || contentOf(filepath.Join(old, "SKILL.md")) != original {
		t.Error("the old Master was not restored")
	}
	if got, err := os.Readlink(link); err != nil || got != old {
		t.Error("the Referrer is not a link again:", got, err)
	}
}

// Rust injects the stray file with a test hook; the check itself is what
// refuses, and the caller's rollback is pinned by TestInstallFetchedRollsBack.
func TestVerifyMasterRefusesOtherContent(t *testing.T) {
	m, root := scoped(t)
	source := filepath.Join(root, "src")
	master := filepath.Join(root, ".agentbutler", "my-skill")
	for _, dir := range []string{source, master} {
		writeFile(t, filepath.Join(dir, "SKILL.md"), "body")
	}
	if err := verifyMaster("my-skill", m.Scope, source); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(master, "stray.txt"), "x")
	if err := verifyMaster("my-skill", m.Scope, source); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatal(err)
	}
}

const oldLock = `{"version":1,"skills":{"old-skill":{"source":"owner/repo","sourceType":"github","ref":"main","skillPath":"s/SKILL.md","computedHash":"old"}}}`

// renameIn renames old-skill of root to new-skill.
func renameIn(t *testing.T, r Remover, root string) error {
	t.Helper()
	write(t, filepath.Join(root, "skills-lock.json"), oldLock)
	source := skill.LockSource{Source: "owner/repo", SourceType: "git", SourceURL: "https://git.example/owner/repo.git"}
	dir := writeSkill(t, filepath.Join(tempDir(t), "new-skill"), "new-skill")
	_, _, err := r.AcceptRename(Rename{Old: "old-skill", New: "new-skill", Unchanged: func() error { return nil },
		Fetched: Fetched{SkillFile: filepath.Join(dir, "SKILL.md"), Source: source, ProjectSource: source, SkillPath: "new-skill/SKILL.md"},
		Scan: func() (out []Holder) {
			off := r.disabled()
			for _, a := range r.LoadAll() {
				if !slices.Contains(off, a.Agent) {
					out = append(out, Holder{Agent: a.Agent, Skills: a.Skills})
				}
			}
			return out
		}})
	return err
}

// Another program replaces the old link after the rename judged it.
func TestRenameLeavesWhatReplacedTheOldLink(t *testing.T) {
	for name, replace := range map[string]func(t *testing.T, at string) string{
		"by another skill": func(t *testing.T, at string) string {
			return filepath.Join(writeSkill(t, at, "other"), "SKILL.md")
		},
		"by a file": func(t *testing.T, at string) string { write(t, at, "mine"); return at },
		"by an edited copy of the old skill": func(t *testing.T, at string) string {
			writeSkill(t, at, "old-skill")
			write(t, filepath.Join(at, "mine.md"), "mine")
			return filepath.Join(at, "mine.md")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, root := project(t)
			held(t, root, "old-skill", "claude")
			at, mine := slot(root, "claude", "old-skill"), ""
			beforeMaster = func(string) {
				if err := os.Remove(at); err != nil {
					t.Fatal(err)
				}
				mine = replace(t, at)
			}
			defer func() { beforeMaster = func(string) {} }()
			err := renameIn(t, r, root)
			t.Log("rename:", err)
			if mine == "" {
				t.Fatal("nothing was replaced")
			}
			if !there(mine) {
				t.Error("deleted without having been judged:", mine)
			}
			if err != nil && (there(slot(root, "claude", "new-skill")) || !there(filepath.Join(root, ".agentbutler", "old-skill"))) {
				t.Error("refused, and something changed")
			}
			if err != nil && strings.Contains(err.Error(), "nothing was changed") {
				t.Error("the undo leaves what is not the install's:", err)
			}
		})
	}
}

// A path that is not UTF-8 is shown with replacement characters, which is the
// name of another folder. Only Linux has such names.
func TestRenameOfAFolderWhoseNameIsNotUTF8(t *testing.T) {
	if runtime.GOOS != "linux" {
		return // no such names elsewhere
	}
	for name, overwrite := range map[string]bool{"as installed": false, "--overwrite-edits": true} {
		t.Run(name, func(t *testing.T) {
			r, root := project(t)
			r.OverwriteEdits = overwrite
			dir := filepath.Join(root, ".claude", "skills")
			raw := writeSkill(t, dir+"/\xff", "old-skill")
			other := dir + "/\uFFFD"
			writeSkill(t, other, "other")
			err := renameIn(t, r, root)
			t.Log("rename:", err)
			if !there(other) {
				t.Error("deleted the other skill")
			}
			if err == nil && there(raw) {
				t.Error("said to be renamed, and the old one is still there")
			}
			if err != nil && (!there(raw) || there(filepath.Join(dir, "new-skill"))) {
				t.Error("refused, and something changed")
			}
		})
	}
}

// A delete meets the same two names.
func TestDeleteOfAFolderWhoseNameIsNotUTF8(t *testing.T) {
	if runtime.GOOS != "linux" {
		return // no such names elsewhere
	}
	for name, request := range map[string]RemovalRequest{"one agent": of(model.Claude), "all": everyone(model.Claude)} {
		t.Run(name, func(t *testing.T) {
			r, root := project(t)
			dir := filepath.Join(root, ".claude", "skills")
			raw := writeSkill(t, dir+"/\xff", "foo")
			other := writeSkill(t, dir+"/\uFFFD", "other")
			request.Name = "foo"
			resp, err := r.Remove(request)
			t.Log("delete:", err)
			if !there(other) || !there(raw) {
				t.Error("deleted a folder nobody named")
			}
			if err == nil && !slices.ContainsFunc(resp.Rows, func(row RemovalRow) bool { return row.Err != nil || len(row.stillReadFrom) > 0 }) {
				t.Errorf("nothing says that it stays: %+v", resp.Rows)
			}
		})
	}
}

// A replacement character in the way to the skills folder is a name like others.
func TestAReplacementCharacterAboveTheSkillsIsNoObstacle(t *testing.T) {
	_, root := project(t)
	root = filepath.Join(root, "a\uFFFDb")
	r := removerFor(root)
	own := writeSkill(t, slot(root, "claude", "old-skill"), "old-skill")
	if err := renameIn(t, r, root); err != nil || there(own) {
		t.Error("rename:", err)
	}
	remove(t, r, "new-skill", everyone(model.Claude))
	if there(slot(root, "claude", "new-skill")) {
		t.Error("delete left it")
	}
}

// A chain of an agent that is off keeps the links it runs through, no others.
func TestRenameTakesTheLinksOutsideADisabledAgentsChain(t *testing.T) {
	testhome.OwnFolders(t)
	r, root := project(t)
	disable(t, model.Kiro)
	held(t, root, "old-skill", "claude", "cursor")
	link(t, slot(root, "claude", "old-skill"), slot(root, "kiro", "old-skill"))
	if err := renameIn(t, r, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(slot(root, "kiro", "old-skill"), "SKILL.md")); err != nil {
		t.Error("the disabled agent's chain is broken:", err)
	}
	if there(slot(root, "cursor", "old-skill")) {
		t.Error("cursor, on which nothing depends, still has the old name")
	}
	if !there(slot(root, "cursor", "new-skill")) {
		t.Error("cursor lacks the new name")
	}
}

// Without the privilege for a symlink createLink makes a junction to its second
// argument: it has to be where the link itself led, not the end of the chain.
func TestPutBackHandsTheLinksOwnTarget(t *testing.T) {
	r, root := project(t)
	held(t, root, "old-skill", "claude")
	claude, kiro, gone := slot(root, "claude", "old-skill"), slot(root, "kiro", "old-skill"), slot(root, "cursor", "old-skill")
	link(t, claude, kiro)
	link(t, filepath.Join(root, "unplugged"), gone)
	plan, _, roots := r.planRename("old-skill")
	took := take(plan.paths, roots, moveAside)
	if len(took.failed) > 0 || len(took.leads) != 3 {
		t.Fatalf("%+v", took)
	}
	for link, want := range map[string]string{kiro: claude, gone: filepath.Join(root, "unplugged")} {
		at := "" // as the plan spells it, on Windows with other separators
		for path := range took.leads {
			if filepath.ToSlash(path) == filepath.ToSlash(link) {
				at = path
			}
		}
		if got := took.hop(at); filepath.ToSlash(got) != filepath.ToSlash(want) {
			t.Errorf("%s: a junction would lead to %s, the link led to %s", link, got, want)
		}
	}
}

// An install makes only links in agents' folders, so its undo takes only links.
func TestRollbackLeavesARealFolder(t *testing.T) {
	r, root := project(t)
	mine := writeSkill(t, slot(root, "claude", "new-skill"), "new-skill")
	Rollback("new-skill", r.Scope, []string{filepath.Dir(mine)}, false)
	if !there(mine) {
		t.Error("deleted a real folder, which an install never makes there")
	}
}
