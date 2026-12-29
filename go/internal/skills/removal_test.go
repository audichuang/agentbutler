package skills

// Ports of the unit tests of removal.rs and prune.rs, project scope unless the
// global lock is the point.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/testhome"
)

// isolate points every home the removal reads at temp dirs.
func isolate(t *testing.T) string {
	t.Helper()
	home := tempDir(t)
	for _, key := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(key, home)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("AGHUB_DATA_DIR", filepath.Join(home, "app"))
	for _, key := range []string{"XDG_CONFIG_HOME", "OPENCODE_CONFIG", "OPENCODE_CONFIG_DIR", "HERMES_HOME"} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	// Every agent is managed, whichever this machine has installed.
	write(t, filepath.Join(home, "app", "agents.json"), `{"disabled":[]}`)
	return home
}

func projectRemover(t *testing.T) (Remover, string) {
	t.Helper()
	isolate(t)
	root := tempDir(t)
	return Remover{Mutation: Mutation{Scope: model.WriteScope{ProjectRoot: root}, Probe: func(model.AgentType) {},
		Load: func(agent model.AgentType) ([]model.Skill, error) {
			return ReadDirs(agents.Get(agent).SkillReadPaths(root, model.ProjectOnly))
		}}}, root
}

// referred is a skill as claude discovers it through a link to master.
func referred(t *testing.T, master, dir string) model.Skill {
	t.Helper()
	at := filepath.Join(dir, "foo")
	link(t, master, at)
	source, canonical := filepath.Join(at, "SKILL.md"), filepath.Join(master, "SKILL.md")
	return model.Skill{Name: "foo", SourcePath: &source, CanonicalPath: &canonical}
}

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

func TestContainment(t *testing.T) {
	root, outside := tempDir(t), tempDir(t)
	sub := writeSkill(t, filepath.Join(root, "skills", "a"), "a")
	if !containedIn(sub, []string{root}, true) {
		t.Error("a dir inside the root is contained")
	}
	if containedIn(root, []string{root}, true) {
		t.Error("the root itself is not strictly contained")
	}
	writeSkill(t, filepath.Join(outside, "evil"), "evil")
	link(t, filepath.Join(outside, "evil"), filepath.Join(root, "evil"))
	if containedIn(filepath.Join(root, "evil"), []string{root}, false) {
		t.Error("a link escaping the root must be refused")
	}
	alias := filepath.Join(tempDir(t), "alias")
	link(t, root, alias)
	if !containedIn(filepath.Join(alias, "skills", "a"), []string{alias}, false) {
		t.Error("a target under a linked root is contained")
	}
}

func TestPlanUnlinksOnlyTheTargetedSkill(t *testing.T) {
	r, root := projectRemover(t)
	master := writeSkill(t, filepath.Join(root, ".agents", "skills", "foo"), "foo")
	claude := filepath.Join(root, ".claude", "skills")
	skill := referred(t, master, claude)
	stray := filepath.Join(claude, "other")
	gone := filepath.Join(root, "nowhere")
	writeSkill(t, gone, "x")
	link(t, gone, stray)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	plan := r.plan(skill, []string{claude}, []string{claude}, false, nil)
	if has(plan.paths, stray) || !has(plan.paths, filepath.Join(claude, "foo")) {
		t.Errorf("planned %v", plan.paths)
	}
}

func TestPlanNeverSchedulesAnOutOfTreeMaster(t *testing.T) {
	r, root := projectRemover(t)
	master := writeSkill(t, filepath.Join(root, "outside", "foo"), "foo")
	claude := filepath.Join(root, ".claude", "skills")
	plan := r.plan(referred(t, master, claude), nil, []string{claude}, true, nil)
	if !has(plan.paths, filepath.Join(claude, "foo")) || has(plan.paths, master) || !has(plan.skipped, master) {
		t.Errorf("paths %v, skipped %v", plan.paths, plan.skipped)
	}
}

