package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/manage"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/paths"
)

// Every route that deletes a skill takes one that git tracks.
func TestDeleteTakesWhatGitTracks(t *testing.T) {
	if (manage.SkillEnv{}).Remover("").Over == nil {
		t.Error("a delete reads a shared folder again for every agent")
	}
	byName := func(_, readers, confirm string) (string, string) {
		return "/skills/by-name", `{"name":"xlsx","scopes":[{"scope":"global","agents":` + readers + `}],"confirm":` + confirm + "}"
	}
	for name, request := range map[string]func(slot, readers, confirm string) (path, body string){
		"by name":            byName,
		"two copies by name": byName,
		"by path": func(slot, readers, confirm string) (string, string) {
			return "/skills/by-path", `{"source_path":"` + filepath.ToSlash(slot) + `","agents":` + readers + `,"scope":"global","confirm":` + confirm + "}"
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := testServer(t, &fakeRing{entries: map[string]string{}})
			skills := filepath.Join(os.Getenv("HOME"), ".agents", "skills")
			slot := filepath.Join(skills, "xlsx")
			if err := os.MkdirAll(slot, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(slot, "SKILL.md"), []byte("---\nname: xlsx\ndescription: d\n---\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			link := func(target, at string) { linkDir(t, target, at) }
			gone := []string{slot}
			if name == "two copies by name" {
				// Codex links the other copy, in the store.
				master, codex := filepath.Join(os.Getenv("HOME"), ".agentbutler", "xlsx"), filepath.Join(os.Getenv("HOME"), ".codex", "skills", "xlsx")
				if err := os.CopyFS(master, os.DirFS(slot)); err != nil {
					t.Fatal(err)
				}
				link(master, codex)
				gone = append(gone, master, codex)
			}
			// Claude's folder is the shared one through a link: a junction on Windows.
			// Not by path: that takes only a path inside the folder of every agent named.
			claude := filepath.Join(os.Getenv("HOME"), ".claude")
			if name == "by path" {
				claude = t.TempDir()
			}
			link(skills, filepath.Join(claude, "skills"))
			var readers []string
			for _, d := range agents.All {
				if slices.ContainsFunc(d.SkillReadPaths("", model.GlobalOnly), func(dir string) bool { return paths.Same(paths.ResolveExisting(dir), paths.ResolveExisting(skills)) }) {
					readers = append(readers, `"`+string(d.ID)+`"`)
				}
			}
			for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
				if out, err := exec.Command("git", append([]string{"-C", skills}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
			}
			for _, confirm := range []string{"false", "true"} {
				path, body := request(slot, "["+strings.Join(readers, ",")+"]", confirm)
				code, out := call(s, "DELETE", path, body)
				// Anything but "removed" and the dialog stays open.
				if confirm == "true" && !strings.Contains(out, `"outcome":"removed"`) || code != 200 || strings.Contains(out, `"kept"`) || strings.Contains(out, "by git") {
					t.Fatalf("confirm %s: %d %s", confirm, code, out)
				}
				for _, path := range gone {
					if _, err := os.Lstat(path); (err == nil) != (confirm == "false") {
						t.Errorf("confirm %s: %s: %v", confirm, path, err)
					}
				}
			}
		})
	}
}

func linkDir(t *testing.T, target, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
}
