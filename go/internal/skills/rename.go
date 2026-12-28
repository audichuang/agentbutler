package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/atomicfile"
	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/skill"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
	"github.com/audichuang/agentbutler/go/internal/skill/sanitize"
)

// CodeRenameTargetExists says the new name is taken.
const CodeRenameTargetExists = "RENAME_TARGET_EXISTS"

// RenameError is why a rename did not happen. An empty Code is a plain failure.
type RenameError struct {
	Code, Message string
	Judged        map[string]string // as in ResyncError
}

func (e *RenameError) Error() string { return e.Message }

func renameError(message string) error { return &RenameError{Message: message} }

// DistinctNames refuses a rename whose two names share one directory: the
// install would write what the removal then deletes.
func DistinctNames(old, renamed string) error {
	if sanitize.Name(old) == sanitize.Name(renamed) {
		return &RenameError{Code: CodeRenameTargetExists, Message: "old_name and new_name resolve to the same on-disk skill directory; choose a distinct rename target"}
	}
	return nil
}

// TargetExists is the refusal of a taken new name.
func TargetExists(name string) error {
	return &RenameError{Code: CodeRenameTargetExists, Message: "A skill named '" + name +
		"' already exists in this scope (lock entry or on-disk directory); pick a rename target that does not already exist"}
}

// renameDropsEdits is the refusal of a rename to content that would delete the
// user's edits in drops.
func renameDropsEdits(r Rename, drops []string, content string) error {
	out := &RenameError{Code: CodeLocallyEdited, Message: "skill '" + r.Old + "' was edited here since it was installed, and the rename " +
		"would drop those edits, so nothing was written; run the same command with --overwrite-edits to rename it and drop them"}
	if why := Uncompared(drops); why != "" {
		out.Message = "skill '" + r.Old + "' could not be compared with what was installed (" + why + "), so it may hold edits of yours, which the " +
			"rename would drop: nothing was written; run the same command with --overwrite-edits to rename it all the same"
	}
	if content != "" {
		out.Judged = judged(r.New, content)
	}
	return out
}

// renamedInstall words why the new name could not be installed.
func renamedInstall(err error) error {
	var findings *FindingsError
	var changed *ResyncError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &findings):
		return findings
	case errors.As(err, &changed):
		return &RenameError{Code: changed.Code, Message: changed.Message}
	}
	return renameError("Failed to install renamed skill: " + err.Error())
}

func (f Fetched) replacing(old string, holders []Holder) Fetched {
	if had := installedRoots(holders, old); len(had) > 0 {
		f.Replaces = had[0]
	}
	return f
}

// NameExists reports a lock entry or an on-disk directory under name.
func NameExists(name string, scope model.WriteScope) bool {
	if _, ok := LockOwner(name, scope); ok {
		return true
	}
	safe := sanitize.Name(name)
	targets := AgentSkillDirs(scope)
	if store := MasterStoreDir(scope); store != "" {
		targets = append(targets, store)
	}
	for _, dir := range targets {
		if _, err := os.Lstat(paths.Join(dir, safe)); err == nil {
			return true
		}
	}
	return false
}

// RenameTargets are the agents that get a renamed skill: those that have it as old.
func RenameTargets(old string, holders []Holder) (targets []model.AgentType, err error) {
	for _, h := range holders {
		if find(h.Skills, old) != nil {
			targets = append(targets, h.Agent)
		}
	}
	if len(targets) == 0 {
		return nil, renameError("'" + old + "' is locked but no installed copy was found")
	}
	return targets, nil
}

// Rename installs a skill under its new upstream name and removes the old one.
type Rename struct {
	Old, New string
	// Fetched is the new content. A preview without its SkillFile leaves out what
	// only the content tells.
	Fetched Fetched
	// Unchanged, when set, refuses an old entry that moved since the read that
	// chose what was fetched.
	Unchanged func() error
	Scan      func() []Holder
	// As in Resync.
	Recorded string
	Ask      bool
}

// judgedRename is a rename that nothing stops, and what deciding it took.
type judgedRename struct {
	targets []model.AgentType // who gets the new name
	entry   lock.Entry        // of the old one
	install judgedInstall
}

