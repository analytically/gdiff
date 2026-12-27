package tui

import (
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/analytically/gdiff/agent/stml"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

// utf16RangeToBytes converts a [start, end) range in UTF-16 code units into byte offsets in s.
func utf16RangeToBytes(s string, startU16, endU16 int) (int, int, bool) {
	if endU16 <= startU16 || startU16 < 0 || len(s) == 0 {
		return 0, 0, false
	}
	u16Pos := 0
	byteStart := -1
	byteEnd := len(s)
	for i := 0; i < len(s); {
		if u16Pos == startU16 && byteStart < 0 {
			byteStart = i
		}
		if u16Pos == endU16 {
			byteEnd = i
			break
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		units := utf16.RuneLen(r)
		if units < 1 {
			units = 1
		}
		u16Pos += units
		i += size
	}
	if byteStart < 0 || byteEnd <= byteStart {
		return 0, 0, false
	}
	return byteStart, byteEnd, true
}

func (a *App) highlightOverlaysForLine(filePath, side string, lineNum int, text string) []wordOverlay {
	if len(a.highlights) == 0 || lineNum <= 0 {
		return nil
	}
	var out []wordOverlay
	for _, hl := range a.highlights {
		if hl.FilePath != filePath || hl.Line != lineNum {
			continue
		}
		if hl.Side != "" && hl.Side != side {
			continue
		}
		bs, be, ok := utf16RangeToBytes(text, hl.Start, hl.End)
		if !ok {
			continue
		}
		out = append(out, wordOverlay{
			spans: []changeset.Span{{Start: bs, End: be}},
			bg:    a.highlightToneBG(hl.Tone),
		})
	}
	return out
}

func (a *App) highlightToneBG(tone string) tcell.Color {
	switch tone {
	case "current":
		return a.theme.Accent
	case "info":
		return a.theme.InfoBG
	case "warning":
		return a.theme.WarnBG
	case "error":
		return a.theme.ErrBG
	case "dim":
		return a.theme.Border
	default:
		return a.theme.SearchBG
	}
}

func (a *App) noteVisible(n changeset.Note) bool {
	return a.opts.AgentNotes || n.Kind == "user"
}

func (a *App) notesForFile(filePath string) []changeset.Note {
	if len(a.notes) == 0 {
		return nil
	}
	var out []changeset.Note
	for _, n := range a.notes {
		if a.noteVisible(n) && n.FilePath == filePath && n.Hunk <= 0 && n.Line <= 0 {
			out = append(out, n)
		}
	}
	return out
}

func (a *App) notesForHunk(filePath string, hunkNumber int) []changeset.Note {
	if len(a.notes) == 0 || hunkNumber <= 0 {
		return nil
	}
	var out []changeset.Note
	for _, n := range a.notes {
		if a.noteVisible(n) && n.FilePath == filePath && n.Hunk == hunkNumber && n.Line <= 0 {
			out = append(out, n)
		}
	}
	return out
}

func (a *App) notesForLine(filePath, side string, lineNum int) []changeset.Note {
	if len(a.notes) == 0 || lineNum <= 0 {
		return nil
	}
	var out []changeset.Note
	for _, n := range a.notes {
		if !a.noteVisible(n) || n.FilePath != filePath || n.Line != lineNum {
			continue
		}
		if n.Side != "" && side != "" && n.Side != side {
			continue
		}
		out = append(out, n)
	}
	return out
}

// drawNoteCard renders a rounded, framed inline note card.
func (a *App) drawNoteCard(x, y, w, maxH int, n changeset.Note) int {
	if maxH <= 0 || w < 12 {
		return 0
	}
	noteBG := a.theme.InfoBG
	barFG := a.theme.InfoFG
	title := "note"
	if n.Kind == "user" {
		noteBG = a.theme.WarnBG
		barFG = a.theme.WarnFG
		title = "user note"
	}
	if n.Author != "" {
		title = n.Author
	}
	cardW := w - 4
	if cardW > 76 {
		cardW = 76
	}
	if cardW < 14 {
		cardW = w - 2
	}

	var body []string
	if a.opts.Experimental && strings.TrimSpace(n.Markup) != "" {
		res := stml.Render(n.Markup, cardW-4, false, a.theme.Name)
		if len(res.Lines) > 0 {
			body = res.Lines
		}
	}
	if len(body) == 0 {
		body = append(body, n.Summary)
		if n.Rationale != "" {
			body = append(body, n.Rationale)
		}
	}

	totalH := len(body) + 2
	if totalH > maxH {
		totalH = maxH
	}
	st := tcell.StyleDefault.Background(noteBG).Foreground(a.theme.FG)
	borderSt := st.Foreground(barFG)
	cx := x + 2

	// Top rounded border with author title
	fillRow(a.screen, cx, y, cardW, st)
	for c := 1; c < cardW-1; c++ {
		a.screen.SetContent(cx+c, y, '─', nil, borderSt)
	}
	a.screen.SetContent(cx, y, '╭', nil, borderSt)
	a.screen.SetContent(cx+cardW-1, y, '╮', nil, borderSt)
	drawText(a.screen, cx+2, y, cx+cardW-2, " "+title+" ", borderSt.Bold(true))

	// Body lines
	for i := 0; i < len(body) && i+1 < totalH-1; i++ {
		ry := y + 1 + i
		fillRow(a.screen, cx, ry, cardW, st)
		a.screen.SetContent(cx, ry, '│', nil, borderSt)
		a.screen.SetContent(cx+cardW-1, ry, '│', nil, borderSt)
		lineSt := st
		if i == 0 {
			lineSt = st.Bold(true)
		}
		drawText(a.screen, cx+2, ry, cx+cardW-2, body[i], lineSt)
	}

	// Bottom rounded border
	if totalH >= 2 {
		by := y + totalH - 1
		fillRow(a.screen, cx, by, cardW, st)
		for c := 1; c < cardW-1; c++ {
			a.screen.SetContent(cx+c, by, '─', nil, borderSt)
		}
		a.screen.SetContent(cx, by, '╰', nil, borderSt)
		a.screen.SetContent(cx+cardW-1, by, '╯', nil, borderSt)
	}
	return totalH
}

// commitHeaderInnerW returns the text wrap width inside the commit header card,
// matching drawDiffPane so commitHeaderHeight and drawCommitHeaderCardSlice agree.
func (a *App) commitHeaderInnerW() int {
	diffW := a.width
	if sw := a.sidebarWidth(); sw > 0 {
		diffW = a.width - sw - 1
	}
	pad := 5 // rounded borders "│ " + " │" plus 1 col scrollbar allowance
	if a.showCommitsSidebar {
		pad = 3 // flush commits-mode band has no inner border walls
	}
	inner := diffW - pad
	if inner < 20 {
		inner = 20
	}
	return inner
}

// commitHeaderMaxBodyRows scales how many commit body rows fit comfortably
// above the diff pane without crowding the code underneath.
func (a *App) commitHeaderMaxBodyRows() int {
	if !a.showCommitsSidebar {
		return 3
	}
	if a.commitHdrCollapsed {
		return 0
	}
	avail := a.height - topBodyY - 1 - a.commitPromptBarHeight()
	hardMax := avail - 8
	if hardMax < 1 {
		hardMax = 1
	}
	if a.commitHdrCustomRows > 0 {
		if a.commitHdrCustomRows > hardMax {
			return hardMax
		}
		return a.commitHdrCustomRows
	}
	// Reserve at least 2 card rows (top+bottom) + 10 rows for diff code.
	maxRows := avail - 12
	if maxRows < 3 {
		return 3
	}
	if maxRows > 8 {
		return 8
	}
	return maxRows
}

// commitHeaderRawBodyLines preserves the commit message's original line breaks,
// blank lines, bullets, and indentation. Individual lines wider than maxW are
// soft-wrapped preserving leading indentation. Trailing blank lines are trimmed.
func commitHeaderRawBodyLines(body string, maxW int) []string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.TrimRight(body, " \t\n")
	body = strings.TrimLeft(body, "\n")
	if body == "" || maxW < 12 {
		return nil
	}
	rawLines := strings.Split(body, "\n")
	out := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		raw = expandTabs(raw, 4)
		raw = strings.TrimRight(raw, " ")
		if raw == "" {
			out = append(out, "")
			continue
		}
		if textDisplayWidth(raw) <= maxW {
			out = append(out, raw)
			continue
		}
		// Preserve leading indentation when soft-wrapping a single long line.
		trimmed := strings.TrimLeft(raw, " ")
		indent := raw[:len(raw)-len(trimmed)]
		if len(indent) >= maxW-8 {
			indent = ""
		}
		wrapped := wordWrapLines(trimmed, maxW-len(indent), 64)
		for _, wl := range wrapped {
			out = append(out, indent+wl)
		}
	}
	return out
}

