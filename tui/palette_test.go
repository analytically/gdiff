package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

func TestAllThemesHave8DistinctReadableSyntaxSlots(t *testing.T) {
	// Verify GoLand / JetBrains theme IDs and aliases are not registered.
	for _, removed := range []string{"goland", "goland-dark", "goland-light", "darcula", "jetbrains", "jetbrains-dark", "jetbrains-light", "intellij", "intellij-light"} {
		if theme.IsBuiltIn(removed) {
			t.Fatalf("expected %q to not be registered as a built-in theme", removed)
		}
	}

	checkPalette8 := func(id string, th Theme, requireExplicitSpec bool) {
		t.Helper()
		if requireExplicitSpec {
			if _, ok := themeSyntaxSpecs[id]; !ok {
				t.Fatalf("theme %q is missing an explicit 8-slot syntaxSpec in themeSyntaxSpecs", id)
			}
		}
		p := paletteFromTheme(th)
		if p.Muted == p.Comment {
			t.Fatalf("theme %q pal.Muted (%v) must stay distinct from pal.Comment (%v)", id, p.Muted, p.Comment)
		}
		named := []struct {
			name string
			col  tcell.Color
		}{
			{"FG", p.FG},
			{"Keyword", p.Keyword},
			{"Type", p.Type},
			{"Func", p.Func},
			{"String", p.String},
			{"Number", p.Number},
			{"Warning", p.Warning},
			{"Comment", p.Comment},
		}
		for i, s := range named {
			r, _, _ := s.col.RGB()
			if r < 0 {
				t.Fatalf("theme %q slot %s is non-RGB (%v)", id, s.name, s.col)
			}
			minBG := 4.5
			if s.name == "Comment" {
				minBG = 2.5
			}
			if cr := wcagContrast(s.col, th.BG); cr < minBG {
				t.Fatalf("theme %q slot %s (%v) contrast %.2f < %.1f against BG (%v)", id, s.name, s.col, cr, minBG, th.BG)
			}
			if s.name != "Comment" {
				if cr := wcagContrast(s.col, th.AddBG); cr < 3.0 {
					t.Fatalf("theme %q slot %s (%v) contrast %.2f < 3.0 against AddBG (%v)", id, s.name, s.col, cr, th.AddBG)
				}
				if cr := wcagContrast(s.col, th.DelBG); cr < 3.0 {
					t.Fatalf("theme %q slot %s (%v) contrast %.2f < 3.0 against DelBG (%v)", id, s.name, s.col, cr, th.DelBG)
				}
			} else {
				// Softened comment word-diff pills (both Add and Delete) must meet >= 3.6 WCAG contrast across every theme.
				wdFG := th.HeaderFG
				if th.Light {
					wdFG = th.FG
				}
				for _, pair := range [][2]tcell.Color{{th.AddBG, th.AddStrongBG}, {th.DelBG, th.DelStrongBG}} {
					pillBG := mixRGB(pair[0], pair[1], 45)
					pillFG := ensureCommentContrast(mixRGB(s.col, wdFG, 25), pillBG, th.Light, 3.6)
					if cr := wcagContrast(pillFG, pillBG); cr < 3.6 {
						t.Fatalf("theme %q comment word-diff pill contrast %.2f < 3.6 (fg=%v bg=%v)", id, cr, pillFG, pillBG)
					}
				}
			}
			for j := 0; j < i; j++ {
				if s.col == named[j].col {
					t.Fatalf("theme %q slots %s and %s collided on %v", id, named[j].name, s.name, s.col)
				}
				if s.name != "Comment" && named[j].name != "Comment" {
					if d := rgbDist(s.col, named[j].col); d < 22 {
						t.Fatalf("theme %q slots %s (%v) and %s (%v) perceptual distance %.1f < 22",
							id, named[j].name, named[j].col, s.name, s.col, d)
					}
				}
			}
		}
	}

	for _, id := range theme.IDs() {
		if id == "mono" {
			if p := paletteFromTheme(theme.Resolve("mono")); p != (highlight.Palette{}) {
				t.Fatalf("expected mono palette to stay ColorDefault, got %+v", p)
			}
			continue
		}
		checkPalette8(id, theme.Resolve(id), id != theme.OmarchyThemeID)
	}

	// Switching live from a colored theme to "mono" must clear all RGB syntax colors.
	app := New(changeset.Options{Theme: "tokyo-night"})
	app.applyTheme("mono")
	for _, sp := range app.hl.Line("app.go", `func Run() string { return "ok" } // cmt`) {
		if r, _, _ := sp.FG.RGB(); r >= 0 && sp.FG != tcell.ColorDefault {
			t.Fatalf("expected mono theme switch to emit no RGB syntax colors, got %+v", sp)
		}
	}

	// Chroma fallback languages (.lua / .ex) must map functions, types, escapes, strings, numbers, keywords, FG, and comments to all 8 theme slots without emitting whitespace spans.
	vesperApp := New(changeset.Options{Theme: "vesper"})
	vPal := paletteFromTheme(vesperApp.theme)
	luaLine := `local function run() return "x\ny", 42, true end -- note`
	wantLua := map[string]tcell.Color{
		"local":   vPal.Keyword,
		"run":     vPal.Func,
		`"x`:      vPal.String,
		`\n`:      vPal.Warning,
		"42":      vPal.Number,
		"true":    vPal.Number,
		"-- note": vPal.Comment,
	}
	luaSpans := vesperApp.hl.Line("init.lua", luaLine)
	for _, sp := range luaSpans {
		if luaLine[sp.Start:sp.End] == " " {
			t.Fatalf("expected no whitespace-only Chroma spans, got %+v", sp)
		}
	}
	for tok, wantFG := range wantLua {
		found := false
		for _, sp := range luaSpans {
			if luaLine[sp.Start:sp.End] == tok && sp.FG == wantFG {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("vesper Chroma Lua remap: expected %q colored %v, got spans=%+v", tok, wantFG, luaSpans)
		}
	}
	exTypeLine := `defmodule Plug.Conn do`
	foundExType := false
	for _, sp := range vesperApp.hl.Line("lib/app.ex", exTypeLine) {
		if exTypeLine[sp.Start:sp.End] == "Plug.Conn" && sp.FG == vPal.Type {
			foundExType = true
		}
	}
	if !foundExType {
		t.Fatalf("vesper Chroma Elixir remap: expected Plug.Conn colored Type %v", vPal.Type)
	}

	darkOmarchy, ok := theme.ThemeFromOmarchyColors([]byte("background = \"#1a1b26\"\nforeground = \"#c0caf5\"\naccent = \"#7aa2f7\"\n"))
	if !ok {
		t.Fatal("failed to construct dark omarchy theme")
	}
	checkPalette8("omarchy-dark", darkOmarchy, false)

	lightOmarchy, ok := theme.ThemeFromOmarchyColors([]byte("mode = \"light\"\nbackground = \"#fafafa\"\nforeground = \"#24292f\"\naccent = \"#0969da\"\n"))
	if !ok {
		t.Fatal("failed to construct light omarchy theme")
	}
	checkPalette8("omarchy-light", lightOmarchy, false)
}

func TestHunkHeaderSyntaxContextCommentWordDiffAndGoConstants(t *testing.T) {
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
	sim.SetSize(130, 20)
	app.screen = sim
	app.width, app.height = 130, 20

	patch := []byte(
		"diff --git a/holding_test.go b/holding_test.go\n" +
			"--- a/holding_test.go\n" +
			"+++ b/holding_test.go\n" +
			"@@ -179,4 +179,4 @@\n" +
			"-// and the run before it for later ones.\n" +
			"+// and the run before it for later ones. RAP's hours to 21 were there.\n" +
			" func TestRunHolding(t *testing.T) {\n" +
			" \tmodel := 1\n" +
			"@@ -199,2 +199,3 @@ func TestRunHolding(t *testing.T) {\n" +
			" \t{ModelHRRR, 10},\n" +
			"+\t{ModelRAP, 13},\n",
	)
	e := changeset.FileEntry{Index: 0, Path: "holding_test.go", Status: changeset.StatusModified, Added: 2, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	pal := paletteFromTheme(app.theme)
	foundCommentWordDiff := false
	foundHunkSyntax := false
	foundModelRAP := false

	for y := 0; y < 20; y++ {
		row := readSimRow(sim, y, 130)
		runes := []rune(row)
		if strings.Contains(row, "RAP's hours") {
			col := runeSubIndex(runes, []rune("RAP"))
			if col >= 0 {
				_, _, st, _ := sim.GetContent(col, y)
				fg, bg, attr := st.Decompose()
				if fg == app.wordDiffFG() {
					t.Fatalf("expected comment word-diff FG softer than bright wordDiffFG (%v), got %v", app.wordDiffFG(), fg)
				}
				if bg == app.theme.AddBG || bg == app.theme.AddStrongBG {
					t.Fatalf("expected comment word-diff BG softened between AddBG (%v) and AddStrongBG (%v), got %v",
						app.theme.AddBG, app.theme.AddStrongBG, bg)
				}
				if attr&tcell.AttrItalic == 0 {
					t.Fatalf("expected comment word-diff to stay italic, attr=%v", attr)
				}
				if cr := wcagContrast(fg, bg); cr < 3.5 {
					t.Fatalf("expected comment word-diff contrast >= 3.5, got %.2f", cr)
				}
				foundCommentWordDiff = true
			}
		}
		if strings.Contains(row, "@@ -199,2 +199,3 @@ func TestRunHolding(t *testing.T)") {
			atCol := runeSubIndex(runes, []rune("@@ -199"))
			fnKWCol := runeSubIndex(runes, []rune("func TestRunHolding"))
			fnNameCol := runeSubIndex(runes, []rune("TestRunHolding"))
			tTypeCol := runeSubIndex(runes, []rune("T)"))
			if atCol >= 0 && fnKWCol >= 0 && fnNameCol >= 0 && tTypeCol >= 0 {
				_, _, atSt, _ := sim.GetContent(atCol, y)
				_, _, kwSt, _ := sim.GetContent(fnKWCol, y)
				_, _, fnSt, _ := sim.GetContent(fnNameCol, y)
				_, _, tpSt, _ := sim.GetContent(tTypeCol, y)
				atFG, _, _ := atSt.Decompose()
				kwFG, _, _ := kwSt.Decompose()
				fnFG, _, _ := fnSt.Decompose()
				tpFG, _, _ := tpSt.Decompose()
				if atFG != app.theme.Muted || kwFG != pal.Keyword || fnFG != pal.Func || tpFG != pal.Type {
					t.Fatalf("hunk header colors mismatch: @@=%v (want %v) func=%v (want %v) name=%v (want %v) T=%v (want %v)",
						atFG, app.theme.Muted, kwFG, pal.Keyword, fnFG, pal.Func, tpFG, pal.Type)
				}
				foundHunkSyntax = true
			}
		}
		if strings.Contains(row, "{ModelRAP, 13}") {
			cCol := runeSubIndex(runes, []rune("ModelRAP"))
			if cCol >= 0 {
				_, _, st, _ := sim.GetContent(cCol, y)
				fg, _, _ := st.Decompose()
				if fg != pal.Number {
					t.Fatalf("expected ModelRAP colored pal.Number (%v), got %v", pal.Number, fg)
				}
				foundModelRAP = true
			}
		}
	}
	if !foundCommentWordDiff || !foundHunkSyntax || !foundModelRAP {
		t.Fatalf("did not find all rendered targets (commentWD=%v hunkSyn=%v modelRAP=%v)",
			foundCommentWordDiff, foundHunkSyntax, foundModelRAP)
	}

	// Mixed unspanned code + trailing added comment ("+x := newVar // note") keeps code in full AddStrongBG
	// while splitting cleanly before the space preceding "//" so the space and comment share softened pill BG.
	trailPatch := []byte(
		"diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,1 @@\n" +
			"-\tlongerExistingPrefix := oldVar\n+\tlongerExistingPrefix := newVar // runs\n",
	)
	eGo := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{eGo})
	app.onPatchLoaded(0, diff.ParseSingleFile(trailPatch, eGo))
	app.render()
	checkedTrail := false
	for y := 0; y < 20; y++ {
		row := readSimRow(sim, y, 130)
		runes := []rune(row)
		if strings.Contains(row, "longerExistingPrefix := newVar // runs") {
			tyCol := runeSubIndex(runes, []rune("newVar"))
			slashCol := runeSubIndex(runes, []rune("// runs"))
			if tyCol >= 0 && slashCol > 0 {
				_, _, tySt, _ := sim.GetContent(tyCol, y)
				_, _, spSt, _ := sim.GetContent(slashCol-1, y)
				_, _, slSt, _ := sim.GetContent(slashCol, y)
				_, tyBG, _ := tySt.Decompose()
				_, spBG, _ := spSt.Decompose()
				_, slBG, _ := slSt.Decompose()
				if tyBG != app.theme.AddStrongBG {
					t.Fatalf("expected edited unspanned variable newVar to keep full AddStrongBG (%v), got %v", app.theme.AddStrongBG, tyBG)
				}
				if spBG == app.theme.AddStrongBG || spBG != slBG {
					t.Fatalf("expected space before trailing // comment to share softened comment pill BG (%v), got %v", slBG, spBG)
				}
				checkedTrail = true
			}
		}
	}
	if !checkedTrail {
		t.Fatal("failed to locate trailing // comment row")
	}

	tsxPatch := []byte(
		"diff --git a/view.tsx b/view.tsx\n--- a/view.tsx\n+++ b/view.tsx\n@@ -1,1 +1,1 @@\n" +
			"-return <div>old</div>\n+return <div><Button /></div>\n",
	)
	eTSX := changeset.FileEntry{Index: 0, Path: "view.tsx", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{eTSX})
	app.onPatchLoaded(0, diff.ParseSingleFile(tsxPatch, eTSX))
	app.render()
	checkedTSX := false
	for y := 0; y < 20; y++ {
		row := readSimRow(sim, y, 130)
		runes := []rune(row)
		if strings.Contains(row, "<Button />") {
			ltCol := runeSubIndex(runes, []rune("<Button />"))
			btnCol := runeSubIndex(runes, []rune("Button />"))
			if ltCol >= 0 && btnCol >= 0 {
				_, _, ltSt, _ := sim.GetContent(ltCol, y)
				_, _, btnSt, _ := sim.GetContent(btnCol, y)
				ltFG, ltBG, _ := ltSt.Decompose()
				_, btnBG, _ := btnSt.Decompose()
				if ltBG != app.theme.AddStrongBG || btnBG != app.theme.AddStrongBG || ltFG != app.wordDiffFG() {
					t.Fatalf("expected JSX <Button /> word-diff to keep full AddStrongBG/wordDiffFG (not mistaken for comment): lt=(%v,%v) btnBG=%v",
						ltFG, ltBG, btnBG)
				}
				checkedTSX = true
			}
		}
	}
	if !checkedTSX {
		t.Fatal("failed to locate JSX <Button /> row")
	}
}

func runeSubIndex(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
