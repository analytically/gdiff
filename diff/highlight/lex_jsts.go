package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	tsTypes = map[string]bool{
		"string": true, "number": true, "boolean": true, "any": true,
		"unknown": true, "never": true, "object": true, "symbol": true, "bigint": true,
	}

	jsKeywords = map[string]bool{
		"abstract": true, "accessor": true, "asserts": true, "async": true, "await": true,
		"break": true, "case": true, "catch": true, "class": true, "const": true,
		"continue": true, "debugger": true, "declare": true, "default": true, "delete": true,
		"do": true, "else": true, "enum": true, "export": true, "extends": true,
		"false": true, "finally": true, "for": true, "from": true, "function": true,
		"get": true, "if": true, "implements": true, "import": true, "in": true,
		"infer": true, "instanceof": true, "interface": true, "is": true, "keyof": true,
		"let": true, "module": true, "namespace": true, "new": true, "null": true,
		"of": true, "out": true, "override": true, "private": true, "protected": true,
		"public": true, "readonly": true, "return": true, "satisfies": true, "set": true,
		"static": true, "super": true, "switch": true, "this": true, "throw": true,
		"true": true, "try": true, "type": true, "typeof": true, "undefined": true,
		"unique": true, "using": true, "var": true, "void": true, "while": true,
		"with": true, "yield": true, "as": true,
	}

	jsRegexPrefixKeywords = map[string]bool{
		"return": true, "throw": true, "case": true, "in": true, "of": true,
		"typeof": true, "void": true, "delete": true, "await": true, "yield": true,
		"instanceof": true, "new": true, "else": true, "do": true,
	}
)

const (
	jsTokKindMask   uint8 = 0x07
	jsTokNone       uint8 = 0
	jsTokKeyword    uint8 = 1
	jsTokConst      uint8 = 2
	jsTokType       uint8 = 3
	jsFlagRegexPref uint8 = 1 << 4
)

var jsIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(jsKeywords)+len(tsTypes)+len(jsRegexPrefixKeywords))
	for k := range tsTypes {
		m[k] = jsTokType
	}
	for k := range jsKeywords {
		switch k {
		case "true", "false", "null", "undefined":
			m[k] = jsTokConst
		default:
			m[k] = jsTokKeyword
		}
	}
	for k := range jsRegexPrefixKeywords {
		m[k] |= jsFlagRegexPref
	}
	return m
}()

func scanJSNumberEnd(text string, i int) int {
	n := len(text)
	ch := text[i]
	isDigitStart := ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))
	isDotStart := ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.'))
	if !isDigitStart && !isDotStart {
		return i
	}
	isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
	seenDot := ch == '.'
	j := i + 1
	for j < n {
		c := text[j]
		if isFastIdentPart(c) {
			j++
			continue
		}
		if c == '.' && !seenDot && !isHex &&
			(j+1 >= n || (!isFastIdentStart(text[j+1]) && text[j+1] != '.')) {
			seenDot = true
			j++
			continue
		}
		if !isHex && (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
			j++
			continue
		}
		break
	}
	return j
}

func nextJSLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	switch in {
	case stateBlockComment:
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	case stateRawString:
		end, closed := scanJSTemplateEnd(text, 0)
		if !closed {
			return stateRawString
		}
		i = end
	}
	canRegex := true
	noRegexSlashFrom := n
	noRegexBracketFrom := n
	noJSXGT := false
	failedJSX := 0
	var jsxBraceMap map[int]int
	jsxBraceMapBuilt := false
	lastJSXGT := -2
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return StateNormal
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 < n {
				i = j + 2
				continue
			}
			return stateBlockComment
		}
		if ch == '/' && canRegex {
			var endRegex int
			var ok bool
			endRegex, ok, noRegexSlashFrom, noRegexBracketFrom = scanSlashRegexBounded(text, i, noRegexSlashFrom, noRegexBracketFrom)
			if ok {
				i = endRegex
				canRegex = false
				continue
			}
		}
		if (ch == '@' || ch == '#') && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '$') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '$') {
				j++
			}
			i = j
			canRegex = false
			continue
		}
		if ch == '<' && canRegex {
			if i+1 < n && text[i+1] == '>' {
				i += 2
				canRegex = true
				continue
			}
			if i+2 < n && text[i+1] == '/' && text[i+2] == '>' {
				i += 3
				canRegex = false
				continue
			}
			if !noJSXGT {
				if lastJSXGT != -2 && i+2 > lastJSXGT {
					noJSXGT = true
				} else {
					var endTag int
					var ok bool
					if jsxBraceMapBuilt {
						_, endTag, ok = probeJSXTagMapped(text, i, jsxBraceMap)
					} else {
						_, endTag, ok = probeJSXTag(text, i)
					}
					if ok {
						i = endTag
						canRegex = true
						continue
					}
					if lastJSXGT == -2 {
						lastJSXGT = strings.LastIndexByte(text, '>')
						if lastJSXGT < i+2 {
							noJSXGT = true
						}
					}
					if !noJSXGT && !jsxBraceMapBuilt {
						failedJSX++
						if failedJSX >= 4 {
							jsxBraceMap = precomputeJSXBraceMap(text, i)
							jsxBraceMapBuilt = true
						}
					}
				}
			}
		}
		if ch == '`' {
			end, closed := scanJSTemplateEnd(text, i+1)
			if !closed {
				return stateRawString
			}
			i = end
			canRegex = false
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			i = j
			canRegex = false
			continue
		}
		if (ch >= '0' && ch <= '9') || ch == '.' {
			if endNum := scanJSNumberEnd(text, i); endNum > i {
				i = endNum
				canRegex = false
				continue
			}
		}
		if isFastIdentStart(ch) || ch == '$' {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '$') {
				j++
			}
			afterDot := i > 0 && text[i-1] == '.'
			canRegex = !afterDot && jsRegexPrefixKeywords[text[i:j]]
			i = j
			continue
		}
		switch ch {
		case ')', ']':
			canRegex = false
		case '!':
			// Prefix `!` keeps canRegex=true; TS postfix non-null `a!` keeps canRegex=false.
		case '+', '-':
			if i+1 < n && text[i+1] == ch {
				i += 2
				canRegex = false
				continue
			}
			canRegex = true
		default:
			canRegex = true
		}
		i++
	}
	return StateNormal
}

func scanJSTemplateExprEnd(text string, exprStart int) int {
	return scanJSTemplateExprEndDepth(text, exprStart, 0)
}

func scanJSTemplateExprEndDepth(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	brace := 1
	canRegex := true
	noSlashFrom := n
	noBracketFrom := n
	for k < n && brace > 0 {
		ch := text[k]
		if ch == ' ' || ch == '\t' {
			k++
			continue
		}
		if ch == '/' && k+1 < n && text[k+1] == '/' {
			return n
		}
		if ch == '/' && k+1 < n && text[k+1] == '*' {
			k += 2
			for k+1 < n && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			if k+1 < n {
				k += 2
				continue
			}
			return n
		}
		if ch == '/' && canRegex {
			var endRe int
			var ok bool
			endRe, ok, noSlashFrom, noBracketFrom = scanSlashRegexBounded(text, k, noSlashFrom, noBracketFrom)
			if ok {
				k = endRe
				canRegex = false
				continue
			}
		}
		if ch == '\'' || ch == '"' {
			q := ch
			k++
			for k < n {
				if text[k] == '\\' && k+1 < n {
					k += 2
					continue
				}
				if text[k] == q {
					k++
					break
				}
				k++
			}
			canRegex = false
			continue
		}
		if ch == '`' {
			endInner, closed := scanJSTemplateEndDepth(text, k+1, depth+1)
			if !closed {
				return n
			}
			k = endInner
			canRegex = false
			continue
		}
		if isFastIdentStart(ch) || ch == '$' {
			s := k
			k++
			for k < n && (isFastIdentPart(text[k]) || text[k] == '$') {
				k++
			}
			word := text[s:k]
			canRegex = len(word) >= 2 && len(word) <= 10 && jsIdentMap[word]&exFlagRegex != 0
			continue
		}
		if endNum := scanJSNumberEnd(text, k); endNum > k {
			k = endNum
			canRegex = false
			continue
		}
		switch ch {
		case '{':
			brace++
			canRegex = true
		case '}':
			brace--
			if brace == 0 {
				return k
			}
			canRegex = true
		case ')', ']':
			canRegex = false
		default:
			canRegex = true
		}
		k++
	}
	return n
}

