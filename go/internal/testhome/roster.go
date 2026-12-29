package testhome

import (
	"slices"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

// OwnFolders gives every agent the skills folder of its own that it had up to
// 0.1.15, for one test: of what an engine must do with several private folders,
// the shipping roster has too few left. Tests of the shared folder use the roster
// as it is.
func OwnFolders(t *testing.T) {
	t.Helper()
	t.Cleanup(SplitFolders())
}

// SplitFolders is OwnFolders until restore, as the Rust release has them.
func SplitFolders() (restore func()) {
	neverReadShared := []model.AgentType{model.Kiro, model.Windsurf, model.RooCode, model.Mistral, model.AugmentCode, model.KiloCode, model.Factory}
	var undo []func()
	for _, d := range agents.All {
		reads := !slices.Contains(neverReadShared, d.ID)
		if g := d.GlobalSkills; g != nil && g.Former != nil {
			was := *g
			undo = append(undo, func() { *g = was })
			g.Write, g.Former, g.AlsoReads = was.Former, nil, func() (out []string) {
				if reads {
					out = append(out, was.Write())
				}
				if was.AlsoReads != nil {
					out = append(out, was.AlsoReads()...)
				}
				return out
			}
		}
		if p := d.ProjectSkills; p != nil && p.Former != nil {
			was := *p
			undo = append(undo, func() { *p = was })
			p.Write, p.Former, p.AlsoReads = was.Former, nil, func(root string) []string {
				out := was.AlsoReads(root)
				if reads {
					out = append(out, paths.Join(root, ".agents/skills"))
				}
				return out
			}
		}
	}
	return func() {
		for _, f := range undo {
			f()
		}
	}
}
