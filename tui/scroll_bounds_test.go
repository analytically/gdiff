package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestScrollBoundsAndClamps(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 20)

	// 1. scrollCommitsBy uses exact card viewport height (no overshoot vs drawCommitsSidebar).
	app := New(changeset.Options{Mode: changeset.ModeUnified, ShowSidebar: true, Theme: "github-dark-default"})
	app.screen = sim
	app.width, app.height = 100, 20
	app.showCommitsSidebar = true
	for i := 0; i < 10; i++ {
		app.commits = append(app.commits, git.CommitMeta{
			Hash:    fmt.Sprintf("hash%02d", i),
			Short:   fmt.Sprintf("h%02d", i),
			Subject: fmt.Sprintf("commit %02d", i),
			Day:     "2026-12-23",
		})
	}
	app.commitFilterDirty = true
	app.scrollCommitsBy(100)
	afterWheel := app.commitsScroll
	app.render()
	if app.commitsScroll != afterWheel {
		t.Fatalf("scrollCommitsBy overshot drawCommitsSidebar clamp: wheel=%d draw=%d", afterWheel, app.commitsScroll)
	}

	// 2. handleCommitsLoaded with active sidebarFilter shifts commitsScroll by filtered delta (not raw index delta).
	app.sidebarFilter = "feat"
	app.commits = []git.CommitMeta{
		{Hash: "c3", Short: "c3", Subject: "feat: newest", Day: "2026-12-23"},
		{Hash: "c2", Short: "c2", Subject: "chore: noise 1", Day: "2026-12-23"},
		{Hash: "c1", Short: "c1", Subject: "feat: active", Day: "2026-12-23"},
		{Hash: "c0", Short: "c0", Subject: "feat: older", Day: "2026-12-23"},
	}
	app.commitFilterDirty = true
	app.commitsCursor = 2 // "c1"
	app.commitHash = "c1"
	app.commitsScroll = 1 // vis = [0, 2, 3], c1 is at vis pos 1
	app.commitsManualScroll = true
	app.slots = []fileSlot{{entry: changeset.FileEntry{Index: 0, Path: "a.go"}}}
	app.handleCommitsLoaded(&commitsLoadedEvent{
		commits: []git.CommitMeta{
			{Hash: "n3", Short: "n3", Subject: "chore: noise A", Day: "2026-12-23"},
			{Hash: "n2", Short: "n2", Subject: "chore: noise B", Day: "2026-12-23"},
			{Hash: "n1", Short: "n1", Subject: "chore: noise C", Day: "2026-12-23"},
			{Hash: "c3", Short: "c3", Subject: "feat: newest", Day: "2026-12-23"},
			{Hash: "c2", Short: "c2", Subject: "chore: noise 1", Day: "2026-12-23"},
			{Hash: "c1", Short: "c1", Subject: "feat: active", Day: "2026-12-23"},
			{Hash: "c0", Short: "c0", Subject: "feat: older", Day: "2026-12-23"},
		},
	})
	// None of the 3 new commits match "feat", so filtered vis delta is 0 -> commitsScroll must stay 1 (not 4!).
	if app.commitsScroll != 1 {
		t.Fatalf("expected filtered commitsScroll to remain 1 when non-matching commits arrive, got %d", app.commitsScroll)
	}

	// 3. Direct scrollY mutations clamp immediately (Bottom menu, k at 0, scrollX upper cap).
	app.showCommitsSidebar = false
	app.sidebarFilter = ""
	app.filterDirty = true
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 20}
	patch := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,21 @@\n short\n"
	for i := 0; i < 20; i++ {
		patch += fmt.Sprintf("+line %d text\n", i+1)
	}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patch), e))
	app.render()

	for _, it := range app.menuItems(menuNavigate) {
		if it.label == "Bottom" && it.action != nil {
			it.action(app)
		}
	}
	if want := app.maxDiffScroll(app.bodyH()); app.scrollY != want {
		t.Fatalf("Bottom menu did not clamp scrollY: got %d want %d", app.scrollY, want)
	}

	app.scrollY = 0
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModNone))
	if app.scrollY != 0 {
		t.Fatalf("expected k at top to stay clamped at 0, got %d", app.scrollY)
	}

	app.opts.Wrap = false
	app.scrollX = 0
	for i := 0; i < 100; i++ {
		app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	}
	if app.scrollX != 0 {
		t.Fatalf("expected scrollX=0 when all code fits in window, got %d", app.scrollX)
	}

	// 4. scrollbarMetricsWithMax honors explicit maxScroll.
	_, _, ms := scrollbarMetricsWithMax(10, 50, 42, 35)
	if ms != 35 {
		t.Fatalf("expected scrollbarMetricsWithMax to return 35, got %d", ms)
	}

	// 5. Floating agentRespScroll clamps upper bound immediately on queued key/wheel events.
	app.agentRespOpen = true
	app.agentRespAnchored = false
	app.agentRespBody = "line1\nline2\nline3\nline4\nline5"
	app.agentRespScroll = 0
	app.render()
	for i := 0; i < 20; i++ {
		app.handleAgentResponseKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	}
	if app.agentRespScroll > app.maxAgentRespOverlayScroll() {
		t.Fatalf("expected agentRespScroll clamped <= %d, got %d", app.maxAgentRespOverlayScroll(), app.agentRespScroll)
	}
}

