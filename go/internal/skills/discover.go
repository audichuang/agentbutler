// Package skills reads the skills agents hold, diagnoses them and writes them:
// discovery, the wire view, link shapes, the health report, and the install
// and update of the Master plus Referrer layout.
package skills

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/skill"
)

// ReadDirs lists the skills under dirs, one per name (the first dir wins),
// sorted. A directory that is there and cannot be read is an error, never an
// empty one.
func ReadDirs(dirs []string) ([]model.Skill, error) { return (*Reads)(nil).Dirs(dirs) }

// Reads keeps what was read of each folder: many agents share one, and a removal
// asks about it for each of them, a hundred times over. It holds for as long as
// nothing is written. nil keeps nothing.
type Reads struct {
	dirs  map[string]walker
	links map[string][]referrer      // to one folder
	names map[string]map[string]bool // what stays on disk without some paths
}

// walked is where a test counts the folders that are read.
var walked = func(string) {}

func (r *Reads) walk(dir string) walker {
	if r != nil {
		if w, ok := r.dirs[dir]; ok {
			return w
		}
	}
	walked(dir)
	w := walker{}
	w.dir(dir)
	sortByName(w.skills)
	if r != nil {
		if r.dirs == nil {
			r.dirs = map[string]walker{}
		}
		r.dirs[dir] = w
	}
	return w
}

// saw reports whether some folder listed name.
func (r *Reads) saw(name string) bool {
	if r != nil {
		for _, w := range r.dirs {
			if find(w.skills, name) != nil {
				return true
			}
		}
	}
	return false
}

// Dirs is ReadDirs.
func (r *Reads) Dirs(dirs []string) ([]model.Skill, error) {
	var out []model.Skill
	seen := map[string]bool{}
	for _, dir := range dirs {
		w := r.walk(dir)
		if w.failure != nil {
			return nil, &model.Error{Code: model.CodeIO, Message: "IO error: " + w.failure.Error()}
		}
		for _, s := range w.skills {
			if !seen[s.Name] {
				seen[s.Name] = true
				out = append(out, s)
			}
		}
	}
	sortByName(out)
	return out, nil
}

func sortByName(list []model.Skill) {
	slices.SortStableFunc(list, func(a, b model.Skill) int { return strings.Compare(a.Name, b.Name) })
}

// Unparsed are the folders under dirs whose SKILL.md does not parse: ReadDirs
// leaves them out without a word.
func Unparsed(dirs []string) []string {
	w := walker{}
	for _, dir := range dirs {
		w.dir(dir)
	}
	return w.unparsed
}

type walker struct {
	skills   []model.Skill
	unparsed []string
	failure  error // the first one; the walk goes on
	// unlisted: some entry could not be enumerated, so skills may be short. A
	// manifest that cannot be read is a failure but not this.
	unlisted bool
	// skipHidden drops the dot entries of the walked directory itself, the
	// Master store's own bookkeeping.
	skipHidden bool
}

func (w *walker) fail(path, message string) {
	if w.failure == nil {
		w.failure = errors.New(paths.Native(path) + ": " + message)
	}
}

// absent is a definite "nothing there": missing, or under a non-directory.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || paths.NotADirectory(err)
}

func (w *walker) dir(dir string) {
	hidden := w.skipHidden
	w.skipHidden = false
	entries, err := paths.ReadDir(dir)
	if err != nil && !absent(err) {
		w.unlisted = true
		w.fail(dir, model.IOMessage(err))
	}
	// One removal walks the same folders dozens of times, nearly all of it
	// waiting for the disk, so entries are read side by side and joined in order.
	found := make([]walker, len(entries))
	var next atomic.Int64
	var readers sync.WaitGroup
	for range min(len(entries), 8) {
		readers.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(entries); i = int(next.Add(1)) - 1 {
				// What an update in progress, or a killed one, keeps aside is not installed.
				name := entries[i].Name()
				if hidden && strings.HasPrefix(name, ".") || leftDir.MatchString(name) {
					continue
				}
				found[i].entry(paths.Join(dir, name))
			}
		})
	}
	readers.Wait()
	for _, f := range found {
		w.skills = append(w.skills, f.skills...)
		w.unparsed = append(w.unparsed, f.unparsed...)
		w.unlisted = w.unlisted || f.unlisted
		if w.failure == nil {
			w.failure = f.failure
		}
	}
}

