package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

func resolveMarkdownFenceLang(lang string) langID {
	f := ResolveFenceLangFile(lang)
	if f == "" {
		return langNone
	}
	l := detectLangPath(f, fastExtLower(f))
	if l == langMarkdown {
		return langNone
	}
	return l
}

func sanitizeMarkdownSubState(lang langID, sub LexState) LexState {
	if lang == langNone || lang == langShell || lang == langMarkdown {
		return StateNormal
	}
	if uint32(sub) <= 0x1fff {
		return sub
	}
	switch sub.base() {
	case stateRustRaw:
		return rustRawStateForHashes(min(int(sub>>8), 31))
	case stateBlockComment:
		return stateBlockComment | LexState(uint32(min(int(sub>>8), 31))<<8)
	case stateLiteralTripleDouble:
		if lang == langScala {
			if ok, kind, braceDepth := unpackScalaStringState(sub); ok {
				return packScalaStringState(kind, min(braceDepth, 3))
			}
		}
		return StateNormal
	default:
		return StateNormal
	}
}

func packMarkdownFenceState(isTilde bool, fenceLen int, lang langID, sub LexState) LexState {
	fl := uint32(min(max(fenceLen, 3), 15))
	var tildeBit uint32
	if isTilde {
		tildeBit = 1 << 8
	}
	cleanSub := uint32(sanitizeMarkdownSubState(lang, sub)) & 0x1fff
	return stateMarkdownFence | LexState(tildeBit|(fl<<9)|((uint32(lang)&0x3f)<<13)|(cleanSub<<19))
}

func unpackMarkdownFenceState(st LexState) (isTilde bool, fenceLen int, lang langID, sub LexState) {
	v := uint32(st)
	isTilde = (v & (1 << 8)) != 0
	fenceLen = int((v >> 9) & 0xf)
	if fenceLen < 3 {
		fenceLen = 3
	}
	lang = langID((v >> 13) & 0x3f)
	sub = LexState((v >> 19) & 0x1fff)
	return isTilde, fenceLen, lang, sub
}

func matchMarkdownFenceCloser(text string, isTilde bool, minLen int) (ws, fenceEnd int, ok bool) {
	n := len(text)
	for ws < n && text[ws] == ' ' {
		ws++
	}
	if ws > 3 || ws >= n {
		return 0, 0, false
	}
	want := byte('`')
	if isTilde {
		want = '~'
	}
	if text[ws] != want {
		return 0, 0, false
	}
	j := ws
	for j < n && text[j] == want {
		j++
	}
	if j-ws < minLen {
		return 0, 0, false
	}
	fenceEnd = j
	for j < n {
		if text[j] != ' ' && text[j] != '\t' && text[j] != '\r' {
			return 0, 0, false
		}
		j++
	}
	return ws, fenceEnd, true
}

func matchMarkdownFenceOpener(text string) (ws, fenceEnd, langStart, langEnd int, isTilde bool, ok bool) {
	n := len(text)
	for ws < n && text[ws] == ' ' {
		ws++
	}
	if ws > 3 || ws+2 >= n {
		return 0, 0, 0, 0, false, false
	}
	fc := text[ws]
	if (fc != '`' && fc != '~') || text[ws+1] != fc || text[ws+2] != fc {
		return 0, 0, 0, 0, false, false
	}
	j := ws + 3
	for j < n && text[j] == fc {
		j++
	}
	fenceEnd = j
	if fc == '`' {
		for k := fenceEnd; k < n; k++ {
			if text[k] == '`' {
				return 0, 0, 0, 0, false, false
			}
		}
	}
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	langStart = j
	for j < n && (isFastIdentPart(text[j]) || text[j] == '+' || text[j] == '-' || text[j] == '#' || text[j] == '.') {
		j++
	}
	langEnd = j
	return ws, fenceEnd, langStart, langEnd, fc == '~', true
}

