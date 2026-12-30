package highlight

import (
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

const (
	// stateScalaInterpTriple marks an open interpolated triple-quoted string (s""", raw""", sql""", ...).
	stateScalaInterpTriple LexState = stateLiteralTripleDouble | (1 << 8)
	// stateScalaFmtTriple marks an open f"""...""" formatted interpolated triple-quoted string.
	stateScalaFmtTriple LexState = stateLiteralTripleDouble | (2 << 8)
)

const scalaTokSoftKeyword uint8 = 5

var (
	scalaKeywords = map[string]bool{
		// Scala 2 + Scala 3 hard keywords
		"abstract": true, "case": true, "catch": true, "class": true, "def": true,
		"do": true, "else": true, "enum": true, "export": true, "extends": true,
		"false": true, "final": true, "finally": true, "for": true, "forSome": true,
		"given": true, "if": true, "implicit": true, "import": true, "lazy": true,
		"macro": true, "match": true, "new": true, "null": true, "object": true,
		"override": true, "package": true, "private": true, "protected": true, "return": true,
		"sealed": true, "super": true, "then": true, "this": true, "throw": true,
		"trait": true, "true": true, "try": true, "type": true, "val": true,
		"var": true, "while": true, "with": true, "yield": true,
	}

	scalaSoftKeywords = [...]string{
		"as", "consume", "derives", "end", "erased", "extension", "infix",
		"inline", "into", "opaque", "open", "throws", "tracked", "transparent",
		"update", "using",
	}

	scalaIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(scalaKeywords)+len(scalaSoftKeywords))
		for k := range scalaKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		for _, k := range scalaSoftKeywords {
			m[k] = scalaTokSoftKeyword
		}
		return m
	}()
)

func scalaTripleStateInfo(st LexState) (isTriple, interp, isFmt bool) {
	if st.base() != stateLiteralTripleDouble {
		return false, false, false
	}
	switch st >> 8 {
	case 1:
		return true, true, false
	case 2:
		return true, true, true
	default:
		return true, false, false
	}
}

func scanScalaBacktickEnd(text string, i int) int {
	n := len(text)
	j := i + 1
	for j < n {
		if text[j] == '`' {
			return j + 1
		}
		j++
	}
	return n
}

func scanScalaCharLiteral(text string, i int) (int, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '\'' {
		return i, false
	}
	if text[i+1] == '\\' {
		if i+2 >= n {
			return i, false
		}
		c := text[i+2]
		if c == 'u' {
			// Unicode escape \uXXXX (Scala also allows multiple 'u's like \uuXXXX, keep bounded).
			j := i + 3
			for j < n && j < i+6 && text[j] == 'u' {
				j++
			}
			if j+4 < n && isHexDigit(text[j]) && isHexDigit(text[j+1]) && isHexDigit(text[j+2]) && isHexDigit(text[j+3]) && text[j+4] == '\'' {
				return j + 5, true
			}
			return i, false
		}
		if c >= '0' && c <= '7' {
			j := i + 3
			for k := 0; k < 2 && j < n && text[j] >= '0' && text[j] <= '7'; k++ {
				j++
			}
			if j < n && text[j] == '\'' {
				return j + 1, true
			}
			return i, false
		}
		if i+3 < n && text[i+3] == '\'' {
			return i + 4, true
		}
		return i, false
	}
	if text[i+1] == '\'' {
		return i, false
	}
	if text[i+1] < 0x80 {
		if text[i+2] == '\'' {
			return i + 3, true
		}
		return i, false
	}
	_, w := utf8.DecodeRuneInString(text[i+1:])
	if w > 0 && i+1+w < n && text[i+1+w] == '\'' {
		return i + 2 + w, true
	}
	return i, false
}

