package highlight

import "github.com/gdamore/tcell/v2"

const bloodTokSoftKeyword uint8 = 5

var (
	bloodKeywords = map[string]bool{
		// Declarations & modules
		"namespace": true, "import": true, "export": true, "use": true,
		"pub": true, "fn": true, "struct": true, "enum": true,
		"trait": true, "impl": true, "type": true, "const": true,
		"let": true, "var": true, "service": true, "layer": true, "bundle": true,
		// Ownership & modifiers
		"mut": true, "move": true, "ref": true,
		"extern": true, "unsafe": true, "static": true, "shareable": true,
		// Effects & error handling
		"needs": true, "fails": true, "fail": true, "provide": true,
		"try": true, "catch": true, "defer": true, "errdefer": true,
		// Control flow & operators
		"if": true, "else": true, "match": true, "for": true, "in": true,
		"while": true, "loop": true, "break": true, "continue": true,
		"return": true, "recur": true, "where": true, "as": true, "is": true,
		"and": true, "or": true, "not": true,
		// Structured concurrency
		"fork": true, "race": true,
		// Built-in testing & verification
		"test": true, "prop": true, "verify": true,
		// Self & boolean/null-like constants
		"self": true, "Self": true,
		"true": true, "false": true, "none": true, "nil": true, "null": true,
	}

	// Contextual modifiers/constructs that are also valid identifier names
	// (e.g. functions, parameters, local bindings, struct fields).
	bloodSoftKeywords = map[string]bool{
		"own": true, "view": true, "scope": true,
	}

	bloodTypes = map[string]bool{
		"bool": true, "char": true, "str": true, "void": true, "never": true,
		"i8": true, "i16": true, "i32": true, "i64": true, "i128": true, "isize": true,
		"u8": true, "u16": true, "u32": true, "u64": true, "u128": true, "usize": true,
		"f16": true, "f32": true, "f64": true, "f128": true,
	}

	bloodIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(bloodKeywords)+len(bloodSoftKeywords)+len(bloodTypes))
		for k := range bloodTypes {
			m[k] = exTokType
		}
		for k := range bloodSoftKeywords {
			m[k] = bloodTokSoftKeyword
		}
		for k := range bloodKeywords {
			switch k {
			case "true", "false", "none", "nil", "null":
				m[k] = exTokConst
			case "Self":
				m[k] = exTokType
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()
)

func isBloodSoftKeyword(word, text string, i, j int, afterFnKw, wasAfterDot bool) bool {
	if afterFnKw || wasAfterDot {
		return false
	}
	n := len(text)
	k := j
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	switch word {
	case "own", "view":
		// Ownership/borrowing type modifier: `view Item`, `own [u8]`, `view str`, `own *T`.
		if k == j || k >= n {
			return false
		}
		c := text[k]
		if c == '[' || c == '(' || c == '*' {
			return true
		}
		if isFastIdentStart(c) {
			m := k + 1
			for m < n && isFastIdentPart(text[m]) {
				m++
			}
			switch text[k:m] {
			case "and", "or", "in", "is", "as":
				return false
			}
			return true
		}
		return false
	case "scope":
		// Reject expression/condition operands (`if scope {`, `while scope {`, `if x == scope {`).
		p := i - 1
		for p >= 0 && (text[p] == ' ' || text[p] == '\t') {
			p--
		}
		if p >= 0 {
			pc := text[p]
			switch pc {
			case '<', '&', '|', '+', '-', '*', '/', '%', '^', '!':
				return false
			case '>':
				if p == 0 || (text[p-1] != '=' && text[p-1] != '-') {
					return false
				}
			case '=':
				if p > 0 && (text[p-1] == '=' || text[p-1] == '!' || text[p-1] == '<' || text[p-1] == '>') {
					return false
				}
			}
			if isFastIdentPart(pc) {
				s := p
				for s > 0 && isFastIdentPart(text[s-1]) {
					s--
				}
				switch text[s : p+1] {
				case "if", "while", "match", "for", "in", "and", "or", "not", "is", "as":
					return false
				}
			}
		}
		// Structured concurrency block: `scope { ... }` or `scope name { ... }`.
		if k < n && text[k] == '{' {
			return true
		}
		if k > j && k < n && isFastIdentStart(text[k]) {
			m := k + 1
			for m < n && isFastIdentPart(text[m]) {
				m++
			}
			for m < n && (text[m] == ' ' || text[m] == '\t') {
				m++
			}
			return m < n && text[m] == '{'
		}
		return false
	}
	return false
}

func matchBloodRawPrefix(text string, i int) (prefixEnd, hashes int, ok bool) {
	if i > 0 && isFastIdentPart(text[i-1]) {
		return 0, 0, false
	}
	n := len(text)
	j := i
	if text[j] == 'b' && j+1 < n && text[j+1] == 'r' {
		j += 2
	} else if text[j] == 'r' {
		j++
	} else {
		return 0, 0, false
	}
	h := 0
	for j < n && text[j] == '#' && h < 255 {
		h++
		j++
	}
	if j < n && text[j] == '"' {
		return j + 1, h, true
	}
	return 0, 0, false
}

func scanBloodByteStringEnd(text string, start int) int {
	n := len(text)
	j := start + 1
	for j < n {
		if text[j] == '\\' && j+1 < n {
			j += 2
			continue
		}
		if text[j] == '"' {
			return j + 1
		}
		j++
	}
	return n
}

func scanBloodInterpExprEnd(text string, exprStart, limit int) int {
	return scanBloodInterpExprEndDepth(text, exprStart, limit, 0)
}

func scanBloodInterpExprEndDepth(text string, exprStart, limit, depth int) int {
	if depth > 24 {
		return limit
	}
	k := exprStart
	b := 1
	for k < limit && b > 0 {
		c := text[k]
		if c == '/' && k+1 < limit && text[k+1] == '/' {
			return limit
		}
		if c == '@' && k+1 < limit && isFastIdentStart(text[k+1]) {
			j := k + 2
			for j < limit {
				if isFastIdentPart(text[j]) {
					j++
					continue
				}
				if text[j] == '.' && j+1 < limit && isFastIdentStart(text[j+1]) {
					j += 2
					continue
				}
				break
			}
			k = j
			continue
		}
		if c == 'r' && k+2 < limit && text[k+1] == '#' && isFastIdentStart(text[k+2]) && (k == 0 || !isFastIdentPart(text[k-1])) {
			j := k + 3
			for j < limit && isFastIdentPart(text[j]) {
				j++
			}
			k = j
			continue
		}
		if c == 'r' || c == 'b' {
			if bodyStart, hashes, ok := matchBloodRawPrefix(text[:limit], k); ok {
				end, closed := scanHashRawStringBody(text[:limit], bodyStart, hashes)
				if !closed {
					return limit
				}
				k = end
				continue
			}
			if c == 'b' && (k == 0 || !isFastIdentPart(text[k-1])) && k+1 < limit {
				if text[k+1] == '"' {
					k = scanBloodByteStringEnd(text[:limit], k+1)
					continue
				}
				if text[k+1] == '\'' {
					if endChar, ok := scanRustCharLiteral(text[:limit], k+1); ok {
						k = endChar
						continue
					}
				}
			}
		}
		if isFastIdentStart(c) && (k == 0 || !isFastIdentPart(text[k-1])) {
			j := k + 1
			for j < limit && isFastIdentPart(text[j]) {
				j++
			}
			k = j
			continue
		}
		if c == '"' {
			k = scanBloodDoubleStringEndDepth(text[:limit], k, depth+1)
			continue
		}
		if c == '\'' {
			if endChar, ok := scanRustCharLiteral(text[:limit], k); ok {
				k = endChar
				continue
			}
			k++
			continue
		}
		switch c {
		case '{':
			b++
		case '}':
			b--
			if b == 0 {
				return k
			}
		}
		k++
	}
	return limit
}

func scanBloodDoubleStringEnd(text string, start int) int {
	return scanBloodDoubleStringEndDepth(text, start, 0)
}

func scanBloodDoubleStringEndDepth(text string, start, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	j := start + 1
	for j < n {
		c := text[j]
		if c == '\\' && j+1 < n {
			j += 2
			continue
		}
		if c == '$' && j+1 < n {
			if text[j+1] == '$' {
				j += 2
				continue
			}
			if text[j+1] == '{' {
				k := scanBloodInterpExprEndDepth(text, j+2, n, depth+1)
				if k < n && text[k] == '}' {
					j = k + 1
					continue
				}
				return n
			}
		}
		if c == '"' {
			return j + 1
		}
		j++
	}
	return n
}

func nextBloodLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if hashes, ok := rustRawHashesFromState(in); ok {
		end, closed := scanHashRawStringBody(text, 0, hashes)
		if !closed {
			return in
		}
		i = end
	}
	for i < n {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return StateNormal
		}
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n {
				if isFastIdentPart(text[j]) {
					j++
					continue
				}
				if text[j] == '.' && j+1 < n && isFastIdentStart(text[j+1]) {
					j += 2
					continue
				}
				break
			}
			i = j
			continue
		}
		if ch == 'r' || ch == 'b' {
			if bodyStart, hashes, ok := matchBloodRawPrefix(text, i); ok {
				end, closed := scanHashRawStringBody(text, bodyStart, hashes)
				if !closed {
					return rustRawStateForHashes(hashes)
				}
				i = end
				continue
			}
			if ch == 'b' && (i == 0 || !isFastIdentPart(text[i-1])) && i+1 < n {
				if text[i+1] == '"' {
					i = scanBloodByteStringEnd(text, i+1)
					continue
				}
				if text[i+1] == '\'' {
					if endChar, ok := scanRustCharLiteral(text, i+1); ok {
						i = endChar
						continue
					}
				}
			}
		}
		if ch == '\'' {
			if endChar, ok := scanRustCharLiteral(text, i); ok {
				i = endChar
				continue
			}
			i++
			continue
		}
		if ch == '"' {
			i = scanBloodDoubleStringEnd(text, i)
			continue
		}
		if ch == 'r' && i+2 < n && text[i+1] == '#' && isFastIdentStart(text[i+2]) && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 3
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			i = j
			continue
		}
		if isFastIdentStart(ch) && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			i = j
			continue
		}
		i++
	}
	return StateNormal
}

func highlightBloodLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightBloodLineStateInto(nil, text, pal, in, 0)
}

func highlightBloodLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	if hashes, ok := rustRawHashesFromState(in); ok {
		end, closed := scanHashRawStringBody(text, 0, hashes)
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
	afterFnKw := false
	afterDot := false

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		// Line comments // and doc comments /// (Blood has no /* ... */ block comments).
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// Attributes: @derive, @http.get, @inline.
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n {
				if isFastIdentPart(text[j]) {
					j++
					continue
				}
				if text[j] == '.' && j+1 < n && isFastIdentStart(text[j+1]) {
					j += 2
					continue
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			afterFnKw = false
			afterDot = false
			i = j
			continue
		}
		// Raw strings: r"...", r#"..."#, br"...", br#"..."#, or byte strings/chars: b"...", b'x'.
		if ch == 'r' || ch == 'b' {
			if bodyStart, hashes, ok := matchBloodRawPrefix(text, i); ok {
				end, closed := scanHashRawStringBody(text, bodyStart, hashes)
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				afterFnKw = false
				afterDot = false
				if !closed {
					out = rustRawStateForHashes(hashes)
					break
				}
				i = end
				continue
			}
			if ch == 'b' && (i == 0 || !isFastIdentPart(text[i-1])) && i+1 < n {
				if text[i+1] == '"' {
					spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
					end := scanBloodByteStringEnd(text, i+1)
					spans = appendBloodByteStringRange(spans, text, i+1, end, pal, escFG, canHighlightEsc)
					afterFnKw = false
					afterDot = false
					i = end
					continue
				}
				if text[i+1] == '\'' {
					if endChar, ok := scanRustCharLiteral(text, i+1); ok {
						spans = appendSpan(spans, n, Span{Start: i, End: endChar, FG: pal.String})
						afterFnKw = false
						afterDot = false
						i = endChar
						continue
					}
				}
			}
		}
		// Character literal: 'a', '\n', '\'', '\u{1F600}'.
		if ch == '\'' {
			if endChar, ok := scanRustCharLiteral(text, i); ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endChar, FG: pal.String})
				afterFnKw = false
				afterDot = false
				i = endChar
				continue
			}
			afterFnKw = false
			afterDot = false
			i++
			continue
		}
		// Double-quoted string with escapes (\n, \xHH, \u{...}), $$ literal dollar, and $ident / ${expr} interpolation.
		if ch == '"' {
			end := scanBloodDoubleStringEnd(text, i)
			spans = appendBloodStringRange(spans, text, i, end, pal, escFG, canHighlightEsc, depth)
			afterFnKw = false
			afterDot = false
			i = end
			continue
		}
		// Numeric literals (dec, 0x, 0b, 0o, underscores, floats, exponents, optional type suffixes).
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) {
					j++
					continue
				}
				if c == '.' && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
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
			afterFnKw = false
			afterDot = false
			i = j
			continue
		}
		// Raw identifier: r#type, r#test, r#region.
		if ch == 'r' && i+2 < n && text[i+1] == '#' && isFastIdentStart(text[i+2]) && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 3
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			isMethodReceiver := afterFnKw && j < n && text[j] == '.'
			if (afterFnKw && !isMethodReceiver) || (j < n && text[j] == '(') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterFnKw = false
			} else if !isMethodReceiver {
				afterFnKw = false
			}
			afterDot = false
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			wasAfterDot := afterDot
			afterDot = false
			word := text[i:j]
			if len(word) >= 2 && len(word) <= 9 {
				switch bloodIdentMap[word] {
				case exTokKeyword:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
					afterFnKw = word == "fn"
					i = j
					continue
				case bloodTokSoftKeyword:
					if isBloodSoftKeyword(word, text, i, j, afterFnKw, wasAfterDot) {
						spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
						afterFnKw = false
						i = j
						continue
					}
				case exTokConst:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
					afterFnKw = false
					i = j
					continue
				case exTokType:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
					afterFnKw = false
					i = j
					continue
				}
			}
			// Method receiver in `fn Item.total(...)` stays Type while preserving afterFnKw for `total`.
			isMethodReceiver := afterFnKw && j < n && text[j] == '.'
			if (afterFnKw && !isMethodReceiver) || (j < n && text[j] == '(') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterFnKw = false
				i = j
				continue
			}
			if word[0] >= 'A' && word[0] <= 'Z' {
				fg := pal.Type
				if len(word) > 1 && isAllCapsMacro(word) {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				if !isMethodReceiver {
					afterFnKw = false
				}
				i = j
				continue
			}
			if !isMethodReceiver {
				afterFnKw = false
			}
			i = j
			continue
		}
		if !afterFnKw || ch != '.' {
			afterFnKw = false
		}
		afterDot = ch == '.'
		i++
	}
	return spans, out
}

