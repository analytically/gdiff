package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	rubyKeywords = map[string]bool{
		"BEGIN": true, "END": true, "alias": true, "and": true, "attr_accessor": true,
		"attr_reader": true, "attr_writer": true, "begin": true, "break": true, "case": true,
		"class": true, "def": true, "defined?": true, "do": true, "else": true,
		"elsif": true, "end": true, "ensure": true, "extend": true, "false": true,
		"for": true, "if": true, "in": true, "include": true, "lambda": true,
		"module": true, "next": true, "nil": true, "not": true, "or": true,
		"prepend": true, "private": true, "proc": true, "protected": true, "public": true,
		"raise": true, "redo": true, "require": true, "require_relative": true, "rescue": true,
		"retry": true, "return": true, "self": true, "super": true, "then": true,
		"true": true, "undef": true, "unless": true, "until": true, "when": true,
		"while": true, "yield": true,
	}

	rubyRegexPrefixKeywords = map[string]bool{
		"and": true, "case": true, "else": true, "elsif": true, "if": true,
		"in": true, "not": true, "or": true, "rescue": true, "return": true,
		"then": true, "unless": true, "until": true, "when": true, "while": true,
		"yield": true,
	}

	rubyIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(rubyKeywords)+len(rubyRegexPrefixKeywords))
		for k := range rubyKeywords {
			switch k {
			case "true", "false", "nil":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		for k := range rubyRegexPrefixKeywords {
			m[k] |= exFlagRegex
		}
		return m
	}()
)

func highlightRubyLine(text string, pal Palette) []Span {
	return highlightRubyLineInto(nil, text, pal, 0)
}

func isRubyExplicitPercentKind(text string, i int) bool {
	if i+2 >= len(text) || text[i] != '%' {
		return false
	}
	switch text[i+1] {
	case 'q', 'Q', 'w', 'W', 'i', 'I', 'r', 's', 'x':
		return true
	}
	return false
}

func highlightRubyLineInto(spans []Span, text string, pal Palette, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	regexFG := escFG
	if regexFG == tcell.ColorDefault {
		regexFG = pal.String
	}
	afterDef := false
	canRegex := true
	noRegexSlashFrom := n
	noRegexBracketFrom := n
	noPctClose := false

	for i := 0; i < n; {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '/' && canRegex {
			var endRe int
			var ok bool
			endRe, ok, noRegexSlashFrom, noRegexBracketFrom = scanSlashRegexBounded(text, i, noRegexSlashFrom, noRegexBracketFrom)
			if ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endRe, FG: regexFG})
				i = endRe
				canRegex = false
				afterDef = false
				continue
			}
		}
		// Ruby percent literals: %w[...], %i[...], %q(...), %Q{...}, %r{...} (also after method name + space like `puts %w[a b]`).
		if !noPctClose && ch == '%' && (canRegex || (i > 0 && (text[i-1] == ' ' || text[i-1] == '\t') && isRubyExplicitPercentKind(text, i))) {
			if endPct, fg, ok := scanRubyPercentLiteral(text, i, pal, regexFG); ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endPct, FG: fg})
				i = endPct
				canRegex = false
				afterDef = false
				continue
			} else if i+2 < n {
				// If a valid percent-literal delimiter scanned to EOL without closing, avoid O(N^2) rescanning when no closers remain.
				noPctClose = strings.IndexAny(text[i+2:], ")]}>|/!#^~-") < 0
			}
		}
		if ch == '"' || ch == '`' {
			var end int
			spans, end = appendRubyInterpolatedString(spans, text, i, ch, pal, depth)
			i = end
			afterDef = false
			canRegex = false
			continue
		}
		if ch == '\'' {
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n && (text[j+1] == '\\' || text[j+1] == '\'') {
					j += 2
					continue
				}
				if text[j] == '\'' {
					j++
					break
				}
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			afterDef = false
			canRegex = false
			continue
		}
		if (ch == '@' || ch == '$') && i+1 < n {
			j := i + 1
			if ch == '@' && j < n && text[j] == '@' {
				j++
			}
			if j < n && isFastIdentPart(text[j]) {
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				i = j
				afterDef = false
				canRegex = false
				continue
			}
			if ch == '$' && j < n && isRubySpecialGlobal(text[j]) {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Accent})
				i = j + 1
				afterDef = false
				canRegex = false
				continue
			}
		}
		if ch == ':' && i+1 < n && isFastIdentStart(text[i+1]) && (i == 0 || (text[i-1] != ':' && !isFastIdentPart(text[i-1]))) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			if j < n && (text[j] == '?' || text[j] == '!' || text[j] == '=') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			afterDef = false
			canRegex = false
			continue
		}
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
			i = j
			afterDef = false
			canRegex = false
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			if j < n && (text[j] == '?' || text[j] == '!') && (j+1 >= n || text[j+1] != '=') {
				j++
			}
			word := text[i:j]
			if j < n && text[j] == ':' && (j+1 >= n || text[j+1] != ':') {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func})
				i = j + 1
				afterDef = false
				canRegex = true
				continue
			}
			if afterDef && word == "self" && j < n && text[j] == '.' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				canRegex = false
				continue
			}
			if afterDef {
				if j < n && text[j] == '=' && (j+1 >= n || text[j+1] != '=') {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterDef = false
				canRegex = false
				i = j
				continue
			}
			if len(word) >= 2 && len(word) <= 18 {
				if rbTok := rubyIdentMap[word]; rbTok&exTokKindMask != 0 {
					fg := pal.Keyword
					if rbTok&exTokKindMask == exTokConst {
						fg = pal.Number
					}
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
					afterDef = word == "def"
					canRegex = rbTok&exFlagRegex != 0
					i = j
					continue
				}
			}
			canRegex = false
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
		if ch != '.' {
			afterDef = false
		}
		switch ch {
		case ')', ']', '}':
			canRegex = false
		default:
			canRegex = true
		}
		i++
	}
	return spans
}

