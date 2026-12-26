package tui

import (
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/theme"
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