// A referrer that cannot be inspected keeps the Master rather than counting as
// no referrer.
func TestPlanKeepsTheMasterWhenAReferrerCannotBeInspected(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Parity "a holder's link through a file" holds both builds to it there.
		t.Skip("a path through a file is only \"not found\" on Windows")
	}
	r, root := projectRemover(t)
	master := writeSkill(t, filepath.Join(root, ".agents", "skills", "foo"), "foo")
	claude, cursor := filepath.Join(root, ".claude", "skills"), filepath.Join(root, ".cursor", "skills")
	skill := referred(t, master, claude)
	write(t, filepath.Join(root, "file"), "x")
	link(t, filepath.Join(root, "file", "foo"), filepath.Join(cursor, "other"))
	dirs := []string{claude, cursor}

	plan := r.plan(skill, nil, dirs, true, nil)
	if has(plan.paths, master) || !has(plan.skipped, master) {
		t.Errorf("paths %v, skipped %v", plan.paths, plan.skipped)
	}
	if err := os.Remove(filepath.Join(claude, "foo")); err != nil {
		t.Fatal(err)
	}
	if orphan := r.plan(skill, nil, dirs, true, nil); len(orphan.paths) != 0 || !orphan.masterKept {
		t.Errorf("an unlinked Master behind an inspection error is kept: %+v", orphan)
	}
}

func TestExternalReferrerIsFoundByWhatItPointsAt(t *testing.T) {
	root := tempDir(t)
	master := filepath.Join(root, ".agents", "skills", "demo")
	write(t, filepath.Join(master, "SKILL.md"), "\xff")
	peer := filepath.Join(root, ".gemini", "skills")
	referrer := filepath.Join(peer, "team", "legacy")
	link(t, master, referrer)
	got, ok := (*Reads)(nil).externalReferrer(master, []string{peer}, "demo", func(string) bool { return false }, nil)
	if !ok || !paths.Same(got, referrer) {
		t.Errorf("got %q, %t", got, ok)
	}
}

func TestExecuteRemoval(t *testing.T) {
	root := tempDir(t)
	first := writeSkill(t, filepath.Join(root, "first"), "first")
	removed, skipped, failed := executeRemoval([]string{root}, []string{root})
	if len(removed) != 0 || len(failed) != 0 || len(skipped) != 1 || !there(first) {
		t.Errorf("the root itself: removed %v, skipped %v, failed %v", removed, skipped, failed)
	}
	removed, skipped, failed = executeRemoval([]string{first}, []string{tempDir(t)})
	if len(removed) != 0 || len(failed) != 0 || len(skipped) != 1 || !there(first) {
		t.Errorf("outside the roots: removed %v, skipped %v, failed %v", removed, skipped, failed)
	}
	target := writeSkill(t, filepath.Join(root, "target"), "target")
	link(t, target, filepath.Join(root, "link"))
	removed, _, failed = executeRemoval([]string{filepath.Join(root, "link")}, []string{root})
	if len(removed) != 1 || len(failed) != 0 || there(filepath.Join(root, "link")) || !there(filepath.Join(target, "SKILL.md")) {
		t.Errorf("a link is unlinked, not followed: removed %v, failed %v", removed, failed)
	}
}

func TestExecuteRemovalContinuesAfterAFailure(t *testing.T) {
	root := tempDir(t)
	first, second := writeSkill(t, filepath.Join(root, "a"), "a"), writeSkill(t, filepath.Join(root, "c"), "c")
	blocked := writeSkill(t, filepath.Join(root, "blocked", "b"), "b")
	testhome.Restrict(t, filepath.Join(root, "blocked"), 0o500)
	removed, _, failed := executeRemoval([]string{first, blocked, second}, []string{root})
	if len(removed) != 2 || len(failed) != 1 || there(first) || there(second) || !there(blocked) {
		t.Errorf("removed %v, failed %v", removed, failed)
	}
}

