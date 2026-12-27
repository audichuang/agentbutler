package platform

import (
	"errors"
	"os"
	"path/filepath"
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
