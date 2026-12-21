package tui

import "github.com/analytically/gdiff/core/config"

// savePref updates and persists a single user-toggled option when PersistPrefs is enabled.
// It merges onto existing preferences.json so keys the user didn't toggle remain untouched.
func (a *App) savePref(mutate func(p *config.Preferences)) {
	if !a.opts.PersistPrefs {
		return
	}
	p := config.LoadPreferences()
	mutate(&p)
	_ = config.SavePreferences(p)
}

func ptrBool(v bool) *bool { return &v }
