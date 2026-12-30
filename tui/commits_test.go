package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/watch"
	"github.com/gdamore/tcell/v2"
)

func TestCommitsSidebarRenderAndNavigation(t *testing.T) {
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
	sim.SetSize(120, 26)
	app.screen = sim
	app.width, app.height = 120, 26

	app.showCommitsSidebar = true
	app.focusSidebar = true
	app.opts.Breadcrumbs = "top"
	app.applyEntries([]changeset.FileEntry{{Index: 0, Path: "pkg/demo.go", Status: changeset.StatusModified, Added: 2}})
	app.commits = []git.CommitMeta{
		{
			Hash:    "1111111111111111111111111111111111111111",
			Short:   "1111111",
			Author:  "Alice",
			Date:    "2h ago",
			Day:     "Dec 20, 2026",
			Subject: "feat: add structural AST mode",
			Body:    "Adds pure-Go AST diffing for Go and JSON.\n\n- Detects renames.\n- Ignores gofmt.\n",
		},
		{
			Hash:    "2222222222222222222222222222222222222222",
			Short:   "2222222",
			Author:  "Bob",
			Date:    "1d ago",
			Day:     "Dec 19, 2026",
			Subject: "fix: word diff spacing",
			Body:    "Coalesces spans across spaces and slashes.\n",
		},
	}
	app.render()
	frame := readSimScreen(sim, 120, 26)
	sidebarX, borderX, diffX, _ := app.sidebarBounds(120)
	if sidebarX != 0 || borderX <= 0 || diffX != borderX+1 {
		t.Fatalf("expected commits sidebar on the left of diff pane, got sidebarX=%d borderX=%d diffX=%d", sidebarX, borderX, diffX)
	}
	if strings.Contains(readSimRow(sim, topBodyY, 120), "pkg › demo.go") {
		t.Fatalf("expected file breadcrumb hidden in commits mode, got %q", readSimRow(sim, topBodyY, 120))
	}
	if app.effectiveBreadcrumbs() != "off" || app.diffTopY() != topBodyY {
		t.Fatalf("expected effectiveBreadcrumbs=off and diffTopY=%d in commits mode", topBodyY)
	}
	for _, want := range []string{"○─ Commits (1) on Dec 20", "○─ Commits (1) on Dec 19", "feat: add structural AST", "Alice · 2h ago", "Bob · 1d ago"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected %q in left-side commits timeline, got:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "⋯") || strings.Contains(frame, "● ") || strings.Contains(frame, "committed ") {
		t.Fatalf("expected '⋯', green dot, and 'committed' removed from commit cards, got:\n%s", frame)
	}
	if strings.Contains(frame, "✦ summary") {
		t.Fatalf("expected redundant top-left summary card removed, got:\n%s", frame)
	}
	// Clicking a commit card on the right selects it.
	if len(app.commitHits) >= 2 {
		app.handleMouse(tcell.NewEventMouse(sidebarX+2, app.commitHits[1].startY, tcell.Button1, tcell.ModNone))
		if app.commitsCursor != 1 {
			t.Fatalf("expected clicking second commit card on right to select idx=1, got %d", app.commitsCursor)
		}
	}

	// Move up with k updates cursor back to 0.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("expected commitsCursor=0, got %d", app.commitsCursor)
	}
	// With focus in the code pane (focusSidebar == false), Down/Up scroll the diff instead of switching commits.
	app.focusSidebar = false
	app.scrollY = 0
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("expected KeyDown without sidebar focus to keep commitsCursor=0, got %d", app.commitsCursor)
	}
	// With focus back in the commits sidebar, Down/Up navigate commits.
	app.focusSidebar = true
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitsCursor != 1 {
		t.Fatalf("expected KeyDown with sidebar focus to move to commit 1, got %d", app.commitsCursor)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("expected KeyUp with sidebar focus to move to commit 0, got %d", app.commitsCursor)
	}
	// Every commit card spans a uniform 5 rows (3 subject lines + meta + divider).
	if len(app.commitHits) > 0 {
		ch := app.commitHits[0].endY - app.commitHits[0].startY
		if ch != 5 {
			t.Fatalf("expected uniform 5-row commit card height, got %d", ch)
		}
	}
}

func TestCommitsModeRestoresOriginalReviewOnExit(t *testing.T) {
	app := New(changeset.Options{
		Source:      changeset.SourceRef,
		Target:      "origin/main",
		Label:       "origin/main",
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
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24

	origEntries := []changeset.FileEntry{
		{Index: 0, Path: "orig/a.go", Status: changeset.StatusModified, Added: 15},
		{Index: 1, Path: "orig/b.go", Status: changeset.StatusModified, Added: 25},
		{Index: 2, Path: "orig/c.go", Status: changeset.StatusModified, Added: 10},
	}
	app.applyEntries(origEntries)
	origScroll := app.commitHeaderHeight() + app.layout.offsets[1]
	app.scrollY = origScroll

	// Enter commits mode (snapshots original review).
	app.toggleCommitsSidebar()
	if !app.showCommitsSidebar || app.savedReview == nil {
		t.Fatalf("expected commits mode active with savedReview snapshot")
	}

	// Simulate browsing an older commit with completely different files.
	app.opts.Source = changeset.SourceShow
	app.opts.Target = "deadbeef"
	app.opts.Label = "deadbeef old commit"
	app.commitShort = "deadbeef"
	app.applyEntries([]changeset.FileEntry{{Index: 0, Path: "old/only.go", Status: changeset.StatusModified, Added: 3}})
	app.scrollY = 0

	// Leave commits mode ('L') -> restores exact original review, files, label, and scroll!
	app.toggleCommitsSidebar()
	if app.showCommitsSidebar || app.savedReview != nil {
		t.Fatalf("expected commits mode closed and snapshot cleared")
	}
	if app.opts.Source != changeset.SourceRef || app.opts.Target != "origin/main" || app.opts.Label != "origin/main" {
		t.Fatalf("expected original opts restored, got source=%v target=%q label=%q", app.opts.Source, app.opts.Target, app.opts.Label)
	}
	if len(app.slots) != 3 || app.slots[1].entry.Path != "orig/b.go" || app.scrollY != origScroll {
		t.Fatalf("expected original 3 files and scrollY=%d restored, got len=%d scrollY=%d", origScroll, len(app.slots), app.scrollY)
	}

	// Verify hunk navigation (] and [) works cleanly after returning from commits mode.
	patch := []byte("diff --git a/orig/a.go b/orig/a.go\n--- a/orig/a.go\n+++ b/orig/a.go\n" +
		"@@ -1,2 +1,2 @@\n-old1\n+new1\n@@ -20,2 +20,2 @@\n-old2\n+new2\n")
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, origEntries[0]))
	app.scrollY = 0
	app.toggleCommitsSidebar()
	app.applyEntries([]changeset.FileEntry{{Index: 0, Path: "old/only.go", Status: changeset.StatusModified, Added: 3}})
	app.toggleCommitsSidebar()
	h0 := app.commitHeaderHeight() + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 0)
	h1 := app.commitHeaderHeight() + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 1)
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	if got := app.diffTargetY(); got != h1 {
		t.Fatalf("expected first ] from top after returning from commits mode to land directly on hunk 1 (%d), got %d", h1, got)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModNone))
	if got := app.diffTargetY(); got != h0 {
		t.Fatalf("expected [ to return to hunk 0 (%d), got %d", h0, got)
	}
}

func TestWordWrapLinesAndEllipsizeRight(t *testing.T) {
	lines := wordWrapLines("Split packages/core/cmd/server into three cohesive files with zero behavior change", 24, 2)
	if len(lines) != 2 {
		t.Fatalf("expected 2 wrapped lines, got %+v", lines)
	}
	if strings.HasSuffix(lines[0], "th") {
		t.Fatalf("expected word-boundary wrap without mid-word split, got %+v", lines)
	}
	if got := ellipsizeRight("superlongfilename.go", 10); got != "superlong…" {
		t.Fatalf("expected right ellipsis, got %q", got)
	}
	for _, tc := range [][2]string{
		{"31 minutes ago", "31m"},
		{"60 minutes ago", "1h"},
		{"65 minutes ago", "1h5m"},
		{"67 minutes ago", "1h7m"},
		{"125 minutes ago", "2h5m"},
		{"2 hours ago", "2h"},
		{"25 hours ago", "1d1h"},
		{"3 days ago", "3d"},
		{"2 weeks ago", "2w"},
		{"5 months ago", "5mo"},
		{"1 year ago", "1y"},
		{"0 seconds ago", "Now"},
		{"15 seconds ago", "Now"},
		{"59 seconds ago", "Now"},
	} {
		if got := compactRelativeDate(tc[0]); got != tc[1] {
			t.Fatalf("compactRelativeDate(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := commitAuthorLabel(git.CommitMeta{Author: "Mathias", Body: "notes\n\nCo-authored-by: Claude Opus <noreply@anthropic.com>"}); got != "Mathias & Claude" {
		t.Fatalf("unexpected co-author label: %q", got)
	}
	if got := commitAuthorLabel(git.CommitMeta{Author: "Mathias", Body: "no trailer"}); got != "Mathias" {
		t.Fatalf("unexpected single-author label: %q", got)
	}

	// Marquee returns full string when it fits, pauses at start, scrolls right, and pauses at end.
	if got := marqueeSlice("short title", 20, 5); got != "short title" {
		t.Fatalf("expected short string unchanged, got %q", got)
	}
	long := "0123456789abcdef" // 16 runes, window=10 -> travel=6
	if got := marqueeSlice(long, 10, 0); got != "0123456789" {
		t.Fatalf("expected initial pause at start, got %q", got)
	}
	if got := marqueeSlice(long, 10, 10); got != "23456789ab" {
		t.Fatalf("expected scroll offset 2 at tick 10, got %q", got)
	}
	if got := marqueeSlice(long, 10, 16); got != "6789abcdef" {
		t.Fatalf("expected pause at end, got %q", got)
	}
}

func TestCommitsSmoothScrollAtomicSwapAndLRU(t *testing.T) {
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
	sim.SetSize(120, 20)
	app.screen = sim
	app.width, app.height = 120, 20
	app.showCommitsSidebar = true

	// Build 18 commits so LRU eviction is exercised past commitCacheMax (16).
	for i := 0; i < 18; i++ {
		h := strings.Repeat(string(rune('a'+(i%26))), 40)
		app.commits = append(app.commits, git.CommitMeta{
			Hash:    h,
			Short:   h[:7],
			Author:  "Alice",
			Date:    "5m ago",
			Subject: "commit subject long enough to exercise marquee scrolling cleanly",
			Body:    "Body paragraph explaining why this commit exists.",
		})
	}

	// Atomic commit swap populates preloaded diffs in the same pass (zero blank flash).
	e0 := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	fd0 := diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new\n"), e0)
	app.applyLoadedCommit(app.commits[0], []changeset.FileEntry{e0}, []changeset.FileDiff{fd0})
	if app.loadedCount != 1 || app.slots[0].diff == nil {
		t.Fatalf("expected preloaded diff applied atomically, got loadedCount=%d diffNil=%v", app.loadedCount, app.slots[0].diff == nil)
	}
	app.render()

	// Mouse wheel over the right-side commits panel scrolls commitsScroll independently without changing commitsCursor.
	origCursor := app.commitsCursor
	sidebarX, _, _, _ := app.sidebarBounds(120)
	app.handleMouse(tcell.NewEventMouse(sidebarX+2, 8, tcell.WheelDown, tcell.ModNone))
	if app.commitsCursor != origCursor {
		t.Fatalf("expected wheel scroll to keep commitsCursor=%d, got %d", origCursor, app.commitsCursor)
	}
	if app.commitsScroll != 1 || !app.commitsManualScroll {
		t.Fatalf("expected commitsScroll=1 and manual scroll enabled, got scroll=%d manual=%v", app.commitsScroll, app.commitsManualScroll)
	}
	app.render()
	if app.commitsScroll != 1 {
		t.Fatalf("expected render() to preserve manual commitsScroll=1, got %d", app.commitsScroll)
	}
	app.moveCommitsCursor(1)
	if app.commitsManualScroll {
		t.Fatalf("expected keyboard moveCommitsCursor to clear manual scroll")
	}

	// Marquee-only repaint updates row 0 without disturbing the diff body.
	beforeRow := readSimRow(sim, topBodyY+2, 120)
	app.marqueeTick = 12
	app.renderMenuMarquee()
	afterRow := readSimRow(sim, topBodyY+2, 120)
	if beforeRow != afterRow {
		t.Fatalf("expected renderMenuMarquee not to alter diff body row")
	}

	// LRU cache evicts only the oldest entry instead of clearing all 16.
	for i := 0; i < 17; i++ {
		app.cacheCurrentCommit(app.commits[i].Hash)
	}
	if len(app.commitCache) != commitCacheMax {
		t.Fatalf("expected commitCache capped at %d, got %d", commitCacheMax, len(app.commitCache))
	}
	if _, ok := app.commitCache[app.commits[0].Hash]; ok {
		t.Fatalf("expected oldest commit evicted from LRU cache")
	}
	if _, ok := app.commitCache[app.commits[1].Hash]; !ok {
		t.Fatalf("expected second-oldest commit retained in LRU cache")
	}
}

func TestMarqueeScrollClickDragAndCompactHelpMenu(t *testing.T) {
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
	sim.SetSize(90, 20)
	app.screen = sim
	app.width, app.height = 90, 20
	app.showCommitsSidebar = true

	// Narrow width (< 100) collapses "Help" label to "?" and keeps click hitbox aligned.
	specs := app.menuSpecs()
	helpSpec := specs[len(specs)-1]
	if helpSpec.label != "?" {
		t.Fatalf("expected Help label '?' at width=90, got %q", helpSpec.label)
	}
	app.handleMouse(tcell.NewEventMouse(helpSpec.left+1, 0, tcell.Button1, tcell.ModNone))
	if app.activeMenu != menuHelp {
		t.Fatalf("expected clicking '?' menu to open menuHelp, got %v", app.activeMenu)
	}
	app.activeMenu = menuNone
	// Theme menu lists all sorted themes with the active theme checked.
	themeItems := app.menuItems(menuTheme)
	themeCount := 0
	for _, it := range themeItems {
		if !it.separator {
			themeCount++
		}
	}
	if themeCount != len(theme.IDs()) {
		t.Fatalf("expected %d theme menu items, got %d", len(theme.IDs()), themeCount)
	}
	checkedCount := 0
	for _, it := range themeItems {
		if it.checked != nil && *it.checked {
			checkedCount++
		}
	}
	if checkedCount != 1 {
		t.Fatalf("expected exactly 1 active theme checked, got %d", checkedCount)
	}

	// Set up a commit summary wider than the row-0 marquee gap (at width=104).
	sim.SetSize(104, 20)
	app.width, app.height = 104, 20
	longMeta := git.CommitMeta{
		Hash:    strings.Repeat("f", 40),
		Short:   "fffffff",
		Subject: "feat: very long commit summary text that definitely overflows the top menu gap so marquee scrolls smoothly",
		Body:    "Detailed explanation paragraph that makes the marquee much longer than the visible gap width on screen.",
	}
	app.commitMeta = &longMeta
	app.commitShort = longMeta.Short
	app.applyEntries([]changeset.FileEntry{{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1}})
	app.render()
	if app.marqueeGap != [2]int{} {
		t.Fatalf("expected menu bar marquee disabled in commits mode, got %v", app.marqueeGap)
	}
	// Restore marquee gap directly (past the Diff | Commits | AST pills) to verify marquee helper interaction logic stays sound.
	app.marqueeGap = [2]int{70, 90}
	app.marqueeText = longMeta.Subject
	midX := app.marqueeGap[0] + 2

	// WheelRight scrolls right and pauses auto-movement; WheelLeft scrolls back.
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.WheelRight, tcell.ModNone))
	if !app.marqueePaused || app.marqueeOffset != 4 {
		t.Fatalf("expected WheelRight to pause and offset=4, got paused=%v offset=%d", app.marqueePaused, app.marqueeOffset)
	}
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.WheelLeft, tcell.ModNone))
	if app.marqueeOffset != 0 {
		t.Fatalf("expected WheelLeft to return offset=0, got %d", app.marqueeOffset)
	}

	// Click toggles pause/resume cleanly.
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.ButtonNone, tcell.ModNone))
	if app.marqueePaused {
		t.Fatalf("expected click release to resume marquee")
	}
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.ButtonNone, tcell.ModNone))
	if !app.marqueePaused {
		t.Fatalf("expected second click release to pause marquee")
	}

	// Drag left pans further into the summary and stays paused on release.
	app.handleMouse(tcell.NewEventMouse(midX+5, 0, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(midX, 0, tcell.ButtonNone, tcell.ModNone))
	if !app.marqueePaused || app.marqueeOffset != 5 {
		t.Fatalf("expected drag left 5 cols to pause at offset=5, got paused=%v offset=%d", app.marqueePaused, app.marqueeOffset)
	}
}

