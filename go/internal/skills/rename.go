package skills

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/audichuang/agentbutler/go/internal/agents"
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
	old     removalPlan       // what goes of it, inside roots
	roots   []string
	install judgedInstall
	seen    map[string]os.FileInfo // each of old.paths, as judged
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
	master := ""
	if j.old, master, j.roots = (Remover{Mutation: m}).planRename(r.Old); j.old.incomplete {
		return j, renameError("Cannot rename '" + r.Old + "': a skills directory could not be listed completely, so aghub " +
			"cannot tell everything the rename would remove. Fix that directory, then re-run.")
	}
	j.seen = map[string]os.FileInfo{}
	for _, path := range j.old.paths {
		if info, err := os.Lstat(path); err == nil {
			os.SameFile(info, info) // on Windows the identity is only read here
			j.seen[path] = info
		}
	}
	// Every folder that goes, and those that agents list where git or another
	// link keeps them.
	drops := installedRoots(holders, r.Old)
	for _, path := range append(slices.Clone(j.old.paths), master) {
		if path != "" && !isLink(path) && paths.Exists(path) { // of a link only the link goes
			drops = append(drops, path)
		}
	}
	for i, path := range drops {
		drops[i] = paths.ResolveExisting(path)
	}
	drops = slices.Compact(slices.Sorted(slices.Values(drops)))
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

// asJudged reports that path is what the judgement saw there, or gone. An inode
// is soon used again, so the time counts too.
func (j judgedRename) asJudged(path string) bool {
	now, err := os.Lstat(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	was := j.seen[path]
	return was != nil && os.SameFile(was, now) && was.Mode() == now.Mode() && was.ModTime().Equal(now.ModTime())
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

	// Undoes only what the install made of the new name. Without a report
	// nothing can be attributed, so every trace of the name goes: it was absent.
	undoNew := func(report *FetchedReport) {
		if report == nil {
			Rollback(r.New, m.Scope, AgentSkillDirs(m.Scope), true)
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

	for _, path := range j.old.paths {
		if !j.asJudged(path) {
			undoNew(&report)
			return "", nil, renameError("Cannot rename '" + r.Old + "': another program replaced '" + paths.Native(path) +
				"' meanwhile, so the rename was undone. Look at it, then re-run.")
		}
	}

	// From here the old name is being removed, so a failure restores it too.
	for _, hint := range j.old.hints {
		m.Log.Warnf("%s", hint)
	}
	// Moved aside even where not everything can be deleted: what stays is named.
	old := take(j.old.paths, j.roots, moveAside)
	undoAll := func(message string) (string, []string, error) {
		undoNew(&report)
		old.putBack(m.Log)
		_ = putEntry(r.Old, m.Scope, j.entry)
		return "", nil, renameError(message)
	}
	if len(old.failed) > 0 {
		what := "partial removal failure for old skill"
		if paths.Within(old.failed[0].path, MasterStoreDir(m.Scope)) {
			what = "old Master removal failed for"
		}
		var failures []string
		for _, f := range old.failed {
			failures = append(failures, f.path+": "+model.IOMessage(f.err))
		}
		m.Log.Warnf("rename: %s '%s': %s", what, r.Old, strings.Join(failures, "; "))
		return undoAll("Partial removal failure removing old skill '" + r.Old + "'")
	}
	if err := removeEntry(r.Old, m.Scope); err != nil {
		return undoAll("Failed to remove old lock entry '" + r.Old + "': " + err.Error())
	}
	for _, path := range j.old.skipped {
		if isLink(path) {
			m.Log.Warnf("'%s' was kept, so its agent still has '%s'", paths.Native(path), r.Old)
		}
	}
	for _, path := range j.old.paths {
		if p, ok := old.aside[path]; ok {
			stage, _ := retire(p.backup)
			m.cleanup(stage)
		}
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
