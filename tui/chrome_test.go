package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/coverage"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestCollapsedGapAndMenuInteraction(t *testing.T) {
	opts := changeset.Options{
		Mode:             changeset.ModeAuto,
		ShowSidebar:      true,
		LineNumbers:      true,
		HunkHeaders:      true,
		TabWidth:         4,
		WheelScrollLines: 5,
		Theme:            "github-dark-default",
		Label:            "origin/main",
	}
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(140, 32)
	app.screen = sim
	app.width, app.height = 140, 32

	patch := []byte(`diff --git a/big.go b/big.go
--- a/big.go
+++ b/big.go
@@ -1,3 +1,3 @@
 package p
-var a = 1
+var a = 2
@@ -40,3 +40,3 @@
 func f() {
-	return 1
+	return 2
 }
`)
	entry := changeset.FileEntry{Index: 0, Path: "big.go", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{entry})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, entry))

	// Render and verify GitHub-clean collapsed gap bar between hunk 1 and hunk 2 (no "unchanged lines" clutter).
	app.render()
	text := readSimScreen(sim, 140, 32)
	if !containsAll(text, "@@ -40,3 +40,3 @@", "big.go") || strings.Contains(text, "unchanged lines") {
		t.Fatalf("expected GitHub-clean collapsed gap bar without 'unchanged lines', got:\n%s", text)
	}

	// Open palette with ':' and close with Esc.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, ':', tcell.ModNone))
	if !app.showPalette {
		t.Fatal("expected ':' to open command palette")
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.showPalette {
		t.Fatal("expected Esc to close command palette")
	}

	// Open menu with F10, cycle right, close with Esc.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyF10, 0, tcell.ModNone))
	if app.activeMenu != menuView {
		t.Fatal("expected F10 to open View menu")
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if app.activeMenu != menuNavigate {
		t.Fatal("expected Right to move to Navigate menu")
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.activeMenu != menuNone {
		t.Fatal("expected Esc to close menu")
	}

	// Mouse wheel respects WheelScrollLines=5 when content exceeds viewport height.
	sim.SetSize(140, 8)
	app.width, app.height = 140, 8
	app.handleMouse(tcell.NewEventMouse(80, 4, tcell.WheelDown, tcell.ModNone))
	app.render()
	if app.scrollY != 5 {
		t.Fatalf("expected wheel scrollY=5, got %d", app.scrollY)
	}
	// Clicking View menu label opens it.
	app.handleMouse(tcell.NewEventMouse(2, 0, tcell.Button1, tcell.ModNone))
	if app.activeMenu != menuView {
		t.Fatal("expected clicking View to open menu")
	}
}

func TestTopCollapsedGapBinaryAndSmoothCommitScroll(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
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

	patch := []byte(`diff --git a/top.go b/top.go
--- a/top.go
+++ b/top.go
@@ -10,3 +10,3 @@
 func a() {
-	return 1
+	return 2
 }
`)
	entries := []changeset.FileEntry{
		{Index: 0, Path: "top.go", Status: changeset.StatusModified, Added: 1, Deleted: 1},
		{Index: 1, Path: "logo.png", Status: changeset.StatusModified, Binary: true},
		{Index: 2, Path: "spacer.go", Status: changeset.StatusAdded, Added: 20, Deleted: 0},
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, entries[0]))
	app.onPatchLoaded(1, changeset.FileDiff{Entry: entries[1], Loaded: true, Binary: true})
	app.commitMeta = &git.CommitMeta{
		Hash:    "abcdef1234567890",
		Short:   "abcdef1",
		Subject: "Test commit",
		Author:  "Dev",
		Email:   "dev@example.com",
		Date:    "2026-12-20",
	}

	app.render()
	frame0 := strings.Split(readSimScreen(sim, 120, 24), "\n")
	if !containsAll(strings.Join(frame0, "\n"), "⇡", "@@ -10,3 +10,3 @@", "Binary file skipped") ||
		strings.Contains(strings.Join(frame0, "\n"), "unchanged lines") {
		t.Fatalf("expected GitHub-clean top collapsed gap and binary message, got:\n%s", strings.Join(frame0, "\n"))
	}
	anchor := ""
	anchorRow0 := -1
	for i, ln := range frame0 {
		if strings.Contains(ln, "return 2") {
			anchor = ln
			anchorRow0 = i
			break
		}
	}
	if anchorRow0 < 0 {
		t.Fatalf("expected code anchor row on frame0")
	}

	// Single 'j' must scroll exactly 1 row even with a commit header card visible.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone))
	app.render()
	frame1 := strings.Split(readSimScreen(sim, 120, 24), "\n")
	anchorRow1 := -1
	for i, ln := range frame1 {
		if ln == anchor {
			anchorRow1 = i
			break
		}
	}
	if anchorRow0-anchorRow1 != 1 {
		t.Fatalf("expected single 'j' to move anchor by 1 row, moved by %d (%d -> %d)", anchorRow0-anchorRow1, anchorRow0, anchorRow1)
	}

	// Mode hotkeys '2' (split) and '1' (unified).
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '2', tcell.ModNone))
	if app.opts.Mode != changeset.ModeSplit {
		t.Fatalf("expected '2' to switch to split mode, got %v", app.opts.Mode)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '1', tcell.ModNone))
	if app.opts.Mode != changeset.ModeUnified {
		t.Fatalf("expected '1' to switch to unified mode, got %v", app.opts.Mode)
	}

	// File navigation '.' / ','.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '.', tcell.ModNone))
	if app.activeFileIdx() != 1 {
		t.Fatalf("expected '.' to advance to file 1, got %d", app.activeFileIdx())
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, ',', tcell.ModNone))
	if app.activeFileIdx() != 0 {
		t.Fatalf("expected ',' to return to file 0, got %d", app.activeFileIdx())
	}
}

