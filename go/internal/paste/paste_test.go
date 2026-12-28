//go:build !windows

package paste

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Pasted as printed, a placeholder is a word and no redirection.
func TestPastingAPlaceholderTouchesNoFile(t *testing.T) {
	ref := "v1"
	for name, line := range map[string]string{
		"rename":          AcceptRename("a, b", "README.md"),
		"rename, no NAME": AcceptRename("a, b", "README.md"),
		"delete":          DeleteSkill("a, b"),
		"sync":            Sync{Global: "-g", Source: "a, b", Ref: &ref, Yes: true}.String(),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range []string{"NAME", "SOURCE", "README.md"} {
				if name == "rename, no NAME" && file == "NAME" {
					continue
				}
				if err := os.WriteFile(filepath.Join(dir, file), []byte("mine"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadDir(dir)
			cmd := exec.Command("/bin/sh", "-c", "agentbutler() { printf 'ran:'; printf ' [%s]' \"$@\"; }\n"+line)
			cmd.Dir, cmd.Env = dir, []string{"PATH=/nowhere"}
			out, _ := cmd.CombinedOutput()
			t.Logf("%s\n%s", line, out)
			after, _ := os.ReadDir(dir)
			if len(after) != len(before) {
				t.Errorf("made a file: %v", after)
			}
			if text, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(text) != "mine" {
				t.Errorf("README.md is now %q", text)
			}
		})
	}
}