// The forked directory holds the only copy of its bytes, so the refusal has to
// land before anything is removed.
func TestSettleRefusesAForkedCopyBeforeDeleting(t *testing.T) {
	r, root := projectRemover(t)
	writeSkill(t, filepath.Join(root, ".agentbutler", "forked"), "forked")
	forked := filepath.Join(root, ".agents", "skills", "forked")
	write(t, filepath.Join(forked, "SKILL.md"), "bytes only here")
	_, err := r.settle(removalPlan{paths: []string{forked}}, verdict{kind: verdictRemoved}, true, false, model.Claude,
		[]string{root}, "forked")
	if err == nil || !there(filepath.Join(forked, "SKILL.md")) {
		t.Fatal("a forked copy must refuse the commit:", err)
	}
}

// Two copies of one skill: a delete for all takes both, one by path only the named one.
func TestForkedCopies(t *testing.T) {
	fork := func(t *testing.T, stored string) (Remover, string, string, string) {
		r, root := project(t)
		master := writeSkill(t, filepath.Join(root, ".agentbutler", "s"), stored)
		link(t, master, slot(root, "claude", "s"))
		return r, master, writeSkill(t, slot(root, "agents", "s"), "s"), slot(root, "claude", "s")
	}
	t.Run("a part of the agents", func(t *testing.T) {
		r, master, copied, _ := fork(t, "s")
		all, _ := r.holders("s", nil)
		for _, request := range []RemovalRequest{of(model.Claude), {Agents: all, KeepsMaster: true}} {
			request.Name = "s"
			if _, err := r.Remove(request); err == nil || !strings.Contains(err.Error(), "a forked copy at") || !there(master) || !there(copied) {
				t.Errorf("%+v: %v", request, err)
			}
		}
	})
	t.Run("by the path of the link", func(t *testing.T) {
		// It is the last link of the store's copy, which would go along.
		r, master, _, linked := fork(t, "s")
		if _, err := r.RemoveAt(linked, of(model.Claude)); err == nil || !there(master) || !there(linked) {
			t.Error(err)
		}
	})
	t.Run("a copy that comes while it deletes", func(t *testing.T) {
		// Both begin without a fork: a backup is put back into the store, a link becomes a folder.
		for name, change := range map[string]func(root string) string{
			"in the store": func(root string) string { return writeSkill(t, filepath.Join(root, ".agentbutler", "s"), "s") },
			"in the shared folder": func(root string) string {
				if err := os.Remove(slot(root, "agents", "s")); err != nil {
					t.Fatal(err)
				}
				return writeSkill(t, slot(root, "agents", "s"), "s")
			},
		} {
			r, root := project(t)
			if name == "in the store" {
				writeSkill(t, slot(root, "agents", "s"), "s")
			} else {
				held(t, root, "s", "claude", "agents")
			}
			added := ""
			beforeCommit = func() { added = change(root) }
			t.Cleanup(func() { beforeCommit = func() {} })
			_, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Cline}, AllAgents: true})
			if err == nil || !strings.Contains(err.Error(), "was not there before") || !there(added) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
	t.Run("a third folder of that name in the store", func(t *testing.T) {
		r, master, copied, _ := fork(t, "other")
		old := writeSkill(t, filepath.Join(filepath.Dir(master), "old"), "s")
		preview := remove(t, r, "s", dry(everyone(model.Codex, model.Cursor)))
		remove(t, r, "s", everyone(model.Codex, model.Cursor))
		if there(copied) || !there(old) || !there(master) || slices.Contains(union(preview.Rows), old) {
			t.Errorf("%v", union(preview.Rows))
		}
	})
	t.Run("a disabled agent links the shared copy", func(t *testing.T) {
		r, master, copied, linked := fork(t, "s")
		if err := os.Remove(linked); err != nil {
			t.Fatal(err)
		}
		link(t, copied, linked)
		link(t, filepath.Dir(linked), filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(linked))), ".cursor", "skills"))
		disable(t, "claude")
		if _, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Codex}, AllAgents: true}); err == nil ||
			!there(linked) || !there(copied) || !there(master) {
			t.Error(err)
		}
	})
	t.Run("a copy that cannot go", func(t *testing.T) {
		r, _, copied, _ := fork(t, "s")
		testhome.Restrict(t, filepath.Dir(copied), 0o500)
		resp, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude, model.Codex}, AllAgents: true})
		if err != nil || !there(copied) || slices.ContainsFunc(resp.Rows, func(row RemovalRow) bool { return row.outcome == removalRemoved }) {
			t.Errorf("%+v %v", resp, err)
		}
	})
	t.Run("one copy cannot go and reads through the other", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("links a file")
		}
		r, master, copied, _ := fork(t, "s")
		marker := filepath.Join(copied, "SKILL.md")
		write(t, filepath.Join(copied, "local.txt"), "mine")
		if err := errors.Join(os.Remove(marker), os.Symlink(filepath.Join(master, "SKILL.md"), marker)); err != nil {
			t.Fatal(err)
		}
		testhome.Restrict(t, filepath.Dir(copied), 0o500)
		resp, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude, model.Codex}, AllAgents: true})
		if err != nil || !there(copied) || slices.ContainsFunc(resp.Rows, func(row RemovalRow) bool { return row.outcome == removalRemoved }) {
			t.Errorf("%+v %v", resp, err)
		}
	})
	t.Run("two of one name in a folder", func(t *testing.T) {
		r, root := project(t)
		held(t, root, "foo", "claude")
		// The agent loads one of the two, by the order of the file system: here the link.
		linked, err := r.Load(model.Claude)
		if err != nil {
			t.Fatal(err)
		}
		r.Over, r.Load = nil, func(model.AgentType) ([]model.Skill, error) { return linked, nil }
		other := writeSkill(t, slot(root, "claude", filepath.Join("alpha", "foo")), "foo")
		if _, err := r.RemoveAt(other, of(model.Claude)); err == nil || !there(other) {
			t.Error("it is not said which one goes:", err)
		}
	})
	t.Run("a project whose Claude folder is the global one", func(t *testing.T) {
		r, _, copied, linked := fork(t, "s")
		dir := filepath.Dir(linked)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		global := writeSkill(t, filepath.Join(paths.Home(), ".claude", "skills", "s"), "s")
		link(t, filepath.Dir(global), dir)
		_, two := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Codex}, AllAgents: true})
		if err := os.RemoveAll(copied); err != nil {
			t.Fatal(err)
		}
		_, one := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude}, AllAgents: true})
		if !there(global) {
			t.Errorf("the global skill is gone: %v, %v", two, one)
		}
	})
	t.Run("a project inside a global folder", func(t *testing.T) {
		isolate(t)
		root := filepath.Join(paths.Home(), ".agents", "skills", "mine")
		dir := writeSkill(t, slot(root, "claude", "s"), "s")
		if resp := remove(t, removerFor(root), "s", of(model.Claude)); there(dir) {
			t.Errorf("%+v", resp)
		}
	})
	t.Run("a project whose shared folder is the global one", func(t *testing.T) {
		for _, below := range []string{"", "team"} {
			r, root := project(t)
			global := writeSkill(t, filepath.Join(paths.Home(), ".agents", "skills", below, "s"), "s")
			link(t, filepath.Dir(global), filepath.Join(root, ".agents", "skills"))
			writeSkill(t, filepath.Join(root, ".agentbutler", "s"), "s")
			at := slot(root, "agents", "s")
			_, byPath := r.RemoveAt(at, of(r.readersOutside(filepath.Dir(at), nil, true)...))
			_, byName := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Codex}, AllAgents: true})
			if !there(global) {
				t.Errorf("%q: the global skill is gone: %v, %v", below, byPath, byName)
			}
		}
	})
	t.Run("every agent", func(t *testing.T) {
		r, master, copied, linked := fork(t, "s")
		resp := remove(t, r, "s", everyone(model.Cline))
		if there(copied) || there(master) || there(linked) || len(resp.Rows[0].paths) != 3 {
			t.Errorf("%+v", resp)
		}
	})
	t.Run("the store has another skill there", func(t *testing.T) {
		r, master, copied, linked := fork(t, "other")
		resp := remove(t, r, "s", everyone(model.Cline))
		if there(copied) || !there(master) || !there(linked) || !slices.Contains(resp.Others(), master) {
			t.Errorf("%+v", resp)
		}
	})
	t.Run("by path", func(t *testing.T) {
		r, master, copied, linked := fork(t, "s")
		resp, err := r.RemoveAt(copied, of(r.readersOutside(filepath.Dir(copied), nil, true)...))
		if err != nil || resp.Rows[0].outcome != removalRemoved || there(copied) || !there(master) || !there(linked) {
			t.Errorf("%+v %v", resp, err)
		}
	})
}

