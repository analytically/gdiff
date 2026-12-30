package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var yamlBoolNull = map[string]bool{
	"true": true, "false": true, "null": true, "True": true, "False": true,
	"NULL": true, "TRUE": true, "FALSE": true, "yes": true, "no": true,
	"Yes": true, "No": true, "YES": true, "NO": true,
	".inf": true, ".Inf": true, ".INF": true, "-.inf": true, "+.inf": true,
	".nan": true, ".NaN": true, ".NAN": true,
}

// ---------------- JSON / JSONC / JSON5 ----------------

func nextJSONLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == stateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	}
	for i < n {
		ch := text[i]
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
		if ch == '"' || ch == '\'' {
			q := ch
			i++
			for i < n {
				if text[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if text[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return StateNormal
}

func highlightJSONLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == stateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	}
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String

	for i < n {
		ch := text[i]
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
		if ch == '"' || ch == '\'' {
			q := ch
			j := i + 1
			hasEsc := false
			for j < n {
				if text[j] == '\\' {
					hasEsc = true
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if k < n && text[k] == ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if !hasEsc || !canHighlightEsc {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
				i = j
				continue
			}
			segStart := i
			m := i + 1
			for m < j {
				if text[m] == q {
					break
				}
				if text[m] == '\\' {
					escEnd := min(scanGoStringEscape(text, m), j)
					if m > segStart {
						spans = appendSpan(spans, n, Span{Start: segStart, End: m, FG: pal.String})
					}
					spans = appendSpan(spans, n, Span{Start: m, End: escEnd, FG: escFG})
					segStart = escEnd
					m = escEnd
					continue
				}
				m++
			}
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			i = j
			continue
		}
		if ((ch >= '0' && ch <= '9') || ((ch == '-' || ch == '+') && i+1 < n && (text[i+1] >= '0' && text[i+1] <= '9'))) &&
			(i == 0 || !isFastIdentPart(text[i-1])) {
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
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			word := text[i:j]
			if k < n && text[k] == ':' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			} else if word == "true" || word == "false" || word == "null" || word == "Infinity" || word == "NaN" {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

// ---------------- YAML ----------------

func highlightYAMLLine(text string, pal Palette) []Span {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n {
		return nil
	}
	if text[i] == '#' {
		return appendSpan(nil, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
	}
	if i == 0 && n >= 3 && ((text[:3] == "---" || text[:3] == "...") && (n == 3 || text[3] == ' ' || text[3] == '\t')) {
		spans := appendSpan(nil, n, Span{Start: 0, End: 3, FG: pal.Muted, Bold: true})
		i = 3
		for i < n {
			if text[i] == '#' && (text[i-1] == ' ' || text[i-1] == '\t') {
				spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
				break
			}
			i++
		}
		return spans
	}

	var spans []Span
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	// Support nested sequence dashes ("- - name: build").
	for i < n && text[i] == '-' && (i+1 == n || text[i+1] == ' ' || text[i+1] == '\t') {
		spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Warning, Bold: true})
		i++
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
	}

	afterColon := false
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if afterColon && (ch == '|' || ch == '>') {
			j := i + 1
			for j < n && (text[j] == '-' || text[j] == '+' || (text[j] >= '1' && text[j] <= '9')) {
				j++
			}
			if j == n || text[j] == ' ' || text[j] == '\t' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword, Bold: true})
				i = j
				afterColon = false
				continue
			}
		}
		if (ch == '&' || ch == '*') && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			afterColon = false
			continue
		}
		if !afterColon && ch == '<' && i+2 < n && text[i+1] == '<' && text[i+2] == ':' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Accent, Bold: true})
			i += 3
			afterColon = true
			continue
		}
		if ch == '!' && i+1 < n && (text[i+1] == '!' || isFastIdentStart(text[i+1])) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == '/') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch == '$' && i+1 < n && text[i+1] == '{' {
			if i+2 < n && text[i+2] == '{' {
				j := i + 3
				for j+1 < n && (text[j] != '}' || text[j+1] != '}') {
					j++
				}
				end := n
				if j+1 < n {
					end = j + 2
				}
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Accent})
				i = end
				continue
			}
			j := i + 2
			for j < n && text[j] != '}' {
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			j := i + 1
			for j < n {
				if q == '"' && text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if q == '\'' && text[j] == '\'' && j+1 < n && text[j+1] == '\'' {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !afterColon && k < n && text[k] == ':' && (k+1 == n || text[k+1] == ' ' || text[k+1] == '\t') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = k + 1
				afterColon = true
				continue
			}
			if q == '"' {
				spans = appendYAMLInterpolatedDoubleString(spans, text, i, j, pal, escFG)
			} else {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			}
			i = j
			afterColon = false
			continue
		}
		if ch == ':' && (i+1 == n || text[i+1] == ' ' || text[i+1] == '\t') {
			afterColon = true
			i++
			continue
		}
		if ch == ',' || ch == '[' || ch == '{' {
			afterColon = false
			i++
			continue
		}
		if !afterColon && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == '[' || text[i-1] == '{' || text[i-1] == ',') &&
			(isFastIdentStart(ch) || (ch >= '0' && ch <= '9') || ch == '.') {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == '.' || text[j] == '/') {
				j++
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if k < n && text[k] == ':' && (k+1 == n || text[k+1] == ' ' || text[k+1] == '\t') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = k + 1
				afterColon = true
				continue
			}
		}
		if ch == '~' && (i+1 == n || text[i+1] == ' ' || text[i+1] == '\t' || text[i+1] == ',' || text[i+1] == ']' || text[i+1] == '}' || text[i+1] == '#') {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Number})
			i++
			continue
		}
		// Standalone scalar token: check strict YAML number / ISO-8601 timestamp or bool/null.
		if (i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == '[' || text[i-1] == '{' || text[i-1] == ',' || text[i-1] == ':') &&
			(isFastIdentStart(ch) || (ch >= '0' && ch <= '9') || ch == '-' || ch == '+' || ch == '.') {
			j := i + 1
			for j < n && text[j] != ' ' && text[j] != '\t' && text[j] != ',' && text[j] != ']' && text[j] != '}' && text[j] != '#' {
				j++
			}
			tok := text[i:j]
			if yamlBoolNull[tok] || isValidYAMLNumberOrDate(tok) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}
	return spans
}

