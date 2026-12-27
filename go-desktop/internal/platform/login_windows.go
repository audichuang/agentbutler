package platform

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// The Run entry's value is named after the product, as the uninstaller of
// ci/release/installer.nsi looks for it; MyGo would name it after the identifier.

func loginCommand() (string, error) {
	exe, err := os.Executable()
	return `"` + exe + `" --minimized`, err
}

// value reads a value of a key of the user, "" when either is missing.
func value[T any](path string, read func(registry.Key) (T, uint32, error)) (v T, err error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err == nil {
		defer key.Close()
		v, _, err = read(key)
	}
	if errors.Is(err, registry.ErrNotExist) {
		err = nil
	}
	return v, err
}

func runCommand() (string, error) {
	return value(runKey, func(k registry.Key) (string, uint32, error) { return k.GetStringValue(name) })
}

func loginEntry() bool {
	command, err := runCommand()
	if err != nil || command == "" {
		return false
	}
	state, err := value(approvedKey, func(k registry.Key) ([]byte, uint32, error) { return k.GetBinaryValue(name) })
	// Task Manager turns an entry off by an odd first byte.
	return err == nil && (len(state) == 0 || state[0]&1 == 0)
}

func setLoginEntry(on bool) error {
	command, err := loginCommand()
	if err != nil {
		return err
	}
	run, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer run.Close()
	if on {
		err = run.SetStringValue(name, command)
	} else if err = run.DeleteValue(name); errors.Is(err, registry.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return err
	}
	// Turned off in Task Manager earlier: the user asks for it again now.
	approved, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err == nil {
		defer approved.Close()
		err = approved.DeleteValue(name)
	}
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// repairLogin points the entry at this exe when the one it names is gone: the
// app was installed again in another folder.
func repairLogin() error {
	command, err := runCommand()
	if err != nil || command == "" {
		return err
	}
	exe := strings.TrimSuffix(strings.ReplaceAll(command, `"`, ""), " --minimized")
	if _, err := os.Stat(exe); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if command, err = loginCommand(); err != nil {
		return err
	}
	run, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer run.Close()
	return run.SetStringValue(name, command)
}
