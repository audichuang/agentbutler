package api

import (
	"os"
	"path/filepath"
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
	expect(t, s, "GET", "/skills/foo/holders", "", 200, `"managed":["codex"]`, `"unmanaged":[]`)
	// Cursor's link of 0.1.15 would stay.
	linkDir(t, master, filepath.Join(home, ".cursor", "skills", "foo"))
	expect(t, s, "GET", "/skills/foo/holders", "", 200, `"managed":["codex"]`, `"unmanaged":["cursor"]`)
}