func formatMergeParentsLine(m git.CommitMeta) string {
	parents := m.ParentHashes()
	if len(parents) <= 1 {
		return ""
	}
	shorts := make([]string, len(parents))
	for i, p := range parents {
		if len(p) > 7 {
			shorts[i] = p[:7]
		} else {
			shorts[i] = p
		}
	}
	return fmt.Sprintf("%d parents: %s", len(parents), strings.Join(shorts, " + "))
}

func (a *App) registerParentCommitLinks(x, y, maxX int, text string, m git.CommitMeta) {
	parents := m.ParentHashes()
	if len(parents) <= 1 || !strings.Contains(text, " parents: ") {
		return
	}
	searchFrom := 0
	for _, full := range parents {
		short := full
		if len(short) > 7 {
			short = short[:7]
		}
		idx := strings.Index(text[searchFrom:], short)
		if idx < 0 {
			continue
		}
		startByte := searchFrom + idx
		endByte := startByte + len(short)
		searchFrom = endByte
		sc := textDisplayWidth(text[:startByte])
		ec := textDisplayWidth(text[:endByte])
		if x+sc >= maxX {
			continue
		}
		end := min(maxX, x+ec)
		if end <= x+sc {
			continue
		}
		a.linkHits = append(a.linkHits, linkHit{
			y:      y,
			startX: x + sc,
			endX:   end,
			url:    "commit:" + full,
		})
		for cx := x + sc; cx < end; cx++ {
			ch, comb, st, w := a.screen.GetContent(cx, y)
			if w == 0 || ch == 0 {
				continue
			}
			a.screen.SetContent(cx, y, ch, comb, st.Foreground(a.theme.Accent).Underline(true))
		}
	}
}

