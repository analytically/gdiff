package tui

import (
	"context"
	"os"
	"path/filepath"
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

func TestSearchRepoPreviewAndFilePeekOverlay(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var content strings.Builder
	for i := 1; i <= 30; i++ {
		if i == 15 {
			content.WriteString("func NeedleTarget() int { return 42 }\n")
		} else {
			content.WriteString("var filler = 1\n")
		}
	}
	if err := os.WriteFile(filepath.Join(sub, "other.go"), []byte(content.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 30)

	app := New(changeset.Options{
		RepoDir:     dir,
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		Theme:       "tokyo-night",
	})
	app.screen = sim
	app.width, app.height = 130, 30

	// Path traversal must be rejected.
	if _, err := app.loadRepoFileLines("../outside.go"); err == nil {
		t.Fatal("expected loadRepoFileLines to reject path traversal")
	}

	// Open search modal in repo scope with a match not in the diff.
	app.showSearchModal = true
	app.searchScope = search.ScopeRepo
	app.searchBuf = "NeedleTarget"
	app.searchMatches = []search.Match{
		{File: "pkg/other.go", Line: 15, Col: 6, Text: "func NeedleTarget() int { return 42 }", Modified: false},
	}
	app.render()
	modalFrame := readSimScreen(sim, 130, 30)
	if !strings.Contains(modalFrame, "pkg/other.go:15") || !strings.Contains(modalFrame, "filler") {
		t.Fatalf("expected live preview pane with surrounding context inside search modal, got:\n%s", modalFrame)
	}

	// Enter opens the full read-only peek overlay centered on line 15.
	app.handleSearchModalKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.showSearchModal || !app.peekOpen {
		t.Fatalf("expected search modal closed and peek overlay opened, search=%v peek=%v", app.showSearchModal, app.peekOpen)
	}
	if app.peekLine != 15 || app.peekScroll == 0 {
		t.Fatalf("expected peek centered near line 15, got line=%d scroll=%d", app.peekLine, app.peekScroll)
	}
	app.render()
	peekFrame := readSimScreen(sim, 130, 30)
	if !strings.Contains(peekFrame, "not in diff") || !strings.Contains(peekFrame, "NeedleTarget") || !strings.Contains(peekFrame, "$EDITOR") {
		t.Fatalf("expected read-only peek overlay rendered, got:\n%s", peekFrame)
	}

	// 'y' copies path:line, wheel scrolls, 'q' closes back to diff.
	app.handlePeekKey(tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone))
	if app.statusMsg != "copied pkg/other.go:15" {
		t.Fatalf("unexpected copy status: %q", app.statusMsg)
	}
	prevScroll := app.peekScroll
	app.handlePeekMouse(app.peekBox[0]+4, app.peekBox[1]+5, tcell.WheelDown)
	if app.peekScroll <= prevScroll {
		t.Fatalf("expected wheel down to scroll peek overlay, prev=%d cur=%d", prevScroll, app.peekScroll)
	}
	app.handlePeekKey(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
	if app.peekOpen {
		t.Fatal("expected 'q' to close peek overlay")
	}

	// '/' always opens Search even when the sidebar is focused ('f' handles filter).
	app.focusSidebar = true
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '/', tcell.ModNone))
	if !app.showSearchModal || app.inputMode == inputFilter {
		t.Fatalf("expected '/' with sidebar focused to open search modal, search=%v inputMode=%v", app.showSearchModal, app.inputMode)
	}

	// Right-clicking a search match row opens a context menu on top of Search.
	app.searchMatches = []search.Match{
		{File: "pkg/other.go", Line: 15, Col: 6, Text: "func NeedleTarget() int { return 42 }", Modified: false},
	}
	app.render()
	if len(app.searchRowHits) == 0 {
		t.Fatal("expected searchRowHits populated")
	}
	row := app.searchRowHits[0]
	app.handleMouse(tcell.NewEventMouse(app.searchBox[0]+6, row.y, tcell.Button3, tcell.ModNone))
	if !app.ctxMenuOpen {
		t.Fatal("expected right-click on search row to open context menu")
	}
	app.render()
	ctxFrame := readSimScreen(sim, 130, 30)
	for _, want := range []string{"Peek file", "Copy link to pkg/other.go:15", "Explain this", "Send pointer to agent…"} {
		if !strings.Contains(ctxFrame, want) {
			t.Fatalf("expected %q in search context menu, got:\n%s", want, ctxFrame)
		}
	}
	// Clicking Enter on "Peek file" closes Search and opens the read-only peek overlay.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.showSearchModal || app.ctxMenuOpen || !app.peekOpen {
		t.Fatalf("expected Peek file to close search+ctxMenu and open peek, search=%v ctx=%v peek=%v",
			app.showSearchModal, app.ctxMenuOpen, app.peekOpen)
	}

	// resolvePeekEditorPath must reject a symlink inside RepoDir pointing outside RepoDir.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	symPath := filepath.Join(dir, "escape.go")
	if err := os.Symlink(outside, symPath); err == nil {
		app.peekFile = "escape.go"
		if _, err := app.resolvePeekEditorPath(); err == nil {
			t.Fatal("expected resolvePeekEditorPath to reject escaping symlink")
		}
	}

	// Re-right-clicking a second search row while ctxMenuOpen updates searchCursor and menu target.
	app.closeFilePeek()
	app.showSearchModal = true
	app.searchCursor = 0
	app.searchMatches = []search.Match{
		{File: "pkg/other.go", Line: 10, Col: 1, Text: "first"},
		{File: "pkg/other.go", Line: 20, Col: 1, Text: "second"},
	}
	app.render()
	r0, r1 := app.searchRowHits[0], app.searchRowHits[1]
	app.handleMouse(tcell.NewEventMouse(app.searchBox[0]+6, r0.y, tcell.Button3, tcell.ModNone))
	if !app.ctxMenuOpen || app.searchCursor != 0 {
		t.Fatalf("expected ctxMenu open on row 0, open=%v cur=%d", app.ctxMenuOpen, app.searchCursor)
	}
	// Right-click directly on row 1 (outside ctxMenuBox if shifted, or force box away).
	app.ctxMenuBox = [4]int{90, 2, 20, 6}
	app.handleMouse(tcell.NewEventMouse(app.searchBox[0]+6, r1.y, tcell.Button3, tcell.ModNone))
	if app.searchCursor != 1 {
		t.Fatalf("expected re-right-click to switch searchCursor to 1, got %d", app.searchCursor)
	}
}