// judgeRename is every refusal of r, in the order the user hears them. It writes
// nothing.
func (m Mutation) judgeRename(r Rename) (j judgedRename, err error) {
	if err := DistinctNames(r.Old, r.New); err != nil {
		return j, err
	}
	holders := r.Scan()
	if j.targets, err = RenameTargets(r.Old, holders); err != nil {
		return j, err
	}
	// The old name is removed from every agent's folders, so an agent missing
	// from the scan would lose the skill.
	if err := unreadableSkills(m.Scope); err != nil {
		return j, renameError("Cannot rename '" + r.Old + "', nothing was changed: " + err.Error())
	}
	content := ""
	if r.Fetched.SkillFile != "" {
		parsed, err := skill.Parse(r.Fetched.SkillFile)
		if err != nil {
			return j, renameError("Failed to parse fetched skill: " + err.Error())
		}
		if parsed.Name != r.New {
			return j, renameError("Fetched SKILL.md declares name '" + parsed.Name + "', expected '" + r.New +
				"'. Verify the new_name matches the upstream source.")
		}
		content = paths.Parent(r.Fetched.SkillFile)
	}
	if NameExists(r.New, m.Scope) {
		return j, TargetExists(r.New)
	}
	drops, err := m.RenameDrops(r.Old, holders)
	if err != nil {
		return j, renameError(err.Error())
	}
	locked := false
	if j.entry, locked = lockedEntry(r.Old, m.Scope); !locked {
		return j, renameError("'" + r.Old + "' is not in the " + m.Scope.Kind().Label() + " lock; refusing to rename a skill that is not lock-managed")
	}
	if r.Unchanged != nil {
		if err := r.Unchanged(); err != nil {
			return j, &RenameError{Code: CodeSourceChanged, Message: err.Error()}
		}
	}
	if content != "" {
		if m, err = m.forContent(r.New, content); err != nil {
			return j, renamedInstall(err)
		}
	}
	if !m.OverwriteEdits {
		switch edited, err := Edited(r.Old, m.Scope, drops, content, r.Recorded, r.Ask); {
		case err != nil:
			return j, err
		case edited:
			return j, renameDropsEdits(r, drops, content)
		}
	}
	if content == "" {
		return j, nil
	}
	wanted := r.Fetched.replacing(r.Old, holders)
	wanted.ExpectedName = &r.New
	j.install, err = m.judgeInstall(wanted)
	return j, renamedInstall(err)
}

// PreflightRename is the refusal AcceptRename would give, without the lock and
// without writing.
func (m Mutation) PreflightRename(r Rename) error {
	_, err := m.judgeRename(r)
	return err
}

// AcceptRename runs the whole rename under one lock. A failure at any step puts
// back the old name and takes away what this call made of the new one.
func (m Mutation) AcceptRename(r Rename) (hash string, installed []string, err error) {
	held, err := m.lockFor("accept rename")
	if err != nil {
		// A rename reports every lock failure as busy, resync only contention.
		return "", nil, &RenameError{Code: model.CodeMutationLockBusy, Message: lockBusy(err).Message}
	}
	defer held.Release()
	if r.Fetched.SkillFile == "" {
		return "", nil, renameError("Locked skillPath was not found in fetched source")
	}
	j, err := m.judgeRename(r)
	if err != nil {
		return "", nil, err
	}
	dirs := AgentSkillDirs(m.Scope)

	// Snapshot before anything changes, so that a failure can put it back.
	snapshot, err := m.snapshot(r.Old, dirs)
	if err != nil {
		return "", nil, renameError(err.Error())
	}
	defer os.RemoveAll(snapshot.dir)

	// Undoes only what the install made of the new name. Without a report
	// nothing can be attributed, so every trace of the name goes: it was absent.
	undoNew := func(report *FetchedReport) {
		if report == nil {
			Rollback(r.New, m.Scope, dirs, true)
			_ = removeEntry(r.New, m.Scope)
			return
		}
		Rollback(r.New, m.Scope, report.CreatedDirs, report.CreatedMaster)
		switch {
		case report.CreatedLock:
			_ = removeEntry(r.New, m.Scope)
		case report.WroteLock:
			_ = putEntry(r.New, m.Scope, *report.Replaced)
		}
	}

	report, err := j.install.install(j.targets)
	if err != nil {
		undoNew(nil)
		return "", nil, renamedInstall(err)
	}
	for _, row := range report.Results {
		if row.Error != "" {
			m.Log.Warnf("rename: install failed for agent '%s' installing '%s': %s", row.Agent, r.New, row.Error)
			undoNew(&report)
			return "", nil, renameError("Failed to install renamed skill: agent '" + string(row.Agent) + "' failed to install")
		}
	}
	if len(report.Results) == 0 {
		undoNew(&report)
		return "", nil, renameError("Failed to install renamed skill: no agent received the skill")
	}
	installed = []string{}
	for _, row := range report.Results {
		if !row.Installed {
			continue
		}
		if read := agents.Get(row.Agent).SkillReadPaths(m.Scope.ProjectRoot, resourceScope(m.Scope)); len(read) > 0 {
			installed = append(installed, paths.Join(read[0], r.New))
		}
	}

	// From here the old name is being removed, so a failure restores it too.
	undoAll := func(err error) (string, []string, error) {
		undoNew(&report)
		m.restore(snapshot)
		_ = putEntry(r.Old, m.Scope, j.entry)
		return "", nil, renameError(err.Error())
	}
	if err := m.removeOld(r.Old, dirs, &snapshot); err != nil {
		return undoAll(err)
	}
	if err := removeEntry(r.Old, m.Scope); err != nil {
		return undoAll(errors.New("Failed to remove old lock entry '" + r.Old + "': " + err.Error()))
	}
	for _, p := range snapshot.aside {
		old, _ := retire(p.backup)
		m.cleanup(old)
	}
	return report.Hash, installed, nil
}

