package highlight

import "github.com/gdamore/tcell/v2"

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
	failedPct := 0
	var pctCloseMap map[int]int
	var pctLastUnpaired [128]int
	pctMapsBuilt := false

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
		if ch == '%' && (canRegex || (i > 0 && (text[i-1] == ' ' || text[i-1] == '\t') && isRubyExplicitPercentKind(text, i))) {
			var endPct int
			var fg tcell.Color
			var ok bool
			if pctMapsBuilt {
				endPct, fg, ok = scanRubyPercentLiteralMapped(text, i, pal, regexFG, pctCloseMap, &pctLastUnpaired)
			} else {
				endPct, fg, ok = scanRubyPercentLiteral(text, i, pal, regexFG)
				if !ok && i+2 < n {
					failedPct++
					if failedPct >= 4 {
						pctCloseMap, pctLastUnpaired = precomputeRubyPercentClosers(text, i)
						pctMapsBuilt = true
					}
				}
			}
			if ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endPct, FG: fg})
				i = endPct
				canRegex = false
				afterDef = false
				continue
			}
		}
		if ch == '?' && canRegex && i+1 < n && text[i+1] != ' ' && text[i+1] != '\t' && text[i+1] != '\r' {
			endCh := i + 2
			if text[i+1] == '\\' && i+2 < n {
				endCh = i + 3
			}
			spans = appendSpan(spans, n, Span{Start: i, End: endCh, FG: pal.String})
			i = endCh
			canRegex = false
			afterDef = false
			continue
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
	case '!', '?', '@', '~', '&', '`', '\'', '"', '+', '$', '/', '\\', ',', ';', '.', '<', '>', '_', '*', ':':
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
	interpPct := kind == 'Q' || kind == 'W' || kind == 'I' || kind == 'r' || kind == 'x'
	depth := 1
	for j < n && depth > 0 {
		if text[j] == '\\' && j+1 < n {
			j += 2
			continue
		}
		if interpPct && text[j] == '#' && j+1 < n && text[j+1] == '{' {
			closeB := scanRubyInterpExprEnd(text, j+2, 1)
			if closeB >= n {
				return 0, 0, false
			}
			j = closeB + 1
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
				switch kind {
				case 'r':
					fg = regexFG
				case 'i', 'I', 's':
					fg = pal.Number
				}
				return j, fg, true
			}
		}
		j++
	}
	return 0, 0, false
}

func precomputeRubyPercentClosers(text string, start int) (map[int]int, [128]int) {
	n := len(text)
	var stacks [4][]int // 0:'(', 1:'[', 2:'{', 3:'<'
	var matches map[int]int
	var lastUnpaired [128]int
	for k := range lastUnpaired {
		lastUnpaired[k] = -1
	}
	for j := start; j < n; j++ {
		c := text[j]
		if c == '\\' && j+1 < n {
			j++
			continue
		}
		switch c {
		case '(':
			stacks[0] = append(stacks[0], j)
		case ')':
			if l := len(stacks[0]); l > 0 {
				open := stacks[0][l-1]
				stacks[0] = stacks[0][:l-1]
				if matches == nil {
					matches = make(map[int]int)
				}
				matches[open] = j
			}
		case '[':
			stacks[1] = append(stacks[1], j)
		case ']':
			if l := len(stacks[1]); l > 0 {
				open := stacks[1][l-1]
				stacks[1] = stacks[1][:l-1]
				if matches == nil {
					matches = make(map[int]int)
				}
				matches[open] = j
			}
		case '{':
			stacks[2] = append(stacks[2], j)
		case '}':
			if l := len(stacks[2]); l > 0 {
				open := stacks[2][l-1]
				stacks[2] = stacks[2][:l-1]
				if matches == nil {
					matches = make(map[int]int)
				}
				matches[open] = j
			}
		case '<':
			stacks[3] = append(stacks[3], j)
		case '>':
			if l := len(stacks[3]); l > 0 {
				open := stacks[3][l-1]
				stacks[3] = stacks[3][:l-1]
				if matches == nil {
					matches = make(map[int]int)
				}
				matches[open] = j
			}
		case '|', '/', '!', '#', '^', '~', '-':
			lastUnpaired[c] = j
		}
	}
	return matches, lastUnpaired
}

func scanRubyPercentLiteralMapped(text string, i int, pal Palette, regexFG tcell.Color, closeMap map[int]int, lastUnpaired *[128]int) (int, tcell.Color, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '%' {
		return 0, 0, false
	}
	j := i + 1
	switch text[j] {
	case 'q', 'Q', 'w', 'W', 'i', 'I', 'r', 's', 'x':
		j++
	}
	if j >= n {
		return 0, 0, false
	}
	open := text[j]
	switch open {
	case '(', '[', '{', '<':
		if _, ok := closeMap[j]; !ok {
			return 0, 0, false
		}
	case '|', '/', '!', '#', '^', '~', '-':
		if lastUnpaired[open] <= j {
			return 0, 0, false
		}
	default:
		return 0, 0, false
	}
	return scanRubyPercentLiteral(text, i, pal, regexFG)
}

func scanRubyInterpExprEnd(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	b := 1
	canRegex := true
	noSlashFrom := n
	noBracketFrom := n
	for k < n && b > 0 {
		c := text[k]
		if c == ' ' || c == '\t' {
			k++
			continue
		}
		if c == '$' && k+1 < n && isRubySpecialGlobal(text[k+1]) {
			k += 2
			canRegex = false
			continue
		}
		if c == '?' && canRegex && k+1 < n && text[k+1] != ' ' && text[k+1] != '\t' && text[k+1] != '\r' {
			if text[k+1] == '\\' && k+2 < n {
				k += 3
			} else {
				k += 2
			}
			canRegex = false
			continue
		}
		if c == '/' && canRegex {
			var endRe int
			var ok bool
			endRe, ok, noSlashFrom, noBracketFrom = scanSlashRegexBounded(text, k, noSlashFrom, noBracketFrom)
			if ok {
				k = endRe
				canRegex = false
				continue
			}
		}
		if c == '"' || c == '`' || c == '\'' {
			k = scanRubyStringEnd(text, k, c, depth+1)
			canRegex = false
			continue
		}
		if c == '#' && (k+1 >= n || text[k+1] != '{') {
			return n
		}
		if isFastIdentStart(c) {
			s := k
			k++
			for k < n && isFastIdentPart(text[k]) {
				k++
			}
			word := text[s:k]
			canRegex = len(word) >= 2 && len(word) <= 6 && rubyIdentMap[word]&exFlagRegex != 0
			continue
		}
		switch c {
		case '{':
			b++
			canRegex = true
		case '}':
			b--
			if b == 0 {
				return k
			}
			canRegex = false
		case ')', ']':
			canRegex = false
		default:
			canRegex = true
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