// commitHeaderLines returns ALL unformatted body lines for the commit header card
// (soft-wrapped per line to card width). Use commitHeaderVisibleRows for pinned cap.
func (a *App) commitHeaderLines(m git.CommitMeta) []string {
	innerW := a.commitHeaderInnerW()
	if a.commitHdrCacheHash == m.Hash && a.commitHdrCacheW == innerW {
		return a.commitHdrCacheLines
	}
	lines := commitHeaderRawBodyLines(m.Body, innerW)
	if pLine := formatMergeParentsLine(m); pLine != "" {
		lines = append([]string{pLine}, lines...)
	}
	a.commitHdrCacheHash = m.Hash
	a.commitHdrCacheW = innerW
	a.commitHdrCacheLines = lines
	return lines
}

func (a *App) commitHeaderVisibleRows(allCount int) int {
	maxRows := a.commitHeaderMaxBodyRows()
	if allCount > maxRows {
		return maxRows
	}
	return allCount
}

func (a *App) commitHeaderHeight() int {
	if a.commitMeta == nil || a.width < 20 {
		return 0
	}
	all := a.commitHeaderLines(*a.commitMeta)
	return a.commitHeaderVisibleRows(len(all)) + 2
}

func (a *App) scrollCommitHeaderAt(mx, my, delta int) bool {
	if !a.showCommitsSidebar || a.commitMeta == nil {
		return false
	}
	bx, by, bw, bh := a.commitHdrBox[0], a.commitHdrBox[1], a.commitHdrBox[2], a.commitHdrBox[3]
	if bw <= 0 || bh <= 0 || mx < bx || mx >= bx+bw || my < by || my >= by+bh {
		return false
	}
	all := a.commitHeaderLines(*a.commitMeta)
	maxRows := a.commitHeaderVisibleRows(len(all))
	if len(all) <= maxRows {
		return false
	}
	maxScroll := len(all) - maxRows
	next := a.commitHdrScroll + delta
	if next < 0 {
		next = 0
	}
	if next > maxScroll {
		next = maxScroll
	}
	a.commitHdrScroll = next
	return true
}

// pinnedCommitHeaderHeight returns the height of the permanently pinned commit
// header card in commits mode (leaving at least 6 rows for the diff pane below).
func (a *App) pinnedCommitHeaderHeight() int {
	if !a.showCommitsSidebar || a.commitMeta == nil || a.height < 16 {
		return 0
	}
	h := a.commitHeaderHeight()
	if h <= 0 || a.height-topBodyY-1-a.commitPromptBarHeight()-h < 6 {
		return 0
	}
	return h
}

