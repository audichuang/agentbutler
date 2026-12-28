package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/serdeyaml"
	"github.com/audichuang/agentbutler/go/internal/skill"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
	"github.com/audichuang/agentbutler/go/internal/skill/sanitize"
)

// linkedStore reports a project store that redirects elsewhere.
func linkedStore(scope model.WriteScope) bool {
	return scope.ProjectRoot != "" && isLink(paths.Join(scope.ProjectRoot, paths.SkillStore))
}

func (m Mutation) lockFor(op string) (*lock.Guard, error) {
	return lock.Acquire(op, lock.For(m.Scope.ProjectRoot))
}

// Holder is what one managed agent reads in the scope being written.
type Holder struct {
	Agent  model.AgentType
	Skills []model.Skill
}

// CodeSourceChanged says the lock entry moved while the source was fetched.
const CodeSourceChanged = "SKILL_SOURCE_CHANGED_DURING_FETCH"

// CodeRenamedInSource says the upstream skill now has another name.
const CodeRenamedInSource = "SKILL_RENAMED_IN_SOURCE"

// ResyncError is why installed content was not replaced.
type ResyncError struct {
	Code, Message string
	// NewName is set for CodeRenamedInSource.
	NewName string
	// For CodeLocallyEdited: Uncompared is why nobody can tell, "" for an edit,
	// and Judged what would have replaced it.
	Uncompared string
	Judged     map[string]string
}

func (e *ResyncError) Error() string { return e.Message }

// Retryable reports lock contention, which the same request survives.
func (e *ResyncError) Retryable() bool { return e.Code == model.CodeMutationLockBusy }

func resyncError(code, message string) *ResyncError {
	return &ResyncError{Code: code, Message: message}
}

func hashFailed(detail string) error {
	return resyncError("SKILL_SYNC_ERROR", "failed to hash fetched skill: "+detail)
}

func parseFailed(detail string) error {
	return resyncError("SKILL_PARSE_FAILED", "failed to parse fetched skill: "+detail)
}

// lockBusy is a failure to take the mutation lock.
func lockBusy(err error) *ResyncError {
	var own *lock.Error
	if errors.As(err, &own) {
		code := model.CodeIO
		if own.Kind == lock.KindWouldBlock {
			code = model.CodeMutationLockBusy
		}
		return resyncError(code, own.Msg)
	}
	return resyncError(model.CodeIO, model.IOMessage(err))
}

// RegularMarker refuses a root SKILL.md that is not a regular file: the copier
// leaves links out, so the Master would land without it.
func RegularMarker(skillFile string) error {
	info, err := os.Lstat(skillFile)
	switch {
	case err != nil:
		return errors.New("the skill's SKILL.md could not be read: " + model.IOMessage(err))
	case !info.Mode().IsRegular():
		return errors.New("the skill's SKILL.md is not a regular file (a symbolic link or a special file); " +
			"a Master copies regular files only, so the skill was refused and nothing was written")
	}
	return nil
}

// installedRoots are the folders the agents read the skill name from.
func installedRoots(holders []Holder, name string) []string {
	var roots []string
	for _, h := range holders {
		for _, s := range h.Skills {
			if root := Root(s); s.Name == name && root != "" && !slices.Contains(roots, root) {
				roots = append(roots, root)
			}
		}
	}
	return roots
}

// storedMaster is the resolved Master of name, "" when the store holds none.
func storedMaster(name string, scope model.WriteScope) (string, error) {
	store := MasterStoreDir(scope)
	if store == "" {
		return "", nil
	}
	master := paths.Join(store, sanitize.Name(name))
	info, err := os.Lstat(master)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", hashFailed(model.IOMessage(err))
	case !info.IsDir() || isLink(master):
		return "", resyncError("SKILL_UPDATE_CONFLICT", "Master must be a real directory")
	}
	parsed, err := skill.Parse(paths.Join(master, "SKILL.md"))
	if err != nil {
		return "", parseFailed(err.Error())
	}
	if parsed.Name != name {
		return "", resyncError("SKILL_UPDATE_CONFLICT", "Master belongs to a different skill")
	}
	real, err := paths.Canonicalize(master)
	if err != nil {
		return "", hashFailed(model.IOMessage(err))
	}
	return real, nil
}

// ResyncTargets are the folders an update of name replaces: every installed copy
// and the stored Master, whoever can read it.
func ResyncTargets(holders []Holder, name string, scope model.WriteScope) ([]string, error) {
	targets := installedRoots(holders, name)
	master, err := storedMaster(name, scope)
	if err != nil {
		return nil, err
	}
	if master != "" && !slices.Contains(targets, master) {
		targets = append(targets, master)
	}
	return targets, nil
}