func scanJSTemplateEnd(text string, start int) (end int, closed bool) {
	return scanJSTemplateEndDepth(text, start, 0)
}

func scanJSTemplateEndDepth(text string, start, depth int) (end int, closed bool) {
	n := len(text)
	if depth > 24 {
		return n, false
	}
	for j := start; j < n; j++ {
		if text[j] == '\\' && j+1 < n {
			j++
			continue
		}
		if text[j] == '`' {
			return j + 1, true
		}
		if text[j] == '$' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanJSTemplateExprEndDepth(text, j+2, depth+1)
			if closeBrace >= n {
				return n, false
			}
			j = closeBrace
		}
	}
	return n, false
}

// scanSlashRegexBounded scans a `/pattern/flags` regex literal (shared by JS/TS and Ruby)
// in O(N) amortized time across a line.
func scanSlashRegexBounded(text string, start, noSlashFrom, noBracketCloseFrom int) (int, bool, int, int) {
	n := len(text)
	if start >= noSlashFrom || start+1 >= n || text[start] != '/' || text[start+1] == '/' || text[start+1] == '*' || text[start+1] == '>' {
		return 0, false, noSlashFrom, noBracketCloseFrom
	}
	inClass := false
	classOpen := -1
	unclassedStart := start + 1
	j := start + 1
	for j < n {
		c := text[j]
		if c == '\\' {
			if j+1 >= n {
				break
			}
			j += 2
			continue
		}
		if c == '[' {
			if !inClass {
				if j >= noBracketCloseFrom {
					return 0, false, noSlashFrom, noBracketCloseFrom
				}
				inClass = true
				classOpen = j
			}
			j++
			continue
		}
		if c == ']' && inClass {
			inClass = false
			unclassedStart = j + 1
			j++
			continue
		}
		if c == '/' && !inClass {
			if j == start+1 {
				return 0, false, noSlashFrom, noBracketCloseFrom
			}
			j++
			for j < n && ((text[j] >= 'a' && text[j] <= 'z') || (text[j] >= 'A' && text[j] <= 'Z')) {
				j++
			}
			return j, true, noSlashFrom, noBracketCloseFrom
		}
		j++
	}
	if inClass {
		if classOpen >= 0 && classOpen < noBracketCloseFrom {
			noBracketCloseFrom = classOpen
		}
	} else {
		if unclassedStart < noSlashFrom {
			noSlashFrom = unclassedStart
		}
		if classOpen >= 0 && unclassedStart >= noSlashFrom && classOpen < noBracketCloseFrom {
			noBracketCloseFrom = classOpen
		}
	}
	return 0, false, noSlashFrom, noBracketCloseFrom
}

func highlightJSLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightJSLineStateInto(nil, text, pal, in, 0)
}

func highlightJSLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	switch in {
	case stateBlockComment:
		var open bool
		var cSpans []Span
		cSpans, i, open = consumeBlockCommentPrefix(text, pal)
		if len(cSpans) > 0 {
			spans = appendSpan(spans, n, cSpans[0])
		}
		if open {
			return spans, stateBlockComment
		}
	case stateRawString:
		var closed bool
		spans, i, closed = appendJSTemplateBody(spans, text, 0, 0, pal, depth)
		if !closed {
			return spans, stateRawString
		}
	}

	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	canRegex := true
	noRegexSlashFrom := n
	noRegexBracketFrom := n
	noJSXGT := false
	failedJSX := 0
	var jsxBraceMap map[int]int
	jsxBraceMapBuilt := false
	lastJSXGT := -2

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			} else {
				out = stateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// JS/TS Regex literal /pattern/flags.
		if ch == '/' && canRegex {
			var endRegex int
			var ok bool
			endRegex, ok, noRegexSlashFrom, noRegexBracketFrom = scanSlashRegexBounded(text, i, noRegexSlashFrom, noRegexBracketFrom)
			if ok {
				fg := escFG
				if fg == tcell.ColorDefault {
					fg = pal.String
				}
				spans = appendSpan(spans, n, Span{Start: i, End: endRegex, FG: fg})
				i = endRegex
				canRegex = false
				continue
			}
		}
		// Decorators @Component and private fields #secret.
		if (ch == '@' || ch == '#') && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '$') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '$') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			canRegex = false
			continue
		}
		// JSX/TSX fragment <> / </> or tag <div prop="x"> / </Card>.
		if ch == '<' && canRegex {
			if i+1 < n && text[i+1] == '>' {
				spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Muted})
				i += 2
				canRegex = true
				continue
			}
			if i+2 < n && text[i+1] == '/' && text[i+2] == '>' {
				spans = appendSpan(spans, n, Span{Start: i, End: i + 3, FG: pal.Muted})
				i += 3
				canRegex = false
				continue
			}
			if depth < maxInterpDepth && !noJSXGT {
				if lastJSXGT != -2 && i+2 > lastJSXGT {
					noJSXGT = true
				} else {
					var nextSpans []Span
					var nextIdx int
					var ok bool
					if jsxBraceMapBuilt {
						nextSpans, nextIdx, ok = tryScanJSXTagMapped(spans, text, i, pal, depth, jsxBraceMap)
					} else {
						nextSpans, nextIdx, ok = tryScanJSXTag(spans, text, i, pal, depth)
					}
					if ok {
						spans = nextSpans
						i = nextIdx
						canRegex = true
						continue
					}
					if lastJSXGT == -2 {
						lastJSXGT = strings.LastIndexByte(text, '>')
						if lastJSXGT < i+2 {
							noJSXGT = true
						}
					}
					if !noJSXGT && !jsxBraceMapBuilt {
						failedJSX++
						if failedJSX >= 4 {
							jsxBraceMap = precomputeJSXBraceMap(text, i)
							jsxBraceMapBuilt = true
						}
					}
				}
			}
		}
		// Template literal `... ${expr} ...`
		if ch == '`' {
			var closed bool
			spans, i, closed = appendJSTemplateBody(spans, text, i, i+1, pal, depth)
			if !closed {
				out = stateRawString
				break
			}
			canRegex = false
			continue
		}
		// Single or double-quoted string with escape highlighting.
		if ch == '"' || ch == '\'' {
			q := ch
			segStart := i
			j := i + 1
			for j < n {
				if text[j] == q {
					j++
					break
				}
				if text[j] == '\\' {
					escEnd := scanUnicodeBraceOrHexEscape(text, j)
					if canHighlightEsc {
						if j > segStart {
							spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
						}
						spans = appendSpan(spans, n, Span{Start: j, End: escEnd, FG: escFG})
						segStart = escEnd
					}
					j = escEnd
					continue
				}
				j++
			}
			if j > n {
				j = n
			}
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			i = j
			canRegex = false
			continue
		}
		// Numbers.
		if (ch >= '0' && ch <= '9') || ch == '.' {
			if endNum := scanJSNumberEnd(text, i); endNum > i {
				spans = appendSpan(spans, n, Span{Start: i, End: endNum, FG: pal.Number})
				i = endNum
				canRegex = false
				continue
			}
		}
		// Identifiers, keywords, TS types, functions, PascalCase classes/components.
		if isFastIdentStart(ch) || ch == '$' {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '$') {
				j++
			}
			word := text[i:j]
			afterDot := i > 0 && text[i-1] == '.'
			var tok uint8
			if !afterDot && len(word) >= 2 && len(word) <= 10 {
				tok = jsIdentMap[word]
			}
			canRegex = tok&jsFlagRegexPref != 0
			switch tok & jsTokKindMask {
			case jsTokKeyword:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			case jsTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				i = j
				continue
			case jsTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if len(word) > 1 && word[0] >= 'A' && word[0] <= 'Z' {
				fg := pal.Type
				if isAllCapsMacro(word) {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			i = j
			continue
		}
		switch ch {
		case ')', ']':
			canRegex = false
		case '!':
			// Prefix `!` keeps canRegex=true; TS postfix `a!` keeps canRegex=false.
		case '+', '-':
			if i+1 < n && text[i+1] == ch {
				i += 2
				canRegex = false
				continue
			}
			canRegex = true
		default:
			canRegex = true
		}
		i++
	}
	return spans, out
}