func isValidYAMLNumberOrDate(tok string) bool {
	if len(tok) == 0 {
		return false
	}
	// ISO-8601 date prefix YYYY-MM-DD...
	if len(tok) >= 10 && tok[4] == '-' && tok[7] == '-' &&
		tok[0] >= '0' && tok[0] <= '9' && tok[1] >= '0' && tok[1] <= '9' &&
		tok[2] >= '0' && tok[2] <= '9' && tok[3] >= '0' && tok[3] <= '9' &&
		tok[5] >= '0' && tok[5] <= '9' && tok[6] >= '0' && tok[6] <= '9' &&
		tok[8] >= '0' && tok[8] <= '9' && tok[9] >= '0' && tok[9] <= '9' {
		return true
	}
	s := tok
	if s[0] == '+' || s[0] == '-' {
		s = s[1:]
	}
	if len(s) == 0 {
		return false
	}
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		digits := 0
		for i := 2; i < len(s); i++ {
			if isHexDigit(s[i]) {
				digits++
			} else if s[i] != '_' {
				return false
			}
		}
		return digits > 0
	}
	if len(s) > 2 && s[0] == '0' && (s[1] == 'o' || s[1] == 'O') {
		digits := 0
		for i := 2; i < len(s); i++ {
			if s[i] >= '0' && s[i] <= '7' {
				digits++
			} else if s[i] != '_' {
				return false
			}
		}
		return digits > 0
	}
	if len(s) > 2 && s[0] == '0' && (s[1] == 'b' || s[1] == 'B') {
		digits := 0
		for i := 2; i < len(s); i++ {
			if s[i] == '0' || s[i] == '1' {
				digits++
			} else if s[i] != '_' {
				return false
			}
		}
		return digits > 0
	}
	hasDigit := false
	dots := 0
	seenExp := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			hasDigit = true
			continue
		}
		if c == '_' {
			continue
		}
		if c == '.' && !seenExp && dots == 0 {
			dots++
			continue
		}
		if (c == 'e' || c == 'E') && !seenExp && hasDigit {
			seenExp = true
			hasDigit = false
			if i+1 < len(s) && (s[i+1] == '+' || s[i+1] == '-') {
				i++
			}
			continue
		}
		return false
	}
	return hasDigit
}

