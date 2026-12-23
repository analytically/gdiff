package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/coverage"
	"github.com/gdamore/tcell/v2"
)

func TestCoverageOverlayBadgeToggleAndJump(t *testing.T) {
	opts := changeset.Options{
		Mode:        changeset.ModeSplit,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
		Label:       "HEAD",
	}
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(140, 28)
	app.screen = sim
	app.width, app.height = 140, 28

	app.cov = &coverage.Profile{
		Format: "go",
		Files: map[string][]coverage.Range{
			"cov.go": {
				{StartLine: 2, EndLine: 2, Count: 3},
				{StartLine: 3, EndLine: 3, Count: 0},
			},
		},
	}
	app.showCoverage = true

	patch := []byte(`diff --git a/cov.go b/cov.go
--- a/cov.go
+++ b/cov.go
@@ -1,2 +1,4 @@
 package p
+var hit = 1
+var miss = 2
 func f() {}
`)
	entry := changeset.FileEntry{Index: 0, Path: "cov.go", Status: changeset.StatusModified, Added: 2, Deleted: 0}
	app.applyEntries([]changeset.FileEntry{entry})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, entry))

	app.render()
	text := readSimScreen(sim, 140, 28)
	if !strings.Contains(text, "cov 1/2 (50%)") {
		t.Fatalf("expected coverage badge in header/footer, got:\n%s", text)
	}

	// 'U' jumps to the uncovered added line (row for miss = 2).
	app.scrollY = 0
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'U', tcell.ModNone))
	if !strings.Contains(app.statusMsg, "uncovered: cov.go:3") {
		t.Fatalf("expected jump to cov.go:3, got status=%q", app.statusMsg)
	}

	// 'C' toggles coverage overlay off.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'C', tcell.ModNone))
	if app.showCoverage {
		t.Fatal("expected 'C' to toggle coverage off")
	}
	app.render()
	if strings.Contains(readSimScreen(sim, 140, 28), "cov 1/2 (50%)") {
		t.Fatal("expected coverage badge hidden when toggled off")
	}

	// When no coverage profile is loaded, toggling reports why instead of failing silently.
	app.cov = nil
	app.statusMsg = ""
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'C', tcell.ModNone))
	if !strings.Contains(app.statusMsg, "no coverage profile") {
		t.Fatalf("expected clear status message when toggling coverage with no profile, got %q", app.statusMsg)
	}
	for _, it := range app.menuItems(menuView) {
		if it.label == "Coverage overlay" {
			if !strings.Contains(it.hint, "no file") {
				t.Fatalf("expected View menu coverage hint to show 'no file' when cov==nil, got %q", it.hint)
			}
			app.statusMsg = ""
			it.action(app)
			if !strings.Contains(app.statusMsg, "no coverage profile") {
				t.Fatalf("expected View menu click with no profile to report status, got %q", app.statusMsg)
			}
		}
	}
}