// AgentSkillDirs is every directory any agent reads skills from in the scope.
func AgentSkillDirs(scope model.WriteScope) []string {
	var dirs []string
	for _, d := range agents.All {
		for _, dir := range d.SkillReadPaths(scope.ProjectRoot, resourceScope(scope)) {
			if !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}

// strictlyContained reports whether target resolves below one of the resolved
// roots, and is none of them.
func strictlyContained(target string, roots []string) bool {
	real, err := paths.Canonicalize(target)
	return err == nil && !slices.Contains(roots, real) && underAny(real, roots)
}

func underAny(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(root string) bool { return paths.Within(path, root) })
}

// assertTargets refuses a target outside every skill directory.
func assertTargets(targets []string, scope model.WriteScope) error {
	roots := allowedRoots(AgentSkillDirs(scope), scope.ProjectRoot)
	for _, target := range targets {
		if strictlyContained(target, roots) {
			continue
		}
		if !paths.Exists(target) {
			if real, err := paths.Canonicalize(paths.Parent(target)); err == nil && underAny(real, roots) {
				continue
			}
		}
		return resyncError("SKILL_TARGET_OUT_OF_TREE", "target is not a skill directory under allowed skill roots: "+paths.Native(target))
	}
	return nil
}

// storeSkills lists the Master store, leaving out aghub's dot-named bookkeeping.
func storeSkills(store string) ([]model.Skill, error) {
	w := walker{}
	w.dir(store)
	if w.failure != nil {
		return nil, w.failure
	}
	return slices.DeleteFunc(w.skills, func(s model.Skill) bool {
		rest, ok := paths.StripPrefix(Root(model.Skill{SourcePath: s.SourcePath}), store)
		return ok && strings.HasPrefix(rest, ".")
	}), nil
}

// refuseConflictingCopy keeps an update of a shared Master from overwriting a
// real copy of unknown history that differs from it.
func refuseConflictingCopy(name string, scope model.WriteScope, holders []Holder) error {
	store := MasterStoreDir(scope)
	if store == "" {
		return nil
	}
	real, err := paths.Canonicalize(store)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return hashFailed("failed to resolve Master store: " + model.IOMessage(err))
	}
	stored, err := storeSkills(real)
	if err != nil {
		return hashFailed("failed to inspect Master store: " + model.IOMessage(err))
	}
	var masters []string
	for _, s := range stored {
		if s.Name != name {
			continue
		}
		master, err := paths.Canonicalize(Root(s))
		if err != nil {
			return hashFailed("failed to resolve Master: " + model.IOMessage(err))
		}
		masters = append(masters, master)
	}
	if len(masters) > 1 {
		return resyncError("SKILL_UPDATE_CONFLICT", "skill has multiple Master copies in its store")
	}
	if len(masters) == 0 {
		return nil
	}
	// Compared as the copier carries it: another copier may keep what ours drops.
	want := ""
	for _, h := range holders {
		for _, s := range h.Skills {
			if s.Name != name || s.CanonicalPath != nil || Root(s) == "" {
				continue
			}
			root, err := paths.Canonicalize(Root(s))
			if err != nil {
				return hashFailed("failed to resolve installed copy: " + model.IOMessage(err))
			}
			if root == masters[0] {
				continue
			}
			if want == "" { // only now: a Master alone need not be hashable
				if want, err = skill.ComparisonHash(masters[0]); err != nil {
					return hashFailed("failed to hash Master: " + err.Error())
				}
			}
			got, err := skill.ComparisonHash(root)
			if err != nil {
				return hashFailed("failed to hash installed copy " + paths.Native(root) + ": " + err.Error())
			}
			if got != want {
				return resyncError("SKILL_UPDATE_CONFLICT", "skill has a different installed copy alongside its Master: "+paths.Native(root))
			}
		}
	}
	return nil
}

// updateLockHash re-stamps the entry after its content was replaced, installed
// being the hash of what was written when it is not that of the source. A nil
// refCommit clears the recorded one, which no longer describes the content.
func updateLockHash(name string, scope model.WriteScope, hash, installed string, refCommit, ref *string) error {
	found, err := lock.Update(lock.For(scope.ProjectRoot), name, func(e *lock.Entry) {
		e.ApplyHash(hash, lock.Now())
		e.RefCommit = refCommit
		if ref != nil {
			e.Ref = ref
		}
		e.Extra = withInstalledHash(e.Extra, hash, installed)
	})
	label := scope.Kind().Label()
	switch {
	case err != nil:
		return errors.New("Failed to update " + label + " lock: " + err.Error())
	case !found:
		return errors.New("skill is not in " + label + " lock")
	}
	return nil
}

