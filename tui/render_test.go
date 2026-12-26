package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

func TestRenderSplitAndAnchorStability(t *testing.T) {
	opts := changeset.Options{
		Mode:        changeset.ModeSplit,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
		Label:       "origin/main",
	}
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(160, 30)
	app.screen = sim
	app.width, app.height = 160, 30

	entries := []changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 2, Deleted: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusAdded, Added: 3, Deleted: 0},
	}
	app.applyEntries(entries)

	// Scroll to file b.go before file a.go loads.
	app.scrollY = app.layout.offsets[1]
	beforeBOffset := app.scrollY

	// Load file a.go with MORE rows than estimated.
	patchA := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,4 +1,10 @@
 package main
 
-var x = 1
+var x = 2
+var y = 3
+var z = 4
+var a = 5
+var b = 6
+var c = 7
+var d = 8
`)
	fdA := diff.ParseSingleFile(patchA, entries[0])
	app.onPatchLoaded(0, fdA)

	// scrollY should shift by the delta so b.go stays anchored at the top!
	if app.scrollY != app.layout.offsets[1] || app.scrollY == beforeBOffset {
		t.Fatalf("expected scroll anchor to stay on b.go (offset=%d), got scrollY=%d (was %d)",
			app.layout.offsets[1], app.scrollY, beforeBOffset)
	}

	// Render frame and verify content appears.
	app.scrollY = 0
	app.render()
	screenText := readSimScreen(sim, 160, 30)
	if !strings.Contains(screenText, "View") || !strings.Contains(screenText, "Navigate") || !strings.Contains(screenText, " ? ") {
		t.Fatalf("expected menu bar in header, got:\n%s", screenText)
	}
	if !strings.Contains(screenText, "a.go") || !strings.Contains(screenText, "b.go") {
		t.Fatalf("expected file names in sidebar/header")
	}
	if !strings.Contains(screenText, "var x = 2") {
		t.Fatalf("expected diff line content on screen")
	}

	// Verify command palette renders cleanly.
	app.showPalette = true
	app.paletteBuf = "tokyo"
	app.render()
	palText := readSimScreen(sim, 160, 30)
	if !strings.Contains(palText, "Command Palette") || !strings.Contains(palText, "tokyo-night") {
		t.Fatalf("expected command palette with tokyo-night, got:\n%s", palText)
	}
	app.showPalette = false

	// Verify dropdown menu renders cleanly.
	app.activeMenu = menuView
	app.render()
	menuText := readSimScreen(sim, 160, 30)
	if !strings.Contains(menuText, "Split view") || !strings.Contains(menuText, "Soft-wrap") {
		t.Fatalf("expected View dropdown items, got:\n%s", menuText)
	}
	app.activeMenu = menuNone

	// Verify inline note card + STML + UTF-16 highlight rendering.
	app.opts.Experimental = true
	app.notes = []changeset.Note{{
		FilePath: "a.go",
		Summary:  "Check variable rename",
		Markup:   `<box title="Review"><badge tone="ok">OK</badge></box>`,
		Kind:     "agent",
	}}
	app.highlights = []session.Highlight{{
		FilePath: "a.go", Side: "new", Line: 3, Start: 4, End: 5, Tone: "warning",
	}}
	app.render()
	noted := readSimScreen(sim, 160, 30)
	if !strings.Contains(noted, "╭") || !strings.Contains(noted, "Review") || !strings.Contains(noted, "[OK]") {
		t.Fatalf("expected rounded STML note card on screen, got:\n%s", noted)
	}
	bs, be, ok := utf16RangeToBytes("a😀b", 1, 3)
	if !ok || "a😀b"[bs:be] != "😀" {
		t.Fatalf("utf16 emoji conversion failed: ok=%v bs=%d be=%d", ok, bs, be)
	}
}

func readSimScreen(sim tcell.SimulationScreen, w, h int) string {
	var b strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, _, _, _ := sim.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestMultilineLexStateCacheAcrossHunksGapsAndRenderedMarkdownFences(t *testing.T) {
	hl := highlight.New("github-dark")
	pal := highlight.Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xe0, 0xaf, 0x68),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x8b, 0x94, 0x9e),
	}
	hl.SetPalette(pal)

	// 1. SQL $$...$$ multiline state cached across hunks and propagated across a connected expanded gap.
	hk0Lines := []changeset.DiffLine{
		{Kind: changeset.LineContext, OldNum: 2, NewNum: 2, Text: "CREATE FUNCTION f() RETURNS void AS $$"},
		{Kind: changeset.LineAdd, OldNum: 0, NewNum: 3, Text: "  PERFORM 1;"},
	}
	hk1Lines := []changeset.DiffLine{
		{Kind: changeset.LineContext, OldNum: 5, NewNum: 6, Text: "$$ LANGUAGE sql;"},
		{Kind: changeset.LineContext, OldNum: 6, NewNum: 7, Text: "SELECT 42;"},
	}
	slot := &fileSlot{
		entry: changeset.FileEntry{Path: "schema.sql", Status: changeset.StatusModified},
		diff: &changeset.FileDiff{
			Loaded: true,
			Hunks: []changeset.Hunk{
				{OldStart: 2, OldCount: 1, NewStart: 2, NewCount: 2, Lines: hk0Lines, SplitRows: diff.BuildSplitRows(hk0Lines)},
				{OldStart: 5, OldCount: 2, NewStart: 6, NewCount: 2, Lines: hk1Lines, SplitRows: diff.BuildSplitRows(hk1Lines)},
			},
		},
		expandedGaps: make(map[int]gapState),
	}

	// Inside hunk 0 line 1, unified & split state should be StateSQLDollarQuote.
	if got := slot.unifiedLexState(hl, "schema.sql", 0, 1); got != highlight.StateSQLDollarQuote {
		t.Fatalf("expected hunk 0 line 1 unified state StateSQLDollarQuote, got %v", got)
	}
	if _, newSt := slot.splitLexState(hl, "schema.sql", 0, 1); newSt != highlight.StateSQLDollarQuote {
		t.Fatalf("expected hunk 0 row 1 split newSt StateSQLDollarQuote, got %v", newSt)
	}
	// Before gap 1 (lines 4..5) is expanded, hunk 1 starts cleanly at StateNormal.
	if got := slot.unifiedLexState(hl, "schema.sql", 1, 0); got != highlight.StateNormal {
		t.Fatalf("expected unexpanded hunk 1 entry to start at StateNormal, got %v", got)
	}
	// Expand gap 1 completely (2 lines between NewStart+NewCount=4 and NewStart=6):
	// state must invalidate and carry StateSQLDollarQuote through gap lines 4 & 5 into hunk 1 line 0,
	// then close back to StateNormal on hunk 1 line 1!
	slot.expandedGaps[1] = gapState{topLines: []string{"  PERFORM 2;", "  PERFORM 3;"}}
	if _, gNew := slot.gapLexState(hl, "schema.sql", 1, 4); gNew != highlight.StateSQLDollarQuote {
		t.Fatalf("expected expanded gap line 4 in StateSQLDollarQuote, got %v", gNew)
	}
	if got := slot.unifiedLexState(hl, "schema.sql", 1, 0); got != highlight.StateSQLDollarQuote {
		t.Fatalf("expected connected hunk 1 line 0 to inherit StateSQLDollarQuote, got %v", got)
	}
	if got := slot.unifiedLexState(hl, "schema.sql", 1, 1); got != highlight.StateNormal {
		t.Fatalf("expected hunk 1 line 1 after '$$' closer to return StateNormal, got %v", got)
	}

	// 2. Rendered Markdown stream resolves full language names (```python, ```typescript) and carries multiline state.
	mdLines := renderMarkdownStream([]string{
		"````markdown",
		"```python",
		"````",
		"```python",
		`doc = """multi`,
		`end"""`,
		"def greet(x: int) -> str: return 'ok'",
		"```",
	}, pal, hl)
	if len(mdLines) != 8 {
		t.Fatalf("unexpected rendered MD line count: %d", len(mdLines))
	}
	// Line 1 ("```python" inside 4-backtick outer fence) must NOT close on 3 backticks; line 5 ("end\"\"\"") must highlight as String; line 6 ("def") as Keyword.
	if len(mdLines[5].spans) == 0 || mdLines[5].spans[0].FG != pal.String {
		t.Fatalf("expected multiline Python docstring continuation in rendered Markdown highlighted as String, got %+v", mdLines[5].spans)
	}
	foundPyDef := false
	for _, sp := range mdLines[6].spans {
		if mdLines[6].text[sp.Start:sp.End] == "def" && sp.FG == pal.Keyword {
			foundPyDef = true
		}
	}
	if !foundPyDef {
		t.Fatalf("expected ```python block in rendered Markdown to route to fast_lex Python and highlight 'def', got %+v", mdLines[6].spans)
	}
}
