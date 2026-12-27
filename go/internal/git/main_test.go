package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/testhome"
)

// Every git run in this package sees a throwaway HOME and no real config, so no
// test can reach the developer's credential helpers.
func TestMain(m *testing.M) {
	if log := os.Getenv(spyLog); log != "" {
		os.Exit(spiedGit(log))
	}
	testhome.Main(m, throwawayGit)
}

// spyLog makes this test binary the git of spyGit.
const spyLog = "AGHUB_TEST_SPY_LOG"

// spiedGit notes its arguments and runs the real git, on Windows too, where a
// script cannot stand in for git.exe.
func spiedGit(log string) int {
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString(strings.Join(os.Args[1:], " ") + "\n")
		f.Close()
	}
	if err != nil {
		panic(err)
	}
	os.Unsetenv(spyLog)
	os.Setenv("PATH", os.Getenv("REAL_PATH"))
	cmd := exec.Command("git", os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		panic(err)
	}
	return cmd.ProcessState.ExitCode()
}

func throwawayGit(home string) {
	empty := filepath.Join(home, "gitconfig")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		panic(err)
	}
	for k, v := range map[string]string{
		"XDG_CONFIG_HOME":   home,
		"GIT_CONFIG_GLOBAL": empty, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
		UsernameEnv: "", PasswordEnv: "",
	} {
		os.Setenv(k, v)
	}
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// gitShell is gitT with a file as stdin.
func gitShell(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	f := must(os.Open(filepath.Join(dir, stdin)))
	defer f.Close()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Stdin = dir, f
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func writeT(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
