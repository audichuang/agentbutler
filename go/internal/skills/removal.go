package skills

// Planning, judging and executing the removal of one skill: which entries go,
// which stay for another reader, and whether that takes anything away.

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/paste"
	"github.com/audichuang/agentbutler/go/internal/paths"
	"github.com/audichuang/agentbutler/go/internal/settings"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
	"github.com/audichuang/agentbutler/go/internal/skill/sanitize"
)

// AgentSkills is what one agent discovers, for the questions asked of every
// agent.
type AgentSkills struct {
	Agent  model.AgentType
	Skills []model.Skill
}

// Remover is what a skill removal needs from its caller.
type Remover struct {
	Mutation
	// LoadAll reads every agent's skills in Scope, an unreadable one as empty.
	LoadAll func() []AgentSkills
	// Over is the same Remover with Load and LoadAll reading through the given
	// Reads; nil when they cannot, and every question then reads the disk.
	Over  func(*Reads) Remover
	reads *Reads
	// previewed is, with two copies of the skill, all that the commit may delete.
	previewed []string
	// shown is every path the preflight listed: a real folder not in it stays.
	shown []string
	// hidden are real folders of the agents asked for that a shared link hides from
	// them: kept, so what is left there does not refuse the delete.
	hidden []string
	// InstalledOnly is for a caller that lists no other agents: one that is turned
	// on and not installed keeps no shared link, as nobody could name it.
	InstalledOnly bool
}

// ownDirs are where agent's own link or folder is: the slot, and that of 0.1.15.
func (r Remover) ownDirs(agent model.AgentType) []string {
	return []string{referrerDir(agent, r.Scope), agents.Get(agent).SkillFormerPath(r.root(), r.resources())}
}

// fresh is r with nothing read yet. What was read before the lock, or before a
// write, must not decide what is deleted after it.
func (r Remover) fresh() Remover {
	if r.Over != nil {
		r.reads = &Reads{}
		over := r.Over(r.reads)
		r.Load, r.LoadAll = over.Load, over.LoadAll
	}
	return r
}

func (r Remover) root() string { return r.Scope.ProjectRoot }

func (r Remover) resources() model.ResourceScope { return resourceScope(r.Scope) }

// disabled is the agents the user turned off; an unreadable file turns none off.
func (r Remover) disabled() []model.AgentType {
	off, _, err := settings.ReadDisabled()
	if err != nil {
		r.Log.Warnf("ignoring unreadable agent settings in %q: %v", paths.Native(paths.AppDataDir()), err)
	}
	return off
}

func readPaths(agent model.AgentType, root string, scope model.ResourceScope) []string {
	return agents.Get(agent).SkillReadPaths(root, scope)
}

// ── paths ───────────────────────────────────────────────────────────────────

func has(list []string, path string) bool {
	return slices.ContainsFunc(list, func(p string) bool { return paths.Same(p, path) })
}

func addPath(list []string, path string) []string {
	if has(list, path) {
		return list
	}
	return append(list, path)
}

// containedIn reports whether what target resolves to lies in one of roots, and
// with strictly, is none of them.
func containedIn(target string, roots []string, strictly bool) bool {
	real, err := paths.Canonicalize(target)
	if err != nil {
		return false
	}
	inside := false
	for _, root := range roots {
		if c, err := paths.Canonicalize(root); err == nil {
			root = c
		}
		if strictly && paths.Same(real, root) {
			return false
		}
		inside = inside || paths.Within(real, root)
	}
	return inside
}

// discoveredEntry is the directory discovery listed a skill at, links unresolved.
func discoveredEntry(s model.Skill) (string, bool) {
	if s.SourcePath == nil {
		return "", false
	}
	return paths.Parent(*s.SourcePath), true
}

// entryPaths lists every entry under dir without parsing any, recursing into
// real directories only; unlisted says the list may be short.
func entryPaths(dir string, recurse bool) (out []string, unlisted bool) {
	entries, err := paths.ReadDir(dir)
	if err != nil && !absent(err) {
		unlisted = true
	}
	for _, entry := range entries {
		path := paths.Join(dir, entry.Name())
		out = append(out, path)
		if !recurse {
			continue
		}
		info, err := os.Lstat(path)
		switch {
		case err == nil && info.IsDir():
			more, short := entryPaths(path, true)
			out, unlisted = append(out, more...), unlisted || short
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			unlisted = true
		}
	}
	return out, unlisted
}

// partialSkills is what dir shows, and whether it may hold more.
func (r *Reads) partialSkills(dir string) ([]model.Skill, bool) {
	w := r.walk(dir)
	return w.skills, w.unlisted
}

// masterSkills is every Master in store, or an error: a partial list cannot
// answer "not there".
func masterSkills(store string) ([]model.Skill, error) {
	w := walker{skipHidden: true}
	w.dir(store)
	if w.failure != nil {
		return nil, w.failure
	}
	sortByName(w.skills)
	return w.skills, nil
}

func referrerCandidates(dir, safe string) ([]string, bool) {
	out, unlisted := entryPaths(dir, true)
	return addPath(out, paths.Join(dir, safe)), unlisted
}

// candidateEntries is the slot plus every entry discovery lists under name.
func (r *Reads) candidateEntries(dir, name, safe string) ([]string, bool) {
	return r.listedEntries([]string{paths.Join(dir, safe)}, dir, name)
}

// listedEntries adds every entry of dir that discovery lists under name.
func (r *Reads) listedEntries(out []string, dir, name string) ([]string, bool) {
	found, unlisted := r.partialSkills(dir)
	for _, s := range found {
		switch entry, ok := discoveredEntry(s); {
		case !ok || s.Name != name:
		case misspelled(entry, dir):
			unlisted = true
		default:
			out = addPath(out, entry)
		}
	}
	return out, unlisted
}

// misspelled reports that entry may not be where the skill is: discovery writes
// what is not UTF-8 in a name as U+FFFD, which another folder can be called.
// The part up to one of dirs did not come from there.
func misspelled(entry string, dirs ...string) bool {
	return strings.Contains(entry, "\uFFFD") && !slices.ContainsFunc(dirs, func(dir string) bool {
		rest, ok := paths.StripPrefix(entry, dir)
		return ok && !strings.Contains(rest, "\uFFFD")
	})
}

