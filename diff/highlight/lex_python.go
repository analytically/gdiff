package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	pyAllKeywords = map[string]bool{
		"False": true, "None": true, "True": true, "and": true, "as": true,
		"assert": true, "async": true, "await": true, "break": true,
		"class": true, "continue": true, "def": true, "del": true, "elif": true,
		"else": true, "except": true, "finally": true, "for": true, "from": true,
		"global": true, "if": true, "import": true, "in": true, "is": true,
		"lambda": true, "nonlocal": true, "not": true, "or": true,
		"pass": true, "raise": true, "return": true, "try": true,
		"while": true, "with": true, "yield": true,
	}

	pyBuiltinTypes = map[string]bool{
		"int": true, "str": true, "float": true, "bool": true, "bytes": true,
		"bytearray": true, "memoryview": true, "complex": true, "list": true,
		"tuple": true, "dict": true, "set": true, "frozenset": true, "object": true,
		"slice": true, "type": true,
	}

	pyBuiltinFuncs = map[string]bool{
		"abs": true, "aiter": true, "all": true, "anext": true, "any": true,
		"ascii": true, "bin": true, "breakpoint": true, "callable": true, "chr": true,
		"classmethod": true, "compile": true, "delattr": true, "dir": true, "divmod": true,
		"enumerate": true, "eval": true, "exec": true, "filter": true, "format": true,
		"getattr": true, "globals": true, "hasattr": true, "hash": true, "help": true,
		"hex": true, "id": true, "input": true, "isinstance": true, "issubclass": true,
		"iter": true, "len": true, "locals": true, "map": true, "max": true,
		"min": true, "next": true, "oct": true, "open": true, "ord": true,
		"pow": true, "print": true, "property": true, "range": true, "repr": true,
		"reversed": true, "round": true, "setattr": true, "sorted": true, "staticmethod": true,
		"sum": true, "super": true, "vars": true, "zip": true,
	}
)

const (
	pyTokNone uint8 = iota
	pyTokKeyword
	pyTokConst
	pyTokDef
	pyTokClass
	pyTokSelf
	pyTokBuiltinFunc
	pyTokBuiltinType
)

var pyIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(pyAllKeywords)+len(pyBuiltinTypes)+len(pyBuiltinFuncs)+2)
	for k := range pyBuiltinFuncs {
		m[k] = pyTokBuiltinFunc
	}
	for k := range pyBuiltinTypes {
		m[k] = pyTokBuiltinType
	}
	m["self"] = pyTokSelf
	m["cls"] = pyTokSelf
	for k := range pyAllKeywords {
		switch k {
		case "True", "False", "None":
			m[k] = pyTokConst
		case "def":
			m[k] = pyTokDef
		case "class":
			m[k] = pyTokClass
		default:
			m[k] = pyTokKeyword
		}
	}
	return m
}()

func matchPyStringPrefix(text string, i int) (prefixLen int, isRaw, isFmt bool) {
	if i > 0 && isFastIdentPart(text[i-1]) {
		return 0, false, false
	}
	n := len(text)
	if i+1 < n && (text[i+1] == '"' || text[i+1] == '\'') {
		switch text[i] {
		case 'r', 'R':
			return 1, true, false
		case 'f', 'F':
			return 1, false, true
		case 'b', 'B', 'u', 'U':
			return 1, false, false
		}
	}
	if i+2 < n && (text[i+2] == '"' || text[i+2] == '\'') {
		c0, c1 := text[i], text[i+1]
		if c0 >= 'A' && c0 <= 'Z' {
			c0 += 'a' - 'A'
		}
		if c1 >= 'A' && c1 <= 'Z' {
			c1 += 'a' - 'A'
		}
		switch {
		case (c0 == 'r' && c1 == 'f') || (c0 == 'f' && c1 == 'r'):
			return 2, true, true
		case (c0 == 'r' && c1 == 'b') || (c0 == 'b' && c1 == 'r'):
			return 2, true, false
		}
	}
	return 0, false, false
}

func pyTripleStateParams(in LexState) (quote byte, raw bool, ok bool) {
	switch in {
	case stateTripleDouble:
		return '"', false, true
	case stateTripleSingle:
		return '\'', false, true
	case statePyRawTripleDouble:
		return '"', true, true
	case statePyRawTripleSingle:
		return '\'', true, true
	default:
		return 0, false, false
	}
}

func pyTripleStateFor(quote byte, raw bool) LexState {
	if raw {
		if quote == '"' {
			return statePyRawTripleDouble
		}
		return statePyRawTripleSingle
	}
	if quote == '"' {
		return stateTripleDouble
	}
	return stateTripleSingle
}