func TestScrollBoundsPass2(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 24)

	app := New(changeset.Options{Mode: changeset.ModeUnified, ShowSidebar: false, HunkHeaders: true, Theme: "github-dark-default"})
	app.screen = sim
	app.width, app.height = 100, 24
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 4}
	patch := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,5 @@\n line1\n+line2\n+line3\n+line4\n+target\n"
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patch), e))
	app.slots[0].inlineBlocks = []inlineAgentBlock{
		{active: true, hunkIdx: 0, lineIdx: 1, height: 5, cardID: "c1"},
	}
	app.layout.rebuild(app.slots, false, true)

	// 1. resolveHunkAndOffsetForLine includes the 5-row inline card sitting above line 5 ("target").
	hi, off, ok := app.resolveHunkAndOffsetForLine(&app.slots[0], "new", 5)
	if !ok || hi != 0 {
		t.Fatalf("expected line 5 found in hunk 0, got hi=%d ok=%v", hi, ok)
	}
	// base = hunkOffset(1) + hunkHeader(1) + lineIdx(4) + inlineCardHeight(5) = 11.
	wantOff := app.slots[0].hunkOffsets[0] + 1 + 4 + 5
	if off != wantOff {
		t.Fatalf("expected offset %d including inline card height, got %d", wantOff, off)
	}

	// 2. jumpSearch stops in-flight momentum (zeroes velocity & snaps scrollTarget) without pulling away.
	app.scrollVel = 24
	app.scrollTarget = 999
	app.searchQuery = "target"
	app.jumpSearch(1)
	if app.scrollVel != 0 || app.scrollTarget != float64(app.scrollY) {
		t.Fatalf("expected jumpSearch to stop momentum, got vel=%v target=%v scrollY=%d", app.scrollVel, app.scrollTarget, app.scrollY)
	}

	// 3. peekScrollX stays 0 when all lines fit in peek box, and clamps to exact overflow when wider.
	app.peekOpen = true
	app.peekLines = []string{"short line"}
	app.peekScrollX = 0
	for i := 0; i < 40; i++ {
		app.handlePeekKey(tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	}
	if app.peekScrollX != 0 {
		t.Fatalf("expected peekScrollX=0 when all lines fit in peek window, got %d", app.peekScrollX)
	}
	app.handlePeekMouse(50, 10, tcell.WheelRight)
	if app.peekScrollX != 0 {
		t.Fatalf("expected WheelRight in peek to keep peekScrollX=0 when lines fit, got %d", app.peekScrollX)
	}
	widePeek := strings.Repeat("X", app.peekCodeWidth()+9)
	app.peekLines = []string{widePeek}
	for i := 0; i < 10; i++ {
		app.handlePeekKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	}
	if app.peekScrollX != 9 {
		t.Fatalf("expected peekScrollX clamped to exact overflow 9, got %d", app.peekScrollX)
	}
}

