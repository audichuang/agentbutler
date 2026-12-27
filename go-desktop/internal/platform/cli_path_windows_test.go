package platform

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Against the real registry, under a name nothing else uses.
func TestSetUserPath(t *testing.T) {
	old := pathValue
	pathValue = "agentbutler-go-test-path"
	key, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = key.DeleteValue(pathValue)
		key.Close()
		pathValue = old
	})
	if err := key.SetExpandStringValue(pathValue, `%USERPROFILE%\go\bin`); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		on   bool
		want string
	}{{true, `C:\app\bin;%USERPROFILE%\go\bin`}, {true, `C:\app\bin;%USERPROFILE%\go\bin`}, {false, `%USERPROFILE%\go\bin`}} {
		if err := setUserPath(`C:\app\bin`, step.on); err != nil {
			t.Fatal(err)
		}
		got, kind, err := key.GetStringValue(pathValue)
		if err != nil || got != step.want || kind != registry.EXPAND_SZ {
			t.Errorf("on=%t: %q, type %d, %v", step.on, got, kind, err)
		}
	}
}