func scanScalaNumberEnd(text string, i int) int {
	n := len(text)
	ch := text[i]
	isDigitStart := ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))
	isDotStart := ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.'))
	if !isDigitStart && !isDotStart {
		return i
	}
	if ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X') {
		j := i + 2
		for j < n && (isHexDigit(text[j]) || text[j] == '_') {
			j++
		}
		if j < n && (text[j] == 'L' || text[j] == 'l') && (j+1 >= n || !isFastIdentPart(text[j+1])) {
			j++
		}
		return j
	}
	if ch == '0' && i+1 < n && (text[i+1] == 'b' || text[i+1] == 'B') {
		j := i + 2
		for j < n && (text[j] == '0' || text[j] == '1' || text[j] == '_') {
			j++
		}
		if j < n && (text[j] == 'L' || text[j] == 'l') && (j+1 >= n || !isFastIdentPart(text[j+1])) {
			j++
		}
		return j
	}
	seenDot := ch == '.'
	seenExp := false
	j := i + 1
	for j < n {
		c := text[j]
		if (c >= '0' && c <= '9') || c == '_' {
			j++
			continue
		}
		if c == '.' && !seenDot && !seenExp &&
			(j+1 >= n || (!isFastIdentStart(text[j+1]) && text[j+1] != '.')) {
			seenDot = true
			j++
			continue
		}
		if (c == 'e' || c == 'E') && !seenExp {
			k := j + 1
			if k < n && (text[k] == '+' || text[k] == '-') {
				k++
			}
			if k < n && text[k] >= '0' && text[k] <= '9' {
				seenExp = true
				j = k + 1
				continue
			}
		}
		if c == 'L' || c == 'l' || c == 'f' || c == 'F' || c == 'd' || c == 'D' {
			if j+1 >= n || !isFastIdentPart(text[j+1]) {
				j++
			}
		}
		break
	}
	return j
}

func scanScalaFormatSpec(text string, start, end int) int {
	if start >= end || text[start] != '%' {
		return start
	}
	if start+1 < end && (text[start+1] == '%' || text[start+1] == 'n') {
		return start + 2
	}
	j := start + 1
	// Optional argument index: digits$
	idxStart := j
	for j < end && text[j] >= '0' && text[j] <= '9' {
		j++
	}
	if j > idxStart && j < end && text[j] == '$' {
		j++
	} else {
		j = idxStart
	}
	// Optional flags
	for j < end {
		switch text[j] {
		case '-', '#', '+', ' ', '0', ',', '(':
			j++
			continue
		}
		break
	}
	// Optional width
	for j < end && text[j] >= '0' && text[j] <= '9' {
		j++
	}
	// Optional precision
	if j < end && text[j] == '.' {
		j++
		pStart := j
		for j < end && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j == pStart {
			return start
		}
	}
	if j >= end {
		return start
	}
	// Date/time conversion prefix t/T + letter
	if (text[j] == 't' || text[j] == 'T') && j+1 < end &&
		((text[j+1] >= 'a' && text[j+1] <= 'z') || (text[j+1] >= 'A' && text[j+1] <= 'Z')) {
		return j + 2
	}
	switch text[j] {
	case 'b', 'B', 'h', 'H', 's', 'S', 'c', 'C', 'd', 'o', 'x', 'X',
		'e', 'E', 'f', 'g', 'G', 'a', 'A':
		return j + 1
	}
	return start
}

func isScalaInterpolatorPrefix(word string) bool {
	tok := scalaIdentMap[word]
	return tok != exTokKeyword && tok != exTokConst
}

func scanScalaInterpExprEndDepth(text string, exprStart, limit, depth int) int {
	if depth > 24 {
		return limit
	}
	k := exprStart
	brace := 1
	for k < limit {
		c := text[k]
		if c == '/' && k+1 < limit {
			if text[k+1] == '/' {
				return limit
			}
			if text[k+1] == '*' {
				nextK, rem := scanBlockCommentDepth(text[:limit], k+2, 1, true)
				if rem > 0 {
					return limit
				}
				k = nextK
				continue
			}
		}
		if c == '`' {
			k = scanScalaBacktickEnd(text[:limit], k)
			continue
		}
		if c == '\'' {
			if endChar, ok := scanScalaCharLiteral(text[:limit], k); ok {
				k = endChar
				continue
			}
			if k+1 < limit && isFastIdentStart(text[k+1]) {
				k += 2
				for k < limit && isFastIdentPart(text[k]) {
					k++
				}
				continue
			}
			k++
			continue
		}
		if c == '@' && (k == exprStart || !isFastIdentPart(text[k-1])) && k+1 < limit && isFastIdentStart(text[k+1]) {
			k += 2
			for k < limit && isFastIdentPart(text[k]) {
				k++
			}
			continue
		}
		if endNum := scanScalaNumberEnd(text[:limit], k); endNum > k {
			k = endNum
			continue
		}
		if isFastIdentStart(c) {
			s := k
			k++
			for k < limit && isFastIdentPart(text[k]) {
				k++
			}
			if k < limit && text[k] == '"' && isScalaInterpolatorPrefix(text[s:k]) {
				if k+2 < limit && text[k+1] == '"' && text[k+2] == '"' {
					endTri, closed := scanScalaTripleQuoteDepth(text[:limit], k+3, true, depth+1)
					if !closed {
						return limit
					}
					k = endTri
					continue
				}
				k = scanScalaDoubleStringEndDepth(text[:limit], k, true, depth+1)
				continue
			}
			continue
		}
		if c == '"' {
			if k+2 < limit && text[k+1] == '"' && text[k+2] == '"' {
				endTri, closed := scanScalaTripleQuoteDepth(text[:limit], k+3, false, depth+1)
				if !closed {
					return limit
				}
				k = endTri
				continue
			}
			k = scanScalaDoubleStringEndDepth(text[:limit], k, false, depth+1)
			continue
		}
		switch c {
		case '{':
			brace++
		case '}':
			brace--
			if brace == 0 {
				return k
			}
		}
		k++
	}
	return limit
}