func TestFileHunkGapsExpandContextAndMovedBlocks(t *testing.T) {
	dir := t.TempDir()
	afterPath := filepath.Join(dir, "after.go")
	src := "package p\nfunc hiddenOne() {}\nfunc keep() {}\nfunc changed() {\n\treturn 2\n}\n"
	if err := os.WriteFile(afterPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	app := New(changeset.Options{
		Source:      changeset.SourceFiles,
		To:          afterPath,
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		FileGap:     3,
		HunkGap:     2,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 30)
	app.screen = sim
	app.width, app.height = 120, 30

	patchA := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -2,4 +2,4 @@
 func hiddenOne() {}
-func moved() {
-	x := 1
-	return x
-}
@@ -10,2 +10,2 @@
-old := 1
+new := 2
`)
	patchB := []byte(`diff --git a/b.go b/b.go
--- a/b.go
+++ b/b.go
@@ -1,1 +1,4 @@
+func moved() {
+	x := 1
+	return x
+}
`)
	entries := []changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 4},
		{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 4, Deleted: 0},
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, diff.ParseSingleFile(patchA, entries[0]))
	app.onPatchLoaded(1, diff.ParseSingleFile(patchB, entries[1]))

	// Verify hunk gap (2 blank rows) and file gap (3 blank rows) plus GitHub-clean collapsed top gap.
	app.render()
	text := readSimScreen(sim, 120, 30)
	if !strings.Contains(text, "@@ -2,4 +2,4 @@") || strings.Contains(text, "unchanged line") {
		t.Fatalf("expected GitHub-clean top collapsed gap without 'unchanged line', got:\n%s", text)
	}
	lines := strings.Split(text, "\n")
	bIdx := -1
	for i, ln := range lines {
		if strings.Contains(ln, "M b.go") {
			bIdx = i
			break
		}
	}
	if bIdx < 4 || strings.TrimSpace(lines[bIdx-1]) != "" || strings.TrimSpace(lines[bIdx-2]) != "" || strings.TrimSpace(lines[bIdx-3]) != "" {
		t.Fatalf("expected 3 blank rows before b.go header (idx=%d), got:\n%s", bIdx, text)
	}

	// Expand context with 'z': GitHub-style expansion merges seamlessly without a 'Hide ...' or duplicate '@@' bar.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone))
	app.render()
	expText := readSimScreen(sim, 120, 30)
	if !strings.Contains(expText, "package p") || strings.Contains(expText, "Hide 1 unchanged line") || strings.Contains(expText, "@@ -2,4") {
		t.Fatalf("expected expanded context line 'package p' without 'Hide 1 unchanged line' or '@@ -2,4', got:\n%s", expText)
	}

	// Collapse context again with 'z'.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone))
	app.render()
	colText := readSimScreen(sim, 120, 30)
	if strings.Contains(colText, "package p") || !strings.Contains(colText, "@@ -2,4") {
		t.Fatalf("expected context to collapse back and restore @@ header, got:\n%s", colText)
	}

	// Toggle moved-block indicators with 'S'.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'S', tcell.ModNone))
	app.render()
	movedText := readSimScreen(sim, 120, 30)
	if !strings.Contains(movedText, "↪") || !strings.Contains(app.statusMsg, "1 detected") {
		t.Fatalf("expected moved-block marker '↪' and status count, got status=%q:\n%s", app.statusMsg, movedText)
	}
}

func TestReviewFixes(t *testing.T) {
	dir := t.TempDir()
	dotDotFile := filepath.Join(dir, "..notes.md")
	if err := os.WriteFile(dotDotFile, []byte("hello\nworld\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	covFile := filepath.Join(dir, "cover.out")
	covData := "mode: set\napp.go:2.1,2.20 1 1\n"
	if err := os.WriteFile(covFile, []byte(covData), 0o600); err != nil {
		t.Fatal(err)
	}
	prof, err := coverage.LoadFile(covFile, dir)
	if err != nil {
		t.Fatal(err)
	}
	app := New(changeset.Options{
		RepoDir:     dir,
		Mode:        changeset.ModeUnified,
		Wrap:        true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 16)
	app.screen = sim
	app.width, app.height = 80, 16
	app.cov = prof
	app.showCoverage = true

	// Legitimate filename starting with ".." must not be rejected as path traversal.
	lines, err := app.readNewFileLines(context.Background(), "..notes.md")
	if err != nil || len(lines) != 2 || lines[0] != "hello" {
		t.Fatalf("expected '..notes.md' to load cleanly, got lines=%v err=%v", lines, err)
	}
	if _, err := app.readNewFileLines(context.Background(), "../escape.md"); err == nil {
		t.Fatal("expected '../escape.md' to be rejected")
	}

	// comment-apply preserves ID.
	app.onSessionCommand(context.Background(), session.Request{
		Action: "comment-apply",
		Comments: []session.CommentBatchItem{
			{ID: "c-42", FilePath: "app.go", Line: 2, Summary: "check wrap"},
		},
	})
	if len(app.notes) != 1 || app.notes[0].ID != "c-42" {
		t.Fatalf("expected comment-apply to preserve ID c-42, got %+v", app.notes)
	}

	// Wrapped unified line keeps coverage gutter marker.
	patch := []byte(`diff --git a/app.go b/app.go
--- a/app.go
+++ b/app.go
@@ -1,1 +1,2 @@
 package p
+var veryLongWrappedLine = "0123456789012345678901234567890123456789012345678901234567890123456789"
`)
	entry := changeset.FileEntry{Index: 0, Path: "app.go", Status: changeset.StatusModified, Added: 1}
	app.applyEntries([]changeset.FileEntry{entry})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, entry))
	app.render()
	wrapped := readSimScreen(sim, 80, 16)
	if !strings.Contains(wrapped, "▎") {
		t.Fatalf("expected coverage gutter marker '▎' in wrapped mode, got:\n%s", wrapped)
	}
}

func TestCursorLineModesAndReloadFlags(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		CursorLine:  "row",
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
	sim.SetSize(80, 12)
	app.screen = sim
	app.width, app.height = 80, 12

	patch := []byte(`diff --git a/c.go b/c.go
--- a/c.go
+++ b/c.go
@@ -1,3 +1,3 @@
 package p
-var a = 1
+var a = 2
`)
	e := changeset.FileEntry{Index: 0, Path: "c.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	// Row index 4 is "package p" (menu=0, divider=1, file header=2, hunk=3, line1=4).
	app.render()
	_, _, stRow, _ := sim.GetContent(20, 4)
	_, _, numRow, _ := sim.GetContent(3, 4)
	_, rowBG, _ := stRow.Decompose()
	numFG, _, _ := numRow.Decompose()
	if rowBG != app.theme.SidebarAct || numFG != app.theme.Accent {
		t.Fatalf("expected cursor-line=row highlight (bg=%v num=%v), got bg=%v num=%v", app.theme.SidebarAct, app.theme.Accent, rowBG, numFG)
	}

	app.opts.CursorLine = "number"
	app.render()
	_, _, stNum, _ := sim.GetContent(20, 4)
	_, _, numNum, _ := sim.GetContent(3, 4)
	_, nRowBG, _ := stNum.Decompose()
	nNumFG, _, _ := numNum.Decompose()
	if nRowBG == app.theme.SidebarAct || nNumFG != app.theme.Accent {
		t.Fatalf("expected cursor-line=number gutter-only highlight, got bg=%v num=%v", nRowBG, nNumFG)
	}

	app.opts.CursorLine = "off"
	app.render()
	_, _, numOff, _ := sim.GetContent(3, 3)
	offFG, _, _ := numOff.Decompose()
	if offFG == app.theme.Accent {
		t.Fatalf("expected cursor-line=off to leave line number unhighlighted, got %v", offFG)
	}

	// Expanded session reload flag parsing.
	next := parseSessionReloadOptions(changeset.Options{}, "/repo", []string{
		"diff", "--staged", "--exclude-untracked", "--mode", "stack", "--wrap", "--", "a.go", ":!*_test.go",
	})
	if next.RepoDir != "/repo" || next.Source != changeset.SourceStaged || !next.ExcludeUntracked ||
		next.Mode != changeset.ModeUnified || !next.Wrap ||
		len(next.Pathspecs) != 2 || next.Pathspecs[1] != ":!*_test.go" {
		t.Fatalf("unexpected reload options: %+v", next)
	}
	rng := parseSessionReloadOptions(changeset.Options{}, "/repo", []string{"diff", "origin/main", "HEAD"})
	if rng.Source != changeset.SourceRange || rng.From != "origin/main" || rng.To != "HEAD" {
		t.Fatalf("unexpected range reload options: %+v", rng)
	}
}

func TestClickableExpandArrowGaps(t *testing.T) {
	dir := t.TempDir()
	after := filepath.Join(dir, "sample.go")
	lines := []string{
		"line 1 top",
		"line 2 top",
		"line 3 changed",
		"line 4 mid",
		"line 5 mid",
		"line 6 changed",
		"line 7 tail",
		"line 8 tail",
	}
	if err := os.WriteFile(after, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := New(changeset.Options{
		Source:      changeset.SourceFiles,
		To:          after,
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
	sim.SetSize(100, 26)
	app.screen = sim
	app.width, app.height = 100, 26

	patch := []byte(`diff --git a/sample.go b/sample.go
--- a/sample.go
+++ b/sample.go
@@ -3,1 +3,1 @@
-line 3 old
+line 3 changed
@@ -6,1 +6,1 @@
-line 6 old
+line 6 changed
`)
	e := changeset.FileEntry{Index: 0, Path: "sample.go", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.slots[0].totalLines = app.countNewFileLines(e.Path)
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	frame := readSimScreen(sim, 100, 26)
	for _, want := range []string{"⇡", "↕", "⇣"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected expand arrow %q in frame:\n%s", want, frame)
		}
	}
	if len(app.gapHits) != 3 {
		t.Fatalf("expected 3 clickable gap rows (top, middle, bottom), got %d: %+v", len(app.gapHits), app.gapHits)
	}

	// Click bottom gap bar (⇣) -> expands lines 7 and 8.
	botY := app.gapHits[2].y
	app.handleMouse(tcell.NewEventMouse(4, botY, tcell.Button1, tcell.ModNone))
	app.render()
	expBot := readSimScreen(sim, 100, 26)
	if !strings.Contains(expBot, "line 7 tail") || !strings.Contains(expBot, "line 8 tail") || !strings.Contains(expBot, "×") {
		t.Fatalf("expected bottom gap click to expand trailing lines, got:\n%s", expBot)
	}

	// Click expanded middle gap bar (↕) -> expands lines 4 and 5.
	midY := app.gapHits[1].y
	app.handleMouse(tcell.NewEventMouse(4, midY, tcell.Button1, tcell.ModNone))
	app.render()
	expMid := readSimScreen(sim, 100, 26)
	if !strings.Contains(expMid, "line 4 mid") || !strings.Contains(expMid, "line 5 mid") {
		t.Fatalf("expected middle gap click to expand middle lines, got:\n%s", expMid)
	}

	// Click top gap bar (⇡) -> expands lines 1 and 2.
	topY := app.gapHits[0].y
	app.handleMouse(tcell.NewEventMouse(4, topY, tcell.Button1, tcell.ModNone))
	app.render()
	expTop := readSimScreen(sim, 100, 26)
	if !strings.Contains(expTop, "line 1 top") || !strings.Contains(expTop, "line 2 top") {
		t.Fatalf("expected top gap click to expand top lines, got:\n%s", expTop)
	}
	if len(app.gapHits) != 0 || strings.Contains(expTop, "Hide ") {
		t.Fatalf("expected 0 remaining gap bars once all gaps are expanded like GitHub, got gapHits=%+v:\n%s", app.gapHits, expTop)
	}

	// Click file header collapse button (×) -> collapses expanded context back and restores ⇡, ↕, ⇣.
	var expBtn fileActionHit
	for _, fh := range app.fileActionHits {
		if fh.action == fileActExpand {
			expBtn = fh
			break
		}
	}
	app.handleMouse(tcell.NewEventMouse(expBtn.startX, expBtn.y, tcell.Button1, tcell.ModNone))
	app.render()
	colTop := readSimScreen(sim, 100, 26)
	if strings.Contains(colTop, "line 1 top") || !strings.Contains(colTop, "⇡") || !strings.Contains(colTop, "↕") || !strings.Contains(colTop, "⇣") {
		t.Fatalf("expected clicking file header × button to collapse back, got:\n%s", colTop)
	}

	// Split mode renders a single spanning gap bar with one expand button per gap row.
	app.opts.Mode = changeset.ModeAuto
	sim.SetSize(140, 26)
	app.width, app.height = 140, 26
	app.render()
	splitFrame := readSimScreen(sim, 140, 26)
	if strings.Count(splitFrame, "⇡") != 1 || strings.Count(splitFrame, "⇣") != 1 {
		t.Fatalf("expected one expand button per spanning gap row in split diff, got:\n%s", splitFrame)
	}

	// Pressing 'm' flips immediately from currently displayed split -> unified -> split.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'm', tcell.ModNone))
	if app.opts.Mode != changeset.ModeUnified {
		t.Fatalf("expected first 'm' from auto(split) to switch immediately to unified, got %v", app.opts.Mode)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'm', tcell.ModNone))
	if app.opts.Mode != changeset.ModeSplit {
		t.Fatalf("expected second 'm' to switch immediately to split, got %v", app.opts.Mode)
	}
}

func TestFindKeyLiveFilterAndClear(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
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
	sim.SetSize(120, 20)
	app.screen = sim
	app.width, app.height = 120, 20

	entries := []changeset.FileEntry{
		{Index: 0, Path: "cmd/main.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "tui/render.go", Status: changeset.StatusModified, Added: 2},
		{Index: 2, Path: "tui/sidebar.go", Status: changeset.StatusModified, Added: 3},
	}
	app.applyEntries(entries)

	// Press 'f' to open live filter bar.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	if app.inputMode != inputFilter {
		t.Fatalf("expected 'f' to open filter input mode")
	}
	for _, r := range "tui" {
		app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	app.render()
	bar := readSimScreen(sim, 120, 20)
	if !strings.Contains(bar, "2/3 files") || !strings.Contains(bar, "Ctrl-U clear") {
		t.Fatalf("expected live count '2/3 files' and clear hint, got:\n%s", bar)
	}
	if len(app.filteredIndices()) != 2 {
		t.Fatalf("expected 2 filtered files, got %d", len(app.filteredIndices()))
	}

	// Press Enter to apply -> footer shows clickable clear chip.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	app.render()
	applied := readSimScreen(sim, 120, 20)
	if !strings.Contains(applied, "filter: tui (2/3) ×") {
		t.Fatalf("expected clickable clear chip in footer, got:\n%s", applied)
	}
	if app.filterClearHit[1] <= app.filterClearHit[0] {
		t.Fatalf("expected valid filterClearHit bounds, got %v", app.filterClearHit)
	}

	// Click the footer clear chip -> clears filter immediately.
	app.handleMouse(tcell.NewEventMouse(app.filterClearHit[0]+1, 19, tcell.Button1, tcell.ModNone))
	if app.sidebarFilter != "" || len(app.filteredIndices()) != 3 {
		t.Fatalf("expected clicking clear chip to restore all 3 files, got filter=%q len=%d", app.sidebarFilter, len(app.filteredIndices()))
	}

	// Ctrl-U clears typed query while keeping input open.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'f', tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyCtrlU, 0, tcell.ModNone))
	if app.inputMode != inputFilter || app.inputBuf != "" || app.sidebarFilter != "" {
		t.Fatalf("expected Ctrl-U to clear query and keep bar open, got mode=%v buf=%q filter=%q", app.inputMode, app.inputBuf, app.sidebarFilter)
	}

	// Esc clears and closes.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.inputMode != inputNone || app.sidebarFilter != "" {
		t.Fatalf("expected Esc to clear and close find bar")
	}
}

func TestSmartModeUnifiedForAddedAndDeleted(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeSmart,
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
	sim.SetSize(120, 30)
	app.screen = sim
	app.width, app.height = 120, 30

	entries := []changeset.FileEntry{
		{Index: 0, Path: "mod.go", Status: changeset.StatusModified, Added: 1, Deleted: 1},
		{Index: 1, Path: "new.go", Status: changeset.StatusAdded, Added: 2},
		{Index: 2, Path: "old.go", Status: changeset.StatusDeleted, Deleted: 2},
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/mod.go b/mod.go\n--- a/mod.go\n+++ b/mod.go\n@@ -1,2 +1,2 @@\n package p\n-var a = 1\n+var a = 2\n"), entries[0]))
	app.onPatchLoaded(1, diff.ParseSingleFile([]byte("diff --git a/new.go b/new.go\n--- /dev/null\n+++ b/new.go\n@@ -0,0 +1,2 @@\n+package p\n+var added = 1\n"), entries[1]))
	app.onPatchLoaded(2, diff.ParseSingleFile([]byte("diff --git a/old.go b/old.go\n--- a/old.go\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-package p\n-var gone = 1\n"), entries[2]))

	app.render()
	frame := readSimScreen(sim, 120, 30)
	var modLine, newLine, oldLine string
	for _, ln := range strings.Split(frame, "\n") {
		if strings.Contains(ln, "var a = 1") {
			modLine = ln
		}
		if strings.Contains(ln, "var added = 1") {
			newLine = ln
		}
		if strings.Contains(ln, "var gone = 1") {
			oldLine = ln
		}
	}
	if !strings.Contains(modLine, "│") || !strings.Contains(modLine, "var a = 2") {
		t.Fatalf("expected modified file rendered split in smart mode, got %q", modLine)
	}
	if strings.Contains(newLine, "│") || newLine == "" {
		t.Fatalf("expected added file rendered unified (no empty left split), got %q", newLine)
	}
	if strings.Contains(oldLine, "│") || oldLine == "" {
		t.Fatalf("expected deleted file rendered unified (no empty right split), got %q", oldLine)
	}

	// Hotkey '3' switches back to smart mode from split.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '2', tcell.ModNone))
	if app.opts.Mode != changeset.ModeSplit || app.layout.smart {
		t.Fatalf("expected '2' to leave smart mode, got mode=%v smart=%v", app.opts.Mode, app.layout.smart)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, '3', tcell.ModNone))
	if app.opts.Mode != changeset.ModeSmart || !app.layout.smart {
		t.Fatalf("expected '3' to enter smart mode, got mode=%v smart=%v", app.opts.Mode, app.layout.smart)
	}
	// Smart falls back to unified when narrower than AutoSplitMinWidth (default 116).
	if app.useSplit(100) || !app.useSplit(120) {
		t.Fatalf("expected smart mode unified at 100 and split at 120")
	}
	// Auto layout entry is collapsed into Smart in both View menu and command palette.
	for _, it := range app.menuItems(menuView) {
		if it.label == "Auto layout" {
			t.Fatal("expected 'Auto layout' removed from View menu")
		}
	}
	for _, cmd := range app.paletteCommands() {
		if cmd.label == "View: Auto layout" {
			t.Fatal("expected 'View: Auto layout' removed from command palette")
		}
	}
}

func TestFileBarCopyAndExpandAllButtons(t *testing.T) {
	dir := t.TempDir()
	after := filepath.Join(dir, "demo.go")
	src := "top 1\ntop 2\nchanged 3\nmid 4\nmid 5\nchanged 6\ntail 7\n"
	if err := os.WriteFile(after, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	app := New(changeset.Options{
		Source:      changeset.SourceFiles,
		To:          after,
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
	sim.SetSize(100, 26)
	app.screen = sim
	app.width, app.height = 100, 26

	patch := []byte(`diff --git a/demo.go b/demo.go
--- a/demo.go
+++ b/demo.go
@@ -3,1 +3,1 @@
-old 3
+changed 3
@@ -6,1 +6,1 @@
-old 6
+changed 6
`)
	e := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.slots[0].totalLines = app.countNewFileLines(e.Path)
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	frame := readSimScreen(sim, 100, 26)
	if !strings.Contains(frame, "demo.go") || !strings.Contains(frame, "⧉") || !strings.Contains(frame, "↕") {
		t.Fatalf("expected copy (⧉) and expand-all (↕) icons next to filename, got:\n%s", frame)
	}
	if len(app.fileActionHits) != 3 {
		t.Fatalf("expected 3 file bar action hits (collapse, copy, expand), got %d: %+v", len(app.fileActionHits), app.fileActionHits)
	}

	// Click expand-all button (↕) -> expands top, middle, AND bottom gaps in one click!
	expHit := app.fileActionHits[2]
	app.handleMouse(tcell.NewEventMouse(expHit.startX+1, expHit.y, tcell.Button1, tcell.ModNone))
	app.render()
	expFrame := readSimScreen(sim, 100, 26)
	for _, want := range []string{"top 1", "mid 4", "tail 7", "×"} {
		if !strings.Contains(expFrame, want) {
			t.Fatalf("expected %q after clicking file bar expand-all, got:\n%s", want, expFrame)
		}
	}

	// Click collapse-all button (×) -> collapses all gaps back!
	colHit := app.fileActionHits[2]
	app.handleMouse(tcell.NewEventMouse(colHit.startX+1, colHit.y, tcell.Button1, tcell.ModNone))
	app.render()
	colFrame := readSimScreen(sim, 100, 26)
	if strings.Contains(colFrame, "top 1") || strings.Contains(colFrame, "tail 7") {
		t.Fatalf("expected all gaps collapsed after second click, got:\n%s", colFrame)
	}

	// Click leading chevron (⌄) -> collapses the file to header only and flips glyph to ›.
	chevHit := app.fileActionHits[0]
	app.handleMouse(tcell.NewEventMouse(chevHit.startX+1, chevHit.y, tcell.Button1, tcell.ModNone))
	app.render()
	if !app.slots[0].collapsed {
		t.Fatalf("expected file to be collapsed after clicking chevron")
	}
	if !strings.Contains(readSimScreen(sim, 100, 26), "› M demo.go") {
		t.Fatalf("expected collapsed chevron glyph '› M demo.go'")
	}
	for _, h := range app.fileActionHits {
		if h.action == fileActExpand {
			t.Fatalf("expected expand-all button hidden while file is collapsed, got %+v", app.fileActionHits)
		}
	}
	// Click chevron again -> expands the file back.
	chevHit = app.fileActionHits[0]
	app.handleMouse(tcell.NewEventMouse(chevHit.startX+1, chevHit.y, tcell.Button1, tcell.ModNone))
	app.render()
	if app.slots[0].collapsed {
		t.Fatalf("expected file to be expanded after second chevron click")
	}
}

func TestGitHubDiffRenderingPolish(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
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

	patch := []byte(`diff --git a/polish.go b/polish.go
--- a/polish.go
+++ b/polish.go
@@ -1,3 +1,4 @@
 package p
-var oldName = 1
+var newName = 1
+var addedOnly = 2
`)
	e := changeset.FileEntry{Index: 0, Path: "polish.go", Status: changeset.StatusModified, Added: 2, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	frame := readSimScreen(sim, 120, 20)
	if !strings.Contains(frame, "⌄") || !strings.Contains(frame, "■") {
		t.Fatalf("expected GitHub chevron and diffstat blocks in file bar, got:\n%s", frame)
	}

	// Verify distinct gutter BG and inline word-diff BG in unified mode.
	var sawDelGutter, sawDelWord, sawAddGutter, sawAddWord bool
	for y := 0; y < 20; y++ {
		for x := 0; x < 120; x++ {
			r, _, st, _ := sim.GetContent(x, y)
			_, bg, _ := st.Decompose()
			if bg == app.theme.DelGutterBG && r != 0 {
				sawDelGutter = true
			}
			if bg == app.theme.DelStrongBG && r == 'o' {
				sawDelWord = true
			}
			if bg == app.theme.AddGutterBG && r != 0 {
				sawAddGutter = true
			}
			if bg == app.theme.AddStrongBG && r == 'n' {
				sawAddWord = true
			}
		}
	}
	if !sawDelGutter || !sawAddGutter {
		t.Fatalf("expected distinct tinted add/del gutter backgrounds (del=%v add=%v)", sawDelGutter, sawAddGutter)
	}
	if !sawDelWord || !sawAddWord {
		t.Fatalf("expected inline word-diff highlights in unified mode (del=%v add=%v)", sawDelWord, sawAddWord)
	}

	// Switch to split mode and verify empty opposing cell uses EmptyBG (distinct from context BG).
	app.opts.Mode = changeset.ModeSplit
	app.layout.rebuild(app.slots, true, app.opts.HunkHeaders)
	app.render()
	var sawEmptyBG bool
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			_, _, st, _ := sim.GetContent(x, y)
			_, bg, _ := st.Decompose()
			if bg == app.theme.EmptyBG && app.theme.EmptyBG != app.theme.BG {
				// Confirm it's on the addedOnly row (left side empty).
				if rowText := readSimRow(sim, y, 120); strings.Contains(rowText, "addedOnly") {
					sawEmptyBG = true
				}
			}
		}
	}
	if !sawEmptyBG {
		t.Fatalf("expected empty opposing split cell to use EmptyBG (%v != %v)", app.theme.EmptyBG, app.theme.BG)
	}
}

func TestScrollbarDragAndTransparentSurface(t *testing.T) {
	app := New(changeset.Options{
		Mode:          changeset.ModeUnified,
		ShowSidebar:   true,
		LineNumbers:   true,
		HunkHeaders:   true,
		TabWidth:      4,
		Theme:         "github-dark-default",
		TransparentBG: true,
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 22)
	app.screen = sim
	app.width, app.height = 120, 22

	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "file_" + string(rune('a'+(i%26))) + ".go", Status: changeset.StatusModified, Added: 4, Deleted: 2}
	}
	app.applyEntries(entries)
	app.render()

	// TransparentBG must keep sidebar and split divider background as ColorDefault.
	_, _, sbSt, _ := sim.GetContent(2, 5)
	if _, bg, _ := sbSt.Decompose(); bg != tcell.ColorDefault {
		t.Fatalf("expected transparent sidebar BG (ColorDefault), got %v", bg)
	}

	// Grab thumb at top-right scrollbar column (x=119, y=topBodyY).
	app.handleMouse(tcell.NewEventMouse(119, topBodyY, tcell.Button1, tcell.ModNone))
	if !app.draggingScrollbar {
		t.Fatalf("expected pressing scrollbar thumb to enter dragging state")
	}
	// Drag down while cursor drifts left to x=80 (must keep tracking!).
	app.handleMouse(tcell.NewEventMouse(80, 12, tcell.Button1, tcell.ModNone))
	if app.scrollY <= 0 {
		t.Fatalf("expected dragging scrollbar off-column to scroll down, got scrollY=%d", app.scrollY)
	}
	midScroll := app.scrollY
	// Drag further down to bottom.
	app.handleMouse(tcell.NewEventMouse(40, 20, tcell.Button1, tcell.ModNone))
	if app.scrollY <= midScroll {
		t.Fatalf("expected continuing drag to scroll further (%d -> %d)", midScroll, app.scrollY)
	}
	// Release mouse button ends drag.
	app.handleMouse(tcell.NewEventMouse(40, 20, tcell.ButtonNone, tcell.ModNone))
	if app.draggingScrollbar {
		t.Fatalf("expected releasing mouse button to stop dragging")
	}

	// Ctrl+drag (and Shift+drag where forwarded) fine-scrubs by half-page steps.
	app.scrollY = 0
	app.handleMouse(tcell.NewEventMouse(119, topBodyY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(119, topBodyY+2, tcell.Button1, tcell.ModCtrl))
	wantFine := 2 * max(1, app.bodyH()/2)
	if app.scrollY != wantFine {
		t.Fatalf("expected Ctrl+drag by 2 rows to scroll %d lines, got %d", wantFine, app.scrollY)
	}
	app.handleMouse(tcell.NewEventMouse(119, topBodyY+2, tcell.ButtonNone, tcell.ModNone))

	app.scrollY = 0
	app.handleMouse(tcell.NewEventMouse(119, topBodyY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(119, topBodyY+2, tcell.Button1, tcell.ModShift))
	if app.scrollY != wantFine {
		t.Fatalf("expected Shift+drag by 2 rows to scroll %d lines, got %d", wantFine, app.scrollY)
	}
	app.handleMouse(tcell.NewEventMouse(119, topBodyY+2, tcell.ButtonNone, tcell.ModNone))
}

func TestHelpOverlayTwoColumnRender(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeSplit,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 32)
	app.screen = sim
	app.width, app.height = 120, 32
	app.showHelp = true
	app.render()
	frame := readSimScreen(sim, 120, 32)
	for _, want := range []string{
		"Keyboard & Mouse Shortcuts",
		"Navigation", "Search & Filter", "Views & Toggles", "Actions & Agent",
		"Render markdown diffs", "Ctrl+drag fine", "[  ]",
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected %q in help overlay, got:\n%s", want, frame)
		}
	}
}

func TestMenuBarCommitIDCopyAndChangedLabel(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeSplit,
		LineNumbers: true,
		Theme:       "github-dark-default",
		Label:       "origin/main",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 20)
	app.screen = sim
	app.width, app.height = 120, 20
	app.commitHash = "abcdef1234567890abcdef1234567890abcdef12"
	app.commitShort = "abcdef1"
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusAdded, Added: 2},
	})
	app.render()
	row0 := readSimRow(sim, 0, 120)
	if !strings.Contains(row0, "abcdef1") || !strings.Contains(row0, "⧉") || !strings.Contains(row0, "2 .go files") {
		t.Fatalf("expected commit ID, copy button, and '2 .go files' in menu bar, got %q", row0)
	}
	if app.commitCopyHit[1] <= app.commitCopyHit[0] {
		t.Fatalf("expected valid commitCopyHit bounds, got %v", app.commitCopyHit)
	}
	app.handleMouse(tcell.NewEventMouse(app.commitCopyHit[0]+1, 0, tcell.Button1, tcell.ModNone))
	if !strings.Contains(app.statusMsg, "copied abcdef1") {
		t.Fatalf("expected clicking copy button to copy commit hash, got status=%q", app.statusMsg)
	}

	// Multi-type uses '·' separator and drops 'changed'.
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 1},
		{Index: 2, Path: "README.md", Status: changeset.StatusModified, Added: 1},
	})
	app.render()
	row0Multi := readSimRow(sim, 0, 120)
	if !strings.Contains(row0Multi, "3 files · .go 2 · .md") {
		t.Fatalf("expected '3 files · .go 2 · .md' in menu bar, got %q", row0Multi)
	}

	// Extensionless / dotfile-only entries collapse cleanly to plain "2 files" without "(other)".
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "Makefile", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: ".gitignore", Status: changeset.StatusModified, Added: 1},
	})
	app.render()
	row0Other := readSimRow(sim, 0, 120)
	if strings.Contains(row0Other, "other") || strings.Contains(row0Other, ".gitignore") || !strings.Contains(row0Other, "2 files") {
		t.Fatalf("expected plain '2 files' without 'other'/'.gitignore', got %q", row0Other)
	}

	// 5 distinct types: show the 5th extension directly instead of hiding it behind "+1".
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 1},
		{Index: 2, Path: "c.go", Status: changeset.StatusModified, Added: 1},
		{Index: 3, Path: "README.md", Status: changeset.StatusModified, Added: 1},
		{Index: 4, Path: "install.sh", Status: changeset.StatusModified, Added: 1},
		{Index: 5, Path: "nfpm.yaml", Status: changeset.StatusModified, Added: 1},
		{Index: 6, Path: "release.yml", Status: changeset.StatusModified, Added: 1},
	})
	app.render()
	row0Five := readSimRow(sim, 0, 120)
	if !strings.Contains(row0Five, "7 files · .go 3 · .md · .sh · .yaml · .yml") || strings.Contains(row0Five, "+1") {
		t.Fatalf("expected all 5 extensions without '+1', got %q", row0Five)
	}
}

func TestHeaderCommitIDDoubleClickCopies(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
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
	app.commitHash = "abcdef1234567890abcdef1234567890abcdef12"
	app.commitShort = "abcdef1"
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
	})
	app.render()

	if app.commitIDHit[1] <= app.commitIDHit[0] {
		t.Fatalf("expected valid commitIDHit bounds, got %v", app.commitIDHit)
	}
	if app.commitIDHit[1] > app.commitCopyHit[0] {
		t.Fatalf("expected commitIDHit %v not to overlap commitCopyHit %v", app.commitIDHit, app.commitCopyHit)
	}
	idX := app.commitIDHit[0]

	// Single click records the timestamp and does not copy.
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "" {
		t.Fatalf("expected single click on commit ID not to copy, got status=%q", app.statusMsg)
	}
	// Drag/held Button1 event without release must not count as a second click.
	app.handleMouse(tcell.NewEventMouse(idX+1, 0, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "" {
		t.Fatalf("expected held Button1 motion on commit ID not to copy, got status=%q", app.statusMsg)
	}
	// Release, click elsewhere, then click commit ID: must not copy.
	app.handleMouse(tcell.NewEventMouse(idX+1, 0, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(idX, 5, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(idX, 5, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "" {
		t.Fatalf("expected click after intervening click elsewhere not to copy, got status=%q", app.statusMsg)
	}
	// Release and second click on commit ID completes the double-click and copies.
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(idX+2, 0, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "copied abcdef1" {
		t.Fatalf("expected double-click on commit ID to copy commit hash, got status=%q", app.statusMsg)
	}
	// Boundary click strictly outside commitIDHit (at commitIDHit[1]) must NOT double-click commit ID.
	app.statusMsg = ""
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(app.commitIDHit[1]-1, 0, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(app.commitIDHit[1]-1, 0, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(app.commitIDHit[1]-1, 0, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "copied abcdef1" {
		t.Fatalf("expected double-click on last col of commit ID (%d) to copy, got status=%q", app.commitIDHit[1]-1, app.statusMsg)
	}
	app.statusMsg = ""
	app.handleMouse(tcell.NewEventMouse(app.commitIDHit[1], 0, tcell.ButtonNone, tcell.ModNone))
	// With empty commitHash, clicking copy button / ID must not set copied status.
	app.commitHash = ""
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(idX, 0, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "" {
		t.Fatalf("expected empty commitHash not to copy, got status=%q", app.statusMsg)
	}
}

func TestThemeSyntaxPalettes(t *testing.T) {
	for _, tc := range []struct {
		themeName   string
		wantKeyword tcell.Color
		wantString  tcell.Color
	}{
		{"github-dark-default", tcell.NewRGBColor(0xff, 0x7b, 0x72), tcell.NewRGBColor(0xa5, 0xd6, 0xff)},
		{"github-light-default", tcell.NewRGBColor(0xcf, 0x22, 0x2e), tcell.NewRGBColor(0x0a, 0x30, 0x69)},
		{"tokyo-night", tcell.NewRGBColor(0xbb, 0x9a, 0xf7), tcell.NewRGBColor(0x9e, 0xce, 0x6a)},
		{"catppuccin-mocha", tcell.NewRGBColor(0xcb, 0xa6, 0xf7), tcell.NewRGBColor(0xa6, 0xe3, 0xa1)},
		{"goland-dark", tcell.NewRGBColor(0xcf, 0x8e, 0x6d), tcell.NewRGBColor(0x6a, 0xab, 0x73)},
		{"goland-light", tcell.NewRGBColor(0x00, 0x33, 0xb3), tcell.NewRGBColor(0x06, 0x7d, 0x17)},
		{"goland", tcell.NewRGBColor(0xcf, 0x8e, 0x6d), tcell.NewRGBColor(0x6a, 0xab, 0x73)},
	} {
		app := New(changeset.Options{Theme: tc.themeName})
		pal := paletteFromTheme(app.theme)
		if pal.Keyword != tc.wantKeyword || pal.String != tc.wantString {
			t.Fatalf("%s: got Keyword=%v String=%v, want Keyword=%v String=%v",
				tc.themeName, pal.Keyword, pal.String, tc.wantKeyword, tc.wantString)
		}
		// Shared highlighter helper used by both App and `gdiff open` must apply theme palette & italic comments.
		hl := newThemeHighlighter(app.theme, changeset.Options{Theme: tc.themeName})
		line := `func Load() *App { return &App{Name: "x"} } // note`
		spans := hl.Line("app.go", line)
		hasKW, hasFunc, hasType, hasStr, hasItalicCmt := false, false, false, false, false
		for _, sp := range spans {
			tok := line[sp.Start:sp.End]
			switch tok {
			case "func":
				hasKW = sp.FG == pal.Keyword
			case "Load":
				hasFunc = sp.FG == pal.Func
			case "App":
				if sp.FG == pal.Type {
					hasType = true
				}
			case `"x"`:
				hasStr = sp.FG == pal.String
			case "// note":
				hasItalicCmt = sp.FG == pal.Comment && sp.Italic
			}
		}
		if !hasKW || !hasFunc || !hasType || !hasStr || !hasItalicCmt {
			t.Fatalf("%s: newThemeHighlighter mismatch (kw=%v fn=%v typ=%v str=%v cmt=%v), spans=%+v",
				tc.themeName, hasKW, hasFunc, hasType, hasStr, hasItalicCmt, spans)
		}
	}
}

func TestHorizontalScrollLeftRight(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 14)
	app.screen = sim
	app.width, app.height = 80, 14

	longLine := "ABCDEFGHIJ_0123456789_KLMNOPQRST_0123456789_UVWXYZ_0123456789_END_OF_VERY_LONG_LINE"
	patch := []byte("diff --git a/long.go b/long.go\n--- a/long.go\n+++ b/long.go\n@@ -1,1 +1,1 @@\n+" + longLine + "\n")
	e := changeset.FileEntry{Index: 0, Path: "long.go", Status: changeset.StatusModified, Added: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	before := readSimScreen(sim, 80, 14)
	if !strings.Contains(before, "ABCDEFGHIJ") {
		t.Fatalf("expected start of line visible before scroll, got:\n%s", before)
	}

	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if app.scrollX != 8 {
		t.Fatalf("expected scrollX=8 after two Right presses, got %d", app.scrollX)
	}
	app.render()
	afterRight := readSimScreen(sim, 80, 14)
	if strings.Contains(afterRight, "ABCDEFGHIJ") || !strings.Contains(afterRight, "IJ_0123456789") {
		t.Fatalf("expected line shifted left by 8 cols after Right×2, got:\n%s", afterRight)
	}

	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	if app.scrollX != 0 {
		t.Fatalf("expected scrollX=0 after two Left presses, got %d", app.scrollX)
	}
	app.render()
	afterLeft := readSimScreen(sim, 80, 14)
	if !strings.Contains(afterLeft, "ABCDEFGHIJ") {
		t.Fatalf("expected start of line visible again after Left×2, got:\n%s", afterLeft)
	}

	// Horizontal wheel/trackpad swipe also scrolls scrollX when wrap is off.
	wantStep := app.horizWheelStepCols()
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone))
	if app.scrollX != wantStep {
		t.Fatalf("expected WheelRight to set scrollX=%d, got %d", wantStep, app.scrollX)
	}
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelLeft, tcell.ModNone))
	if app.scrollX != 0 {
		t.Fatalf("expected WheelLeft to restore scrollX=0, got %d", app.scrollX)
	}
}

