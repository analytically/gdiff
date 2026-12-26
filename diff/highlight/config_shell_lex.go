package highlight

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

var (
	shBuiltins = map[string]bool{
		"alias": true, "bg": true, "bind": true, "builtin": true, "caller": true,
		"cd": true, "command": true, "compgen": true, "complete": true, "declare": true,
		"dirs": true, "disown": true, "echo": true, "enable": true, "eval": true,
		"exec": true, "exit": true, "fg": true, "getopts": true, "hash": true,
		"help": true, "history": true, "jobs": true, "kill": true, "let": true,
		"logout": true, "mapfile": true, "popd": true, "printf": true, "pushd": true,
		"pwd": true, "read": true, "readarray": true, "shift": true, "shopt": true,
		"source": true, "suspend": true, "test": true, "times": true, "trap": true,
		"type": true, "typeset": true, "ulimit": true, "umask": true, "unalias": true,
		"wait": true,
	}

	yamlBoolNull = map[string]bool{
		"true": true, "false": true, "null": true, "True": true, "False": true,
		"NULL": true, "TRUE": true, "FALSE": true, "yes": true, "no": true,
		"Yes": true, "No": true, "YES": true, "NO": true,
		".inf": true, ".Inf": true, ".INF": true, "-.inf": true, "+.inf": true,
		".nan": true, ".NaN": true, ".NAN": true,
	}
)

// ---------------- JSON / JSONC / JSON5 ----------------

func nextJSONLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return StateBlockComment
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
			return StateBlockComment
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
	if in == StateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, StateBlockComment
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
				out = StateBlockComment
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
			if isCSSHexDigit(s[i]) {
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

func nextTOMLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StatePyTripleDouble {
		end, closed := scanTripleQuote(text, 0, '"', false)
		if !closed {
			return StatePyTripleDouble
		}
		i = end
	} else if in == StatePyTripleSingle {
		end, closed := scanTripleQuote(text, 0, '\'', true)
		if !closed {
			return StatePyTripleSingle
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
			end, closed := scanTripleQuote(text, i+3, ch, raw)
			if !closed {
				if ch == '"' {
					return StatePyTripleDouble
				}
				return StatePyTripleSingle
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
	if in == StatePyTripleDouble {
		end, closed := scanTripleQuote(text, 0, '"', false)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, StatePyTripleDouble
		}
		i = end
	} else if in == StatePyTripleSingle {
		end, closed := scanTripleQuote(text, 0, '\'', true)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, StatePyTripleSingle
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
			end, closed := scanTripleQuote(text, i+3, ch, raw)
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
			if !closed {
				if ch == '"' {
					out = StatePyTripleDouble
				} else {
					out = StatePyTripleSingle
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

// ---------------- Shell / Bash / Zsh ----------------

func highlightShellLine(text string, pal Palette) []Span {
	n := len(text)
	if n == 0 {
		return nil
	}
	if strings.HasPrefix(text, "#!") {
		return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Comment, Bold: true, Italic: pal.commentItalic()})
	}
	var spans []Span
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String

	for i := 0; i < n; {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		// Unquoted backslash escape (e.g. `\"`, `\'`, `\$HOME`, `\;`).
		if ch == '\\' {
			if i+1 >= n {
				spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Muted})
				break
			}
			_, w := utf8.DecodeRuneInString(text[i+1:])
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1 + w, FG: escFG})
			i += 1 + w
			continue
		}
		if ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == ';' || text[i-1] == '|' || text[i-1] == '&' || text[i-1] == '(') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// ANSI-C string $'...\n...'
		if ch == '$' && i+1 < n && text[i+1] == '\'' {
			segStart := i
			j := i + 2
			for j < n {
				if text[j] == '\'' {
					j++
					break
				}
				if text[j] == '\\' {
					escEnd := scanGoStringEscape(text, j)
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
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			i = j
			continue
		}
		if ch == '\'' {
			j := i + 1
			for j < n && text[j] != '\'' {
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			continue
		}
		if ch == '"' {
			var end int
			spans, end = appendShellDoubleString(spans, text, i, pal)
			i = end
			continue
		}
		if ch == '`' {
			j := i + 1
			for j < n && text[j] != '`' {
				if text[j] == '\\' && j+1 < n {
					j++
				}
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '$' && i+1 < n {
			if end := scanShellDollarExpansion(text, i); end > i {
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Accent})
				i = end
				continue
			}
		}
		if ch == '-' && i+1 < n && (isFastIdentStart(text[i+1]) || (text[i+1] == '-' && i+2 < n && isFastIdentStart(text[i+2]))) &&
			(i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == '(' || text[i-1] == '[') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (text[j] >= '0' && text[j] <= '9') {
				j++
			}
			if j == n || (!isFastIdentPart(text[j]) && text[j] != '.') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				i = j
				continue
			}
		}
		if isFastIdentStart(ch) && (i == 0 || (text[i-1] != '/' && text[i-1] != '.' && text[i-1] != '-' && text[i-1] != '=')) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if j < n && (text[j] == '=' || (text[j] == '+' && j+1 < n && text[j+1] == '=')) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if k+1 < n && text[k] == '(' && text[k+1] == ')' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			delimAfter := j == n || text[j] == ' ' || text[j] == '\t' || text[j] == ';' || text[j] == ')' || text[j] == '|' || text[j] == '&'
			if delimAfter && shKeywords[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			} else if delimAfter && shBuiltins[word] {
				fg := escFG
				if fg == tcell.ColorDefault {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			}
			i = j
			continue
		}
		i++
	}
	return spans
}