func scanScalaDoubleStringEnd(text string, start int, interp bool) int {
	return scanScalaDoubleStringEndDepth(text, start, interp, 0)
}

func scanScalaDoubleStringEndDepth(text string, start int, interp bool, depth int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == '\\' && j+1 < n {
			j += 2
			continue
		}
		if interp && c == '$' && j+1 < n {
			if text[j+1] == '$' {
				j += 2
				continue
			}
			if text[j+1] == '{' {
				if depth > 24 {
					j += 2
					continue
				}
				closeBrace := scanScalaInterpExprEndDepth(text, j+2, n, depth+1)
				if closeBrace >= n {
					return n
				}
				j = closeBrace + 1
				continue
			}
		}
		if c == '"' {
			return j + 1
		}
		j++
	}
	return n
}

func scanScalaTripleQuoteDepth(text string, start int, interp bool, depth int) (end int, closed bool) {
	n := len(text)
	if depth > 24 {
		return n, false
	}
	for j := start; j < n; j++ {
		if interp && text[j] == '$' && j+1 < n {
			if text[j+1] == '$' {
				j++
				continue
			}
			if text[j+1] == '{' {
				closeBrace := scanScalaInterpExprEndDepth(text, j+2, n, depth+1)
				if closeBrace >= n {
					return n, false
				}
				j = closeBrace
				continue
			}
		}
		if j+2 < n && text[j] == '"' && text[j+1] == '"' && text[j+2] == '"' {
			k := j + 3
			for k < n && text[k] == '"' {
				k++
			}
			return k, true
		}
	}
	return n, false
}

func isScalaEndSoftKeyword(text string, j int) bool {
	n := len(text)
	k := j
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k == j || k >= n {
		return false
	}
	return isFastIdentStart(text[k]) || text[k] == '`'
}

func isScalaDeclOrModifierStart(word string) bool {
	switch word {
	case "abstract", "case", "class", "def", "enum", "final", "given", "implicit",
		"lazy", "object", "override", "private", "protected", "sealed", "trait",
		"type", "val", "var", "infix", "inline", "opaque", "open", "transparent",
		"erased", "tracked", "into", "consume", "update":
		return true
	}
	return false
}

func nextScalaIdentAfterSpace(text string, j int) (word string, start int, ok bool) {
	n := len(text)
	k := j
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k == j || k >= n || !isFastIdentStart(text[k]) {
		return "", 0, false
	}
	end := k + 1
	for end < n && isFastIdentPart(text[end]) {
		end++
	}
	return text[k:end], k, true
}