func nextMarkdownLexState(text string, in LexState) LexState {
	if len(text) == 0 {
		return emptyLineLexState(in)
	}
	if in.base() == stateMarkdownFence {
		isTilde, fenceLen, fenceLang, subIn := unpackMarkdownFenceState(in)
		if _, _, ok := matchMarkdownFenceCloser(text, isTilde, fenceLen); ok {
			return StateNormal
		}
		var subOut LexState
		if fenceLang != langNone && fenceLang != langShell {
			subOut = nextLangLexState(fenceLang, text, subIn)
		}
		return packMarkdownFenceState(isTilde, fenceLen, fenceLang, subOut)
	}
	if ws, fenceEnd, langStart, langEnd, isTilde, ok := matchMarkdownFenceOpener(text); ok {
		fenceLang := resolveMarkdownFenceLang(text[langStart:langEnd])
		return packMarkdownFenceState(isTilde, fenceEnd-ws, fenceLang, StateNormal)
	}
	return StateNormal
}

func highlightMarkdownLine(text string, pal Palette) []Span {
	spans, _ := highlightMarkdownLineState(text, pal, StateNormal)
	return spans
}

func highlightMarkdownLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, emptyLineLexState(in)
	}
	if in.base() == stateMarkdownFence {
		isTilde, fenceLen, fenceLang, subIn := unpackMarkdownFenceState(in)
		if ws, fenceEnd, ok := matchMarkdownFenceCloser(text, isTilde, fenceLen); ok {
			return appendSpan(nil, n, Span{Start: ws, End: fenceEnd, FG: pal.Muted}), StateNormal
		}
		if fenceLang == langNone {
			return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Type}), in
		}
		spans, subOut := highlightLangLineState(fenceLang, text, pal, subIn)
		return spans, packMarkdownFenceState(isTilde, fenceLen, fenceLang, subOut)
	}

	// Leading horizontal whitespace (CommonMark block starters allow at most 3 leading spaces, no tabs).
	ws := 0
	hasLeadingTab := false
	for ws < n && (text[ws] == ' ' || text[ws] == '\t') {
		if text[ws] == '\t' {
			hasLeadingTab = true
		}
		ws++
	}
	if ws >= n {
		return nil, StateNormal
	}
	canStartBlock := !hasLeadingTab && ws <= 3

	// 1. Horizontal rule: 3+ matching '-', '*', or '_' with only optional whitespace.
	if canStartBlock {
		if c := text[ws]; c == '-' || c == '*' || c == '_' {
			count := 0
			hrOK := true
			for j := ws; j < n; j++ {
				b := text[j]
				if b == c {
					count++
				} else if b != ' ' && b != '\t' {
					hrOK = false
					break
				}
			}
			if hrOK && count >= 3 {
				return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Muted}), StateNormal
			}
		}
	}

	// 2. Fenced code block delimiter (```go, ```mermaid, ~~~, etc.).
	if ws2, fenceEnd, langStart, langEnd, isTilde, ok := matchMarkdownFenceOpener(text); ok {
		spans := appendSpan(nil, n, Span{Start: ws2, End: fenceEnd, FG: pal.Muted})
		var fenceLang langID
		if langEnd > langStart {
			langStr := text[langStart:langEnd]
			fenceLang = resolveMarkdownFenceLang(langStr)
			fg := pal.Type
			if asciiEqualFold(langStr, "mermaid") {
				fg = pal.Keyword
			}
			spans = appendSpan(spans, n, Span{Start: langStart, End: langEnd, FG: fg, Bold: true})
		}
		if langEnd < n {
			spans = appendSpan(spans, n, Span{Start: langEnd, End: n, FG: pal.Muted})
		}
		return spans, packMarkdownFenceState(isTilde, fenceEnd-ws2, fenceLang, StateNormal)
	}

	// 3. ATX headings (# .. ###### followed by whitespace).
	if canStartBlock && text[ws] == '#' {
		j := ws + 1
		for j < n && text[j] == '#' && j-ws <= 6 {
			j++
		}
		hashes := j - ws
		if hashes <= 6 && j < n && (text[j] == ' ' || text[j] == '\t') {
			var fg tcell.Color
			switch hashes {
			case 1:
				fg = pal.Keyword
			case 2:
				fg = pal.Accent
			case 3:
				fg = pal.Type
			default:
				fg = pal.Func
			}
			spans := appendSpan(nil, n, Span{Start: ws, End: j, FG: fg, Bold: true})
			spans = appendSpan(spans, n, Span{Start: j, End: n, FG: fg, Bold: true})
			return spans, StateNormal
		}
	}

	// 4. GitHub-style alert callouts (> [!NOTE], > [!WARNING], ...) and blockquotes (> ...).
	if canStartBlock && text[ws] == '>' {
		j := ws + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		if j+4 < n && text[j] == '[' && text[j+1] == '!' {
			closeIdx := strings.IndexByte(text[j+2:], ']')
			if closeIdx > 0 {
				kind := text[j+2 : j+2+closeIdx]
				badgeFG, isAlert := markdownAlertColor(kind, pal)
				if isAlert {
					badgeEnd := j + 2 + closeIdx + 1
					spans := appendSpan(nil, n, Span{Start: 0, End: j, FG: pal.Muted})
					spans = appendSpan(spans, n, Span{Start: j, End: badgeEnd, FG: badgeFG, Bold: true})
					if badgeEnd < n {
						spans = highlightMarkdownInlineInto(spans, text, badgeEnd, n, pal, pal.FG, false, true, 0)
					}
					return spans, StateNormal
				}
			}
		}
		spans := appendSpan(nil, n, Span{Start: ws, End: ws + 1, FG: pal.Accent, Bold: true})
		return highlightMarkdownInlineInto(spans, text, ws+1, n, pal, pal.Muted, false, true, 0), StateNormal
	}

	// 5. List item (-, *, +, or 1. / 1)) with optional task checkbox ([ ], [x], [X]).
	if markerEnd, afterMarkerWS, ok := matchMarkdownListMarker(text, ws); ok {
		spans := appendSpan(nil, n, Span{Start: ws, End: markerEnd, FG: pal.Warning, Bold: true})
		contentStart := afterMarkerWS
		if contentStart+3 <= n && text[contentStart] == '[' &&
			(text[contentStart+1] == ' ' || text[contentStart+1] == 'x' || text[contentStart+1] == 'X') &&
			text[contentStart+2] == ']' && (contentStart+3 == n || text[contentStart+3] == ' ' || text[contentStart+3] == '\t') {
			boxEnd := contentStart + 3
			for boxEnd < n && (text[boxEnd] == ' ' || text[boxEnd] == '\t') {
				boxEnd++
			}
			bfg := pal.Muted
			if text[contentStart+1] != ' ' {
				bfg = pal.String
			}
			spans = appendSpan(spans, n, Span{Start: contentStart, End: boxEnd, FG: bfg, Bold: true})
			contentStart = boxEnd
		}
		return highlightMarkdownInlineInto(spans, text, contentStart, n, pal, pal.FG, false, false, 0), StateNormal
	}

	// 6. Table rows (lines starting with pipe delimiter after optional whitespace).
	if text[ws] == '|' {
		var spans []Span
		segStart := 0
		for i := 0; i < n; i++ {
			if text[i] == '\\' && i+1 < n {
				i++
				continue
			}
			if text[i] == '|' {
				if i > segStart {
					spans = appendMarkdownTableCell(spans, text, segStart, i, pal)
				}
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
				segStart = i + 1
			}
		}
		if segStart < n {
			spans = appendMarkdownTableCell(spans, text, segStart, n, pal)
		}
		return spans, StateNormal
	}

	return highlightMarkdownInlineInto(nil, text, 0, n, pal, pal.FG, false, false, 0), StateNormal
}

