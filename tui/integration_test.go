package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestFilterClearPreservesActiveFileAndEscRestores(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 22)
	app.screen = sim
	app.width, app.height = 120, 22

	entries := []changeset.FileEntry{
		{Index: 0, Path: "a/alpha.go", Status: changeset.StatusModified, Added: 25},
		{Index: 1, Path: "b/beta.go", Status: changeset.StatusModified, Added: 25},
		{Index: 2, Path: "c/gamma.go", Status: changeset.StatusModified, Added: 25},
	}
	app.applyEntries(entries)
	// Start viewing file 2 (gamma.go).
	startY := app.commitHeaderHeight() + app.layout.offsets[2]
	app.scrollY = startY
	app.syncSidebarToActive()

	// Open filter, type "alpha", then press Esc -> restores pre-filter scrollY and sidebar to gamma.go.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	for _, r := range "alpha" {
		app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	if app.sidebarFilter != "alpha" {
		t.Fatalf("expected filter=alpha, got %q", app.sidebarFilter)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.sidebarFilter != "" {
		t.Fatalf("expected Esc to clear filter, got %q", app.sidebarFilter)
	}
	if app.scrollY != startY || app.activeFileIdx() != 2 {
		t.Fatalf("expected Esc to restore file 2 at y=%d, got file=%d y=%d", startY, app.activeFileIdx(), app.scrollY)
	}
	if pos, ok := app.sidebarFileToRow[2]; !ok || app.sidebarCursor != pos {
		t.Fatalf("expected sidebarCursor synced to gamma.go row %d, got %d (ok=%v)", pos, app.sidebarCursor, ok)
	}

	// Now apply filter "beta" with Enter (moves view to beta.go), then clear via footer chip.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	for _, r := range "beta" {
		app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.activeFileIdx() != 1 {
		t.Fatalf("expected active file=1 (beta.go) after filtering, got %d", app.activeFileIdx())
	}
	app.render()
	app.handleMouse(tcell.NewEventMouse(app.filterClearHit[0]+1, 21, tcell.Button1, tcell.ModNone))
	if app.sidebarFilter != "" || app.activeFileIdx() != 1 {
		t.Fatalf("expected clearing filter to stay on active file 1 (beta.go), got filter=%q file=%d", app.sidebarFilter, app.activeFileIdx())
	}
	if pos, ok := app.sidebarFileToRow[1]; !ok || app.sidebarCursor != pos {
		t.Fatalf("expected sidebarCursor synced to beta.go row %d, got %d", pos, app.sidebarCursor)
	}
}

func TestCollapseExpandedContextAdjustsScrollWithoutJump(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 18)
	app.screen = sim
	app.width, app.height = 100, 18

	patch := []byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -21,2 +21,2 @@\n-old\n+new\n")
	e0 := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	e1 := changeset.FileEntry{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 30}
	app.applyEntries([]changeset.FileEntry{e0, e1})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e0))

	// Simulate a 20-line expanded top gap above hunk 0, and scroll into file 1.
	revealed := make([]string, 20)
	for i := range revealed {
		revealed[i] = "ctx"
	}
	app.slots[0].expandedGaps = map[int]gapState{0: {bottomLines: revealed}}
	app.layout.updateFile(app.slots, 0, false, true)
	file1Before := app.commitHeaderHeight() + app.layout.offsets[1]
	app.scrollY = file1Before

	// Collapsing file 0's expanded context must shift scrollY by -20 so file 1 stays pinned.
	app.toggleAllContextInFile(context.Background(), 0)
	file1After := app.commitHeaderHeight() + app.layout.offsets[1]
	if app.scrollY != file1After {
		t.Fatalf("expected scrollY anchored to file 1 (%d) after collapsing context above, got %d", file1After, app.scrollY)
	}
}

func TestWrapContinuationMarkerAndBlameGutter(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Mode:         changeset.ModeUnified,
		Wrap:         true,
		ShowSidebar:  false,
		LineNumbers:  true,
		HunkHeaders:  true,
		TabWidth:     4,
		Theme:        "github-dark-default",
		PersistPrefs: true,
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 16)
	app.screen = sim
	app.width, app.height = 100, 16

	longLine := strings.Repeat("abcdefghij", 14) // forces wrapping at width 100
	patch := []byte("diff --git a/demo.go b/demo.go\n--- a/demo.go\n+++ b/demo.go\n@@ -1,1 +1,1 @@\n-short\n+" + longLine + "\n")
	e := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	// Soft-wrap renders continuation marker ↳ in gutter.
	app.render()
	wrapped := readSimScreen(sim, 100, 16)
	if !strings.Contains(wrapped, "↳") {
		t.Fatalf("expected wrap continuation marker ↳ in gutter, got:\n%s", wrapped)
	}

	// Toggle blame gutter with 'B' and populate cached blame entry.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'B', tcell.ModNone))
	if !app.opts.Blame {
		t.Fatalf("expected 'B' to enable blame gutter")
	}
	prefs := config.LoadPreferencesFrom(filepath.Join(config.UserStateDir(), "gdiff", "preferences.json"))
	if prefs.Blame == nil || !*prefs.Blame {
		t.Fatalf("expected Blame persisted true, got %+v", prefs.Blame)
	}
	app.slots[0].blame = map[int]changeset.BlameLine{
		1: {Hash: "abc1234", Author: "Mathias", Age: "2d"},
	}
	app.render()
	blamed := readSimScreen(sim, 100, 16)
	if !strings.Contains(blamed, "Mathias") || !strings.Contains(blamed, "2d") || !strings.Contains(blamed, "blame") {
		t.Fatalf("expected blame gutter author/age and footer badge, got:\n%s", blamed)
	}
}

func TestIgnoreModePreservesActiveFileAnchor(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(110, 20)
	app.screen = sim
	app.width, app.height = 110, 20

	e0 := changeset.FileEntry{Index: 0, Path: "imports.go", Status: changeset.StatusModified, Added: 20, Deleted: 2}
	e1 := changeset.FileEntry{Index: 1, Path: "target.go", Status: changeset.StatusModified, Added: 30}
	app.applyEntries([]changeset.FileEntry{e0, e1})
	var patch strings.Builder
	patch.WriteString("diff --git a/imports.go b/imports.go\n--- a/imports.go\n+++ b/imports.go\n@@ -1,2 +1,12 @@\n+import (\n")
	for i := 0; i < 10; i++ {
		patch.WriteString("+\t\"pkg" + itoa(i) + "\"\n")
	}
	patch.WriteString("+)\n")
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patch.String()), e0))

	// Scroll to file 1 (target.go), then cycle into IgnoreImportsFormat (which shrinks file 0).
	app.scrollY = app.commitHeaderHeight() + app.layout.offsets[1]
	app.setIgnoreMode(context.Background(), changeset.IgnoreImportsFormat)
	if got := app.activeFileIdx(); got != 1 {
		t.Fatalf("expected IgnoreImportsFormat to stay anchored on target.go (idx 1), got %d (scrollY=%d)", got, app.scrollY)
	}

	// Simulate full reload via onIndexRefreshed and verify scroll remains anchored to target.go.
	app.onIndexRefreshed([]changeset.FileEntry{e0, e1})
	if got := app.activeFileIdx(); got != 1 {
		t.Fatalf("expected onIndexRefreshed to stay anchored on target.go (idx 1), got %d (scrollY=%d)", got, app.scrollY)
	}
}