// streamCommitHeaderHeight returns the commit header height inside the scrollable
// stream (0 when pinned permanently above the diff pane in commits mode).
func (a *App) streamCommitHeaderHeight() int {
	if a.pinnedCommitHeaderHeight() > 0 {
		return 0
	}
	return a.commitHeaderHeight()
}

func blendThemeColors(base, tint tcell.Color, tintPct int) tcell.Color {
	if !tint.Valid() || !tint.IsRGB() {
		return base
	}
	if !base.Valid() || !base.IsRGB() {
		return tint
	}
	r1, g1, b1 := base.RGB()
	r2, g2, b2 := tint.RGB()
	p := int32(tintPct)
	q := 100 - p
	r := (r1*q + r2*p) / 100
	g := (g1*q + g2*p) / 100
	b := (b1*q + b2*p) / 100
	out := tcell.NewRGBColor(r, g, b)
	if out == base {
		out = tint
	}
	return out
}

func (a *App) commitHeaderCardBG() tcell.Color {
	bg := blendThemeColors(a.theme.HeaderBG, a.theme.SidebarSel, 46)
	if bg == a.theme.BG || bg == a.theme.HeaderBG {
		bg = blendThemeColors(a.theme.HeaderBG, a.theme.Accent, 24)
	}
	return bg
}