func TestFilterModeUpDownAndCompactCommitCard(t *testing.T) {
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
	sim.SetSize(140, 24)
	app.screen = sim
	app.width, app.height = 140, 24

	meta := git.CommitMeta{
		Hash:    "ef0d92acc2000000000000000000000000000000",
		Short:   "ef0d92acc2",
		Author:  "Alice Dev",
		Email:   "alice@example.com",
		Date:    "10 minutes ago",
		Refs:    "HEAD -> main",
		Parents: "1111111111111111111111111111111111111111",
		Subject: "perf(kernel): 64-thread register-cached layer_norm_quant_u8",
		Body: "layer_norm_quant_u8 ran with 32 threads/row (single SIMD32 subgroup)\n" +
			"doing four global passes over x and two over gamma/beta (mean, centered\n" +
			"variance, min/max, quantize).\n\n",
	}
	app.commitMeta = &meta
	app.commitShort = meta.Short
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "pkg/alpha.go", Status: changeset.StatusModified, Added: 20},
		{Index: 1, Path: "pkg/alpha_test.go", Status: changeset.StatusModified, Added: 20},
		{Index: 2, Path: "pkg/beta.go", Status: changeset.StatusModified, Added: 20},
	})
	app.render()

	// Merged top border holds subject left-aligned + author/age right-aligned; 3 raw body lines + 2 borders = 5 rows.
	hdrH := app.commitHeaderHeight()
	if hdrH != 5 {
		t.Fatalf("expected merged commit header with 3 raw body lines = 5 rows at width=140, got %d", hdrH)
	}
	topRow := readSimRow(sim, topBodyY, 140)
	if strings.Contains(topRow, "ef0d92acc2") {
		t.Fatalf("expected short hash omitted from card top border when menu bar already shows it, got %q", topRow)
	}
	if !strings.Contains(topRow, "perf(kernel):") || !strings.Contains(topRow, "Alice Dev") || !strings.Contains(topRow, "10m") {
		t.Fatalf("expected subject, author, and compact age merged on top border, got %q", topRow)
	}
	if strings.Index(topRow, "perf(kernel):") > strings.Index(topRow, "Alice Dev") {
		t.Fatalf("expected subject left of right-aligned author on top border, got %q", topRow)
	}
	botRow := readSimRow(sim, topBodyY+hdrH-1, 140)
	if strings.Contains(botRow, "Y copy") || strings.Contains(botRow, "R rebase") {
		t.Fatalf("expected action hints removed from bottom border, got %q", botRow)
	}

	// Filter input mode: Up/Down step between filtered file rows and preview them immediately.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	for _, r := range "alpha" {
		app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	if app.inputMode != inputFilter || len(app.filteredIndices()) != 2 {
		t.Fatalf("expected inputFilter with 2 alpha matches, got mode=%v len=%d", app.inputMode, len(app.filteredIndices()))
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.activeFileIdx() != 1 {
		t.Fatalf("expected KeyDown in filter mode to preview pkg/alpha_test.go (idx=1), got idx=%d", app.activeFileIdx())
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.activeFileIdx() != 0 {
		t.Fatalf("expected KeyUp in filter mode to return to pkg/alpha.go (idx=0), got idx=%d", app.activeFileIdx())
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModShift))
	if app.inputMode != inputNone || app.activeFileIdx() != 1 {
		t.Fatalf("expected Enter to keep selected filtered file (idx=1), got mode=%v idx=%d", app.inputMode, app.activeFileIdx())
	}
}

func TestCommitSwitchResetsScrollMomentumRawDiffAndCacheSig(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeSmart,
		ShowSidebar: true,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24
	app.showCommitsSidebar = true

	m1 := git.CommitMeta{Hash: strings.Repeat("1", 40), Short: "1111111", Subject: "commit one"}
	m2 := git.CommitMeta{Hash: "6b295ca49ff68083d9b6de1b0f1e491a5a53d169", Short: "6b295ca", Subject: "perf(kernel): d512"}
	e := changeset.FileEntry{Index: 0, Path: "attention_fp16_flash.cl", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	fd := diff.ParseSingleFile([]byte("diff --git a/attention_fp16_flash.cl b/attention_fp16_flash.cl\n--- a/attention_fp16_flash.cl\n+++ b/attention_fp16_flash.cl\n@@ -1 +1 @@\n-old\n+new\n"), e)

	// Load commit 1, verify rawDiff is populated for filter toggles, and cache it.
	app.applyLoadedCommit(m1, []changeset.FileEntry{e}, []changeset.FileDiff{fd})
	if app.slots[0].rawDiff == nil || app.slots[0].diff == nil {
		t.Fatalf("expected applyLoadedCommit to populate both rawDiff and diff")
	}
	app.cacheCurrentCommit(m1.Hash)
	sigBefore := app.commitOptionsSig()

	// Simulate scrolling vertically & horizontally before switching to commit 2.
	app.scrollY = 42
	app.scrollX = 18
	app.applyLoadedCommit(m2, []changeset.FileEntry{e}, []changeset.FileDiff{fd})
	if app.scrollY != 0 || app.scrollX != 0 || app.scrollTarget != 0 || app.scrollCur != 0 {
		t.Fatalf("expected fresh commit to reset scrollY/scrollX/momentum, got y=%d x=%d target=%v cur=%v", app.scrollY, app.scrollX, app.scrollTarget, app.scrollCur)
	}
	if app.slots[0].rawDiff == nil {
		t.Fatalf("expected commit 2 rawDiff populated")
	}

	// Return to cached commit 1 (cached at scrollY=0, scrollX=0); does NOT inherit commit 2's scroll.
	app.scrollY = 33
	app.scrollX = 12
	app.cacheCurrentCommit(m2.Hash)
	app.applyCachedCommit(m1, app.commitCache[m1.Hash])
	if app.scrollY != 0 || app.scrollX != 0 || app.scrollTarget != 0 || app.scrollCur != 0 {
		t.Fatalf("expected cached commit 1 to restore its own scroll (0,0) and stop momentum, got y=%d x=%d target=%v cur=%v", app.scrollY, app.scrollX, app.scrollTarget, app.scrollCur)
	}
	// Returning to commit 2 restores commit 2's saved scroll position.
	app.applyCachedCommit(m2, app.commitCache[m2.Hash])
	if app.scrollX != 12 {
		t.Fatalf("expected cached commit 2 to restore scrollX=12, got %d", app.scrollX)
	}

	// Changing a diff-affecting option invalidates the cached option signature.
	app.opts.HideGoImports = true
	if app.commitOptionsSig() == sigBefore {
		t.Fatalf("expected commitOptionsSig to change when HideGoImports toggles")
	}
}

func TestBinarySummaryFormatting(t *testing.T) {
	noSizes := &changeset.FileDiff{Binary: true}
	if got := formatBinarySummary(noSizes); got != "Binary file skipped" {
		t.Fatalf("unexpected fallback: %q", got)
	}
	grown := &changeset.FileDiff{
		Entry:    changeset.FileEntry{Status: changeset.StatusModified, Binary: true},
		Binary:   true,
		OldSize:  13243288,
		NewSize:  13299528,
		HasSizes: true,
	}
	got := formatBinarySummary(grown)
	for _, want := range []string{"12.63 MiB", "12.68 MiB", "+54.9 KiB", "+0.42%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in %q", want, got)
		}
	}
	badge, _ := formatBinaryDeltaBadge(grown, appThemeForTest())
	if badge != "bin +54.9 KiB" {
		t.Fatalf("expected badge 'bin +54.9 KiB', got %q", badge)
	}
	added := &changeset.FileDiff{
		Entry:    changeset.FileEntry{Status: changeset.StatusAdded, Binary: true},
		Binary:   true,
		NewSize:  2048,
		HasSizes: true,
	}
	if got := formatBinarySummary(added); got != "Binary · added 2.0 KiB" {
		t.Fatalf("unexpected added summary: %q", got)
	}
	same := &changeset.FileDiff{
		Entry:    changeset.FileEntry{Status: changeset.StatusModified, Binary: true},
		Binary:   true,
		OldSize:  4096,
		NewSize:  4096,
		HasSizes: true,
	}
	if got := formatBinarySummary(same); got != "Binary · 4.0 KiB (same size; contents changed)" {
		t.Fatalf("unexpected same-size summary: %q", got)
	}
}

func appThemeForTest() Theme {
	return New(changeset.Options{Theme: "github-dark-default"}).theme
}

func TestCommitCacheDoesNotCorruptLayoutOffsets(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		FileGap:     1,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 28)
	app.screen = sim
	app.width, app.height = 120, 28
	app.showCommitsSidebar = true

	// Commit A: large first file, binary second file, small third file.
	mA := git.CommitMeta{Hash: "6b295ca49ff68083d9b6de1b0f1e491a5a53d169", Short: "6b295ca49f", Subject: "commit A"}
	var bigPatch strings.Builder
	bigPatch.WriteString("diff --git a/flash.cl b/flash.cl\n--- a/flash.cl\n+++ b/flash.cl\n@@ -1,40 +1,40 @@\n")
	for i := 0; i < 40; i++ {
		bigPatch.WriteString(" line\n")
	}
	eA0 := changeset.FileEntry{Index: 0, Path: "flash.cl", Status: changeset.StatusModified}
	eA1 := changeset.FileEntry{Index: 1, Path: "kernels.bin", Status: changeset.StatusModified, Binary: true}
	eA2 := changeset.FileEntry{Index: 2, Path: "kernels.sha256", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	fdA0 := diff.ParseSingleFile([]byte(bigPatch.String()), eA0)
	fdA1 := changeset.FileDiff{Entry: eA1, Binary: true, OldSize: 1000, NewSize: 2048, HasSizes: true, Loaded: true}
	fdA2 := diff.ParseSingleFile([]byte("diff --git a/kernels.sha256 b/kernels.sha256\n--- a/kernels.sha256\n+++ b/kernels.sha256\n@@ -1,2 +1,2 @@\n-a\n+b\n"), eA2)
	app.applyLoadedCommit(mA, []changeset.FileEntry{eA0, eA1, eA2}, []changeset.FileDiff{fdA0, fdA1, fdA2})
	wantOffsets := append([]int(nil), app.layout.offsets...)
	wantTotal := app.layout.totalRows
	app.cacheCurrentCommit(mA.Hash)

	// Commit B: same number of files (triggers slice backing-array reuse if uncloned) with a tiny first file.
	mB := git.CommitMeta{Hash: "08dc0fe840000000000000000000000000000000", Short: "08dc0fe840", Subject: "commit B"}
	eB0 := changeset.FileEntry{Index: 0, Path: "tiny.go", Status: changeset.StatusModified, Added: 2, Deleted: 1}
	fdB0 := diff.ParseSingleFile([]byte("diff --git a/tiny.go b/tiny.go\n--- a/tiny.go\n+++ b/tiny.go\n@@ -1,2 +1,3 @@\n-old\n+new1\n+new2\n"), eB0)
	app.applyLoadedCommit(mB, []changeset.FileEntry{eB0, eA1, eA2}, []changeset.FileDiff{fdB0, fdA1, fdA2})

	// Return to cached Commit A: offsets and totalRows must be completely intact.
	app.applyCachedCommit(mA, app.commitCache[mA.Hash])
	if app.layout.totalRows != wantTotal {
		t.Fatalf("expected totalRows=%d after returning to cached commit A, got %d", wantTotal, app.layout.totalRows)
	}
	for i := range wantOffsets {
		if app.layout.offsets[i] != wantOffsets[i] {
			t.Fatalf("offset[%d] corrupted after commit switch: got %d, want %d (full=%v vs %v)",
				i, app.layout.offsets[i], wantOffsets[i], app.layout.offsets, wantOffsets)
		}
	}
	app.render()
	frame := readSimScreen(sim, 120, 28)
	if strings.Contains(frame, "kernels.bin") {
		t.Fatalf("expected kernels.bin to stay below flash.cl (offset=%d), not teleport into top viewport:\n%s", wantOffsets[1], frame)
	}
}

