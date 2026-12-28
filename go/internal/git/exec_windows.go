package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

const createNoWindow = 0x08000000

// HideWindow keeps a console from flashing up under the desktop app.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

// KillDescendants makes a cancel end what cmd started too. The git on PATH is a
// launcher there: ending it alone leaves the real git running and connected.
func KillDescendants(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		kill := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe"),
			"/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		HideWindow(kill)
		if kill.Run() == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}
