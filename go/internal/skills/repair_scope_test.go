package skills

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

func TestRepairAndRemovalPrintScopeFlag(t *testing.T) {
	home := tempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	root := tempDir(t)

	// Project scope: text file in place of a link.
	writeSkill(t, filepath.Join(root, ".agentbutler", "foo"), "foo")
	write(t, filepath.Join(root, ".claude", "skills", "foo"), "../../.agentbutler/foo")
	name := "foo"
	reports, err := Mutation{Scope: model.WriteScope{ProjectRoot: root}, Log: output.Log{}}.Repair(&name, true)
	if err != nil || len(reports) != 1 || reports[0].Outcome.Kind != Refused {
		t.Fatalf("project repair = (%+v, %v)", reports, err)
	}
	fix := reports[0].Outcome.Fix
	if !strings.Contains(fix, "`agentbutler -p repair foo`") {
		t.Errorf("project refusal fix missing -p scope: %s", fix)
	}
	if !strings.Contains(fix, "agentbutler -p -a <agent> source sync") || !strings.Contains(fix, "agentbutler -p -a <agent> add skills --from") {
		t.Errorf("project refusal fix does not say how the agent gets the skill back: %s", fix)
	}

	// Global scope: text file in place of a link.
	writeSkill(t, filepath.Join(paths.Home(), ".agentbutler", "bar"), "bar")
	write(t, filepath.Join(paths.Home(), ".claude", "skills", "bar"), "../.agentbutler/bar")
	bar := "bar"
	gReports, err := Mutation{Scope: model.WriteScope{}, Log: output.Log{}}.Repair(&bar, true)
	if err != nil || len(gReports) != 1 || gReports[0].Outcome.Kind != Refused {
		t.Fatalf("global repair = (%+v, %v)", gReports, err)
	}
	if !strings.Contains(gReports[0].Outcome.Fix, "`agentbutler -g repair bar`") {
		t.Errorf("global refusal fix missing -g scope: %s", gReports[0].Outcome.Fix)
	}

	// Project removal shape guard (forked copy) must also print -p.
	forkRoot := tempDir(t)
	writeSkill(t, filepath.Join(forkRoot, ".agentbutler", "dup"), "dup")
	writeSkill(t, filepath.Join(forkRoot, ".agents", "skills", "dup"), "dup")
	r := Remover{Mutation: Mutation{Scope: model.WriteScope{ProjectRoot: forkRoot}, Log: output.Log{}}}
	err = r.verifyRemovalShape("dup", false)
	if err == nil || !strings.Contains(err.Error(), "`agentbutler -p repair dup`") {
		t.Errorf("project forked-copy refusal missing -p scope: %v", err)
	}
}