// ── does the removal take anything away? ────────────────────────────────────

type readEffect struct {
	survivors           []string
	changed, incomplete bool
}

// readEffectAfter asks discovery what readDirs still serve under name once
// deleting is gone. Every "did that take anything away" goes through it.
func (r *Reads) readEffectAfter(readDirs []string, name string, deleting []string) readEffect {
	doomed := make([]string, len(deleting))
	for i, path := range deleting {
		doomed[i] = entryIdentity(path)
	}
	before, after := map[string]bool{}, map[string]bool{}
	var out readEffect
	for _, dir := range readDirs {
		found, unlisted := r.partialSkills(dir)
		out.incomplete = out.incomplete || unlisted
		for _, s := range found {
			entry, ok := discoveredEntry(s)
			if !ok || s.Name != name {
				continue
			}
			real := paths.ResolveExisting(entry)
			before[real] = true
			id := entryIdentity(entry)
			if slices.ContainsFunc(doomed, func(d string) bool { return paths.Within(id, d) }) {
				continue
			}
			if !after[real] {
				after[real] = true
				out.survivors = append(out.survivors, entry)
			}
		}
	}
	out.changed = len(before) != len(after)
	return out
}

// ── readers ─────────────────────────────────────────────────────────────────

// readersOutside lists the agents outside requested that read dir.
func (r Remover) readersOutside(dir string, requested []model.AgentType, includeDisabled bool) []model.AgentType {
	disabled := r.disabled()
	target := paths.ResolveExisting(dir)
	var out []model.AgentType
	for _, d := range agents.All {
		if !includeDisabled && slices.Contains(disabled, d.ID) || slices.Contains(requested, d.ID) {
			continue
		}
		if slices.ContainsFunc(readPaths(d.ID, r.root(), r.resources()), func(read string) bool {
			return paths.Within(target, paths.ResolveExisting(read))
		}) {
			out = append(out, d.ID)
		}
	}
	return out
}

func (r Remover) slotReaders(dir string) int { return len(r.readersOutside(dir, nil, true)) }

// unselectedReaderNeeds reports whether an agent outside the request would lose
// the skill with the Referrer in dir. A copy of its own that is not master counts
// as losing it: the agent would switch to other text.
func (r Remover) unselectedReaderNeeds(dir, name, master string, requested []model.AgentType, deleting []string) bool {
	// Disabled agents count here: the initiator may itself be disabled.
	if r.slotReaders(dir) < 2 {
		return false
	}
	return slices.ContainsFunc(r.readersOutside(dir, requested, false), func(agent model.AgentType) bool {
		effect := r.reads.readEffectAfter(readPaths(agent, r.root(), r.resources()), name, deleting)
		return effect.incomplete || r.inUse(agent) && !slices.ContainsFunc(effect.survivors, func(entry string) bool {
			return master == "" || paths.Same(paths.ResolveExisting(entry), paths.ResolveExisting(master))
		})
	})
}

// inUse leaves out, for who never chose which agents to manage, those that are
// not installed: most read the shared folder, and what is not here loses nothing.
func (r Remover) inUse(agent model.AgentType) bool {
	_, configured, err := settings.ReadDisabled()
	return !r.InstalledOnly && (configured || err != nil) || agents.Get(agent).OnThisMachine()
}

// warnUndetected says that a shared link also serves agents this machine shows no
// trace of, such as one used only as an editor's extension.
func (r Remover) warnUndetected(name string, removing []string, request RemovalRequest) {
	if _, configured, err := settings.ReadDisabled(); request.AllAgents || configured || err != nil {
		return
	}
	for _, path := range removing {
		dir := paths.Parent(path)
		if slices.ContainsFunc(r.readersOutside(dir, request.Agents, false), func(a model.AgentType) bool { return !r.inUse(a) }) {
			r.Log.Warnf("%s is shared: an agent that reads it and was not found on this machine loses '%s' too. "+
				"To see which read it, run `agentbutler coverage`", paths.Native(dir), name)
		}
	}
}

// externalReferrer finds a link in dirs that reaches targetDir. Links ignore
// accepts are collected in ignored instead.
func (r *Reads) externalReferrer(targetDir string, dirs []string, name string, ignore func(string) bool, ignored *[]string) (string, bool) {
	for _, link := range r.referrers(targetDir, dirs, name) {
		if link.unsure || !ignore(link.path) {
			return link.path, true
		}
		if ignored != nil {
			*ignored = addPath(*ignored, link.path)
		}
	}
	return "", false
}

// referrer is a link that reaches a folder, or, unsure, what could not be asked.
type referrer struct {
	path   string
	unsure bool
}

// referrers are the links in dirs that reach targetDir, up to the first entry
// that could not be asked.
func (r *Reads) referrers(targetDir string, dirs []string, name string) []referrer {
	if r == nil {
		return findReferrers(targetDir, dirs, name)
	}
	key := strings.Join(append([]string{targetDir, name}, dirs...), "\x00")
	found, ok := r.links[key]
	if !ok {
		if r.links == nil {
			r.links = map[string][]referrer{}
		}
		found = findReferrers(targetDir, dirs, name)
		r.links[key] = found
	}
	return found
}

func findReferrers(targetDir string, dirs []string, name string) (out []referrer) {
	target, err := paths.Canonicalize(targetDir)
	if err != nil {
		return nil
	}
	safe := sanitize.Name(name)
	for _, dir := range dirs {
		entries, unlisted := referrerCandidates(dir, safe)
		if unlisted {
			return append(out, referrer{dir, true})
		}
		for _, entry := range entries {
			if _, err := os.Lstat(entry); err != nil {
				if absent(err) {
					continue
				}
				listed, short := entryPaths(paths.Parent(entry), false)
				leaf := paths.FileName(entry)
				if !short && !slices.ContainsFunc(listed, func(p string) bool {
					return paths.FileName(p) == leaf
				}) {
					continue
				}
				return append(out, referrer{entry, true})
			}
			if !isLink(entry) {
				continue
			}
			real, err := paths.Canonicalize(entry)
			switch {
			case err == nil && paths.Same(real, target):
				out = append(out, referrer{entry, false})
			case err != nil && !errors.Is(err, fs.ErrNotExist):
				return append(out, referrer{entry, true})
			}
		}
	}
	return out
}