// drawCommitHeaderCardSlice draws visible rows of the compact commit header card starting at scrollOffset.
func (a *App) drawCommitHeaderCardSlice(x, y, w, maxH, scrollOffset int, m git.CommitMeta) int {
	if maxH <= 0 || w < 20 {
		return 0
	}
	allLines := a.commitHeaderLines(m)
	pinned := a.pinnedCommitHeaderHeight() > 0
	visibleBody := a.commitHeaderVisibleRows(len(allLines))
	scrollable := pinned && len(allLines) > visibleBody
	bodyScroll := 0
	if scrollable {
		maxScroll := len(allLines) - visibleBody
		if a.commitHdrScroll < 0 {
			a.commitHdrScroll = 0
		}
		if a.commitHdrScroll > maxScroll {
			a.commitHdrScroll = maxScroll
		}
		bodyScroll = a.commitHdrScroll
	}
	lines := allLines[bodyScroll : bodyScroll+visibleBody]
	cardH := len(lines) + 2
	if scrollOffset >= cardH {
		return 0
	}
	if pinned {
		a.commitHdrBox = [4]int{x, y, w, cardH}
	}
	cardBG := a.surface(a.commitHeaderCardBG())
	st := tcell.StyleDefault.Background(cardBG).Foreground(a.theme.FG)
	borderSt := st.Foreground(a.theme.Border)
	ruleSt := borderSt
	flush := pinned && x > 0
	contentL := x + 2
	contentR := x + w - 2
	if flush {
		contentL = x + 1
		contentR = x + w - 1
	}

	drawn := 0
	for cardRow := scrollOffset; cardRow < cardH && drawn < maxH; cardRow++ {
		ry := y + drawn
		fillRow(a.screen, x, ry, w, st)
		switch cardRow {
		case 0:
			if !flush {
				for c := 1; c < w-1; c++ {
					a.screen.SetContent(x+c, ry, '─', nil, borderSt)
				}
				a.screen.SetContent(x, ry, '╭', nil, borderSt)
				a.screen.SetContent(x+w-1, ry, '╮', nil, borderSt)
			}

			// Right-aligned metadata: drop author/age when the commits sidebar already shows them.
			metaParts := make([]string, 0, 4)
			if !a.showCommitsSidebar {
				if a.commitShort == "" && m.Short != "" {
					metaParts = append(metaParts, m.Short)
				}
				if author := strings.TrimSpace(m.Author); author != "" {
					metaParts = append(metaParts, author)
				}
				if age := formatCommitAgeAt(m, a.currentNow()); age != "" {
					metaParts = append(metaParts, age)
				}
			}
			if a.reviews != nil {
				if badge := a.reviews.FormatBadge(m.Subject, m.Body, m.Hash); badge != "" {
					metaParts = append(metaParts, badge)
				}
			}
			if m.IsMerge() {
				metaParts = append(metaParts, "merge")
			}
			metaRight := strings.Join(metaParts, " · ")
			metaW := 0
			metaX := contentR
			if metaRight != "" && w > 36 {
				maxMeta := w / 2
				if maxMeta > 40 {
					maxMeta = 40
				}
				metaRight = ellipsizeRight(metaRight, maxMeta)
				metaW = textDisplayWidth(metaRight)
				if flush {
					metaX = contentR - metaW
					drawText(a.screen, metaX, ry, contentR, metaRight, st.Foreground(a.theme.FooterFG))
				} else {
					metaX = x + w - 3 - metaW - 1
					drawText(a.screen, metaX, ry, x+w-2, " ", st)
					mx := drawText(a.screen, metaX+1, ry, x+w-2, metaRight, st.Foreground(a.theme.FooterFG))
					drawText(a.screen, mx, ry, x+w-2, " ", st)
					metaW += 2
				}
			}

			// Left-aligned commit subject (+ refs) integrated right onto the top row.
			// Keep the conventional prefix (e.g. "feat(x): ") when the full title fits;
			// only strip it when tight AND the top menu bar already shows the tag.
			refsSuffix := ""
			if m.Refs != "" {
				refsSuffix = " (" + m.Refs + ")"
			}
			subjEnd := contentR
			if metaW > 0 {
				subjEnd = metaX - 1
			}
			availSubj := subjEnd - contentL
			if !flush {
				availSubj = subjEnd - (x + 4)
			}
			subjText := m.Subject
			prefixBlue := ""
			if pfx, rest, ok := splitConventionalSubject(m.Subject); ok {
				if !a.showCommitsSidebar || textDisplayWidth(m.Subject+refsSuffix) <= availSubj || !a.menuBarConvTagShown {
					prefixBlue = pfx
				} else {
					subjText = rest
				}
			}
			head := subjText + refsSuffix
			if flush {
				if subjEnd > contentL+4 {
					drawCommitHeaderTitle(a.screen, contentL, ry, subjEnd, subjText, prefixBlue, refsSuffix, st, a.theme)
					a.recordCodeRow(ry, contentL, subjEnd-contentL, selSideUnified, head, 0)
					a.registerIssueLinks(contentL, ry, subjEnd, head)
					a.highlightPlainRowSearch(contentL, ry, subjEnd, head)
				}
			} else if subjEnd > x+6 {
				sx := drawText(a.screen, x+2, ry, subjEnd, " ", st)
				sx = drawCommitHeaderTitle(a.screen, sx, ry, subjEnd-1, subjText, prefixBlue, refsSuffix, st, a.theme)
				drawText(a.screen, sx, ry, subjEnd, " ", st)
				a.recordCodeRow(ry, x+3, subjEnd-(x+4), selSideUnified, head, 0)
				a.highlightPlainRowSearch(x+3, ry, subjEnd-1, head)
			}
		case cardH - 1:
			trackW := w
			if !flush {
				trackW = max(0, w-2)
			}
			filledCols := 0
			if pinned && trackW > 0 {
				if maxDiff := a.maxDiffScroll(a.bodyH()); maxDiff > 0 && a.scrollY > 0 {
					clampedY := min(a.scrollY, maxDiff)
					filledCols = (clampedY * trackW) / maxDiff
					if filledCols < 1 {
						filledCols = 1
					}
					if filledCols > trackW {
						filledCols = trackW
					}
				}
			}
			progSt := st.Foreground(a.theme.Accent)
			if flush {
				for c := 0; c < w; c++ {
					cst := ruleSt
					if c < filledCols {
						cst = progSt
					}
					a.screen.SetContent(x+c, ry, '─', nil, cst)
				}
				// Match the shared vertical splitter color so ├ never floats on a mismatched line.
				teeFG := a.theme.Border
				if !a.commitPromptFocused || a.draggingSidebar {
					teeFG = a.theme.Accent
				}
				a.screen.SetContent(x-1, ry, '├', nil, tcell.StyleDefault.Background(a.surface(a.theme.BG)).Foreground(teeFG))
				scrollStart := contentR
				if scrollable {
					scrollInd := fmt.Sprintf(" %d–%d / %d ", bodyScroll+1, bodyScroll+visibleBody, len(allLines))
					sw := textDisplayWidth(scrollInd)
					if sx := contentR - sw; sx > contentL+1 {
						drawText(a.screen, sx, ry, contentR, scrollInd, st.Foreground(a.theme.FooterFG))
						scrollStart = sx
					}
				}
				grip := " ↕ "
				gripW := textDisplayWidth(grip)
				gripX := x + (w-gripW)/2
				if gripX > contentL+1 && gripX+gripW < scrollStart-1 {
					gripSt := st.Foreground(a.theme.Muted)
					if a.draggingCommitHdr {
						gripSt = st.Foreground(a.theme.Accent).Bold(true)
					}
					drawText(a.screen, gripX, ry, scrollStart, grip, gripSt)
				}
			} else {
				for c := 1; c < w-1; c++ {
					cst := ruleSt
					if c-1 < filledCols {
						cst = progSt
					}
					a.screen.SetContent(x+c, ry, '─', nil, cst)
				}
				a.screen.SetContent(x, ry, '╰', nil, ruleSt)
				a.screen.SetContent(x+w-1, ry, '╯', nil, ruleSt)
				if scrollable {
					scrollInd := fmt.Sprintf(" %d–%d / %d ", bodyScroll+1, bodyScroll+visibleBody, len(allLines))
					sw := textDisplayWidth(scrollInd)
					if sx := x + w - 2 - sw; sx > x+3 {
						drawText(a.screen, sx, ry, x+w-1, scrollInd, st.Foreground(a.theme.FooterFG))
					}
				}
			}
		default:
			i := cardRow - 1
			if !flush {
				a.screen.SetContent(x, ry, '│', nil, borderSt)
				a.screen.SetContent(x+w-1, ry, '│', nil, borderSt)
			}
			drawTextEllipRight(a.screen, contentL, ry, contentR, lines[i], st)
			a.recordCodeRow(ry, contentL, contentR-contentL, selSideUnified, lines[i], 0)
			a.highlightPlainRowSearch(contentL, ry, contentR, lines[i])
			if bodyScroll == 0 && i == 0 && m.IsMerge() && strings.Contains(lines[i], " parents: ") {
				a.registerParentCommitLinks(contentL, ry, contentR, lines[i], m)
			} else {
				a.registerIssueLinks(contentL, ry, contentR, lines[i])
			}
		}
		drawn++
	}
	return drawn
}

