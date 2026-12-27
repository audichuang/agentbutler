package skills

import (
	"errors"
	"slices"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

// What reading installed skills needs beyond discovery.

// WithheldMasters lists the Masters of one scope that no agent reads; read is every
// agent's skills there. With a skill folder that cannot be read none is listed:
// what is in there may be using them, and the list offers to delete.
func WithheldMasters(scope model.WriteScope, read func() []AgentSkills) ([]model.Skill, error) {
	store := MasterStoreDir(scope)
	if store == "" {
		return nil, nil
	}
	masters, err := storeSkills(store)
	if err != nil || len(masters) == 0 {
		return masters, err
	}
	if unreadableSkills(scope) != nil {
		return nil, nil
	}
	names := map[string]bool{}
	for _, agent := range read() {
		for _, s := range agent.Skills {
			names[s.Name] = true
		}
	}
	return slices.DeleteFunc(masters, func(s model.Skill) bool { return names[s.Name] }), nil
}

// unreadableSkills is the first failure to read an agent's skill folders.
func unreadableSkills(scope model.WriteScope) error {
	for _, d := range agents.All {
		if _, err := ReadDirs(d.SkillReadPaths(scope.ProjectRoot, scope.Kind())); err != nil {
			return errors.New("the skills of agent '" + string(d.ID) + "' could not be read: " + err.Error())
		}
	}
	return nil
}

// ReadRoots are the resolved folders a skill file may be read from: the stores
// and every agent's skill folders in the scope.
func ReadRoots(scope model.ResourceScope, root string) []string {
	var dirs []string
	for _, d := range agents.All {
		for _, dir := range d.SkillReadPaths(root, scope) {
			if !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	return allowedRoots(dirs, root)
}

// Contained is target resolved, when that lies in one of roots.
func Contained(target string, roots []string) (string, bool) {
	real, err := paths.Canonicalize(target)
	if err != nil || !underAny(real, roots) {
		return "", false
	}
	return real, true
}

// IsLink reports a symlink or a junction.
func IsLink(path string) bool { return isLink(path) }

// ParentFolder is the folder holding path, or path itself when nothing is above.
func ParentFolder(path string) string {
	parent := paths.Parent(path)
	if parent == "" && paths.FileName(path) == "" {
		return path
	}
	return parent
}

// SourceRoot is the folder of a skill given as folder or marker.
func SourceRoot(path string) string { return skillSourceRoot(path) }

// SetEnabled answers enabling or disabling a skill, which nothing persists: a
// missing name, then a plugin's skill, then "unsupported".
func SetEnabled(current []model.Skill, name string, enabled bool, agent model.AgentType, plugins PluginRoots) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	i := slices.IndexFunc(current, func(s model.Skill) bool { return s.Name == name })
	if i < 0 {
		return model.ResourceNotFound("skill", name)
	}
	if root := Root(current[i]); root != "" {
		if err := RefuseOwned(plugins(), root, name, action); err != nil {
			return err
		}
	}
	return model.Unsupported("Cannot " + action + " skill for " + string(agent) + " agent")
}