// ── git ─────────────────────────────────────────────────────────────────────

func gitTrackedHint(path string) string {
	return paths.Native(path) + " is tracked by git, so the rename leaves it as it is, under the old name; " + leftOver
}

// leftOver is the way on for a folder that a rename leaves. A delete asks no git.
const leftOver = "rename it there yourself, or delete the skill of the old name if you no longer want it"

// gitKeeps says why a rename leaves a real folder of a shared store alone: git
// tracks it, or cannot tell. "" when it may go.
func (r Remover) gitKeeps(dir string) string {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || !r.universalMaster(dir) {
		return ""
	}
	switch gitTracked(dir) {
	case gitYes:
		return gitTrackedHint(dir)
	case gitUndecided:
		return gitUndecidedHint(dir)
	}
	return ""
}

func gitUndecidedHint(path string) string {
	return "could not tell whether git tracks " + paths.Native(path) + " (git missing, unusable repository or timed out), so the rename leaves it as it is, " +
		"under the old name; " + leftOver
}

// ── why one agent's delete keeps a directory ────────────────────────────────

type keepKind int

const (
	keepNone keepKind = iota
	keepMaster
	keepReferrer
)

func (r Remover) universalMaster(dir string) bool {
	return containedIn(dir, storeRoots(r.root()), true)
}

// linkOwnedByRequested: the link sits in a requested agent's private directory,
// so it goes with what it points at.
func (r Remover) linkOwnedByRequested(link string, requested []model.AgentType) bool {
	if len(requested) == 0 {
		return false
	}
	parent := paths.Parent(link)
	real := paths.ResolveExisting(parent)
	var stores []string
	for _, store := range storeRoots(r.root()) {
		stores = append(stores, paths.ResolveExisting(store))
	}
	private := slices.ContainsFunc(requested, func(agent model.AgentType) bool {
		return slices.ContainsFunc(readPaths(agent, r.root(), r.resources()), func(dir string) bool {
			dir = paths.ResolveExisting(dir)
			return !slices.ContainsFunc(stores, func(s string) bool { return paths.Within(dir, s) }) && paths.Within(real, dir)
		})
	})
	return private && len(r.readersOutside(parent, requested, false)) == 0
}

// releasePaths is dir followed by the inbound links the request owns.
func (r Remover) releasePaths(dir string, dirs, roots []string, name string, requested []model.AgentType) []string {
	var links []string
	r.reads.externalReferrer(dir, dirs, name, func(link string) bool { return r.linkOwnedByRequested(link, requested) }, &links)
	out := []string{dir}
	for _, link := range links {
		if entryExists(link) && !has(out, link) && containedIn(paths.Parent(link), roots, false) {
			out = append(out, link)
		}
	}
	return out
}

func (r Remover) keepReason(dir string, dirs []string, name string, requested []model.AgentType) (keepKind, string) {
	var stores []string
	for _, store := range storeRoots(r.root()) {
		if paths.FileName(store) == paths.SkillStore {
			stores = append(stores, store)
		}
	}
	if containedIn(dir, stores, true) {
		return keepMaster, ""
	}
	if link, ok := r.reads.externalReferrer(dir, dirs, name, func(link string) bool { return r.linkOwnedByRequested(link, requested) }, nil); ok {
		return keepReferrer, link
	}
	if len(requested) > 0 && len(r.readersOutside(dir, requested, false)) > 0 {
		return keepMaster, ""
	}
	if len(requested) == 0 && r.universalMaster(dir) {
		return keepMaster, ""
	}
	return keepNone, ""
}

// ── planning ────────────────────────────────────────────────────────────────

type removalPlan struct {
	symlinks                             bool
	paths, skipped, stillReadFrom        []string
	needsConfirm, masterKept, incomplete bool
	hints                                []string // why git keeps some of skipped
	unneeded                             []string // of skipped, links that no kept link runs through
	others                               []string // folders of the skill's name, or links, that are not that skill
	explicit                             bool     // every copy goes, or the one folder the request names
}

// allSkillDirs is the union of every agent's read directories in the scope.
func allSkillDirs(root string, scope model.ResourceScope) []string {
	var out []string
	for _, d := range agents.All {
		for _, dir := range readPaths(d.ID, root, scope) {
			out = addPath(out, dir)
		}
	}
	return out
}

// unmanagedDirs are those no managed or requested agent reads: nothing inside
// them is aghub's to remove.
func (r Remover) unmanagedDirs(dirs []string, requested []model.AgentType) []string {
	disabled := r.disabled()
	if len(disabled) == 0 {
		return nil
	}
	var managed []string
	for _, d := range agents.All {
		if slices.Contains(disabled, d.ID) && !slices.Contains(requested, d.ID) {
			continue
		}
		managed = append(managed, readPaths(d.ID, "", model.GlobalOnly)...)
		if r.root() != "" {
			managed = append(managed, readPaths(d.ID, r.root(), model.ProjectOnly)...)
		}
	}
	return slices.DeleteFunc(slices.Clone(dirs), func(dir string) bool { return has(managed, dir) })
}

// removalRoots are where this removal may delete: a project one never follows a
// link of the project into a global skills folder.
func (r Remover) removalRoots(dirs []string) []string {
	if r.root() == "" {
		return allowedRoots(dirs, "")
	}
	stores := allowedRoots(nil, "")
	global := allowedRoots(allSkillDirs("", model.GlobalOnly), "")
	project := paths.ResolveExisting(r.root())
	return slices.DeleteFunc(allowedRoots(dirs, r.root()), func(root string) bool {
		return has(stores, root) || !paths.Within(root, project) &&
			slices.ContainsFunc(global, func(dir string) bool { return paths.Within(root, dir) })
	})
}

