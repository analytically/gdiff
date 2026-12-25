package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/rivo/uniseg"
)

const doubleClickMaxGap = 400 * time.Millisecond

const (
	selSideUnified byte = 0
	selSideLeft    byte = 1
	selSideRight   byte = 2
)

// renderedCodeRow records the exact code column bounds and text for one visible
// screen row so mouse-drag selection extracts clean code without line numbers,
// signs, or blame gutters — and stays locked to one side in split view.
type renderedCodeRow struct {
	y          int
	startX     int
	endX       int
	side       byte
	filePath   string
	lineNum    int
	text       string
	scroll     int // horizontal scrollX applied to this row
	kind       changeset.LineKind
	scrollable bool // true for horizontally scrollable diff code rows
}

type textSelection struct {
	active        bool
	dragging      bool
	multiClick    bool
	side          byte
	anchorY       int
	anchorX       int
	headY         int
	headX         int
	lastClickTime time.Time
	lastClickX    int
	lastClickY    int
	clickCount    int
	selectedWord  string
	lastScrollY   int
	inHeader      bool
	// Full-block +/- or line-number range selection (survives scrolling and includes off-screen lines).
	blockFile       string
	blockKind       changeset.LineKind
	blockHunkIdx    int
	blockMinNum     int
	blockMaxNum     int
	lineRangeAll    bool
	lineRangeAnchor int
	// Multi-click drag snapping (IntelliJ-style): 0=char, 1=word, 2=line.
	dragMode     byte
	wordAnchorY  int
	wordAnchorX0 int
	wordAnchorX1 int
}

func (s textSelection) normalized() (y0, x0, y1, x1 int) {
	y0, x0, y1, x1 = s.anchorY, s.anchorX, s.headY, s.headX
	if y1 < y0 || (y1 == y0 && x1 < x0) {
		return y1, x1, y0, x0
	}
	return y0, x0, y1, x1
}

func (a *App) clearSelection() {
	a.sel = textSelection{}
}

func (a *App) recordCodeRow(y, startX, width int, side byte, text string, scrollX int) {
	a.recordCodeRowMeta(y, startX, width, side, "", 0, text, scrollX)
}

func (a *App) recordCodeRowMeta(y, startX, width int, side byte, filePath string, lineNum int, text string, scrollX int) {
	if width <= 0 || y < 0 || y >= a.height {
		return
	}
	a.codeRows = append(a.codeRows, renderedCodeRow{
		y:        y,
		startX:   startX,
		endX:     startX + width,
		side:     side,
		filePath: filePath,
		lineNum:  lineNum,
		text:     text,
		scroll:   scrollX,
	})
}

func (a *App) findCodeRowAt(x, y int) (renderedCodeRow, bool) {
	for _, r := range a.codeRows {
		if r.y == y && x >= r.startX && x < r.endX {
			return r, true
		}
	}
	return renderedCodeRow{}, false
}