func appendYAMLInterpolatedDoubleString(spans []Span, text string, start, end int, pal Palette, escFG tcell.Color) []Span {
	n := len(text)
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start + 1
	for j < end {
		if text[j] == '"' {
			break
		}
		if text[j] == '\\' {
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
		if text[j] == '$' && j+1 < end && text[j+1] == '{' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			k := j + 2
			if k < end && text[k] == '{' {
				k++
				for k+1 < end && (text[k] != '}' || text[k+1] != '}') {
					k++
				}
				if k+1 < end {
					k += 2
				} else {
					k = end
				}
			} else {
				for k < end && text[k] != '}' && text[k] != '"' {
					k++
				}
				if k < end && text[k] == '}' {
					k++
				}
			}
			spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.Accent})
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

// ---------------- TOML ----------------

func matchTOMLTableHeader(text string, trim int) (end int, ok bool) {
	n := len(text)
	if trim >= n || text[trim] != '[' {
		return 0, false
	}
	isDouble := trim+1 < n && text[trim+1] == '['
	j := trim + 1
	if isDouble {
		j++
	}
	hasKey := false
	for j < n && text[j] != ']' {
		c := text[j]
		if c == ' ' || c == '\t' || c == '.' {
			j++
			continue
		}
		if c == '"' || c == '\'' {
			// Reject triple-quoted multiline strings inside [...].
			if j+2 < n && text[j+1] == c && text[j+2] == c {
				return 0, false
			}
			q := c
			j++
			for j < n && text[j] != q {
				if q == '"' && text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				j++
			}
			if j >= n {
				return 0, false
			}
			j++
			hasKey = true
			continue
		}
		if isFastIdentPart(c) || c == '-' {
			// Note: TOML array `[8080, 8443]` has `,` which fails below; pure `[0]` without trailing `,` is valid bare key `[0]`.
			hasKey = true
			j++
			continue
		}
		return 0, false
	}
	if !hasKey || j >= n || text[j] != ']' {
		return 0, false
	}
	j++
	if isDouble {
		if j >= n || text[j] != ']' {
			return 0, false
		}
		j++
	}
	// Only whitespace and an optional `# comment` may follow a valid TOML table header.
	k := j
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k < n && text[k] != '#' {
		return 0, false
	}
	return j, true
}

func scanTOMLTripleQuote(text string, start int, quote byte, raw bool) (end int, closed bool) {
	n := len(text)
	for j := start; j < n; j++ {
		if !raw && text[j] == '\\' && j+1 < n {
			j++
			continue
		}
		if j+2 < n && text[j] == quote && text[j+1] == quote && text[j+2] == quote {
			// TOML 1.0 permits up to two extra quotes immediately before the closing delimiter ("""" / """"").
			extra := 0
			for extra < 2 && j+3+extra < n && text[j+3+extra] == quote {
				extra++
			}
			return j + 3 + extra, true
		}
	}
	return n, false
}

func nextTOMLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	switch in {
	case stateTripleDouble:
		end, closed := scanTOMLTripleQuote(text, 0, '"', false)
		if !closed {
			return stateTripleDouble
		}
		i = end
	case stateLiteralTripleSingle:
		end, closed := scanTOMLTripleQuote(text, 0, '\'', true)
		if !closed {
			return stateLiteralTripleSingle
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
		if (ch == '"' || ch == '\'') && i+2 < n && text[i+1] == ch && text[i+2] == ch {
			raw := ch == '\''
			end, closed := scanTOMLTripleQuote(text, i+3, ch, raw)
			if !closed {
				if ch == '"' {
					return stateTripleDouble
				}
				return stateLiteralTripleSingle
			}
			i = end
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			raw := q == '\''
			i++
			for i < n {
				if !raw && text[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if text[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return StateNormal
}

func highlightTOMLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	switch in {
	case stateTripleDouble:
		end, closed := scanTOMLTripleQuote(text, 0, '"', false)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, stateTripleDouble
		}
		i = end
	case stateLiteralTripleSingle:
		end, closed := scanTOMLTripleQuote(text, 0, '\'', true)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, stateLiteralTripleSingle
		}
		i = end
	}

	if in == StateNormal {
		trim := 0
		for trim < n && (text[trim] == ' ' || text[trim] == '\t') {
			trim++
		}
		if hdrEnd, ok := matchTOMLTableHeader(text, trim); ok {
			spans = appendSpan(spans, n, Span{Start: trim, End: hdrEnd, FG: pal.Type, Bold: true})
			i = hdrEnd
		}
	}

	afterEq := false
	noDottedKeyUntil := 0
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
		if ch == '=' {
			afterEq = true
			i++
			continue
		}
		if ch == ',' || ch == '{' {
			afterEq = false
			noDottedKeyUntil = 0
			i++
			continue
		}
		if (ch == '"' || ch == '\'') && i+2 < n && text[i+1] == ch && text[i+2] == ch {
			raw := ch == '\''
			end, closed := scanTOMLTripleQuote(text, i+3, ch, raw)
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
			if !closed {
				if ch == '"' {
					out = stateTripleDouble
				} else {
					out = stateLiteralTripleSingle
				}
				break
			}
			i = end
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			raw := q == '\''
			j := i + 1
			for j < n {
				if !raw && text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !afterEq && k < n && (text[k] == '=' || text[k] == '.') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if !raw {
				var end int
				spans, end = appendEscapedDoubleString(spans, text, i, pal, false)
				i = end
			} else {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
				i = j
			}
			continue
		}
		// Dotted key before '=' (including bare prefix before quoted segment like `cfg.'unix'.enabled = true`).
		if !afterEq && i >= noDottedKeyUntil && (isFastIdentStart(ch) || (ch >= '0' && ch <= '9')) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == '.') {
				j++
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if k < n && (text[k] == '=' || (text[j-1] == '.' && (text[k] == '"' || text[k] == '\''))) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			noDottedKeyUntil = j
		}
		// Numbers & ISO 8601 dates/times.
		if ((ch >= '0' && ch <= '9') || ((ch == '-' || ch == '+') && i+1 < n && ((text[i+1] >= '0' && text[i+1] <= '9') || text[i+1] == 'i' || text[i+1] == 'n'))) &&
			(i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.' || text[j] == '-' || text[j] == ':' || text[j] == '+') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			word := text[i:j]
			if word == "true" || word == "false" || word == "inf" || word == "nan" {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

// ---------------- Go Modules (go.mod, go.work, go.sum) ----------------

func nextGoModLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == stateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	}
	for i < n {
		ch := text[i]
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
		if ch == '"' || ch == '`' {
			q := ch
			j := i + 1
			for j < n {
				if q == '"' && text[j] == '\\' && j+1 < n {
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
			continue
		}
		i++
	}
	return StateNormal
}

func isGoModDirective(word string) bool {
	switch word {
	case "module", "go", "toolchain", "require", "replace", "exclude", "retract", "use", "godebug", "ignore":
		return true
	}
	return false
}

func isGoModVersionToken(tok string) bool {
	if len(tok) < 2 {
		return false
	}
	if tok[0] == 'v' && tok[1] >= '0' && tok[1] <= '9' {
		return true
	}
	if tok[0] >= '0' && tok[0] <= '9' && strings.IndexByte(tok, '.') > 0 {
		return true
	}
	if strings.HasPrefix(tok, "go1.") && len(tok) > 4 && tok[4] >= '0' && tok[4] <= '9' {
		return true
	}
	return tok == "default" || tok == "latest" || tok == "none" || tok == "upgrade" || tok == "patch"
}

func highlightGoModLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == stateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	}

	firstTok := true
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' || ch == '\r' {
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
		if ch == '=' && i+1 < n && text[i+1] == '>' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Keyword})
			i += 2
			firstTok = false
			continue
		}
		if ch == '(' || ch == ')' || ch == '[' || ch == ']' || ch == ',' {
			if pal.Muted != 0 {
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
			}
			i++
			firstTok = false
			continue
		}
		if ch == '"' || ch == '`' {
			q := ch
			j := i + 1
			for j < n {
				if q == '"' && text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == q {
					j++
					break
				}
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			firstTok = false
			continue
		}

		// Scan whitespace-delimited bare token (stopping before //, /*, =>, or punctuation).
		j := i
		for j < n {
			c := text[j]
			if c == ' ' || c == '\t' || c == '\r' || c == '(' || c == ')' || c == '[' || c == ']' || c == ',' || c == '"' || c == '`' {
				break
			}
			if c == '/' && j+1 < n && (text[j+1] == '/' || text[j+1] == '*') {
				break
			}
			if c == '=' && j+1 < n && text[j+1] == '>' {
				break
			}
			j++
		}
		if j == i {
			i++
			continue
		}
		tok := text[i:j]
		switch {
		case firstTok && isGoModDirective(tok):
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
		case strings.HasPrefix(tok, "h1:") && len(tok) > 3:
			spans = appendSpan(spans, n, Span{Start: i, End: i + 3, FG: pal.Func})
			spans = appendSpan(spans, n, Span{Start: i + 3, End: j, FG: pal.String})
		case strings.HasSuffix(tok, "/go.mod") && isGoModVersionToken(tok[:len(tok)-len("/go.mod")]):
			split := j - len("/go.mod")
			spans = appendSpan(spans, n, Span{Start: i, End: split, FG: pal.Number})
			spans = appendSpan(spans, n, Span{Start: split, End: j, FG: pal.Keyword})
		case isGoModVersionToken(tok):
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
		case strings.IndexByte(tok, '=') > 0:
			eq := strings.IndexByte(tok, '=')
			spans = appendSpan(spans, n, Span{Start: i, End: i + eq, FG: pal.Func})
			if i+eq+1 < j {
				spans = appendSpan(spans, n, Span{Start: i + eq + 1, End: j, FG: pal.Number})
			}
		default:
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
		}
		firstTok = false
		i = j
	}
	return spans, out
}
