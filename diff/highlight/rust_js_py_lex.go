package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	rustTypes = map[string]bool{
		"bool": true, "char": true, "str": true,
		"i8": true, "i16": true, "i32": true, "i64": true, "i128": true, "isize": true,
		"u8": true, "u16": true, "u32": true, "u64": true, "u128": true, "usize": true,
		"f16": true, "f32": true, "f64": true, "f128": true,
	}

	jsExtraKeywords = map[string]bool{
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

const (
	jsTokKindMask   uint8 = 0x07
	jsTokNone       uint8 = 0
	jsTokKeyword    uint8 = 1
	jsTokConst      uint8 = 2
	jsTokType       uint8 = 3
	jsFlagRegexPref uint8 = 1 << 4
)

var jsIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(jsExtraKeywords)+len(tsTypes)+len(jsRegexPrefixKeywords))
	for k := range tsTypes {
		m[k] = jsTokType
	}
	for k := range jsExtraKeywords {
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

// ---------------- Rust SOTA Lexer ----------------

func rustRawHashesFromState(st LexState) (int, bool) {
	if st == StateRawString {
		return 0, true
	}
	if st.base() == StateRustRaw {
		return int(st >> 8), true
	}
	return 0, false
}

func rustRawStateForHashes(hashes int) LexState {
	if hashes == 0 {
		return StateRawString
	}
	if hashes > 0 && hashes <= 255 {
		return StateRustRaw | LexState(uint32(hashes)<<8)
	}
	return StateNormal
}

func scanRustRawStringBody(text string, start, hashes int) (end int, closed bool) {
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
		if bodyStart, hashes, ok := matchRustRawPrefix(text, j); ok {
			end, closed := scanRustRawStringBody(text, bodyStart, hashes)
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
		if c == '[' {
			depth++
		} else if c == ']' {
			depth--
		}
		j++
	}
	if depth != 0 {
		return i
	}
	return j
}

func nextRustLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return StateBlockComment
		}
		i = idx + 2
	} else if hashes, ok := rustRawHashesFromState(in); ok {
		end, closed := scanRustRawStringBody(text, 0, hashes)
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
		if bodyStart, hashes, ok := matchRustRawPrefix(text, i); ok {
			end, closed := scanRustRawStringBody(text, bodyStart, hashes)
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
	if in == StateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, StateBlockComment
		}
	} else if hashes, ok := rustRawHashesFromState(in); ok {
		end, closed := scanRustRawStringBody(text, 0, hashes)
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
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// Outer #[...] or inner #![...] attributes.
		if !noRustAttrClose && ch == '#' && (i+1 < n && (text[i+1] == '[' || (text[i+1] == '!' && i+2 < n && text[i+2] == '['))) {
			if attrEnd := scanRustAttributeEnd(text, i); attrEnd > i {
				spans = appendSpan(spans, n, Span{Start: i, End: attrEnd, FG: pal.Accent})
				i = attrEnd
				continue
			}
			noRustAttrClose = strings.IndexByte(text[i+2:], ']') < 0
		}
		// Raw strings: r"...", r#"..."#, br"...", cr"...", or byte / C string / byte char prefix: b"...", c"...", b'x'
		if ch == 'r' || ch == 'b' || ch == 'c' {
			if bodyStart, hashes, ok := matchRustRawPrefix(text, i); ok {
				end, closed := scanRustRawStringBody(text, bodyStart, hashes)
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

// ---------------- JS / TS / JSX / TSX SOTA Lexer ----------------

func scanJSNumberEnd(text string, i int) int {
	n := len(text)
	ch := text[i]
	if !((ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) ||
		(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.')))) {
		return i
	}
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
	return j
}

func nextJSLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == StateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return StateBlockComment
		}
		i = idx + 2
	} else if in == StateRawString {
		end, closed := scanJSTemplateEnd(text, 0)
		if !closed {
			return StateRawString
		}
		i = end
	}
	canRegex := true
	noRegexSlashFrom := n
	noRegexBracketFrom := n
	noJSXGT := false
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
			return StateBlockComment
		}
		if ch == '/' && canRegex {
			var endRegex int
			var ok bool
			endRegex, ok, noRegexSlashFrom, noRegexBracketFrom = scanJSRegexLiteralBounded(text, i, noRegexSlashFrom, noRegexBracketFrom)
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
				if _, endTag, ok := probeJSXTag(text, i); ok {
					i = endTag
					canRegex = true
					continue
				}
				noJSXGT = i+2 < n && strings.IndexByte(text[i+2:], '>') < 0
			}
		}
		if ch == '`' {
			end, closed := scanJSTemplateEnd(text, i+1)
			if !closed {
				return StateRawString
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
	n := len(text)
	k := exprStart
	brace := 1
	for k < n && brace > 0 {
		ch := text[k]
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
			continue
		}
		if ch == '`' {
			endInner, closed := scanJSTemplateEnd(text, k+1)
			if !closed {
				return n
			}
			k = endInner
			continue
		}
		if ch == '{' {
			brace++
		} else if ch == '}' {
			brace--
			if brace == 0 {
				return k
			}
		}
		k++
	}
	return n
}