func TestHorizontalScrollDisabledWhenCodeFitsWindow(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 14)

	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = 80, 14
	ctx := context.Background()

	// Unified gutter on 80-col screen without scrollbar: 10 (line nums) + 2 ("+ ") = 12 -> codeW = 68.
	// Exact-fit 68-col line (including leading tab = 4 cols + 64 chars = 68 cols) must NOT scroll right.
	exactFit := "\t" + strings.Repeat("A", 64)
	patch := []byte("diff --git a/fit.go b/fit.go\n--- a/fit.go\n+++ b/fit.go\n@@ -1,1 +1,1 @@\n+" + exactFit + "\n")
	e := changeset.FileEntry{Index: 0, Path: "fit.go", Status: changeset.StatusModified, Added: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(40, 5, tcell.WheelRight, tcell.ModNone))
	if app.scrollX != 0 {
		t.Fatalf("expected scrollX=0 when 68-col tab-expanded line fits in 68-col viewport, got %d", app.scrollX)
	}

	// Switch to Split mode on the same 80-col window: each half is 39 cols (codeW = 39 - 7 = 32),
	// so the 68-col line overflows by 36 cols and CAN scroll right; switching back to Unified clamps to 0.
	app.setMode(changeset.ModeSplit)
	app.render()
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if app.scrollX != 8 {
		t.Fatalf("expected split mode overflow to allow scrollX=8, got %d", app.scrollX)
	}
	app.setMode(changeset.ModeUnified)
	app.render()
	if app.scrollX != 0 {
		t.Fatalf("expected switching back to unified where line fits to clamp scrollX=0, got %d", app.scrollX)
	}

	// Off-screen wide line far below must not allow scrolling right while all visible lines fit;
	// scrolling down to reveal the wide line enables scrolling right up to its exact overflow,
	// and widening the terminal window clamps scrollX back to 0.
	var sb strings.Builder
	sb.WriteString("diff --git a/mixed.go b/mixed.go\n--- a/mixed.go\n+++ b/mixed.go\n@@ -1,1 +1,30 @@\n")
	for i := 1; i <= 29; i++ {
		fmt.Fprintf(&sb, "+short line %d\n", i)
	}
	// With 30 lines, vertical scrollbar takes 1 col -> paneW = 79, codeW = 67; 73-col line overflows by 6.
	sb.WriteString("+" + strings.Repeat("W", 73) + "\n")
	eMixed := changeset.FileEntry{Index: 0, Path: "mixed.go", Status: changeset.StatusModified, Added: 30}
	app.applyEntries([]changeset.FileEntry{eMixed})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(sb.String()), eMixed))
	app.scrollY = 0
	app.render()

	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(40, 5, tcell.WheelRight, tcell.ModNone))
	if app.scrollX != 0 {
		t.Fatalf("expected scrollX=0 at top where all visible lines fit, got %d", app.scrollX)
	}

	// Scroll to bottom so the 73-col line is visible; scroll-right caps cleanly at 73 - 67 = 6.
	app.scrollY = app.maxDiffScroll(app.bodyH())
	app.render()
	for i := 0; i < 10; i++ {
		app.handleMouse(tcell.NewEventMouse(40, 5, tcell.WheelRight, tcell.ModNone))
	}
	if app.scrollX != 6 {
		t.Fatalf("expected WheelRight to cap at exact overflow 6, got %d", app.scrollX)
	}

	// Widening terminal so 73-col line fits immediately clamps scrollX back to 0 on render.
	sim.SetSize(120, 14)
	app.width = 120
	app.render()
	if app.scrollX != 0 {
		t.Fatalf("expected widening terminal so all lines fit to clamp scrollX=0, got %d", app.scrollX)
	}
}

func TestOnIndexRefreshedTreeCursorClamp(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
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

	entries := []changeset.FileEntry{
		{Index: 0, Path: "dirA/a.go", Status: changeset.StatusModified},
		{Index: 1, Path: "dirB/b.go", Status: changeset.StatusModified},
	}
	app.applyEntries(entries)
	rows := app.sidebarRows(app.sidebarWidth())
	if len(rows) <= len(entries) {
		t.Fatalf("expected tree sidebar rows (%d) > len(entries) (%d)", len(rows), len(entries))
	}
	// Manual cursor on the very last tree row (index len(rows)-1, which is > len(slots)-1).
	app.sidebarCursor = len(rows) - 1
	app.sidebarManualScroll = true
	app.onIndexRefreshed(entries)
	if app.sidebarCursor != len(rows)-1 {
		t.Fatalf("expected tree sidebarCursor=%d preserved on refresh, got %d", len(rows)-1, app.sidebarCursor)
	}
}
