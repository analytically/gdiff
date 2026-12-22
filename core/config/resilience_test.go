package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestLoadConfigSurvivesBadDataAndPreservesValidGlobal(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	globalDir := filepath.Join(cfgHome, "gdiff")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	repoDir := t.TempDir()
	repoCfgDir := filepath.Join(repoDir, ".gdiff")
	if err := os.MkdirAll(repoCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Write a valid global config.
	globalTOML := `
theme = "tokyo-night"
tab_width = 2
wheel_scroll_lines = 4
menu_wheel_debounce_ms = 60
model_verbosity = "brief"
`
	if err := os.WriteFile(filepath.Join(globalDir, "config.toml"), []byte(globalTOML), 0o644); err != nil {
		t.Fatal(err)
	}

	// Corrupt repo-local config with mixed valid + invalid types must NOT partially mutate global config.
	badCases := []struct {
		name string
		data []byte
	}{
		{"wrong type after valid key", []byte("theme = \"dracula\"\ntab_width = \"not-a-number\"\n")},
		{"truncated TOML", []byte("theme = \"dracula\n[unclosed")},
		{"binary NUL bytes", []byte{0x00, 0xff, 0xfe, 0x00, 't', 'h', 'e', 'm', 'e'}},
		{"wrong presets type", []byte("theme = \"dracula\"\nreview_presets = \"oops\"\n")},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(repoCfgDir, "config.toml"), tc.data, 0o644); err != nil {
				t.Fatal(err)
			}
			cfg := Load(repoDir)
			if len(cfg.Notices) == 0 {
				t.Fatalf("expected parse notice for %s", tc.name)
			}
			if cfg.Theme != "tokyo-night" {
				t.Fatalf("corrupted repo config leaked theme=%q over global tokyo-night", cfg.Theme)
			}
			if cfg.TabWidth == nil || *cfg.TabWidth != 2 {
				t.Fatalf("expected global tab_width=2 preserved, got %v", cfg.TabWidth)
			}
			if cfg.EffectiveMenuWheelDebounceMs() != 60 {
				t.Fatalf("expected global menu_wheel_debounce_ms=60 preserved, got %d", cfg.EffectiveMenuWheelDebounceMs())
			}
		})
	}
}

func TestConfigRejectsOversizedDirectoryAndFIFO(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	cfgDir := filepath.Join(cfgHome, "gdiff")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.toml")

	// 1. Oversized file (> 2 MiB) is rejected with a notice instead of allocating unbounded memory.
	big := append([]byte("theme = \"dracula\"\n# "), make([]byte, maxConfigBytes+16)...)
	if err := os.WriteFile(cfgPath, big, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if len(cfg.Notices) == 0 || cfg.Theme != "" {
		t.Fatalf("expected oversized config rejected, theme=%q notices=%v", cfg.Theme, cfg.Notices)
	}

	// 2. Directory at config.toml path fails gracefully.
	_ = os.Remove(cfgPath)
	if err := os.Mkdir(cfgPath, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg = Load("")
	if len(cfg.Notices) == 0 {
		t.Fatal("expected notice when config.toml is a directory")
	}
	_ = os.Remove(cfgPath)

	// 3. Named pipe (FIFO) does NOT block startup.
	if runtime.GOOS != "windows" {
		if err := syscall.Mkfifo(cfgPath, 0o644); err == nil {
			cfg = Load("")
			if len(cfg.Notices) == 0 {
				t.Fatal("expected notice when config.toml is a FIFO")
			}
			_ = os.Remove(cfgPath)
		}
	}
}

func TestConfigHostileNumericValuesClampSafely(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	cfgDir := filepath.Join(cfgHome, "gdiff")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		toml      string
		wantWheel int
		wantDeb   int
	}{
		{"wheel_scroll_lines = 9999\nmenu_wheel_debounce_ms = 99999\n", 0, 250},
		{"wheel_scroll_lines = -5\nmenu_wheel_debounce_ms = -100\n", 0, 0},
		{"wheel_scroll_lines = \"bogus\"\n", 0, 45},
		{"wheel_scroll_lines = true\n", 0, 45},
		{"wheel_scroll_lines = \"7\"\nmenu_wheel_debounce_ms = 0\n", 7, 0},
	}
	for _, tc := range cases {
		if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(tc.toml), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := Load("")
		if got := cfg.WheelScrollLinesInt(); got != tc.wantWheel {
			t.Fatalf("%q: WheelScrollLinesInt = %d, want %d", tc.toml, got, tc.wantWheel)
		}
		if got := cfg.EffectiveMenuWheelDebounceMs(); got != tc.wantDeb {
			t.Fatalf("%q: EffectiveMenuWheelDebounceMs = %d, want %d", tc.toml, got, tc.wantDeb)
		}
	}
}

func TestPreferencesAndResumeResilienceAndAtomicWrites(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)

	// Partial type mismatch in preferences.json must NOT leave half-populated fields.
	prefsPath := PreferencesPath()
	if err := os.MkdirAll(filepath.Dir(prefsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prefsPath, []byte(`{"theme":"tokyo-night","wrap":"not-a-bool"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadPreferencesFrom(prefsPath); got.Theme != "" || got.Wrap != nil {
		t.Fatalf("expected empty prefs on partial invalid JSON, got %+v", got)
	}

	// Oversized preferences.json returns empty struct cleanly.
	if err := os.WriteFile(prefsPath, make([]byte, maxConfigBytes+32), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadPreferencesFrom(prefsPath); got.Theme != "" {
		t.Fatalf("expected empty prefs on oversized file, got %+v", got)
	}

	// Atomic SavePreferences leaves 0600 file and no stray .tmp files.
	want := Preferences{Theme: "dracula", ModelVerbosity: "detailed"}
	if err := SavePreferences(want); err != nil {
		t.Fatal(err)
	}
	if got := LoadPreferences(); got.Theme != "dracula" || got.ModelVerbosity != "detailed" {
		t.Fatalf("unexpected prefs round-trip: %+v", got)
	}
	fi, err := os.Stat(prefsPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected prefs perm 0600, got %o", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(prefsPath))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".gdiff-") && strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("stray temp file left behind: %s", e.Name())
		}
	}

	// Atomic SaveResume + LoadResume rejects traversal ID inside JSON payload.
	rec := ResumeRecord{SessionID: "sess-1", RepoDir: "/tmp/repo", Command: "diff", Args: []string{"--cached"}}
	if err := SaveResume(rec); err != nil {
		t.Fatal(err)
	}
	gotRec, err := LoadResume("sess-1")
	if err != nil || gotRec.SessionID != "sess-1" || gotRec.Command != "diff" {
		t.Fatalf("unexpected resume round-trip: %+v err=%v", gotRec, err)
	}
	rp := ResumeStatePath("sess-1")
	if err := os.WriteFile(rp, []byte(`{"sessionId":"../evil"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadResume("sess-1"); err == nil {
		t.Fatal("expected LoadResume to reject traversal sessionId in JSON payload")
	}
}