func TestIncrementalGapExpandDownAndUp(t *testing.T) {
	dir := t.TempDir()
	after := filepath.Join(dir, "big.go")
	var src []string
	for i := 1; i <= 60; i++ {
		src = append(src, "line "+string(rune('A'+(i%26)))+" "+itoa(i))
	}
	if err := os.WriteFile(after, []byte(strings.Join(src, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := New(changeset.Options{
		Source:      changeset.SourceFiles,
		To:          after,
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 44)
	app.screen = sim
	app.width, app.height = 100, 44

	// 50-line middle gap (lines 2..51): must show dual ⇣ (down) and ⇡ (up) rows!
	patch := []byte(`diff --git a/big.go b/big.go
--- a/big.go
+++ b/big.go
@@ -1,1 +1,1 @@
-old 1
+new 1
@@ -52,1 +52,1 @@
-old 52
+new 52
`)
	e := changeset.FileEntry{Index: 0, Path: "big.go", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.slots[0].totalLines = 60
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	var rowHits []gapHit
	for _, gh := range app.gapHits {
		if gh.endX == 0 {
			rowHits = append(rowHits, gh)
		}
	}
	if len(rowHits) < 2 || rowHits[0].action != gapActDown || rowHits[1].action != gapActUp {
		t.Fatalf("expected dual ⇣/⇡ middle gap buttons for 50-line gap, got %+v", app.gapHits)
	}
	// Large-gap rows keep only the quiet dual ⇣/⇡ arrows (no inline "↕ all" button).
	for _, gh := range app.gapHits {
		if gh.action == gapActAll && gh.endX > gh.startX {
			t.Fatalf("expected no inline ↕ all button on large-gap row, got %+v", gh)
		}
	}
	if strings.Contains(readSimScreen(sim, 100, 44), "↕ all") {
		t.Fatal("expected '↕ all' text removed from collapsed gap rows")
	}

	// Click ⇣ -> expands 20 lines down (lines 2..21), 30 remaining (still dual buttons).
	app.handleMouse(tcell.NewEventMouse(4, app.gapHits[0].y, tcell.Button1, tcell.ModNone))
	st := app.slots[0].expandedGaps[1]
	if len(st.topLines) != 20 || len(st.bottomLines) != 0 {
		t.Fatalf("expected 20 topLines after clicking ⇣, got top=%d bot=%d", len(st.topLines), len(st.bottomLines))
	}

	// Click ⇡ -> expands 20 lines up (lines 32..51), 10 remaining (collapses to single ↕!).
	app.render()
	var upHit gapHit
	for _, gh := range app.gapHits {
		if gh.action == gapActUp {
			upHit = gh
			break
		}
	}
	app.handleMouse(tcell.NewEventMouse(4, upHit.y, tcell.Button1, tcell.ModNone))
	st = app.slots[0].expandedGaps[1]
	if len(st.topLines) != 20 || len(st.bottomLines) != 20 {
		t.Fatalf("expected 20 top + 20 bot after clicking ⇡, got top=%d bot=%d", len(st.topLines), len(st.bottomLines))
	}

	// Click remaining ↕ -> reveals final 10 lines; GitHub-style seamless merge shows NO 'Hide ...' or '@@ -52' bar!
	app.render()
	var allHit gapHit
	for _, gh := range app.gapHits {
		if gh.action == gapActAll {
			allHit = gh
			break
		}
	}
	if allHit.y == 0 {
		t.Fatalf("expected single ↕ button when 10 lines remain, got %+v", app.gapHits)
	}
	app.handleMouse(tcell.NewEventMouse(4, allHit.y, tcell.Button1, tcell.ModNone))
	st = app.slots[0].expandedGaps[1]
	if st.revealed() != 50 {
		t.Fatalf("expected all 50 gap lines revealed, got %d", st.revealed())
	}

	app.render()
	mergedFrame := readSimScreen(sim, 100, 44)
	if strings.Contains(mergedFrame, "Hide ") || strings.Contains(mergedFrame, "@@ -52") {
		t.Fatalf("expected fully expanded middle gap to omit 'Hide ...' and '@@ -52' bars like GitHub, got:\n%s", mergedFrame)
	}

	// Click file header '×' button (fileActExpand) -> collapses all 50 lines back!
	var expBtn fileActionHit
	for _, fh := range app.fileActionHits {
		if fh.action == fileActExpand {
			expBtn = fh
			break
		}
	}
	if expBtn.endX <= expBtn.startX {
		t.Fatalf("expected file header collapse '×' button rendered when gaps are expanded")
	}
	app.handleMouse(tcell.NewEventMouse(expBtn.startX, expBtn.y, tcell.Button1, tcell.ModNone))
	if app.slots[0].expandedGaps[1].revealed() != 0 {
		t.Fatalf("expected gap collapsed back to 0 lines, got %d", app.slots[0].expandedGaps[1].revealed())
	}
}

func TestSingleTransparentOptionAndPolarityGuard(t *testing.T) {
	app := New(changeset.Options{
		Mode:          changeset.ModeUnified,
		ShowSidebar:   true,
		LineNumbers:   true,
		Theme:         "github-dark-default",
		TransparentBG: true,
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 20)
	app.screen = sim
	app.width, app.height = 120, 20
	app.termCaps.LightBG = false
	app.applyEntries([]changeset.FileEntry{{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1}})
	app.render()

	// Single TransparentBG makes both sidebar and code surfaces transparent on matching polarity.
	_, _, sbSt, _ := sim.GetContent(2, 10)
	if _, bg, _ := sbSt.Decompose(); bg != tcell.ColorDefault {
		t.Fatalf("expected transparent sidebar BG (ColorDefault), got %v", bg)
	}
	_, _, codeSt, _ := sim.GetContent(80, 10)
	if _, bg, _ := codeSt.Decompose(); bg != tcell.ColorDefault {
		t.Fatalf("expected transparent code BG (ColorDefault), got %v", bg)
	}

	// Light theme on a dark terminal must fall back to opaque BG so dark ink stays readable.
	app.theme = resolveTheme("everforest-light")
	app.termCaps.LightBG = false
	if app.codeSurface(app.theme.BG) != app.theme.BG || app.sidebarSurface(app.theme.SidebarBG) != app.theme.SidebarBG || app.surface(app.theme.BG) != app.theme.BG {
		t.Fatalf("expected light theme on dark terminal to disable transparency on all surfaces")
	}
	// When terminal is also light, transparency is allowed again.
	app.termCaps.LightBG = true
	if app.codeSurface(app.theme.BG) != tcell.ColorDefault || app.sidebarSurface(app.theme.SidebarBG) != tcell.ColorDefault {
		t.Fatalf("expected light theme on light terminal to allow transparency on all surfaces")
	}

	// View menu and command palette expose exactly one transparency toggle.
	menuCount := 0
	for _, it := range app.menuItems(menuView) {
		if strings.HasPrefix(it.label, "Transparent") {
			menuCount++
			if it.label != "Transparent" {
				t.Fatalf("unexpected transparency menu label: %q", it.label)
			}
		}
	}
	if menuCount != 1 {
		t.Fatalf("expected exactly 1 transparency entry in View menu, got %d", menuCount)
	}
	palCount := 0
	for _, item := range app.paletteCommands() {
		if strings.Contains(strings.ToLower(item.label), "transparent") {
			palCount++
			if item.label != "View: Toggle transparent" {
				t.Fatalf("unexpected transparency palette label: %q", item.label)
			}
			item.action(app)
		}
	}
	if palCount != 1 {
		t.Fatalf("expected exactly 1 transparency command in palette, got %d", palCount)
	}
	if app.opts.TransparentBG || app.opts.TransparentSidebar || app.opts.TransparentCode {
		t.Fatalf("expected single transparency toggle to clear all flags, got bg=%v sidebar=%v code=%v",
			app.opts.TransparentBG, app.opts.TransparentSidebar, app.opts.TransparentCode)
	}
	if app.statusMsg != "transparent: off" {
		t.Fatalf("expected status 'transparent: off', got %q", app.statusMsg)
	}
	// Enabling transparency on mismatched static theme polarity explains why surfaces stay opaque.
	app.theme = resolveTheme("everforest-light")
	app.termCaps.LightBG = false
	app.toggleTransparent()
	if !strings.Contains(app.statusMsg, "disabled") {
		t.Fatalf("expected status explaining polarity mismatch, got %q", app.statusMsg)
	}
	// Matching polarity confirms enabled.
	app.termCaps.LightBG = true
	app.opts.TransparentBG = false
	app.toggleTransparent()
	if app.statusMsg != "transparent: on" {
		t.Fatalf("expected status 'transparent: on', got %q", app.statusMsg)
	}
}

func TestSidebarWheelScrollImmediate(t *testing.T) {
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
	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "dir/file_" + itoa(i) + ".go", Status: changeset.StatusModified, Added: 2}
	}
	app.applyEntries(entries)
	app.render()
	if app.sidebarScroll != 0 {
		t.Fatalf("expected initial sidebarScroll=0, got %d", app.sidebarScroll)
	}

	// Wheel down over the sidebar (focusSidebar is false!) must scroll sidebarScroll immediately
	// and must NOT snap back to activeFile=0 on render().
	wantStep := app.wheelStepLines()
	app.handleMouse(tcell.NewEventMouse(5, 10, tcell.WheelDown, tcell.ModNone))
	if app.sidebarScroll != wantStep {
		t.Fatalf("expected first wheel down to set sidebarScroll=%d, got %d", wantStep, app.sidebarScroll)
	}
	app.render()
	if app.sidebarScroll != wantStep {
		t.Fatalf("expected render() not to snap sidebarScroll back to active file, got %d", app.sidebarScroll)
	}
}

func TestMomentumScrollDeceleratesAndStops(t *testing.T) {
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
	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "dir/file_" + itoa(i) + ".go", Status: changeset.StatusModified, Added: 10}
	}
	app.applyEntries(entries)

	app.scrollCur = 0
	app.scrollTarget = 24
	app.scrollLastTime = time.Now()
	app.momentumSidebar = false
	now := app.scrollLastTime
	ticks := 0
	for app.hasPendingScroll() && ticks < 100 {
		now = now.Add(16 * time.Millisecond)
		app.onScrollTick(now)
		ticks++
	}
	if app.scrollY != 24 {
		t.Fatalf("expected Hermite coasting to settle cleanly on target=24, got scrollY=%d (ticks=%d)", app.scrollY, ticks)
	}
	// 24-row glide coasts smoothly over ~320-350ms (~18-24 ticks at 60Hz) instead of a brick-wall stop.
	if ticks < 16 || ticks > 28 {
		t.Fatalf("expected smooth IntelliJ-style coast settle (16-28 ticks), got ticks=%d", ticks)
	}

	// Small/slow wheel scroll (3 rows) glides over ~140ms (~8-10 ticks), shorter than a 24-row coast.
	app.stopMomentum()
	app.scrollY = 0
	app.scrollCur = 0
	app.scrollTarget = 3
	app.scrollLastTime = time.Now()
	now = app.scrollLastTime
	smallTicks := 0
	for app.hasPendingScroll() && smallTicks < 40 {
		now = now.Add(16 * time.Millisecond)
		app.onScrollTick(now)
		smallTicks++
	}
	if app.scrollY != 3 {
		t.Fatalf("expected small scroll to settle cleanly on 3, got %d", app.scrollY)
	}
	if smallTicks < 7 || smallTicks > 12 {
		t.Fatalf("expected ~140ms IntelliJ single-notch glide (7-12 ticks), got %d ticks", smallTicks)
	}
	if smallTicks >= ticks {
		t.Fatalf("expected small 3-row scroll (%d ticks) to settle faster than 24-row coast (%d ticks)", smallTicks, ticks)
	}
}

func TestWheelBurstAccumulatesExactOneToOneWithoutFlickOvershoot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 20)
	app.screen = sim
	app.width, app.height = 100, 20
	app.runCtx = ctx

	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "dir/file_" + itoa(i) + ".go", Status: changeset.StatusModified, Added: 20}
	}
	app.applyEntries(entries)

	// Single wheel notch moves exact delta (3 rows) with immediate first-row step.
	app.scrollByWheel(3, false)
	app.mu.Lock()
	firstTarget := app.scrollTarget
	app.mu.Unlock()
	if firstTarget != 3 {
		t.Fatalf("expected first wheel notch target=3, got %v", firstTarget)
	}

	// Same-millisecond OS batch drain accumulates strictly 1:1 (5 * 3 = 15 rows).
	for i := 0; i < 4; i++ {
		app.scrollByWheel(3, false)
	}
	app.mu.Lock()
	burstTarget := app.scrollTarget
	app.mu.Unlock()
	if burstTarget != 15 {
		t.Fatalf("expected same-batch wheel drain to accumulate exact 15 rows, got %v", burstTarget)
	}
	cancel()
	app.wg.Wait()
}