// Resync replaces what is installed of a locked skill with fetched content.
type Resync struct {
	Name, SourceDir string
	RefCommit       *string
	// Ref, when not nil, is the ref the content is from and later updates follow.
	Ref *string
	// Unchanged, when set, refuses an entry that moved since the read that chose
	// what was fetched.
	Unchanged func() error
	// Scan reads what every managed agent holds in the scope.
	Scan func() []Holder
	// Recorded is the source's folder at the lock's commit, "" when unknown. With
	// Ask a skill that only it can tell about is refused with ErrEditUnproven.
	Recorded string
	Ask      bool
}

// judgedResync is a resync that nothing stops, and what deciding it took.
type judgedResync struct {
	m              Mutation // with the consent that is about this content
	targets        []string // what it replaces
	declared, hash string   // the name and the hash of the source
}

// judgeResync is every refusal of r, in the order the user hears them. It writes
// nothing.
func (m Mutation) judgeResync(r Resync) (j judgedResync, err error) {
	marker := paths.Join(r.SourceDir, "SKILL.md")
	if err := RegularMarker(marker); err != nil {
		return j, parseFailed(err.Error())
	}
	if linkedStore(m.Scope) {
		return j, resyncError("SKILL_TARGET_OUT_OF_TREE", errLinkedStore.Error())
	}
	holders := r.Scan()
	if j.targets, err = ResyncTargets(holders, r.Name, m.Scope); err != nil {
		return j, err
	}
	if len(j.targets) == 0 {
		return j, resyncError("SKILL_NOT_INSTALLED", "skill is locked but no installed copy was found")
	}
	if r.Unchanged != nil {
		if err := r.Unchanged(); err != nil {
			return j, resyncError(CodeSourceChanged, err.Error())
		}
	}
	parsed, err := skill.Parse(marker)
	if err != nil {
		return j, parseFailed(err.Error())
	}
	// A skill renamed here is updated by the source's name for it.
	if j.declared = parsed.Name; j.declared != r.Name && j.declared != UpstreamName(r.Name, m.Scope) {
		return j, &ResyncError{Code: CodeRenamedInSource, Message: "source skill was renamed to '" + j.declared + "'", NewName: j.declared}
	}
	if j.hash, err = skill.FolderHash(r.SourceDir); err != nil {
		return j, hashFailed(err.Error())
	}
	if err := refuseConflictingCopy(r.Name, m.Scope, holders); err != nil {
		return j, err
	}
	if err := assertTargets(j.targets, m.Scope); err != nil {
		return j, err
	}
	if j.m, err = m.forContent(r.Name, r.SourceDir); err != nil {
		return j, err
	}
	if !j.m.OverwriteEdits {
		switch edited, err := Edited(r.Name, m.Scope, j.targets, r.SourceDir, r.Recorded, r.Ask); {
		case err != nil:
			return j, err
		case edited:
			return j, j.m.locallyEdited(r.Name, j.targets, r.SourceDir)
		}
	}
	// The Master, when there is one: refuseConflictingCopy found the others equal.
	return j, j.m.inspect(r.Name, j.targets[len(j.targets)-1], r.SourceDir)
}

// PreflightResync is the refusal Resync would give, without the lock and without
// writing.
func (m Mutation) PreflightResync(r Resync) error {
	_, err := m.judgeResync(r)
	return err
}

// Resync swaps the installed copies and the Master for r.SourceDir without
// changing which agents read the skill. Any failure restores what was there.
func (m Mutation) Resync(r Resync) (swapped []string, hash string, err error) {
	guard, err := m.lockFor("resync skill")
	if err != nil {
		return nil, "", lockBusy(err)
	}
	defer guard.Release()
	j, err := m.judgeResync(r)
	if err != nil {
		return nil, "", err
	}
	m, targets, hash := j.m, j.targets, j.hash

	// Every target is staged before the first rename, and every old directory is
	// kept until the lock write commits.
	swaps, err := m.prepareSwaps(r.SourceDir, targets)
	if err != nil {
		return nil, "", swapFailed(model.IOMessage(err))
	}
	undo := func(cause string) string {
		if failed := m.rollbackSwaps(swaps); failed != "" {
			return cause + "; rollback also failed: " + failed
		}
		return cause
	}
	if j.declared != r.Name {
		for _, s := range swaps {
			if err := setName(paths.Join(s.staged, "SKILL.md"), r.Name); err != nil {
				return nil, "", swapFailed(undo(s.target + ": " + model.IOMessage(err)))
			}
		}
	}
	installed := installedHash(swaps[0].staged)
	for _, s := range swaps {
		if err := s.commit(); err != nil {
			return nil, "", swapFailed(undo(s.target + ": " + model.IOMessage(err)))
		}
	}
	if err := updateLockHash(r.Name, m.Scope, hash, installed, r.RefCommit, r.Ref); err != nil {
		return nil, "", resyncError("SKILL_LOCK_ERROR", undo(err.Error()))
	}
	for _, s := range swaps {
		old, _ := retire(s.backupRoot)
		m.cleanup(old)
		m.cleanup(s.stageRoot)
	}
	return targets, hash, nil
}