func TestProjectDeleteKeepsGlobalLink(t *testing.T) {
	r, root := project(t)
	globalMaster := writeSkill(t, filepath.Join(paths.Home(), ".agentbutler", "s"), "s")
	globalClaude := filepath.Join(paths.Home(), ".claude", "skills")
	globalLink := filepath.Join(globalClaude, "s")
	link(t, globalMaster, globalLink)
	link(t, globalClaude, filepath.Join(root, ".claude", "skills"))

	// Single-agent (sole holder -> exhaustive): preview is kept with empty paths,
	// commit refuses, and the global link and master stay untouched.
	dryOne, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude}, DryRun: true})
	if err != nil || dryOne.Rows[0].outcome != removalKept || len(dryOne.Rows[0].paths) != 0 {
		t.Fatalf("dry single-agent: %+v %v", dryOne, err)
	}
	if _, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude}}); wireCode(err) != model.CodeUnsupportedOperation || !isLink(globalLink) || !there(globalMaster) {
		t.Fatalf("single-agent commit must refuse and keep global link: err=%v link=%v", err, isLink(globalLink))
	}

	// Single-agent when another agent also holds s (non-exhaustive): both preview
	// and commit answer kept with empty paths.
	projCodex := filepath.Join(root, ".codex", "skills", "s")
	link(t, globalMaster, projCodex)
	for _, dryRun := range []bool{true, false} {
		resp, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude}, DryRun: dryRun})
		if err != nil || resp.Rows[0].outcome != removalKept || len(resp.Rows[0].paths) != 0 {
			t.Fatalf("non-exhaustive dry=%t: %+v %v", dryRun, resp, err)
		}
		if !isLink(globalLink) || !there(globalMaster) {
			t.Fatalf("non-exhaustive dry=%t: global link or master was removed", dryRun)
		}
	}
	if err := os.Remove(projCodex); err != nil {
		t.Fatal(err)
	}

	// --all-agents preview stays kept with empty paths, and commit refuses.
	dryAll, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude}, AllAgents: true, DryRun: true})
	if err != nil || dryAll.Rows[0].outcome != removalKept || len(dryAll.Rows[0].paths) != 0 {
		t.Fatalf("dry all-agents: %+v %v", dryAll, err)
	}
	if _, err := r.Remove(RemovalRequest{Name: "s", Agents: []model.AgentType{model.Claude}, AllAgents: true}); err == nil || !isLink(globalLink) || !there(globalMaster) {
		t.Fatalf("all-agents commit must refuse and keep global link: err=%v link=%v", err, isLink(globalLink))
	}

	// A link in that same global folder that points to the project's own
	// .agentbutler still goes (both preview and commit).
	projMaster := writeSkill(t, filepath.Join(root, ".agentbutler", "p"), "p")
	projLink := filepath.Join(globalClaude, "p")
	link(t, projMaster, projLink)

	dryProj, err := r.Remove(RemovalRequest{Name: "p", Agents: []model.AgentType{model.Claude}, DryRun: true})
	if err != nil || dryProj.Rows[0].outcome != removalPreview || len(dryProj.Rows[0].paths) != 2 {
		t.Fatalf("project-master dry run: %+v %v", dryProj, err)
	}
	doneProj, err := r.Remove(RemovalRequest{Name: "p", Agents: []model.AgentType{model.Claude}})
	if err != nil || doneProj.Rows[0].outcome != removalRemoved || isLink(projLink) || there(projMaster) {
		t.Fatalf("project-master commit: %+v %v link=%v master=%v", doneProj, err, isLink(projLink), there(projMaster))
	}
	if !isLink(globalLink) || !there(globalMaster) {
		t.Fatalf("global skill was disturbed when removing project-owned link")
	}
}

