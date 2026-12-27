//go:build !windows

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkCLI(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "other")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	cli := filepath.Join(dir, "agentbutler")
	if err := os.WriteFile(cli, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".local", "bin", "agentbutler")
	if err := linkCLI(home, cli); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("shadowed standalone command: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := linkCLI(home, cli); err != nil {
		t.Fatal(err)
	}
	if err := linkCLI(home, cli+"-other"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); got != cli || err != nil {
		t.Fatalf("link = %q, %v", got, err)
	}
}