func TestCommitPromptBarSelectionAndGapSpacing(t *testing.T) {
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
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24
	app.showCommitsSidebar = true
	app.commitShort = "ef0d92acc2"

	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	fd := diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -20,2 +20,2 @@ func demo()\n-old\n+if err != nil {\n"), e)
	app.applyLoadedCommit(git.CommitMeta{Hash: "ef0d92acc2000000000000000000000000000000", Short: "ef0d92acc2", Subject: "demo"}, []changeset.FileEntry{e}, []changeset.FileDiff{fd})
	app.render()

	// Permanent 3-row prompt bar sits right above footer row (y = 20..22).
	if app.commitPromptBarHeight() != 3 {
		t.Fatalf("expected commitPromptBarHeight=3, got %d", app.commitPromptBarHeight())
	}
	promptRow := readSimRow(sim, 21, 120)
	if !strings.Contains(promptRow, "> ") || strings.Contains(promptRow, "Message ") || strings.Contains(promptRow, "Enter: agy") {
		t.Fatalf("expected clean commit prompt bar without 'Enter: agy', got %q", promptRow)
	}
	// GitHub-clean collapsed gap bar shows @@ header without "unchanged lines" clutter.
	frame := readSimScreen(sim, 120, 24)
	if !strings.Contains(frame, "@@ -20") || strings.Contains(frame, "unchanged lines") {
		t.Fatalf("expected clean '@@ -20' in gap bar without 'unchanged lines', got:\n%s", frame)
	}

	// Simulate clicking the prompt bar, typing a comment, and attaching active selection.
	app.handleMouse(tcell.NewEventMouse(60, 21, tcell.Button1, tcell.ModNone))
	if !app.commitPromptFocused {
		t.Fatalf("expected click on prompt bar to focus input")
	}
	for _, r := range "check edge case" {
		app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	// Select the real rendered "+if err != nil {" code row so selectedText() extracts it cleanly.
	var selRow renderedCodeRow
	for _, r := range app.codeRows {
		if strings.Contains(r.text, "if err != nil {") {
			selRow = r
			break
		}
	}
	if selRow.endX <= selRow.startX {
		t.Fatalf("expected rendered code row containing 'if err != nil {'")
	}
	app.sel = textSelection{active: true, side: selRow.side, anchorY: selRow.y, anchorX: selRow.startX, headY: selRow.y, headX: selRow.startX + 14}
	app.render()
	if !strings.Contains(readSimRow(sim, 21, 120), "@a.go:20") {
		t.Fatalf("expected '@a.go:20' context chip in prompt bar when text is selected, got %q", readSimRow(sim, 21, 120))
	}

	// Enter opens the agent picker with comment + selected snippet pre-attached.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModShift))
	if !app.showAgentPicker {
		t.Fatalf("expected Enter in prompt bar to open agent picker")
	}
	if !strings.Contains(app.agentMessage, "check edge case") || !strings.Contains(app.agentMessage, "if err != nil {") {
		t.Fatalf("expected comment and selected snippet in agentMessage, got %q", app.agentMessage)
	}
}

func TestCommitDescriptionStaysPinnedWhileScrolling(t *testing.T) {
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
	sim.SetSize(120, 28)
	app.screen = sim
	app.width, app.height = 120, 28
	app.showCommitsSidebar = true

	var pb strings.Builder
	pb.WriteString("diff --git a/big.go b/big.go\n--- a/big.go\n+++ b/big.go\n@@ -1,35 +1,35 @@\n")
	for i := 1; i <= 35; i++ {
		pb.WriteString(" line_" + itoa(i) + "\n")
	}
	e := changeset.FileEntry{Index: 0, Path: "big.go", Status: changeset.StatusModified}
	fd := diff.ParseSingleFile([]byte(pb.String()), e)
	meta := git.CommitMeta{
		Hash:    strings.Repeat("d", 40),
		Short:   "ddddddd",
		Author:  "Alice",
		Date:    "5m ago",
		Subject: "feat: keep commit card pinned",
		Body:    "Description stays visible while code scrolls underneath.",
	}
	app.applyLoadedCommit(meta, []changeset.FileEntry{e}, []changeset.FileDiff{fd})

	pinH := app.pinnedCommitHeaderHeight()
	if pinH <= 0 || app.streamCommitHeaderHeight() != 0 {
		t.Fatalf("expected pinned header in commits mode, got pinH=%d streamH=%d", pinH, app.streamCommitHeaderHeight())
	}
	if app.diffTopY() != topBodyY+pinH {
		t.Fatalf("expected diffTopY=%d, got %d", topBodyY+pinH, app.diffTopY())
	}

	// Scroll deep into the diff; the commit description must remain pinned at the top.
	app.scrollY = 18
	app.render()
	if top := readSimRow(sim, topBodyY, 120); !strings.Contains(top, "keep commit card pinned") {
		t.Fatalf("expected pinned subject at topBodyY after scrolling, got %q", top)
	}
	if body := readSimRow(sim, topBodyY+1, 120); !strings.Contains(body, "Description stays visible") {
		t.Fatalf("expected pinned body after scrolling, got %q", body)
	}
	below := readSimScreen(sim, 120, 28)
	if !strings.Contains(below, "line_20") {
		t.Fatalf("expected code underneath to scroll to line_20, got:\n%s", below)
	}
}

func TestPaletteThemesDeterministicAndMouseWheelScoped(t *testing.T) {
	app := New(changeset.Options{Theme: "github-dark-default"})
	app.width, app.height = 120, 28
	first := app.paletteCommands()
	for i := 0; i < 10; i++ {
		next := app.paletteCommands()
		if len(next) != len(first) {
			t.Fatalf("palette command count drifted: %d vs %d", len(next), len(first))
		}
		for j := range first {
			if next[j].label != first[j].label {
				t.Fatalf("palette order shuffled on call %d at index %d: %q vs %q", i, j, next[j].label, first[j].label)
			}
		}
	}
	// Mouse wheel scrolls paletteIdx instead of scrolling the diff behind the modal.
	app.showPalette = true
	app.paletteIdx = 0
	app.scrollY = 5
	app.handleMouse(tcell.NewEventMouse(60, 10, tcell.WheelDown, tcell.ModNone))
	if app.paletteIdx != 1 || app.scrollY != 5 {
		t.Fatalf("expected wheel down to move paletteIdx=1 without changing scrollY=5, got idx=%d scrollY=%d", app.paletteIdx, app.scrollY)
	}
}

func TestMenuDropdownHitBoundsAndMouseQuit(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(120, 28)

	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.screen = sim
	app.width, app.height = 120, 28
	app.activeMenu = menuTheme
	app.render()

	// Clicking far right outside the Theme dropdown box must dismiss without changing theme.
	origTheme := app.theme.Name
	app.handleMouse(tcell.NewEventMouse(115, 3, tcell.Button1, tcell.ModNone))
	if app.activeMenu != menuNone {
		t.Fatalf("expected outside click to close menu, got %v", app.activeMenu)
	}
	if app.theme.Name != origTheme {
		t.Fatalf("expected outside click not to change theme, got %q want %q", app.theme.Name, origTheme)
	}

	// Clicking Quit inside Help menu sets quitRequested.
	app.activeMenu = menuHelp
	app.render()
	bx, by, _, bh := app.menuBox[0], app.menuBox[1], app.menuBox[2], app.menuBox[3]
	app.handleMouse(tcell.NewEventMouse(bx+2, by+bh-2, tcell.Button1, tcell.ModNone))
	if !app.quitRequested {
		t.Fatalf("expected clicking Help->Quit to set quitRequested=true")
	}
}

func TestLiveThemePreviewAndCycleHotkey(t *testing.T) {
	app := New(changeset.Options{Theme: "github-dark-default"})
	app.width, app.height = 120, 28

	// Cycle theme with 't' advances to the next sorted theme ID.
	ids := theme.IDs()
	startIdx := 0
	for i, id := range ids {
		if id == "github-dark-default" {
			startIdx = i
			break
		}
	}
	wantNext := ids[(startIdx+1)%len(ids)]
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModNone))
	if app.opts.Theme != wantNext {
		t.Fatalf("expected 't' to cycle to %q, got %q", wantNext, app.opts.Theme)
	}

	// Live preview in Command Palette updates app.theme without changing app.opts.Theme,
	// and Esc restores the original theme cleanly.
	orig := app.opts.Theme
	origName := app.theme.Name
	app.showPalette = true
	app.paletteBuf = "theme: dracula"
	app.paletteIdx = 0
	app.syncPaletteThemePreview()
	if app.theme.Name != "dracula" || app.opts.Theme != orig {
		t.Fatalf("expected live preview dracula while keeping opts.Theme=%q, got theme=%q opts=%q", orig, app.theme.Name, app.opts.Theme)
	}
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.theme.Name != origName || app.themePreviewActive {
		t.Fatalf("expected Esc to restore theme %q and clear preview, got %q active=%v", origName, app.theme.Name, app.themePreviewActive)
	}

	// Live preview in Theme menu commits on Enter.
	app.activeMenu = menuTheme
	app.menuCursor = 0
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if !app.themePreviewActive {
		t.Fatalf("expected moving in Theme menu to activate live preview")
	}
	wantCommitted := app.menuItems(menuTheme)[app.menuCursor].label
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.opts.Theme != wantCommitted || app.themePreviewActive {
		t.Fatalf("expected Enter in Theme menu to commit %q, got opts=%q active=%v", wantCommitted, app.opts.Theme, app.themePreviewActive)
	}

	// Pressing 't' while the Theme menu is open cycles theme, moves cursor, and checks the active row.
	app.activeMenu = menuTheme
	app.menuCursor = app.activeThemeMenuIndex()
	before := app.opts.Theme
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModNone))
	if app.opts.Theme == before {
		t.Fatalf("expected 't' inside Theme menu to cycle away from %q", before)
	}
	menuItems := app.menuItems(menuTheme)
	if menuItems[app.menuCursor].label != app.opts.Theme {
		t.Fatalf("expected menuCursor %d (%q) to match active theme %q", app.menuCursor, menuItems[app.menuCursor].label, app.opts.Theme)
	}
	if menuItems[app.menuCursor].checked == nil || !*menuItems[app.menuCursor].checked {
		t.Fatalf("expected cycled theme row %q to be checked", app.opts.Theme)
	}
}

func TestMenuBarRightAlignedNoCommitsLabelAndQuestionHelp(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim init: %v", err)
	}
	defer sim.Fini()
	const w, h = 140, 24
	sim.SetSize(w, h)

	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.screen = sim
	app.width, app.height = w, h
	app.showCommitsSidebar = true
	app.commitShort = "570f5bf707"
	app.commitMeta = &git.CommitMeta{
		Hash:    strings.Repeat("5", 40),
		Short:   "570f5bf707",
		Subject: "refactor: update files",
	}
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 1},
		{Index: 2, Path: "c.bin", Status: changeset.StatusModified, Binary: true},
		{Index: 3, Path: "d.cl", Status: changeset.StatusModified, Added: 1},
		{Index: 4, Path: "e.sha256", Status: changeset.StatusModified, Added: 1},
	})
	app.render()
	row0 := readSimRow(sim, 0, w)
	if !strings.Contains(row0, " ? ") {
		t.Fatalf("expected Help menu to render as '?' at width=%d, got %q", w, row0)
	}
	if strings.Contains(row0, "commits ") {
		t.Fatalf("expected redundant 'commits' label removed from menu bar, got %q", row0)
	}
	trimmed := strings.TrimRight(row0, " ")
	if !strings.HasSuffix(trimmed, ".sha256") {
		t.Fatalf("expected right-aligned summary ending with '.sha256', got %q", row0)
	}
	if !strings.Contains(row0, "5 files · .go 2 · .bin · .cl · .sha256") {
		t.Fatalf("expected count 1 omitted from file type summary, got %q", row0)
	}
	if idx := len([]rune(trimmed)); idx != w-1 {
		t.Fatalf("expected right-aligned summary to end at col %d (1-col right margin), got col %d in %q", w-1, idx, row0)
	}
}

func TestThemeMenuTCyclesAfterPromptFocusAndPreview(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 40)

	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.screen = sim
	app.width, app.height = 120, 40
	app.showCommitsSidebar = true
	app.commitPromptFocused = true
	app.commitPromptBuf = "keep"

	// Clicking View menu label must blur commitPromptFocused.
	specs := app.menuSpecs()
	viewSpec := specs[0]
	app.handleMouse(tcell.NewEventMouse(viewSpec.left+1, 0, tcell.Button1, tcell.ModNone))
	if app.activeMenu != menuView || app.commitPromptFocused {
		t.Fatalf("expected clicking View to open menuView and blur prompt, menu=%v promptFocused=%v", app.activeMenu, app.commitPromptFocused)
	}
	app.render()
	themeRow := -1
	for i, it := range app.menuItems(menuView) {
		if it.submenu == menuTheme {
			themeRow = i
			break
		}
	}
	if themeRow < 0 {
		t.Fatal("expected Theme submenu item inside View menu")
	}
	bx, by := app.menuBox[0], app.menuBox[1]
	// Hovering View->Theme cascades the Theme submenu immediately next to View (no overlap).
	app.handleMouse(tcell.NewEventMouse(bx+2, by+1+themeRow-app.menuScroll, tcell.ButtonNone, tcell.ModNone))
	if app.activeMenu != menuView || !app.themeSubOpen {
		t.Fatalf("expected hovering View->Theme to open cascading submenu, menu=%v subOpen=%v", app.activeMenu, app.themeSubOpen)
	}
	app.render()
	if app.themeSubBox[0] < app.menuBox[0]+app.menuBox[2] {
		t.Fatalf("expected Theme submenu (%v) beside View menu (%v), not overlapping", app.themeSubBox, app.menuBox)
	}
	// Pointer cursor works inside the cascading Theme submenu.
	if got := app.cursorShapeAt(app.themeSubBox[0]+2, app.themeSubBox[1]+1, tcell.ButtonNone); got != mouseCursorPointer {
		t.Fatalf("expected pointer cursor inside Theme submenu, got %q", got)
	}
	// Move down to preview, then press 't' — must advance themeSubCursor (not jump back to old opts.Theme).
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	afterDown := app.themeSubCursor
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModNone))
	wantCursor := (afterDown + 1) % len(app.menuItems(menuTheme))
	if app.themeSubCursor != wantCursor {
		t.Fatalf("expected 't' after preview to advance themeSubCursor %d -> %d, got %d", afterDown, wantCursor, app.themeSubCursor)
	}
	if app.commitPromptBuf != "keep" {
		t.Fatalf("expected commitPromptBuf untouched, got %q", app.commitPromptBuf)
	}
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'T', tcell.ModNone))
	if app.themeSubCursor != afterDown {
		t.Fatalf("expected 'T' to cycle back to %d, got %d", afterDown, app.themeSubCursor)
	}
	// Hovering another View item closes the cascading submenu cleanly.
	app.handleMouse(tcell.NewEventMouse(bx+2, by+1, tcell.ButtonNone, tcell.ModNone))
	if app.themeSubOpen || app.activeMenu != menuView {
		t.Fatalf("expected hovering another View item to close submenu, menu=%v subOpen=%v", app.activeMenu, app.themeSubOpen)
	}
	// Re-open via hover, close via Left (keeps View open on Theme row), reopen via Right.
	app.handleMouse(tcell.NewEventMouse(bx+2, by+1+themeRow-app.menuScroll, tcell.ButtonNone, tcell.ModNone))
	if !app.themeSubOpen {
		t.Fatal("expected hover on Theme to re-open submenu")
	}
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	if app.activeMenu != menuView || app.themeSubOpen || app.menuCursor != themeRow {
		t.Fatalf("expected Left to close submenu and stay on View[%d], got menu=%v subOpen=%v cursor=%d", themeRow, app.activeMenu, app.themeSubOpen, app.menuCursor)
	}
	app.handleKeyEvent(t.Context(), tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if app.activeMenu != menuView || !app.themeSubOpen {
		t.Fatalf("expected Right on View->Theme to open cascading submenu, menu=%v subOpen=%v", app.activeMenu, app.themeSubOpen)
	}
}

func TestCommitHeaderPreservesRawFormattingAndScrolls(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim init: %v", err)
	}
	defer sim.Fini()
	const w, h = 120, 30
	sim.SetSize(w, h)

	bodyLines := []string{
		"Paragraph one line A",
		"Paragraph one line B",
		"",
		"- Bullet 1",
		"- Bullet 2",
		"  - Nested bullet",
		"",
		"Verification:",
		"  line 9",
		"  line 10",
		"  line 11",
		"  line 12",
	}
	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.screen = sim
	app.width, app.height = w, h
	app.showCommitsSidebar = true
	app.commitMeta = &git.CommitMeta{
		Hash:    strings.Repeat("a", 40),
		Short:   "aaaaaaaaaa",
		Subject: "feat: long formatted commit",
		Body:    strings.Join(bodyLines, "\n"),
	}
	app.commitShort = app.commitMeta.Short
	app.applyEntries([]changeset.FileEntry{{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1}})
	app.render()

	gotAll := app.commitHeaderLines(*app.commitMeta)
	if len(gotAll) != len(bodyLines) {
		t.Fatalf("expected %d raw body lines preserved, got %d: %q", len(bodyLines), len(gotAll), gotAll)
	}
	if gotAll[2] != "" || gotAll[5] != "  - Nested bullet" {
		t.Fatalf("expected blank line and indent preserved, got %q", gotAll)
	}

	// Bottom rule shows scroll range when body exceeds max pinned rows (8).
	pinH := app.pinnedCommitHeaderHeight()
	botRow := readSimRow(sim, topBodyY+pinH-1, w)
	if !strings.Contains(botRow, " 1–8 / 12 ") {
		t.Fatalf("expected scroll range indicator in pinned header bottom rule, got %q", botRow)
	}

	// Mouse wheel over pinned card scrolls commitHdrScroll without scrolling diff below.
	bx, by := app.commitHdrBox[0], app.commitHdrBox[1]
	app.scrollY = 0
	app.handleMouse(tcell.NewEventMouse(bx+4, by+2, tcell.WheelDown, tcell.ModNone))
	if app.commitHdrScroll != 2 || app.scrollY != 0 {
		t.Fatalf("expected wheel over header to scroll commitHdrScroll=2 with scrollY=0, got hdr=%d diff=%d", app.commitHdrScroll, app.scrollY)
	}
	app.render()
	if got := readSimRow(sim, topBodyY+pinH-1, w); !strings.Contains(got, " 3–10 / 12 ") {
		t.Fatalf("expected updated scroll range ↕ 3–10 / 12, got %q", got)
	}
}

func TestDrawHunkBarASTHeaderRightAlignedRange(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim init: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(100, 10)
	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.screen = sim
	app.width, app.height = 100, 10

	app.drawHunkBar(0, 0, 100, "◈ OpenCL AST · kernel mha_f32_gqa_q8_0_paged_d128 · -3566,5 +3566,5")
	row0 := readSimRow(sim, 0, 100)
	if !strings.Contains(row0, "OpenCL AST") || !strings.Contains(row0, "kernel mha_f32_gqa_q8_0_paged_d128") {
		t.Fatalf("expected rich OpenCL AST header, got %q", row0)
	}
	if !strings.HasSuffix(strings.TrimRight(row0, " "), "-3566,5 +3566,5") {
		t.Fatalf("expected right-aligned line range, got %q", row0)
	}

	app.drawHunkBar(0, 1, 100, "@@ -501 +501 @@ ~ modified func saveMetricsLedger")
	row1 := readSimRow(sim, 1, 100)
	if !strings.Contains(row1, "~ modified") || !strings.Contains(row1, "func saveMetricsLedger") {
		t.Fatalf("expected rich Go AST header, got %q", row1)
	}
	if !strings.HasSuffix(strings.TrimRight(row1, " "), "-501 +501") {
		t.Fatalf("expected right-aligned Go AST line range, got %q", row1)
	}
}

