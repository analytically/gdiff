package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestCodeTextSelectionUnifiedAndSplit(t *testing.T) {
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
	sim.SetSize(100, 14)
	app.screen = sim
	app.width, app.height = 100, 14

	patch := []byte("diff --git a/demo.go b/demo.go\n" +
		"--- a/demo.go\n+++ b/demo.go\n" +
		"@@ -1,2 +1,2 @@\n" +
		"-oldFirst := 1\n" +
		"+newFirst := 2\n" +
		" return oldFirst\n")
	e := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	if len(app.codeRows) < 2 {
		t.Fatalf("expected recorded code rows, got %d", len(app.codeRows))
	}
	r0 := app.codeRows[0]
	r1 := app.codeRows[1]

	// Drag across two unified lines inside the code column (gutter excluded).
	app.handleMouse(tcell.NewEventMouse(r0.startX, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+7, r1.y, tcell.Button1, tcell.ModNone))
	if !app.sel.active {
		t.Fatalf("expected active selection while dragging")
	}
	got := app.selectedText()
	want := "oldFirst := 1\nnewFirst"
	if got != want {
		t.Fatalf("selectedText() = %q, want %q", got, want)
	}

	// Selection highlight applies SidebarSel BG to selected cells.
	app.render()
	_, _, st, _ := sim.GetContent(r0.startX, r0.y)
	_, bg, _ := st.Decompose()
	if bg != app.theme.SidebarSel {
		t.Fatalf("expected SidebarSel highlight BG on selected cell, got %v", bg)
	}

	// Ctrl+C copies selection and clears it without quitting.
	if quit := app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)); quit {
		t.Fatalf("expected Ctrl+C with active selection not to quit")
	}
	if app.sel.active {
		t.Fatalf("expected Ctrl+C to clear active selection")
	}

	// Split mode locks drag selection to the starting side even when dragging across the divider.
	app.setMode(changeset.ModeSplit)
	app.render()
	var leftRow renderedCodeRow
	for _, r := range app.codeRows {
		if r.side == selSideLeft {
			leftRow = r
			break
		}
	}
	if leftRow.endX == 0 {
		t.Fatalf("expected a left split code row, got %+v", app.codeRows)
	}
	app.handleMouse(tcell.NewEventMouse(leftRow.startX, leftRow.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(95, leftRow.y, tcell.Button1, tcell.ModNone)) // far into right pane
	gotSplit := app.selectedText()
	if strings.Contains(gotSplit, "newFirst") || !strings.Contains(gotSplit, "oldFirst") {
		t.Fatalf("expected split selection locked to left side, got %q", gotSplit)
	}
	// Release finishes drag cleanly.
	app.handleMouse(tcell.NewEventMouse(95, leftRow.y, tcell.ButtonNone, tcell.ModNone))
	if app.sel.dragging {
		t.Fatalf("expected release to end dragging")
	}

	// Single click without drag leaves no selection active.
	app.clearSelection()
	app.handleMouse(tcell.NewEventMouse(leftRow.startX, leftRow.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(leftRow.startX, leftRow.y, tcell.ButtonNone, tcell.ModNone))
	if app.sel.active {
		t.Fatalf("expected click without drag not to activate selection")
	}
}

func TestFastScreenSelectionHighlight(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(40, 6)
	var buf bytes.Buffer
	fs := newFastScreen(sim, &buf)
	fs.useRaw = true
	fs.PutStrStyled(2, 1, "hello", tcell.StyleDefault.Foreground(tcell.NewRGBColor(200, 200, 200)))
	hl := tcell.NewRGBColor(31, 58, 95)
	fs.highlightCellBG(2, 1, hl)
	fs.highlightCellBG(3, 1, hl)
	fs.Show()
	if !bytes.Contains(buf.Bytes(), []byte("48;2;31;58;95")) {
		t.Fatalf("expected selection highlight RGB in fastScreen output, got %q", buf.String())
	}
}

func TestDoubleClickWordSelectionOccurrenceHighlightAndTripleClickLine(t *testing.T) {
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
	sim.SetSize(100, 14)
	app.screen = sim
	app.width, app.height = 100, 14

	patch := []byte("diff --git a/demo.go b/demo.go\n" +
		"--- a/demo.go\n+++ b/demo.go\n" +
		"@@ -1,2 +1,3 @@\n" +
		" package demo\n" +
		"+\ttargetToken := compute(otherToken)\n" +
		"+return targetToken + targetTokenSuffix\n")
	e := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	if len(app.codeRows) < 3 {
		t.Fatalf("expected >= 3 codeRows, got %d", len(app.codeRows))
	}
	r1 := app.codeRows[1]   // "\ttargetToken := compute(otherToken)" -> 4 spaces + "targetToken..."
	r2 := app.codeRows[2]   // "return targetToken + targetTokenSuffix"
	clickX := r1.startX + 6 // inside "targetToken"

	// 1. Double-click selects "targetToken" and highlights whole-word occurrences on other lines.
	app.handleMouse(tcell.NewEventMouse(clickX, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, r1.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, r1.y, tcell.ButtonNone, tcell.ModNone))

	if !app.sel.active || app.selectedText() != "targetToken" {
		t.Fatalf("double-click selectedText() = %q (active=%v), want %q", app.selectedText(), app.sel.active, "targetToken")
	}
	app.render()

	// Whole-word occurrence of "targetToken" on row 2 (col 7) gets InfoBG, whereas "targetTokenSuffix" does NOT.
	_, _, occSt, _ := sim.GetContent(r2.startX+8, r2.y)
	_, occBG, _ := occSt.Decompose()
	if occBG != app.theme.InfoBG {
		t.Fatalf("expected occurrence highlight InfoBG on matching whole-word 'targetToken' on row 2, got %v", occBG)
	}
	_, _, sufSt, _ := sim.GetContent(r2.startX+22, r2.y)
	_, sufBG, _ := sufSt.Decompose()
	if sufBG == app.theme.InfoBG {
		t.Fatalf("expected prefix-only 'targetTokenSuffix' NOT to receive whole-word occurrence highlight")
	}

	// 2. Third click (triple-click) selects the entire code line cleanly without line numbers or '+' sign.
	app.handleMouse(tcell.NewEventMouse(clickX, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, r1.y, tcell.ButtonNone, tcell.ModNone))
	if got := app.selectedText(); got != "    targetToken := compute(otherToken)" {
		t.Fatalf("triple-click selectedText() = %q, want %q", got, "    targetToken := compute(otherToken)")
	}
}

func TestSelectionHighlightClampsToLineTextWidth(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(100, 20)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 100, 20
	patch := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,3 +1,3 @@
 short
 
 longer line here
`)
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	if len(app.codeRows) < 3 {
		t.Fatalf("expected 3 codeRows, got %d", len(app.codeRows))
	}
	rShort, rEmpty, rLong := app.codeRows[0], app.codeRows[1], app.codeRows[2]
	// Select from start of "short" down to far right edge of "longer line here".
	app.sel = textSelection{
		active:  true,
		side:    selSideUnified,
		anchorY: rShort.y,
		anchorX: rShort.startX,
		headY:   rLong.y,
		headX:   rLong.endX - 1,
	}
	app.render()

	// Text cells of "short" are highlighted, cells past "short" are NOT.
	_, _, inSt, _ := sim.GetContent(rShort.startX+2, rShort.y)
	if _, bg, _ := inSt.Decompose(); bg != app.theme.SidebarSel {
		t.Fatalf("expected 'short' text cell highlighted with SidebarSel, got %v", bg)
	}
	_, _, pastSt, _ := sim.GetContent(rShort.startX+len("short")+2, rShort.y)
	if _, bg, _ := pastSt.Decompose(); bg == app.theme.SidebarSel {
		t.Fatalf("expected empty space past 'short' NOT highlighted with SidebarSel")
	}
	// Empty line has zero highlighted cells.
	for x := rEmpty.startX; x < rEmpty.endX; x++ {
		_, _, st, _ := sim.GetContent(x, rEmpty.y)
		if _, bg, _ := st.Decompose(); bg == app.theme.SidebarSel {
			t.Fatalf("expected empty row unhighlighted, found SidebarSel at x=%d", x)
		}
	}
}

func TestSelectionTracksDiffScroll(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(100, 20)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 100, 20
	patch := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,24 +1,24 @@
 line1
 line2
 line3
 line4
 line5
 line6
 line7
 line8
 line9
 line10
 line11
 line12
 line13
 line14
 line15
 line16
 line17
 line18
 line19
 line20
 line21
 line22
 line23
 line24
`)
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	// Select "line4" at scrollY=0.
	r4 := app.codeRows[3]
	app.sel = textSelection{
		active:      true,
		side:        selSideUnified,
		anchorY:     r4.y,
		anchorX:     r4.startX,
		headY:       r4.y,
		headX:       r4.startX + 4,
		lastScrollY: 0,
	}
	app.scrollY = 2
	app.render()
	if app.sel.anchorY != r4.y-2 || app.sel.headY != r4.y-2 {
		t.Fatalf("expected selection Y shifted by -2 to %d, got anchorY=%d headY=%d", r4.y-2, app.sel.anchorY, app.sel.headY)
	}
}