// scanPyFStringExprEnd scans inside `{...}` of a Python f-string (supporting nested quotes & PEP 701 reused quotes).
func scanPyFStringExprEnd(text string, exprStart int) int {
	n := len(text)
	k := exprStart
	b := 1
	for k < n && b > 0 {
		c := text[k]
		if c == '#' {
			return n
		}
		if c == '"' || c == '\'' {
			q := c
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
			continue
		}
		if c == '{' {
			b++
		} else if c == '}' {
			b--
			if b == 0 {
				return k
			}
		}
		k++
	}
	return n
}

func scanPySingleLineStringEnd(text string, quoteIdx int, isFmt bool) int {
	n := len(text)
	q := text[quoteIdx]
	j := quoteIdx + 1
	for j < n {
		c := text[j]
		if c == q {
			return j + 1
		}
		// In Python's tokenizer, \" escapes the quote in both normal "..." and raw r"...".
		if c == '\\' && j+1 < n {
			j += 2
			continue
		}
		if isFmt && c == '{' {
			if j+1 < n && text[j+1] == '{' {
				j += 2
				continue
			}
			closeBrace := scanPyFStringExprEnd(text, j+1)
			if closeBrace >= n {
				return n
			}
			j = closeBrace + 1
			continue
		}
		j++
	}
	return n
}

func nextPyLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if q, _, ok := pyTripleStateParams(in); ok {
		// In Python's tokenizer, \" escapes a quote even in raw r"""...""" literals.
		end, closed := scanPyTripleQuote(text, 0, q)
		if !closed {
			return in
		}
		i = end
	}
	for i < n {
		ch := text[i]
		if ch == '#' {
			return StateNormal
		}
		pLen, isRaw, isFmt := matchPyStringPrefix(text, i)
		if pLen > 0 {
			i += pLen
			ch = text[i]
		}
		if ch == '"' || ch == '\'' {
			if i+2 < n && text[i+1] == ch && text[i+2] == ch {
				end, closed := scanPyTripleQuote(text, i+3, ch)
				if !closed {
					return pyTripleStateFor(ch, isRaw)
				}
				i = end
				continue
			}
			i = scanPySingleLineStringEnd(text, i, isFmt)
			continue
		}
		if isFastIdentStart(ch) {
			i++
			for i < n && isFastIdentPart(text[i]) {
				i++
			}
			continue
		}
		i++
	}
	return StateNormal
}

func highlightPyLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightPyLineStateInto(nil, text, pal, in, 0)
}

func highlightPyLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	if q, _, ok := pyTripleStateParams(in); ok {
		end, closed := scanPyTripleQuote(text, 0, q)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, in
		}
		i = end
	}

	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	afterDefOrClass := byte(0)
	isStmtStart := true

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// Python decorators: @dataclass, @pytest.mark.parametrize (only at statement start and never before string prefix `@r"""`).
		if isStmtStart && ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			if pLen, _, _ := matchPyStringPrefix(text, i+1); pLen == 0 {
				j := i + 2
				for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
					j++
				}
				if j >= n || (text[j] != '"' && text[j] != '\'') {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
					i = j
					isStmtStart = false
					continue
				}
			}
		}
		// Prefixed or plain strings (single-line & triple-quoted).
		var pLen int
		var isRaw, isFmt bool
		if ch == 'r' || ch == 'R' || ch == 'f' || ch == 'F' || ch == 'b' || ch == 'B' || ch == 'u' || ch == 'U' {
			pLen, isRaw, isFmt = matchPyStringPrefix(text, i)
		}
		if pLen > 0 || ch == '"' || ch == '\'' {
			isStmtStart = false
			strStart := i
			if pLen > 0 {
				spans = appendSpan(spans, n, Span{Start: i, End: i + pLen, FG: pal.Keyword})
				i += pLen
				strStart = i
			}
			q := text[i]
			if i+2 < n && text[i+1] == q && text[i+2] == q {
				end, closed := scanPyTripleQuote(text, i+3, q)
				if isFmt {
					spans = appendPyFStringRange(spans, text, strStart, i+3, end, pal, isRaw, canHighlightEsc, escFG, depth)
				} else {
					spans = appendSpan(spans, n, Span{Start: strStart, End: end, FG: pal.String})
				}
				if !closed {
					out = pyTripleStateFor(q, isRaw)
					break
				}
				i = end
				continue
			}
			strEnd := scanPySingleLineStringEnd(text, i, isFmt)
			if isFmt || (!isRaw && canHighlightEsc) {
				spans = appendPyFStringRange(spans, text, strStart, i+1, strEnd, pal, isRaw, canHighlightEsc, escFG, depth)
			} else {
				spans = appendSpan(spans, n, Span{Start: strStart, End: strEnd, FG: pal.String})
			}
			i = strEnd
			continue
		}
		// Numbers.
		if (ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.'))) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) || c == '.' {
					j++
					continue
				}
				if !isHex && (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			isStmtStart = false
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			afterDot := i > 0 && text[i-1] == '.'
			wasStmtStart := isStmtStart
			isStmtStart = false
			if afterDefOrClass != 0 {
				fg := pal.Func
				if afterDefOrClass == 'c' {
					fg = pal.Type
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				afterDefOrClass = 0
				i = j
				continue
			}
			var pyTok uint8
			if !afterDot && len(word) >= 2 && len(word) <= 12 {
				pyTok = pyIdentMap[word]
			}
			switch pyTok {
			case pyTokKeyword:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			case pyTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				i = j
				continue
			case pyTokDef:
				afterDefOrClass = 'd'
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			case pyTokClass:
				afterDefOrClass = 'c'
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			// Python 3.10+/3.12 soft keywords `match`, `case`, `type` only at statement start (never `type(x)` or `match = ...`).
			if !afterDot && wasStmtStart && (word == "match" || word == "case" || word == "type") {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n && text[k] != ':' && !(text[k] == '=' && (k+1 >= n || text[k+1] != '=')) {
					// Allow `case (x, y):` and whitespace-separated `match (x, y):`, while keeping `match(x)` / `type(x)` as calls.
					if text[k] != '(' || word == "case" || (word == "match" && k > j) {
						spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
						i = j
						continue
					}
				}
			}
			switch pyTok {
			case pyTokSelf:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				i = j
				continue
			case pyTokBuiltinFunc:
				if j < n && text[j] == '(' {
					fg := escFG
					if fg == tcell.ColorDefault {
						fg = pal.Func
					}
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
					i = j
					continue
				}
			case pyTokBuiltinType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if len(word) >= 5 && strings.HasPrefix(word, "__") && strings.HasSuffix(word, "__") {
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
		afterDefOrClass = 0
		isStmtStart = ch == ';'
		i++
	}
	return spans, out
}

func appendPyFStringRange(spans []Span, text string, strStart, bodyStart, strEnd int, pal Palette, isRaw, canHighlightEsc bool, escFG tcell.Color, depth int) []Span {
	n := len(text)
	isFmt := false
	// Check prefix before bodyStart for f/F.
	for p := strStart - 1; p >= 0 && p >= strStart-2 && isFastIdentStart(text[p]); p-- {
		if text[p] == 'f' || text[p] == 'F' {
			isFmt = true
		}
	}
	segStart := strStart
	j := bodyStart
	limit := strEnd
	if limit > bodyStart && (text[limit-1] == '"' || text[limit-1] == '\'') {
		if limit-bodyStart >= 3 && text[limit-2] == text[limit-1] && text[limit-3] == text[limit-1] && bodyStart >= strStart+3 {
			limit -= 3
		} else {
			limit--
		}
	}
	for j < limit {
		c := text[j]
		if c == '\\' && j+1 < limit {
			if !isRaw {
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
			j += 2
			continue
		}
		if isFmt && c == '{' {
			if j+1 < limit && text[j+1] == '{' {
				j += 2
				continue
			}
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 1, FG: pal.Accent})
			exprStart := j + 1
			k := min(scanPyFStringExprEnd(text[:limit], exprStart), limit)
			if k > exprStart && depth+1 < maxInterpDepth {
				// Strip optional format spec after top-level ':' inside f-string `{val:.2f}`.
				codeEnd := findPyFStringFormatColon(text[exprStart:k]) + exprStart
				mark := len(spans)
				spans, _ = highlightPyLineStateInto(spans, text[exprStart:codeEnd], pal, StateNormal, depth+1)
				shiftSpansFrom(spans, mark, exprStart)
				if codeEnd < k && canHighlightEsc {
					spans = appendSpan(spans, n, Span{Start: codeEnd, End: k, FG: escFG})
				}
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
	if strEnd > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: strEnd, FG: pal.String})
	}
	return spans
}

func findPyFStringFormatColon(expr string) int {
	depth := 0
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if c == '"' || c == '\'' {
			q := c
			i++
			for i < len(expr) && expr[i] != q {
				if expr[i] == '\\' && i+1 < len(expr) {
					i++
				}
				i++
			}
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 && (i+1 >= len(expr) || expr[i+1] != '=') {
				return i
			}
		}
	}
	return len(expr)
}
