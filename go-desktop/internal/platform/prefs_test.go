package platform

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	mygo "github.com/egoist/mygo"

	"github.com/audichuang/agentbutler/go-desktop/internal/store"
)

func TestStoredThemeAndLanguage(t *testing.T) {
	for stored, want := range map[string]mygo.ThemeSource{
		"dark": mygo.ThemeDark, "light": mygo.ThemeLight, "system": mygo.ThemeSystem, "sepia": mygo.ThemeSystem,
	} {
		prefs := store.Open(filepath.Join(t.TempDir(), "store.json"))
		if err := errors.Join(prefs.SetTheme(stored), prefs.SetLanguage("zh-TW")); err != nil {
			t.Fatal(err)
		}
		if theme, language, err := Preferences(prefs); theme != want || language != "zh-TW" || err != nil {
			t.Errorf("%s: %q %q %v", stored, theme, language, err)
		}
	}
}

func TestUnreadablePreferencesFollowTheSystem(t *testing.T) {
	file := filepath.Join(t.TempDir(), "store.json")
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if theme, language, err := Preferences(store.Open(file)); theme != mygo.ThemeSystem || language != "" || err == nil {
		t.Errorf("%q %q %v", theme, language, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "{" {
		t.Errorf("the file became %q", b)
	}
}
