package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Every agent that reads the shared folder and is turned off was named as still
// reading a skill, though it goes from them with the shared link.
func TestHoldersTurnedOffAreThoseWithTheirOwn(t *testing.T) {
	s, _ := testServer(t, nil)
	home := os.Getenv("HOME")
	master := filepath.Join(home, ".agentbutler", "foo")
	for path, text := range map[string]string{
		filepath.Join(master, "SKILL.md"):                         "---\nname: foo\ndescription: d\n---\n",
		filepath.Join(os.Getenv("AGHUB_DATA_DIR"), "agents.json"): `{"enabled":["claude","codex"]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linkDir(t, master, filepath.Join(home, ".agents", "skills", "foo"))
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	expect(t, s, "GET", "/skills/foo/holders", "", 200, `"managed":["codex"]`, `"unmanaged":[]`)
	// Cursor's link of 0.1.15 would stay.
	linkDir(t, master, filepath.Join(home, ".cursor", "skills", "foo"))
	expect(t, s, "GET", "/skills/foo/holders", "", 200, `"managed":["codex"]`, `"unmanaged":["cursor"]`)
}

// Every agent that reads the shared folder was named, and had to be decided on, on a
// machine with one of them.
func TestHoldersAreThoseOnThisMachine(t *testing.T) {
	skill := func(t *testing.T, dir, text string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: foo\ndescription: "+text+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, settings string }{{"nothing chosen", ""}, {"all turned on", `{"disabled":[]}`}} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := testServer(t, nil)
			home := os.Getenv("HOME")
			if c.settings != "" {
				if err := os.WriteFile(filepath.Join(os.Getenv("AGHUB_DATA_DIR"), "agents.json"), []byte(c.settings), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
				t.Fatal(err)
			}
			skill(t, filepath.Join(home, ".agents", "skills", "foo"), "d")
			t.Setenv("PATH", t.TempDir())
			expect(t, s, "GET", "/skills/foo/holders", "", 200, `{"managed":["codex"],"unmanaged":[],"all":["codex",`)
		})
	}
	// Claude Code links to the shared folder, as npx skills sets it up, and nobody
	// here reads that: the skill must still leave the disk.
	t.Run("shared folder of no one here", func(t *testing.T) {
		s, _ := testServer(t, nil)
		home := os.Getenv("HOME")
		shared := filepath.Join(home, ".agents", "skills", "foo")
		skill(t, shared, "d")
		linkDir(t, shared, filepath.Join(home, ".claude", "skills", "foo"))
		t.Setenv("PATH", t.TempDir())
		expect(t, s, "GET", "/skills/foo/holders", "", 200, `"managed":["claude"]`, `"unmanaged":[]`, `"absent":["codex",`)
		_, r := call(s, "GET", "/skills/foo/holders", "")
		var held struct{ Managed, Absent []string }
		if err := json.Unmarshal([]byte(r), &held); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"name": "foo", "confirm": true,
			"scopes": []any{map[string]any{"scope": "global", "agents": append(held.Managed, held.Absent...)}}})
		expect(t, s, "DELETE", "/skills/by-name", string(body), 200, `"outcome":"removed"`)
		if _, err := os.Lstat(shared); !os.IsNotExist(err) {
			t.Errorf("it stayed: %v", err)
		}
	})
	// Another text under the same name is nobody's to delete unasked.
	t.Run("another copy", func(t *testing.T) {
		s, _ := testServer(t, nil)
		home := os.Getenv("HOME")
		skill(t, filepath.Join(home, ".agents", "skills", "foo"), "other")
		skill(t, filepath.Join(home, ".claude", "skills", "foo"), "d")
		t.Setenv("PATH", t.TempDir())
		expect(t, s, "GET", "/skills/foo/holders", "", 200, `"managed":["claude"]`, `"unmanaged":["codex",`)
		if _, r := call(s, "GET", "/skills/foo/holders", ""); strings.Contains(r, "absent") {
			t.Error(r)
		}
	})
}

// The Master went and then the call answered "partial", after a preview without a word.
func TestDeleteByNameKeepsAFolderTheSharedLinkHid(t *testing.T) {
	s, _ := testServer(t, nil)
	home := os.Getenv("HOME")
	master, own := filepath.Join(home, ".agentbutler", "foo"), filepath.Join(home, ".cursor", "skills", "foo")
	for _, dir := range []string{master, own} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: foo\ndescription: "+dir+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir(t, master, filepath.Join(home, ".agents", "skills", "foo"))
	t.Setenv("PATH", t.TempDir()) // no agent's command; mklink above needs it
	body := `{"name":"foo","scopes":[{"scope":"global","agents":["codex","cursor"]}],"confirm":`
	expect(t, s, "DELETE", "/skills/by-name", body+"false}", 200, `"success":true`)
	expect(t, s, "DELETE", "/skills/by-name", body+"true}", 200, `"success":true`, `"outcome":"removed"`)
	if _, err := os.Lstat(master); !os.IsNotExist(err) {
		t.Errorf("the Master stayed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(own, "SKILL.md")); err != nil {
		t.Error("the folder of its own went:", err)
	}
}

// The app lists installed agents only, so a refusal over others, turned on by a
// saved choice, could not be acted on there.
func TestReconcileNeedsNoAgentsThatAreNotInstalled(t *testing.T) {
	s, _ := testServer(t, nil)
	home := os.Getenv("HOME")
	master := filepath.Join(home, ".agentbutler", "foo")
	for path, text := range map[string]string{
		filepath.Join(master, "SKILL.md"):                         "---\nname: foo\ndescription: d\n---\n",
		filepath.Join(os.Getenv("AGHUB_DATA_DIR"), "agents.json"): `{"disabled":["trae"]}`,
		filepath.Join(home, ".codex", "config.toml"):              "",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	shared := filepath.Join(home, ".agents", "skills", "foo")
	linkDir(t, master, shared)
	linkDir(t, master, filepath.Join(home, ".claude", "skills", "foo"))
	t.Setenv("PATH", t.TempDir()) // no agent's command; mklink above needs it
	expect(t, s, "POST", "/skills/reconcile",
		`{"source":{"agent":"claude","scope":"global","name":"foo"},"removed":["codex"],"confirm":true}`, 200, `"failed_count":0`)
	if _, err := os.Lstat(shared); !os.IsNotExist(err) {
		t.Errorf("the link stayed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(master, "SKILL.md")); err != nil {
		t.Errorf("claude lost it: %v", err)
	}
}

func TestProjectReadHasTheFolderOf0115(t *testing.T) {
	s, _ := testServer(t, nil)
	expect(t, s, "GET", "/agents", "", 200, `"project_read":[`+quoted(".agents/skills")+`,`+quoted(".codex/skills")+`]`)
}

// quoted is a relative folder as the API prints it.
func quoted(dir string) string { return strconv.Quote(filepath.FromSlash(dir)) }
