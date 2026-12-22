package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/gdamore/tcell/v2"
)

func TestRunWithScreenExitsCleanlyOnContextCancel(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 24)

	ctx, cancel := context.WithCancel(context.Background())
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		Theme:       "definitely-not-a-real-theme",
		TabWidth:    -4,
		ScrollOff:   -10,
	})
	done := make(chan error, 1)
	go func() {
		done <- app.RunWithScreen(ctx, sim, nil)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean nil exit on reboot/signal cancel, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunWithScreen hung after context cancellation")
	}
}

func TestAppSurvivesBadConfigAndCorruptHotReloadState(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	// Corrupt config.toml and preferences.json.
	if err := os.MkdirAll(filepath.Join(cfgHome, "gdiff"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgHome, "gdiff", "config.toml"), []byte("tab_width = \"bad\"\nmodel_verbosity = \"bogus\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stateHome, "gdiff"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateHome, "gdiff", "preferences.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	neg := -500
	app := New(changeset.Options{
		Theme:               "nonexistent-theme-xyz",
		TabWidth:            -1,
		ScrollOff:           -2,
		MenuWheelDebounceMs: &neg,
	})
	if app.opts.TabWidth != 4 || app.opts.ScrollOff != 0 {
		t.Fatalf("expected safe clamped defaults, got tab=%d scrollOff=%d", app.opts.TabWidth, app.opts.ScrollOff)
	}
	if app.effectiveModelVerbosity() != "normal" {
		t.Fatalf("expected bogus verbosity to fall back to normal, got %q", app.effectiveModelVerbosity())
	}
	if app.menuWheelInterval() != 0 {
		t.Fatalf("expected negative debounce clamped to 0, got %v", app.menuWheelInterval())
	}
	if app.theme.Name == "" {
		t.Fatal("expected fallback theme resolved for unknown theme ID")
	}

	// Corrupt hot-reload state file is discarded and deleted cleanly.
	badReload := filepath.Join(t.TempDir(), "reload.json")
	if err := os.WriteFile(badReload, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(hotReloadStateEnv, badReload)
	if st := consumeReloadState(); st != nil {
		t.Fatalf("expected nil reloadState on corrupt file, got %+v", st)
	}
	if _, err := os.Stat(badReload); !os.IsNotExist(err) {
		t.Fatalf("expected corrupt reload file removed, stat err=%v", err)
	}
}