func TestCommitsModeReloadRefreshesAllCommitsAgesCachesAndSelection(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	makeBigGo := func(v int) []byte {
		var sb strings.Builder
		sb.WriteString("package p\n\n")
		for line := 1; line <= 32; line++ {
			fmt.Fprintf(&sb, "var V%02d = %d // wide trailing comment so horizontal scroll offset remains valid inside the diff viewport\n", line, v*100+line)
		}
		return []byte(sb.String())
	}

	for i := 1; i <= 5; i++ {
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(i), 0o644)
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "add", "f.go")
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "commit", "-qm", fmt.Sprintf("commit_%d_subject", i))
	}

	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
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
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.runCtx = ctx

	drainCommitsEvents := func() {
		app.wg.Wait()
		for sim.HasPendingEvent() {
			switch e := sim.PollEvent().(type) {
			case *commitsLoadedEvent:
				app.handleCommitsLoaded(e)
			case *commitDiffLoadedEvent:
				if !app.showCommitsSidebar {
					continue
				}
				if e.err == nil {
					app.applyLoadedCommit(e.meta, e.entries, e.diffs)
				}
			}
			app.wg.Wait()
		}
	}

	// Enter commits mode ('L') -> loads 5 commits (more than 4 visible cards so list is scrollable).
	app.toggleCommitsSidebar()
	drainCommitsEvents()
	if len(app.commits) != 5 {
		t.Fatalf("expected 5 initial commits, got %d", len(app.commits))
	}

	// Select older commit (idx 2), wheel-scroll commit list down by +1, scroll deep into diff, and inject stale card cache.
	c3Hash := app.commits[2].Hash
	app.selectCommit(2)
	drainCommitsEvents()
	app.scrollCommitsBy(1)
	app.scrollY = 4
	app.scrollX = 6
	app.render()
	if app.commitsScroll != 1 || !app.commitsManualScroll || app.scrollY != 4 {
		t.Fatalf("precondition failed: commitsScroll=%d manual=%v scrollY=%d",
			app.commitsScroll, app.commitsManualScroll, app.scrollY)
	}
	app.commitCardCache[c3Hash] = cachedCommitCard{
		wrapped:     []string{"STALE_CARD_SUBJECT"},
		authorLabel: "StaleAuthor",
		age:         "99y",
		shortHash:   "stale",
	}

	// Land 2 new commits in git while commits mode is open.
	for i := 6; i <= 7; i++ {
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(i), 0o644)
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "commit", "-qam", fmt.Sprintf("commit_%d_fresh", i))
	}

	// Press 'r' in commits mode -> must refresh ALL commits & purge caches WITHOUT resetting the commit being viewed or scroll!
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
	drainCommitsEvents()
	app.render()

	if len(app.commits) != 7 {
		t.Fatalf("expected 7 commits after reload, got %d", len(app.commits))
	}
	// c3Hash shifted from index 2 -> index 4 when 2 new commits landed; cursor & scroll must follow it!
	if app.commitsCursor != 4 || app.commits[app.commitsCursor].Hash != c3Hash {
		t.Fatalf("expected reload to preserve active commit %s at shifted cursor 4, got cursor=%d hash=%s",
			c3Hash, app.commitsCursor, app.commits[app.commitsCursor].Hash)
	}
	if app.commitsScroll != 3 || !app.commitsManualScroll {
		t.Fatalf("expected reload with new commits to shift commitsScroll 1->3 (3,true), got (%d,%v)",
			app.commitsScroll, app.commitsManualScroll)
	}
	if !app.unreadCommits[app.commits[0].Hash] || !app.unreadCommits[app.commits[1].Hash] {
		t.Fatalf("expected new commits marked unread, got %+v", app.unreadCommits)
	}
	if app.scrollY != 4 || app.scrollX != 6 {
		t.Fatalf("expected reload to preserve diff scrollY=4 scrollX=6, got (%d,%d)", app.scrollY, app.scrollX)
	}
	if cc, ok := app.commitCardCache[c3Hash]; ok && cc.age == "99y" {
		t.Fatalf("expected commitCardCache purged on reload, still had stale entry: %+v", cc)
	}
	if _, poisoned := app.commitCache[c3Hash]; poisoned {
		t.Fatalf("expected selectCommit after reload NOT to re-cache stale pre-reload commit %s", c3Hash)
	}
	// Header shows "2 new" while scroll remains anchored; scrolling to top reveals the new commits.
	app.render()
	screenText := readSimScreen(sim, 130, 28)
	if !strings.Contains(screenText, "2 new") || !strings.Contains(screenText, "commit_3_subject") {
		t.Fatalf("expected unread badge and anchored commit visible while scrolled down, got:\n%s", screenText)
	}
	app.commitsScroll = 0
	app.commitsManualScroll = true
	app.render()
	screenText = readSimScreen(sim, 130, 28)
	if !strings.Contains(screenText, "commit_7_fresh") || !strings.Contains(screenText, "commit_6_fresh") {
		t.Fatalf("expected new commits rendered at top of sidebar after scrolling up, got:\n%s", screenText)
	}

	// Also verify exiting commits mode ('L'), landing commit_8_reenter, and re-entering ('L') refreshes the commit list.
	app.toggleCommitsSidebar()
	_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(8), 0o644)
	gitRun("Alice", "2026-01-08T00:00:00Z", "commit", "-qam", "commit_8_reenter")
	app.toggleCommitsSidebar()
	drainCommitsEvents()
	if len(app.commits) != 8 || app.commits[0].Subject != "commit_8_reenter" {
		t.Fatalf("expected re-entering commits mode ('L') to refresh commits list, got len=%d top=%+v", len(app.commits), app.commits[0])
	}
}

func TestCommitsModeReloadPathspecsWatchSessionAndShortcuts(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	makeBigGo := func(v int) []byte {
		var sb strings.Builder
		sb.WriteString("package p\n\n")
		for line := 1; line <= 32; line++ {
			fmt.Fprintf(&sb, "var V%02d = %d // wide trailing comment so horizontal scroll offset remains valid inside the diff viewport\n", line, v*100+line)
		}
		return []byte(sb.String())
	}

	_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(1), 0o644)
	gitRun("Alice", "2026-01-01T00:00:00Z", "add", "f.go")
	gitRun("Alice", "2026-01-01T00:00:00Z", "commit", "-qm", "c1_code")

	_ = os.WriteFile(filepath.Join(repo, "f_test.go"), []byte("package p\nvar T = 1\n"), 0o644)
	gitRun("Alice", "2026-01-02T00:00:00Z", "add", "f_test.go")
	gitRun("Alice", "2026-01-02T00:00:00Z", "commit", "-qm", "c2_test_only")

	_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(2), 0o644)
	gitRun("Alice", "2026-01-03T00:00:00Z", "commit", "-qam", "c3_code")

	newHarness := func(pathspecs []string) (*App, tcell.SimulationScreen, func(), context.Context) {
		app := New(changeset.Options{
			Source:      changeset.SourceWorkingTree,
			RepoDir:     repo,
			Pathspecs:   pathspecs,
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
		t.Cleanup(func() { sim.Fini() })
		sim.SetSize(130, 28)
		app.screen = sim
		app.width, app.height = 130, 28
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		app.runCtx = ctx
		drain := func() {
			app.wg.Wait()
			for sim.HasPendingEvent() {
				switch e := sim.PollEvent().(type) {
				case *commitsLoadedEvent:
					app.handleCommitsLoaded(e)
				case *commitDiffLoadedEvent:
					if !app.showCommitsSidebar {
						continue
					}
					if e.err == nil {
						app.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
					}
				}
				app.wg.Wait()
			}
		}
		return app, sim, drain, ctx
	}

	t.Run("diff_pathspecs_do_not_hide_commit_files_and_restore_on_exit", func(t *testing.T) {
		app, _, drain, ctx := newHarness([]string{".", ":!*_test.go"})
		app.toggleCommitsSidebar()
		drain()
		// Select c2_test_only (idx 1) and reload: must show f_test.go despite diff-mode :!*_test.go pathspec!
		app.selectCommit(1)
		drain()
		if len(app.slots) != 1 || app.slots[0].entry.Path != "f_test.go" {
			t.Fatalf("commits mode filtered out f_test.go via diff-mode pathspecs: slots=%+v", app.slots)
		}
		// Land a new test-only commit at HEAD, press 'r' (preserves current commit), then move to top commit 0: must display f_test.go!
		_ = os.WriteFile(filepath.Join(repo, "f_test.go"), []byte("package p\nvar T = 2\n"), 0o644)
		gitRun("Alice", "2026-01-04T00:00:00Z", "commit", "-qam", "c4_test_head")
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
		drain()
		if app.commits[0].Subject != "c4_test_head" {
			t.Fatalf("expected c4_test_head at top of reloaded commits list, got %q", app.commits[0].Subject)
		}
		app.selectCommit(0)
		drain()
		if len(app.slots) != 1 || app.slots[0].entry.Path != "f_test.go" {
			t.Fatalf("reload in commits mode hid f_test.go via diff-mode pathspecs: slots=%+v", app.slots)
		}
		// Exit commits mode ('L'): original diff-mode Pathspecs must be restored.
		app.toggleCommitsSidebar()
		if len(app.opts.Pathspecs) != 2 || app.opts.Pathspecs[1] != ":!*_test.go" {
			t.Fatalf("exiting commits mode lost diff-mode Pathspecs: got %+v", app.opts.Pathspecs)
		}
	})

	t.Run("watch_full_refresh_preserves_commit_and_scroll_position", func(t *testing.T) {
		app, _, drain, ctx := newHarness(nil)
		app.toggleCommitsSidebar()
		drain()

		// Viewing a scrollable commit while scrolled: watch FullRefresh must refresh all commits
		// while preserving the exact commit hash AND relative scroll position (never resetting to 0!).
		app.selectCommit(1)
		drain()
		anchoredHash := app.commits[1].Hash
		app.scrollY = 4
		app.scrollX = 4
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(5), 0o644)
		gitRun("Alice", "2026-01-05T00:00:00Z", "commit", "-qam", "c5_watch_top")
		app.onWatchEvent(ctx, watch.Event{FullRefresh: true})
		drain()
		if app.commits[0].Subject != "c5_watch_top" {
			t.Fatalf("watch FullRefresh did not refresh new top commit: got %q", app.commits[0].Subject)
		}
		if app.commits[app.commitsCursor].Hash != anchoredHash || app.commitsCursor != 2 {
			t.Fatalf("watch FullRefresh reset active commit instead of keeping %s at cursor 2 (cursor=%d)", anchoredHash, app.commitsCursor)
		}
		if app.scrollY != 4 || app.scrollX != 4 {
			t.Fatalf("watch FullRefresh reset diff scroll (got Y=%d X=%d, want Y=4 X=4)", app.scrollY, app.scrollX)
		}
	})

	t.Run("session_reload_ctrl_r_f5_view_menu_and_diff_mode_preserve_browsing_state", func(t *testing.T) {
		app, _, drain, ctx := newHarness(nil)
		app.toggleCommitsSidebar()
		drain()

		// 1) session reload refreshes all commits while preserving the viewed commit and scroll!
		viewedHash := app.commits[2].Hash
		app.selectCommit(2)
		drain()
		app.scrollCommitsBy(1)
		app.scrollY = 4
		app.scrollX = 5
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(7), 0o644)
		gitRun("Alice", "2026-01-07T00:00:00Z", "commit", "-qam", "c7_session_reload")
		app.applySessionReload(ctx, session.Request{Action: "reload"})
		drain()
		if app.commits[0].Subject != "c7_session_reload" {
			t.Fatalf("session reload did not refresh top commit: got %q", app.commits[0].Subject)
		}
		if app.commits[app.commitsCursor].Hash != viewedHash || app.commitsScroll != 2 || !app.commitsManualScroll || app.scrollY != 4 || app.scrollX != 5 {
			t.Fatalf("session reload changed browsing state: cursor=%d (hash=%s want=%s) listScroll=%d (want 2) manual=%v scrollY=%d scrollX=%d",
				app.commitsCursor, app.commits[app.commitsCursor].Hash, viewedHash, app.commitsScroll, app.commitsManualScroll, app.scrollY, app.scrollX)
		}

		// 2) Ctrl+R refreshes all commits while keeping viewed commit & scroll.
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(8), 0o644)
		gitRun("Alice", "2026-01-08T00:00:00Z", "commit", "-qam", "c8_ctrl_r")
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlR, 0, tcell.ModCtrl))
		drain()
		if app.commits[0].Subject != "c8_ctrl_r" || app.commits[app.commitsCursor].Hash != viewedHash || app.scrollY != 4 {
			t.Fatalf("Ctrl+R failed to refresh or preserve state: top=%q hash=%s scrollY=%d",
				app.commits[0].Subject, app.commits[app.commitsCursor].Hash, app.scrollY)
		}

		// 3) F5 refreshes all commits while keeping viewed commit & scroll.
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(9), 0o644)
		gitRun("Alice", "2026-01-09T00:00:00Z", "commit", "-qam", "c9_f5")
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone))
		drain()
		if app.commits[0].Subject != "c9_f5" || app.commits[app.commitsCursor].Hash != viewedHash || app.scrollY != 4 {
			t.Fatalf("F5 failed to refresh or preserve state: top=%q hash=%s scrollY=%d",
				app.commits[0].Subject, app.commits[app.commitsCursor].Hash, app.scrollY)
		}

		// 4) View menu exposes "Reload commits" in commits mode.
		hasViewReload := false
		for _, it := range app.menuItems(menuView) {
			if strings.Contains(it.label, "Reload commits") {
				hasViewReload = true
				break
			}
		}
		if !hasViewReload {
			t.Fatalf("expected View menu to include 'Reload commits' in commits mode")
		}

		// 5) Diff mode reload (onIndexRefreshed + onPatchLoaded) preserves deep in-file scrollY & scrollX!
		app.toggleCommitsSidebar()
		many := make([]changeset.DiffLine, 40)
		for i := range many {
			many[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "line"}
		}
		e0 := changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified, Added: 10}
		e1 := changeset.FileEntry{Path: "b.go", Status: changeset.StatusModified, Added: 40}
		app.applyEntries([]changeset.FileEntry{e0, e1})
		app.onPatchLoaded(0, changeset.FileDiff{Entry: e0, Loaded: true, Hunks: []changeset.Hunk{{Header: "@@ -1,0 +1,10 @@", NewStart: 1, NewCount: 10, Lines: many[:10]}}})
		app.onPatchLoaded(1, changeset.FileDiff{Entry: e1, Loaded: true, Hunks: []changeset.Hunk{{Header: "@@ -1,0 +1,40 @@", NewStart: 1, NewCount: 40, Lines: many}}})
		wantLocal := 14
		app.scrollY = app.layout.offsets[1] + wantLocal
		app.scrollX = 8
		app.onIndexRefreshed([]changeset.FileEntry{e0, e1})
		app.onPatchLoaded(0, changeset.FileDiff{Entry: e0, Loaded: true, Hunks: []changeset.Hunk{{Header: "@@ -1,0 +1,10 @@", NewStart: 1, NewCount: 10, Lines: many[:10]}}})
		app.onPatchLoaded(1, changeset.FileDiff{Entry: e1, Loaded: true, Hunks: []changeset.Hunk{{Header: "@@ -1,0 +1,40 @@", NewStart: 1, NewCount: 40, Lines: many}}})
		if app.scrollY != app.layout.offsets[1]+wantLocal || app.scrollX != 8 {
			t.Fatalf("diff mode reload lost in-file scroll offset: got Y=%d (want %d) X=%d (want 8)",
				app.scrollY, app.layout.offsets[1]+wantLocal, app.scrollX)
		}
	})
}

func TestCommitsModeSurvivesRestart(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)
	_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte("package p\nvar V = 1\n"), 0o644)
	gitRun("Alice", "2026-01-01T00:00:00Z", "add", "f.go")
	gitRun("Alice", "2026-01-01T00:00:00Z", "commit", "-qm", "initial_persisted_commit")

	// Session 1: toggle Commit Mode ON -> must persist CommitsMode=true in preferences.json.
	app1 := New(changeset.Options{
		Source:       changeset.SourceWorkingTree,
		RepoDir:      repo,
		ShowSidebar:  true,
		PersistPrefs: true,
		Theme:        "github-dark-default",
	})
	sim1 := tcell.NewSimulationScreen("UTF-8")
	if err := sim1.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim1.Fini()
	sim1.SetSize(120, 26)
	app1.screen = sim1
	app1.width, app1.height = 120, 26
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	app1.runCtx = ctx1
	app1.toggleCommitsSidebar()
	app1.wg.Wait()

	prefs := config.LoadPreferences()
	if prefs.CommitsMode == nil || !*prefs.CommitsMode {
		t.Fatalf("expected CommitsMode=true persisted in preferences, got %+v", prefs.CommitsMode)
	}

	// Session 2 (restart): construct a fresh App with CommitsMode loaded from preferences and run RunWithScreen.
	t.Setenv("GDIFF_MCP_DISABLE", "1")
	app2 := New(changeset.Options{
		Source:       changeset.SourceWorkingTree,
		RepoDir:      repo,
		ShowSidebar:  true,
		CommitsMode:  *prefs.CommitsMode,
		PersistPrefs: true,
		NoCoverage:   true,
		Theme:        "github-dark-default",
	})
	sim2 := tcell.NewSimulationScreen("UTF-8")
	if err := sim2.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim2.Fini()
	sim2.SetSize(120, 26)

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	done := make(chan error, 1)
	go func() {
		done <- app2.RunWithScreen(ctx2, sim2, nil)
	}()
	// Wait briefly for initial commits load, then quit cleanly via 'q'.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		// Check once the async commits load has populated app2.commits.
		app2.mu.Lock()
		hasCommit := len(app2.commits) > 0
		app2.mu.Unlock()
		if hasCommit {
			break
		}
	}
	_ = sim2.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !app2.showCommitsSidebar || len(app2.commits) == 0 || app2.commits[0].Subject != "initial_persisted_commit" {
		t.Fatalf("expected restarted App to open directly in Commit Mode with commits loaded: show=%v len=%d",
			app2.showCommitsSidebar, len(app2.commits))
	}

	// Exiting Commit Mode ('L') persists CommitsMode=false.
	app2.toggleCommitsSidebar()
	prefsAfter := config.LoadPreferences()
	if prefsAfter.CommitsMode == nil || *prefsAfter.CommitsMode {
		t.Fatalf("expected exiting Commit Mode to persist CommitsMode=false, got %+v", prefsAfter.CommitsMode)
	}
}