// GlobalAdvice says where to delete a skill that a project removal keeps because
// the project's skills folder links to a global one, "" when held names no such path.
func (r Remover) GlobalAdvice(name string, held []string, requested []model.AgentType) string {
	if r.root() == "" {
		return ""
	}
	project, global := paths.ResolveExisting(r.root()), allowedRoots(allSkillDirs("", model.GlobalOnly), "")
	var disabled []string // --all-agents leaves them out unless they are named
	for _, id := range requested {
		if !r.Managed(id) {
			disabled = append(disabled, string(id))
		}
	}
	for _, path := range held {
		if !paths.Within(path, r.root()) {
			continue // a Master a link of the project leads to: only the link is asked for
		}
		dir := paths.ResolveExisting(paths.Parent(path))
		if !paths.Within(dir, project) && has(global, dir) {
			return "it is in the global skills folder " + paths.Native(dir) + ", which a skills folder of this project links to. " +
				"To delete it there, for every project, run `" + paste.DeleteGlobalSkill(name, disabled) + "`"
		}
	}
	return ""
}

func (r Remover) plan(s model.Skill, ownDirs, dirs []string, allAgents bool, requested []model.AgentType) removalPlan {
	roots := r.removalRoots(dirs)
	safe := sanitize.Name(s.Name)
	var unmanaged []string
	if allAgents {
		unmanaged = r.unmanagedDirs(dirs, requested)
		if fork, _ := r.misplaced(s.Name, ShapeForkedCopy); fork != "" {
			// Agents load one copy or the other: whichever s is, both go, each only
			// when no agent that is left out links it.
			plan := r.planCopy(s, safe, dirs, unmanaged, roots, true, requested)
			plan = r.withMaster(plan, s.Name, fork, dirs, roots, unmanaged)
			master, err := storedMaster(s.Name, r.Scope)
			if err != nil {
				plan.others = append(plan.others, r.masterPath(s.Name)) // not proven to be this skill
				return plan
			}
			return r.withMaster(plan, s.Name, master, dirs, roots, unmanaged)
		}
	}
	if s.CanonicalPath == nil {
		return r.planCopy(s, safe, dirs, unmanaged, roots, allAgents, requested)
	}
	if target := Root(s); !allAgents && target != "" && !isLink(target) && paths.IsDir(target) && r.universalMaster(target) &&
		containedIn(target, roots, false) && len(requested) > 0 {
		if kind, _ := r.keepReason(target, dirs, s.Name, requested); kind == keepNone {
			return r.planRelease(target, roots, dirs, s.Name, requested)
		}
	}
	return r.planLinks(s, safe, ownDirs, dirs, roots, allAgents, unmanaged, requested)
}

// linkAllowed reports whether a link at entry (resolving to targetReal, "" if
// unresolvable) may be unlinked by this removal: either its parent lies in
// roots, or it leads into the project's own .agentbutler or .agents/skills.
func (r Remover) linkAllowed(entry, targetReal string, roots []string) bool {
	if containedIn(paths.Parent(entry), roots, false) {
		return true
	}
	if r.root() == "" || targetReal == "" {
		return false
	}
	return slices.ContainsFunc([]string{MasterStoreDir(r.Scope), paths.Join(r.root(), ".agents/skills")}, func(store string) bool {
		if store == "" || isLink(store) {
			return false
		}
		real, err := paths.Canonicalize(store)
		return err == nil && paths.Within(real, paths.ResolveExisting(r.root())) && paths.Within(targetReal, real) && !paths.Same(targetReal, real)
	})
}

// planLinks removes Referrers, and the Master only when no one is left.
func (r Remover) planLinks(s model.Skill, safe string, ownDirs, dirs, roots []string, allAgents bool, unmanaged []string,
	requested []model.AgentType) removalPlan {
	master := Root(s)
	masterReal := ""
	if master != "" {
		masterReal, _ = paths.Canonicalize(master)
	}
	var plan removalPlan
	plan.symlinks, plan.needsConfirm = true, true
	var otherRefs, unresolvable, targetedAnything, referrerKept bool
	type held struct{ dir, entry string }
	var targetedEntries []held
	var holders []string

	for _, dir := range dirs {
		// Parses every skill of dir, which only an entry that does not resolve needs.
		named := sync.OnceValue(func() []string {
			found, _ := r.reads.candidateEntries(dir, s.Name, safe)
			return found
		})
		entries, unlisted := referrerCandidates(dir, safe)
		plan.incomplete = plan.incomplete || unlisted
		if unlisted {
			otherRefs = true
			plan.skipped = addPath(plan.skipped, dir)
		}
		targeted := allAgents && !has(unmanaged, dir) || has(ownDirs, dir)
		for _, entry := range entries {
			if _, err := os.Lstat(entry); err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					otherRefs = true
					if has(named(), entry) {
						plan.skipped = append(plan.skipped, entry)
					}
				}
				continue
			}
			real, err := paths.Canonicalize(entry)
			switch {
			case err != nil:
				if isLink(entry) && targeted && has(named(), entry) {
					if !r.linkAllowed(entry, "", roots) {
						// Nothing is read through it, so it keeps no Master.
						otherRefs = otherRefs || !errors.Is(err, fs.ErrNotExist)
						plan.skipped = addPath(plan.skipped, entry)
						continue
					}
					if !allAgents {
						targetedEntries = append(targetedEntries, held{dir, entry})
					}
					plan.paths = append(plan.paths, entry)
					targetedAnything = true
				}
				unresolvable = unresolvable || !errors.Is(err, fs.ErrNotExist)
			case masterReal != "" && paths.Same(real, masterReal):
				if !targeted {
					otherRefs = true
					holders = append(holders, entry)
					continue
				}
				if isLink(entry) && !r.linkAllowed(entry, real, roots) {
					otherRefs = true
					plan.skipped = addPath(plan.skipped, entry)
					continue
				}
				if !allAgents {
					targetedEntries = append(targetedEntries, held{dir, entry})
				}
				if isLink(entry) {
					plan.paths = append(plan.paths, entry)
				}
				targetedAnything = true
			}
		}
	}

	if slices.ContainsFunc(holders, func(holder string) bool { return chainPasses(holder, plan.paths) }) {
		referrerKept = true
		for _, path := range plan.paths {
			if !slices.ContainsFunc(holders, func(holder string) bool { return chainPasses(holder, []string{path}) }) {
				plan.unneeded = append(plan.unneeded, path)
			}
			plan.skipped = addPath(plan.skipped, path)
		}
		plan.paths = nil
	}

	if !allAgents && len(targetedEntries) > 0 {
		deleting := slices.Clone(plan.paths)
		if master != "" {
			deleting = append(deleting, master)
		}
		for _, t := range targetedEntries {
			if r.unselectedReaderNeeds(t.dir, s.Name, master, requested, deleting) {
				otherRefs, referrerKept = true, true
				plan.skipped = addPath(plan.skipped, t.entry)
				plan.paths = slices.DeleteFunc(plan.paths, func(p string) bool { return paths.Same(p, t.entry) })
			}
		}
	}

	if master != "" {
		switch {
		case otherRefs || unresolvable:
			plan.skipped = append(plan.skipped, master)
		case !targetedAnything && !allAgents:
		case containedIn(master, roots, false):
			plan.paths = append(plan.paths, master)
		default:
			plan.skipped = append(plan.skipped, master) // out of tree: never removed
		}
	}

	plan.masterKept = referrerKept || allAgents && len(plan.paths) == 0 && len(plan.skipped) > 0
	return plan
}