// isScalaSoftKeyword classifies Scala 3.0–3.10 context-sensitive soft keywords and soft modifiers
// without hijacking ordinary identifiers or method calls (e.g. file.open(), arr.update(), val end).
func isScalaSoftKeyword(word, text string, i, j int, isFirst, inImport, afterDot bool) bool {
	if afterDot {
		return false
	}
	n := len(text)
	switch word {
	case "end":
		return isFirst && isScalaEndSoftKeyword(text, j)
	case "as":
		return inImport
	case "extension":
		if !isFirst {
			return false
		}
		k := j
		for k < n && (text[k] == ' ' || text[k] == '\t') {
			k++
		}
		return k < n && (text[k] == '(' || text[k] == '[')
	case "derives":
		_, _, ok := nextScalaIdentAfterSpace(text, j)
		return ok
	case "throws":
		k := j
		for k < n && (text[k] == ' ' || text[k] == '\t') {
			k++
		}
		return k > j && k < n && ((text[k] >= 'A' && text[k] <= 'Z') || text[k] == '(')
	case "using":
		if !isFirst {
			p := i - 1
			for p >= 0 && (text[p] == ' ' || text[p] == '\t') {
				p--
			}
			if p < 0 || text[p] != '(' {
				return false
			}
		}
		k := j
		for k < n && (text[k] == ' ' || text[k] == '\t') {
			k++
		}
		if k == j || k >= n {
			return false
		}
		c := text[k]
		return isFastIdentStart(c) || c == '`' || c == '(' || c == '"' || c == '\'' || (c >= '0' && c <= '9')
	case "inline":
		k := j
		for k < n && (text[k] == ' ' || text[k] == '\t') {
			k++
		}
		if k == j || k >= n {
			return false
		}
		switch text[k] {
		case '=', ',', ')', ']', '}', ';', '.', '+', '-', '*', '/', '!', '&', '|', '<', '>', '%', '^', ':', '?':
			return false
		}
		return true
	case "open", "opaque", "infix", "transparent", "erased", "tracked", "update":
		next, _, ok := nextScalaIdentAfterSpace(text, j)
		return ok && isScalaDeclOrModifierStart(next)
	case "into":
		if j < n && text[j] == '[' {
			return true
		}
		next, _, ok := nextScalaIdentAfterSpace(text, j)
		return ok && ((next[0] >= 'A' && next[0] <= 'Z') || isScalaDeclOrModifierStart(next))
	case "consume":
		next, _, ok := nextScalaIdentAfterSpace(text, j)
		if !ok {
			return false
		}
		if isScalaDeclOrModifierStart(next) {
			return true
		}
		p := i - 1
		for p >= 0 && (text[p] == ' ' || text[p] == '\t') {
			p--
		}
		return p >= 0 && (text[p] == '(' || text[p] == ',')
	}
	return false
}

// appendScalaUsingDirective highlights Scala 3.5–3.10 `//> using <key> <args...>` directives.
func appendScalaUsingDirective(spans []Span, text string, start int, pal Palette) ([]Span, bool) {
	n := len(text)
	if start+3 > n || text[start:start+3] != "//>" {
		return spans, false
	}
	k := start + 3
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k+5 > n || text[k:k+5] != "using" || (k+5 < n && text[k+5] != ' ' && text[k+5] != '\t') {
		return spans, false
	}
	usingEnd := k + 5
	spans = appendSpan(spans, n, Span{Start: start, End: usingEnd, FG: pal.Keyword})
	j := usingEnd
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	if j < n && isFastIdentStart(text[j]) {
		keyEnd := j + 1
		for keyEnd < n && (isFastIdentPart(text[keyEnd]) || text[keyEnd] == '.' || text[keyEnd] == '-') {
			keyEnd++
		}
		spans = appendSpan(spans, n, Span{Start: j, End: keyEnd, FG: pal.Type})
		j = keyEnd
	}
	segStart := j
	for j < n {
		if text[j] == '"' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.Comment, Italic: pal.commentItalic()})
			}
			sEnd := j + 1
			for sEnd < n {
				if text[sEnd] == '\\' && sEnd+1 < n {
					sEnd += 2
					continue
				}
				if text[sEnd] == '"' {
					sEnd++
					break
				}
				sEnd++
			}
			spans = appendSpan(spans, n, Span{Start: j, End: sEnd, FG: pal.String})
			j = sEnd
			segStart = j
			continue
		}
		j++
	}
	if n > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
	}
	return spans, true
}

func nextScalaLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if depth := jvmBlockCommentDepth(in, true); depth > 0 {
		nextI, rem := scanBlockCommentDepth(text, 0, depth, true)
		if rem > 0 {
			return jvmBlockCommentState(rem, true)
		}
		i = nextI
	} else if isTri, interp, _ := scalaTripleStateInfo(in); isTri {
		end, closed := scanScalaTripleQuoteDepth(text, 0, interp, 0)
		if !closed {
			return in
		}
		i = end
	}
	for i < n {
		ch := text[i]
		if ch == '/' && i+1 < n {
			if text[i+1] == '/' {
				return StateNormal
			}
			if text[i+1] == '*' {
				nextI, rem := scanBlockCommentDepth(text, i+2, 1, true)
				if rem > 0 {
					return jvmBlockCommentState(rem, true)
				}
				i = nextI
				continue
			}
		}
		if ch == '`' {
			i = scanScalaBacktickEnd(text, i)
			continue
		}
		if ch == '\'' {
			if endChar, ok := scanScalaCharLiteral(text, i); ok {
				i = endChar
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				i += 2
				for i < n && isFastIdentPart(text[i]) {
					i++
				}
				continue
			}
			i++
			continue
		}
		if ch == '@' && (i == 0 || !isFastIdentPart(text[i-1])) && i+1 < n && isFastIdentStart(text[i+1]) {
			i += 2
			for i < n && isFastIdentPart(text[i]) {
				i++
			}
			continue
		}
		if endNum := scanScalaNumberEnd(text, i); endNum > i {
			i = endNum
			continue
		}
		if isFastIdentStart(ch) {
			s := i
			i++
			for i < n && isFastIdentPart(text[i]) {
				i++
			}
			word := text[s:i]
			if i < n && text[i] == '"' && isScalaInterpolatorPrefix(word) {
				if i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
					end, closed := scanScalaTripleQuoteDepth(text, i+3, true, 0)
					if !closed {
						if word == "f" {
							return stateScalaFmtTriple
						}
						return stateScalaInterpTriple
					}
					i = end
					continue
				}
				i = scanScalaDoubleStringEnd(text, i, true)
				continue
			}
			continue
		}
		if ch == '"' {
			if i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
				end, closed := scanScalaTripleQuoteDepth(text, i+3, false, 0)
				if !closed {
					return stateLiteralTripleDouble
				}
				i = end
				continue
			}
			i = scanScalaDoubleStringEnd(text, i, false)
			continue
		}
		i++
	}
	return StateNormal
}

func highlightScalaLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightScalaLineStateInto(nil, text, pal, in, 0)
}

func highlightScalaLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return spans, in
	}
	out := StateNormal
	i := 0
	if cmtDepth := jvmBlockCommentDepth(in, true); cmtDepth > 0 {
		nextI, rem := scanBlockCommentDepth(text, 0, cmtDepth, true)
		if rem > 0 {
			return appendSpan(spans, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), jvmBlockCommentState(rem, true)
		}
		spans = appendSpan(spans, n, Span{Start: 0, End: nextI, FG: pal.Comment, Italic: pal.commentItalic()})
		i = nextI
	} else if isTri, interp, isFmt := scalaTripleStateInfo(in); isTri {
		end, closed := scanScalaTripleQuoteDepth(text, 0, interp, 0)
		if interp {
			spans = appendScalaStringRange(spans, text, 0, end, pal, true, true, isFmt, true, depth)
		} else {
			spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		}
		if !closed {
			return spans, in
		}
		i = end
	}

	lineFirstTok := i == 0
	afterDef := false
	afterDot := false
	inImport := false

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == ';' {
			lineFirstTok = true
			afterDef = false
			afterDot = false
			inImport = false
			i++
			continue
		}
		if ch == '/' && i+1 < n {
			if text[i+1] == '/' {
				if lineFirstTok {
					if dSpans, ok := appendScalaUsingDirective(spans, text, i, pal); ok {
						return dSpans, out
					}
				}
				spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
				return spans, out
			}
			if text[i+1] == '*' {
				nextI, rem := scanBlockCommentDepth(text, i+2, 1, true)
				if rem > 0 {
					spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
					return spans, jvmBlockCommentState(rem, true)
				}
				spans = appendSpan(spans, n, Span{Start: i, End: nextI, FG: pal.Comment, Italic: pal.commentItalic()})
				i = nextI
				continue
			}
		}
		if ch == '@' && (i == 0 || !isFastIdentPart(text[i-1])) && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			lineFirstTok = false
			afterDef = false
			afterDot = false
			i = j
			continue
		}
		if ch == '`' {
			end := scanScalaBacktickEnd(text, i)
			if afterDef || (end < n && text[end] == '(') {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Func})
			}
			lineFirstTok = false
			afterDef = false
			afterDot = false
			i = end
			continue
		}
		if ch == '\'' {
			lineFirstTok = false
			afterDef = false
			afterDot = false
			if endChar, ok := scanScalaCharLiteral(text, i); ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endChar, FG: pal.String})
				i = endChar
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				j := i + 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				i = j
				continue
			}
			i++
			continue
		}
		if ch == '"' {
			lineFirstTok = false
			afterDef = false
			afterDot = false
			if i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
				end, closed := scanScalaTripleQuoteDepth(text, i+3, false, 0)
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				if !closed {
					return spans, stateLiteralTripleDouble
				}
				i = end
				continue
			}
			end := scanScalaDoubleStringEnd(text, i, false)
			spans = appendScalaStringRange(spans, text, i, end, pal, false, false, false, false, depth)
			i = end
			continue
		}
		if endNum := scanScalaNumberEnd(text, i); endNum > i {
			spans = appendSpan(spans, n, Span{Start: i, End: endNum, FG: pal.Number})
			lineFirstTok = false
			afterDef = false
			afterDot = false
			i = endNum
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			isFirst := lineFirstTok
			wasAfterDot := afterDot
			lineFirstTok = false
			afterDot = false

			// String interpolators: s"...", f"...", raw"...", sql"""...""" (never hard keywords).
			if j < n && text[j] == '"' && isScalaInterpolatorPrefix(word) {
				afterDef = false
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				isFmt := word == "f"
				isRaw := word == "raw"
				if j+2 < n && text[j+1] == '"' && text[j+2] == '"' {
					end, closed := scanScalaTripleQuoteDepth(text, j+3, true, 0)
					spans = appendScalaStringRange(spans, text, j, end, pal, true, true, isFmt, false, depth)
					if !closed {
						if isFmt {
							return spans, stateScalaFmtTriple
						}
						return spans, stateScalaInterpTriple
					}
					i = end
					continue
				}
				end := scanScalaDoubleStringEnd(text, j, true)
				spans = appendScalaStringRange(spans, text, j, end, pal, true, isRaw, isFmt, false, depth)
				i = end
				continue
			}

			if len(word) >= 2 && len(word) <= 11 {
				switch scalaIdentMap[word] {
				case exTokKeyword:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
					afterDef = word == "def"
					if word == "import" || word == "export" {
						inImport = true
					}
					i = j
					continue
				case exTokConst:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
					afterDef = false
					i = j
					continue
				case scalaTokSoftKeyword:
					if !afterDef && isScalaSoftKeyword(word, text, i, j, isFirst, inImport, wasAfterDot) {
						spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
						afterDef = false
						i = j
						continue
					}
				}
			}

			if afterDef {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterDef = false
				i = j
				continue
			}
			if word[0] >= 'A' && word[0] <= 'Z' {
				fg := pal.Type
				if len(word) > 1 && isAllCapsMacro(word) {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			i = j
			continue
		}
		lineFirstTok = false
		afterDef = false
		afterDot = ch == '.'
		i++
	}
	return spans, out
}

func appendScalaStringRange(spans []Span, text string, start, end int, pal Palette, interp, isRaw, isFmt, isCont bool, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start
	if !isCont && j < end && text[j] == '"' {
		if j+2 < end && text[j+1] == '"' && text[j+2] == '"' {
			j += 3
		} else {
			j++
		}
	}
	for j < end {
		c := text[j]
		if !isRaw && c == '\\' {
			escEnd := min(scanGoStringEscape(text, j), end)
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
		if interp && c == '$' && j+1 < end {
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
				k := scanScalaInterpExprEndDepth(text, exprStart, end, depth+1)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightScalaLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
					shiftSpansFrom(spans, mark, exprStart)
				}
				if k < end && text[k] == '}' {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
					j = k + 1
				} else {
					j = k
				}
				segStart = j
				if isFmt && canHighlightEsc && j < end && text[j] == '%' {
					if fmtEnd := scanScalaFormatSpec(text, j, end); fmtEnd > j {
						spans = appendSpan(spans, n, Span{Start: j, End: fmtEnd, FG: escFG})
						j = fmtEnd
						segStart = j
					}
				}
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
				if isFmt && canHighlightEsc && j < end && text[j] == '%' {
					if fmtEnd := scanScalaFormatSpec(text, j, end); fmtEnd > j {
						spans = appendSpan(spans, n, Span{Start: j, End: fmtEnd, FG: escFG})
						j = fmtEnd
						segStart = j
					}
				}
				continue
			}
		}
		if isFmt && canHighlightEsc && c == '%' && j+1 < end && (text[j+1] == '%' || text[j+1] == 'n') {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: escFG})
			j += 2
			segStart = j
			continue
		}
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans
}