func scanJSTemplateEnd(text string, start int) (end int, closed bool) {
	n := len(text)
	for j := start; j < n; j++ {
		if text[j] == '\\' && j+1 < n {
			j++
			continue
		}
		if text[j] == '`' {
			return j + 1, true
		}
		if text[j] == '$' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanJSTemplateExprEnd(text, j+2)
			if closeBrace >= n {
				return n, false
			}
			j = closeBrace
		}
	}
	return n, false
}

func scanJSRegexLiteral(text string, start int) (int, bool) {
	end, ok, _, _ := scanJSRegexLiteralBounded(text, start, len(text), len(text))
	return end, ok
}

func scanJSRegexLiteralBounded(text string, start, noSlashFrom, noBracketCloseFrom int) (int, bool, int, int) {
	n := len(text)
	if start >= noSlashFrom || start+1 >= n || text[start] != '/' || text[start+1] == '/' || text[start+1] == '*' || text[start+1] == '>' || text[start+1] == '=' {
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
	} else if unclassedStart < noSlashFrom {
		noSlashFrom = unclassedStart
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
	} else if in == StateRawString {
		var closed bool
		spans, i, closed = appendJSTemplateBody(spans, text, 0, 0, pal, depth)
		if !closed {
			return spans, StateRawString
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
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// JS/TS Regex literal /pattern/flags.
		if ch == '/' && canRegex {
			var endRegex int
			var ok bool
			endRegex, ok, noRegexSlashFrom, noRegexBracketFrom = scanJSRegexLiteralBounded(text, i, noRegexSlashFrom, noRegexBracketFrom)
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
				if nextSpans, nextIdx, ok := tryScanJSXTag(spans, text, i, pal, depth); ok {
					spans = nextSpans
					i = nextIdx
					canRegex = true
					continue
				}
				noJSXGT = i+2 < n && strings.IndexByte(text[i+2:], '>') < 0
			}
		}
		// Template literal `... ${expr} ...`
		if ch == '`' {
			var closed bool
			spans, i, closed = appendJSTemplateBody(spans, text, i, i+1, pal, depth)
			if !closed {
				out = StateRawString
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
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := openStart
	j := scanStart
	for j < n {
		c := text[j]
		if c == '`' {
			j++
			spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			return spans, j, true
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
		if c == '$' && j+1 < n && text[j+1] == '{' {
			if j > segStart {
				spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
			}
			spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
			exprStart := j + 2
			k := scanJSTemplateExprEnd(text, exprStart)
			if k > exprStart && depth+1 < maxInterpDepth {
				mark := len(spans)
				spans, _ = highlightJSLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
				shiftSpansFrom(spans, mark, exprStart)
			}
			if k < n && text[k] == '}' {
				spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
				j = k + 1
				segStart = j
				continue
			}
			return spans, n, false
		}
		j++
	}
	if n > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: n, FG: pal.String})
	}
	return spans, n, false
}

// probeJSXTag validates a single-line JSX tag without comments or unclosed templates.
func probeJSXTag(text string, start int) (closeIdx, endTag int, ok bool) {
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
	closeIdx, endTag, ok := probeJSXTag(text, start)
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

// ---------------- Python SOTA Lexer ----------------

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
	case StatePyTripleDouble:
		return '"', false, true
	case StatePyTripleSingle:
		return '\'', false, true
	case StatePyRawTripleDouble:
		return '"', true, true
	case StatePyRawTripleSingle:
		return '\'', true, true
	default:
		return 0, false, false
	}
}

func pyTripleStateFor(quote byte, raw bool) LexState {
	if raw {
		if quote == '"' {
			return StatePyRawTripleDouble
		}
		return StatePyRawTripleSingle
	}
	if quote == '"' {
		return StatePyTripleDouble
	}
	return StatePyTripleSingle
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

func scanUnicodeBraceOrHexEscape(text string, i int) int {
	n := len(text)
	if i+1 >= n {
		return n
	}
	if (text[i+1] == 'u' || text[i+1] == 'x') && i+2 < n && text[i+2] == '{' {
		j := i + 3
		for j < n && isCSSHexDigit(text[j]) {
			j++
		}
		if j < n && text[j] == '}' {
			return j + 1
		}
		return j
	}
	return scanGoStringEscape(text, i)
}
