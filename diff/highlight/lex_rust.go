package highlight

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

var (
	rustKeywords = map[string]bool{
		"as": true, "async": true, "await": true, "break": true, "const": true,
		"continue": true, "crate": true, "dyn": true, "else": true, "enum": true,
		"extern": true, "false": true, "fn": true, "for": true, "if": true,
		"impl": true, "in": true, "let": true, "loop": true, "match": true,
		"mod": true, "move": true, "mut": true, "pub": true, "ref": true,
		"return": true, "self": true, "Self": true, "static": true, "struct": true,
		"super": true, "trait": true, "true": true, "type": true, "unsafe": true,
		"use": true, "where": true, "while": true,
	}

	rustTypes = map[string]bool{
		"bool": true, "char": true, "str": true,
		"i8": true, "i16": true, "i32": true, "i64": true, "i128": true, "isize": true,
		"u8": true, "u16": true, "u32": true, "u64": true, "u128": true, "usize": true,
		"f16": true, "f32": true, "f64": true, "f128": true,
	}
)

const (
	rsTokNone uint8 = iota
	rsTokKeyword
	rsTokBool
	rsTokType
)

var rustIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(rustKeywords)+len(rustTypes))
	for k := range rustTypes {
		m[k] = rsTokType
	}
	for k := range rustKeywords {
		switch k {
		case "true", "false":
			m[k] = rsTokBool
		case "Self":
			m[k] = rsTokType
		default:
			m[k] = rsTokKeyword
		}
	}
	return m
}()

func rustRawHashesFromState(st LexState) (int, bool) {
	if st == stateRawString {
		return 0, true
	}
	if st.base() == stateRustRaw {
		return int(st >> 8), true
	}
	return 0, false
}

func rustRawStateForHashes(hashes int) LexState {
	if hashes == 0 {
		return stateRawString
	}
	if hashes > 0 && hashes <= 255 {
		return stateRustRaw | LexState(uint32(hashes)<<8)
	}
	return StateNormal
}

// scanHashRawStringBody scans for closing `"###` matching hashes `#` characters
// (shared by Rust `r#"..."#` and Swift `#"..."#` raw strings).
func scanHashRawStringBody(text string, start, hashes int) (end int, closed bool) {
	n := len(text)
	for j := start; j < n; j++ {
		if text[j] != '"' {
			continue
		}
		if j+1+hashes > n {
			continue
		}
		ok := true
		for h := 0; h < hashes; h++ {
			if text[j+1+h] != '#' {
				ok = false
				break
			}
		}
		if ok {
			return j + 1 + hashes, true
		}
	}
	return n, false
}

func scanRustCharLiteral(text string, i int) (int, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '\'' {
		return 0, false
	}
	if text[i+1] == '\\' {
		j := i + 3
		limit := min(i+14, n)
		for j < limit {
			if text[j] == '\'' {
				return j + 1, true
			}
			if text[j] == ' ' || text[j] == '\t' || text[j] == '"' {
				return 0, false
			}
			j++
		}
		return 0, false
	}
	if text[i+1] == '\'' {
		return 0, false
	}
	// Decode exact single UTF-8 rune followed immediately by closing '\''.
	if text[i+1] < utf8.RuneSelf {
		if i+2 < n && text[i+2] == '\'' {
			return i + 3, true
		}
		return 0, false
	}
	r, w := utf8.DecodeRuneInString(text[i+1:])
	if (r == utf8.RuneError && w == 1) || i+1+w >= n || text[i+1+w] != '\'' {
		return 0, false
	}
	return i + 1 + w + 1, true
}

