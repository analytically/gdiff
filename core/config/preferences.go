package config

import (
	"encoding/json"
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
	CollapseGenerated  *bool  `json:"collapseGenerated,omitempty"`
	RenderMarkdown     *bool  `json:"renderMarkdown,omitempty"`
	IgnoreWhitespace   *bool  `json:"ignoreWhitespace,omitempty"`
	IgnoreMode         string `json:"ignoreMode,omitempty"`
	ShowWhitespaces    *bool  `json:"showWhitespaces,omitempty"`
	ItalicComments     *bool  `json:"italicComments,omitempty"`
	Breadcrumbs        string `json:"breadcrumbs,omitempty"`
	Blame              *bool  `json:"blame,omitempty"`
	Structural         *bool  `json:"structural,omitempty"`
	IgnoreComments     *bool  `json:"ignoreComments,omitempty"`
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
// Returns an empty Preferences struct if absent, unreadable, oversized, non-regular, or invalid JSON.
func LoadPreferencesFrom(path string) Preferences {
	if path == "" {
		return Preferences{}
	}
	data, err := readBoundedRegularFile(path, maxConfigBytes)
	if err != nil {
		return Preferences{}
	}
	var parsed Preferences
	if err := json.Unmarshal(data, &parsed); err != nil {
		return Preferences{}
	}
	return parsed
}

// SavePreferences writes preferences atomically to PreferencesPath().
func SavePreferences(p Preferences) error {
	return SavePreferencesTo(PreferencesPath(), p)
}

// SavePreferencesTo writes preferences atomically (temp + fsync + rename) to an explicit path.
func SavePreferencesTo(path string, p Preferences) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, 0o600)
}
