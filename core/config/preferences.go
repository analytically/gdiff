package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Preferences holds user-toggled UI options persisted across sessions without
// modifying or stripping comments from config.toml.
type Preferences struct {
	Mode               string `json:"mode,omitempty"`
	Theme              string `json:"theme,omitempty"`
	CursorLine         string `json:"cursorLine,omitempty"`
	LineNumbers        *bool  `json:"lineNumbers,omitempty"`
	Wrap               *bool  `json:"wrap,omitempty"`
	HunkHeaders        *bool  `json:"hunkHeaders,omitempty"`
	ShowSidebar        *bool  `json:"showSidebar,omitempty"`
	CommitsMode        *bool  `json:"commitsMode,omitempty"`
	AgentNotes         *bool  `json:"agentNotes,omitempty"`
	TransparentBG      *bool  `json:"transparentBg,omitempty"`
	TransparentSidebar *bool  `json:"transparentSidebar,omitempty"`
	TransparentCode    *bool  `json:"transparentCode,omitempty"`
	HideMermaid        *bool  `json:"hideMermaid,omitempty"`
	HideGoImports      *bool  `json:"hideGoImports,omitempty"`
	RenderMarkdown     *bool  `json:"renderMarkdown,omitempty"`
	IgnoreWhitespace   *bool  `json:"ignoreWhitespace,omitempty"`
	IgnoreMode         string `json:"ignoreMode,omitempty"`
	ShowWhitespaces    *bool  `json:"showWhitespaces,omitempty"`
	ItalicComments     *bool  `json:"italicComments,omitempty"`
	Breadcrumbs        string `json:"breadcrumbs,omitempty"`
	Blame              *bool  `json:"blame,omitempty"`
	Structural         *bool  `json:"structural,omitempty"`
	ShowCoverage       *bool  `json:"showCoverage,omitempty"`
	ShowMoved          *bool  `json:"showMoved,omitempty"`
	ModelVerbosity     string `json:"modelVerbosity,omitempty"`
}

// PreferencesPath returns $XDG_STATE_HOME/gdiff/preferences.json.
func PreferencesPath() string {
	if d := UserStateDir(); d != "" {
		return filepath.Join(d, "gdiff", "preferences.json")
	}
	return ""
}

// LoadPreferences reads persisted UI preferences (empty struct if absent/invalid).
func LoadPreferences() Preferences {
	return LoadPreferencesFrom(PreferencesPath())
}

// LoadPreferencesFrom reads persisted UI preferences from an explicit path.
func LoadPreferencesFrom(path string) Preferences {
	var p Preferences
	if path == "" {
		return p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	_ = json.Unmarshal(data, &p)
	return p
}

// SavePreferences writes preferences atomically to PreferencesPath().
func SavePreferences(p Preferences) error {
	return SavePreferencesTo(PreferencesPath(), p)
}

// SavePreferencesTo writes preferences atomically to an explicit path.
func SavePreferencesTo(path string, p Preferences) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".prefs-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
