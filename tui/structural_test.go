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

func TestStructuralASTModeToggleAndRendering(t *testing.T) {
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
	sim.SetSize(110, 20)
	app.screen = sim
	app.width, app.height = 110, 20

	eFmt := changeset.FileEntry{Index: 0, Path: "fmt.go", Status: changeset.StatusModified, Added: 2, Deleted: 2}
	eSem := changeset.FileEntry{Index: 1, Path: "sem.go", Status: changeset.StatusModified, Added: 3, Deleted: 2}
	app.applyEntries([]changeset.FileEntry{eFmt, eSem})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/fmt.go b/fmt.go\n--- a/fmt.go\n+++ b/fmt.go\n@@ -1,1 +1,1 @@\n-func A(){return 1}\n+func A() { return 1 }\n"), eFmt))
	app.onPatchLoaded(1, diff.ParseSingleFile([]byte("diff --git a/sem.go b/sem.go\n--- a/sem.go\n+++ b/sem.go\n@@ -1,1 +1,1 @@\n-func Old(a int) int { return a }\n+func New(a int) int { return a }\n"), eSem))

	// Toggle AST structural mode on via 'a'.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))
	if !app.opts.Structural {
		t.Fatalf("expected 'a' to enable Structural AST mode")
	}
	prefs := config.LoadPreferencesFrom(filepath.Join(config.UserStateDir(), "gdiff", "preferences.json"))
	if prefs.Structural == nil || !*prefs.Structural {
		t.Fatalf("expected Structural persisted true, got %+v", prefs.Structural)
	}

	// Inject structural results computed by the pure-Go AST engine.
	fdFmt, ok := diff.BuildStructuralFileDiff(eFmt, []byte("package p\nfunc A(){return 1}\n"), []byte("package p\nfunc A() { return 1 }\n"))
	if !ok {
		t.Fatal("expected Go structural diff for fmt.go")
	}
	fdSem, ok := diff.BuildStructuralFileDiff(eSem, []byte("package p\nfunc Old(a int) int { return a }\n"), []byte("package p\nfunc New(a int) int { return a }\n"))
	if !ok {
		t.Fatal("expected Go structural diff for sem.go")
	}
	app.onStructuralLoaded(0, fdFmt, true)
	app.onStructuralLoaded(1, fdSem, true)

	app.render()
	frame := readSimScreen(sim, 110, 20)
	if !strings.Contains(frame, "AST") {
		t.Fatalf("expected 'AST' footer badge, got:\n%s", frame)
	}
	if !strings.Contains(frame, "no structural AST changes") {
		t.Fatalf("expected zero-AST-change banner for fmt.go, got:\n%s", frame)
	}
	if !strings.Contains(frame, "⇄ renamed func Old → New") {
		t.Fatalf("expected semantic rename header for sem.go, got:\n%s", frame)
	}

	// Toggle back off with 'a' -> raw line diff returns cleanly.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))
	app.render()
	raw := readSimScreen(sim, 110, 20)
	if strings.Contains(raw, "no structural AST changes") {
		t.Fatalf("expected raw diff restored after disabling AST mode, got:\n%s", raw)
	}
}