func matchRustRawPrefix(text string, i int) (prefixEnd, hashes int, ok bool) {
	if i > 0 && isFastIdentPart(text[i-1]) {
		return 0, 0, false
	}
	n := len(text)
	j := i
	if (text[j] == 'b' || text[j] == 'c') && j+1 < n && text[j+1] == 'r' {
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

func scanRustAttributeEnd(text string, i int) int {
	n := len(text)
	j := i + 2
	if text[i+1] == '!' {
		j++
	}
	depth := 1
	for j < n && depth > 0 {
		c := text[j]
		if c == '/' && j+1 < n && (text[j+1] == '/' || text[j+1] == '*') {
			// Abort single-span shortcut when comments appear inside #[...] so main loop lexes comments accurately.
			return i
		}
		if c == 'r' && j+2 < n && text[j+1] == '#' && isFastIdentStart(text[j+2]) && (j == 0 || !isFastIdentPart(text[j-1])) {
			k := j + 3
			for k < n && isFastIdentPart(text[k]) {
				k++
			}
			j = k
			continue
		}
		if bodyStart, hashes, ok := matchRustRawPrefix(text, j); ok {
			end, closed := scanHashRawStringBody(text, bodyStart, hashes)
			if !closed {
				return i
			}
			j = end
			continue
		}
		if (c == 'b' || c == 'c') && (j == 0 || !isFastIdentPart(text[j-1])) && j+1 < n {
			if text[j+1] == '"' {
				j++
				c = '"'
			} else if c == 'b' && text[j+1] == '\'' {
				if endChar, ok := scanRustCharLiteral(text, j+1); ok {
					j = endChar
					continue
				}
			}
		}
		if isFastIdentStart(c) && (j == 0 || !isFastIdentPart(text[j-1])) {
			k := j + 1
			for k < n && isFastIdentPart(text[k]) {
				k++
			}
			j = k
			continue
		}
		if c == '\'' {
			if endChar, ok := scanRustCharLiteral(text, j); ok {
				j = endChar
				continue
			}
			if j+1 < n && isFastIdentStart(text[j+1]) {
				k := j + 2
				for k < n && isFastIdentPart(text[k]) {
					k++
				}
				j = k
				continue
			}
			j++
			continue
		}
		if c == '"' {
			j++
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			continue
		}
		switch c {
		case '[':
			depth++
		case ']':
			depth--
		}
		j++
	}
	if depth != 0 {
		return i
	}
	return j
}

func precomputeRustAttrBrackets(text string, start int) map[int]int {
	n := len(text)
	var stack []int
	var matches map[int]int
	for j := start; j < n; {
		c := text[j]
		if c == '/' && j+1 < n && text[j+1] == '/' {
			break
		}
		if c == '/' && j+1 < n && text[j+1] == '*' {
			end, rem := scanBlockCommentDepth(text, j+2, 1, true)
			if rem > 0 {
				break
			}
			j = end
			continue
		}
		if c == 'r' && j+2 < n && text[j+1] == '#' && isFastIdentStart(text[j+2]) && (j == 0 || !isFastIdentPart(text[j-1])) {
			j += 3
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			continue
		}
		if bodyStart, hashes, ok := matchRustRawPrefix(text, j); ok {
			end, closed := scanHashRawStringBody(text, bodyStart, hashes)
			if !closed {
				break
			}
			j = end
			continue
		}
		if (c == 'b' || c == 'c') && (j == 0 || !isFastIdentPart(text[j-1])) && j+1 < n {
			if text[j+1] == '"' {
				j++
				c = '"'
			} else if c == 'b' && text[j+1] == '\'' {
				if endChar, ok := scanRustCharLiteral(text, j+1); ok {
					j = endChar
					continue
				}
			}
		}
		if c == '\'' {
			if endChar, ok := scanRustCharLiteral(text, j); ok {
				j = endChar
				continue
			}
			if j+1 < n && isFastIdentStart(text[j+1]) {
				j += 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				continue
			}
			j++
			continue
		}
		if c == '"' {
			j++
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			continue
		}
		if c == '[' {
			stack = append(stack, j)
		} else if c == ']' && len(stack) > 0 {
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if matches == nil {
				matches = make(map[int]int)
			}
			matches[open] = j
		}
		j++
	}
	return matches
}

func nextRustLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if initDepth := jvmBlockCommentDepth(in, true); initDepth > 0 {
		end, rem := scanBlockCommentDepth(text, 0, initDepth, true)
		if rem > 0 {
			return jvmBlockCommentState(rem, true)
		}
		i = end
	} else if hashes, ok := rustRawHashesFromState(in); ok {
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
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			end, rem := scanBlockCommentDepth(text, i+2, 1, true)
			if rem > 0 {
				return jvmBlockCommentState(rem, true)
			}
			i = end
			continue
		}
		if bodyStart, hashes, ok := matchRustRawPrefix(text, i); ok {
			end, closed := scanHashRawStringBody(text, bodyStart, hashes)
			if !closed {
				return rustRawStateForHashes(hashes)
			}
			i = end
			continue
		}
		if (ch == 'b' || ch == 'c') && (i == 0 || !isFastIdentPart(text[i-1])) && i+1 < n {
			if text[i+1] == '"' {
				i++
				ch = '"'
			} else if ch == 'b' && text[i+1] == '\'' {
				if endChar, ok := scanRustCharLiteral(text, i+1); ok {
					i = endChar
					continue
				}
			}
		}
		if ch == '\'' {
			if endChar, ok := scanRustCharLiteral(text, i); ok {
				i = endChar
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				j := i + 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				i = j
				continue
			}
			i++
			continue
		}
		if ch == '"' {
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			i = j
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

func highlightRustLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if initDepth := jvmBlockCommentDepth(in, true); initDepth > 0 {
		end, rem := scanBlockCommentDepth(text, 0, initDepth, true)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		if rem > 0 {
			return spans, jvmBlockCommentState(rem, true)
		}
		i = end
	} else if hashes, ok := rustRawHashesFromState(in); ok {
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
	noRustAttrClose := false
	failedRustAttr := 0
	var rustBracketMap map[int]int
	rustBracketMapBuilt := false
	lastRustBracket := -2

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
			end, rem := scanBlockCommentDepth(text, i+2, 1, true)
			if rem > 0 {
				out = jvmBlockCommentState(rem, true)
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// Outer #[...] or inner #![...] attributes.
		if !noRustAttrClose && ch == '#' && (i+1 < n && (text[i+1] == '[' || (text[i+1] == '!' && i+2 < n && text[i+2] == '['))) {
			if lastRustBracket != -2 && i+2 > lastRustBracket {
				noRustAttrClose = true
			} else {
				tryAttr := true
				if rustBracketMapBuilt {
					openBr := i + 1
					if text[openBr] == '!' {
						openBr++
					}
					if _, ok := rustBracketMap[openBr]; !ok {
						tryAttr = false
					}
				}
				if tryAttr {
					if attrEnd := scanRustAttributeEnd(text, i); attrEnd > i {
						spans = appendSpan(spans, n, Span{Start: i, End: attrEnd, FG: pal.Accent})
						i = attrEnd
						continue
					}
					if lastRustBracket == -2 {
						lastRustBracket = strings.LastIndexByte(text, ']')
						if lastRustBracket < i+2 {
							noRustAttrClose = true
						}
					}
					if !noRustAttrClose && !rustBracketMapBuilt {
						failedRustAttr++
						if failedRustAttr >= 4 {
							rustBracketMap = precomputeRustAttrBrackets(text, i)
							rustBracketMapBuilt = true
						}
					}
				}
			}
		}
		// Raw strings: r"...", r#"..."#, br"...", cr"...", or byte / C string / byte char prefix: b"...", c"...", b'x'
		if ch == 'r' || ch == 'b' || ch == 'c' {
			if bodyStart, hashes, ok := matchRustRawPrefix(text, i); ok {
				end, closed := scanHashRawStringBody(text, bodyStart, hashes)
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				if !closed {
					out = rustRawStateForHashes(hashes)
					break
				}
				i = end
				continue
			}
			if (ch == 'b' || ch == 'c') && (i == 0 || !isFastIdentPart(text[i-1])) && i+1 < n {
				if text[i+1] == '"' {
					spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
					i++
					ch = '"'
				} else if ch == 'b' && text[i+1] == '\'' {
					if endChar, ok := scanRustCharLiteral(text, i+1); ok {
						spans = appendSpan(spans, n, Span{Start: i, End: endChar, FG: pal.String})
						i = endChar
						continue
					}
				}
			}
		}
		// Rust lifetimes ('a, 'static, '_) vs character literals ('x', '\n', '\'').
		if ch == '\'' {
			if endChar, ok := scanRustCharLiteral(text, i); ok {
				spans = appendSpan(spans, n, Span{Start: i, End: endChar, FG: pal.String})
				i = endChar
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				j := i + 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			i++
			continue
		}
		// Double-quoted Rust string with escapes (\n, \x7f, \u{...}) and format! {arg:?} placeholders.
		if ch == '"' {
			segStart := i
			j := i + 1
			for j < n {
				c := text[j]
				if c == '"' {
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
				if c == '{' && canHighlightEsc {
					if j+1 < n && text[j+1] == '{' {
						j += 2
						continue
					}
					k := j + 1
					for k < n && text[k] != '}' && text[k] != '"' && text[k] != '{' {
						k++
					}
					if k < n && text[k] == '}' {
						if j > segStart {
							spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
						}
						spans = appendSpan(spans, n, Span{Start: j, End: k + 1, FG: escFG})
						segStart = k + 1
						j = k + 1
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
			i = j
			continue
		}
		// Numeric literal (including hex/bin/oct, underscores, and 1.5e-3_f64 exponents).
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
			continue
		}
		// Raw identifier r#type.
		if ch == 'r' && i+2 < n && text[i+1] == '#' && isFastIdentStart(text[i+2]) {
			j := i + 3
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if j < n && text[j] == '!' && (j+1 >= n || text[j+1] != '=') {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Func})
				i = j + 1
				continue
			}
			if len(word) >= 2 && len(word) <= 8 {
				switch rustIdentMap[word] {
				case rsTokKeyword:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
					i = j
					continue
				case rsTokBool:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
					i = j
					continue
				case rsTokType:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
					i = j
					continue
				}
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
		i++
	}
	return spans, out
}
