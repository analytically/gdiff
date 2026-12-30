package highlight

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

var nixKeywords = map[string]bool{
	"assert": true, "builtins": true, "else": true, "false": true, "if": true,
	"import": true, "in": true, "inherit": true, "let": true, "null": true,
	"or": true, "rec": true, "then": true, "true": true, "with": true,
}

func nixIndentedEscapeLen(text string, j, limit int) int {
	if j+2 >= limit || text[j] != '\'' || text[j+1] != '\'' {
		return 0
	}
	switch text[j+2] {
	case '\'', '$':
		return 3
	case '\\':
		if j+3 >= limit {
			return 3
		}
		_, w := utf8.DecodeRuneInString(text[j+3 : limit])
		return 3 + w
	default:
		return 0
	}
}

func scanNixInterpExprEnd(text string, exprStart, limit, depth int) int {
	if depth > 24 {
		return limit
	}
	k := exprStart
	b := 1
	for k < limit && b > 0 {
		c := text[k]
		if c == '#' {
			return limit
		}
		if c == '/' && k+1 < limit && text[k+1] == '*' {
			k += 2
			for k+1 < limit && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			if k+1 >= limit {
				return limit
			}
			k += 2
			continue
		}
		if c == '"' {
			k = scanNixDoubleStringEnd(text, k, limit, depth+1)
			continue
		}
		if isFastIdentStart(c) {
			k++
			for k < limit && (isFastIdentPart(text[k]) || text[k] == '-' || text[k] == '\'') {
				k++
			}
			continue
		}
		if c == '\'' && k+1 < limit && text[k+1] == '\'' {
			endMulti, _ := scanNixMultilineEndDepth(text[:limit], k+2, depth+1)
			k = endMulti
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

func scanNixDoubleStringEnd(text string, start, limit, depth int) int {
	j := start + 1
	for j < limit {
		c := text[j]
		if c == '"' {
			return j + 1
		}
		if c == '\\' && j+1 < limit {
			j += 2
			continue
		}
		if c == '$' && j+1 < limit && text[j+1] == '{' {
			closeBrace := scanNixInterpExprEnd(text, j+2, limit, depth+1)
			if closeBrace >= limit {
				return limit
			}
			j = closeBrace + 1
			continue
		}
		j++
	}
	return limit
}

func scanNixMultilineEnd(text string, start int) (end int, closed bool) {
	return scanNixMultilineEndDepth(text, start, 0)
}

func scanNixMultilineEndDepth(text string, start, depth int) (end int, closed bool) {
	n := len(text)
	j := start
	for j < n {
		if j+1 < n && text[j] == '\'' && text[j+1] == '\'' {
			if escLen := nixIndentedEscapeLen(text, j, n); escLen > 0 {
				j += escLen
				continue
			}
			return j + 2, true
		}
		if text[j] == '$' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanNixInterpExprEnd(text, j+2, n, depth+1)
			if closeBrace >= n {
				return n, false
			}
			j = closeBrace + 1
			continue
		}
		j++
	}
	return n, false
}

func nextNixLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	switch in {
	case stateBlockComment:
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	case stateNixMultilineString:
		end, closed := scanNixMultilineEnd(text, 0)
		if !closed {
			return stateNixMultilineString
		}
		i = end
	}
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' {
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
		if ch == '"' {
			i = scanNixDoubleStringEnd(text, i, n, 0)
			continue
		}
		if ch == '\'' && i+1 < n && text[i+1] == '\'' {
			end, closed := scanNixMultilineEnd(text, i+2)
			if !closed {
				return stateNixMultilineString
			}
			i = end
			continue
		}
		if ch == '<' || ch == '.' {
			if end := scanNixSearchOrRelPath(text, i); end > i {
				i = end
				continue
			}
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			i++
			for i < n && (isFastIdentPart(text[i]) || text[i] == '.') {
				i++
			}
			continue
		}
		if isFastIdentStart(ch) && (i == 0 || !isFastIdentPart(text[i-1])) {
			i++
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-' || text[i] == '\'') {
				i++
			}
			continue
		}
		i++
	}
	return StateNormal
}

func highlightNixLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightNixLineStateInto(nil, text, pal, in, 0)
}

func highlightNixLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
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
	case stateNixMultilineString:
		end, closed := scanNixMultilineEnd(text, 0)
		spans = appendNixInterpolatedSegment(spans, text, 0, end, pal, true, false, depth)
		if !closed {
			return spans, stateNixMultilineString
		}
		i = end
	}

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
		if ch == '\'' && i+1 < n && text[i+1] == '\'' {
			end, closed := scanNixMultilineEnd(text, i+2)
			spans = appendNixInterpolatedSegment(spans, text, i, end, pal, true, true, depth)
			if !closed {
				out = stateNixMultilineString
				break
			}
			i = end
			continue
		}
		if ch == '"' {
			j := scanNixDoubleStringEnd(text, i, n, depth)
			spans = appendNixInterpolatedSegment(spans, text, i, j, pal, false, true, depth)
			i = j
			continue
		}
		if ch == '<' || ch == '.' {
			if end := scanNixSearchOrRelPath(text, i); end > i {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				i = end
				continue
			}
		}
		if ch == '$' && i+1 < n && text[i+1] == '{' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Accent})
			i += 2
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == '\'') {
				j++
			}
			word := text[i:j]
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			isNixKw := len(word) >= 2 && len(word) <= 8 && nixKeywords[word]
			if k < n && text[k] == '=' && (k+1 >= n || text[k+1] != '=') && !isNixKw {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if isNixKw {
				fg := pal.Keyword
				switch word {
				case "true", "false", "null":
					fg = pal.Number
				case "builtins":
					fg = pal.Type
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func isNixPathChar(b byte) bool {
	return isFastIdentPart(b) || b == '-' || b == '.' || b == '+'
}

func scanNixSearchOrRelPath(text string, i int) int {
	n := len(text)
	ch := text[i]
	if ch == '<' && i+2 < n && isFastIdentStart(text[i+1]) {
		j := i + 2
		for j < n && (isFastIdentPart(text[j]) || text[j] == '/' || text[j] == '-' || text[j] == '.') {
			j++
		}
		if j < n && text[j] == '>' {
			return j + 1
		}
	}
	if ch == '.' && ((i+2 < n && text[i+1] == '/' && isNixPathChar(text[i+2])) ||
		(i+3 < n && text[i+1] == '.' && text[i+2] == '/' && isNixPathChar(text[i+3]))) {
		j := i + 2
		if text[i+1] == '.' {
			j++
		}
		for j < n {
			if isNixPathChar(text[j]) {
				j++
				continue
			}
			if text[j] == '/' && j+1 < n && isNixPathChar(text[j+1]) {
				j += 2
				continue
			}
			break
		}
		return j
	}
	return i
}

func appendNixInterpolatedSegment(spans []Span, text string, start, end int, pal Palette, multiline, hasOpener bool, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start
	if hasOpener {
		if !multiline && j < end && text[j] == '"' {
			j++
		} else if multiline && j+1 < end && text[j] == '\'' && text[j+1] == '\'' {
			j += 2
		}
	}
	for j < end {
		if !multiline && text[j] == '\\' && j+1 < end {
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
		if multiline {
			if escLen := nixIndentedEscapeLen(text, j, end); escLen > 0 {
				if canHighlightEsc {
					if j > segStart {
						spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
					}
					spans = appendSpan(spans, n, Span{Start: j, End: j + escLen, FG: escFG})
					segStart = j + escLen
				}
				j += escLen
				continue
			}
		}
		if text[j] == '$' && j+1 < end && text[j+1] == '{' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
			exprStart := j + 2
			k := scanNixInterpExprEnd(text, exprStart, end, depth+1)
			if k > exprStart && depth+1 < maxInterpDepth {
				mark := len(spans)
				spans, _ = highlightNixLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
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
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans
}
