package paths_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// bypassed are the calls this module has its own form of, and why: each was a
// bug in one place after it had been solved in another.
var bypassed = map[string]string{
	"os.Rename":             "paths.Rename waits on Windows for a program that has the file open",
	"os.WriteFile":          "atomicfile leaves the old file whole when a write is cut off",
	"filepath.EvalSymlinks": "paths.Canonicalize follows junctions on Windows",
	"exec.Command":          "git needs git.Env, an editor editorCommand, and a wait an end: exec.CommandContext",
	"exec.CommandContext":   "git needs git.Env, or a GIT_DIR of the caller moves it to another repository",
}

// TestNoWayAroundTheHouseFunctions reads the source for every OS, build tags or
// not. ci/direct-calls.txt lists the files that may call the original.
func TestNoWayAroundTheHouseFunctions(t *testing.T) {
	const module = "../.."
	allowed := map[string]bool{} // whether the entry was needed
	text, err := os.ReadFile(module + "/ci/direct-calls.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(text)) {
		entry, reason, _ := strings.Cut(line, "#")
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 || strings.TrimSpace(reason) == "" {
			t.Fatalf("ci/direct-calls.txt: %q is not `file function # reason`", line)
		}
		allowed[fields[0]+" "+fields[1]] = false
	}
	read := 0
	err = filepath.WalkDir(module, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(module, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		// Tools and test support work on files of their own.
		if d.IsDir() && slices.Contains([]string{"ci", "internal/testhome", "internal/parity"}, rel) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		files := token.NewFileSet()
		f, err := parser.ParseFile(files, name, nil, 0)
		if err != nil {
			return err
		}
		read++
		imported := map[string]string{} // by the name the file gives it
		for _, i := range f.Imports {
			full := strings.Trim(i.Path.Value, "`\"")
			as := path.Base(full)
			if i.Name != nil {
				as = i.Name.Name
			}
			imported[as] = full
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || !slices.Contains([]string{"os", "os/exec", "path/filepath"}, imported[pkg.Name]) {
				return true
			}
			call := path.Base(imported[pkg.Name]) + "." + sel.Sel.Name
			why, ok := bypassed[call]
			if !ok {
				return true
			}
			if _, ok := allowed[rel+" "+call]; ok {
				allowed[rel+" "+call] = true
				return true
			}
			t.Errorf("%s:%d calls %s: %s. If the original is right here, say why in ci/direct-calls.txt", rel, files.Position(sel.Pos()).Line, call, why)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The desktop app has no console, so on Windows every console program it
	// starts opens a window of its own unless told not to.
	shown := []string{
		"internal/api/integrations.go",      // flatpak: Linux
		"internal/api/editor_other.go",      // not Windows
		"internal/cli/check.go",             // the command line has a console
		"internal/git/proxy.go",             // scutil: macOS
		"internal/selfupdate/selfupdate.go", // the command line has a console
	}
	for entry := range allowed {
		rel, call, _ := strings.Cut(entry, " ")
		if !strings.HasPrefix(call, "exec.") || slices.Contains(shown, rel) {
			continue
		}
		text, err := os.ReadFile(filepath.Join(module, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc([]string{"HideWindow(", "hideWindow(", "CreationFlags"}, func(s string) bool { return strings.Contains(string(text), s) }) {
			t.Errorf("%s starts a program and lets Windows open a console window for it: call git.HideWindow", rel)
		}
	}
	if read < 100 {
		t.Fatalf("only %d files read: the module moved", read)
	}
	for entry, used := range allowed {
		if !used {
			t.Errorf("ci/direct-calls.txt: %s is no longer called, remove the entry", entry)
		}
	}
}