// chainPasses reports whether link reaches its end through one of links.
func chainPasses(link string, links []string) bool {
	if len(links) == 0 {
		return false
	}
	wanted := make([]string, len(links))
	for i, l := range links {
		wanted[i] = entryIdentity(l)
	}
	if has(wanted, entryIdentity(link)) {
		return true
	}
	for hop, n := link, 0; n < 40; n++ {
		next, ok := oneHopTarget(hop)
		if !ok {
			break
		}
		if hop = next; has(wanted, entryIdentity(hop)) {
			return true
		}
	}
	return false
}

func pushContained(path string, roots []string, plan *removalPlan) {
	if containedIn(path, roots, false) {
		plan.paths = append(plan.paths, path)
	} else {
		plan.skipped = append(plan.skipped, path)
	}
}

// planCopy removes real directories: a skill that is not linked from a Master.
func (r Remover) planCopy(s model.Skill, safe string, dirs, unmanaged, roots []string, allAgents bool,
	requested []model.AgentType) removalPlan {
	if allAgents {
		var others []string
		plan := r.planCopies(dirs, unmanaged, roots, func(dir string) ([]string, bool) {
			slot := paths.Join(dir, safe)
			entries, unlisted := r.reads.listedEntries(nil, dir, s.Name)
			switch {
			case slices.ContainsFunc(entries, func(entry string) bool { return paths.SameFile(entry, slot) }):
				entries = append([]string{slot}, entries...)
			case paths.Exists(slot):
				others = append(others, slot)
			}
			return entries, unlisted
		})
		plan.others = others
		return plan
	}
	var plan removalPlan

	target := Root(s)
	if target == "" || !paths.Exists(target) {
		return plan
	}
	if misspelled(target, dirs...) {
		plan.skipped = []string{target}
		return plan
	}
	kind, link := r.keepReason(target, dirs, s.Name, requested)
	switch kind {
	case keepNone:
		return r.planRelease(target, roots, dirs, s.Name, requested)
	case keepMaster:
		plan.masterKept = true
		plan.skipped = append(plan.skipped, target)
	case keepReferrer:
		if r.universalMaster(target) {
			plan.masterKept = true
			plan.skipped = append(plan.skipped, target, link)
		} else {
			r.Log.Warnf("keeping %s: %s still references it", paths.Native(target), paths.Native(link))
			plan.skipped = append(plan.skipped, target)
		}
	}
	return plan
}

// planCopies removes what entriesOf names in every managed agent's folders.
func (r Remover) planCopies(dirs, unmanaged, roots []string, entriesOf func(dir string) ([]string, bool)) removalPlan {
	plan := removalPlan{needsConfirm: true}
	for _, dir := range dirs {
		if has(unmanaged, dir) {
			continue
		}
		entries, unlisted := entriesOf(dir)
		plan.incomplete = plan.incomplete || unlisted
		if unlisted {
			plan.skipped = addPath(plan.skipped, dir)
		}
		for _, entry := range entries {
			if !paths.Exists(entry) || has(plan.paths, entry) {
				continue
			}
			pushContained(entry, roots, &plan)
		}
	}
	return plan
}

// planRename is what a rename takes of the old name everywhere: its copies, and
// the Master with the links to it. Unlike a delete it leaves other content in the
// folder of that name alone, and what git tracks: nobody asked to lose that. From a
// project it reaches the global stores too, as in Rust.
func (r Remover) planRename(name string) (plan removalPlan, master string, roots []string) {
	dirs := AgentSkillDirs(r.Scope)
	roots = allowedRoots(dirs, r.root())
	unmanaged := r.unmanagedDirs(dirs, nil)
	plan = r.planCopies(dirs, unmanaged, roots, func(dir string) ([]string, bool) { return r.reads.listedEntries(nil, dir, name) })
	plan.paths = slices.DeleteFunc(plan.paths, func(path string) bool {
		hint := r.gitKeeps(path)
		if hint != "" {
			plan.hints, plan.skipped = append(plan.hints, hint), append(plan.skipped, path)
		}
		return hint != ""
	})
	if master, _ = storedMaster(name, r.Scope); master == "" {
		return plan, "", roots // or not proven to be this skill
	}
	return r.withMaster(plan, name, master, dirs, roots, unmanaged), master, roots
}

// withMaster is plan, which takes copies, with the Master and the links to it.
func (r Remover) withMaster(plan removalPlan, name, master string, dirs, roots, unmanaged []string) removalPlan {
	marker := paths.Join(master, "SKILL.md")
	links := r.planLinks(model.Skill{Name: name, SourcePath: &marker}, sanitize.Name(name), nil, dirs, roots, true, unmanaged, nil)
	plan.incomplete = plan.incomplete || links.incomplete
	// Unlike a delete, which keeps them all, as in Rust.
	links.paths = append(links.paths, links.unneeded...)
	links.skipped = slices.DeleteFunc(links.skipped, func(path string) bool { return has(links.unneeded, path) })
	// A folder of agents can be the store itself.
	real := paths.ResolveExisting(master)
	plan.paths = slices.DeleteFunc(plan.paths, func(path string) bool {
		return has(links.skipped, path) || has(links.skipped, master) && !isLink(path) && paths.Same(paths.ResolveExisting(path), real)
	})
	for _, path := range links.paths {
		plan.paths = addPath(plan.paths, path)
	}
	for _, path := range links.skipped {
		plan.skipped = addPath(plan.skipped, path)
	}
	return plan
}