func TestLiveCommitAgesShowNowUnderOneMinuteAndAutoUpdate(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	baseISO := "2026-12-21T10:00:00Z"
	baseTime, err := time.Parse(time.RFC3339, baseISO)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte("package p\nvar Live = 1\n"), 0o644)
	gitRun("Alice", baseISO, "add", "f.go")
	gitRun("Alice", baseISO, "commit", "-qm", "fresh_commit_under_1m")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Both LoadRecentCommits and LoadCommitMeta must populate Unix Timestamp!
	recent, err := git.LoadRecentCommits(ctx, repo, 10)
	if err != nil || len(recent) != 1 {
		t.Fatalf("LoadRecentCommits failed: len=%d err=%v", len(recent), err)
	}
	if recent[0].Timestamp != baseTime.Unix() {
		t.Fatalf("expected LoadRecentCommits Timestamp=%d, got %d", baseTime.Unix(), recent[0].Timestamp)
	}
	singleMeta, err := git.LoadCommitMeta(ctx, repo, "HEAD")
	if err != nil || singleMeta.Timestamp != baseTime.Unix() {
		t.Fatalf("expected LoadCommitMeta Timestamp=%d, got %d (err=%v)", baseTime.Unix(), singleMeta.Timestamp, err)
	}

	curNow := baseTime.Add(18 * time.Second) // 18s old (< 1m) -> must display "Now"!
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Blame:       true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	app.nowFn = func() time.Time { return curNow }
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.runCtx = ctx

	app.toggleCommitsSidebar()
	app.wg.Wait()
	for sim.HasPendingEvent() {
		switch e := sim.PollEvent().(type) {
		case *commitsLoadedEvent:
			app.handleCommitsLoaded(e)
		case *commitDiffLoadedEvent:
			if e.err == nil {
				app.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
			}
		}
		app.wg.Wait()
	}
	// Attach blame line at baseTime so we verify blame gutter age live-updates too.
	app.slots[0].blame = map[int]changeset.BlameLine{
		1: {Hash: recent[0].Short, Author: "Alice", Age: "0s", Time: baseTime.Unix()},
		2: {Hash: recent[0].Short, Author: "Alice", Age: "0s", Time: baseTime.Unix()},
	}
	app.render()

	frame0 := readSimScreen(sim, 130, 28)
	// Must show "Alice · Now" in the left sidebar card (not duplicated in the pinned header card).
	if strings.Count(frame0, "Alice · Now") != 1 {
		t.Fatalf("expected 'Alice · Now' once in sidebar card when <1m old:\n%s", frame0)
	}
	if strings.Contains(frame0, "0s") || strings.Contains(frame0, "18s") {
		t.Fatalf("unexpected seconds age shown for <1m commit:\n%s", frame0)
	}

	// Advance clock by +10s (still 28s < 1m) -> visibleAgesChanged must return false (no redundant repaint).
	curNow = baseTime.Add(28 * time.Second)
	if app.visibleAgesChanged(curNow) {
		t.Fatalf("expected visibleAgesChanged=false when age remains 'Now'")
	}

	// Advance clock to 65s (1m5s) WITHOUT reloading from git -> live time values must update to "1m"!
	curNow = baseTime.Add(65 * time.Second)
	if !app.visibleAgesChanged(curNow) {
		t.Fatalf("expected visibleAgesChanged=true when crossing 1m boundary")
	}
	app.render()
	frame1m := readSimScreen(sim, 130, 28)
	if strings.Count(frame1m, "Alice · 1m ago") != 1 {
		t.Fatalf("expected sidebar card to live-update to 'Alice · 1m ago':\n%s", frame1m)
	}
	if !strings.Contains(frame1m, "Alice        1m│") {
		t.Fatalf("expected blame gutter to live-update to '1m':\n%s", frame1m)
	}

	// Advance clock to 65m (1h5m) WITHOUT reloading -> live time values must update to "1h5m"!
	curNow = baseTime.Add(65 * time.Minute)
	if !app.visibleAgesChanged(curNow) {
		t.Fatalf("expected visibleAgesChanged=true when crossing 1h5m")
	}
	app.render()
	frame1h := readSimScreen(sim, 130, 28)
	if strings.Count(frame1h, "Alice · 1h5m ago") != 1 {
		t.Fatalf("expected sidebar card to live-update to 'Alice · 1h5m ago':\n%s", frame1h)
	}
}

func TestCommitHeaderCardElevatedBackgroundAndBlueBottomLine(t *testing.T) {
	app := New(changeset.Options{
		Mode:          changeset.ModeUnified,
		ShowSidebar:   true,
		TransparentBG: true,
		LineNumbers:   true,
		HunkHeaders:   true,
		Theme:         "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 26)
	app.screen = sim
	app.width, app.height = 120, 26
	app.showCommitsSidebar = true
	app.focusSidebar = false // even when diff pane is focused, bottom rule stays Accent blue

	e := changeset.FileEntry{Index: 0, Path: "ir/simplify.go", Status: changeset.StatusModified, Added: 1}
	fd := diff.ParseSingleFile([]byte("diff --git a/ir/simplify.go b/ir/simplify.go\n--- a/ir/simplify.go\n+++ b/ir/simplify.go\n@@ -1,1 +1,2 @@\n package ir\n+// comment\n"), e)
	meta := git.CommitMeta{
		Hash:    strings.Repeat("a", 40),
		Short:   "090afe9",
		Author:  "Mathias Bogaert",
		Subject: "refactor(cep/ir): remove unused Simplify",
		Body:    "No production path called ir.Simplify.",
	}
	app.applyLoadedCommit(meta, []changeset.FileEntry{e}, []changeset.FileDiff{fd})
	app.render()

	bx, by, bw, bh := app.commitHdrBox[0], app.commitHdrBox[1], app.commitHdrBox[2], app.commitHdrBox[3]
	if bw <= 0 || bh < 3 {
		t.Fatalf("expected pinned commitHdrBox rendered, got %+v", app.commitHdrBox)
	}

	// 1) With TransparentBG enabled, commit header card respects transparency (ColorDefault).
	_, _, bodySt, _ := sim.GetContent(bx+2, by+1)
	_, bodyBG, _ := bodySt.Decompose()
	if bodyBG != tcell.ColorDefault {
		t.Fatalf("expected commit message card to honor TransparentBG (ColorDefault), got %v", bodyBG)
	}
	// With TransparentBG disabled, commit header card uses an elevated tinted background.
	app.opts.TransparentBG = false
	app.render()
	_, _, bodyStOpaque, _ := sim.GetContent(bx+2, by+1)
	_, opaqueBG, _ := bodyStOpaque.Decompose()
	if opaqueBG == tcell.ColorDefault || opaqueBG == app.theme.BG || opaqueBG == app.theme.HeaderBG {
		t.Fatalf("expected opaque commit message card to use elevated tinted BG (not %v; BG=%v HeaderBG=%v)",
			opaqueBG, app.theme.BG, app.theme.HeaderBG)
	}

	// 2) Bottom border rule of the commit message card stays calm Border (so only the focused
	//    pane border is Accent), while the ├ junction matches the Accent shared vertical splitter.
	botY := by + bh - 1
	teeCh, _, teeSt, _ := sim.GetContent(bx-1, botY)
	teeFG, _, _ := teeSt.Decompose()
	if teeCh != '├' || teeFG != app.theme.Accent {
		t.Fatalf("expected Accent '├' junction at (%d,%d), got %q fg=%v (want %v)",
			bx-1, botY, string(teeCh), teeFG, app.theme.Accent)
	}
	foundRule := false
	for x := bx; x < bx+bw; x++ {
		ch, _, st, _ := sim.GetContent(x, botY)
		if ch == '─' {
			fg, _, _ := st.Decompose()
			if fg != app.theme.Border {
				t.Fatalf("expected bottom commit card rule '─' at x=%d to use Border (%v), got %v",
					x, app.theme.Border, fg)
			}
			foundRule = true
		}
	}
	if !foundRule {
		t.Fatalf("expected visible '─' rule segments on bottom row of commit message card")
	}
}

func TestCommitsModeFilterByFullSHAOutOfWindowAndFromDiffMode(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	// Create 3 commits on main + 1 commit on a side branch (not in HEAD's recent list).
	var mainHashes [3]string
	for i, name := range []string{"alpha_first", "beta_target", "gamma_head"} {
		ts := fmt.Sprintf("2026-12-21T0%d:00:00Z", i+1)
		_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte(fmt.Sprintf("package p\nvar V = %q\n", name)), 0o644)
		gitRun("Alice", ts, "add", "f.go")
		gitRun("Alice", ts, "commit", "-qm", "feat: "+name)
		m, err := git.LoadCommitMeta(context.Background(), repo, "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		mainHashes[i] = m.Hash
	}

	// Create an unmerged side branch commit (simulating an older/out-of-window commit SHA).
	gitRun("Alice", "2026-12-21T04:00:00Z", "checkout", "-qb", "side", "HEAD~1")
	_ = os.WriteFile(filepath.Join(repo, "side.go"), []byte("package p\nvar SideOnly = 42\n"), 0o644)
	gitRun("Alice", "2026-12-21T04:00:00Z", "add", "side.go")
	gitRun("Alice", "2026-12-21T04:00:00Z", "commit", "-qm", "feat: detached_side_commit")
	sideMeta, err := git.LoadCommitMeta(context.Background(), repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	gitRun("Alice", "2026-12-21T05:00:00Z", "checkout", "-q", "-")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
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
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.runCtx = ctx

	drainEvents := func() {
		for round := 0; round < 4; round++ {
			app.wg.Wait()
			if !sim.HasPendingEvent() {
				break
			}
			for sim.HasPendingEvent() {
				ev := sim.PollEvent()
				switch e := ev.(type) {
				case *commitsLoadedEvent:
					app.handleCommitsLoaded(e)
				case *commitDiffLoadedEvent:
					if e.err == nil {
						app.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
					}
				}
			}
		}
	}

	// 1) Enter Commit Mode ('L') and filter by full 40-char SHA (with pasted whitespace).
	app.toggleCommitsSidebar()
	drainEvents()
	if app.commitHash != mainHashes[2] {
		t.Fatalf("expected initial HEAD commit %s, got %s", mainHashes[2], app.commitHash)
	}

	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	for _, r := range "  " + mainHashes[1] + " " {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	drainEvents()
	app.render()

	frameFiltered := readSimScreen(sim, 130, 28)
	if app.commitHash != mainHashes[1] {
		t.Fatalf("expected filtering on full SHA %s to select and load it, got commitHash=%s", mainHashes[1], app.commitHash)
	}
	if strings.Contains(frameFiltered, "feat: gamma_head") || strings.Contains(frameFiltered, "feat: alpha_first") {
		t.Fatalf("expected commits sidebar filtered strictly to beta_target, got:\n%s", frameFiltered)
	}
	if !strings.Contains(frameFiltered, "Commits (1/3)") || !strings.Contains(frameFiltered, "feat: beta_target") {
		t.Fatalf("expected Commits (1/3) and feat: beta_target visible after filtering by full SHA, got:\n%s", frameFiltered)
	}

	// Esc clears the commit filter and restores all 3 main commits.
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	app.render()
	frameRestored := readSimScreen(sim, 130, 28)
	if !strings.Contains(frameRestored, "gamma_head") || !strings.Contains(frameRestored, "alpha_first") {
		t.Fatalf("expected Esc to clear commit filter and restore full commit list, got:\n%s", frameRestored)
	}

	// 2) Filter by a 40-char commit SHA not in HEAD's loaded list (out-of-window / side branch).
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	for _, r := range sideMeta.Hash {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	drainEvents()
	app.render()

	if app.commitHash != sideMeta.Hash {
		t.Fatalf("expected out-of-window SHA %s resolved via git and loaded, got %s", sideMeta.Hash, app.commitHash)
	}
	if !strings.Contains(readSimScreen(sim, 130, 28), "detached_side_commit") {
		t.Fatalf("expected resolved commit 'detached_side_commit' rendered, got:\n%s", readSimScreen(sim, 130, 28))
	}

	// 3) Starting from Diff Mode, pasting a 40-char commit SHA into 'f' + Enter switches to Commit Mode on that commit!
	app.clearSidebarFilter(false)
	app.toggleCommitsSidebar() // back to Diff Mode
	if app.showCommitsSidebar {
		t.Fatalf("expected back in Diff Mode")
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	for _, r := range mainHashes[0] {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	drainEvents()
	app.render()

	if !app.showCommitsSidebar || app.commitHash != mainHashes[0] {
		t.Fatalf("expected pasting commit SHA in Diff Mode filter + Enter to jump to commit %s in Commit Mode, got show=%v hash=%s",
			mainHashes[0], app.showCommitsSidebar, app.commitHash)
	}
}

func TestNewCommitsMarkedUnreadAndScrollIntoView(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	makeBigGo := func(v int) []byte {
		var sb strings.Builder
		sb.WriteString("package p\n\n")
		for line := 1; line <= 32; line++ {
			fmt.Fprintf(&sb, "var V%02d = %d // wide trailing comment so horizontal scroll offset remains valid inside the diff viewport\n", line, v*100+line)
		}
		return []byte(sb.String())
	}

	for i := 1; i <= 6; i++ {
		_ = os.WriteFile(filepath.Join(repo, "f.go"), makeBigGo(i), 0o644)
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "add", "f.go")
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "commit", "-qm", fmt.Sprintf("base_commit_%d", i))
	}

	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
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
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.runCtx = ctx

	drain := func() {
		app.wg.Wait()
		for sim.HasPendingEvent() {
			switch e := sim.PollEvent().(type) {
			case *commitsLoadedEvent:
				app.handleCommitsLoaded(e)
			case *commitDiffLoadedEvent:
				if !app.showCommitsSidebar {
					continue
				}
				if e.err == nil {
					app.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
				}
			}
			app.wg.Wait()
		}
	}

	app.toggleCommitsSidebar()
	drain()
	if len(app.unreadCommits) != 0 {
		t.Fatalf("expected initial load to mark 0 unread commits, got %+v", app.unreadCommits)
	}

	// Scroll down and select an older commit.
	viewedHash := app.commits[4].Hash
	app.selectCommit(4)
	drain()
	app.scrollCommitsBy(2)
	app.scrollY = 3
	app.render()
	prevListScroll := app.commitsScroll
	if prevListScroll == 0 {
		t.Fatalf("expected precondition commitsScroll > 0, got %d", prevListScroll)
	}

	// Land two new commits and trigger a watcher full refresh.
	for i := 7; i <= 8; i++ {
		_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte(fmt.Sprintf("package p\nvar V = %d\n", i)), 0o644)
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "commit", "-qam", fmt.Sprintf("incoming_commit_%d", i))
	}
	app.onWatchEvent(ctx, watch.Event{FullRefresh: true})
	drain()
	app.render()

	// Both new commits sit at the top and are marked unread WITHOUT resetting sidebar scroll.
	newTop := app.commits[0].Hash
	newSecond := app.commits[1].Hash
	if !app.unreadCommits[newTop] || !app.unreadCommits[newSecond] {
		t.Fatalf("expected incoming commits marked unread, got %+v", app.unreadCommits)
	}
	wantListScroll := prevListScroll + 2
	if app.commitsScroll != wantListScroll || !app.commitsManualScroll {
		t.Fatalf("expected sidebar scroll preserved & shifted to (%d,true) for 2 new commits, got (%d,%v)", wantListScroll, app.commitsScroll, app.commitsManualScroll)
	}
	// Viewed commit and diff scroll stay anchored.
	if app.commits[app.commitsCursor].Hash != viewedHash || app.scrollY != 3 {
		t.Fatalf("expected viewed commit %s and scrollY=3 preserved, got hash=%s scrollY=%d",
			viewedHash, app.commits[app.commitsCursor].Hash, app.scrollY)
	}
	screenText := readSimScreen(sim, 130, 28)
	if !strings.Contains(screenText, "2 new") {
		t.Fatalf("expected unread header count rendered while scrolled down, got:\n%s", screenText)
	}
	// Scrolling back to the top shows incoming commits with unread dot and new badge.
	app.commitsScroll = 0
	app.commitsManualScroll = true
	app.render()
	screenText = readSimScreen(sim, 130, 28)
	if !strings.Contains(screenText, "incoming_commit_8") || !strings.Contains(screenText, "incoming_commit_7") {
		t.Fatalf("expected incoming commits visible at top of sidebar, got:\n%s", screenText)
	}
	if !strings.Contains(screenText, "2 new") || !strings.Contains(screenText, "●") || !strings.Contains(screenText, "new") {
		t.Fatalf("expected unread header count, dot, and new badge rendered, got:\n%s", screenText)
	}

	// Reloading with NO new commits must NOT reset scroll.
	app.scrollCommitsBy(2)
	prevScroll := app.commitsScroll
	app.onWatchEvent(ctx, watch.Event{FullRefresh: true})
	drain()
	if app.commitsScroll != prevScroll {
		t.Fatalf("expected reload with no new commits to preserve commitsScroll=%d, got %d", prevScroll, app.commitsScroll)
	}

	// Selecting the newest unread commit clears its unread mark.
	app.selectCommit(0)
	drain()
	app.render()
	if app.unreadCommits[newTop] {
		t.Fatalf("expected selecting unread commit to clear its unread mark")
	}
	if !app.unreadCommits[newSecond] {
		t.Fatalf("expected other unread commit to remain unread")
	}
	screenText = readSimScreen(sim, 130, 28)
	if !strings.Contains(screenText, "1 new") {
		t.Fatalf("expected header to update to '1 new', got:\n%s", screenText)
	}

	// Exiting and re-entering commits mode clears remaining unread state.
	app.toggleCommitsSidebar()
	app.toggleCommitsSidebar()
	drain()
	if len(app.unreadCommits) != 0 {
		t.Fatalf("expected re-entering commits mode to clear unread state, got %+v", app.unreadCommits)
	}
}

func TestCommitsModeConsecutiveNewCommitsStayVisibleAtTop(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	for i := 1; i <= 5; i++ {
		_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte(fmt.Sprintf("package p\nvar V = %d\n", i)), 0o644)
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "add", "f.go")
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "commit", "-qm", fmt.Sprintf("initial_commit_%d", i))
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := New(changeset.Options{RepoDir: repo, Mode: changeset.ModeUnified})
	app.screen = sim
	app.runCtx = ctx
	app.width, app.height = 130, 28
	app.showSidebar = true
	app.applyEntries(nil)

	drain := func() {
		app.wg.Wait()
		for sim.HasPendingEvent() {
			switch e := sim.PollEvent().(type) {
			case *commitsLoadedEvent:
				app.handleCommitsLoaded(e)
			case *commitDiffLoadedEvent:
				if !app.showCommitsSidebar {
					continue
				}
				if e.err == nil {
					app.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
				}
			}
			app.wg.Wait()
		}
	}

	app.toggleCommitsSidebar()
	drain()
	app.render()
	initialTopHash := app.commits[0].Hash
	if app.commitsScroll != 0 {
		t.Fatalf("expected initial commitsScroll=0, got %d", app.commitsScroll)
	}

	// 1. Consecutive commits arriving while user is at top (commitsScroll == 0) must all stay visible
	// at the top of the sidebar without requiring an explicit scroll up, while keeping the viewed commit anchored.
	for i := 6; i <= 8; i++ {
		subj := fmt.Sprintf("fresh_commit_%d", i)
		_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte(fmt.Sprintf("package p\nvar V = %d\n", i)), 0o644)
		gitRun("Alice", fmt.Sprintf("2026-01-0%dT00:00:00Z", i), "commit", "-qam", subj)
		app.onWatchEvent(ctx, watch.Event{FullRefresh: true})
		drain()
		app.render()

		if app.commitsScroll != 0 {
			t.Fatalf("after %s: expected commitsScroll=0 so new commit is visible at top, got %d (manual=%v)",
				subj, app.commitsScroll, app.commitsManualScroll)
		}
		if app.commits[app.commitsCursor].Hash != initialTopHash {
			t.Fatalf("after %s: expected viewed commit %s preserved, got %s",
				subj, initialTopHash, app.commits[app.commitsCursor].Hash)
		}
		screenText := readSimScreen(sim, 130, 28)
		if !strings.Contains(screenText, subj) {
			t.Fatalf("after %s: expected new commit rendered at top without scrolling up, got:\n%s", subj, screenText)
		}
	}

	// 2. If user scrolls down and then scrolls BACK UP to top (commitsScroll == 0, commitsManualScroll == true),
	// a newly landed commit must still be immediately visible at top (commitsScroll == 0).
	app.scrollCommitsBy(2)
	app.scrollCommitsBy(-2)
	if app.commitsScroll != 0 {
		t.Fatalf("expected scroll back to top commitsScroll=0, got %d", app.commitsScroll)
	}
	_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte("package p\nvar V = 9\n"), 0o644)
	gitRun("Alice", "2026-01-09T00:00:00Z", "commit", "-qam", "after_scroll_back_to_top")
	app.onWatchEvent(ctx, watch.Event{FullRefresh: true})
	drain()
	app.render()
	if app.commitsScroll != 0 {
		t.Fatalf("after scrolling back to top: expected commitsScroll=0 for new commit, got %d", app.commitsScroll)
	}
	if screenText := readSimScreen(sim, 130, 28); !strings.Contains(screenText, "after_scroll_back_to_top") {
		t.Fatalf("expected after_scroll_back_to_top visible at top, got:\n%s", screenText)
	}

	// 3. Explicit 'r' reload while at top with yet another new commit keeps commitsScroll=0 even when
	// the viewed commit is far down the list.
	_ = os.WriteFile(filepath.Join(repo, "f.go"), []byte("package p\nvar V = 10\n"), 0o644)
	gitRun("Alice", "2026-01-10T00:00:00Z", "commit", "-qam", "after_r_reload_at_top")
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
	drain()
	app.render()
	if app.commitsScroll != 0 {
		t.Fatalf("after 'r' reload at top: expected commitsScroll=0, got %d", app.commitsScroll)
	}
	if screenText := readSimScreen(sim, 130, 28); !strings.Contains(screenText, "after_r_reload_at_top") {
		t.Fatalf("expected after_r_reload_at_top visible at top after 'r', got:\n%s", screenText)
	}
}