func TestSlowWheelEvenPacingNoFlickBoost(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 20)
	app.screen = sim
	app.width, app.height = 100, 20
	app.runCtx = ctx

	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "dir/file_" + itoa(i) + ".go", Status: changeset.StatusModified, Added: 20}
	}
	app.applyEntries(entries)

	// A gentle single wheel notch (3 rows) steps row 1 immediately and glides ~140ms to row 3.
	app.scrollByWheel(3, false)
	if app.scrollY != 1 {
		t.Fatalf("expected immediate first-row response (scrollY=1), got %d", app.scrollY)
	}
	app.mu.Lock()
	now := app.scrollLastTime
	app.mu.Unlock()
	var seq []int
	for i := 0; i < 16 && app.hasPendingScroll(); i++ {
		now = now.Add(16 * time.Millisecond)
		app.onScrollTick(now)
		seq = append(seq, app.scrollY)
	}
	if app.scrollY != 3 {
		t.Fatalf("expected slow scroll to settle cleanly on 3, got %d (seq=%v)", app.scrollY, seq)
	}
	if len(seq) < 7 || len(seq) > 12 {
		t.Fatalf("expected ~140ms IntelliJ single-notch glide (7-12 ticks), got %d (%v)", len(seq), seq)
	}
	// Two gentle wheel events 40ms apart (slow trackpad drag) must stay 1:1 with zero flick boost.
	app.scrollY = 0
	app.stopMomentum()
	baseNow := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	curT := baseNow
	app.nowFn = func() time.Time { return curT }
	app.scrollByWheel(3, false)
	curT = baseNow.Add(40 * time.Millisecond)
	app.onScrollTick(curT)
	app.scrollByWheel(3, false)
	app.mu.Lock()
	target := app.scrollTarget
	streak := app.scrollWheelStreak
	app.mu.Unlock()
	if target != 6 || streak != 0 {
		t.Fatalf("expected 40ms-spaced gentle scroll to stay unboosted (target=6, streak=0), got target=%v streak=%d", target, streak)
	}
	cancel()
	app.wg.Wait()
}

