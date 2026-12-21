package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestSelectionExpandsTabsAndWideRunesAccurately(t *testing.T) {
	app := New(changeset.Options{
		Mode:     changeset.ModeUnified,
		TabWidth: 4,
		Theme:    "github-dark-default",
	})
	app.width, app.height = 80, 20
	// Two leading tabs expand to 8 columns; "int " is 4 cols; "値" is 2 cols; " = 42;" is 6 cols => cols 8..20.
	app.recordCodeRow(5, 10, 40, selSideUnified, "\t\tint 値 = 42;", 0)
	app.sel = textSelection{
		active:  true,
		side:    selSideUnified,
		anchorY: 5,
		anchorX: 10 + 8,
		headY:   5,
		headX:   10 + 19,
	}
	if got := app.selectedText(); got != "int 値 = 42;" {
		t.Fatalf("selectedText() with tabs + CJK = %q, want %q", got, "int 値 = 42;")
	}
}

func TestFastScreenWideGlyphOverwriteURLClearAndDiffSGR(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(20, 4)

	var out bytes.Buffer
	fs := newFastScreen(sim, &out)
	fs.useRaw = true

	stBase := tcell.StyleDefault.Background(tcell.NewRGBColor(10, 20, 30)).Foreground(tcell.NewRGBColor(255, 0, 0))
	stNextFG := tcell.StyleDefault.Background(tcell.NewRGBColor(10, 20, 30)).Foreground(tcell.NewRGBColor(0, 255, 0))

	// 1. Partial overwrite of right half of wide CJK rune must clear left half to ' '.
	fs.SetContent(2, 0, '漢', nil, stBase)
	fs.SetContent(3, 0, 'X', nil, stBase)
	ch2, _, _, w2 := fs.GetContent(2, 0)
	ch3, _, _, w3 := fs.GetContent(3, 0)
	if ch2 != ' ' || w2 != 1 || ch3 != 'X' || w3 != 1 {
		t.Fatalf("partial wide overwrite corrupted neighbor: cell2=(%q,w=%d) cell3=(%q,w=%d)", ch2, w2, ch3, w3)
	}

	// 2. Wide glyph at right edge x == w-1 must not place width=2 that wraps terminal lines.
	fs.SetContent(19, 0, '漢', nil, stBase)
	_, _, _, w19 := fs.GetContent(19, 0)
	if w19 > 1 {
		t.Fatalf("wide glyph at right edge x=19 had width=%d, want <=1", w19)
	}

	// 3. Fill() must clear stale OSC 8 URLs from backURLs.
	fs.setActiveURL("https://example.com")
	fs.PutStrStyled(0, 1, "link", stBase)
	fs.setActiveURL("")
	fs.Fill(' ', stBase)
	if len(fs.backURLs) != 0 {
		t.Fatalf("expected Fill to clear backURLs, got %d entries", len(fs.backURLs))
	}

	// 4. Differential SGR: changing only FG on same BG/attr must emit compact \x1b[38;2;0;255;0m.
	fs.SetContent(0, 2, 'A', nil, stBase)
	fs.SetContent(1, 2, 'B', nil, stNextFG)
	out.Reset()
	fs.Show()
	ansi := out.String()
	if !strings.Contains(ansi, "\x1b[38;2;0;255;0mB") {
		t.Fatalf("expected differential FG-only SGR before 'B', got ANSI: %q", ansi)
	}
}