func TestSplitCommitStatsShardsAndParallelStream(t *testing.T) {
	// Small input stays in a single shard.
	small := make([]string, 20)
	for i := range small {
		small[i] = fmt.Sprintf("%040d", i)
	}
	gotSmall := splitCommitStatsShards(small, 4)
	if len(gotSmall) != 1 || len(gotSmall[0]) != 20 {
		t.Fatalf("expected small input to remain 1 shard of 20, got %d shards", len(gotSmall))
	}

	// Larger input splits evenly across workers with no drops or duplicates.
	many := make([]string, 181)
	for i := range many {
		many[i] = fmt.Sprintf("%040x", i)
	}
	shards := splitCommitStatsShards(many, 4)
	if len(shards) != 4 {
		t.Fatalf("expected 4 even shards for 181 commits, got %d", len(shards))
	}
	var flat []string
	minLen, maxLen := len(shards[0]), len(shards[0])
	for _, s := range shards {
		minLen = min(minLen, len(s))
		maxLen = max(maxLen, len(s))
		flat = append(flat, s...)
	}
	if maxLen-minLen > 1 {
		t.Fatalf("shards not evenly balanced: min=%d max=%d", minLen, maxLen)
	}
	if !slices.Equal(flat, many) {
		t.Fatal("sharded slices do not match original order/elements")
	}

	// End-to-end streamMissingCommitStats on a 110-commit repo: first 30 fast, rest sharded, exact cache persisted.
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	repo := t.TempDir()
	var fi strings.Builder
	for i := 1; i <= 110; i++ {
		body := fmt.Sprintf("package p\nvar V = %d\n", i)
		fmt.Fprintf(&fi, "blob\nmark :%d\ndata %d\n%s\n", i, len(body), body)
		msg := fmt.Sprintf("c%d", i)
		fmt.Fprintf(&fi, "commit refs/heads/main\nmark :%d\ncommitter Alice <a@e.com> %d +0000\ndata %d\n%s\n",
			1000+i, 1700000000+i*60, len(msg), msg)
		if i > 1 {
			fmt.Fprintf(&fi, "from :%d\n", 1000+i-1)
		}
		fmt.Fprintf(&fi, "M 100644 :%d f.go\n\n", i)
	}
	cmd := exec.Command("git", "init", "-qb", "main")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	cmd = exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = repo
	cmd.Stdin = strings.NewReader(fi.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}

	ctx := context.Background()
	commits, missing, err := git.LoadRecentCommitsFast(ctx, repo, 200)
	if err != nil || len(commits) != 110 || len(missing) != 110 {
		t.Fatalf("LoadRecentCommitsFast: len=%d missing=%d err=%v", len(commits), len(missing), err)
	}
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()

	app := New(changeset.Options{RepoDir: repo})
	app.streamMissingCommitStats(ctx, sim, repo, 7, missing)

	var evCounts []int
	gotStats := make(map[string][2]int, 110)
	for sim.HasPendingEvent() {
		if e, ok := sim.PollEvent().(*commitStatsLoadedEvent); ok {
			if e.seq != 7 {
				t.Fatalf("unexpected seq %d", e.seq)
			}
			evCounts = append(evCounts, len(e.stats))
			for h, st := range e.stats {
				gotStats[h] = st
			}
		}
	}
	if len(evCounts) == 0 || evCounts[0] != 30 {
		t.Fatalf("expected first streamed event to contain 30 visible commits, got %v", evCounts)
	}
	if len(gotStats) != 110 {
		t.Fatalf("expected all 110 commit stats streamed, got %d", len(gotStats))
	}
	cached := git.LoadCommitStatsCache(repo)
	if len(cached) != 110 {
		t.Fatalf("expected all 110 commit stats persisted to cache, got %d", len(cached))
	}
	// First commit added 1 line, subsequent commits replaced 1 line (+1/-1).
	if gotStats[commits[0].Hash] != [2]int{1, 1} || cached[commits[0].Hash] != [2]int{1, 1} {
		t.Fatalf("unexpected HEAD stats: streamed=%v cached=%v", gotStats[commits[0].Hash], cached[commits[0].Hash])
	}
}

func TestHandleCommitsLoadedPreservesManualWheelScrollWithoutCommitHash(t *testing.T) {
	app := New(changeset.Options{})
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "c2", Short: "c2", Subject: "second"},
		{Hash: "c1", Short: "c1", Subject: "first"},
		{Hash: "c0", Short: "c0", Subject: "zero"},
	}
	app.commitsCursor = 0
	app.commitHash = ""
	app.commitsScroll = 1
	app.commitsManualScroll = true

	app.handleCommitsLoaded(&commitsLoadedEvent{
		commits: []git.CommitMeta{
			{Hash: "c3", Short: "c3", Subject: "incoming"},
			{Hash: "c2", Short: "c2", Subject: "second"},
			{Hash: "c1", Short: "c1", Subject: "first"},
			{Hash: "c0", Short: "c0", Subject: "zero"},
		},
	})
	if app.commitsScroll != 1 || !app.commitsManualScroll {
		t.Fatalf("expected manual wheel scroll preserved when commitHash is empty, got scroll=%d manual=%v",
			app.commitsScroll, app.commitsManualScroll)
	}
}

func TestSplitCommitStatsShardsBoundariesAndStreamEdgeCases(t *testing.T) {
	if got := splitCommitStatsShards(nil, 4); got != nil {
		t.Fatalf("expected nil for empty input, got %v", got)
	}
	mk := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("%040x", i)
		}
		return out
	}
	if got := splitCommitStatsShards(mk(100), 1); len(got) != 1 || len(got[0]) != 100 {
		t.Fatalf("expected maxWorkers=1 to stay unsharded, got %d shards", len(got))
	}
	if got := splitCommitStatsShards(mk(49), 4); len(got) != 1 {
		t.Fatalf("expected 49 commits (<2*minShard) to stay unsharded, got %d shards", len(got))
	}
	if got := splitCommitStatsShards(mk(50), 4); len(got) != 2 || len(got[0]) != 25 || len(got[1]) != 25 {
		t.Fatalf("expected 50 commits to split into 2x25, got %v", got)
	}
	if got := splitCommitStatsShards(mk(100), 4); len(got) != 4 || len(got[0]) != 25 || len(got[3]) != 25 {
		t.Fatalf("expected 100 commits to split into 4x25, got %d shards", len(got))
	}

	// streamMissingCommitStats early exits on empty input and canceled context.
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	app := New(changeset.Options{})
	app.streamMissingCommitStats(context.Background(), sim, t.TempDir(), 1, nil)
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	app.streamMissingCommitStats(cctx, sim, t.TempDir(), 1, mk(40))
	if sim.HasPendingEvent() {
		t.Fatal("expected no commitStatsLoadedEvent on empty/canceled input")
	}
}