func appendJSTemplateBody(spans []Span, text string, openStart, scanStart int, pal Palette, depth int) ([]Span, int, bool) {
	n := len(text)
	end, closed := scanJSTemplateEnd(text, scanStart)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := openStart
	j := scanStart
	limit := end
	if closed && limit > scanStart {
		limit--
	}
	for j < limit {
		c := text[j]
		if c == '\\' {
			escEnd := min(scanUnicodeBraceOrHexEscape(text, j), limit)
			if canHighlightEsc {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: escEnd, FG: escFG})
				segStart = escEnd
			}
			j = escEnd
			continue
		}
		if c == '$' && j+1 < limit && text[j+1] == '{' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
			exprStart := j + 2
			k := scanJSTemplateExprEndDepth(text[:limit], exprStart, 1)
			if k > exprStart && depth+1 < maxInterpDepth {
				mark := len(spans)
				spans, _ = highlightJSLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
				shiftSpansFrom(spans, mark, exprStart)
			}
			if k < limit && text[k] == '}' {
				spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
				j = k + 1
				segStart = j
				continue
			}
			j = k
			segStart = j
			continue
		}
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans, end, closed
}

// probeJSXTag validates a single-line JSX tag without comments or unclosed templates.
func probeJSXTag(text string, start int) (closeIdx, endTag int, ok bool) {
	return probeJSXTagMapped(text, start, nil)
}

func precomputeJSXBraceMap(text string, start int) map[int]int {
	n := len(text)
	var stack []int
	matches := make(map[int]int)
	for j := start; j < n; {
		c := text[j]
		if c == '/' && j+1 < n && text[j+1] == '/' {
			break
		}
		if c == '/' && j+1 < n && text[j+1] == '*' {
			j += 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 < n {
				j += 2
				continue
			}
			break
		}
		if c == '`' {
			endTpl, closed := scanJSTemplateEnd(text, j+1)
			if !closed {
				break
			}
			j = endTpl
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			j++
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			continue
		}
		if c == '{' {
			stack = append(stack, j)
		} else if c == '}' && len(stack) > 0 {
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			matches[open] = j
		}
		j++
	}
	return matches
}

func probeJSXTagMapped(text string, start int, braceMap map[int]int) (closeIdx, endTag int, ok bool) {
	n := len(text)
	if start+2 >= n || text[start] != '<' {
		return 0, 0, false
	}
	isClose := text[start+1] == '/'
	nameStart := start + 1
	if isClose {
		nameStart++
	}
	if nameStart >= n || !isFastIdentStart(text[nameStart]) {
		return 0, 0, false
	}
	j := nameStart + 1
	for j < n && (isFastIdentPart(text[j]) || text[j] == '.' || text[j] == '-') {
		j++
	}
	if isClose {
		k := j
		for k < n && (text[k] == ' ' || text[k] == '\t') {
			k++
		}
		if k >= n || text[k] != '>' {
			return 0, 0, false
		}
		return k, k + 1, true
	}

	probe := j
	hasJSXMarker := probe < n && (text[probe] == '>' || (text[probe] == '/' && probe+1 < n && text[probe+1] == '>'))
	brace := 0
	closeIdx = -1
	selfClose := false
	for probe < n {
		c := text[probe]
		if c == '/' && probe+1 < n && (text[probe+1] == '/' || text[probe+1] == '*') {
			// Let main loop lex comments inside multiline/commented JSX tags accurately.
			return 0, 0, false
		}
		if c == '`' {
			endTpl, closed := scanJSTemplateEnd(text, probe+1)
			if !closed {
				return 0, 0, false
			}
			probe = endTpl
			hasJSXMarker = true
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			probe++
			for probe < n && text[probe] != q {
				if text[probe] == '\\' && probe+1 < n {
					probe++
				}
				probe++
			}
			if probe >= n {
				return 0, 0, false
			}
			hasJSXMarker = true
		} else if c == '{' {
			if brace == 0 && braceMap != nil {
				closeB, ok := braceMap[probe]
				if !ok {
					return 0, 0, false
				}
				probe = closeB + 1
				hasJSXMarker = true
				continue
			}
			brace++
			hasJSXMarker = true
		} else if c == '}' && brace > 0 {
			brace--
		} else if brace == 0 {
			if c == ',' || c == ';' || (c == '<' && (probe == 0 || text[probe-1] != '=')) {
				return 0, 0, false
			}
			if c == '=' && probe+1 < n && text[probe+1] != '>' {
				hasJSXMarker = true
			}
			if c == '/' && probe+1 < n && text[probe+1] == '>' {
				closeIdx = probe
				selfClose = true
				break
			}
			if c == '>' && (probe == 0 || text[probe-1] != '=') {
				closeIdx = probe
				break
			}
		}
		probe++
	}
	if closeIdx < 0 || !hasJSXMarker {
		return 0, 0, false
	}
	endTag = closeIdx + 1
	if selfClose {
		endTag = closeIdx + 2
	}
	if !selfClose && endTag < n && text[endTag] == '(' {
		return 0, 0, false
	}
	return closeIdx, endTag, true
}