func TestRepeatedHunkJumpNextAndPrev(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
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
	sim.SetSize(100, 12)
	app.screen = sim
	app.width, app.height = 100, 12
	app.runCtx = ctx

	buildMultiHunk := func(path string) (changeset.FileEntry, []byte) {
		e := changeset.FileEntry{Index: 0, Path: path, Status: changeset.StatusModified, Added: 2, Deleted: 2}
		p := "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n" +
			"@@ -1,3 +1,3 @@ func A()\n a1\n-old1\n+new1\n a3\n" +
			"@@ -20,3 +20,3 @@ func B()\n b1\n-old2\n+new2\n b3\n" +
			"@@ -40,3 +40,3 @@ func C()\n c1\n-old3\n+new3\n c3\n"
		return e, []byte(p)
	}
	e0, p0 := buildMultiHunk("a.go")
	e1, p1 := buildMultiHunk("b.go")
	e1.Index = 1
	e2, p2 := buildMultiHunk("c.go")
	e2.Index = 2
	app.applyEntries([]changeset.FileEntry{e0, e1, e2})
	app.onPatchLoaded(0, diff.ParseSingleFile(p0, e0))
	app.onPatchLoaded(1, diff.ParseSingleFile(p1, e1))
	app.onPatchLoaded(2, diff.ParseSingleFile(p2, e2))

	hdrH := app.commitHeaderHeight()
	// Expected sequence of hunk targets across file 0, file 1, and file 2 via handleKeyEvent:
	// Hunk 0 frames the file header + first @@ together (offset 0), so ] never double-stops
	// on the file header and then 1 row below on its first @@ banner.
	wantForward := []int{
		hdrH + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 1),
		hdrH + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 2),
		hdrH + app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 0),
		hdrH + app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 1),
		hdrH + app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 2),
		hdrH + app.layout.offsets[2] + hunkLandingOffset(&app.slots[2], 0),
	}
	for i, want := range wantForward {
		app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
		if got := app.diffTargetY(); got != want {
			t.Fatalf("press ] #%d: expected target=%d, got %d (scrollY=%d)", i+1, want, got, app.scrollY)
		}
	}

	// Verify mid-animation keypresses still advance cleanly after a partial tick.
	app.scrollY = 0
	app.stopMomentum()
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	app.onScrollTick(time.Now().Add(16 * time.Millisecond))
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	if got, want := app.diffTargetY(), wantForward[1]; got != want {
		t.Fatalf("mid-animation repeated ] expected target=%d, got %d (scrollY=%d)", want, got, app.scrollY)
	}

	// Pressing ']' past the last hunk of the last file clamps cleanly and never loops back to file 2 top.
	maxScroll := max(0, app.totalStreamRows()-app.bodyH())
	app.scrollToDiff(maxScroll)
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	if got := app.diffTargetY(); got != maxScroll {
		t.Fatalf("extra ']' on last file looped unexpectedly: got %d, want %d", got, maxScroll)
	}

	// Now jump back to the exact hunk we walked to and press '[' repeatedly
	// through handleKeyEvent without waiting for smooth-scroll ticks to finish.
	app.scrollToDiff(wantForward[len(wantForward)-1])
	wantBackward := []int{
		hdrH + app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 2),
		hdrH + app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 1),
		hdrH + app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 0),
		hdrH + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 2),
		hdrH + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 1),
		hdrH + app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 0),
	}
	for i, want := range wantBackward {
		app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModNone))
		if got := app.diffTargetY(); got != want {
			t.Fatalf("press [ #%d: expected target=%d, got %d (scrollY=%d)", i+1, want, got, app.scrollY)
		}
	}

	// Extra '[' at the first hunk of file 0 stays put.
	wantFirstHunk := wantBackward[len(wantBackward)-1]
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModNone))
	if got := app.diffTargetY(); got != wantFirstHunk {
		t.Fatalf("extra '[' at first hunk moved unexpectedly: got %d, want %d", got, wantFirstHunk)
	}
	// Verify hunkLandingOffset points at the merged collapsed-gap + @@ bar (1 row above hunkOffsets[hi]).
	if !hunkHasCollapsedGap(&app.slots[0], 1) {
		t.Fatalf("expected hunk 1 of a.go to have a merged collapsed gap")
	}
	if hunkLandingOffset(&app.slots[0], 1) != app.slots[0].hunkOffsets[1]-1 {
		t.Fatalf("expected landing offset to include merged @@ bar row")
	}

	// Distinct single tap after pause glides smoothly (scrollY lags target); held auto-repeat
	// snaps steadily directly to each hunk with zero speed-up/slow-down pulsing.
	app.scrollY = 0
	app.stopMomentum()
	app.lastJumpKey = 0
	app.lastJumpTime = time.Time{}
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	if app.scrollY != 0 || app.diffTargetY() != wantForward[0] {
		t.Fatalf("single tap ] should ease smoothly: scrollY=%d target=%d want=%d", app.scrollY, app.diffTargetY(), wantForward[0])
	}
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	if app.scrollY != wantForward[1] {
		t.Fatalf("held auto-repeat ] should snap steadily to %d, got scrollY=%d", wantForward[1], app.scrollY)
	}
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone))
	if app.scrollY != wantForward[2] {
		t.Fatalf("held auto-repeat ] #3 should snap steadily to %d, got scrollY=%d", wantForward[2], app.scrollY)
	}
	// Reversing direction '[' starts a fresh tap smoothly instead of snapping.
	app.handleKeyEvent(ctx, tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModNone))
	if app.scrollY != wantForward[2] || app.diffTargetY() != wantForward[1] {
		t.Fatalf("direction reversal [ should start smooth ease: scrollY=%d target=%d want=%d", app.scrollY, app.diffTargetY(), wantForward[1])
	}
	cancel()
	app.wg.Wait()
}

