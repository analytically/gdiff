// Package config loads TOML configuration, preferences, and resume state.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/analytically/gdiff/core/theme"
)

// Config holds gdiff's ~/.config/gdiff/config.toml schema.
type Config struct {
	Mode                string                    `toml:"mode"`
	Theme               string                    `toml:"theme"`
	CursorLine          string                    `toml:"cursor_line"`
	LineNumbers         *bool                     `toml:"line_numbers"`
	WrapLines           *bool                     `toml:"wrap_lines"`
	HunkHeaders         *bool                     `toml:"hunk_headers"`
	ShowSidebar         *bool                     `toml:"sidebar"`
	CommitsMode         *bool                     `toml:"commits_mode"`
	AgentNotes          *bool                     `toml:"agent_notes"`
	HideMermaid         *bool                     `toml:"hide_mermaid"`
	HideGoImports       *bool                     `toml:"hide_go_imports"`
	CollapseGenerated   *bool                     `toml:"collapse_generated"`
	RenderMarkdown      *bool                     `toml:"render_markdown"`
	IgnoreWhitespace    *bool                     `toml:"ignore_whitespace"`
	IgnoreMode          string                    `toml:"ignore_mode"`
	ShowWhitespaces     *bool                     `toml:"show_whitespaces"`
	ItalicComments      *bool                     `toml:"italic_comments"`
	Structural          *bool                     `toml:"structural"`
	IgnoreComments      *bool                     `toml:"ignore_comments"`
	Breadcrumbs         string                    `toml:"breadcrumbs"`
	TransparentBG       *bool                     `toml:"transparent_bg"`
	TransparentSidebar  *bool                     `toml:"transparent_sidebar"`
	TransparentCode     *bool                     `toml:"transparent_code"`
	TabWidth            *int                      `toml:"tab_width"`
	FileGap             *int                      `toml:"file_gap"`
	HunkGap             *int                      `toml:"hunk_gap"`
	WheelScrollLines    any                       `toml:"wheel_scroll_lines"`
	MenuWheelDebounceMs *int                      `toml:"menu_wheel_debounce_ms"`
	ScrollOff           *int                      `toml:"scroll_off"`
	AutoSplitMinWidth   *int                      `toml:"auto_split_min_width"`
	ExcludeUntracked    *bool                     `toml:"exclude_untracked"`
	DictationCmd        string                    `toml:"dictation_cmd"`
	ModelVerbosity      string                    `toml:"model_verbosity"`
	ReviewPresets       []ReviewPreset            `toml:"review_presets"`
	VCS                 VCSConfig                 `toml:"vcs"`
	Feedback            FeedbackConfig            `toml:"feedback"`
	Extensions          ExtensionsConfig          `toml:"extensions"`
	Keybindings         map[string]any            `toml:"keybindings"`
	Themes              map[string]map[string]any `toml:"themes"`
	Notices             []string                  `toml:"-"`
}

// VCSConfig configures version control behavior.
type VCSConfig struct {
	Watch    *bool  `toml:"watch"` // retained for config schema compatibility; watching is always enabled
	Provider string `toml:"provider"`
}

// FeedbackConfig controls `gdiff feedback`.
type FeedbackConfig struct {
	Enabled *bool `toml:"enabled"`
}

// ExtensionsConfig controls `[extensions]` discovery.
type ExtensionsConfig struct {
	Enabled  *bool    `toml:"enabled"`
	Disabled []string `toml:"disabled"`
	Paths    []string `toml:"paths"`
}

// UserConfigDir resolves XDG_CONFIG_HOME (must be absolute per XDG spec) or ~/.config.
func UserConfigDir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" && filepath.IsAbs(d) {
		return d
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return filepath.Join(h, ".config")
	}
	return ""
}

// UserStateDir resolves XDG_STATE_HOME or ~/.local/state.
func UserStateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" && filepath.IsAbs(d) {
		return d
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return filepath.Join(h, ".local", "state")
	}
	return ""
}

// GlobalConfigPath returns $XDG_CONFIG_HOME/gdiff/config.toml.
func GlobalConfigPath() string {
	if d := UserConfigDir(); d != "" {
		return filepath.Join(d, "gdiff", "config.toml")
	}
	return ""
}

// GlobalExtensionsDir returns $XDG_CONFIG_HOME/gdiff/extensions.
func GlobalExtensionsDir() string {
	if d := UserConfigDir(); d != "" {
		return filepath.Join(d, "gdiff", "extensions")
	}
	return ""
}

// InstalledExtensionsRoot returns $XDG_CONFIG_HOME/gdiff/extensions/installed.
func InstalledExtensionsRoot() string {
	if d := GlobalExtensionsDir(); d != "" {
		return filepath.Join(d, "installed")
	}
	return ""
}

// AppStatePath returns $XDG_STATE_HOME/gdiff/state.json.
func AppStatePath() string {
	if d := UserStateDir(); d != "" {
		return filepath.Join(d, "gdiff", "state.json")
	}
	return ""
}