func TestDoubleClickSignSelectsEntireBlock(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(100, 24)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 100, 24
	patch := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,4 +1,5 @@
 ctx1
-del1
-del2
+add1
+add2
+add3
 ctx2
`)
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 3, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	// Double-click '+' on add2 selects add1..add3.
	add2 := app.codeRows[4]
	signX := add2.startX - 2
	app.handleMouse(tcell.NewEventMouse(signX, add2.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(signX, add2.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedText(); got != "add1\nadd2\nadd3" {
		t.Fatalf("double-click '+' selected %q, want %q", got, "add1\nadd2\nadd3")
	}

	// Double-click '-' on del1 selects del1..del2.
	del1 := app.codeRows[1]
	dSignX := del1.startX - 2
	app.handleMouse(tcell.NewEventMouse(dSignX, del1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(dSignX, del1.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedText(); got != "del1\ndel2" {
		t.Fatalf("double-click '-' selected %q, want %q", got, "del1\ndel2")
	}
}

func TestLineNumberClickAndRangeSelection(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(100, 24)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 100, 24
	patch := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,4 +1,4 @@
 line1
 line2
 line3
 line4
`)
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	r2, r4 := app.codeRows[1], app.codeRows[3]
	numX := r2.startX - 4
	app.handleMouse(tcell.NewEventMouse(numX, r2.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedText(); got != "line2" {
		t.Fatalf("single line-num click selected %q, want %q", got, "line2")
	}
	// Shift+Click line 4 number selects line2..line4.
	app.handleMouse(tcell.NewEventMouse(numX, r4.y, tcell.Button1, tcell.ModShift))
	if got := app.selectedText(); got != "line2\nline3\nline4" {
		t.Fatalf("Shift+Click line-num range selected %q, want %q", got, "line2\nline3\nline4")
	}
	if got := app.selectedLocationLabel(); got != "a.go:2-4" {
		t.Fatalf("expected location label a.go:2-4, got %q", got)
	}
	// Pivoting Shift+Click back to line 3 selects line2..line3 around anchor line 2.
	r3 := app.codeRows[2]
	app.handleMouse(tcell.NewEventMouse(numX, r3.y, tcell.Button1, tcell.ModShift))
	if got := app.selectedText(); got != "line2\nline3" {
		t.Fatalf("pivot Shift+Click line 3 selected %q, want %q", got, "line2\nline3")
	}
	// Pivoting Shift+Click above anchor to line 1 selects line1..line2.
	r1 := app.codeRows[0]
	app.handleMouse(tcell.NewEventMouse(numX, r1.y, tcell.Button1, tcell.ModShift))
	if got := app.selectedText(); got != "line1\nline2" {
		t.Fatalf("reverse Shift+Click line 1 selected %q, want %q", got, "line1\nline2")
	}
	// Ctrl+Click also extends identically (for terminals that intercept Shift+Click).
	app.handleMouse(tcell.NewEventMouse(numX, r4.y, tcell.Button1, tcell.ModCtrl))
	if got := app.selectedText(); got != "line2\nline3\nline4" {
		t.Fatalf("Ctrl+Click line-num range selected %q, want %q", got, "line2\nline3\nline4")
	}
}

func TestLineNumberShiftClickAcrossScroll(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 12)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 100, 12

	var pb strings.Builder
	pb.WriteString("diff --git a/big.go b/big.go\n--- a/big.go\n+++ b/big.go\n@@ -1,25 +1,25 @@\n")
	for i := 1; i <= 25; i++ {
		pb.WriteString(" line" + strings.Repeat("x", 0) + string(rune('a'+(i-1)%26)) + "\n")
	}
	e := changeset.FileEntry{Index: 0, Path: "big.go", Status: changeset.StatusModified}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(pb.String()), e))
	app.render()

	// Click line 2 while at the top.
	r2 := app.codeRows[1]
	numX := r2.startX - 4
	app.handleMouse(tcell.NewEventMouse(numX, r2.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedLocationLabel(); got != "big.go:2" {
		t.Fatalf("expected big.go:2 after single click, got %q", got)
	}

	// Scroll down so line 2 is completely off-screen, then Shift+Click the last visible line.
	app.scrollY = 12
	app.render()
	target := app.codeRows[len(app.codeRows)-1]
	app.handleMouse(tcell.NewEventMouse(target.startX-4, target.y, tcell.Button1, tcell.ModShift))
	wantCount := target.lineNum - 2 + 1
	gotLines := strings.Split(app.selectedText(), "\n")
	if len(gotLines) != wantCount {
		t.Fatalf("expected %d lines (2..%d) across scroll, got %d (%q)", wantCount, target.lineNum, len(gotLines), app.selectedLocationLabel())
	}
}

func TestDoubleClickSignIncludesOffscreenLinesAndClearsOnASTToggle(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(100, 14) // small viewport so the + block extends off-screen below
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 100, 14
	var patchBuf strings.Builder
	patchBuf.WriteString("diff --git a/big.go b/big.go\n--- a/big.go\n+++ b/big.go\n@@ -1,1 +1,20 @@\n ctx\n")
	for i := 1; i <= 19; i++ {
		patchBuf.WriteString("+add" + string(rune('A'+i-1)) + "\n")
	}
	e := changeset.FileEntry{Index: 0, Path: "big.go", Status: changeset.StatusModified, Added: 19}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patchBuf.String()), e))
	app.render()

	// Double-click '+' on the first added line (addA).
	addA := app.codeRows[1]
	signX := addA.startX - 2
	app.handleMouse(tcell.NewEventMouse(signX, addA.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(signX, addA.y, tcell.Button1, tcell.ModNone))
	got := app.selectedText()
	if strings.Count(got, "\n")+1 != 19 {
		t.Fatalf("expected all 19 added lines (including off-screen), got %d lines:\n%s", strings.Count(got, "\n")+1, got)
	}
	if loc := app.selectedLocationLabel(); loc != "big.go:2-20" {
		t.Fatalf("expected full off-screen location label 'big.go:2-20', got %q", loc)
	}

	// Toggling AST mode clears selection so stale bounds never carry over.
	app.toggleStructural()
	if app.sel.active {
		t.Fatal("expected toggleStructural() to clear active selection")
	}
}