// planRelease deletes a directory nobody outside the request reads.
func (r Remover) planRelease(target string, roots, dirs []string, name string, requested []model.AgentType) removalPlan {
	plan := removalPlan{needsConfirm: r.universalMaster(target)}
	if containedIn(target, roots, false) {
		plan.paths = r.releasePaths(target, dirs, roots, name, requested)
	} else {
		plan.skipped = []string{target}
	}
	return plan
}

// ── verdict ─────────────────────────────────────────────────────────────────

type verdictKind int

const (
	verdictRemoved verdictKind = iota
	verdictKept
	verdictRefused
	verdictPartial
	verdictLockOnly
	verdictAbsent
)

type verdict struct {
	kind   verdictKind
	held   []string // what a kept skill is still read from
	reason string   // why a removal is refused
	path   string   // and for which path
}

func (v verdict) masterKept() bool { return v.kind == verdictKept || v.kind == verdictRefused }

// evaluate decides whether the planned removal (with what earlier rows of the
// same batch take) does anything, keeps the skill, or must be refused.
func (r Remover) evaluate(plan *removalPlan, name string, readDirs, prior, dirs []string, allAgents bool,
	requested []model.AgentType) verdict {
	deleting := append(slices.Clone(plan.paths), prior...)
	effect := r.reads.readEffectAfter(readDirs, name, deleting)
	if len(deleting) > len(plan.paths) && !effect.incomplete && (effect.changed || len(effect.survivors) == 0) {
		plan.masterKept = false
	}
	if effect.changed {
		for _, survivor := range effect.survivors {
			plan.skipped = addPath(plan.skipped, survivor)
		}
	}
	unmanaged := r.unmanagedDirs(dirs, requested)

	var still []string
	for _, path := range append(slices.Clone(effect.survivors), plan.skipped...) {
		still = addPath(still, path)
	}
	reported := !plan.masterKept && !slices.ContainsFunc(effect.survivors, func(survivor string) bool {
		real := paths.ResolveExisting(survivor)
		return !slices.ContainsFunc(plan.skipped, func(kept string) bool { return paths.Same(paths.ResolveExisting(kept), real) })
	})
	sparedAll := reported && len(plan.paths) == 0 && len(effect.survivors) > 0
	blocks := len(effect.survivors) > 0 && !effect.changed && !sparedAll
	if allAgents {
		blocks = effect.incomplete || slices.ContainsFunc(effect.survivors, func(path string) bool { return !has(r.hidden, path) })
	}

	if blocks {
		where := paths.Native(strings.Join(still, ", "))
		var reason string
		if allAgents {
			reason = "skill still discoverable afterwards in: " + where
			var held []string
			for _, path := range still {
				if slices.ContainsFunc(unmanaged, func(dir string) bool { return paths.Within(path, dir) }) {
					held = append(held, path)
				}
			}
			if len(held) > 0 {
				reason += ". Read only by disabled agent(s), which --all-agents never touches: " + paths.Native(strings.Join(held, ", ")) +
					". Re-enable those agents or unlink these entries yourself, then retry"
			}
		} else {
			reason = "skill it reads from a location shared with other agents"
			if where != "" {
				reason += "; it is still served to this agent from: " + where
			}
			var outside []string
			for _, path := range append(slices.Clone(effect.survivors), plan.skipped...) {
				for _, id := range r.readersOutside(paths.Parent(path), requested, false) {
					if !slices.Contains(outside, string(id)) {
						outside = append(outside, string(id))
					}
				}
			}
			if here := slices.DeleteFunc(slices.Clone(outside), func(id string) bool { return !r.inUse(model.AgentType(id)) }); len(here) > 0 {
				outside = here
			}
			if plan.masterKept && len(outside) > 0 {
				reason += ". Also read there by agents not in this request: " + strings.Join(outside, ", ") +
					". Include them in the same request, or delete for every agent (--all-agents, which also unlinks it for them)"
			}
		}
		if advice := r.GlobalAdvice(name, still, requested); advice != "" {
			reason = "skill '" + name + "': " + advice
		}
		plan.masterKept = true
		plan.stillReadFrom = still
		refused := verdict{kind: verdictRefused, reason: reason}
		if len(still) > 0 {
			refused.path = still[0]
		}
		return refused
	}

	if sparedAll || plan.masterKept && len(plan.paths) == 0 {
		plan.masterKept = true
		return verdict{kind: verdictKept, held: still}
	}
	plan.masterKept = false
	return verdict{kind: verdictRemoved}
}

// SharedReaders is who else reads path, for a refusal over a shared folder.
func (r Remover) SharedReaders(path string, requested []model.AgentType) []model.RejectedTargetReader {
	readers := []model.RejectedTargetReader{}
	for _, id := range r.readersOutside(path, requested, true) {
		readers = append(readers, model.RejectedTargetReader{Agent: string(id), Managed: r.Managed(id)})
	}
	return readers
}

// refusedError is the one wording of a refusal. rejected are the agents it is
// about; requested are left out of the readers it names.
func (r Remover) refusedError(v verdict, allAgents bool, agent model.AgentType, rejected, requested []model.AgentType) error {
	operation := "remove for this agent alone"
	if allAgents {
		operation = "remove from every agent"
	}
	var readers []model.RejectedTargetReader
	var path *string
	if v.path != "" {
		path = &v.path
		readers = r.SharedReaders(v.path, requested)
	}
	kind := "shared"
	err := model.Unsupported("Cannot " + operation + " " + v.reason + " for " + string(agent) + " agent")
	for _, id := range rejected {
		err.Rejected = append(err.Rejected, model.RejectedTarget{Agent: string(id), Reason: v.reason,
			Kind: &kind, Path: path, Readers: readers})
	}
	return err
}

// ── shape guard ─────────────────────────────────────────────────────────────

