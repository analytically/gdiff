package theme

import (
	"math"

	"github.com/gdamore/tcell/v2"
)

const (
	minReadableContrast = 4.5
	minDiffSignContrast = 3.0
	minEmphasisSep      = 30.0
)

func relativeLuminance(c tcell.Color) float64 {
	r, g, b := c.RGB()
	if r < 0 {
		return 0
	}
	lin := func(v int32) float64 {
		x := float64(v) / 255.0
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrastRatio(a, b tcell.Color) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	if lb > la {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func isYellowishOlive(c tcell.Color) bool {
	r, g, b := c.RGB()
	if r < 0 || g <= 0 {
		return false
	}
	// Hue in [45°, 88°]: strong red and green with relatively low blue.
	return r > b+20 && g > b+20 && r >= (g*7)/10
}

func colorDistance(a, b tcell.Color) float64 {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	if ar < 0 || br < 0 {
		return 0
	}
	dr := float64(ar - br)
	dg := float64(ag - bg)
	db := float64(ab - bb)
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func readableForeground(preferred, bg tcell.Color) tcell.Color {
	if preferred != 0 {
		if r, _, _ := preferred.RGB(); r >= 0 && contrastRatio(preferred, bg) >= minReadableContrast {
			return preferred
		}
	}
	if relativeLuminance(bg) > 0.45 {
		return tcell.NewHexColor(0x1f2328)
	}
	return tcell.NewHexColor(0xe6edf3)
}

func readableDimForeground(preferred, bg tcell.Color) tcell.Color {
	if contrastRatio(preferred, bg) >= minReadableContrast {
		return preferred
	}
	anchor := tcell.NewHexColor(0xffffff)
	if relativeLuminance(bg) > 0.45 {
		anchor = tcell.NewHexColor(0x000000)
	}
	return blendColor(bg, anchor, 62)
}

func readableDiffSign(preferred, bg tcell.Color) tcell.Color {
	if contrastRatio(preferred, bg) >= minDiffSignContrast {
		return preferred
	}
	anchor := tcell.NewHexColor(0xffffff)
	if relativeLuminance(bg) > 0.45 {
		anchor = tcell.NewHexColor(0x000000)
	}
	for pct := int32(2); pct < 100; pct += 2 {
		cand := blendColor(preferred, anchor, pct)
		if contrastRatio(cand, bg) >= minDiffSignContrast {
			return cand
		}
	}
	return anchor
}

// readableTintedBG picks the strongest blend of tint into bg that maintains >= 4.5 contrast for fg.
func readableTintedBG(bg, tint, fg tcell.Color, maxPct int32) tcell.Color {
	for pct := maxPct; pct >= 1; pct-- {
		cand := blendColor(bg, tint, pct)
		if contrastRatio(fg, cand) >= minReadableContrast {
			return cand
		}
	}
	return bg
}

// readableSeparatedRowBG picks the strongest readable row tint visibly separated from strongBG.
func readableSeparatedRowBG(bg, tint, fg tcell.Color, maxPct int32, strongBG tcell.Color) tcell.Color {
	var bestFallback tcell.Color
	bestSep := -1.0
	for pct := maxPct; pct >= 1; pct-- {
		cand := blendColor(bg, tint, pct)
		if contrastRatio(fg, cand) < minReadableContrast {
			continue
		}
		sep := colorDistance(cand, strongBG)
		if sep >= minEmphasisSep {
			return cand
		}
		if sep > bestSep {
			bestSep = sep
			bestFallback = cand
		}
	}
	if bestSep >= 0 {
		return bestFallback
	}
	return bg
}

// deriveTheme builds a complete, contrast-calibrated Theme from base
// editor surface, foreground, and semantic diff accents.
func deriveTheme(id, chromaStyle string, bg, fg, added, removed, modified tcell.Color) Theme {
	light := relativeLuminance(bg) > 0.45
	if added == 0 {
		if light {
			added = tcell.NewHexColor(0x116329)
		} else {
			added = tcell.NewHexColor(0x5ecc71)
		}
	}
	if removed == 0 {
		if light {
			removed = tcell.NewHexColor(0xcf222e)
		} else {
			removed = tcell.NewHexColor(0xff6762)
		}
	}
	if modified == 0 {
		if light {
			modified = tcell.NewHexColor(0x0969da)
		} else {
			modified = tcell.NewHexColor(0x69b1ff)
		}
	}

	codeFG := readableForeground(fg, bg)
	headerBG := blendColor(bg, codeFG, 6)
	sidebarBG := blendColor(bg, codeFG, 3)
	panelAlt := blendColor(bg, codeFG, 11)
	border := blendColor(bg, codeFG, 18)
	if light {
		headerBG = blendColor(bg, codeFG, 4)
		sidebarBG = blendColor(bg, codeFG, 3)
		panelAlt = blendColor(bg, codeFG, 8)
		border = blendColor(bg, codeFG, 15)
	}
	textFG := readableForeground(codeFG, panelAlt)
	headerFG := textFG
	if !light {
		headerFG = blendColor(textFG, tcell.NewHexColor(0xffffff), 20)
	}
	lineNumFG := readableDimForeground(blendColor(bg, textFG, 48), bg)
	mutedFG := readableDimForeground(blendColor(panelAlt, textFG, 48), panelAlt)

	addFG := readableDiffSign(added, bg)
	delFG := readableDiffSign(removed, bg)
	modFG := readableDiffSign(modified, bg)

	// Consistent perceptual strength across dark and light surfaces.
	rowMaxPct := int32(16)
	strongMaxPct := int32(34)
	if light {
		rowMaxPct = 13
		strongMaxPct = 28
	}
	wordFG := headerFG
	if light {
		wordFG = codeFG
	}

	// Nudge olive/yellow-green accents (e.g. everforest-light, solarized-light, gruvbox-light)
	// toward crisp emerald when tinting backgrounds so added lines never read as yellow highlighter.
	addTint := addFG
	if isYellowishOlive(addTint) {
		if light {
			addTint = blendColor(addTint, tcell.NewHexColor(0x16a34a), 80)
		} else {
			addTint = blendColor(addTint, tcell.NewHexColor(0x3fb950), 50)
		}
	}

	rowFG := codeFG
	if light && contrastRatio(codeFG, bg) < 6.2 {
		rowFG = tcell.NewHexColor(0x2b3339)
	}
	if light && contrastRatio(wordFG, bg) < 6.2 {
		wordFG = rowFG
	}

	addStrongBG := readableTintedBG(bg, addTint, wordFG, strongMaxPct)
	delStrongBG := readableTintedBG(bg, delFG, wordFG, strongMaxPct)
	// If a soft/pastel accent cannot clear contrast against codeFG at visible strength,
	// anchor the word-highlight foreground to high-contrast ink so pills stay crisp.
	if colorDistance(bg, addStrongBG) < minEmphasisSep {
		addStrongBG = readableTintedBG(bg, addTint, wordFG, 50)
	}
	if colorDistance(bg, addStrongBG) < minEmphasisSep {
		addStrongBG = blendColor(bg, addTint, strongMaxPct)
	}
	if colorDistance(bg, delStrongBG) < minEmphasisSep {
		delStrongBG = readableTintedBG(bg, delFG, wordFG, 50)
	}
	if colorDistance(bg, delStrongBG) < minEmphasisSep {
		delStrongBG = blendColor(bg, delFG, strongMaxPct)
	}
	// On light themes, dim gray foregrounds (e.g. everforest-light #5c6a72, solarized-light #657b83)
	// leave zero contrast budget for tinted diff rows. Anchor diff-row ink to crisp dark ink when needed.
	addBG := readableSeparatedRowBG(bg, addTint, rowFG, rowMaxPct, addStrongBG)
	delBG := readableSeparatedRowBG(bg, delFG, rowFG, rowMaxPct, delStrongBG)
	if colorDistance(addBG, addStrongBG) < minEmphasisSep {
		addBG = blendColor(bg, addTint, 8)
		addStrongBG = blendColor(bg, addTint, strongMaxPct)
	}
	if colorDistance(delBG, delStrongBG) < minEmphasisSep {
		delBG = blendColor(bg, delFG, 8)
		delStrongBG = blendColor(bg, delFG, strongMaxPct)
	}
	if contrastRatio(headerFG, addStrongBG) < minReadableContrast || contrastRatio(headerFG, delStrongBG) < minReadableContrast {
		if light {
			headerFG = tcell.NewHexColor(0x1f2328)
		} else {
			headerFG = tcell.NewHexColor(0xffffff)
		}
	}
	if light && (contrastRatio(codeFG, addStrongBG) < minReadableContrast || contrastRatio(codeFG, delStrongBG) < minReadableContrast ||
		contrastRatio(codeFG, addBG) < minReadableContrast || contrastRatio(codeFG, delBG) < minReadableContrast) {
		codeFG = rowFG
	}

	accent := modFG
	hunkFG := modFG
	renFG := blendColor(tcell.NewHexColor(0x8250df), modFG, 22)
	if !light {
		renFG = blendColor(tcell.NewHexColor(0xbc8cff), modFG, 25)
	}

	searchFG := bg
	if contrastRatio(searchFG, modFG) < minReadableContrast {
		searchFG = codeFG
	}

	th := Theme{
		Name:        id,
		ChromaStyle: chromaStyle,
		Light:       light,

		BG:          bg,
		FG:          codeFG,
		Muted:       mutedFG,
		Border:      border,
		HeaderBG:    headerBG,
		HeaderFG:    headerFG,
		SidebarBG:   sidebarBG,
		SidebarSel:  blendColor(bg, modFG, 22),
		SidebarAct:  panelAlt,
		FileBarBG:   headerBG,
		FileBarFG:   accent,
		HunkBG:      blendColor(bg, modFG, 12),
		HunkFG:      hunkFG,
		LineNumFG:   lineNumFG,
		EmptyBG:     headerBG,
		AddBG:       addBG,
		AddStrongBG: addStrongBG,
		AddFG:       addFG,
		DelBG:       delBG,
		DelStrongBG: delStrongBG,
		DelFG:       delFG,
		ModFG:       modFG,
		RenFG:       renFG,
		Accent:      accent,
		CursorBG:    panelAlt,
		SearchBG:    modFG,
		SearchFG:    searchFG,
		InfoBG:      blendColor(bg, modFG, 14),
		InfoFG:      modFG,
		WarnBG:      blendColor(bg, modFG, 16),
		WarnFG:      modFG,
		ErrBG:       blendColor(bg, delFG, 16),
		ErrFG:       delFG,
		FooterBG:    headerBG,
		FooterFG:    blendColor(headerBG, textFG, 75),
	}
	return fillDerivedColors(th)
}

// calibrateWordHighlight ensures even hand-tuned themes meet >= 4.5 WCAG contrast
// and >= 30 RGB separation between row BG and word-highlight StrongBG.
func calibrateWordHighlight(t *Theme) {
	if t.Name == "mono" {
		return
	}
	wordFG := t.HeaderFG
	if t.Light {
		wordFG = t.FG
	}
	// If existing StrongBG already satisfies both contrast and separation, keep hand-tuned color.
	if contrastRatio(wordFG, t.AddStrongBG) < minReadableContrast || colorDistance(t.AddBG, t.AddStrongBG) < minEmphasisSep {
		maxPct := int32(34)
		if t.Light {
			maxPct = 28
		}
		addTint := t.AddFG
		if isYellowishOlive(addTint) {
			if t.Light {
				addTint = blendColor(addTint, tcell.NewHexColor(0x16a34a), 80)
			} else {
				addTint = blendColor(addTint, tcell.NewHexColor(0x3fb950), 50)
			}
		}
		t.AddStrongBG = readableTintedBG(t.BG, addTint, wordFG, maxPct)
		t.AddBG = readableSeparatedRowBG(t.BG, addTint, t.FG, maxPct/2, t.AddStrongBG)
		if colorDistance(t.AddBG, t.AddStrongBG) < minEmphasisSep {
			if t.Light {
				t.HeaderFG = tcell.NewHexColor(0x1f2328)
				wordFG = t.HeaderFG
			} else {
				t.HeaderFG = tcell.NewHexColor(0xffffff)
				wordFG = t.HeaderFG
			}
			t.AddStrongBG = readableTintedBG(t.BG, addTint, wordFG, maxPct)
			if colorDistance(t.BG, t.AddStrongBG) < minEmphasisSep {
				t.AddStrongBG = blendColor(t.BG, addTint, maxPct)
			}
			t.AddBG = readableSeparatedRowBG(t.BG, addTint, t.FG, maxPct/2, t.AddStrongBG)
			if colorDistance(t.AddBG, t.AddStrongBG) < minEmphasisSep {
				t.AddBG = blendColor(t.BG, addTint, 8)
			}
		}
	}
	if contrastRatio(wordFG, t.DelStrongBG) < minReadableContrast || colorDistance(t.DelBG, t.DelStrongBG) < minEmphasisSep {
		maxPct := int32(34)
		if t.Light {
			maxPct = 28
		}
		t.DelStrongBG = readableTintedBG(t.BG, t.DelFG, wordFG, maxPct)
		t.DelBG = readableSeparatedRowBG(t.BG, t.DelFG, t.FG, maxPct/2, t.DelStrongBG)
		if colorDistance(t.DelBG, t.DelStrongBG) < minEmphasisSep {
			if t.Light {
				t.HeaderFG = tcell.NewHexColor(0x1f2328)
				wordFG = t.HeaderFG
			} else {
				t.HeaderFG = tcell.NewHexColor(0xffffff)
				wordFG = t.HeaderFG
			}
			t.DelStrongBG = readableTintedBG(t.BG, t.DelFG, wordFG, maxPct)
			if colorDistance(t.BG, t.DelStrongBG) < minEmphasisSep {
				t.DelStrongBG = blendColor(t.BG, t.DelFG, maxPct)
			}
			t.DelBG = readableSeparatedRowBG(t.BG, t.DelFG, t.FG, maxPct/2, t.DelStrongBG)
			if colorDistance(t.DelBG, t.DelStrongBG) < minEmphasisSep {
				t.DelBG = blendColor(t.BG, t.DelFG, 8)
			}
		}
	}
	if contrastRatio(t.SearchFG, t.SearchBG) < minReadableContrast {
		best := t.SearchFG
		bestRatio := contrastRatio(t.SearchFG, t.SearchBG)
		for _, cand := range []tcell.Color{
			t.BG,
			t.FG,
			tcell.NewHexColor(0x0d1117),
			tcell.NewHexColor(0xffffff),
			tcell.NewHexColor(0x000000),
		} {
			if cand == 0 {
				continue
			}
			r := contrastRatio(cand, t.SearchBG)
			if r > bestRatio {
				bestRatio = r
				best = cand
			}
			if r >= minReadableContrast {
				t.SearchFG = cand
				break
			}
		}
		if contrastRatio(t.SearchFG, t.SearchBG) < minReadableContrast {
			t.SearchFG = best
		}
	}
}
