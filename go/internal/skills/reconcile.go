package skills

// What a reconcile asks of the removal engine.

import (
	"github.com/audichuang/agentbutler/go/internal/skill/sanitize"
	"slices"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

// Lock takes the mutation lock of the scope until release.
func (m Mutation) Lock(op string) (release func(), err error) {
	held, err := m.guard(op)
	if err != nil {
		return nil, err
	}
	return held.Release, nil
}

// HoldersOf are the agents that discover name, an unreadable one included.
func (r Remover) HoldersOf(name string) []model.AgentType {
	holders, _ := r.holders(name, nil)
	return holders
}

// Slot is the folder agent has name in: the one older versions linked in only when
// that holds it and the present one does not.
func (r Remover) Slot(agent model.AgentType, name string) string {
	own := r.ownDirs(agent)
	for _, dir := range own {
		if dir != "" && entryExists(paths.Join(dir, sanitize.Name(name))) {
			return dir
		}
	}
	return own[0]
}

// Left are those of others who still find name once the entries of agents' own
// are gone, or whose folders cannot be read: who only reads the shared folder has
// nothing of its own to decide on.
func (r Remover) Left(name string, agents, others []model.AgentType) []model.AgentType {
	var gone []string
	for _, agent := range agents {
		for _, dir := range r.ownDirs(agent) {
			if dir != "" {
				gone = append(gone, r.reads.readEffectAfter([]string{dir}, name, nil).survivors...)
			}
		}
	}
	left := []model.AgentType{}
	for _, agent := range others {
		dirs := readPaths(agent, r.root(), r.resources())
		_, err := r.reads.Dirs(dirs)
		if effect := r.reads.readEffectAfter(dirs, name, gone); err != nil || effect.incomplete || len(effect.survivors) > 0 {
			left = append(left, agent)
		}
	}
	return left
}

// Holding is who has a skill, as the app asks before it deletes one.
type Holding struct {
	Managed []model.AgentType
	// Unmanaged would still have it once it is gone from Managed.
	Unmanaged []model.AgentType
	// Absent are not on this machine and would keep the skill on disk: a delete
	// names them, and nobody has to be asked. One with a copy that no installed
	// agent has is in Unmanaged.
	Absent []model.AgentType
}

// Holding sorts the agents that discover name.
func (r Remover) Holding(name string) Holding {
	h := Holding{Managed: []model.AgentType{}}
	var off, away []model.AgentType
	for _, agent := range r.HoldersOf(name) {
		switch {
		case !agents.Get(agent).OnThisMachine():
			away = append(away, agent)
		case r.Managed(agent):
			h.Managed = append(h.Managed, agent)
		default:
			off = append(off, agent)
		}
	}
	h.Unmanaged = r.Left(name, h.Managed, off)
	here := slices.Concat(h.Managed, off)
	finds := func(agent model.AgentType) readEffect {
		return r.reads.readEffectAfter(readPaths(agent, r.root(), r.resources()), name, nil)
	}
	var known []string // the folders installed agents have
	for _, agent := range here {
		for _, entry := range finds(agent).survivors {
			known = append(known, paths.ResolveExisting(entry))
		}
	}
	for _, agent := range r.Left(name, here, away) {
		effect := finds(agent)
		if effect.incomplete || slices.ContainsFunc(effect.survivors, func(entry string) bool {
			return !isLink(entry) && !has(known, paths.ResolveExisting(entry))
		}) {
			h.Unmanaged = append(h.Unmanaged, agent)
		} else {
			h.Absent = append(h.Absent, agent)
		}
	}
	return h
}

// Managed reports whether the user has agent turned on.
func (r Remover) Managed(agent model.AgentType) bool { return !slices.Contains(r.disabled(), agent) }

// ReadsAny reports whether one of dirs lies inside what agent reads: an entry
// there serves the skill to it.
func (r Remover) ReadsAny(agent model.AgentType, dirs []string) bool {
	return slices.ContainsFunc(readPaths(agent, r.root(), r.resources()), func(read string) bool {
		read = paths.ResolveExisting(read)
		return slices.ContainsFunc(dirs, func(dir string) bool { return paths.Within(paths.ResolveExisting(dir), read) })
	})
}

func (resp RemovalResponse) row(agent model.AgentType) *RemovalRow {
	for i := range resp.Rows {
		if resp.Rows[i].Agent == agent {
			return &resp.Rows[i]
		}
	}
	return nil
}

// Outcome is what happened to agent's row, "" without one.
func (resp RemovalResponse) Outcome(agent model.AgentType) string {
	if row := resp.row(agent); row != nil {
		return row.outcome
	}
	return ""
}

// SharedRefusal words the refusal of a delete that would leave the skill served.
type SharedRefusal func(agent model.AgentType, stillReadFrom []string) error

// DeleteResult is what agent's row means to a reconcile.
func (resp RemovalResponse) DeleteResult(name string, agent model.AgentType, shared SharedRefusal) error {
	row := resp.row(agent)
	switch {
	case row == nil:
		return model.ResourceNotFound("skill", name)
	case row.Err != nil:
		return row.Err
	case row.verdict.kind == verdictAbsent:
		return model.ResourceNotFound("skill", name)
	case row.verdict.kind != verdictRefused:
		return nil
	case len(row.stillReadFrom) == 0:
		return model.Unsupported("Cannot remove for this agent alone " + row.verdict.reason + " for " + string(agent) + " agent")
	}
	return shared(row.Agent, row.stillReadFrom)
}

// PreflightDelete refuses, before anything is written, a delete the dry run dry
// shows would not take the skill away. restored: a copy of the same reconcile
// would serve it to the agent again.
func (resp RemovalResponse) PreflightDelete(name string, agent model.AgentType, restored bool, shared SharedRefusal) error {
	row := resp.row(agent)
	if restored || row != nil && row.verdict.masterKept() {
		var still []string
		if row != nil {
			still = row.stillReadFrom
		}
		return shared(agent, still)
	}
	if row != nil && row.loadError {
		return nil
	}
	if err := resp.DeleteResult(name, agent, shared); !notFound(err) {
		return err
	}
	return nil
}