// group walks a folder that is no skill, but not a link to a folder above
// itself, which has no end. Such a link to a skill is read by entry.
func (w *walker) group(path string) {
	if isLink(path) && paths.Within(paths.ResolveExisting(paths.Parent(path)), paths.ResolveExisting(path)) {
		return
	}
	w.dir(path)
}

func (w *walker) entry(path string) {
	info, err := os.Stat(path)
	if err != nil {
		// A dangling link is doctor's to report.
		// A link that leads to itself holds as little.
		if !errors.Is(err, fs.ErrNotExist) && !paths.IsLoop(err) {
			w.unlisted = true
			w.fail(path, model.IOMessage(err))
		}
		return
	}
	if !info.IsDir() {
		return
	}
	// No marker at all makes it a group directory. An unreadable marker does
	// not: the parse below reports it.
	if rootMarker(path) == markerAbsent {
		w.group(path)
		return
	}
	parsed, err := skill.ParseSkillDir(path)
	if err != nil {
		if message, unreadable := readFailure(err); unreadable {
			w.fail(path, message)
		} else {
			w.unparsed = append(w.unparsed, path)
			w.group(path)
		}
		return
	}
	w.skills = append(w.skills, convert(parsed, path))
}

// readFailure tells a manifest that could not be read from one that was read and
// is malformed (bad UTF-8 and a directory in its place count as read).
func readFailure(err error) (string, bool) {
	var failure *skill.Error
	if !errors.As(err, &failure) || failure.Kind != skill.ErrIO {
		return "", false
	}
	cause := errors.Unwrap(failure) // nil for bad UTF-8
	return failure.Detail, cause != nil && !errors.Is(cause, syscall.EISDIR)
}

type marker int

const (
	markerAbsent  marker = iota
	markerPresent        // a root SKILL.md or skill.md file, links followed
	markerUnknown        // the probe could not tell, usually permissions
)

func rootMarker(entry string) marker {
	answer := markerAbsent
	for _, name := range []string{"SKILL.md", "skill.md"} {
		info, err := os.Stat(paths.Join(entry, name))
		switch {
		case err == nil && info.Mode().IsRegular():
			return markerPresent
		case err != nil && !absent(err):
			answer = markerUnknown
		}
	}
	return answer
}

// convert is what discovery keeps of a parsed skill found at path.
func convert(parsed skill.Skill, path string) model.Skill {
	out := model.Skill{
		Name:        parsed.Name,
		Enabled:     true,
		Description: &parsed.Description,
		Author:      parsed.Author,
		Version:     parsed.Version,
		Tools:       []string{},
		SourcePath:  located(path),
	}
	if parsed.Content != "" {
		out.Content = &parsed.Content
	}
	if parsed.AllowedTools != nil {
		for tool := range strings.SplitSeq(*parsed.AllowedTools, ",") {
			out.Tools = append(out.Tools, strings.TrimSpace(tool))
		}
	}
	if isLink(path) {
		if resolved, err := paths.Canonicalize(path); err == nil {
			out.CanonicalPath = located(resolved)
		}
	}
	return out
}

// located is the marker of the skill in dir. nil without a home, as Rust, which
// writes these paths relative to it.
func located(dir string) *string {
	if paths.Home() == "" {
		return nil
	}
	path := strings.ToValidUTF8(paths.Join(dir, "SKILL.md"), "\uFFFD")
	return &path
}

// Root is the folder a discovered skill lives in, its link followed: the inverse
// of convert. "" without a home.
func Root(s model.Skill) string {
	marker := s.CanonicalPath
	if marker == nil {
		marker = s.SourcePath
	}
	if marker == nil {
		return ""
	}
	return strings.TrimSuffix(*marker, string(os.PathSeparator)+"SKILL.md")
}