func (a *App) highlightPlainRowSearch(xStart, y, xEnd int, text string) {
	if a.searchQuery == "" || text == "" || xStart >= xEnd {
		return
	}
	spans := findAllCaseInsensitive(text, a.searchQuery)
	if len(spans) == 0 {
		return
	}
	hiSt := tcell.StyleDefault.Background(a.theme.SearchBG).Foreground(a.theme.SearchFG).Bold(true)
	col := xStart
	byteOff := 0
	si := 0
	for _, r := range text {
		if col >= xEnd || si >= len(spans) {
			break
		}
		rw := textDisplayWidth(string(r))
		inMatch := byteOff >= spans[si].Start && byteOff < spans[si].End
		if inMatch && col+rw <= xEnd {
			ch, comb, _, _ := a.screen.GetContent(col, y)
			if ch == '…' {
				break
			}
			a.screen.SetContent(col, y, r, comb, hiSt)
		}
		byteOff += len(string(r))
		for si < len(spans) && byteOff >= spans[si].End {
			si++
		}
		col += rw
	}
}

func drawCommitHeaderTitle(screen tcell.Screen, x, y, maxX int, subjText, prefixBlue, refsSuffix string, st tcell.Style, th Theme) int {
	if x >= maxX {
		return x
	}
	remSubj := subjText
	if prefixBlue != "" && strings.HasPrefix(subjText, prefixBlue) {
		if textDisplayWidth(prefixBlue) >= maxX-x {
			return drawTextEllipRight(screen, x, y, maxX, subjText+refsSuffix, st.Foreground(th.Accent).Bold(true))
		}
		x = drawText(screen, x, y, maxX, prefixBlue, st.Foreground(th.Accent).Bold(true))
		remSubj = subjText[len(prefixBlue):]
	}
	if refsSuffix == "" || textDisplayWidth(remSubj) >= maxX-x {
		return drawTextEllipRight(screen, x, y, maxX, remSubj+refsSuffix, st.Foreground(th.HeaderFG).Bold(true))
	}
	x = drawText(screen, x, y, maxX, remSubj, st.Foreground(th.HeaderFG).Bold(true))
	return drawTextEllipRight(screen, x, y, maxX, refsSuffix, st.Foreground(th.RenFG).Bold(true))
}
