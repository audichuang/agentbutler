package platform

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// pathValue is a variable for the test.
var pathValue = "Path"

func setUserPath(dir string, on bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	list, kind, err := key.GetStringValue(pathValue)
	if errors.Is(err, registry.ErrNotExist) {
		if !on {
			return nil
		}
		kind, err = registry.EXPAND_SZ, nil
	}
	if err != nil {
		return err // unread, it must not be written
	}
	changed := withDir(list, dir, on)
	if changed == list {
		return nil
	}
	if kind == registry.EXPAND_SZ { // or its %USERPROFILE% would no longer work
		return key.SetExpandStringValue(pathValue, changed)
	}
	return key.SetStringValue(pathValue, changed)
}