func (a *App) selectLineNumberAt(x, y int, extend bool) bool {
	if !a.opts.LineNumbers {
		return false
	}
	idx := -1
	for i, r := range a.codeRows {
		if r.y != y {
			continue
		}
		numW := 10
		if r.side != selSideUnified {
			numW = 5
		}
		covW := 0
		if a.showCoverage && a.cov != nil {
			covW = 1
		}
		numEnd := r.startX - 2 - covW
		numStart := numEnd - numW
		if x >= numStart && x < numEnd {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	r := a.codeRows[idx]
	if extend && a.sel.active && a.sel.side == r.side && a.sel.lineRangeAll && a.sel.blockFile == r.filePath && a.sel.lineRangeAnchor > 0 && r.lineNum > 0 {
		lo, hi := a.sel.lineRangeAnchor, r.lineNum
		if hi < lo {
			lo, hi = hi, lo
		}
		// Compute immediate on-screen y bounds for fallback/status without losing off-screen anchor.
		topRow, botRow := r, r
		hasTop, hasBot := false, false
		for _, cr := range a.codeRows {
			if cr.side != r.side || cr.filePath != r.filePath {
				continue
			}
			if cr.lineNum >= lo && cr.lineNum <= hi {
				if !hasTop || cr.y < topRow.y {
					topRow = cr
					hasTop = true
				}
				if !hasBot || cr.y > botRow.y {
					botRow = cr
					hasBot = true
				}
			}
		}
		a.sel = textSelection{
			active:          true,
			side:            r.side,
			anchorY:         topRow.y,
			anchorX:         topRow.startX,
			headY:           botRow.y,
			headX:           botRow.endX - 1,
			lastScrollY:     a.scrollY,
			inHeader:        false,
			blockFile:       r.filePath,
			blockMinNum:     lo,
			blockMaxNum:     hi,
			lineRangeAll:    true,
			lineRangeAnchor: a.sel.lineRangeAnchor,
		}
		return true
	}
	if extend && a.sel.active && a.sel.side == r.side {
		y0, _, y1, _ := a.sel.normalized()
		if y < y0 {
			y0 = y
		} else {
			y1 = y
		}
		topRow, botRow := r, r
		for _, cr := range a.codeRows {
			if cr.side != r.side {
				continue
			}
			if cr.y == y0 {
				topRow = cr
			}
			if cr.y == y1 {
				botRow = cr
			}
		}
		lo, hi := topRow.lineNum, botRow.lineNum
		if hi < lo {
			lo, hi = hi, lo
		}
		a.sel = textSelection{
			active:          true,
			side:            r.side,
			anchorY:         topRow.y,
			anchorX:         topRow.startX,
			headY:           botRow.y,
			headX:           botRow.endX - 1,
			lastScrollY:     a.scrollY,
			inHeader:        false,
			blockFile:       r.filePath,
			blockMinNum:     lo,
			blockMaxNum:     hi,
			lineRangeAll:    lo > 0 && hi > 0 && topRow.filePath == botRow.filePath,
			lineRangeAnchor: topRow.lineNum,
		}
		return true
	}
	a.sel = textSelection{
		active:          true,
		side:            r.side,
		anchorY:         r.y,
		anchorX:         r.startX,
		headY:           r.y,
		headX:           r.endX - 1,
		lastScrollY:     a.scrollY,
		inHeader:        false,
		blockFile:       r.filePath,
		blockMinNum:     r.lineNum,
		blockMaxNum:     r.lineNum,
		lineRangeAll:    r.lineNum > 0 && r.filePath != "",
		lineRangeAnchor: r.lineNum,
	}
	return true
}

func (a *App) selectSignBlockAt(x, y int, now time.Time) bool {
	idx := -1
	for i, r := range a.codeRows {
		if r.y == y && (r.kind == changeset.LineAdd || r.kind == changeset.LineDelete) && x >= r.startX-2 && x < r.startX {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	r := a.codeRows[idx]
	isDouble := !a.sel.lastClickTime.IsZero() &&
		now.Sub(a.sel.lastClickTime) <= doubleClickMaxGap &&
		y == a.sel.lastClickY &&
		x-a.sel.lastClickX >= -1 && x-a.sel.lastClickX <= 1
	if !isDouble {
		a.sel = textSelection{
			lastClickTime: now,
			lastClickX:    x,
			lastClickY:    y,
			clickCount:    1,
		}
		return true
	}
	// Expand across the FULL contiguous +/- block in the file's diff hunk
	// so off-screen lines above/below the viewport are included too.
	blockFile := ""
	blockKind := changeset.LineKind(0)
	blockHunkIdx := -1
	blockMin, blockMax := 0, 0
	if fi, ok := a.pathIndex[r.filePath]; ok && fi >= 0 && fi < len(a.slots) && a.slots[fi].diff != nil {
		for hiIdx, hk := range a.slots[fi].diff.Hunks {
			hit := -1
			for li, ln := range hk.Lines {
				if ln.Kind == r.kind && lineNumForKind(ln) == r.lineNum {
					hit = li
					break
				}
			}
			if hit < 0 {
				continue
			}
			bLo, bHi := hit, hit
			for bLo > 0 && hk.Lines[bLo-1].Kind == r.kind {
				bLo--
			}
			for bHi+1 < len(hk.Lines) && hk.Lines[bHi+1].Kind == r.kind {
				bHi++
			}
			blockFile = r.filePath
			blockKind = r.kind
			blockHunkIdx = hiIdx
			blockMin = lineNumForKind(hk.Lines[bLo])
			blockMax = lineNumForKind(hk.Lines[bHi])
			break
		}
	}

	// Expand upward and downward across visible rows as well for immediate bounds.
	lo, hi := idx, idx
	for lo > 0 {
		prev := a.codeRows[lo-1]
		cur := a.codeRows[lo]
		if prev.side != r.side || prev.kind != r.kind || prev.y != cur.y-1 {
			break
		}
		lo--
	}
	for hi+1 < len(a.codeRows) {
		next := a.codeRows[hi+1]
		cur := a.codeRows[hi]
		if next.side != r.side || next.kind != r.kind || next.y != cur.y+1 {
			break
		}
		hi++
	}
	topRow := a.codeRows[lo]
	botRow := a.codeRows[hi]
	a.sel = textSelection{
		active:        true,
		side:          r.side,
		anchorY:       topRow.y,
		anchorX:       topRow.startX,
		headY:         botRow.y,
		headX:         botRow.endX - 1,
		lastClickTime: now,
		lastClickX:    x,
		lastClickY:    y,
		clickCount:    2,
		lastScrollY:   a.scrollY,
		inHeader:      false,
		blockFile:     blockFile,
		blockKind:     blockKind,
		blockHunkIdx:  blockHunkIdx,
		blockMinNum:   blockMin,
		blockMaxNum:   blockMax,
	}
	return true
}

func (a *App) startSelection(x, y int) bool {
	return a.startSelectionAt(x, y, time.Now())
}

func (a *App) startSelectionAt(x, y int, now time.Time) bool {
	row, ok := a.findCodeRowAt(x, y)
	if !ok {
		a.sel = textSelection{}
		return false
	}
	clicks := 1
	if !a.sel.lastClickTime.IsZero() &&
		now.Sub(a.sel.lastClickTime) <= doubleClickMaxGap &&
		y == a.sel.lastClickY &&
		x-a.sel.lastClickX >= -1 && x-a.sel.lastClickX <= 1 {
		clicks = a.sel.clickCount + 1
		if clicks > 3 {
			clicks = 1
		}
	}
	tabW := a.tabWidthForFile(row.filePath)
	switch clicks {
	case 2:
		expanded := expandTabs(row.text, tabW)
		targetCol := (x - row.startX) + row.scroll
		ws, we, word := wordBoundsAtDisplayCol(expanded, targetCol)
		if we > ws {
			sx := max(row.startX, row.startX+ws-row.scroll)
			ex := min(row.endX-1, row.startX+we-1-row.scroll)
			if sx <= ex {
				selWord := ""
				if isIdentifierToken(word) && len(word) >= 2 {
					selWord = word
				}
				a.sel = textSelection{
					active:        true,
					dragging:      true,
					multiClick:    true,
					dragMode:      1,
					wordAnchorY:   y,
					wordAnchorX0:  sx,
					wordAnchorX1:  ex,
					side:          row.side,
					anchorY:       y,
					anchorX:       sx,
					headY:         y,
					headX:         ex,
					lastClickTime: now,
					lastClickX:    x,
					lastClickY:    y,
					clickCount:    2,
					selectedWord:  selWord,
					lastScrollY:   a.scrollY,
					inHeader:      y < a.diffTopY(),
				}
				return true
			}
		}
	case 3:
		expanded := strings.TrimRight(expandTabs(row.text, tabW), " ")
		endCol := textDisplayWidth(expanded)
		ex := row.endX - 1
		if endCol > row.scroll {
			ex = min(row.endX-1, row.startX+endCol-1-row.scroll)
		}
		if ex < row.startX {
			ex = row.startX
		}
		a.sel = textSelection{
			active:        endCol > 0,
			dragging:      true,
			multiClick:    true,
			dragMode:      2,
			side:          row.side,
			anchorY:       y,
			anchorX:       row.startX,
			headY:         y,
			headX:         ex,
			lastClickTime: now,
			lastClickX:    x,
			lastClickY:    y,
			clickCount:    3,
			lastScrollY:   a.scrollY,
			inHeader:      y < a.diffTopY(),
		}
		return true
	}

	a.sel = textSelection{
		active:        false,
		dragging:      true,
		side:          row.side,
		anchorY:       y,
		anchorX:       x,
		headY:         y,
		headX:         x,
		lastClickTime: now,
		lastClickX:    x,
		lastClickY:    y,
		clickCount:    1,
		lastScrollY:   a.scrollY,
		inHeader:      y < a.diffTopY(),
	}
	return true
}

func (a *App) updateSelection(x, y int) {
	if !a.sel.dragging {
		return
	}
	if a.sel.multiClick && y == a.sel.lastClickY && x == a.sel.lastClickX {
		return
	}
	// Clamp X to the locked side's code column range when on a rendered code row.
	var hitRow renderedCodeRow
	foundRow := false
	for _, r := range a.codeRows {
		if r.y == y && r.side == a.sel.side {
			if x < r.startX {
				x = r.startX
			}
			if x >= r.endX {
				x = r.endX - 1
			}
			hitRow = r
			foundRow = true
			break
		}
	}
	switch a.sel.dragMode {
	case 1:
		// Word-by-word drag (IntelliJ-style): keep the initial word fully selected.
		if !foundRow {
			return
		}
		cx0, cx1 := x, x
		expanded := expandTabs(hitRow.text, a.tabWidthForFile(hitRow.filePath))
		targetCol := (x - hitRow.startX) + hitRow.scroll
		if ws, we, _ := wordBoundsAtDisplayCol(expanded, targetCol); we > ws {
			cx0 = max(hitRow.startX, hitRow.startX+ws-hitRow.scroll)
			cx1 = min(hitRow.endX-1, hitRow.startX+we-1-hitRow.scroll)
		}
		a.sel.active = true
		switch {
		case y < a.sel.wordAnchorY || (y == a.sel.wordAnchorY && cx0 < a.sel.wordAnchorX0):
			a.sel.multiClick = false
			a.sel.selectedWord = ""
			a.sel.anchorY = a.sel.wordAnchorY
			a.sel.anchorX = a.sel.wordAnchorX1
			a.sel.headY = y
			a.sel.headX = cx0
		case y > a.sel.wordAnchorY || (y == a.sel.wordAnchorY && cx1 > a.sel.wordAnchorX1):
			a.sel.multiClick = false
			a.sel.selectedWord = ""
			a.sel.anchorY = a.sel.wordAnchorY
			a.sel.anchorX = a.sel.wordAnchorX0
			a.sel.headY = y
			a.sel.headX = cx1
		default:
			a.sel.multiClick = true
			a.sel.anchorY = a.sel.wordAnchorY
			a.sel.anchorX = a.sel.wordAnchorX0
			a.sel.headY = a.sel.wordAnchorY
			a.sel.headX = a.sel.wordAnchorX1
		}
		return
	case 2:
		// Line-by-line drag (IntelliJ-style): always select full lines across [anchorY, y].
		if !foundRow {
			return
		}
		a.sel.multiClick = false
		a.sel.selectedWord = ""
		a.sel.active = true
		anchorStart, anchorEnd := a.sel.anchorX, a.sel.headX
		for _, r := range a.codeRows {
			if r.y == a.sel.anchorY && r.side == a.sel.side {
				anchorStart = r.startX
				anchorEnd = r.endX - 1
				break
			}
		}
		headStart := hitRow.startX
		headEnd := hitRow.endX - 1
		a.sel.headY = y
		if y >= a.sel.anchorY {
			a.sel.anchorX = anchorStart
			a.sel.headX = headEnd
		} else {
			a.sel.anchorX = anchorEnd
			a.sel.headX = headStart
		}
		return
	}
	a.sel.multiClick = false
	a.sel.selectedWord = ""
	a.sel.headY = y
	a.sel.headX = x
	if a.sel.headY != a.sel.anchorY || a.sel.headX != a.sel.anchorX {
		a.sel.active = true
	}
}

func (a *App) finishSelection() {
	if !a.sel.dragging {
		return
	}
	a.sel.dragging = false
	if !a.sel.active || (!a.sel.multiClick && a.sel.headY == a.sel.anchorY && a.sel.headX == a.sel.anchorX) {
		a.sel = textSelection{
			lastClickTime: a.sel.lastClickTime,
			lastClickX:    a.sel.lastClickX,
			lastClickY:    a.sel.lastClickY,
			clickCount:    a.sel.clickCount,
		}
		return
	}
	a.copySelection()
}

func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isIdentifierToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isIdentRune(r) {
			return false
		}
	}
	return true
}

func runeClassForSelection(r rune) byte {
	if unicode.IsSpace(r) {
		return 0
	}
	if isIdentRune(r) {
		return 1
	}
	return 2
}

// wordBoundsAtDisplayCol finds the display-column bounds [startCol, endCol) and
// substring of the token covering targetCol in tab-expanded text s.
func wordBoundsAtDisplayCol(s string, targetCol int) (int, int, string) {
	if targetCol < 0 || s == "" {
		return 0, 0, ""
	}
	type seg struct {
		col   int
		w     int
		from  int
		to    int
		class byte
	}
	var segs []seg
	g := uniseg.NewGraphemes(s)
	col := 0
	hit := -1
	for g.Next() {
		w := g.Width()
		if w < 1 {
			w = 1
		}
		from, to := g.Positions()
		r, _ := utf8.DecodeRuneInString(s[from:to])
		idx := len(segs)
		segs = append(segs, seg{col: col, w: w, from: from, to: to, class: runeClassForSelection(r)})
		if hit < 0 && targetCol >= col && targetCol < col+w {
			hit = idx
		}
		col += w
	}
	if hit < 0 {
		return 0, 0, ""
	}
	cls := segs[hit].class
	if cls == 0 {
		return 0, 0, ""
	}
	l, r := hit, hit
	for l > 0 && segs[l-1].class == cls {
		l--
	}
	for r+1 < len(segs) && segs[r+1].class == cls {
		r++
	}
	return segs[l].col, segs[r].col + segs[r].w, s[segs[l].from:segs[r].to]
}

// findWholeWordOccurrences returns byte spans of whole-identifier occurrences of word in text.
func findWholeWordOccurrences(text, word string) []changeset.Span {
	if len(word) < 2 || len(text) < len(word) || !strings.Contains(text, word) {
		return nil
	}
	var spans []changeset.Span
	off := 0
	for off <= len(text)-len(word) {
		idx := strings.Index(text[off:], word)
		if idx < 0 {
			break
		}
		s := off + idx
		e := s + len(word)
		leftOK := true
		if s > 0 {
			pr, _ := utf8.DecodeLastRuneInString(text[:s])
			leftOK = !isIdentRune(pr)
		}
		rightOK := true
		if e < len(text) {
			nr, _ := utf8.DecodeRuneInString(text[e:])
			rightOK = !isIdentRune(nr)
		}
		if leftOK && rightOK {
			spans = append(spans, changeset.Span{Start: s, End: e})
		}
		off = e
	}
	return spans
}

// sliceByDisplayCols returns the substring of s spanning display columns [startCol, endCol).
func sliceByDisplayCols(s string, startCol, endCol int) string {
	if endCol <= startCol || len(s) == 0 {
		return ""
	}
	g := uniseg.NewGraphemes(s)
	col := 0
	byteStart := -1
	byteEnd := len(s)
	for g.Next() {
		w := g.Width()
		if w < 1 {
			w = 1
		}
		from, to := g.Positions()
		if byteStart < 0 && col+w > startCol {
			byteStart = from
		}
		if col >= endCol {
			byteEnd = from
			break
		}
		col += w
		if col >= endCol {
			byteEnd = to
			break
		}
	}
	if byteStart < 0 || byteStart >= len(s) || byteEnd <= byteStart {
		return ""
	}
	return s[byteStart:byteEnd]
}

// selectedText extracts the clean selected text across rendered code rows
// locked to sel.side (stripping gutters, line numbers, signs, and blame).
func (a *App) selectedText() string {
	if !a.sel.active {
		return ""
	}
	if a.sel.blockFile != "" && a.sel.lineRangeAll && a.sel.blockMinNum > 0 {
		if fi, ok := a.pathIndex[a.sel.blockFile]; ok && fi >= 0 && fi < len(a.slots) && a.slots[fi].diff != nil {
			var lines []string
			for _, hk := range a.slots[fi].diff.Hunks {
				for _, ln := range hk.Lines {
					if a.sel.side == selSideLeft && ln.Kind == changeset.LineAdd {
						continue
					}
					if a.sel.side == selSideRight && ln.Kind == changeset.LineDelete {
						continue
					}
					n := lineNumForKind(ln)
					if a.sel.side == selSideLeft {
						n = ln.OldNum
					} else if a.sel.side == selSideRight {
						n = ln.NewNum
					}
					if n >= a.sel.blockMinNum && n <= a.sel.blockMaxNum {
						lines = append(lines, ln.Text)
					}
				}
			}
			if len(lines) > 0 {
				return strings.Join(lines, "\n")
			}
		}
	}
	if a.sel.blockFile != "" && (a.sel.blockKind == changeset.LineAdd || a.sel.blockKind == changeset.LineDelete) {
		if fi, ok := a.pathIndex[a.sel.blockFile]; ok && fi >= 0 && fi < len(a.slots) && a.slots[fi].diff != nil {
			hunks := a.slots[fi].diff.Hunks
			if a.sel.blockHunkIdx >= 0 && a.sel.blockHunkIdx < len(hunks) {
				var lines []string
				for _, ln := range hunks[a.sel.blockHunkIdx].Lines {
					if ln.Kind == a.sel.blockKind {
						n := lineNumForKind(ln)
						if n >= a.sel.blockMinNum && n <= a.sel.blockMaxNum {
							lines = append(lines, ln.Text)
						}
					}
				}
				if len(lines) > 0 {
					return strings.Join(lines, "\n")
				}
			}
		}
	}
	y0, x0, y1, x1 := a.sel.normalized()
	var lines []string
	for _, r := range a.codeRows {
		if r.side != a.sel.side || r.y < y0 || r.y > y1 {
			continue
		}
		expanded := expandTabs(r.text, a.tabWidthForFile(r.filePath))
		if a.sel.dragMode == 2 {
			// Full-line mode (triple-click / line-drag) includes off-screen text past row.endX.
			lines = append(lines, strings.TrimRight(expanded, " "))
			continue
		}
		cs := 0
		ce := r.endX - r.startX
		if r.y == y0 {
			cs = x0 - r.startX
		}
		if r.y == y1 {
			ce = x1 - r.startX + 1
		}
		if cs < 0 {
			cs = 0
		}
		if ce > r.endX-r.startX {
			ce = r.endX - r.startX
		}
		if ce <= cs {
			continue
		}
		sub := sliceByDisplayCols(expanded, cs+r.scroll, ce+r.scroll)
		lines = append(lines, strings.TrimRight(sub, " "))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// selectedLocationLabel returns a concise "path:line" or "path:start-end" label
// covering the currently selected rendered code rows.
func (a *App) selectedLocationLabel() string {
	if !a.sel.active {
		return ""
	}
	if a.sel.blockFile != "" && a.sel.blockMinNum > 0 {
		if a.sel.blockMaxNum > a.sel.blockMinNum {
			return fmt.Sprintf("%s:%d-%d", a.sel.blockFile, a.sel.blockMinNum, a.sel.blockMaxNum)
		}
		return fmt.Sprintf("%s:%d", a.sel.blockFile, a.sel.blockMinNum)
	}
	if len(a.codeRows) == 0 {
		return ""
	}
	y0, _, y1, _ := a.sel.normalized()
	firstFile := ""
	firstLine := 0
	lastFile := ""
	lastLine := 0
	for _, r := range a.codeRows {
		if r.side != a.sel.side || r.y < y0 || r.y > y1 || r.filePath == "" {
			continue
		}
		if firstFile == "" {
			firstFile = r.filePath
			firstLine = r.lineNum
		}
		lastFile = r.filePath
		if r.lineNum > 0 {
			lastLine = r.lineNum
		}
	}
	if firstFile == "" {
		return ""
	}
	if firstFile != lastFile {
		if firstLine > 0 && lastLine > 0 {
			return fmt.Sprintf("%s:%d .. %s:%d", firstFile, firstLine, lastFile, lastLine)
		}
		return firstFile + " .. " + lastFile
	}
	if firstLine > 0 && lastLine > firstLine {
		return fmt.Sprintf("%s:%d-%d", firstFile, firstLine, lastLine)
	}
	if firstLine > 0 {
		return fmt.Sprintf("%s:%d", firstFile, firstLine)
	}
	return firstFile
}

// selectedCodeContext formats the active code selection with its exact file:line range
// and diff/commit origin for agent prompts.
func (a *App) selectedCodeContext() string {
	if !a.sel.active {
		return ""
	}
	snippet := strings.Trim(a.selectedText(), "\r\n")
	if strings.TrimSpace(snippet) == "" {
		return ""
	}
	loc := a.selectedLocationLabel()
	origin := ""
	if a.showCommitsSidebar || a.opts.Source == changeset.SourceShow {
		if a.commitShort != "" {
			origin = " (commit " + a.commitShort + ")"
		}
	} else if a.opts.Label != "" {
		origin = " (" + a.opts.Label + ")"
	}
	if loc != "" {
		return fmt.Sprintf("Selected `%s`%s:\n```\n%s\n```", loc, origin, snippet)
	}
	return fmt.Sprintf("Selected snippet%s:\n```\n%s\n```", origin, snippet)
}

func (a *App) copySelection() bool {
	txt := a.selectedText()
	if txt == "" {
		return false
	}
	_ = copyToClipboard(txt)
	nLines := strings.Count(txt, "\n") + 1
	a.statusMsg = fmt.Sprintf("copied %d line%s (%d chars)", nLines, pluralS(nLines), len(txt))
	return true
}

func (a *App) applySelectionHighlight() {
	if !a.sel.active || len(a.codeRows) == 0 {
		return
	}
	if !a.sel.inHeader && a.scrollY != a.sel.lastScrollY {
		dy := a.scrollY - a.sel.lastScrollY
		a.sel.anchorY -= dy
		a.sel.headY -= dy
		if a.sel.dragMode == 1 {
			a.sel.wordAnchorY -= dy
		}
		a.sel.lastScrollY = a.scrollY
	}
	y0, x0, y1, x1 := a.sel.normalized()
	bg := a.theme.SidebarSel
	fs, isFast := a.screen.(*fastScreen)
	diffTop := a.diffTopY()
	for _, r := range a.codeRows {
		inLineRange := a.sel.lineRangeAll && a.sel.blockFile != "" && r.filePath == a.sel.blockFile &&
			r.side == a.sel.side && r.lineNum >= a.sel.blockMinNum && r.lineNum <= a.sel.blockMaxNum
		inBlock := inLineRange || (a.sel.blockFile != "" && !a.sel.lineRangeAll && r.filePath == a.sel.blockFile && r.kind == a.sel.blockKind &&
			r.lineNum >= a.sel.blockMinNum && r.lineNum <= a.sel.blockMaxNum)
		if !inBlock && (r.side != a.sel.side || r.y < y0 || r.y > y1) {
			continue
		}
		if !a.sel.inHeader && r.y < diffTop {
			continue
		}
		sx := r.startX
		ex := r.endX
		visLen := textDisplayWidth(expandTabs(r.text, a.opts.TabWidth)) - r.scroll
		if visLen < 0 {
			visLen = 0
		}
		if textEnd := r.startX + visLen; textEnd < ex {
			ex = textEnd
		}
		if !inBlock {
			if r.y == y0 && x0 > sx {
				sx = x0
			}
			if r.y == y1 && x1+1 < ex {
				ex = x1 + 1
			}
		}
		if sx >= ex {
			continue
		}
		if isFast {
			for x := sx; x < ex; x++ {
				fs.highlightCellBG(x, r.y, bg)
			}
		} else {
			for x := sx; x < ex; x++ {
				ch, comb, st, width := a.screen.GetContent(x, r.y)
				if width == 0 {
					if x == sx && x > 0 {
						lch, lcomb, lst, lw := a.screen.GetContent(x-1, r.y)
						if lw == 2 {
							a.screen.SetContent(x-1, r.y, lch, lcomb, lst.Background(bg))
						}
					}
					continue
				}
				if ch == 0 {
					ch = ' '
				}
				a.screen.SetContent(x, r.y, ch, comb, st.Background(bg))
			}
		}
	}
}