// setName gives a staged SKILL.md the local name, leaving its body as it is.
func setName(path, name string) error {
	text, err := paths.ReadFile(path)
	if err != nil {
		return err
	}
	if text, err = renamedMarker(text, name); err != nil {
		return err
	}
	return os.WriteFile(path, text, 0o666)
}

func renamedMarker(text []byte, name string) ([]byte, error) {
	front, _, err := skill.ParseFrontmatter(string(text))
	if err != nil {
		return nil, err
	}
	front.Values["name"] = serdeyaml.String(name)
	yaml, err := marshalSorted(front.Values)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + yaml + "---" + strings.SplitN(string(text), "---", 3)[2]), nil
}

func swapFailed(detail string) error {
	return resyncError("SKILL_SYNC_ERROR", "failed to replace installed skill: "+detail)
}

// dirSwap replaces one directory, keeping the old one until told otherwise.
type dirSwap struct {
	target, stageRoot, staged, backupRoot, backup string
	had, moved, committed                         bool
}

func (m Mutation) prepareSwap(source, target string) (*dirSwap, error) {
	parent := paths.Parent(target)
	if err := os.MkdirAll(parent, 0o777); err != nil {
		return nil, err
	}
	stageRoot, err := uniqueTempDir(parent, ".aghub-stage")
	if err != nil {
		return nil, err
	}
	s := &dirSwap{target: target, stageRoot: stageRoot, staged: paths.Join(stageRoot, "skill")}
	err = copyTree(source, s.staged)
	if err == nil {
		err = RegularMarker(paths.Join(s.staged, "SKILL.md"))
	}
	if err == nil {
		s.backupRoot, err = uniqueTempDir(parent, ".aghub-backup")
	}
	if err != nil {
		m.cleanup(stageRoot)
		return nil, err
	}
	// Named for the target, so that sweep knows what a killed run left there.
	s.backup = paths.Join(s.backupRoot, paths.FileName(target))
	_, err = os.Lstat(target)
	s.had = err == nil
	return s, nil
}

func (m Mutation) prepareSwaps(source string, targets []string) ([]*dirSwap, error) {
	var out []*dirSwap
	for _, target := range targets {
		s, err := m.prepareSwap(source, target)
		if err != nil {
			m.rollbackSwaps(out)
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (s *dirSwap) commit() error {
	if s.had {
		if err := os.Rename(s.target, s.backup); err != nil {
			return err
		}
		s.moved = true
	}
	if err := os.Rename(s.staged, s.target); err != nil {
		return err
	}
	s.committed = true
	return nil
}

// rollbackSwaps restores every replaced target, newest first. It never deletes a
// backup it could not move back, and says where that is.
func (m Mutation) rollbackSwaps(swaps []*dirSwap) string {
	var failures []string
	for _, s := range slices.Backward(swaps) {
		var err error
		if s.moved || s.committed {
			// Aside in one step: a target removed halfway would hide from sweep
			// that the backup is the only whole copy.
			if s.committed {
				err = os.Rename(s.target, s.staged)
			}
			if err == nil && s.had {
				err = os.Rename(s.backup, s.target)
			}
		}
		_, kept := os.Lstat(s.backup)
		if err != nil {
			failure := s.target + ": " + model.IOMessage(err)
			if kept == nil {
				failure += "; original retained at " + paths.Native(s.backup)
			}
			failures = append(failures, failure)
		}
		m.cleanup(s.stageRoot)
		if err == nil || kept != nil {
			m.cleanup(s.backupRoot)
		}
	}
	return strings.Join(failures, "; ")
}

func (m Mutation) cleanup(dir string) {
	if err := paths.RemoveDirAll(dir); err != nil {
		m.Log.Warnf("failed to remove skill-swap temp %s: %s", paths.Native(dir), model.IOMessage(err))
	}
}

var tempCounter atomic.Uint64

// uniqueTempDir names a swap temp as the Rust build does and keeps the default
// directory mode, so one left behind reads the same from either build.
func uniqueTempDir(parent, prefix string) (string, error) {
	for range 100 {
		dir := paths.Join(parent, fmt.Sprintf("%s-%d-%d", prefix, os.Getpid(), tempCounter.Add(1)-1))
		if err := os.Mkdir(dir, 0o777); !errors.Is(err, fs.ErrExist) {
			return dir, err
		}
	}
	return "", errors.New("could not create unique staging directory")
}