func TestSettleReportsASkippedPathAsPartial(t *testing.T) {
	r, root := projectRemover(t)
	dir := writeSkill(t, filepath.Join(root, "skills", "skipped"), "skipped")
	out, err := r.settle(removalPlan{paths: []string{dir}}, verdict{kind: verdictRemoved}, true, false, model.Claude,
		[]string{tempDir(t)}, "skipped")
	if err != nil || out.verdict.kind != verdictPartial || !out.executed || len(out.plan.paths) != 0 ||
		!has(out.plan.skipped, dir) || !there(dir) {
		t.Errorf("%+v, %v", out, err)
	}
}

// Only a rename asks git: a delete takes the folder.
func TestGitTrackedCopyIsKeptByARename(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r, root := projectRemover(t)
	slot := writeSkill(t, filepath.Join(root, ".agents", "skills", "s"), "s")
	git := func(dir string, args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git(root, "init", "-q")
	if hint := r.gitKeeps(slot); hint != "" {
		t.Error("untracked: ", hint)
	}
	git(root, "add", "--", ".agents/skills/s/SKILL.md")
	// The probe must not follow the caller's repository.
	other := tempDir(t)
	git(other, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	// A delete asks no git, so nobody has to untrack anything first.
	if hint := r.gitKeeps(slot); !strings.Contains(hint, "is tracked by git, so the rename leaves it") || strings.Contains(hint, "git rm") {
		t.Error("tracked: ", hint)
	}
	if kind, _ := r.keepReason(slot, nil, "s", model.AllAgents); kind != keepNone {
		t.Errorf("a delete keeps it as %d", kind)
	}
}

func TestNestedMasterUnderTheStoreCounts(t *testing.T) {
	r, root := projectRemover(t)
	for _, dir := range []string{".agents/skills/flat", ".agents/skills/team/foo"} {
		if !r.universalMaster(writeSkill(t, filepath.Join(root, filepath.FromSlash(dir)), "x")) {
			t.Error(dir)
		}
	}
	if r.universalMaster(writeSkill(t, filepath.Join(root, ".claude", "skills", "x"), "x")) {
		t.Error("a private dir is no Master")
	}
}

// A dotfiles layout: cursor's skills dir is a link to claude's.
func TestPrivateDirSharedByALinkIsProtected(t *testing.T) {
	r, root := projectRemover(t)
	skill := writeSkill(t, filepath.Join(root, ".claude", "skills", "x"), "x")
	link(t, filepath.Join(root, ".claude", "skills"), filepath.Join(root, ".cursor", "skills"))
	dirs := allSkillDirs(root, model.ProjectOnly)
	for _, one := range []model.AgentType{model.Claude, model.Cursor} {
		if kind, _ := r.keepReason(skill, dirs, "x", []model.AgentType{one}); kind == keepNone {
			t.Errorf("%s alone: another reader must keep the directory", one)
		}
	}
	if kind, _ := r.keepReason(skill, dirs, "x", model.AllAgents); kind != keepNone {
		t.Errorf("every reader named: kept as %d", kind)
	}
}
