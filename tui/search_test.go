package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/search"
	"github.com/gdamore/tcell/v2"
)

func TestSearchModalRenderAndJump(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 26)
	app.screen = sim
	app.width, app.height = 120, 26

	entries := []changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 1},
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ a/a.go\n@@ -1,1 +1,2 @@\n package p\n+var a = 1\n"), entries[0]))
	app.onPatchLoaded(1, diff.ParseSingleFile([]byte("diff --git a/b.go b/b.go\n--- a/b.go\n+++ b/b.go\n@@ -5,1 +5,2 @@\n package p\n+var TargetSym = 2\n"), entries[1]))

	app.showSearchModal = true
	app.searchScope = search.ScopeModified
	app.searchBuf = "TargetSym"
	app.searchBackend = "rg"
	app.searchMatches = []search.Match{
		{File: "b.go", Line: 6, Col: 5, Text: "var TargetSym = 2", Modified: true},
	}
	app.render()
	text := readSimScreen(sim, 120, 26)
	if !strings.Contains(text, "Search") || !strings.Contains(text, "modified") ||
		!strings.Contains(text, "b.go") || !strings.Contains(text, "1 hit") ||
		!strings.Contains(text, "1 match · 1 file") || !strings.Contains(text, "▎") || !strings.Contains(text, "[rg]") {
		t.Fatalf("expected grouped search modal with rg hit, got:\n%s", text)
	}

	// Long snippet is centered around the match so the match is always visible.
	long := strings.Repeat("prefix_", 12) + "INFERENCE_KEY" + strings.Repeat("_suffix", 12)
	win := windowSnippet(long, "inference_key", 40)
	if !strings.Contains(win, "INFERENCE_KEY") || !strings.HasPrefix(win, "…") {
		t.Fatalf("expected match-centered snippet with ellipsis, got %q", win)
	}

	// Tab switches scope from modified -> repo.
	app.handleSearchModalKey(context.Background(), tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.searchScope != search.ScopeRepo {
		t.Fatalf("expected Tab to switch scope to repo, got %v", app.searchScope)
	}
	// Left switches to modified, Right switches to repo.
	app.handleSearchModalKey(context.Background(), tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	if app.searchScope != search.ScopeModified {
		t.Fatalf("expected Left to switch scope to modified, got %v", app.searchScope)
	}
	app.handleSearchModalKey(context.Background(), tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if app.searchScope != search.ScopeRepo {
		t.Fatalf("expected Right to switch scope to repo, got %v", app.searchScope)
	}
	// Restore match (triggerSearch ran async with empty RepoDir) and hit Enter to jump to b.go.
	app.searchMatches = []search.Match{
		{File: "b.go", Line: 6, Col: 5, Text: "var TargetSym = 2", Modified: true},
	}
	app.searchCursor = 0
	app.handleSearchModalKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.showSearchModal {
		t.Fatal("expected Enter to close search modal")
	}
	if app.activeFileIdx() != 1 {
		t.Fatalf("expected Enter to jump to b.go (idx 1), got %d", app.activeFileIdx())
	}

	// Mouse clicks: scope tab switch, wheel scroll, match row click-to-jump, outside-click close.
	app.scrollY = 0
	app.showSearchModal = true
	app.searchScope = search.ScopeModified
	app.searchCursor = 0
	app.searchMatches = []search.Match{
		{File: "a.go", Line: 2, Col: 5, Text: "var a = 1", Modified: true},
		{File: "b.go", Line: 6, Col: 5, Text: "var TargetSym = 2", Modified: true},
	}
	app.render()
	// Wheel down moves cursor to match 1.
	app.handleMouse(tcell.NewEventMouse(app.searchBox[0]+10, app.searchBox[1]+5, tcell.WheelDown, tcell.ModNone))
	if app.searchCursor != 1 {
		t.Fatalf("expected wheel down to select match 1, got %d", app.searchCursor)
	}
	// Click 'repo' scope tab.
	repoTab := app.searchTabHits[1]
	app.handleMouse(tcell.NewEventMouse(repoTab.startX+1, repoTab.y, tcell.Button1, tcell.ModNone))
	if app.searchScope != search.ScopeRepo {
		t.Fatalf("expected clicking repo tab to switch scope, got %v", app.searchScope)
	}
	// Restore and click the b.go match row directly to jump and close modal.
	app.searchMatches = []search.Match{
		{File: "a.go", Line: 2, Col: 5, Text: "var a = 1", Modified: true},
		{File: "b.go", Line: 6, Col: 5, Text: "var TargetSym = 2", Modified: true},
	}
	app.render()
	if len(app.searchRowHits) < 2 {
		t.Fatalf("expected 2 searchRowHits, got %+v", app.searchRowHits)
	}
	bRow := app.searchRowHits[1]
	app.handleMouse(tcell.NewEventMouse(app.searchBox[0]+5, bRow.y, tcell.Button1, tcell.ModNone))
	if app.showSearchModal || app.activeFileIdx() != 1 {
		t.Fatalf("expected clicking b.go row to jump & close modal, got open=%v file=%d", app.showSearchModal, app.activeFileIdx())
	}
	// Clicking outside the modal closes it cleanly.
	app.showSearchModal = true
	app.render()
	app.handleMouse(tcell.NewEventMouse(0, 0, tcell.Button1, tcell.ModNone))
	if app.showSearchModal {
		t.Fatal("expected clicking outside modal to close it")
	}
}
