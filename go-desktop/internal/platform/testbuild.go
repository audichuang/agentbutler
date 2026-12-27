package platform

import (
	"os"
	"os/user"
	"path/filepath"
)

// TestBuildInRealHome reports that this is the app of scripts/macos-e2e with the
// home of the user. macOS opens an app again that was killed, without the
// environment of the test, and the test then worked on the user's own skills.
func TestBuildInRealHome() bool {
	exe, _ := os.Executable()
	home, _ := os.UserHomeDir()
	account, err := user.Current()
	return isTestBuild(exe) && (err != nil || home == account.HomeDir)
}

// The name is that of scripts/macos-e2e/mygo.json.
func isTestBuild(exe string) bool { return filepath.Base(exe) == "agentbutler-go-e2e" }