// verifyRemovalShape refuses a removal while a Referrer could be the only copy
// of something. An explicit one lists each copy it takes, so a fork is no surprise.
func (r Remover) verifyRemovalShape(name string, explicit bool) error {
	at := func(path string, readers []string) string {
		if len(readers) > 0 {
			return paths.Native(path) + " (the skills directory of " + strings.Join(readers, ", ") + ")"
		}
		return paths.Native(path)
	}
	flag := scopeFlag(r.Scope)
	if path, readers := r.misplaced(name, ShapeForkedCopy); path != "" && !explicit {
		return model.Unsupported("Cannot remove skill '" + name + "': a forked copy at " + at(path, readers) + " — a real directory sits in the shared slot " +
			"where a link to the store belongs, and its content may exist nowhere else. Run `" + paste.Repair(flag, name) +
			"` first, or delete both copies for every agent (--all-agents).")
	}
	if path, readers := r.misplaced(name, ShapeAliasedMaster); path != "" {
		return model.Unsupported("Cannot remove skill '" + name + "': an aliased master at " + at(path, readers) + " — it IS the master reached through a " +
			"symlinked parent, so the \"duplicate\" is the only copy. Run `" + paste.Repair(flag, name) +
			"` first; deleting now could destroy content aghub cannot recover.")
	}
	return nil
}

// misplaced is a Referrer of name with that shape, "" for none, and the agents
// whose directory it is in. A fork counts in the shared slot only.
func (r Remover) misplaced(name string, want Shape) (at string, readers []string) {
	store := MasterStoreDir(r.Scope)
	if store == "" {
		return "", nil
	}
	safe := sanitize.Name(name)
	master := paths.Join(store, safe)
	sharedDir, slot := "", ""
	if base := r.root(); base != "" {
		sharedDir = paths.Join(base, ".agents/skills")
	} else if home := paths.Home(); home != "" {
		sharedDir = paths.Join(home, ".agents/skills")
	}
	if sharedDir != "" {
		slot = paths.Join(sharedDir, safe)
	}
	var order []string
	writers := map[string][]string{}
	for _, d := range agents.All {
		for _, dir := range r.ownDirs(d.ID) {
			if dir == "" {
				continue
			}
			path := paths.Join(dir, safe)
			if writers[path] == nil {
				order = append(order, path)
			}
			writers[path] = append(writers[path], string(d.ID))
		}
	}
	rows := order
	if sharedDir != "" {
		renamed, _ := r.reads.candidateEntries(sharedDir, name, safe)
		rows = append(rows, slices.DeleteFunc(renamed, func(p string) bool { return slot != "" && paths.Same(p, slot) })...)
	}
	for i, path := range rows {
		shared := i >= len(order) || slot != "" && paths.Same(path, slot)
		agentsOf := writers[path]
		if i >= len(order) {
			agentsOf = writers[slot]
		}
		if shape, _ := ClassifyShape(path, master); shape == want && (want != ShapeForkedCopy || shared) {
			return path, agentsOf
		}
	}
	return "", nil
}

// ── execution ───────────────────────────────────────────────────────────────

type removalOutcome struct {
	plan             removalPlan
	verdict          verdict
	executed, absent bool
	failed           []string
	prune            PruneStatus
}

// removeTree deletes a directory, links unlinked and never followed, stopping at
// the first failure so that no more is lost than has to be.
func removeTree(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		entries, err := paths.ReadDir(path)
		if err != nil {
			return err
		}
		// Its marker last: what a failure leaves still names the skill.
		slices.SortStableFunc(entries, func(a, b os.DirEntry) int {
			return cmp.Compare(strings.Count(a.Name(), "SKILL.md"), strings.Count(b.Name(), "SKILL.md"))
		})
		for _, entry := range entries {
			if err := removeTree(paths.Join(path, entry.Name())); err != nil {
				return err
			}
		}
	}
	return os.Remove(path)
}

type removalFailure struct {
	path string
	err  error
}

// undeletable is why some entry of the tree at path would stay, nil if none does.
func undeletable(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	var entries []os.DirEntry
	if info.IsDir() && !isLink(path) {
		if entries, err = paths.ReadDir(path); err != nil {
			return err
		}
		for _, entry := range entries {
			if err := undeletable(paths.Join(path, entry.Name())); err != nil {
				return err
			}
		}
	}
	return deletable(path, len(entries) > 0)
}

// parked is a folder to delete, moved aside where sweep finds it.
type parked struct{ real, backup, kept string }

func park(path string) (parked, error) {
	if err := undeletable(path); err != nil {
		return parked{real: paths.ResolveExisting(path)}, err
	}
	return moveAside(path)
}

func moveAside(path string) (parked, error) {
	p := parked{real: paths.ResolveExisting(path)}
	var err error
	if p.backup, err = uniqueTempDir(paths.Parent(path), backupPrefix); err != nil {
		return p, err
	}
	p.kept = paths.Join(p.backup, paths.FileName(path))
	if err = os.Rename(path, p.kept); err != nil {
		_ = os.Remove(p.backup)
	}
	return p, err
}

// beforeDrop is where a test makes a folder undeletable after it was parked.
var beforeDrop = func(string) {}

// drop deletes the folder for good, or puts what is left of it back at path.
func (p parked) drop(path string) error {
	stage, err := retire(p.backup)
	if err == nil {
		beforeDrop(stage)
		err = removeTree(stage)
	}
	if err != nil && os.Rename(paths.Join(stage, paths.FileName(p.kept)), path) == nil {
		_ = os.Remove(stage)
	}
	return err
}

// taken is a removal that can still be undone: its links are gone and its folders
// moved aside.
type taken struct {
	planned      []string
	aside        map[string]parked
	leads, texts map[string]string // of links: where they led, and as written
	gone, stays  map[string]bool
	held         []string // link targets that have to stay
	failed       []removalFailure
}

func (t *taken) fail(path string, err error) { t.failed = append(t.failed, removalFailure{path, err}) }

// executeRemoval deletes what was planned.
func executeRemoval(planned, roots []string) (removed, skipped []string, failed []removalFailure) {
	return take(planned, roots, park).drop()
}

