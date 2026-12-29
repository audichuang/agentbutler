package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/skill/sanitize"
)

// renameFiles moves what carries the old name of current, whose marker is at
// path, and returns where the marker is now.
func (m Mutation) renameFiles(path string, current model.Skill, renamed string) (string, error) {
	old, fresh := sanitize.Name(current.Name), sanitize.Name(renamed)
	// "My Skill" to "my-skill" moves nothing; Rust takes its own folder for
	// somebody else's and answers RESOURCE_EXISTS.
	if old == fresh {
		return path, nil
	}
	parent, leaf := paths.Parent(path), paths.FileName(path)
	above, folder := paths.Parent(parent), paths.FileName(parent)
	switch {
	case folder == old:
		moved := paths.Join(above, fresh)
		if err := m.renameMaster(parent, moved, old, fresh, current.CanonicalPath != nil); err != nil {
			return "", err
		}
		return paths.Join(moved, leaf), nil
	case leaf == old+".md":
		moved := paths.Join(parent, fresh+".md")
		if err := os.Rename(path, moved); err != nil {
			return "", model.IOError(fmt.Errorf("Failed to rename skill file '%s' -> '%s': %s", paths.Native(path), paths.Native(moved), model.IOMessage(err)))
		}
		return moved, nil
	}
	return path, nil
}

// beforeRelink is where a test injects a race after the pre-check and rename.
var beforeRelink = func() {}

// renameMaster renames a skill folder and, for a linked skill, repoints every
// agent's link to it. A failed repoint puts the folder and the links back.
func (m Mutation) renameMaster(from, to, old, fresh string, linked bool) error {
	var referrers []string
	if linked {
		// Found before the rename: the links resolve through the old folder.
		real, err := paths.Canonicalize(from)
		if err != nil {
			return model.IOError(fmt.Errorf("Failed to resolve skill master '%s': %s", from, model.IOMessage(err)))
		}
		for _, dir := range AgentSkillDirs(m.Scope) {
			link := paths.Join(dir, old)
			if target, err := paths.Canonicalize(link); isLink(link) && err == nil && paths.Same(target, real) {
				referrers = append(referrers, dir)
			}
		}
	}
	// Never onto an existing folder: an empty one would be replaced silently.
	if paths.Exists(to) {
		return model.ResourceExists("skill", fresh)
	}
	// Refuse before the first write if any target slot is already occupied.
	if linked {
		var occupied, failed []string
		for _, dir := range referrers {
			slot := paths.Join(dir, fresh)
			switch info, err := os.Lstat(slot); {
			case err == nil:
				// Link takes over an empty folder.
				if inside, unread := os.ReadDir(slot); info.IsDir() && !isLink(slot) && unread == nil && len(inside) == 0 {
					continue
				}
				occupied = append(occupied, paths.Native(slot)+" (occupied)")
			case !errors.Is(err, fs.ErrNotExist):
				failed = append(failed, paths.Native(slot)+" ("+model.IOMessage(err)+")")
			}
		}
		if err := repointError(occupied, failed); err != nil {
			return model.IOError(err)
		}
	}
	if err := os.Rename(from, to); err != nil {
		return model.IOError(fmt.Errorf("Failed to rename skill directory '%s' -> '%s': %s", from, to, model.IOMessage(err)))
	}
	if !linked {
		return nil
	}
	relative := m.Scope.ProjectRoot != ""
	// A relative link needs the Master spelled as the agents' folders are: in a
	// project reached through a link, from is the resolved path, and Rust's link
	// between the two spellings leads nowhere.
	spelled := func(master string) string {
		above, folder := paths.Parent(master), paths.FileName(master)
		store := MasterStoreDir(m.Scope)
		a, errA := paths.Canonicalize(store)
		b, errB := paths.Canonicalize(above)
		if store != "" && errA == nil && errB == nil && paths.Same(a, b) {
			return paths.Join(store, folder)
		}
		return master
	}
	var created []string
	relink := func() error {
		for _, dir := range referrers {
			if link := paths.Join(dir, old); isLink(link) {
				if err := Unlink(link); err != nil {
					return fmt.Errorf("Failed to unlink stale link '%s': %s", paths.Native(link), model.IOMessage(err))
				}
			}
		}
		var err error
		created, err = linkAll(spelled(to), referrers, relative)
		return err
	}
	beforeRelink()
	failure := relink()
	if failure == nil {
		return nil
	}
	if err := os.Rename(to, from); err != nil {
		return model.IOError(fmt.Errorf("skill relink failed (IO error: %s) and rollback also failed (%s); "+
			"original contents retained at %s; move them back to %s to recover", failure, model.IOMessage(err), paths.Native(to), paths.Native(from)))
	}
	broken := func(err string, link string) error {
		return model.IOError(fmt.Errorf("skill relink failed (IO error: %s) and rollback also failed (%s); "+
			"remove the broken link %s and retry", failure, err, paths.Native(link)))
	}
	for _, link := range created {
		if isLink(link) {
			if err := Unlink(link); err != nil {
				return broken(model.IOMessage(err), link)
			}
		}
	}
	if _, err := linkAll(spelled(from), referrers, relative); err != nil {
		return broken(err.Error(), from)
	}
	return model.IOError(failure)
}

func repointError(occupied, failed []string) error {
	blocked := append(occupied, failed...)
	if len(blocked) == 0 {
		return nil
	}
	return fmt.Errorf("could not re-point %d skill referrer(s) at the renamed master: %s",
		len(blocked), strings.Join(blocked, ", "))
}

// linkAll links master into every dir, returning the links it created and any
// slots that could not be linked.
func linkAll(master string, dirs []string, relative bool) ([]string, error) {
	name := paths.FileName(master)
	var created, occupied, failed []string
	for _, dir := range dirs {
		slot := paths.Join(dir, name)
		switch outcome, err := Link(master, dir, name, relative); {
		case err != nil:
			failed = append(failed, paths.Native(slot)+" ("+err.Error()+")")
		case outcome == Created:
			created = append(created, slot)
		case outcome == Occupied:
			occupied = append(occupied, paths.Native(slot)+" (occupied)")
		}
	}
	return created, repointError(occupied, failed)
}