func markdownAlertColor(kind string, pal Palette) (tcell.Color, bool) {
	switch kind {
	case "NOTE":
		return pal.Accent, true
	case "TIP":
		return pal.String, true
	case "IMPORTANT":
		return pal.Keyword, true
	case "WARNING":
		return pal.Warning, true
	case "CAUTION":
		return pal.Error, true
	default:
		return 0, false
	}
}

func matchMarkdownListMarker(text string, ws int) (markerEnd, afterWS int, ok bool) {
	n := len(text)
	j := ws
	ch := text[j]
	if ch == '-' || ch == '*' || ch == '+' {
		j++
	} else if ch >= '0' && ch <= '9' {
		for j < n && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j >= n || (text[j] != '.' && text[j] != ')') {
			return 0, 0, false
		}
		j++
	} else {
		return 0, 0, false
	}
	if j >= n || (text[j] != ' ' && text[j] != '\t') {
		return 0, 0, false
	}
	markerEnd = j
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	return markerEnd, j, true
}

func appendMarkdownTableCell(spans []Span, text string, start, end int, pal Palette) []Span {
	a, b := start, end
	for a < b && (text[a] == ' ' || text[a] == '\t') {
		a++
	}
	for b > a && (text[b-1] == ' ' || text[b-1] == '\t') {
		b--
	}
	if b-a >= 3 {
		k := a
		if text[k] == ':' {
			k++
		}
		dashes := 0
		for k < b && text[k] == '-' {
			dashes++
			k++
		}
		if dashes >= 3 && (k == b || (k+1 == b && text[k] == ':')) {
			n := len(text)
			dStart := a
			if text[a] == ':' {
				spans = appendSpan(spans, n, Span{Start: a, End: a + 1, FG: pal.Accent, Bold: true})
				dStart++
			}
			dEnd := b
			if text[b-1] == ':' {
				dEnd--
			}
			spans = appendSpan(spans, n, Span{Start: dStart, End: dEnd, FG: pal.Muted})
			if text[b-1] == ':' {
				spans = appendSpan(spans, n, Span{Start: b - 1, End: b, FG: pal.Accent, Bold: true})
			}
			return spans
		}
	}
	return highlightMarkdownInlineInto(spans, text, start, end, pal, pal.FG, false, false, 0)
}