func tryScanJSXTag(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int, bool) {
	return tryScanJSXTagMapped(spans, text, start, pal, depth, nil)
}

func tryScanJSXTagMapped(spans []Span, text string, start int, pal Palette, depth int, braceMap map[int]int) ([]Span, int, bool) {
	closeIdx, endTag, ok := probeJSXTagMapped(text, start, braceMap)
	if !ok {
		return spans, 0, false
	}
	n := len(text)
	isClose := text[start+1] == '/'
	nameStart := start + 1
	if isClose {
		nameStart++
	}
	j := nameStart + 1
	for j < n && (isFastIdentPart(text[j]) || text[j] == '.' || text[j] == '-') {
		j++
	}
	tagFG := pal.Keyword
	if text[nameStart] >= 'A' && text[nameStart] <= 'Z' {
		tagFG = pal.Type
	}
	spans = appendSpan(spans, n, Span{Start: start, End: nameStart, FG: pal.Muted})
	spans = appendSpan(spans, n, Span{Start: nameStart, End: j, FG: tagFG})
	if isClose {
		spans = appendSpan(spans, n, Span{Start: closeIdx, End: endTag, FG: pal.Muted})
		return spans, endTag, true
	}

	k := j
	for k < closeIdx {
		c := text[k]
		if c == '"' || c == '\'' {
			q := c
			m := k + 1
			for m < closeIdx && text[m] != q {
				if text[m] == '\\' && m+1 < closeIdx {
					m++
				}
				m++
			}
			if m < closeIdx {
				m++
			}
			spans = appendSpan(spans, n, Span{Start: k, End: m, FG: pal.String})
			k = m
			continue
		}
		if c == '{' {
			spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
			exprStart := k + 1
			m := min(scanJSTemplateExprEnd(text[:closeIdx], exprStart), closeIdx)
			if m > exprStart && depth+1 < maxInterpDepth {
				mark := len(spans)
				spans, _ = highlightJSLineStateInto(spans, text[exprStart:m], pal, StateNormal, depth+1)
				shiftSpansFrom(spans, mark, exprStart)
			}
			if m < closeIdx && text[m] == '}' {
				spans = appendSpan(spans, n, Span{Start: m, End: m + 1, FG: pal.Accent})
				k = m + 1
				continue
			}
			k = m
			continue
		}
		if isFastIdentStart(c) {
			m := k + 1
			for m < closeIdx && (isFastIdentPart(text[m]) || text[m] == '-' || text[m] == ':') {
				m++
			}
			spans = appendSpan(spans, n, Span{Start: k, End: m, FG: pal.Func})
			k = m
			continue
		}
		k++
	}
	spans = appendSpan(spans, n, Span{Start: closeIdx, End: endTag, FG: pal.Muted})
	return spans, endTag, true
}
