package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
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