func TestASTSuppressedSkipsWordDiffAndShowsFallbackBadge(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
		Structural:  true,
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(110, 20)
	app.screen = sim
	app.width, app.height = 110, 20

	// 1. ASTSuppressed must prevent fallback to ComputeWordDiff in both unified and split modes.
	slot := &fileSlot{entry: changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified}}
	lines := []changeset.DiffLine{
		{Kind: changeset.LineDelete, OldNum: 1, Text: "foo_bar = 1 + alpha_value", ASTSuppressed: true},
		{Kind: changeset.LineAdd, NewNum: 1, Text: "foo_bar = 2 + alpha_value", ASTSuppressed: true},
	}
	if spans := slot.getUnifiedWordDiff(0, 0, lines, false, paletteFromTheme(app.theme)); len(spans) != 0 {
		t.Fatalf("expected unified ASTSuppressed line to skip ComputeWordDiff, got %+v", spans)
	}
	row := changeset.SplitRow{
		HasOld: true, OldKind: changeset.LineDelete, OldNum: 1, OldText: lines[0].Text, OldASTSuppressed: true,
		HasNew: true, NewKind: changeset.LineAdd, NewNum: 1, NewText: lines[1].Text, NewASTSuppressed: true,
		Paired: true,
	}
	wp := slot.getWordDiff(0, 0, row, lines, false, paletteFromTheme(app.theme))
	if len(wp.oldSpans) != 0 || len(wp.newSpans) != 0 {
		t.Fatalf("expected split ASTSuppressed row to skip ComputeWordDiff, got %+v", wp)
	}
	// Non-empty OldASTSpans takes precedence over ComputeWordDiff without overwriting.
	astSpan := []changeset.Span{{Start: 10, End: 11}}
	rowWithAST := changeset.SplitRow{
		HasOld: true, OldKind: changeset.LineDelete, OldNum: 1, OldText: lines[0].Text, OldASTSpans: astSpan,
		HasNew: true, NewKind: changeset.LineAdd, NewNum: 1, NewText: lines[1].Text,
		Paired: true,
	}
	wpAST := slot.getWordDiff(0, 1, rowWithAST, lines, false, paletteFromTheme(app.theme))
	if len(wpAST.oldSpans) != 1 || wpAST.oldSpans[0] != astSpan[0] || len(wpAST.newSpans) != 0 {
		t.Fatalf("expected exact AST spans preserved in split row, got %+v", wpAST)
	}
	// Single-side suppression still skips ComputeWordDiff fallback.
	rowOneSup := changeset.SplitRow{
		HasOld: true, OldKind: changeset.LineDelete, OldNum: 1, OldText: lines[0].Text, OldASTSuppressed: true,
		HasNew: true, NewKind: changeset.LineAdd, NewNum: 1, NewText: lines[1].Text,
		Paired: true,
	}
	wpOne := slot.getWordDiff(0, 2, rowOneSup, lines, false, paletteFromTheme(app.theme))
	if len(wpOne.oldSpans) != 0 || len(wpOne.newSpans) != 0 {
		t.Fatalf("expected single-side suppressed row to skip ComputeWordDiff, got %+v", wpOne)
	}

	// 2. When Structural is on and a supported file fell back (ready=true, diff=nil), show a 'line' badge.
	e := changeset.FileEntry{Index: 0, Path: "fallback.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/fallback.go b/fallback.go\n--- a/fallback.go\n+++ b/fallback.go\n@@ -1,1 +1,1 @@\n-var a = 1\n+var a = 2\n"), e))
	app.onStructuralLoaded(0, changeset.FileDiff{}, false)
	app.render()
	rowHeader := readSimRow(sim, topBodyY, 110)
	if !strings.Contains(rowHeader, "line") {
		t.Fatalf("expected per-file 'line' fallback badge when AST diff fails/falls back, got %q", rowHeader)
	}
}

func TestHunkUnifiedLexStateKeepsOldAndNewSeparateAcrossContext(t *testing.T) {
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	hk := &changeset.Hunk{
		Lines: []changeset.DiffLine{
			{Kind: changeset.LineDelete, OldNum: 1, Text: "/* deleted opener"},
			{Kind: changeset.LineContext, OldNum: 2, NewNum: 1, Text: "x := 1"},
			{Kind: changeset.LineAdd, NewNum: 2, Text: "y := 2"},
		},
	}
	if got := app.hunkUnifiedLexState("a.go", hk, 2); got != 0 {
		t.Fatalf("expected deleted '/*' not to poison '+' line after context line, got state=%d", got)
	}
}

func TestHunkUnifiedLexStateShellHeredocAndElixir(t *testing.T) {
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	hk := &changeset.Hunk{
		Lines: []changeset.DiffLine{
			{Kind: changeset.LineAdd, NewNum: 1, Text: "cat <<'C'"},
			{Kind: changeset.LineAdd, NewNum: 2, Text: "#include <stdbool.h>"},
			{Kind: changeset.LineAdd, NewNum: 3, Text: "struct xe_exec_queue {"},
			{Kind: changeset.LineAdd, NewNum: 4, Text: "C"},
		},
	}
	stInc := app.hunkUnifiedLexState("verify.sh", hk, 1)
	if stInc == 0 {
		t.Fatal("expected verify.sh heredoc opener to advance LexState for #include line")
	}
	sp, _ := app.hl.LineState("verify.sh", hk.Lines[1].Text, stInc)
	if len(sp) == 0 || sp[0].Italic {
		t.Fatalf("expected #include inside verify.sh <<'C' highlighted as C, not italic shell comment: %+v", sp)
	}
	if stAfter := app.hunkUnifiedLexState("verify.sh", hk, 4); stAfter != 0 {
		t.Fatalf("expected closing 'C' to reset state to 0, got %d", stAfter)
	}
}