func TestWordDiffFGContrastAndDeepBreadcrumbs(t *testing.T) {
	dark := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default", Breadcrumbs: "top"})
	if got := dark.wordDiffFG(); got != dark.theme.HeaderFG {
		t.Fatalf("expected dark wordDiffFG=%v, got %v", dark.theme.HeaderFG, got)
	}
	light := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-light-default", Breadcrumbs: "top"})
	if got := light.wordDiffFG(); got != light.theme.FG {
		t.Fatalf("expected light wordDiffFG=%v, got %v", light.theme.FG, got)
	}

	// Deep path (> 16 nested dirs) exercises stack-to-heap growth in drawBreadcrumbs safely.
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 12)
	dark.screen = sim
	dark.width, dark.height = 80, 12
	deepPath := strings.Repeat("d/", 20) + "leaf.go"
	e := changeset.FileEntry{Index: 0, Path: deepPath, Status: changeset.StatusModified, Added: 1}
	dark.applyEntries([]changeset.FileEntry{e})
	dark.drawBreadcrumbs(0, 0, 80)
	row := readSimRow(sim, 0, 80)
	if !strings.Contains(row, "… › ") || !strings.Contains(row, "leaf.go") {
		t.Fatalf("expected >16-dir breadcrumb to truncate cleanly with leaf.go, got %q", row)
	}
}

