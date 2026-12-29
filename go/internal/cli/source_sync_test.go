package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/skill/lock"
	"github.com/audichuang/agentbutler/go/internal/skills"
	"github.com/audichuang/agentbutler/go/internal/testhome"
	"github.com/audichuang/agentbutler/go/internal/update"
)

func TestNarrowByName(t *testing.T) {
	rows := []update.SkillDiff{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	kept, unknown := narrowByName(rows, []string{"c", "nope", "a"})
	if len(kept) != 2 || kept[0].Name != "a" || kept[1].Name != "c" || !slices.Equal(unknown, []string{"nope"}) {
		t.Fatal(kept, unknown)
	}
	if kept, unknown := narrowByName(rows, []string{"x"}); len(kept) != 0 || !slices.Equal(unknown, []string{"x"}) {
		t.Fatal(kept, unknown)
	}
}

// An update changes the Master, which needs no agent: on a machine without any,
// "-a all" stopped at having nobody to link for.
func TestUpdateNeedsNoAgentOnThisMachine(t *testing.T) {
	isolate(t)
	w := testhome.NewPluginWorld(t, "fail")
	zip := func(commit byte, text string) string {
		return w.Zip("o/r", commit, map[string]string{"skills/foo/SKILL.md": "---\nname: foo\ndescription: d\n---\n" + text + "\n"})
	}
	does(t, "-g", "-a", "claude", "source", "sync", "o/r", "--archive", zip('a', "one"), "--install-missing", "--yes")
	t.Setenv("PATH", t.TempDir())
	if err := os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".claude")); err != nil {
		t.Fatal(err)
	}
	does(t, "-g", "-a", "all", "source", "sync", "o/r", "--archive", zip('b', "two"), "--update", "--yes")
	if got := read(filepath.Join(os.Getenv("HOME"), ".agentbutler", "foo", "SKILL.md")); !strings.Contains(got, "two") {
		t.Errorf("the Master is still %q", got)
	}
	if code, stdout, stderr := runCLI("-g", "-a", "all", "source", "sync", "o/r", "--archive", zip('b', "two"), "--skill", "foo", "--install-missing"); code == 0 || !strings.Contains(stdout+stderr, "agents installed on this machine") {
		t.Errorf("an install for nobody: exit %d %s%s", code, stdout, stderr)
	}
}

// The rows of these only say "network", so they say why.
func TestOutdatedWithoutGit(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	for name, value := range map[string]string{"HOME": home, "USERPROFILE": home, "XDG_STATE_HOME": state,
		"AGHUB_DATA_DIR": t.TempDir(), "PATH": t.TempDir()} {
		t.Setenv(name, value)
	}
	err := lock.ModifyGlobal(func(f *lock.GlobalFile) {
		path := "skills/a/SKILL.md"
		f.Skills["a"] = lock.GlobalEntry{Source: "o/r", SourceType: "git", SourceURL: "https://fixture.invalid/o/r.git", SkillPath: &path}
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-g", "apply-update", "skills", "--outdated"}, {"-g", "check", "skills", "--online"}} {
		var stdout, stderr bytes.Buffer
		code := Run(args, &stdout, &stderr)
		if code != 0 || strings.Count(stderr.String(), "git has to be installed") != 1 {
			t.Errorf("%q: exit %d\n%s%s", args, code, &stdout, &stderr)
		}
	}
}

// The failures parity cannot provoke: they need the lock to move mid-fetch.
func TestResyncRowError(t *testing.T) {
	for _, c := range []struct {
		err           error
		message, code string
	}{
		{update.ErrSourceAppeared, "skill appeared in the lock while this sync was fetching; nothing was written", "SKILL_SOURCE_CHANGED_DURING_FETCH"},
		{update.ErrSourceMismatch, "the fetched source or skill path does not match what 'k' is locked to; nothing was written", "SKILL_SOURCE_MISMATCH"},
		{update.ErrInvalidSkillPath, "locked skillPath was not found in source", "SKILL_PATH_NOT_FOUND"},
		{&skills.ResyncError{Code: skills.CodeSourceChanged, Message: "moved"}, "moved", "SKILL_SOURCE_CHANGED_DURING_FETCH"},
		{&skills.ResyncError{Code: "SKILL_NOT_INSTALLED"}, "skill 'k' is locked but no installed copy was found", "SKILL_NOT_INSTALLED"},
	} {
		if message, code := resyncRowError("k", c.err); message != c.message || code != c.code {
			t.Errorf("%v: %q %q", c.err, message, code)
		}
	}
}