func scanMarkdownCodeSpan(text string, i, end int) (tokEnd int, ok bool) {
	ticks := 1
	for i+ticks < end && text[i+ticks] == '`' {
		ticks++
	}
	for j := i + ticks; j+ticks <= end; {
		if text[j] != '`' {
			j++
			continue
		}
		run := 1
		for j+run < end && text[j+run] == '`' {
			run++
		}
		if run == ticks {
			return j + ticks, true
		}
		j += run
	}
	return i + ticks, false
}

// findMarkdownEmphasisClose finds a closing 1- or 2-char delimiter (`*`, `_`, `~`) while skipping
// backslash escapes and inline backtick code spans, and not matching `**` when searching for single `*`.
func findMarkdownEmphasisClose(text string, openIdx, end int, delim byte, count int) int {
	j := openIdx + count
	for j+count <= end {
		c := text[j]
		if c == '\\' && j+1 < end {
			j += 2
			continue
		}
		if c == '`' {
			nextIdx, _ := scanMarkdownCodeSpan(text, j, end)
			j = nextIdx
			continue
		}
		if c == delim {
			run := 1
			for j+run < end && text[j+run] == delim {
				run++
			}
			if count == 2 && run >= 2 && j > openIdx+2 {
				closeAt := j + (run - 2)
				if delim == '_' && closeAt+2 < end && isFastIdentPart(text[closeAt+2]) {
					j += run
					continue
				}
				return closeAt
			}
			if count == 1 && run == 1 && j > openIdx+1 && text[j-1] != ' ' {
				if delim == '_' && j+1 < end && isFastIdentPart(text[j+1]) {
					j++
					continue
				}
				return j
			}
			j += run
			continue
		}
		j++
	}
	return -1
}

// scanMarkdownLink scans `[label](url)` or `![alt](url)` with balanced `[...]` and `(...)`.
func scanMarkdownLink(text string, brOpen, end int) (labelEnd, urlStart, tokEnd int, ok bool) {
	depth := 1
	j := brOpen + 1
	for j < end && depth > 0 {
		c := text[j]
		if c == '\\' && j+1 < end {
			j += 2
			continue
		}
		if c == '`' {
			nextIdx, _ := scanMarkdownCodeSpan(text, j, end)
			j = nextIdx
			continue
		}
		if c == '[' {
			depth++
		} else if c == ']' {
			depth--
			if depth == 0 {
				break
			}
		}
		j++
	}
	if depth != 0 || j+2 >= end || text[j+1] != '(' {
		return 0, 0, 0, false
	}
	labelEnd = j
	urlStart = j + 2
	pDepth := 1
	k := urlStart
	for k < end && pDepth > 0 {
		c := text[k]
		if c == '\\' && k+1 < end {
			k += 2
			continue
		}
		if c == '(' {
			pDepth++
		} else if c == ')' {
			pDepth--
			if pDepth == 0 {
				break
			}
		}
		k++
	}
	if pDepth != 0 || k == urlStart {
		return 0, 0, 0, false
	}
	return labelEnd, urlStart, k + 1, true
}