func lockedEntry(name string, scope model.WriteScope) (lock.Entry, bool) {
	e, ok := lock.Read(lock.For(scope.ProjectRoot))[name]
	return e, ok
}

func removeEntry(name string, scope model.WriteScope) error {
	err := lock.Modify(lock.For(scope.ProjectRoot), func(entries map[string]lock.Entry) { delete(entries, name) })
	if err != nil {
		return errors.New(scope.Kind().Label() + " lock write failed: " + err.Error())
	}
	return nil
}

func putEntry(name string, scope model.WriteScope, entry lock.Entry) error {
	return lock.Modify(lock.For(scope.ProjectRoot), func(entries map[string]lock.Entry) { entries[name] = entry })
}

// snapshot is what puts back every location a rename removes: a copy of links
// and files. Folders are moved aside instead, so that one that cannot be read
// completely, or is huge, is as safe.
type snapshot struct {
	dir   string
	saved [][2]string // live, backup
	aside []parked
}

func (m Mutation) snapshot(name string, dirs []string) (snapshot, error) {
	safe := sanitize.Name(name)
	var targets []string
	for _, dir := range dirs {
		found, incomplete := removalEntries(dir, name, safe)
		if incomplete {
			return snapshot{}, errors.New("Cannot rename '" + name + "': a skills directory could not be listed completely, so aghub " +
				"cannot back up everything the rename would remove. Fix that directory, then re-run.")
		}
		targets = append(targets, found...)
	}
	if master, _ := storedMaster(name, m.Scope); master != "" {
		targets = append(targets, master)
	}
	tmp, err := git.TempDir()
	if err != nil {
		return snapshot{}, errors.New("Failed to create snapshot backup dir: " + err.Error())
	}
	out := snapshot{dir: tmp}
	seen := map[string]bool{}
	for i, live := range targets {
		if seen[live] {
			continue
		}
		seen[live] = true
		info, err := os.Lstat(live)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			os.RemoveAll(tmp)
			return snapshot{}, errors.New("Failed to stat old skill target before rename: " + model.IOMessage(err))
		}
		if info.IsDir() && !isLink(live) {
			continue
		}
		backup := paths.Join(tmp, "snap-"+strconv.Itoa(i))
		if err := copyKeepingLink(live, backup); err != nil {
			os.RemoveAll(tmp)
			return snapshot{}, errors.New("Failed to snapshot old skill before rename: " + model.IOMessage(err))
		}
		out.saved = append(out.saved, [2]string{live, backup})
	}
	return out, nil
}

// copyKeepingLink copies a file, or recreates a link with its stored target.
func copyKeepingLink(from, to string) error {
	if !isLink(from) {
		return atomicfile.Copy(from, to)
	}
	target, err := os.Readlink(from)
	if err != nil {
		return err
	}
	absolute := target
	if !filepath.IsAbs(target) {
		absolute = paths.Join(paths.Parent(to), target)
	}
	return createLink(target, absolute, to)
}

// restore puts every removed location back, best effort. A link is only ever
// unlinked: recursing into one would delete the Master.
func (m Mutation) restore(s snapshot) {
	for _, p := range slices.Backward(s.aside) {
		if err := os.Rename(p.kept, p.real); err != nil {
			m.Log.Warnf("failed to put back '%s', which is kept at '%s': %s", paths.Native(p.real), paths.Native(p.kept), model.IOMessage(err))
			continue
		}
		_ = os.Remove(p.backup)
	}
	for _, pair := range s.saved {
		live, backup := pair[0], pair[1]
		if isLink(live) {
			_ = Unlink(live)
		} else if info, err := os.Lstat(live); err == nil && !info.IsDir() {
			_ = os.Remove(live)
		}
		_ = copyKeepingLink(backup, live)
	}
}