func TestIgnoreModesShowWhitespacesAndBreadcrumbs(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Mode:         changeset.ModeUnified,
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
	sim.SetSize(120, 22)
	app.screen = sim
	app.width, app.height = 120, 22

	patch := []byte("diff --git a/pkg/demo.go b/pkg/demo.go\n--- a/pkg/demo.go\n+++ b/pkg/demo.go\n@@ -1,1 +1,1 @@ func Run()\n-\treturn 1\n+\treturn 2\n")
	e := changeset.FileEntry{Index: 0, Path: "pkg/demo.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	// Cycle all 5 IgnoreMode states.
	wantOrder := []changeset.IgnoreMode{
		changeset.IgnoreTrimWhitespace,
		changeset.IgnoreWhitespace,
		changeset.IgnoreWhitespaceEmpty,
		changeset.IgnoreImportsFormat,
		changeset.IgnoreNone,
	}
	for _, want := range wantOrder {
		app.toggleIgnoreWhitespace(context.Background())
		if got := app.effectiveIgnoreMode(); got != want {
			t.Fatalf("expected ignore mode %q, got %q", want, got)
		}
	}

	// ShowWhitespaces renders tab arrow and space dot.
	app.opts.ShowWhitespaces = true
	app.opts.Breadcrumbs = "top"
	app.render()
	frameTop := readSimScreen(sim, 120, 22)
	if !strings.Contains(frameTop, "→") || !strings.Contains(frameTop, "·") {
		t.Fatalf("expected visible whitespace glyphs (→ and ·), got:\n%s", frameTop)
	}
	// ShowWhitespaces must also render → and · when soft-wrap is enabled (drawCodeByteRange path).
	app.opts.Wrap = true
	app.render()
	frameWrap := readSimScreen(sim, 120, 22)
	if !strings.Contains(frameWrap, "→") || !strings.Contains(frameWrap, "·") {
		t.Fatalf("expected visible whitespace glyphs (→ and ·) with wrap=true, got:\n%s", frameWrap)
	}
	app.opts.Wrap = false
	if topRow := readSimRow(sim, topBodyY, 120); !strings.Contains(topRow, "M pkg › demo.go › func Run()") || !strings.Contains(topRow, "hunk 1/1") || !strings.Contains(topRow, "+1 -1") {
		t.Fatalf("expected top breadcrumb row with status/path/context/hunk/stats at y=%d, got %q", topBodyY, topRow)
	}
	// Verify Go breadcrumb keyword 'func' uses semantic keyword color from paletteFromTheme, not flat HunkFG.
	wantKW := paletteFromTheme(app.theme).Keyword
	topText := readSimRow(sim, topBodyY, 120)
	if idx := strings.Index(topText, "func Run()"); idx >= 0 {
		col := len([]rune(topText[:idx]))
		_, _, fSt, _ := sim.GetContent(col, topBodyY)
		fg, _, _ := fSt.Decompose()
		if fg != wantKW {
			t.Fatalf("expected breadcrumb 'func' keyword colored %v, got %v", wantKW, fg)
		}
	}

	// Breadcrumbs bottom renders directly above the agent prompt bar + footer.
	app.setBreadcrumbs("bottom")
	app.render()
	botY := app.height - 2 - app.commitPromptBarHeight()
	if botRow := readSimRow(sim, botY, 120); !strings.Contains(botRow, "M pkg › demo.go › func Run()") || !strings.Contains(botRow, "hunk 1/1") {
		t.Fatalf("expected bottom breadcrumb row at y=%d, got %q", botY, botRow)
	}

	// Deep path left-truncates leading dirs while preserving filename and enclosing context.
	deepPath := "packages/core/domain/service/logbook/infer/voyage_integration_test.go"
	deepPatch := []byte("diff --git a/" + deepPath + " b/" + deepPath + "\n--- a/" + deepPath + "\n+++ b/" + deepPath + "\n@@ -1,1 +1,1 @@ func (s *Service) Run() {\n-\treturn 1\n+\treturn 2\n")
	deepEntry := changeset.FileEntry{Index: 0, Path: deepPath, Status: changeset.StatusModified, Added: 1, Deleted: 1}
	sim.SetSize(72, 22)
	app.width, app.height = 72, 22
	app.setBreadcrumbs("top")
	app.applyEntries([]changeset.FileEntry{deepEntry})
	app.onPatchLoaded(0, diff.ParseSingleFile(deepPatch, deepEntry))
	app.render()
	narrowRow := readSimRow(sim, topBodyY, 72)
	if !strings.Contains(narrowRow, "… › ") || !strings.Contains(narrowRow, "voyage_integration_test.go") {
		t.Fatalf("expected left-truncated deep breadcrumb preserving filename, got %q", narrowRow)
	}
	if strings.Contains(narrowRow, "func (s *Service) Run() {") {
		t.Fatalf("expected trailing '{' stripped from breadcrumb context, got %q", narrowRow)
	}

	// Non-code section header gets § prefix.
	mdEntry := changeset.FileEntry{Index: 0, Path: "docs/README.md", Status: changeset.StatusAdded, Added: 3}
	mdPatch := []byte("diff --git a/docs/README.md b/docs/README.md\n--- /dev/null\n+++ b/docs/README.md\n@@ -0,0 +1,3 @@ Usage\n+a\n+b\n+c\n")
	sim.SetSize(100, 22)
	app.width, app.height = 100, 22
	app.applyEntries([]changeset.FileEntry{mdEntry})
	app.onPatchLoaded(0, diff.ParseSingleFile(mdPatch, mdEntry))
	app.render()
	mdRow := readSimRow(sim, topBodyY, 100)
	if !strings.Contains(mdRow, "A docs › README.md › § Usage") || !strings.Contains(mdRow, "+3") {
		t.Fatalf("expected section breadcrumb with § prefix and status A, got %q", mdRow)
	}
}

func TestGitHubCleanGapBarAlignmentAndAssemblyTabs(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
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

	patch := []byte("diff --git a/gates_amd64.s b/gates_amd64.s\n" +
		"--- a/gates_amd64.s\n" +
		"+++ b/gates_amd64.s\n" +
		"@@ -25,4 +25,4 @@ GLOBL rnnMagicBias<>(SB), RODATA|NOPTR, $4\n" +
		" DATA rnnOne<>+0(SB)/4,       $1.0\n" +
		"-DATA rnnSignBit<>+0(SB)/4,  $0x80000000\n" +
		"+DATA rnnAbsMask<>+0(SB)/4,   $0x7fffffff\n" +
		" #define HOIST \\\n" +
		" \tVBROADCASTSS rnnClampHi<>(SB), Y15\n" +
		"@@ -66,2 +66,2 @@ GLOBL rnnExpC0<>(SB), RODATA|NOPTR, $4\n" +
		"-\tVPBROADCASTD rnnSignBit<>(SB), Y8\n" +
		"+\tVBROADCASTSS rnnExpC2<>(SB), Y8\n")
	e := changeset.FileEntry{Index: 0, Path: "gates_amd64.s", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.slots[0].totalLines = 90
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	frame := readSimScreen(sim, 120, 26)
	if strings.Contains(frame, "unchanged line") {
		t.Fatalf("expected no 'unchanged lines' clutter on collapsed gap bars, got:\n%s", frame)
	}

	// Top gap bar button [0..9] must match the 10-column unified line-number gutter,
	// and "@@ -25,4 +25,4 @@" must start at column 12 (aligned with "DATA" below it).
	gapY := topBodyY + 1 // row after file header
	for col := range 10 {
		_, _, st, _ := sim.GetContent(col, gapY)
		_, bg, _ := st.Decompose()
		if bg != app.theme.HunkBtnBG {
			t.Fatalf("expected gap expand button BG at col=%d to equal HunkBtnBG (%v), got %v", col, app.theme.HunkBtnBG, bg)
		}
	}
	_, _, afterBtnSt, _ := sim.GetContent(10, gapY)
	if _, bg, _ := afterBtnSt.Decompose(); bg == app.theme.HunkBtnBG {
		t.Fatalf("expected gap expand button to end cleanly at col 10 (matching 10-col line-number gutter)")
	}
	gapRow := readSimRow(sim, gapY, 120)
	codeRow := readSimRow(sim, gapY+1, 120)
	atByte := strings.Index(gapRow, "@@ -25,4")
	dataByte := strings.Index(codeRow, "DATA rnnOne")
	atCol := -1
	if atByte >= 0 {
		atCol = utf8.RuneCountInString(gapRow[:atByte])
	}
	dataCol := -1
	if dataByte >= 0 {
		dataCol = utf8.RuneCountInString(codeRow[:dataByte])
	}
	if atCol != 12 || dataCol != 12 {
		t.Fatalf("expected '@@' and 'DATA' both aligned at col 12, got @@=%d DATA=%d\ngap:  %q\ncode: %q",
			atCol, dataCol, gapRow, codeRow)
	}

	// Assembly (.s) leading '\t' must expand to 8 spaces (col 12 + 8 = col 20), matching GitHub.
	var asmCodeRow string
	for y := gapY; y < 22; y++ {
		r := readSimRow(sim, y, 120)
		if strings.Contains(r, "VBROADCASTSS rnnClampHi") {
			asmCodeRow = r
			break
		}
	}
	if got := strings.Index(asmCodeRow, "VBROADCASTSS"); got != 20 {
		t.Fatalf("expected 8-col tab stop in .s file to place VBROADCASTSS at col 20 (12+8), got %d in %q", got, asmCodeRow)
	}
}

func TestItalicCommentsOptionMenuPaletteAndPersistence(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	app := New(changeset.Options{
		Mode:         changeset.ModeUnified,
		ShowSidebar:  false,
		LineNumbers:  true,
		HunkHeaders:  true,
		PersistPrefs: true,
		Theme:        "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 28)
	app.screen = sim
	app.width, app.height = 120, 28

	entries := []changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusAdded, Added: 1},
		{Index: 1, Path: "b.s", Status: changeset.StatusAdded, Added: 1},
		{Index: 2, Path: "c.c", Status: changeset.StatusAdded, Added: 1},
		{Index: 3, Path: "Makefile", Status: changeset.StatusAdded, Added: 1},
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- /dev/null\n+++ b/a.go\n@@ -0,0 +1,1 @@\n+// go_comment_tok\n"), entries[0]))
	app.onPatchLoaded(1, diff.ParseSingleFile([]byte("diff --git a/b.s b/b.s\n--- /dev/null\n+++ b/b.s\n@@ -0,0 +1,1 @@\n+// asm_comment_tok\n"), entries[1]))
	app.onPatchLoaded(2, diff.ParseSingleFile([]byte("diff --git a/c.c b/c.c\n--- /dev/null\n+++ b/c.c\n@@ -0,0 +1,1 @@\n+// c_comment_tok\n"), entries[2]))
	app.onPatchLoaded(3, diff.ParseSingleFile([]byte("diff --git a/Makefile b/Makefile\n--- /dev/null\n+++ b/Makefile\n@@ -0,0 +1,1 @@\n+# make_comment_tok\n"), entries[3]))

	isTokenItalic := func(tok string) bool {
		for y := 0; y < 28; y++ {
			row := readSimRow(sim, y, 120)
			if idx := strings.Index(row, tok); idx >= 0 {
				col := utf8.RuneCountInString(row[:idx])
				_, _, st, _ := sim.GetContent(col, y)
				_, _, attrs := st.Decompose()
				return attrs&tcell.AttrItalic != 0
			}
		}
		t.Fatalf("token %q not rendered on screen:\n%s", tok, readSimScreen(sim, 120, 28))
		return false
	}

	app.render()
	for _, tok := range []string{"go_comment_tok", "asm_comment_tok", "c_comment_tok", "make_comment_tok"} {
		if !isTokenItalic(tok) {
			t.Fatalf("expected %q rendered italic by default", tok)
		}
	}

	// Find and toggle "Italic comments" in View menu -> turns italics off across all lexers + Chroma.
	var menuToggle func(*App) bool
	for _, it := range app.menuItems(menuView) {
		if it.label == "Italic comments" {
			menuToggle = it.action
			break
		}
	}
	if menuToggle == nil {
		t.Fatalf("expected 'Italic comments' item in View menu")
	}
	menuToggle(app)
	app.render()

	for _, tok := range []string{"go_comment_tok", "asm_comment_tok", "c_comment_tok", "make_comment_tok"} {
		if isTokenItalic(tok) {
			t.Fatalf("expected %q rendered upright when Italic comments is disabled", tok)
		}
	}
	prefsData, err := os.ReadFile(filepath.Join(stateDir, "gdiff", "preferences.json"))
	if err != nil || !strings.Contains(string(prefsData), `"italicComments": false`) {
		t.Fatalf("expected italicComments=false persisted in preferences.json, got err=%v data=%s", err, string(prefsData))
	}

	// Theme switch must preserve non-italic comments.
	app.cycleTheme(1)
	app.render()
	for _, tok := range []string{"go_comment_tok", "asm_comment_tok", "c_comment_tok", "make_comment_tok"} {
		if isTokenItalic(tok) {
			t.Fatalf("expected %q to stay upright after theme switch", tok)
		}
	}

	// Toggle back on via Command Palette.
	var palToggle func(*App) bool
	for _, cmd := range app.paletteCommands() {
		if strings.Contains(strings.ToLower(cmd.label), "italic comments") {
			palToggle = cmd.action
			break
		}
	}
	if palToggle == nil {
		t.Fatalf("expected 'Appearance: Toggle italic comments' in command palette")
	}
	palToggle(app)
	app.render()
	for _, tok := range []string{"go_comment_tok", "asm_comment_tok", "c_comment_tok", "make_comment_tok"} {
		if !isTokenItalic(tok) {
			t.Fatalf("expected %q rendered italic again after re-enabling", tok)
		}
	}
}

func readSimRow(sim tcell.SimulationScreen, y, w int) string {
	var b strings.Builder
	for x := 0; x < w; x++ {
		r, _, _, _ := sim.GetContent(x, y)
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		found := false
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func TestMaxDiffScrollExcludesTrailingFileGap(t *testing.T) {
	app := New(changeset.Options{
		Mode:    changeset.ModeUnified,
		FileGap: 1,
	})
	app.layout.totalRows = 40
	if got := app.maxDiffScroll(10); got != 29 {
		t.Fatalf("expected maxDiffScroll(10) = 29 (excluding trailing fileGap=1), got %d", got)
	}
	// Multi-file diff whose last file is shorter than bodyH must NOT add trailing empty rows.
	app.layout.offsets = []int{0, 35}
	if got := app.maxDiffScroll(10); got != 29 {
		t.Fatalf("expected multi-file maxDiffScroll(10) = 29 (not lastFileTop=35), got %d", got)
	}
}

func TestDoubleClickBlameAuthorCopiesFullName(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(120, 24)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		Blame:       true,
	})
	app.screen = sim
	app.width, app.height = 120, 24
	patch := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,1 +1,1 @@
-old
+new
`)
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.slots[0].blame = map[int]changeset.BlameLine{
		1: {Hash: "abcdef12", Author: "Alexandria Bartholomew", Age: "2d"},
	}
	app.render()
	if len(app.blameHits) == 0 {
		t.Fatalf("expected blameHits populated when blame is enabled")
	}
	bh := app.blameHits[0]
	app.handleMouse(tcell.NewEventMouse(bh.startX+1, bh.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(bh.startX+1, bh.y, tcell.Button1, tcell.ModNone))
	if app.statusMsg != "copied Alexandria Bartholomew" {
		t.Fatalf("expected full author copied status, got %q", app.statusMsg)
	}
}

func TestStatBlocks5GitHubFloor(t *testing.T) {
	tests := []struct {
		add, del     int
		wantA, wantD int
	}{
		{0, 0, 0, 0},
		{5, 0, 5, 0},
		{0, 5, 0, 5},
		{1, 1, 1, 1},
		{3, 3, 2, 2}, // 2 green, 2 red, 1 gray (matches GitHub)
		{4, 4, 2, 2},
		{9, 1, 4, 1},
		{1, 9, 1, 4},
	}
	for _, tc := range tests {
		gotA, gotD := statBlocks5(tc.add, tc.del)
		if gotA != tc.wantA || gotD != tc.wantD {
			t.Fatalf("statBlocks5(%d, %d) = (%d, %d), want (%d, %d)", tc.add, tc.del, gotA, gotD, tc.wantA, tc.wantD)
		}
	}
}

func TestMenuBarModePillsHoverAndRadioIndicators(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()

	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "tokyo-night",
	})
	app.screen = sim

	// Very narrow width (< 60): mode pills are hidden behind compact menu button.
	sim.SetSize(55, 20)
	app.width, app.height = 55, 20
	app.render()
	if len(app.modePillHits) != 0 {
		t.Fatalf("expected no mode pills at width 55, got %+v", app.modePillHits)
	}

	// Compact split width (80): Diff | Commits pills stay visible and clickable.
	sim.SetSize(80, 20)
	app.width, app.height = 80, 20
	app.render()
	if len(app.modePillHits) != 2 {
		t.Fatalf("expected 2 mode pills at width 80, got %+v", app.modePillHits)
	}

	// Wide width (>= 96): Diff | Commits pills are rendered and clickable.
	sim.SetSize(120, 20)
	app.width, app.height = 120, 20
	app.render()
	if len(app.modePillHits) != 2 {
		t.Fatalf("expected 2 mode pills at width 120, got %+v", app.modePillHits)
	}
	pillByID := func(id string) modePillHit {
		for _, mp := range app.modePillHits {
			if mp.id == id {
				return mp
			}
		}
		t.Fatalf("missing mode pill %q in %+v", id, app.modePillHits)
		return modePillHit{}
	}

	// Hovering a top menu label sets hoveredMenu and moving off row 0 clears it.
	sp := app.menuSpecs()[0]
	app.handleMouse(tcell.NewEventMouse(sp.left+1, 0, tcell.ButtonNone, tcell.ModNone))
	if app.hoveredMenu != sp.id {
		t.Fatalf("expected hoveredMenu=%v, got %v", sp.id, app.hoveredMenu)
	}
	app.handleMouse(tcell.NewEventMouse(sp.left+1, 5, tcell.ButtonNone, tcell.ModNone))
	if app.hoveredMenu != menuNone {
		t.Fatalf("expected hoveredMenu cleared off row 0, got %v", app.hoveredMenu)
	}

	// Pointer cursor over mode pills both idle and while a menu is open.
	cp := pillByID("commits")
	if got := app.cursorShapeAt(cp.startX+1, 0, tcell.ButtonNone); got != mouseCursorPointer {
		t.Fatalf("expected pointer cursor on commits pill, got %q", got)
	}
	app.activeMenu = menuView
	if got := app.cursorShapeAt(cp.startX+1, 0, tcell.ButtonNone); got != mouseCursorPointer {
		t.Fatalf("expected pointer cursor on commits pill with open menu, got %q", got)
	}

	// Clicking Commits closes the open menu and enables commits sidebar.
	app.handleMouse(tcell.NewEventMouse(cp.startX+1, 0, tcell.Button1, tcell.ModNone))
	if app.activeMenu != menuNone || !app.showCommitsSidebar {
		t.Fatalf("expected Commits click to close menu and open sidebar, activeMenu=%v showCommits=%v", app.activeMenu, app.showCommitsSidebar)
	}

	// Clicking Diff switches back to diff mode.
	app.render()
	dp := pillByID("diff")
	app.handleMouse(tcell.NewEventMouse(dp.startX+1, 0, tcell.Button1, tcell.ModNone))
	if app.showCommitsSidebar {
		t.Fatalf("expected Diff click to close commits sidebar")
	}

	// Clicking AST pill in the dynamic footer toggles structural mode.
	app.render()
	if app.astBtnHit[1] <= app.astBtnHit[0] {
		t.Fatalf("expected AST button hit region in footer, got %+v", app.astBtnHit)
	}
	if got := app.cursorShapeAt(app.astBtnHit[0]+1, app.height-1, tcell.ButtonNone); got != mouseCursorPointer {
		t.Fatalf("expected pointer cursor on footer AST pill, got %q", got)
	}
	app.handleMouse(tcell.NewEventMouse(app.astBtnHit[0]+1, app.height-1, tcell.Button1, tcell.ModNone))
	if !app.opts.Structural {
		t.Fatalf("expected footer AST click to enable structural mode")
	}

	// View dropdown renders ● (Accent) for selected radio item and ○ (Muted) for unselected.
	app.activeMenu = menuView
	app.render()
	bx, by, bw, bh := app.menuBox[0], app.menuBox[1], app.menuBox[2], app.menuBox[3]
	foundFilled, foundEmpty := false, false
	for y := by + 1; y < by+bh-1; y++ {
		for x := bx + 1; x < bx+bw-1; x++ {
			r, _, st, _ := sim.GetContent(x, y)
			fg, _, _ := st.Decompose()
			if r == '●' {
				foundFilled = true
				if fg != app.theme.Accent {
					t.Fatalf("expected selected radio ● in Accent %v, got %v", app.theme.Accent, fg)
				}
			}
			if r == '○' {
				foundEmpty = true
				if fg != app.theme.Muted {
					t.Fatalf("expected unselected radio ○ in Muted %v, got %v", app.theme.Muted, fg)
				}
			}
		}
	}
	if !foundFilled || !foundEmpty {
		t.Fatalf("expected both ● and ○ radio glyphs in View menu (filled=%v empty=%v)", foundFilled, foundEmpty)
	}
}

func TestScrollbarDragDoesNotHijackCommitHeaderOrSidebarOrMenuBar(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)

	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		CommitsMode: true,
		ShowSidebar: true,
	})
	app.screen = sim
	app.width, app.height = 120, 24
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "abcdef123456", Short: "abcdef1", Subject: "feat: long diff", Body: "line 1\nline 2\nline 3\nline 4", Author: "A", Day: "2026-12-22"},
	}
	app.commitsCursor = 0
	app.commitMeta = &app.commits[0]

	var b strings.Builder
	b.WriteString("diff --git a/big.go b/big.go\n--- a/big.go\n+++ b/big.go\n@@ -1,1 +1,60 @@\n")
	for i := 1; i <= 60; i++ {
		b.WriteString("+line\n")
	}
	e := changeset.FileEntry{Index: 0, Path: "big.go", Status: changeset.StatusModified, Added: 60}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(b.String()), e))
	app.scrollY = 20
	app.render()

	_, by, _, bh := app.commitHdrBox[0], app.commitHdrBox[1], app.commitHdrBox[2], app.commitHdrBox[3]
	if bh == 0 {
		t.Fatal("expected commitHdrBox rendered")
	}
	hdrBorderY := by + bh - 1
	_, borderX, _, _ := app.sidebarBounds(app.width)
	sbX := app.width - 1

	// Start dragging the vertical scrollbar thumb inside the diff body.
	app.handleMouse(tcell.NewEventMouse(sbX, app.diffTopY()+4, tcell.Button1, tcell.ModNone))
	if !app.draggingScrollbar {
		t.Fatal("expected scrollbar drag started")
	}

	// Drag onto the pinned commit header's bottom border — must NOT start draggingCommitHdr.
	app.handleMouse(tcell.NewEventMouse(sbX, hdrBorderY, tcell.Button1, tcell.ModNone))
	if app.draggingCommitHdr || !app.draggingScrollbar || app.commitHdrCustomRows != 0 {
		t.Fatalf("scrollbar drag hijacked by commit header border: draggingCommitHdr=%v draggingScrollbar=%v customRows=%d",
			app.draggingCommitHdr, app.draggingScrollbar, app.commitHdrCustomRows)
	}

	// Drag left onto the sidebar divider — must NOT start draggingSidebar.
	app.handleMouse(tcell.NewEventMouse(borderX, hdrBorderY, tcell.Button1, tcell.ModNone))
	if app.draggingSidebar || !app.draggingScrollbar {
		t.Fatalf("scrollbar drag hijacked by sidebar divider: draggingSidebar=%v draggingScrollbar=%v",
			app.draggingSidebar, app.draggingScrollbar)
	}

	// Drag up to row 0 (top menu bar) — must NOT open a menu and should clamp scrollY to 0.
	sp := app.menuSpecs()[0]
	app.handleMouse(tcell.NewEventMouse(sp.left+1, 0, tcell.Button1, tcell.ModNone))
	if app.activeMenu != menuNone || app.scrollY != 0 {
		t.Fatalf("expected activeMenu=none and scrollY=0 at row 0 drag, got menu=%v scrollY=%d", app.activeMenu, app.scrollY)
	}

	// Release ends scrollbar drag cleanly.
	app.handleMouse(tcell.NewEventMouse(sbX, 0, tcell.ButtonNone, tcell.ModNone))
	if app.draggingScrollbar {
		t.Fatal("expected scrollbar drag ended on release")
	}
}

func TestMenuWheelScrollingIsDeterministic(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 14) // small height forces Theme submenu to overflow and scroll

	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	now := time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC)
	app.nowFn = func() time.Time { return now }
	app.screen = sim
	app.width, app.height = 120, 14
	app.activeMenu = menuView
	app.themeSubOpen = true
	app.themeSubCursor = 0
	app.themeSubScroll = 0
	app.render()

	sx, sy, _, _ := app.themeSubBox[0], app.themeSubBox[1], app.themeSubBox[2], app.themeSubBox[3]
	mx, my := sx+2, sy+2 // hovering second visible row
	subItems := app.menuItems(menuTheme)
	maxVis := dropdownMaxVisible(sy, app.height)
	maxScr := len(subItems) - maxVis
	if maxScr < 3 {
		t.Fatalf("expected Theme submenu to overflow by >=3 rows, got len=%d maxVis=%d", len(subItems), maxVis)
	}

	// Each WheelDown advances scroll by exactly +1 and does NOT jump cursor away.
	// Multi-event bursts arriving within 45ms coalesce to 1 step so items are never skipped.
	app.themeSubCursor = 12
	for step := 1; step <= 3; step++ {
		now = now.Add(60 * time.Millisecond)
		app.handleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone))
		// Burst duplicate events within 5ms must NOT skip additional rows.
		now = now.Add(2 * time.Millisecond)
		app.handleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone))
		now = now.Add(2 * time.Millisecond)
		app.handleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone))
		if app.themeSubScroll != step {
			t.Fatalf("step %d: expected themeSubScroll=%d (burst coalesced), got %d", step, step, app.themeSubScroll)
		}
		if app.themeSubCursor != 12 {
			t.Fatalf("step %d: wheel unexpectedly jumped themeSubCursor from 12 to %d", step, app.themeSubCursor)
		}
		// Rendering after wheel must NOT snap themeSubScroll back to cursor 12.
		app.render()
		if app.themeSubScroll != step {
			t.Fatalf("step %d after render: scroll snapped from %d to %d", step, step, app.themeSubScroll)
		}
	}
	// Moving mouse inside the menu updates cursor to the hovered row without altering scroll.
	app.handleMouse(tcell.NewEventMouse(mx, my, tcell.ButtonNone, tcell.ModNone))
	wantCursor := app.themeSubScroll + (my - (sy + 1))
	if app.themeSubCursor != wantCursor || app.themeSubScroll != 3 {
		t.Fatalf("hover after scroll: got scroll=%d cursor=%d, want 3/%d", app.themeSubScroll, app.themeSubCursor, wantCursor)
	}

	// Scrolling past the bottom clamps at maxScr (never wraps).
	for i := 0; i < len(subItems)+5; i++ {
		now = now.Add(60 * time.Millisecond)
		app.handleMouse(tcell.NewEventMouse(mx, my, tcell.WheelDown, tcell.ModNone))
	}
	if app.themeSubScroll != maxScr {
		t.Fatalf("expected themeSubScroll clamped at %d, got %d", maxScr, app.themeSubScroll)
	}

	// WheelUp reverses immediately (even < 45ms after WheelDown) and steps back by exactly -1.
	now = now.Add(2 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(mx, my, tcell.WheelUp, tcell.ModNone))
	if app.themeSubScroll != maxScr-1 {
		t.Fatalf("expected WheelUp to step scroll to %d, got %d", maxScr-1, app.themeSubScroll)
	}

	// Context menu wheel clamps at the bottom instead of wrapping back to row 0,
	// and handleMouseWheelCommitsOnly must not steal wheel events while ctxMenuOpen.
	app.closeMenus()
	app.showCommitsSidebar = true
	app.openContextMenu(2, 4)
	if app.handleMouseWheelCommitsOnly(tcell.NewEventMouse(2, 4, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("expected handleMouseWheelCommitsOnly to yield while ctxMenuOpen")
	}
	app.render()
	cx, cy := app.ctxMenuBox[0]+2, app.ctxMenuBox[1]+1
	lastNonSep := len(app.ctxMenuItems) - 1
	for lastNonSep > 0 && app.ctxMenuItems[lastNonSep].separator {
		lastNonSep--
	}
	for i := 0; i < len(app.ctxMenuItems)+5; i++ {
		now = now.Add(60 * time.Millisecond)
		app.handleMouse(tcell.NewEventMouse(cx, cy, tcell.WheelDown, tcell.ModNone))
	}
	if app.ctxMenuCursor != lastNonSep {
		t.Fatalf("expected context menu wheel clamped at %d, got %d", lastNonSep, app.ctxMenuCursor)
	}

	// menu_wheel_debounce_ms = 0 disables coalescing so rapid wheel events all apply.
	zero := 0
	app.opts.MenuWheelDebounceMs = &zero
	app.lastMenuWheelAt = time.Time{}
	if !app.allowMenuWheelStep(1) || !app.allowMenuWheelStep(1) {
		t.Fatal("expected MenuWheelDebounceMs=0 to allow consecutive wheel ticks immediately")
	}
}

func TestMinimalStatusRailFooter(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()

	app := New(changeset.Options{
		Mode:           changeset.ModeUnified,
		ShowSidebar:    true,
		RenderMarkdown: true,
		Theme:          "tokyo-night",
	})
	app.screen = sim
	app.showCommitsSidebar = true
	app.commitShort = "eb6a681126"
	app.applyEntries([]changeset.FileEntry{
		{Index: 0, Path: "README.md", Status: changeset.StatusModified, Added: 2, Deleted: 1},
		{Index: 1, Path: "main.go", Status: changeset.StatusModified, Added: 1, Deleted: 0},
	})
	app.loadedCount = 1

	// Small mode (90 cols): no duplicate commit hash, no shortcut hints, loading meter visible, '?' clickable.
	sim.SetSize(90, 20)
	app.width, app.height = 90, 20
	app.render()
	lines := strings.Split(strings.TrimSuffix(readSimScreen(sim, 90, 20), "\n"), "\n")
	footerSmall := lines[len(lines)-1]
	for _, banned := range []string{"eb6a681126", "j k", "Enter", "/ search"} {
		if strings.Contains(footerSmall, banned) {
			t.Fatalf("did not expect %q in small 90-col footer:\n%q", banned, footerSmall)
		}
	}
	for _, want := range []string{"1/2", "unified", "AST", "md", "▓", "?"} {
		if !strings.Contains(footerSmall, want) {
			t.Fatalf("expected %q in small 90-col footer:\n%q", want, footerSmall)
		}
	}
	// Clicking unified switches to split; clicking ? opens help.
	app.handleMouse(tcell.NewEventMouse(app.footerModeHit[0]+1, 19, tcell.Button1, tcell.ModNone))
	if app.opts.Mode != changeset.ModeSplit {
		t.Fatalf("expected clicking footer mode to switch to split, got %v", app.opts.Mode)
	}
	app.handleMouse(tcell.NewEventMouse(app.footerHelpHit[0]+1, 19, tcell.Button1, tcell.ModNone))
	if !app.showHelp {
		t.Fatal("expected clicking footer '?' to toggle help overlay")
	}
	app.showHelp = false

	// Once fully loaded, progress bar disappears cleanly.
	app.loadedCount = 2
	app.render()
	lines = strings.Split(strings.TrimSuffix(readSimScreen(sim, 90, 20), "\n"), "\n")
	footerDone := lines[len(lines)-1]
	if strings.Contains(footerDone, "▓") || strings.Contains(footerDone, "loaded") {
		t.Fatalf("expected loading meter hidden once loaded, got %q", footerDone)
	}

	// Wide mode (140 cols): compact shortcut hints appear.
	sim.SetSize(140, 20)
	app.width, app.height = 140, 20
	app.render()
	lines = strings.Split(strings.TrimSuffix(readSimScreen(sim, 140, 20), "\n"), "\n")
	footerWide := lines[len(lines)-1]
	if !strings.Contains(footerWide, "j k") || !strings.Contains(footerWide, "search") {
		t.Fatalf("expected shortcut hints in wide 140-col footer, got %q", footerWide)
	}
}

func TestSingleLineMiddleGapAutoFusedInTUI(t *testing.T) {
	dir := t.TempDir()
	var fileBuf strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&fileBuf, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(fileBuf.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	app := New(changeset.Options{
		RepoDir:     dir,
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		HunkHeaders: true,
		LineNumbers: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 28)
	app.screen = sim
	app.width, app.height = 100, 28

	// Hunk 0 ends at line 3, hunk 1 starts at line 5 (1-line gap: line 4) -> must auto-fuse.
	// Hunk 2 starts at line 8 (2-line gap: lines 6..7) -> must stay collapsed behind a ↕ bar.
	patch := []byte(`diff --git a/sample.txt b/sample.txt
--- a/sample.txt
+++ b/sample.txt
@@ -1,3 +1,3 @@
-old 1
+line 1
 line 2
 line 3
@@ -5,1 +5,1 @@
-old 5
+line 5
@@ -8,1 +8,1 @@
-old 8
+line 8
`)
	entry := changeset.FileEntry{Index: 0, Path: "sample.txt", Status: changeset.StatusModified, Added: 3, Deleted: 3}
	app.applyEntries([]changeset.FileEntry{entry})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, entry))

	slot := &app.slots[0]
	if len(slot.expandedGaps) != 0 {
		t.Fatalf("auto-fusing 1-line gap must not pollute expandedGaps, got %+v", slot.expandedGaps)
	}
	if len(slot.diff.Hunks) != 2 {
		t.Fatalf("expected 1-line gap fused into 2 hunks (keeping 2-line gap split), got %d: %+v", len(slot.diff.Hunks), slot.diff.Hunks)
	}
	app.render()
	text := readSimScreen(sim, 100, 28)
	if !strings.Contains(text, "line 4") {
		t.Fatalf("expected single-line gap 'line 4' shown inline without expanding, got:\n%s", text)
	}
	if strings.Contains(text, "@@ -5,1 +5,1 @@") {
		t.Fatalf("did not expect collapsed @@ -5,1 +5,1 @@ bar for 1-line gap, got:\n%s", text)
	}
	if !strings.Contains(text, "@@ -8,1 +8,1 @@") {
		t.Fatalf("expected 2-line gap bar @@ -8,1 +8,1 @@ to stay collapsed, got:\n%s", text)
	}
}