func isRubySpecialGlobal(b byte) bool {
	switch b {
	case '!', '?', '@', '~', '&', '`', '\'', '+', '$', '/', '\\', ',', ';', '.', '<', '>', '_', '*', ':':
		return true
	}
	return false
}

func scanRubyPercentLiteral(text string, i int, pal Palette, regexFG tcell.Color) (int, tcell.Color, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '%' {
		return 0, 0, false
	}
	j := i + 1
	kind := byte('Q')
	switch text[j] {
	case 'q', 'Q', 'w', 'W', 'i', 'I', 'r', 's', 'x':
		kind = text[j]
		j++
	}
	if j >= n {
		return 0, 0, false
	}
	open := text[j]
	var closeCh byte
	paired := true
	switch open {
	case '(':
		closeCh = ')'
	case '[':
		closeCh = ']'
	case '{':
		closeCh = '}'
	case '<':
		closeCh = '>'
	case '|', '/', '!', '#', '^', '~', '-':
		closeCh = open
		paired = false
	default:
		return 0, 0, false
	}
	j++
	depth := 1
	for j < n && depth > 0 {
		if text[j] == '\\' && j+1 < n {
			j += 2
			continue
		}
		if paired && text[j] == open {
			depth++
		} else if text[j] == closeCh {
			depth--
			if depth == 0 {
				j++
				if kind == 'r' {
					for j < n && text[j] >= 'a' && text[j] <= 'z' {
						j++
					}
				}
				fg := pal.String
				if kind == 'r' {
					fg = regexFG
				} else if kind == 'i' || kind == 'I' || kind == 's' {
					fg = pal.Number
				}
				return j, fg, true
			}
		}
		j++
	}
	return 0, 0, false
}

func scanRubyInterpExprEnd(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	b := 1
	for k < n && b > 0 {
		c := text[k]
		if c == '"' || c == '`' || c == '\'' {
			k = scanRubyStringEnd(text, k, c, depth+1)
			continue
		}
		if c == '#' && (k+1 >= n || text[k+1] != '{') {
			return n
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

func scanRubyStringEnd(text string, start int, quote byte, depth int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == quote {
			return j + 1
		}
		if c == '\\' && j+1 < n {
			if quote != '\'' || text[j+1] == '\\' || text[j+1] == '\'' {
				j += 2
				continue
			}
		}
		if quote != '\'' && c == '#' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanRubyInterpExprEnd(text, j+2, depth+1)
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

func appendRubyInterpolatedString(spans []Span, text string, start int, quote byte, pal Palette, depth int) ([]Span, int) {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start + 1
	for j < n {
		c := text[j]
		if c == quote {
			j++
			break
		}
		if c == '\\' {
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
		if c == '#' && j+1 < n && text[j+1] == '{' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
			exprStart := j + 2
			k := scanRubyInterpExprEnd(text, exprStart, depth+1)
			if k > exprStart && depth+1 < maxInterpDepth {
				mark := len(spans)
				spans = highlightRubyLineInto(spans, text[exprStart:k], pal, depth+1)
				shiftSpansFrom(spans, mark, exprStart)
			}
			if k < n && text[k] == '}' {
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
	if j > n {
		j = n
	}
	if j > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
	}
	return spans, j
}