func scanShellDollarExpansion(text string, i int) int {
	return scanShellDollarExpansionDepth(text, i, 0)
}

func scanShellDollarExpansionDepth(text string, i, depth int) int {
	n := len(text)
	if i+1 >= n || text[i] != '$' || depth > 24 {
		return i
	}
	c := text[i+1]
	if c == '{' || c == '(' {
		openCh := c
		closeCh := byte('}')
		if c == '(' {
			closeCh = ')'
		}
		j := i + 2
		d := 1
		for j < n && d > 0 {
			b := text[j]
			if b == '\\' && j+1 < n {
				j += 2
				continue
			}
			if b == '$' && j+1 < n && (text[j+1] == '{' || text[j+1] == '(') {
				if endExp := scanShellDollarExpansionDepth(text, j, depth+1); endExp > j {
					j = endExp
					continue
				}
			}
			if b == '\'' {
				j++
				for j < n && text[j] != '\'' {
					j++
				}
				if j < n {
					j++
				}
				continue
			}
			if b == '"' {
				j++
				for j < n && text[j] != '"' {
					if text[j] == '\\' && j+1 < n {
						j += 2
						continue
					}
					if text[j] == '$' && j+1 < n && (text[j+1] == '{' || text[j+1] == '(') {
						if endExp := scanShellDollarExpansionDepth(text, j, depth+1); endExp > j {
							j = endExp
							continue
						}
					}
					j++
				}
				if j < n {
					j++
				}
				continue
			}
			if b == openCh {
				d++
			} else if b == closeCh {
				d--
			}
			j++
		}
		return j
	}
	if isFastIdentStart(c) {
		j := i + 2
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		return j
	}
	if (c >= '0' && c <= '9') || c == '@' || c == '*' || c == '#' || c == '?' || c == '-' || c == '$' || c == '!' {
		return i + 2
	}
	return i
}

func appendShellDoubleString(spans []Span, text string, start int, pal Palette) ([]Span, int) {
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
		if c == '"' {
			j++
			break
		}
		if c == '\\' && j+1 < n {
			b := text[j+1]
			if b == '$' || b == '`' || b == '"' || b == '\\' {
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
			_, w := utf8.DecodeRuneInString(text[j+1:])
			j += 1 + w
			continue
		}
		if c == '$' {
			if endExp := scanShellDollarExpansion(text, j); endExp > j {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: endExp, FG: pal.Accent})
				j = endExp
				segStart = j
				continue
			}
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

// ---------------- Nix ----------------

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
		if c == '\'' && k+1 < limit && text[k+1] == '\'' {
			endMulti, _ := scanNixMultilineEndDepth(text[:limit], k+2, depth+1)
			k = endMulti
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
	if in == StateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return StateBlockComment
		}
		i = idx + 2
	} else if in == StateNixMultilineString {
		end, closed := scanNixMultilineEnd(text, 0)
		if !closed {
			return StateNixMultilineString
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
			return StateBlockComment
		}
		if ch == '"' {
			i = scanNixDoubleStringEnd(text, i, n, 0)
			continue
		}
		if ch == '\'' && i+1 < n && text[i+1] == '\'' {
			end, closed := scanNixMultilineEnd(text, i+2)
			if !closed {
				return StateNixMultilineString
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
	if in == StateBlockComment {
		var open bool
		var cSpans []Span
		cSpans, i, open = consumeBlockCommentPrefix(text, pal)
		if len(cSpans) > 0 {
			spans = appendSpan(spans, n, cSpans[0])
		}
		if open {
			return spans, StateBlockComment
		}
	} else if in == StateNixMultilineString {
		end, closed := scanNixMultilineEnd(text, 0)
		spans = appendNixInterpolatedSegment(spans, text, 0, end, pal, true, depth)
		if !closed {
			return spans, StateNixMultilineString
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
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '\'' && i+1 < n && text[i+1] == '\'' {
			end, closed := scanNixMultilineEnd(text, i+2)
			spans = appendNixInterpolatedSegment(spans, text, i, end, pal, true, depth)
			if !closed {
				out = StateNixMultilineString
				break
			}
			i = end
			continue
		}
		if ch == '"' {
			j := scanNixDoubleStringEnd(text, i, n, depth)
			spans = appendNixInterpolatedSegment(spans, text, i, j, pal, false, depth)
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
				if word == "true" || word == "false" || word == "null" {
					fg = pal.Number
				} else if word == "builtins" {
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

func appendNixInterpolatedSegment(spans []Span, text string, start, end int, pal Palette, multiline bool, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start
	if !multiline && j < end && text[j] == '"' {
		j++
	} else if multiline && j+1 < end && text[j] == '\'' && text[j+1] == '\'' {
		j += 2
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
