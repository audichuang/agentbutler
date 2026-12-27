package platform

import (
	mygo "github.com/egoist/mygo"

	"github.com/audichuang/agentbutler/go-desktop/internal/store"
)

// Preferences brings the preferences file up to date and returns the user's theme
// and language. An empty language means the system's.
func Preferences(prefs *store.Store) (theme mygo.ThemeSource, language string, err error) {
	theme = mygo.ThemeSystem
	if err = prefs.Migrate(); err != nil {
		return
	}
	stored, err := prefs.Theme()
	if err != nil {
		return
	}
	if t := mygo.ThemeSource(stored); t == mygo.ThemeLight || t == mygo.ThemeDark {
		theme = t
	}
	language, err = prefs.Language()
	return
}
