package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigLoadNoticesAndResume(t *testing.T) {
	cfgHome := t.TempDir()
	stateHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", stateHome)

	if err := os.MkdirAll(filepath.Join(cfgHome, "gdiff"), 0o755); err != nil {
		t.Fatal(err)
	}
	tomlBody := `
theme = "nord"
line_numbers = false
italic_comments = false
[feedback]
enabled = false
[themes.dracula]
base = "nord"
`
	if err := os.WriteFile(filepath.Join(cfgHome, "gdiff", "config.toml"), []byte(tomlBody), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if cfg.Theme != "nord" || cfg.LineNumbers == nil || *cfg.LineNumbers || cfg.ItalicComments == nil || *cfg.ItalicComments {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.FeedbackEnabled() {
		t.Fatal("expected feedback disabled")
	}
	if len(cfg.Notices) == 0 {
		t.Fatal("expected theme collision notice for dracula")
	}

	rec := ResumeRecord{SessionID: "abc", RepoDir: "/tmp/repo", Command: "diff", Args: []string{"origin/main"}}
	if err := SaveResume(rec); err != nil {
		t.Fatal(err)
	}
	got, err := LoadResume("abc")
	if err != nil || got.Command != "diff" || len(got.Args) != 1 || got.Args[0] != "origin/main" {
		t.Fatalf("resume roundtrip failed: %+v err=%v", got, err)
	}
}

func TestResumeStatePathRejectsTraversalAndRelativeXDGConfig(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("XDG_CONFIG_HOME", "relative-evil-config")

	if got := UserConfigDir(); got == "relative-evil-config" {
		t.Fatalf("UserConfigDir accepted relative XDG_CONFIG_HOME=%q, want fallback to ~/.config", got)
	}

	tests := []struct {
		name      string
		sessionID string
	}{
		{name: "dotdot_traversal", sessionID: "../../outside"},
		{name: "slash_subdir", sessionID: "sub/evil"},
		{name: "dot", sessionID: "."},
		{name: "dotdot", sessionID: ".."},
		{name: "empty", sessionID: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if p := ResumeStatePath(test.sessionID); p != "" {
				t.Fatalf("ResumeStatePath(%q) = %q, want empty", test.sessionID, p)
			}
			if err := SaveResume(ResumeRecord{SessionID: test.sessionID, Command: "diff"}); err == nil {
				t.Fatalf("SaveResume(%q) succeeded unexpectedly, want error", test.sessionID)
			}
			if _, err := LoadResume(test.sessionID); err == nil {
				t.Fatalf("LoadResume(%q) succeeded unexpectedly, want error", test.sessionID)
			}
		})
	}
}

func TestConfigHandlesIntegerWheelScrollLinesDecodeErrorsAndHunkCatalogThemes(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	if err := os.MkdirAll(filepath.Join(cfgHome, "gdiff"), 0o755); err != nil {
		t.Fatal(err)
	}

	validTOML := `
theme = "rose-pine"
wheel_scroll_lines = 5
[themes.rose-pine]
base = "nord"
`
	cfgFile := filepath.Join(cfgHome, "gdiff", "config.toml")
	if err := os.WriteFile(cfgFile, []byte(validTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if cfg.Theme != "rose-pine" {
		t.Fatalf("Load failed when wheel_scroll_lines is integer: theme=%q notices=%v", cfg.Theme, cfg.Notices)
	}
	if len(cfg.Notices) == 0 {
		t.Fatalf("expected built-in theme collision notice for rose-pine, got notices=%v", cfg.Notices)
	}

	// Verify wheel_scroll_lines integer & string forms and path helpers.
	if got := cfg.WheelScrollLinesInt(); got != 5 {
		t.Fatalf("WheelScrollLinesInt = %d, want 5", got)
	}
	if got := (Config{WheelScrollLines: "7"}).WheelScrollLinesInt(); got != 7 {
		t.Fatalf("WheelScrollLinesInt(string) = %d, want 7", got)
	}
	if got := (Config{WheelScrollLines: int64(3)}).WheelScrollLinesInt(); got != 3 {
		t.Fatalf("WheelScrollLinesInt(int64) = %d, want 3", got)
	}
	if got := (Config{WheelScrollLines: int(4)}).WheelScrollLinesInt(); got != 4 {
		t.Fatalf("WheelScrollLinesInt(int) = %d, want 4", got)
	}
	if got := (Config{WheelScrollLines: float64(4)}).WheelScrollLinesInt(); got != 0 {
		t.Fatalf("WheelScrollLinesInt(float64) = %d, want 0", got)
	}
	if got := (Config{WheelScrollLines: 99}).WheelScrollLinesInt(); got != 0 {
		t.Fatalf("WheelScrollLinesInt(99) = %d, want 0", got)
	}
	if got := (Config{WheelScrollLines: "auto"}).WheelScrollLinesInt(); got != 0 {
		t.Fatalf("WheelScrollLinesInt(auto) = %d, want 0", got)
	}
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	if got := GlobalExtensionsDir(); got != filepath.Join(cfgHome, "gdiff", "extensions") {
		t.Fatalf("GlobalExtensionsDir = %q", got)
	}
	if got := InstalledExtensionsRoot(); got != filepath.Join(cfgHome, "gdiff", "extensions", "installed") {
		t.Fatalf("InstalledExtensionsRoot = %q", got)
	}
	if got := AppStatePath(); got != filepath.Join(stateHome, "gdiff", "state.json") {
		t.Fatalf("AppStatePath = %q", got)
	}
	if got := PreferencesPath(); got != filepath.Join(stateHome, "gdiff", "preferences.json") {
		t.Fatalf("PreferencesPath = %q", got)
	}
	themeName := "nord"
	if err := SavePreferences(Preferences{Theme: themeName}); err != nil {
		t.Fatalf("SavePreferences: %v", err)
	}
	if got := LoadPreferences(); got.Theme != themeName {
		t.Fatalf("LoadPreferences().Theme = %q, want %q", got.Theme, themeName)
	}

	if err := os.WriteFile(cfgFile, []byte("theme = [unterminated"), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := Load("")
	if len(broken.Notices) == 0 {
		t.Fatal("expected parse error notice on malformed config.toml, got none")
	}
}

func TestConfigDictationCmd(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	dir := filepath.Join(cfgHome, "gdiff")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("dictation_cmd = \"omarchy dictation\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if cfg.DictationCmd != "omarchy dictation" {
		t.Fatalf("DictationCmd = %q, want %q", cfg.DictationCmd, "omarchy dictation")
	}
}

func TestMenuWheelDebounceMs(t *testing.T) {
	if got := (Config{}).EffectiveMenuWheelDebounceMs(); got != 45 {
		t.Fatalf("default = %d, want 45", got)
	}
	zero, neg, huge, custom := 0, -10, 999, 80
	if got := (Config{MenuWheelDebounceMs: &zero}).EffectiveMenuWheelDebounceMs(); got != 0 {
		t.Fatalf("zero = %d, want 0", got)
	}
	if got := (Config{MenuWheelDebounceMs: &neg}).EffectiveMenuWheelDebounceMs(); got != 0 {
		t.Fatalf("neg = %d, want 0", got)
	}
	if got := (Config{MenuWheelDebounceMs: &huge}).EffectiveMenuWheelDebounceMs(); got != 250 {
		t.Fatalf("huge = %d, want 250", got)
	}
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	dir := filepath.Join(cfgHome, "gdiff")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("menu_wheel_debounce_ms = 80\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if cfg.EffectiveMenuWheelDebounceMs() != custom {
		t.Fatalf("toml = %d, want %d", cfg.EffectiveMenuWheelDebounceMs(), custom)
	}
}
