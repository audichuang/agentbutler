package skills

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/model"
)

func caseInsensitiveDir(t *testing.T, dir string) bool {
	t.Helper()
	probe := filepath.Join(dir, ".Case-Probe")
	if err := os.Mkdir(probe, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(probe)
	a, errA := os.Lstat(probe)
	b, errB := os.Lstat(filepath.Join(dir, ".case-probe"))
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func TestCapitalFolderHealthPruneAndPathDelete(t *testing.T) {
	home := tempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	root := tempDir(t)
	insensitive := caseInsensitiveDir(t, root)

	master := writeSkill(t, filepath.Join(root, ".agentbutler", "My-Skill"), "My Skill")
	writeSkill(t, filepath.Join(root, ".agentbutler", "Extra-Skill"), "Extra Skill")
	claudeLink := filepath.Join(root, ".claude", "skills", "My-Skill")
	link(t, master, claudeLink)
	write(t, filepath.Join(root, "skills-lock.json"), `{"version":1,"skills":{`+
		`"My Skill":{"source":"acme/repo","sourceType":"github","computedHash":"aa"},`+
		`"gone":{"source":"acme/repo","sourceType":"github","computedHash":"bb"}}}`)

	scope := model.WriteScope{ProjectRoot: root}
	rows, err := Report(scope, []model.AgentType{model.Claude})
	if err != nil {
		t.Fatal(err)
	}
	gotPreview, err := PreviewPrune(scope)
	if err != nil {
		t.Fatal(err)
	}
	gotPruned, err := Prune(scope)
	if err != nil {
		t.Fatal(err)
	}
	parsedName, nameErr := skillNameAt(master)

	if insensitive {
		// On a case-insensitive filesystem My-Skill IS my-skill: no duplicate
		// invalid-skill row, untracked folder is valid, and Prune keeps it.
		if len(rows) != 3 {
			t.Fatalf("expected 3 rows (Extra Skill, My Skill, gone), got %d: %+v", len(rows), rows)
		}
		for _, r := range rows {
			switch r.Skill {
			case "My Skill":
				if r.Health != "ok" || r.LinkAudit.State != verified {
					t.Errorf("My Skill: %+v", r)
				}
			case "Extra Skill":
				if r.Health != "untracked" {
					t.Errorf("Extra Skill: %+v", r)
				}
			case "gone":
				if r.Health != "orphan-lock" {
					t.Errorf("gone: %+v", r)
				}
			default:
				t.Errorf("unexpected row %+v", r)
			}
		}
		if !slices.Equal(gotPreview, []string{"gone"}) {
			t.Errorf("PreviewPrune = %v, want [gone]", gotPreview)
		}
		if !slices.Equal(gotPruned, []string{"gone"}) {
			t.Errorf("Prune = %v, want [gone]", gotPruned)
		}
		if nameErr != nil || parsedName != "My Skill" {
			t.Errorf("skillNameAt(%s) = %q, %v", master, parsedName, nameErr)
		}
	} else {
		// On a case-sensitive filesystem My-Skill is NOT my-skill.
		if !slices.Equal(gotPreview, []string{"My Skill", "gone"}) {
			t.Errorf("case-sensitive PreviewPrune = %v, want [My Skill gone]", gotPreview)
		}
		if !slices.Equal(gotPruned, []string{"My Skill", "gone"}) {
			t.Errorf("case-sensitive Prune = %v, want [My Skill gone]", gotPruned)
		}
		if nameErr == nil {
			t.Errorf("case-sensitive skillNameAt(%s) succeeded with %q, want error", master, parsedName)
		}
		var mySkillHealth, capFolderHealth string
		for _, r := range rows {
			switch r.Skill {
			case "My Skill":
				mySkillHealth = r.Health
			case "My-Skill":
				capFolderHealth = r.Health
			}
		}
		if mySkillHealth != "orphan-lock" || capFolderHealth != "invalid-skill" {
			t.Errorf("case-sensitive rows: My Skill=%q My-Skill=%q (%+v)", mySkillHealth, capFolderHealth, rows)
		}
	}
}
