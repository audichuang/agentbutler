package skills

// Dropping lock entries whose skill is no longer on disk. Disk-driven and
// lock-only: a directory that cannot be read stops the prune.

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
	"github.com/audichuang/agentbutler/go/internal/skill/sanitize"
)

// PruneStatus is what a removal did, or would do, to the lock. It is also the
// wire shape: a nil list is left out, the zero value says nothing was run.
type PruneStatus struct {
	Would  []string `json:"would_prune_lock_entries,omitzero"`
	Error  string   `json:"prune_error,omitempty"`
	Pruned []string `json:"pruned_lock_entries,omitzero"`
}

func scopeSkillDirs(scope model.WriteScope) []string {
	dirs := allSkillDirs(scope.ProjectRoot, resourceScope(scope))
	if store := MasterStoreDir(scope); store != "" {
		dirs = append(dirs, store)
	}
	return dirs
}

// PruneError is a prune that stopped on an underlying failure, which the CLI
// also reports as its cause. The lock is unchanged.
type PruneError struct{ What, Cause string }

func (e PruneError) Error() string { return e.What + ": " + e.Cause }

func scanError(kind, dir string) error {
	return PruneError{"disk scan failed, no pruning performed", kind + ": " + paths.Native(dir)}
}

// diskNames are the folder names holding a skill anywhere under dirs, leaving
// out the entries excluded names.
func diskNames(dirs []string, excluded func(string) bool) (map[string]bool, error) {
	names, _, err := diskEntries(dirs, excluded)
	return names, err
}

func diskEntries(dirs []string, excluded func(string) bool) (map[string]bool, []string, error) {
	names := map[string]bool{}
	var kept []string
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, scanError("Permission denied", dir)
		}
		entries, unlisted := entryPaths(dir, false)
		if unlisted || !info.IsDir() {
			return nil, nil, scanError("Permission denied", dir)
		}
		for _, entry := range entries {
			if rootMarker(entry) == markerAbsent || excluded != nil && excluded(entry) {
				continue
			}
			if name := paths.FileName(entry); utf8.ValidString(name) {
				names[name] = true
				kept = append(kept, entry)
			}
		}
	}
	return names, kept, nil
}

// onDisk reports whether key matches a surviving folder on disk, accounting for
// case-insensitive volumes where My-Skill is the same entry as my-skill.
func onDisk(key string, disk map[string]bool, kept []string) bool {
	if sanitize.PresentOnDisk(key, disk) {
		return true
	}
	for _, entry := range kept {
		if paths.SameName(entry, sanitize.Name(key)) || paths.SameName(entry, sanitize.Legacy(key)) || paths.SameName(entry, key) {
			return true
		}
	}
	return false
}

// lockedKeys are the names in the scope's lock, false when it cannot be read.
func lockedKeys(scope model.WriteScope) ([]string, bool) {
	entries, err := lock.ReadChecked(lock.For(scope.ProjectRoot))
	if err != nil {
		return nil, false
	}
	return slices.Sorted(maps.Keys(entries)), true
}

func absentKeys(keys []string, disk map[string]bool, kept []string) []string {
	out := []string{}
	for _, key := range keys {
		if !onDisk(key, disk, kept) {
			out = append(out, key)
		}
	}
	return out
}

// PreviewPrune lists what Prune would drop.
func PreviewPrune(scope model.WriteScope) ([]string, error) {
	disk, kept, err := diskEntries(scopeSkillDirs(scope), nil)
	if err != nil {
		return nil, err
	}
	keys, ok := lockedKeys(scope)
	if !ok {
		which := "global skill lock"
		if scope.ProjectRoot != "" {
			which = "skills-lock.json"
		}
		return nil, errors.New("the skill lock could not be read, so no prune can be planned: " + which +
			"; resolve it (unresolved merge conflict?) and retry")
	}
	return absentKeys(keys, disk, kept), nil
}

// Prune drops the scope's orphaned lock entries and returns their names, under
// the mutation lock from the scan to the write.
func Prune(scope model.WriteScope) ([]string, error) {
	held, err := lock.Acquire("prune lock", lock.For(scope.ProjectRoot))
	if err != nil {
		// Words only: a prune failure carries no wire code.
		return nil, errors.New(err.Error())
	}
	defer held.Release()
	disk, kept, err := diskEntries(scopeSkillDirs(scope), nil)
	if err != nil {
		return nil, err
	}
	var removed []string
	err = lock.Modify(lock.For(scope.ProjectRoot), func(entries map[string]lock.Entry) {
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			if !onDisk(key, disk, kept) {
				removed = append(removed, key)
				delete(entries, key)
			}
		}
	})
	if err != nil {
		// The lock package words its own refusals; model.IOMessage would keep only the errno.
		return nil, PruneError{"failed to write lock", lock.IOError(err).Msg}
	}
	return append([]string{}, removed...), nil
}

// PruneScope is the reconcile that follows a committed removal. NotRun for a
// project scope without a root.
func PruneScope(scope model.ResourceScope, root string) PruneStatus {
	if scope == model.ProjectOnly && root == "" {
		return PruneStatus{}
	}
	if scope == model.GlobalOnly {
		root = ""
	}
	keys, err := Prune(model.WriteScope{ProjectRoot: root})
	if err != nil {
		return PruneStatus{Error: err.Error(), Pruned: []string{}}
	}
	return PruneStatus{Pruned: keys}
}

// previewPrune is PruneScope's preview, as if removing were gone already. NotRun
// whenever the answer would be a guess.
func (r Remover) previewPrune(removing []string) PruneStatus {
	gone := make([]string, len(removing))
	for i, path := range removing {
		gone[i] = entryIdentity(path)
	}
	keys, ok := lockedKeys(r.Scope)
	if !ok {
		return PruneStatus{}
	}
	key := strings.Join(removing, "\x00")
	disk, known := map[string]bool(nil), false
	if r.reads != nil {
		disk, known = r.reads.names[key]
	}
	if !known {
		var kept []string
		var err error
		if disk, kept, err = diskEntries(scopeSkillDirs(r.Scope), func(found string) bool {
			return has(removing, found) || has(gone, entryIdentity(found))
		}); err != nil {
			return PruneStatus{}
		}
		for _, k := range keys {
			if !sanitize.PresentOnDisk(k, disk) && onDisk(k, disk, kept) {
				disk[k] = true
			}
		}
		if r.reads != nil {
			if r.reads.names == nil {
				r.reads.names = map[string]map[string]bool{}
			}
			r.reads.names[key] = disk
		}
	}
	return PruneStatus{Would: absentKeys(keys, disk, nil)}
}