func TestCommitHeaderDragResizeAndCursor(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 32)
	app.screen = sim
	app.width, app.height = 130, 32
	app.showCommitsSidebar = true

	var body strings.Builder
	for i := 1; i <= 15; i++ {
		fmt.Fprintf(&body, "line %d of commit message\n", i)
	}
	meta := git.CommitMeta{
		Hash:    "abc123def456",
		Short:   "abc123d",
		Author:  "Alice",
		Subject: "long commit message",
		Body:    body.String(),
	}
	app.commitMeta = &meta
	app.commitHash = meta.Hash
	app.commitShort = meta.Short
	app.commits = []git.CommitMeta{meta}
	app.render()

	bx, by, bw, bh := app.commitHdrBox[0], app.commitHdrBox[1], app.commitHdrBox[2], app.commitHdrBox[3]
	if bw <= 0 || bh <= 2 {
		t.Fatalf("expected pinned commit header box, got %+v", app.commitHdrBox)
	}
	borderY := by + bh - 1
	midX := bx + bw/2

	// Hovering the bottom border reports ns-resize cursor shape.
	if got := app.cursorShapeAt(midX, borderY, tcell.ButtonNone); got != mouseCursorNSResize {
		t.Fatalf("expected cursor %q on commit header border, got %q", mouseCursorNSResize, got)
	}
	// Border displays the ↕ grab handle.
	borderRow := strings.Split(strings.TrimSuffix(readSimScreen(sim, 130, 32), "\n"), "\n")[borderY]
	if !strings.Contains(borderRow, "↕") {
		t.Fatalf("expected grab handle '↕' on commit header bottom border, got:\n%s", borderRow)
	}

	// Drag down to expand by 3 rows.
	origH := bh
	app.handleMouse(tcell.NewEventMouse(midX, borderY, tcell.Button1, tcell.ModNone))
	if !app.draggingCommitHdr {
		t.Fatalf("expected mouse down on border to start draggingCommitHdr")
	}
	app.handleMouse(tcell.NewEventMouse(midX, borderY+3, tcell.Button1, tcell.ModNone))
	if got := app.cursorShapeAt(0, 0, tcell.Button1); got != mouseCursorNSResize {
		t.Fatalf("expected ns-resize cursor to stay locked during drag, got %q", got)
	}
	app.handleMouse(tcell.NewEventMouse(midX, borderY+3, tcell.ButtonNone, tcell.ModNone))
	if app.draggingCommitHdr {
		t.Fatalf("expected mouse release to stop draggingCommitHdr")
	}
	app.render()
	if app.commitHdrBox[3] != origH+3 {
		t.Fatalf("expected commit header height %d after dragging +3, got %d", origH+3, app.commitHdrBox[3])
	}

	// Drag up past top collapses fully to 0 body rows (card height 2: subject + ↕ border).
	curBorderY := app.commitHdrBox[1] + app.commitHdrBox[3] - 1
	app.handleMouse(tcell.NewEventMouse(midX, curBorderY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(midX, by, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(midX, by, tcell.ButtonNone, tcell.ModNone))
	app.render()
	if !app.commitHdrCollapsed || app.commitHdrBox[3] != 2 {
		t.Fatalf("expected drag up to collapse to 0 body rows (height 2), got collapsed=%v box=%+v",
			app.commitHdrCollapsed, app.commitHdrBox)
	}
}

func TestSplitConventionalSubjectAndCardWrap(t *testing.T) {
	cases := []struct {
		in      string
		wantPfx string
		wantRst string
		wantOK  bool
	}{
		{"feat(qwen/cuda): reclaim interior FP16 pages", "feat(qwen/cuda):", "reclaim interior FP16 pages", true},
		{"refactor(decoder,engine,server,bosun-inference): unify loader/arch naming and structured trace logging", "refactor(decoder,engine,server,bosun-inference):", "unify loader/arch naming and structured trace logging", true},
		{"feat(linguist, search, tui): add full-commit search", "feat(linguist, search, tui):", "add full-commit search", true},
		{"fix!: handle empty input", "fix!:", "handle empty input", true},
		{"refactor: simplify parser", "refactor:", "simplify parser", true},
		{"Plain subject without prefix", "", "", false},
		{"Sentence with colon: mid sentence here", "", "", false},
		{"Note (see docs for details): not conventional", "", "", false},
		{"feat(empty):", "", "", false},
	}
	for _, tc := range cases {
		pfx, rst, ok := splitConventionalSubject(tc.in)
		if ok != tc.wantOK || pfx != tc.wantPfx || rst != tc.wantRst {
			t.Fatalf("splitConventionalSubject(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.in, pfx, rst, ok, tc.wantPfx, tc.wantRst, tc.wantOK)
		}
	}

	app := New(changeset.Options{Source: changeset.SourceWorkingTree})
	app.showCommitsSidebar = true
	meta := git.CommitMeta{
		Hash:    "abc123",
		Short:   "abc123",
		Subject: "feat(qwen/cuda): reclaim interior FP16 pages",
	}
	app.commitMeta = &meta
	app.commitShort = meta.Short
	app.slots = []fileSlot{{entry: changeset.FileEntry{Path: "a.go"}}}
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.render()

	menuRow := readSimRow(sim, 0, 130)
	if !strings.Contains(menuRow, "abc123 ⧉  feat(qwen/cuda)") {
		t.Fatalf("expected spaced conventional prefix after ⧉ in top menu bar, got %q", menuRow)
	}
	hdrRow := readSimRow(sim, topBodyY, 130)
	if !strings.Contains(hdrRow, "feat(qwen/cuda): reclaim interior FP16 pages") {
		t.Fatalf("expected commit header to keep prefix when full title fits, got %q", hdrRow)
	}
	// When the full title overflows the available header width, strip the prefix.
	meta.Subject = "feat(qwen/cuda): " + strings.Repeat("long_subject_word ", 10)
	app.render()
	narrowHdr := readSimRow(sim, topBodyY, 130)
	if strings.Contains(narrowHdr, "feat(qwen/cuda):") {
		t.Fatalf("expected commit header to strip prefix when full title overflows, got %q", narrowHdr)
	}

	// Long multi-component scope ("refactor(decoder,engine,server,bosun-inference): ...") + Refs ("HEAD → main"):
	// must highlight prefix in Accent, summary in HeaderFG, and (HEAD → main) in RenFG in both Commits mode and gdiff show mode.
	longSubj := "refactor(decoder,engine,server,bosun-inference): unify loader/arch naming and structured trace logging"
	meta = git.CommitMeta{
		Hash:    "abc123",
		Short:   "abc123",
		Subject: longSubj,
		Refs:    "HEAD → main",
		Day:     "Jan 1, 2026",
	}
	app.commitMeta = &meta
	app.commits = []git.CommitMeta{meta}
	sim.SetSize(160, 28)
	app.width, app.height = 160, 28
	for _, commitsMode := range []bool{true, false} {
		app.showCommitsSidebar = commitsMode
		app.render()
		rowTxt := readSimRow(sim, topBodyY, 160)
		pfxIdx := strings.Index(rowTxt, "refactor(")
		sumIdx := strings.Index(rowTxt, "unify")
		refIdx := strings.Index(rowTxt, "(HEAD")
		if pfxIdx < 0 || sumIdx < 0 || refIdx < 0 {
			t.Fatalf("commitsMode=%v missing expected segments in header row %q", commitsMode, rowTxt)
		}
		_, _, pfxStyle, _ := sim.GetContent(pfxIdx, topBodyY)
		pfxFG, _, _ := pfxStyle.Decompose()
		if pfxFG != app.theme.Accent {
			t.Fatalf("commitsMode=%v expected prefix FG=%v (Accent), got %v in row %q", commitsMode, app.theme.Accent, pfxFG, rowTxt)
		}
		_, _, sumStyle, _ := sim.GetContent(sumIdx, topBodyY)
		sumFG, _, _ := sumStyle.Decompose()
		if sumFG != app.theme.HeaderFG {
			t.Fatalf("commitsMode=%v expected summary FG=%v (HeaderFG), got %v", commitsMode, app.theme.HeaderFG, sumFG)
		}
		_, _, refStyle, _ := sim.GetContent(refIdx, topBodyY)
		refFG, _, _ := refStyle.Decompose()
		if refFG != app.theme.RenFG {
			t.Fatalf("commitsMode=%v expected refs FG=%v (RenFG), got %v", commitsMode, app.theme.RenFG, refFG)
		}
	}

	// Sidebar card with an inactive commit whose conventional prefix exceeds sidebar innerW (ellipsized on row 0)
	// must still highlight the ellipsized prefix row in Accent.
	other := git.CommitMeta{
		Hash:    "def456",
		Short:   "def456",
		Subject: longSubj,
		Day:     "Jan 1, 2026",
	}
	app.showSidebar = true
	app.showCommitsSidebar = true
	app.focusSidebar = false
	app.commits = []git.CommitMeta{meta, other}
	app.commitFilterDirty = true
	app.commitCardCache = nil
	app.commitsCursor = 0
	app.commitHash = meta.Hash
	app.render()
	foundSidebarPfx := false
	sw := app.sidebarWidth()
	for ry := topBodyY; ry < 26; ry++ {
		sRow := readSimRow(sim, ry, sw)
		if idx := strings.Index(sRow, "refactor(decoder"); idx >= 0 && ry > topBodyY+4 {
			_, _, cSt, _ := sim.GetContent(idx, ry)
			fg, _, _ := cSt.Decompose()
			if fg != app.theme.Accent {
				t.Fatalf("expected inactive sidebar card ellipsized prefix FG=%v (Accent), got %v on row %q", app.theme.Accent, fg, sRow)
			}
			foundSidebarPfx = true
			break
		}
	}
	if !foundSidebarPfx {
		t.Fatalf("did not find second commit card prefix row in sidebar")
	}
}

func TestFormatCompactCount(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0"},
		{42, "42"},
		{999, "999"},
		{1000, "1k"},
		{1240, "1k"},
		{1960, "2k"},
		{9800, "10k"},
		{32100, "32k"},
		{1250000, "1.3m"},
		{2000000, "2m"},
	}
	for _, tc := range cases {
		if got := formatCompactCount(tc.in); got != tc.want {
			t.Fatalf("formatCompactCount(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLocalOnlyVsRemoteCommitMarker(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "aaa", Short: "aaa", Author: "Alice", Date: "2m ago", Day: "Dec 22, 2026", Subject: "local unpushed", LocalOnly: true},
		{Hash: "bbb", Short: "bbb", Author: "Bob", Date: "1h ago", Day: "Dec 22, 2026", Subject: "already remote", LocalOnly: false},
	}
	app.render()
	screenText := readSimScreen(sim, 130, 28)
	if !strings.Contains(screenText, "Alice · 2m ago · ↑") {
		t.Fatalf("expected local-only commit to show '· ↑' marker, got:\n%s", screenText)
	}
	if strings.Contains(screenText, "Bob · 1h ago · ↑") {
		t.Fatalf("expected pushed/remote commit NOT to show '· ↑' marker, got:\n%s", screenText)
	}
	if !strings.Contains(screenText, "○─ Remote (1)") {
		t.Fatalf("expected '○─ Remote (1)' header between local-only and remote commits, got:\n%s", screenText)
	}
	// Verify default 32-col card fits "MB · 23h ago · ↑" (or spaced fallback) next to large diffstat (+13k -9.8k).
	app.sidebarCustomW = 32
	app.commits = []git.CommitMeta{
		{Hash: "ccc", Short: "ccc", Author: "Mathias Bogaert", Date: "23h ago", Day: "Dec 21, 2026", Subject: "big commit", Added: 13000, Deleted: 9800, LocalOnly: true},
	}
	app.commitFilterDirty = true
	app.render()
	cardScreen := readSimScreen(sim, 130, 28)
	if !strings.Contains(cardScreen, "MB 23h ago ↑") && !strings.Contains(cardScreen, "MB · 23h ago · ↑") {
		t.Fatalf("expected '23h ago' to fit on 32-col card, got:\n%s", cardScreen)
	}
	// When sidebar narrows so one card would be crowded by the 5-square bar, hide bars on ALL visible cards together
	// so the clean dotted meta line (MB · 23h ago · ↑) and +N -M counts both fit.
	app.sidebarCustomW = 30
	app.commits = []git.CommitMeta{
		{Hash: "ddd", Short: "ddd", Author: "Mathias Bogaert", Date: "23h ago", Day: "Dec 21, 2026", Subject: "tight card", Added: 13000, Deleted: 9800, LocalOnly: true},
		{Hash: "eee", Short: "eee", Author: "Bob", Date: "1h ago", Day: "Dec 21, 2026", Subject: "roomy card", Added: 1, Deleted: 0, LocalOnly: false},
	}
	app.commitFilterDirty = true
	app.render()
	narrowScreen := readSimScreen(sim, 130, 28)
	if !strings.Contains(narrowScreen, "MB · 23h ago · ↑") || !strings.Contains(narrowScreen, "BO · 1h ago") {
		t.Fatalf("expected clean dotted meta on all cards when bars hide, got:\n%s", narrowScreen)
	}
	if strings.Contains(narrowScreen, "■") || strings.Contains(narrowScreen, "□") {
		t.Fatalf("expected 5-square diffstat bars hidden on all visible cards when narrow, got:\n%s", narrowScreen)
	}
}

func TestAuthorColorDeterministic(t *testing.T) {
	a1 := authorColor(git.CommitMeta{Author: "Alice", Email: "alice@example.com"})
	a2 := authorColor(git.CommitMeta{Author: "Alice B.", Email: "ALICE@example.com "})
	if a1 != a2 {
		t.Fatalf("expected same email (case-insensitive) to hash to same color: %v vs %v", a1, a2)
	}
	if a1 == tcell.ColorDefault {
		t.Fatalf("expected non-default color for known author")
	}
	if got := authorColor(git.CommitMeta{}); got != tcell.ColorDefault {
		t.Fatalf("expected ColorDefault for empty author, got %v", got)
	}
	for _, tc := range []struct{ in, want string }{
		{"Mathias Bogaert", "MB"},
		{"Alice", "AL"},
		{"Alice & Claude", "AC"},
		{"X", "X"},
		{"", ""},
	} {
		if got := authorInitials(tc.in); got != tc.want {
			t.Fatalf("authorInitials(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCommitsListScrollsSelectedCardIntoViewWithDayHeaders(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	w, h := 120, 26 // small enough that 2-row day headers push the 4th card off-screen
	sim.SetSize(w, h)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		CommitsMode: true,
		Theme:       "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = w, h
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "1111111", Short: "1111111", Day: "2026-12-22", Subject: "commit one", Author: "A", LocalOnly: true},
		{Hash: "2222222", Short: "2222222", Day: "2026-12-21", Subject: "commit two", Author: "A"},
		{Hash: "3333333", Short: "3333333", Day: "2026-12-20", Subject: "commit three", Author: "A"},
		{Hash: "4444444", Short: "4444444", Day: "2026-12-19", Subject: "commit four target", Author: "A"},
		{Hash: "5555555", Short: "5555555", Day: "2026-12-18", Subject: "commit five", Author: "A"},
	}
	app.commitsCursor = 3
	app.commitsScroll = 0
	app.commitsManualScroll = false
	app.render()
	if app.commitsScroll == 0 {
		t.Fatalf("expected commitsScroll to advance past day/remote headers so cursor=3 stays visible")
	}
	if !strings.Contains(readSimScreen(sim, w, h), "commit four target") {
		t.Fatalf("expected selected commit card to remain visible:\n%s", readSimScreen(sim, w, h))
	}
}

func TestCommitsModeFocusVisualIndicators(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	const w, h = 120, 26
	sim.SetSize(w, h)

	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		CommitsMode: true,
		Theme:       "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = w, h
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: strings.Repeat("1", 40), Short: "1111111", Day: "Dec 23, 2026", Subject: "feat: first commit", Author: "Alice"},
		{Hash: strings.Repeat("2", 40), Short: "2222222", Day: "Dec 23, 2026", Subject: "fix: second commit", Author: "Bob"},
	}
	app.commitsCursor = 0
	_, borderX, _, _ := app.sidebarBounds(w)
	if borderX <= 2 {
		t.Fatalf("expected visible sidebar borderX > 2, got %d", borderX)
	}

	// 1) Commits sidebar focused: bright SidebarSel card, left top rule + tee Accent, right top rule Border, footer shows "j k commit".
	app.focusSidebar = true
	app.commitPromptFocused = false
	app.render()
	if len(app.commitHits) == 0 {
		t.Fatal("expected commitHits populated")
	}
	cardY := app.commitHits[0].startY
	_, _, cardSt, _ := sim.GetContent(2, cardY)
	_, cardBG, _ := cardSt.Decompose()
	if cardBG != app.theme.SidebarSel {
		t.Fatalf("focused commit card expected SidebarSel (%v), got %v", app.theme.SidebarSel, cardBG)
	}
	_, _, barSt, _ := sim.GetContent(0, cardY)
	barFG, _, _ := barSt.Decompose()
	if barFG != app.theme.HeaderFG {
		t.Fatalf("focused commit card bar expected HeaderFG (%v), got %v", app.theme.HeaderFG, barFG)
	}
	_, _, leftRuleSt, _ := sim.GetContent(1, 1)
	if fg, _, _ := leftRuleSt.Decompose(); fg != app.theme.Accent {
		t.Fatalf("focused sidebar expected left top rule Accent (%v), got %v", app.theme.Accent, fg)
	}
	teeCh, _, teeSt, _ := sim.GetContent(borderX, 1)
	if fg, _, _ := teeSt.Decompose(); teeCh != '┐' || fg != app.theme.Accent {
		t.Fatalf("focused sidebar expected top corner '┐' Accent (%v), got %q fg=%v", app.theme.Accent, string(teeCh), fg)
	}
	_, _, rightRuleSt, _ := sim.GetContent(borderX+2, 1)
	if fg, _, _ := rightRuleSt.Decompose(); fg != app.theme.Border {
		t.Fatalf("focused sidebar expected right top rule Border (%v), got %v", app.theme.Border, fg)
	}
	if scr := readSimScreen(sim, w, h); !strings.Contains(scr, "j k commit") {
		t.Fatalf("focused commits sidebar expected footer hint 'j k commit':\n%s", scr)
	}

	// 2) Diff pane focused: dimmed SidebarAct card + Accent bar, right top rule Accent, left top rule Border, footer shows "j k scroll".
	app.focusSidebar = false
	app.render()
	_, _, cardSt, _ = sim.GetContent(2, cardY)
	_, cardBG, _ = cardSt.Decompose()
	if cardBG != app.theme.SidebarAct {
		t.Fatalf("unfocused commit card expected SidebarAct (%v), got %v", app.theme.SidebarAct, cardBG)
	}
	_, _, barSt, _ = sim.GetContent(0, cardY)
	barFG, _, _ = barSt.Decompose()
	if barFG != app.theme.Accent {
		t.Fatalf("unfocused commit card bar expected Accent (%v), got %v", app.theme.Accent, barFG)
	}
	_, _, leftRuleSt, _ = sim.GetContent(1, 1)
	if fg, _, _ := leftRuleSt.Decompose(); fg != app.theme.Border {
		t.Fatalf("focused diff expected left top rule Border (%v), got %v", app.theme.Border, fg)
	}
	_, _, rightRuleSt, _ = sim.GetContent(borderX+2, 1)
	if fg, _, _ := rightRuleSt.Decompose(); fg != app.theme.Accent {
		t.Fatalf("focused diff expected right top rule Accent (%v), got %v", app.theme.Accent, fg)
	}
	teeCh, _, teeSt, _ = sim.GetContent(borderX, 1)
	if fg, _, _ := teeSt.Decompose(); teeCh != '┌' || fg != app.theme.Accent {
		t.Fatalf("focused diff expected top corner '┌' Accent (%v), got %q fg=%v", app.theme.Accent, string(teeCh), fg)
	}
	_, _, vSplitSt, _ := sim.GetContent(borderX, 3)
	if fg, _, _ := vSplitSt.Decompose(); fg != app.theme.Accent {
		t.Fatalf("focused diff expected shared vertical splitter Accent (%v), got %v", app.theme.Accent, fg)
	}
	promptTopY := h - 1 - app.commitPromptBarHeight()
	pTopCh, _, pTopSt, _ := sim.GetContent(borderX, promptTopY)
	if fg, _, _ := pTopSt.Decompose(); pTopCh != '├' || fg != app.theme.Accent {
		t.Fatalf("focused diff expected prompt top tee '├' Accent (%v), got %q fg=%v", app.theme.Accent, string(pTopCh), fg)
	}
	pBotCh, _, pBotSt, _ := sim.GetContent(borderX, promptTopY+2)
	if fg, _, _ := pBotSt.Decompose(); pBotCh != '└' || fg != app.theme.Accent {
		t.Fatalf("focused diff expected prompt bottom corner '└' Accent (%v), got %q fg=%v", app.theme.Accent, string(pBotCh), fg)
	}
	if ch, _, st, _ := sim.GetContent(w-1, promptTopY); ch != '┐' {
		t.Fatalf("focused diff expected prompt top-right '┐', got %q", string(ch))
	} else if fg, _, _ := st.Decompose(); fg != app.theme.Border {
		t.Fatalf("focused diff expected prompt top-right Border (%v), got %v", app.theme.Border, fg)
	}
	if ch, _, st, _ := sim.GetContent(w-1, promptTopY+1); ch != '│' {
		t.Fatalf("focused diff expected prompt right edge '│', got %q", string(ch))
	} else if fg, _, _ := st.Decompose(); fg != app.theme.Border {
		t.Fatalf("focused diff expected prompt right edge Border (%v), got %v", app.theme.Border, fg)
	}
	if ch, _, st, _ := sim.GetContent(w-1, promptTopY+2); ch != '┘' {
		t.Fatalf("focused diff expected prompt bottom-right '┘', got %q", string(ch))
	} else if fg, _, _ := st.Decompose(); fg != app.theme.Border {
		t.Fatalf("focused diff expected prompt bottom-right Border (%v), got %v", app.theme.Border, fg)
	}
	if scr := readSimScreen(sim, w, h); !strings.Contains(scr, "j k scroll") {
		t.Fatalf("focused diff pane in commits mode expected footer hint 'j k scroll':\n%s", scr)
	}

	// 3) Prompt bar focused: neither top rule segment is Accent and commit card dims to SidebarAct.
	app.focusSidebar = true
	app.commitPromptFocused = true
	app.render()
	_, _, cardSt, _ = sim.GetContent(2, cardY)
	_, cardBG, _ = cardSt.Decompose()
	if cardBG != app.theme.SidebarAct {
		t.Fatalf("prompt-focused commit card expected SidebarAct (%v), got %v", app.theme.SidebarAct, cardBG)
	}
	_, _, leftRuleSt, _ = sim.GetContent(1, 1)
	if fg, _, _ := leftRuleSt.Decompose(); fg != app.theme.Border {
		t.Fatalf("prompt-focused expected left top rule Border (%v), got %v", app.theme.Border, fg)
	}
	_, _, rightRuleSt, _ = sim.GetContent(borderX+2, 1)
	if fg, _, _ := rightRuleSt.Decompose(); fg != app.theme.Border {
		t.Fatalf("prompt-focused expected right top rule Border (%v), got %v", app.theme.Border, fg)
	}
	teeCh, _, teeSt, _ = sim.GetContent(borderX, 1)
	if fg, _, _ := teeSt.Decompose(); teeCh != '┬' || fg != app.theme.Border {
		t.Fatalf("prompt-focused expected top tee '┬' Border (%v), got %q fg=%v", app.theme.Border, string(teeCh), fg)
	}
	_, _, vSplitSt, _ = sim.GetContent(borderX, 3)
	if fg, _, _ := vSplitSt.Decompose(); fg != app.theme.Border {
		t.Fatalf("prompt-focused expected vertical splitter Border (%v), got %v", app.theme.Border, fg)
	}
	pTopCh, _, pTopSt, _ = sim.GetContent(borderX, promptTopY)
	if fg, _, _ := pTopSt.Decompose(); pTopCh != '┌' || fg != app.theme.Accent {
		t.Fatalf("prompt-focused expected prompt top corner '┌' Accent (%v), got %q fg=%v", app.theme.Accent, string(pTopCh), fg)
	}
	pBotCh, _, pBotSt, _ = sim.GetContent(borderX, promptTopY+2)
	if fg, _, _ := pBotSt.Decompose(); pBotCh != '└' || fg != app.theme.Accent {
		t.Fatalf("prompt-focused expected prompt bottom corner '└' Accent (%v), got %q fg=%v", app.theme.Accent, string(pBotCh), fg)
	}
	for row, wantCh := range map[int]rune{promptTopY: '┐', promptTopY + 1: '│', promptTopY + 2: '┘'} {
		ch, _, st, _ := sim.GetContent(w-1, row)
		if fg, _, _ := st.Decompose(); ch != wantCh || fg != app.theme.Accent {
			t.Fatalf("prompt-focused expected %q Accent (%v) at (%d,%d), got %q fg=%v", string(wantCh), app.theme.Accent, w-1, row, string(ch), fg)
		}
	}
}

func TestMergeCommitBadgeAndClickableParentsLine(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	w, h := 120, 26
	sim.SetSize(w, h)

	p1 := "1111111aaaaaaa1111111aaaaaaa1111111aaaaa"
	p2 := "2222222bbbbbbb2222222bbbbbbb2222222bbbbb"
	merge := git.CommitMeta{
		Hash:    "3333333ccccccc3333333ccccccc3333333ccccc",
		Short:   "3333333",
		Parents: p1 + " " + p2,
		Author:  "Alice",
		Day:     "Dec 23, 2026",
		Subject: "Merge branch 'feature'",
		Body:    "Merge feature work.",
		Added:   5,
	}
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = w, h
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		merge,
		{Hash: p1, Short: "1111111", Parents: "0000000", Author: "Bob", Day: "Dec 23, 2026", Subject: "Main base"},
		{Hash: p2, Short: "2222222", Parents: "0000000", Author: "Carol", Day: "Dec 23, 2026", Subject: "Feature tip"},
	}
	app.commitMeta = &app.commits[0]
	app.commitHash = merge.Hash
	app.commitFilterDirty = true
	app.render()

	frame := readSimScreen(sim, w, h)
	if !strings.Contains(frame, "2 parents: 1111111 + 2222222") {
		t.Fatalf("expected merge parents line in commit header:\n%s", frame)
	}
	if !strings.Contains(frame, "merge") {
		t.Fatalf("expected 'merge' indicator in UI:\n%s", frame)
	}
	var gotP1, gotP2 bool
	for _, lh := range app.linkHits {
		if lh.url == "commit:"+p1 {
			gotP1 = true
		}
		if lh.url == "commit:"+p2 {
			gotP2 = true
		}
	}
	if !gotP1 || !gotP2 {
		t.Fatalf("expected clickable parent commit linkHits (p1=%v p2=%v), got %+v", gotP1, gotP2, app.linkHits)
	}
	// Clicking parent 2 link moves cursor to commit 2 cleanly (clearing hiding filter if active).
	app.sidebarFilter = "nomatch-filter"
	app.commitFilterDirty = true
	app.openLink("commit:" + p2)
	if app.commitsCursor != 2 || app.sidebarFilter != "" || !strings.Contains(app.statusMsg, "2222222") {
		t.Fatalf("expected openLink(commit:p2) to jump to cursor 2 and clear hiding filter, got cursor=%d filter=%q status=%q", app.commitsCursor, app.sidebarFilter, app.statusMsg)
	}
}

func TestHandleCommitLineCountsLoadedAndStaleGuards(t *testing.T) {
	app := New(changeset.Options{
		Source:      changeset.SourceShow,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	app.showCommitsSidebar = true
	app.commitHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	app.commitLoadSeq = 7
	fd := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified},
		Loaded: true,
		Hunks: []changeset.Hunk{{
			OldStart: 1, OldCount: 2, NewStart: 1, NewCount: 2,
			Lines: []changeset.DiffLine{
				{Kind: changeset.LineContext, Text: "package a", OldNum: 1, NewNum: 1},
				{Kind: changeset.LineAdd, Text: "var X = 1", NewNum: 2},
			},
		}},
	}
	app.slots = []fileSlot{{entry: fd.Entry, rawDiff: &fd, diff: &fd}}
	app.layout.rebuild(app.slots, false, true)

	// Stale seq must be ignored.
	if app.handleCommitLineCountsLoaded(&commitLineCountsLoadedEvent{
		seq: 6, hash: app.commitHash, totalLines: []int{40},
	}) {
		t.Fatal("expected stale seq event to be ignored")
	}
	// Wrong commit hash must be ignored.
	if app.handleCommitLineCountsLoaded(&commitLineCountsLoadedEvent{
		seq: 7, hash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", totalLines: []int{40},
	}) {
		t.Fatal("expected wrong hash event to be ignored")
	}
	if app.slots[0].totalLines != 0 {
		t.Fatalf("expected totalLines to remain 0 after stale events, got %d", app.slots[0].totalLines)
	}
	// Matching seq + hash updates totalLines and enables trailing gap.
	if !app.handleCommitLineCountsLoaded(&commitLineCountsLoadedEvent{
		seq: 7, hash: app.commitHash, totalLines: []int{40},
	}) {
		t.Fatal("expected matching line counts event to update state")
	}
	if app.slots[0].totalLines != 40 || !fileHasExpandableGaps(&app.slots[0]) {
		t.Fatalf("expected totalLines=40 with expandable gap, got totalLines=%d", app.slots[0].totalLines)
	}
}

func TestHandleCommitDeferredDiffsAndStaleGuards(t *testing.T) {
	app := New(changeset.Options{
		Source:      changeset.SourceShow,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	app.showCommitsSidebar = true
	app.commitHash = "cccccccccccccccccccccccccccccccccccccccc"
	app.commitLoadSeq = 9
	app.slots = []fileSlot{
		{entry: changeset.FileEntry{Index: 0, Path: "big.ptx", Status: changeset.StatusModified}, loading: true},
	}
	app.layout.rebuild(app.slots, false, true)

	big := changeset.FileDiff{
		Entry:  changeset.FileEntry{Index: 0, Path: "big.ptx", Status: changeset.StatusModified, Added: 2},
		Loaded: true,
		Hunks: []changeset.Hunk{{
			OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 3,
			Lines: []changeset.DiffLine{
				{Kind: changeset.LineContext, Text: ".version 8.0", OldNum: 1, NewNum: 1},
				{Kind: changeset.LineAdd, Text: ".target sm_90", NewNum: 2},
				{Kind: changeset.LineAdd, Text: ".address_size 64", NewNum: 3},
			},
		}},
	}
	if app.handleCommitDeferredDiffs(&commitDeferredDiffsEvent{
		seq: 8, hash: app.commitHash, indices: []int{0}, diffs: []changeset.FileDiff{big},
	}) {
		t.Fatal("expected stale seq deferred event to be ignored")
	}
	if app.handleCommitDeferredDiffs(&commitDeferredDiffsEvent{
		seq: 9, hash: "dddddddddddddddddddddddddddddddddddddddd", indices: []int{0}, diffs: []changeset.FileDiff{big},
	}) {
		t.Fatal("expected wrong hash deferred event to be ignored")
	}
	if !app.handleCommitDeferredDiffs(&commitDeferredDiffsEvent{
		seq: 9, hash: app.commitHash, indices: []int{0}, diffs: []changeset.FileDiff{big},
	}) {
		t.Fatal("expected matching deferred event to populate slot")
	}
	if app.slots[0].loading || app.slots[0].rawDiff == nil || app.totalAdded != 2 {
		t.Fatalf("unexpected slot state after deferred load: loading=%v rawDiff=%v totalAdded=%d",
			app.slots[0].loading, app.slots[0].rawDiff != nil, app.totalAdded)
	}

	// Verify cacheCurrentCommit skips partial commits while a deferred file is still loading,
	// and handleCommitDeferredDiffs preserves scroll anchor when a deferred file expands above viewport.
	app2 := New(changeset.Options{
		Source:      changeset.SourceShow,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	app2.showCommitsSidebar = true
	app2.width, app2.height = 120, 7
	app2.commitHash = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	app2.commitLoadSeq = 1
	second := changeset.FileDiff{
		Entry:  changeset.FileEntry{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 2},
		Loaded: true,
		Hunks: []changeset.Hunk{{
			OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 3,
			Lines: []changeset.DiffLine{
				{Kind: changeset.LineContext, Text: "package b", OldNum: 1, NewNum: 1},
				{Kind: changeset.LineAdd, Text: "var A = 1", NewNum: 2},
				{Kind: changeset.LineAdd, Text: "var B = 2", NewNum: 3},
			},
		}},
	}
	app2.slots = []fileSlot{
		{entry: changeset.FileEntry{Index: 0, Path: "big.ptx", Status: changeset.StatusModified}, loading: true},
		{entry: second.Entry, rawDiff: &second, diff: &second},
	}
	app2.layout.rebuild(app2.slots, false, true)
	app2.cacheCurrentCommit(app2.commitHash)
	if app2.commitCache != nil && app2.commitCache[app2.commitHash] != nil {
		t.Fatal("expected cacheCurrentCommit to skip commit with loading slot")
	}
	beforeOff := app2.layout.offsets[1]
	app2.scrollY = beforeOff + 1
	if !app2.handleCommitDeferredDiffs(&commitDeferredDiffsEvent{
		seq: 1, hash: app2.commitHash, indices: []int{0}, diffs: []changeset.FileDiff{big},
	}) {
		t.Fatal("expected deferred load to update slot 0")
	}
	afterOff := app2.layout.offsets[1]
	if afterOff <= beforeOff {
		t.Fatalf("expected slot 1 offset to grow when slot 0 loaded (%d -> %d)", beforeOff, afterOff)
	}
	if app2.scrollY != afterOff+1 {
		t.Fatalf("expected scrollY anchored to slot 1 (%d), got %d", afterOff+1, app2.scrollY)
	}
}

func TestClickingUnreadCommitDoesNotExpandOrJitterAuthorName(t *testing.T) {
	fixedNow := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	app.nowFn = func() time.Time { return fixedNow }
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	// At width=132, commits sidebar width is 33 columns (availW=17 with -4 +12 + 5-cell bar),
	// where "Mathias · Now · ↑" is 17 columns and adding " · new" (+6) previously collapsed authors to initials.
	sim.SetSize(132, 24)
	app.screen = sim
	app.width, app.height = 132, 24
	app.showCommitsSidebar = true
	app.focusSidebar = true

	newHash := "1111111111111111111111111111111111111111"
	oldHash := "2222222222222222222222222222222222222222"
	app.commits = []git.CommitMeta{
		{
			Hash:      newHash,
			Short:     "1111111",
			Author:    "Mathias",
			Timestamp: fixedNow.Unix() - 10, // "Now"
			Day:       "2026-12-26",
			Subject:   "feat: fresh incoming commit",
			LocalOnly: true,
			Added:     12,
			Deleted:   4,
		},
		{
			Hash:      oldHash,
			Short:     "2222222",
			Author:    "Alice",
			Timestamp: fixedNow.Unix() - 7200, // "2h"
			Day:       "2026-12-26",
			Subject:   "fix: currently viewed commit",
			LocalOnly: true,
			Added:     12,
			Deleted:   4,
		},
	}
	app.commitsCursor = 1
	app.commitHash = oldHash
	oldMeta := app.commits[1]
	app.commitMeta = &oldMeta
	app.unreadCommits = map[string]bool{newHash: true}

	app.render()
	sw := app.sidebarWidth()
	if len(app.commitHits) < 2 {
		t.Fatalf("expected 2 commit cards rendered, got %d", len(app.commitHits))
	}
	card0Row0Before := readSimRow(sim, app.commitHits[0].startY, sw)
	card0MetaBefore := readSimRow(sim, app.commitHits[0].startY+3, sw)
	card1MetaBefore := readSimRow(sim, app.commitHits[1].startY+3, sw)

	if !strings.HasPrefix(card0Row0Before, "●") {
		t.Fatalf("expected unread dot indicator on row 0 of unread card, got %q", card0Row0Before)
	}
	if !strings.Contains(card0MetaBefore, "Mathias · Now · ↑") {
		t.Fatalf("expected full author name on unread card before click (no initials collapse), got %q", card0MetaBefore)
	}
	if !strings.Contains(card1MetaBefore, "Alice · 2h · ↑") {
		t.Fatalf("expected full author name on sibling card before click, got %q", card1MetaBefore)
	}

	// Click the new unread commit: unread state clears and neither card's metadata text or positions may jump.
	app.handleMouse(tcell.NewEventMouse(2, app.commitHits[0].startY+1, tcell.Button1, tcell.ModNone))
	if app.unreadCommits[newHash] {
		t.Fatalf("expected clicking new commit to clear unreadCommits[%s]", newHash)
	}
	app.render()
	card0MetaAfter := readSimRow(sim, app.commitHits[0].startY+3, sw)
	card1MetaAfter := readSimRow(sim, app.commitHits[1].startY+3, sw)

	// Strip the 1-column selection bar '▎' at col 0 to compare exact column alignment across the card width.
	if []rune(card0MetaBefore)[1:] != nil && string([]rune(card0MetaBefore)[1:]) != string([]rune(card0MetaAfter)[1:]) {
		t.Fatalf("clicked commit meta row shifted on click:\nbefore: %q\nafter:  %q", card0MetaBefore, card0MetaAfter)
	}
	if string([]rune(card1MetaBefore)[1:]) != string([]rune(card1MetaAfter)[1:]) {
		t.Fatalf("sibling commit meta row shifted on click:\nbefore: %q\nafter:  %q", card1MetaBefore, card1MetaAfter)
	}

	// When the sidebar is wide enough to fit " · new" alongside the full author name,
	// " · new" renders cleanly without shifting any characters to its left when clicked.
	app.sidebarCustomW = 42
	app.commitsCursor = 1
	app.commitHash = oldHash
	app.commitMeta = &oldMeta
	app.unreadCommits = map[string]bool{newHash: true}
	app.render()
	wideBefore := readSimRow(sim, app.commitHits[0].startY+3, 42)
	if !strings.Contains(wideBefore, "Mathias · Now · ↑ · new") {
		t.Fatalf("expected trailing ' · new' badge when wide sidebar has room, got %q", wideBefore)
	}
	app.handleMouse(tcell.NewEventMouse(2, app.commitHits[0].startY+1, tcell.Button1, tcell.ModNone))
	app.render()
	wideAfter := readSimRow(sim, app.commitHits[0].startY+3, 42)
	rBefore, rAfter := []rune(wideBefore), []rune(wideAfter)
	if len(rBefore) != len(rAfter) ||
		string(rBefore[2:19]) != "Mathias · Now · ↑" ||
		string(rAfter[2:19]) != "Mathias · Now · ↑" ||
		string(rBefore[29:35]) != "+12 -4" ||
		string(rAfter[29:35]) != "+12 -4" {
		t.Fatalf("expected 'Mathias · Now · ↑' and diffstat at identical columns before/after click:\nbefore: %q\nafter:  %q", wideBefore, wideAfter)
	}
}
