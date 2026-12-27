package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// cliDir holds the agentbutler that the Windows setup installs beside the app.
func cliDir() (string, error) {
	exe, err := os.Executable()
	return filepath.Join(filepath.Dir(exe), "bin"), err
}

// SetCLIPath puts that folder on the user's PATH ("on") or takes it off ("off").
// The setup calls it: NSIS cuts a long PATH short.
func SetCLIPath(state string) error {
	if state != "on" && state != "off" {
		return errors.New("-cli-path takes on or off")
	}
	dir, err := cliDir()
	if err != nil {
		return err
	}
	return setUserPath(dir, state == "on")
}

// withDir is the PATH list with dir first, or without it. The other entries stay
// as they are written.
func withDir(list, dir string, on bool) string {
	var out []string
	if on {
		out = append(out, dir)
	}
	for _, entry := range strings.Split(list, ";") {
		if !strings.EqualFold(strings.TrimRight(strings.Trim(entry, `"`), `\/`), strings.TrimRight(dir, `\/`)) {
			out = append(out, entry)
		}
	}
	if on && list == "" {
		return dir
	}
	return strings.Join(out, ";")
}

// BundledCLI is independent of PATH, including when a standalone copy exists.
func BundledCLI() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir, name := filepath.Dir(exe), "agentbutler"
	switch runtime.GOOS {
	case "darwin":
		dir = filepath.Join(dir, "..", "Resources")
	case "windows":
		name += ".exe"
	}
	cli := filepath.Join(dir, "bin", name)
	if !isFile(cli) {
		return ""
	}
	return cli
}

func temporaryMount() bool {
	return runtime.GOOS == "linux" && os.Getenv("APPIMAGE") != ""
}

// LinkCLI exposes installed copies only. A mounted image or a development
// build would leave a dangling command when it goes away.
func LinkCLI() error {
	if runtime.GOOS == "windows" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	cli := BundledCLI()
	const mac = "Applications/AgentButler.app/Contents/Resources/bin/agentbutler"
	if cli != "/"+mac && cli != filepath.Join(home, mac) && cli != "/opt/agentbutler/bin/agentbutler" {
		return nil
	}
	return linkCLI(home, cli)
}

func linkCLI(home, cli string) error {
	if _, err := exec.LookPath("agentbutler"); !errors.Is(err, exec.ErrNotFound) {
		return nil
	}
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Symlink(cli, filepath.Join(dir, "agentbutler")); !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}