// EffectiveMenuWheelDebounceMs returns the configured menu wheel burst cooldown in
// milliseconds (default 45ms; 0 disables coalescing; clamped to [0, 250]).
func (c Config) EffectiveMenuWheelDebounceMs() int {
	if c.MenuWheelDebounceMs == nil {
		return 45
	}
	v := *c.MenuWheelDebounceMs
	if v < 0 {
		return 0
	}
	if v > 250 {
		return 250
	}
	return v
}

// IsValidSessionID reports whether sessionID is a safe single-segment identifier.
func IsValidSessionID(sessionID string) bool {
	if sessionID == "" || sessionID == "." || sessionID == ".." || len(sessionID) > 128 {
		return false
	}
	for i := range len(sessionID) {
		c := sessionID[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return !strings.Contains(sessionID, "..")
}

// ResumeStatePath returns the path storing saved review resume state for sessionID.
func ResumeStatePath(sessionID string) string {
	if !IsValidSessionID(sessionID) {
		return ""
	}
	if d := UserStateDir(); d != "" {
		return filepath.Join(d, "gdiff", "resume", sessionID+".json")
	}
	return ""
}

// Load reads global config.toml and optionally overlays repo-local .gdiff/config.toml.
func Load(repoDir string) Config {
	var cfg Config
	if p := GlobalConfigPath(); p != "" {
		loadTOMLFile(p, &cfg)
	}
	if repoDir != "" {
		loadTOMLFile(filepath.Join(repoDir, ".gdiff", "config.toml"), &cfg)
	}
	for id := range cfg.Themes {
		if isBuiltInThemeID(id) {
			cfg.Notices = append(cfg.Notices, `Skipped theme "`+id+`" from config: collides with a built-in theme id.`)
		}
	}
	return cfg
}

func isBuiltInThemeID(id string) bool {
	return theme.IsBuiltIn(id)
}

func loadTOMLFile(path string, dst *Config) {
	data, err := readBoundedRegularFile(path, maxConfigBytes)
	if err != nil {
		if !os.IsNotExist(err) {
			dst.Notices = append(dst.Notices, fmt.Sprintf("Failed to read %s: %v", path, err))
		}
		return
	}
	// Decode into a fresh Config first so a corrupted repo-local config.toml never
	// partially mutates an already-valid global Config.
	var probe Config
	if _, err := toml.Decode(string(data), &probe); err != nil {
		dst.Notices = append(dst.Notices, fmt.Sprintf("Failed to parse %s: %v", path, err))
		return
	}
	_, _ = toml.Decode(string(data), dst)
}

// WheelScrollLinesInt parses WheelScrollLines ("auto", integer, or numeric string; 0 = auto).
func (c Config) WheelScrollLinesInt() int {
	switch v := c.WheelScrollLines.(type) {
	case int64:
		if v >= 1 && v <= 20 {
			return int(v)
		}
	case int:
		if v >= 1 && v <= 20 {
			return v
		}
	case string:
		s := strings.TrimSpace(strings.ToLower(v))
		if s == "" || s == "auto" {
			return 0
		}
		if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= 20 {
			return n
		}
	}
	return 0
}

// FeedbackEnabled returns true unless [feedback] enabled = false.
func (c Config) FeedbackEnabled() bool {
	if c.Feedback.Enabled != nil {
		return *c.Feedback.Enabled
	}
	return true
}

// ResumeRecord stores enough information for `gdiff resume <session-id>` to reopen a review.
type ResumeRecord struct {
	SessionID string    `json:"sessionId"`
	RepoDir   string    `json:"repoDir"`
	Command   string    `json:"command"`
	Args      []string  `json:"args"`
	SavedAt   time.Time `json:"savedAt"`
}

// SaveResume writes a resume record atomically (temp + fsync + rename) to disk.
func SaveResume(rec ResumeRecord) error {
	if !IsValidSessionID(rec.SessionID) {
		return fmt.Errorf("invalid session id %q", rec.SessionID)
	}
	p := ResumeStatePath(rec.SessionID)
	if p == "" {
		return nil
	}
	if rec.SavedAt.IsZero() {
		rec.SavedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(p, data, 0o600)
}

// LoadResume reads a resume record from disk (bounded regular file).
func LoadResume(sessionID string) (ResumeRecord, error) {
	var rec ResumeRecord
	p := ResumeStatePath(sessionID)
	if p == "" {
		return rec, os.ErrNotExist
	}
	data, err := readBoundedRegularFile(p, maxConfigBytes)
	if err != nil {
		return rec, err
	}
	var parsed ResumeRecord
	if err := json.Unmarshal(data, &parsed); err != nil {
		return rec, err
	}
	if parsed.SessionID != "" && !IsValidSessionID(parsed.SessionID) {
		return rec, fmt.Errorf("invalid session id %q in resume file", parsed.SessionID)
	}
	return parsed, nil
}
