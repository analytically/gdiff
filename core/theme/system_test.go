package theme

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseMacOSAppearance(t *testing.T) {
	if light := ParseMacOSAppearance("Dark\n", nil); light {
		t.Fatal("expected Dark output to be dark mode (light=false)")
	}
	if light := ParseMacOSAppearance("dark", nil); light {
		t.Fatal("expected case-insensitive dark output to be dark mode")
	}
	// macOS deletes AppleInterfaceStyle when in light mode, so defaults exits non-zero.
	if light := ParseMacOSAppearance("", errors.New("exit status 1")); !light {
		t.Fatal("expected missing AppleInterfaceStyle key to be light mode")
	}
	if light := ParseMacOSAppearance("", nil); !light {
		t.Fatal("expected empty output to be light mode")
	}
}

func TestLoadSystemFromOmarchyDir(t *testing.T) {
	dir := t.TempDir()
	themeDir := filepath.Join(dir, "current", "theme")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	colors := "background = \"#1e1e2e\"\nforeground = \"#cdd6f4\"\nmode = \"dark\"\n"
	if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte(colors), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "current", "theme.name"), []byte("catppuccin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "current", "theme.generation"), []byte("gen-42\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_STATE_HOME", dir)
	// Point Omarchy dir directly via symlink/subdir named "omarchy".
	omDir := filepath.Join(dir, "omarchy")
	if err := os.MkdirAll(filepath.Join(omDir, "current", "theme"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(omDir, "current", "theme", "colors.toml"), []byte(colors), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(omDir, "current", "theme.name"), []byte("catppuccin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(omDir, "current", "theme.generation"), []byte("gen-42\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, ok := LoadSystem()
	if !ok {
		t.Fatal("expected LoadSystem() to succeed with Omarchy state present")
	}
	if info.Provider != "omarchy" {
		t.Fatalf("expected provider=omarchy, got %q", info.Provider)
	}
	if info.Name != "catppuccin" {
		t.Fatalf("expected name=catppuccin, got %q", info.Name)
	}
	if info.Generation != "gen-42" {
		t.Fatalf("expected generation=gen-42, got %q", info.Generation)
	}
	if info.Light {
		t.Fatal("expected dark Omarchy theme")
	}
}