func TestWordDragLineDragAndFullLineTripleClick(t *testing.T) {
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

	longLine := "alpha beta_value " + strings.Repeat("segment_", 12) + "END_TAIL"
	secondLine := "gamma delta_value final_token"
	patch := "diff --git a/w.go b/w.go\n" +
		"--- a/w.go\n+++ b/w.go\n" +
		"@@ -1,2 +1,2 @@\n" +
		" " + longLine + "\n" +
		" " + secondLine + "\n"
	e := changeset.FileEntry{Index: 0, Path: "w.go", Status: changeset.StatusModified}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patch), e))
	app.render()

	if len(app.codeRows) < 2 {
		t.Fatalf("expected 2 codeRows, got %d", len(app.codeRows))
	}
	r0, r1 := app.codeRows[0], app.codeRows[1]

	// 1. Double-click "alpha" and drag right partway into "beta_value" -> snaps to full words.
	app.handleMouse(tcell.NewEventMouse(r0.startX+1, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+1, r0.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+1, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+8, r0.y, tcell.Button1, tcell.ModNone)) // inside "beta_value"
	if got := app.selectedText(); got != "alpha beta_value" {
		t.Fatalf("word-drag right selectedText() = %q, want %q", got, "alpha beta_value")
	}
	app.handleMouse(tcell.NewEventMouse(r0.startX+8, r0.y, tcell.ButtonNone, tcell.ModNone))

	// 2. Double-click "delta_value" and drag left partway into "gamma" -> snaps backward to full words.
	app.sel = textSelection{}
	app.handleMouse(tcell.NewEventMouse(r1.startX+8, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+8, r1.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+8, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+2, r1.y, tcell.Button1, tcell.ModNone)) // inside "gamma"
	if got := app.selectedText(); got != "gamma delta_value" {
		t.Fatalf("word-drag left selectedText() = %q, want %q", got, "gamma delta_value")
	}
	app.handleMouse(tcell.NewEventMouse(r1.startX+2, r1.y, tcell.ButtonNone, tcell.ModNone))

	// 3. Triple-click line 0 wider than viewport -> captures entire off-screen line including END_TAIL.
	app.sel = textSelection{}
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedText(); got != longLine {
		t.Fatalf("triple-click full line = %q, want %q", got, longLine)
	}

	// 4. Holding after triple-click and dragging down partway onto line 1 selects BOTH full lines.
	app.handleMouse(tcell.NewEventMouse(r1.startX+2, r1.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedText(); got != longLine+"\n"+secondLine {
		t.Fatalf("triple-click line-drag down = %q, want %q", got, longLine+"\n"+secondLine)
	}
	app.handleMouse(tcell.NewEventMouse(r1.startX+2, r1.y, tcell.ButtonNone, tcell.ModNone))

	// 5. Triple-click line 1 and drag up partway onto line 0 selects BOTH full lines.
	app.sel = textSelection{}
	app.handleMouse(tcell.NewEventMouse(r1.startX+3, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+3, r1.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+3, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+3, r1.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r1.startX+3, r1.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+3, r0.y, tcell.Button1, tcell.ModNone))
	if got := app.selectedText(); got != longLine+"\n"+secondLine {
		t.Fatalf("triple-click line-drag up = %q, want %q", got, longLine+"\n"+secondLine)
	}
}

func TestWordDragScrollAndOneCharRoundTrip(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 10)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = 80, 10

	var body strings.Builder
	body.WriteString("diff --git a/s.go b/s.go\n--- a/s.go\n+++ b/s.go\n@@ -1,12 +1,12 @@\n")
	body.WriteString(" x foo bar\n")
	for i := 2; i <= 12; i++ {
		body.WriteString(" line\n")
	}
	e := changeset.FileEntry{Index: 0, Path: "s.go", Status: changeset.StatusModified}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(body.String()), e))
	app.render()

	r0 := app.codeRows[0]
	// 1. Double-click 1-char word "x", drag right to "foo", drag back to "x", release -> keeps "x".
	app.handleMouse(tcell.NewEventMouse(r0.startX, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX, r0.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+3, r0.y, tcell.Button1, tcell.ModNone)) // "foo"
	app.handleMouse(tcell.NewEventMouse(r0.startX, r0.y, tcell.Button1, tcell.ModNone))   // back to "x"
	app.handleMouse(tcell.NewEventMouse(r0.startX, r0.y, tcell.ButtonNone, tcell.ModNone))
	if got := app.selectedText(); got != "x" {
		t.Fatalf("1-char word round-trip selectedText() = %q, want %q", got, "x")
	}

	// 2. Non-code row move during word-drag does not corrupt headX/headY.
	app.sel = textSelection{}
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	beforeHeadY, beforeHeadX := app.sel.headY, app.sel.headX
	app.handleMouse(tcell.NewEventMouse(2, 0, tcell.Button1, tcell.ModNone)) // menu bar (not a code row)
	if app.sel.headY != beforeHeadY || app.sel.headX != beforeHeadX {
		t.Fatalf("expected non-code row ignored during word-drag, got head=(%d,%d) want (%d,%d)",
			app.sel.headY, app.sel.headX, beforeHeadY, beforeHeadX)
	}
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.ButtonNone, tcell.ModNone))

	// 3. Scrolling shifts wordAnchorY alongside anchorY and headY.
	app.sel = textSelection{}
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(r0.startX+2, r0.y, tcell.Button1, tcell.ModNone))
	origWordY := app.sel.wordAnchorY
	app.scrollY = 1
	app.render()
	if app.sel.wordAnchorY != origWordY-1 {
		t.Fatalf("expected wordAnchorY shifted from %d to %d after scrollY=1, got %d", origWordY, origWordY-1, app.sel.wordAnchorY)
	}
}