func TestSoftWrapScrollAgentNotesToggleUnicodeFoldAndGoImportComment(t *testing.T) {
	// 1. Unicode case-fold where ToLower changes byte length ('Ⱥ' 2 bytes -> 'ⱥ' 3 bytes).
	line := "ȺbC Target"
	spans := findAllCaseInsensitive(line, "target")
	if len(spans) != 1 || line[spans[0].Start:spans[0].End] != "Target" {
		t.Fatalf("findAllCaseInsensitive byte drift on 'Ⱥ': spans=%+v", spans)
	}

	// 2. Go import block with trailing comment on closing ') // stdlib' must not eat subsequent code changes.
	e := changeset.FileEntry{Path: "main.go", Status: changeset.StatusModified}
	raw := diff.ParseSingleFile([]byte(`diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1,5 +1,7 @@
 package main
 import (
 	"fmt"
+	"os"
 ) // stdlib
+func KeepMe() {}
`), e)
	filtered, hidden := hideGoImportsInFileDiff(&raw)
	if hidden != 1 || len(filtered.Hunks) != 1 {
		t.Fatalf("expected 1 hidden Go import line and 1 remaining code hunk, got hidden=%d hunks=%d", hidden, len(filtered.Hunks))
	}
	foundKeep := false
	for _, ln := range filtered.Hunks[0].Lines {
		if strings.Contains(ln.Text, `"os"`) {
			t.Fatalf("expected added import line hidden: %+v", filtered.Hunks[0].Lines)
		}
		if strings.Contains(ln.Text, "func KeepMe()") {
			foundKeep = true
		}
	}
	if !foundKeep {
		t.Fatalf("hideGoImportsInFileDiff swallowed code after `) // stdlib`: %+v", filtered.Hunks[0].Lines)
	}

	// 3. NoAgentNotes=true hides agent notes while keeping user notes, and Wrap=true allows scrolling past totalRows-bodyH.
	app := New(changeset.Options{
		Mode:         changeset.ModeUnified,
		Wrap:         true,
		NoAgentNotes: true,
		LineNumbers:  true,
		HunkHeaders:  true,
		TabWidth:     4,
		Theme:        "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 20)
	app.screen = sim
	app.width, app.height = 80, 20

	app.applyEntries([]changeset.FileEntry{e})
	longPatch := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,2 +1,3 @@\n package main\n+" + strings.Repeat("long_wrapped_token_", 30) + "\n+var BottomSentinel = 1\n"
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(longPatch), e))
	app.notes = []changeset.Note{
		{FilePath: "main.go", Line: 2, Side: "new", Summary: "AGENT_SECRET_NOTE", Kind: "agent"},
		{FilePath: "main.go", Line: 2, Side: "new", Summary: "USER_VISIBLE_NOTE", Kind: "user"},
	}
	if got := app.notesForLine("main.go", "new", 2); len(got) != 1 || got[0].Summary != "USER_VISIBLE_NOTE" {
		t.Fatalf("expected AgentNotes=false to filter agent note and keep user note, got %+v", got)
	}

	app.scrollY = 3
	app.clampScroll(app.bodyH())
	if app.scrollY != 3 {
		t.Fatalf("expected Wrap=true clampScroll to allow scrolling within wrapped file, got scrollY=%d", app.scrollY)
	}
}

func TestHelpBlocksMouseSidebarHideClearsFocusAndShowHeaderOffsets(t *testing.T) {
	app := New(changeset.Options{
		Source:      changeset.SourceShow,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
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
	app.commitMeta = &git.CommitMeta{
		Hash:    "0123456789abcdef0123456789abcdef01234567",
		Short:   "0123456",
		Author:  "Ada",
		Subject: "feat: subject",
		Body:    "line1\nline2\nline3",
	}

	e := changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified, Added: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,3 @@\n package a\n // ctx\n+var NeedleMatch = 99\n"), e))

	// 1. Help overlay blocks wheel scroll behind it.
	app.scrollY = 0
	app.showHelp = true
	app.handleMouse(tcell.NewEventMouse(40, 10, tcell.WheelDown, tcell.ModNone))
	if app.scrollY != 0 {
		t.Fatalf("expected showHelp to block wheel scroll, got scrollY=%d", app.scrollY)
	}

	// 2. Hiding sidebar clears focusSidebar so keyboard navigation isn't trapped.
	app.showHelp = false
	app.focusSidebar = true
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 's', tcell.ModNone))
	if app.showSidebar || app.focusSidebar {
		t.Fatalf("expected 's' hiding sidebar to clear focusSidebar, got show=%v focus=%v", app.showSidebar, app.focusSidebar)
	}

	// 3. jumpSearch in SourceShow adds streamCommitHeaderHeight() so it lands on the matched line.
	hdrH := app.streamCommitHeaderHeight()
	if hdrH <= 0 {
		t.Fatalf("expected positive streamCommitHeaderHeight in SourceShow, got %d", hdrH)
	}
	app.scrollY = 0
	app.searchQuery = "NeedleMatch"
	app.jumpSearch(1)
	if app.scrollY < hdrH+2 {
		t.Fatalf("expected jumpSearch to include streamCommitHeaderHeight (%d), got scrollY=%d", hdrH, app.scrollY)
	}
}