func appendBloodByteStringRange(spans []Span, text string, start, end int, pal Palette, escFG tcell.Color, canHighlightEsc bool) []Span {
	n := len(text)
	segStart := start
	j := start
	if j < end && text[j] == '"' {
		j++
	}
	for j < end {
		if text[j] == '\\' {
			escEnd := min(scanUnicodeBraceOrHexEscape(text, j), end)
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
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans
}

func appendBloodStringRange(spans []Span, text string, start, end int, pal Palette, escFG tcell.Color, canHighlightEsc bool, depth int) []Span {
	n := len(text)
	segStart := start
	j := start
	if j < end && text[j] == '"' {
		j++
	}
	for j < end {
		c := text[j]
		if c == '\\' {
			escEnd := min(scanUnicodeBraceOrHexEscape(text, j), end)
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
		if c == '$' && j+1 < end {
			if text[j+1] == '$' {
				if canHighlightEsc {
					if j > segStart {
						spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
					}
					spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: escFG})
					segStart = j + 2
				}
				j += 2
				continue
			}
			if text[j+1] == '{' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanBloodInterpExprEnd(text, exprStart, end)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightBloodLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
					shiftSpansFrom(spans, mark, exprStart)
				}
				if k < end && text[k] == '}' {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
					j = k + 1
					segStart = j
					continue
				}
				j = k
				segStart = j
				continue
			}
			if isFastIdentStart(text[j+1]) {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				k := j + 2
				for k < end && isFastIdentPart(text[k]) {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.Accent})
				j = k
				segStart = j
				continue
			}
		}
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans
}