// take takes away what was planned, folders with setAside. They go before the
// first link: one that cannot be deleted keeps its links, so that the skill, its
// lock entry and the next delete are as before.
func take(planned, roots []string, setAside func(string) (parked, error)) *taken {
	var stuck []string // folders that have to stay
	aside, leads, texts := map[string]parked{}, map[string]string{}, map[string]string{}
	gone, stays := map[string]bool{}, map[string]bool{}
	t := &taken{planned: planned, aside: aside, leads: leads, texts: texts, gone: gone, stays: stays}
	for _, path := range planned {
		if isLink(path) {
			leads[path] = paths.ResolveExisting(path)
			texts[path], _ = os.Readlink(path)
		}
	}
	for _, path := range planned {
		info, err := os.Lstat(path)
		switch {
		case err != nil:
			if !errors.Is(err, fs.ErrNotExist) {
				t.fail(path, err)
			}
		case leads[path] != "" || !info.IsDir():
		case !containedIn(path, roots, true):
			stays[path] = true
		default:
			p, err := setAside(path)
			if err != nil {
				stuck = append(stuck, p.real)
				t.fail(path, err)
				continue
			}
			aside[path] = p
		}
	}
	for _, path := range planned {
		target, link := leads[path]
		info, err := os.Lstat(path)
		if err != nil || !link && info.IsDir() {
			continue
		}
		if link && slices.ContainsFunc(stuck, func(d string) bool { return paths.Within(target, d) }) {
			stays[path] = true
			continue
		}
		if link {
			err = Unlink(path)
		} else {
			err = os.Remove(path)
		}
		if gone[path] = err == nil; err != nil {
			t.fail(path, err)
			if link {
				t.held = append(t.held, target)
			}
		}
	}
	return t
}

// hop is where link itself led, not the end of its chain: a junction made in its
// place has to lead there.
func (t *taken) hop(link string) string { return resolved(t.texts[link], link) }

// putBack undoes the removal. A folder that cannot be put back is kept and named.
func (t *taken) putBack(log output.Log) {
	// The last one first: it can hold one that was moved before it.
	for _, path := range slices.Backward(t.planned) {
		p, ok := t.aside[path]
		if !ok {
			continue
		}
		if err := os.Rename(p.kept, path); err != nil {
			log.Warnf("failed to put back '%s', which is kept at '%s': %s", paths.Native(path), paths.Native(p.kept), model.IOMessage(err))
			continue
		}
		_ = os.Remove(p.backup)
	}
	for path := range t.leads {
		if !t.gone[path] {
			continue
		}
		if err := createLink(t.texts[path], t.hop(path), path); err != nil {
			log.Warnf("failed to put back the link '%s' to '%s': %s", paths.Native(path), t.texts[path], model.IOMessage(err))
		}
	}
}

// drop deletes the folders for good.
func (t *taken) drop() (removed, skipped []string, failed []removalFailure) {
	aside, leads, gone, stays := t.aside, t.leads, t.gone, t.stays
	for _, path := range t.planned {
		p, ok := aside[path]
		if !ok {
			continue
		}
		var err error
		// A link that stayed must keep what it points at.
		if slices.ContainsFunc(t.held, func(t string) bool { return paths.Within(t, p.real) }) {
			stays[path] = true
			if err = os.Rename(p.kept, path); err == nil {
				_ = os.Remove(p.backup)
			}
		} else if err = p.drop(path); err == nil {
			gone[path] = true
		} else if paths.Exists(path) {
			// It stays, so its links do too, and the next delete finds it by them.
			for link, target := range leads {
				if gone[link] && paths.Within(target, p.real) && createLink(t.texts[link], t.hop(link), link) == nil {
					gone[link], stays[link] = false, true
				}
			}
		}
		if err != nil {
			t.fail(path, err)
		}
	}
	for _, path := range t.planned {
		if gone[path] {
			removed = append(removed, path)
		}
		if stays[path] {
			skipped = append(skipped, path)
		}
	}
	return removed, skipped, t.failed
}

// preview reports the plan without touching anything.
func (r Remover) preview(plan removalPlan, v verdict, name string) (removalOutcome, error) {
	if err := r.verifyRemovalShape(name, plan.explicit); err != nil {
		return removalOutcome{}, err
	}
	out := removalOutcome{plan: plan, verdict: v}
	if !v.masterKept() {
		out.prune = r.previewPrune(plan.paths)
	}
	return out, nil
}

// settle turns a judged plan into a preview, a refusal or a committed removal.
// The caller holds the mutation lock when executed.
func (r Remover) settle(plan removalPlan, v verdict, executed, allAgents bool, agent model.AgentType, roots []string,
	name string, requested ...model.AgentType) (removalOutcome, error) {
	if executed && v.kind == verdictRefused {
		return removalOutcome{}, r.refusedError(v, allAgents, agent, requested, requested)
	}
	if v.kind == verdictKept || !executed {
		return r.preview(plan, v, name)
	}
	layout := "Copy"
	if plan.symlinks {
		layout = "Symlink"
	}
	r.Log.Debugf("removing skill '%s' (layout=%s, all_agents=%t)", name, layout, allAgents)
	if err := r.verifyRemovalShape(name, plan.explicit); err != nil {
		return removalOutcome{}, err
	}
	removed, skipped, failed := executeRemoval(plan.paths, roots)
	for _, path := range skipped {
		r.Log.Warnf("skipped removal of '%s' (outside skills roots, or its directory could not be removed)", paths.Native(path))
	}
	for _, f := range failed {
		r.Log.Warnf("failed removal of '%s': %s", paths.Native(f.path), model.IOMessage(f.err))
	}
	plan.paths = removed
	plan.skipped = append(plan.skipped, skipped...)
	out := removalOutcome{executed: true}
	for _, f := range failed {
		out.failed = append(out.failed, f.path)
	}
	plan.skipped = append(plan.skipped, out.failed...)
	out.plan = plan
	out.prune = PruneScope(r.resources(), r.root())
	if len(failed) > 0 || len(skipped) > 0 {
		out.verdict.kind = verdictPartial
	}
	return out, nil
}

// hasLockEntry: the lock still names a skill that is gone from disk.
func (r Remover) hasLockEntry(name string) bool {
	_, ok := lock.Read(lock.For(r.root()))[name]
	return ok
}

// noop is the outcome for a skill that is not there.
func (r Remover) noop(name string) removalOutcome {
	v := verdict{kind: verdictAbsent}
	if r.hasLockEntry(name) {
		v.kind = verdictLockOnly
	}
	return removalOutcome{verdict: v, absent: true}
}