func precomputeMarkdownLinkMaps(text string, start, end int) (map[int]int, map[int]int) {
	var brStack []int
	var parenStack []int
	var brMatches map[int]int
	var parenMatches map[int]int
	for j := start; j < end; {
		c := text[j]
		if c == '\\' && j+1 < end {
			j += 2
			continue
		}
		if c == '`' {
			nextIdx, _ := scanMarkdownCodeSpan(text, j, end)
			j = nextIdx
			continue
		}
		if c == '[' {
			brStack = append(brStack, j)
		} else if c == ']' && len(brStack) > 0 {
			open := brStack[len(brStack)-1]
			brStack = brStack[:len(brStack)-1]
			if brMatches == nil {
				brMatches = make(map[int]int)
			}
			brMatches[open] = j
		} else if c == '(' {
			parenStack = append(parenStack, j)
		} else if c == ')' && len(parenStack) > 0 {
			open := parenStack[len(parenStack)-1]
			parenStack = parenStack[:len(parenStack)-1]
			if parenMatches == nil {
				parenMatches = make(map[int]int)
			}
			parenMatches[open] = j
		}
		j++
	}
	return brMatches, parenMatches
}

func highlightMarkdownInlineInto(spans []Span, text string, start, end int, pal Palette, baseFG tcell.Color, baseBold, baseItalic bool, depth int) []Span {
	if start >= end {
		return spans
	}
	n := len(text)
	emitBase := baseBold || baseItalic || baseFG != pal.FG
	plainStart := start
	flushPlain := func(to int) {
		if emitBase && to > plainStart {
			spans = appendSpan(spans, n, Span{Start: plainStart, End: to, FG: baseFG, Bold: baseBold, Italic: baseItalic})
		}
	}

	const (
		noCloseTilde2 uint8 = 1 << iota
		noCloseStar2
		noCloseUnder2
		noCloseStar1
		noCloseUnder1
	)
	var noCloseMask uint8
	noLinkBracket := false
	noLinkParen := false
	noAutoGT := false
	failedLinks := 0
	var bracketMap map[int]int
	var parenMap map[int]int
	bracketMapBuilt := false

	for i := start; i < end; {
		b := text[i]
		if b == '\\' && i+1 < end {
			i += 2
			continue
		}
		// Inline code: `...` or ``...``
		if b == '`' {
			tokEnd, ok := scanMarkdownCodeSpan(text, i, end)
			if ok {
				flushPlain(i)
				spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: pal.Number, Bold: baseBold, Italic: baseItalic})
				i = tokEnd
				plainStart = i
				continue
			}
			i = tokEnd
			continue
		}
		// GFM Strikethrough: ~~...~~
		if b == '~' && i+1 < end && text[i+1] == '~' && noCloseMask&noCloseTilde2 == 0 {
			if closePos := findMarkdownEmphasisClose(text, i, end, '~', 2); closePos >= 0 {
				flushPlain(i)
				tokEnd := closePos + 2
				if depth < 4 {
					spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
					spans = highlightMarkdownInlineInto(spans, text, i+2, closePos, pal, pal.Muted, baseBold, baseItalic, depth+1)
					spans = appendSpan(spans, n, Span{Start: closePos, End: tokEnd, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
				} else {
					spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
				}
				i = tokEnd
				plainStart = i
				continue
			}
			noCloseMask |= noCloseTilde2
		}
		// Bold: **...** or word-bounded __...__
		if (b == '*' || (b == '_' && (i == 0 || !isFastIdentPart(text[i-1])))) && i+1 < end && text[i+1] == b {
			bit := noCloseStar2
			if b == '_' {
				bit = noCloseUnder2
			}
			if noCloseMask&bit == 0 {
				if closePos := findMarkdownEmphasisClose(text, i, end, b, 2); closePos >= 0 {
					flushPlain(i)
					tokEnd := closePos + 2
					if depth < 4 && strings.ContainsAny(text[i+2:closePos], "`*[~_<") {
						var probe []Span
						probe = highlightMarkdownInlineInto(probe, text, i+2, closePos, pal, pal.Number, true, baseItalic, depth+1)
						if len(probe) > 1 || (len(probe) == 1 && (probe[0].Start != i+2 || probe[0].End != closePos || probe[0].FG != pal.Number || probe[0].Italic != baseItalic || probe[0].Underline)) {
							spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Number, Bold: true, Italic: baseItalic})
							for _, sp := range probe {
								spans = appendSpan(spans, n, sp)
							}
							spans = appendSpan(spans, n, Span{Start: closePos, End: tokEnd, FG: pal.Number, Bold: true, Italic: baseItalic})
							i = tokEnd
							plainStart = i
							continue
						}
					}
					spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: pal.Number, Bold: true, Italic: baseItalic})
					i = tokEnd
					plainStart = i
					continue
				}
				noCloseMask |= bit
			}
		}
		// Italic: *...* or word-bounded _..._
		if (b == '*' || (b == '_' && (i == 0 || !isFastIdentPart(text[i-1])))) && i+1 < end && text[i+1] != ' ' && text[i+1] != b {
			bit := noCloseStar1
			if b == '_' {
				bit = noCloseUnder1
			}
			if noCloseMask&bit == 0 {
				if closePos := findMarkdownEmphasisClose(text, i, end, b, 1); closePos >= 0 {
					flushPlain(i)
					tokEnd := closePos + 1
					if depth < 4 && strings.ContainsAny(text[i+1:closePos], "`*[~_<") {
						spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: baseFG, Bold: baseBold, Italic: true})
						spans = highlightMarkdownInlineInto(spans, text, i+1, closePos, pal, baseFG, baseBold, true, depth+1)
						spans = appendSpan(spans, n, Span{Start: closePos, End: tokEnd, FG: baseFG, Bold: baseBold, Italic: true})
					} else {
						spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: baseFG, Bold: baseBold, Italic: true})
					}
					i = tokEnd
					plainStart = i
					continue
				}
				noCloseMask |= bit
			}
		}
		// Image ![alt](url) or Link [label](url) with balanced brackets and URL parens.
		if !noLinkBracket && !noLinkParen && ((b == '!' && i+1 < end && text[i+1] == '[') || b == '[') {
			brOpen := i
			if b == '!' {
				brOpen++
			}
			if brOpen+3 < end {
				var mid, urlStart, tokEnd int
				var ok bool
				if bracketMapBuilt {
					if closeBr, exists := bracketMap[brOpen]; exists {
						if closeBr+2 < end && text[closeBr+1] == '(' {
							if closeParen, hasParen := parenMap[closeBr+1]; hasParen && closeParen > closeBr+2 {
								mid, urlStart, tokEnd, ok = closeBr, closeBr+2, closeParen+1, true
							}
						}
					}
				} else {
					mid, urlStart, tokEnd, ok = scanMarkdownLink(text, brOpen, end)
					if !ok {
						if strings.IndexByte(text[brOpen+1:end], ']') < 0 {
							noLinkBracket = true
						} else if strings.IndexByte(text[brOpen+2:end], ')') < 0 {
							noLinkParen = true
						} else {
							failedLinks++
							if failedLinks >= 4 {
								bracketMap, parenMap = precomputeMarkdownLinkMaps(text, brOpen, end)
								bracketMapBuilt = true
							}
						}
					}
				}
				if ok && (b == '!' || mid > brOpen+1) {
					flushPlain(i)
					if b == '!' {
						spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword, Bold: true})
					}
					if mid > brOpen+1 {
						spans = appendSpan(spans, n, Span{Start: brOpen + 1, End: mid, FG: pal.Accent, Bold: baseBold, Italic: baseItalic, Underline: true})
					}
					spans = appendSpan(spans, n, Span{Start: urlStart, End: tokEnd - 1, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
					i = tokEnd
					plainStart = i
					continue
				}
			}
		}
		// Autolink: <https://...> or <http://...> or <mailto:...>
		if !noAutoGT && b == '<' && i+8 < end {
			rest := text[i+1 : end]
			if strings.HasPrefix(rest, "https://") || strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "mailto:") {
				gt := -1
				hitBreak := false
				for k := 0; k < len(rest); k++ {
					rc := rest[k]
					if rc == '>' {
						gt = k
						break
					}
					if rc == ' ' || rc == '\t' || rc == '<' {
						hitBreak = true
						break
					}
				}
				if gt < 0 && !hitBreak {
					noAutoGT = true
				} else if gt > 0 {
					flushPlain(i)
					tokEnd := i + 1 + gt + 1
					spans = appendSpan(spans, n, Span{Start: i + 1, End: tokEnd - 1, FG: pal.Accent, Bold: baseBold, Italic: baseItalic, Underline: true})
					i = tokEnd
					plainStart = i
					continue
				}
			}
		}
		i++
	}
	flushPlain(end)
	return spans
}
