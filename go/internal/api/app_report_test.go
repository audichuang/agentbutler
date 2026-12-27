package api

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/keyring"
	"github.com/audichuang/agentbutler/go/internal/skill/lock"
)

// taggedSource serves https://fixture.invalid/o/r.git from a folder: the skills
// "one" and "two" at the tag v1, and with other text on main.
func taggedSource(t *testing.T) {
	t.Helper()
	repo := t.TempDir()
	config := filepath.Join(t.TempDir(), "gitconfig")
	text := "[url \"" + filepath.ToSlash(repo) + "\"]\n\tinsteadOf = https://fixture.invalid/o/r.git\n[user]\n\tname = t\n\temail = t@t\n"
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	commit := func(body string) {
		t.Helper()
		for _, name := range []string{"one", "two"} {
			dir := filepath.Join(repo, "skills", name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: d\n---\n"+body+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("commit", "-qm", body)
	}
	git("init", "-q", "-b", "main")
	commit("old")
	git("tag", "v1")
	commit("new")
}

// scan is the session of a scan of the tagged source, on branch unless "".
func scan(t *testing.T, s *server, branch string) string {
	t.Helper()
	body := `{"url":"https://fixture.invalid/o/r.git"}`
	if branch != "" {
		body = `{"url":"https://fixture.invalid/o/r.git","branch":"` + branch + `"}`
	}
	code, out := call(s, "POST", "/skills/git/scan", body)
	var got struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 200 {
		t.Fatalf("scan: %d %s", code, out)
	}
	return got.SessionID
}

// The lock follows the branch a skill was synced from: with the old one left in
// it, the next update would bring the old content back.
func TestSyncRecordsTheBranch(t *testing.T) {
	s, _ := testServer(t, &fakeRing{entries: map[string]string{}})
	taggedSource(t)
	code, out := call(s, "POST", "/skills/git/install",
		`{"session_id":"`+scan(t, s, "v1")+`","skill_paths":["skills/one"],"agents":["claude"],"scope":"global"}`)
	if code != 200 || !strings.Contains(out, `"success":true`) {
		t.Fatalf("install: %d %s", code, out)
	}
	ref := func() string {
		if r := lock.ReadGlobal().Skills["one"].Ref; r != nil {
			return *r
		}
		return ""
	}
	if _, out := call(s, "GET", "/skills/lock/global", ""); ref() != "v1" || !strings.Contains(out, `"ref":"v1"`) {
		t.Fatalf("ref %q in the lock, answer %s", ref(), out)
	}
	for _, step := range []struct{ branch, want string }{{"main", "main"}, {"v1", "v1"}, {"", "main"}} {
		code, out := call(s, "POST", "/skills/git/sync",
			`{"session_id":"`+scan(t, s, step.branch)+`","name":"one","scope":"global","skill_path":"skills/one","source_paths":[]}`)
		if code != 200 || ref() != step.want {
			t.Errorf("sync from %q: %d %s, ref %q, want %q", step.branch, code, out, ref(), step.want)
		}
		if _, out := call(s, "GET", "/skills/check-updates?scope=global", ""); !strings.Contains(out, `"status":"upToDate"`) {
			t.Errorf("after the sync from %q: %s", step.branch, out)
		}
	}
}

// The branch on screen is the one installed from, also when another skill of the
// source follows a different one.
func TestInstallFromTheBranchShown(t *testing.T) {
	s, _ := testServer(t, &fakeRing{entries: map[string]string{}})
	taggedSource(t)
	install := func(session, name, more string) (int, string) {
		return call(s, "POST", "/skills/git/install",
			`{"session_id":"`+session+`","skill_paths":["skills/`+name+`"],"agents":["claude"],"scope":"global"`+more+`}`)
	}
	if code, out := install(scan(t, s, "v1"), "one", ""); code != 200 {
		t.Fatalf("install: %d %s", code, out)
	}
	if code, out := install(scan(t, s, ""), "two", ""); code != 400 || !strings.Contains(out, "already installed in this scope from 'v1'") {
		t.Errorf("no branch named: %d %s", code, out)
	}
	if code, out := install(scan(t, s, ""), "two", `,"branch":"main"`); code != 200 || !strings.Contains(out, `"success":true`) {
		t.Errorf("from main: %d %s", code, out)
	}
	if code, out := install(scan(t, s, ""), "two", `,"branch":"other"`); code != 400 {
		t.Errorf("a branch that was not scanned: %d %s", code, out)
	}
}

// A public source needs no token, so a keyring that cannot be read does not keep
// it from being checked and updated.
func TestUpdatesWithoutAKeyring(t *testing.T) {
	s, _ := testServer(t, &fakeRing{entries: map[string]string{}, fail: &keyring.Error{Unavailable: true}})
	taggedSource(t)
	if code, out := call(s, "POST", "/skills/git/install",
		`{"session_id":"`+scan(t, s, "")+`","skill_paths":["skills/one"],"agents":["claude"],"scope":"global"}`); code != 200 || !strings.Contains(out, `"success":true`) {
		t.Fatalf("install: %d %s", code, out)
	}
	for path, want := range map[string]string{
		"/skills/check-updates?scope=global":                                       `"status":"upToDate"`,
		"/skills/sources/diff?scope=global&source=https://fixture.invalid/o/r.git": `"state":"installedCurrent"`,
	} {
		if code, out := call(s, "GET", path, ""); code != 200 || !strings.Contains(out, want) {
			t.Errorf("%s: %d %s", path, code, out)
		}
	}
	if code, out := call(s, "POST", "/skills/apply-update", `{"name":"one","scope":"global","confirm":true}`); code != 200 || !strings.Contains(out, `"success":true`) {
		t.Errorf("apply: %d %s", code, out)
	}
}

// A broken lock reads as an empty one, which this tells from one that is empty.
func TestABrokenLockIsNamed(t *testing.T) {
	s, _ := testServer(t, nil)
	project := t.TempDir()
	for route, path := range map[string]string{
		"/skills/lock/global": lock.GlobalPath(),
		"/skills/lock/project?project_path=" + url.QueryEscape(project): lock.LocalPath(project),
	} {
		if code, out := call(s, "GET", route, ""); code != 200 || strings.Contains(out, "unread") {
			t.Errorf("%s without a lock: %d %s", route, code, out)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"version":3,"skills":{`), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out := call(s, "GET", route, ""); code != 200 || !strings.Contains(out, `"unread":"`) || !strings.Contains(out, filepath.Base(path)) {
			t.Errorf("%s: %d %s", route, code, out)
		}
	}
}

// The list leaves out a config it cannot read; this names it, and nothing else.
func TestUnreadConfigsAreNamed(t *testing.T) {
	s, _ := testServer(t, nil)
	path := filepath.Join(os.Getenv("HOME"), ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, out := call(s, "GET", "/mcps/unread?scope=global", ""); strings.TrimSpace(out) != "[]" {
		t.Errorf("nothing is broken: %s", out)
	}
	if err := os.WriteFile(path, []byte("model = \"m\"\ntoken = SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := call(s, "GET", "/mcps/unread?scope=global", "")
	if code != 200 || strings.Count(out, `"agent"`) != 1 || !strings.Contains(out, `"agent":"codex"`) || !strings.Contains(out, "config.toml") || !strings.Contains(out, "line 2") {
		t.Errorf("%d %s", code, out)
	}
	if strings.Contains(out, "SECRET") {
		t.Errorf("the file's text is shown: %s", out)
	}
}
