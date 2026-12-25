package highlight

import "strings"

var goBuiltins = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true,
}

var goTypes = map[string]bool{
	"any": true, "bool": true, "byte": true, "comparable": true, "complex64": true,
	"complex128": true, "error": true, "float32": true, "float64": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"rune": true, "string": true, "uint": true, "uint8": true, "uint16": true,
	"uint32": true, "uint64": true, "uintptr": true,
}

var goConsts = map[string]bool{
	"true": true, "false": true, "nil": true, "iota": true,
}

var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
}

// enhanceGoLine overlays crisp semantic Go highlighting (functions, methods,
// builtins, primitive types, constants, struct tags, and italic comments) on top
// of chroma spans so Go diffs pop cleanly across every theme.
func enhanceGoLine(text string, base []Span, pal Palette) []Span {
	spans, _ := enhanceGoLineState(text, base, pal, StateNormal)
	return spans
}

func enhanceGoLineState(text string, base []Span, pal Palette, in LexState) ([]Span, LexState) {
	if len(text) == 0 {
		return base, in
	}
	var overlays []Span
	n := len(text)
	i := 0
	out := StateNormal
	if in == StateBlockComment {
		j := 0
		for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
			j++
		}
		if j+1 >= n {
			return appendSpan(overlays, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), StateBlockComment
		}
		end := j + 2
		overlays = appendSpan(overlays, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		i = end
	} else if in == StateRawString {
		j := 0
		for j < n && text[j] != '`' {
			j++
		}
		if j >= n {
			return appendSpan(overlays, n, Span{Start: 0, End: n, FG: pal.String}), StateRawString
		}
		end := j + 1
		overlays = appendSpan(overlays, n, Span{Start: 0, End: end, FG: pal.String})
		i = end
	}
	trimmed := strings.TrimLeft(text, " \t")
	isFuncSig := strings.HasPrefix(trimmed, "func ")
	funcSigEnd := n
	if isFuncSig {
		if brace := findGoFuncBodyBrace(text); brace >= 0 {
			funcSigEnd = brace
		}
	}
	isTypeDecl := strings.HasPrefix(trimmed, "type ")
	typeDeclStart, typeDeclEnd := detectGoTypeDeclName(text)
	fieldStart, fieldEnd, typeZoneStart, isStructField := detectGoStructFieldDef(text)
	if !isStructField {
		fieldStart, fieldEnd, typeZoneStart = -1, -1, n
	}

	// Scan line while respecting strings and comments.
	for i < n {
		ch := text[i]
		// Line comment or Go compiler/linter directive (//go:build, //go:embed, //nolint).
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			if dirEnd := scanGoDirectivePrefix(text, i); dirEnd > i {
				overlays = appendSpan(overlays, n, Span{Start: i, End: dirEnd, FG: pal.Keyword})
				if dirEnd < n {
					overlays = appendSpan(overlays, n, Span{Start: dirEnd, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
				}
				break
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// Block comment /* ... */ -> comment tint (preventing quotes/apostrophes inside from opening literals).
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
			overlays = appendSpan(overlays, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// Double-quoted string literal with escape sequence & fmt verb highlighting.
		if ch == '"' {
			var end int
			overlays, end = appendGoInterpretedString(overlays, text, i, pal)
			i = end
			continue
		}
		// Raw string literal / struct tag.
		if ch == '`' {
			j := i + 1
			for j < n && text[j] != '`' {
				j++
			}
			if j < n {
				j++
			} else {
				out = StateRawString
			}
			fg := pal.String
			// Struct tags (e.g. `json:"name,omitempty"`) stand out nicely in type cyan.
			if out == StateNormal && strings.Contains(text[i:j], ":") && strings.Contains(text[i:j], `"`) {
				fg = pal.Type
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: fg})
			i = j
			continue
		}
		// Rune literal.
		if ch == '\'' {
			j := i + 1
			for j < n {
				if text[j] == '\\' {
					j += 2
					continue
				}
				if text[j] == '\'' {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		// Numeric literal (including hex/bin/oct/imag and signed scientific exponents like 1.5e-3, 0x1p-2).
		if ch >= '0' && ch <= '9' && (i == 0 || !isIdentChar(text[i-1])) {
			j := i + 1
			for j < n {
				c := text[j]
				if isIdentChar(c) || c == '.' {
					j++
					continue
				}
				if (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E' || text[j-1] == 'p' || text[j-1] == 'P') {
					j++
					continue
				}
				break
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		// Assignment, comparison, and arithmetic operators (matches GitHub Dark Default #79c0ff).
		if opLen := goOperatorLen(text, i); opLen > 0 {
			overlays = appendSpan(overlays, n, Span{Start: i, End: i + opLen, FG: pal.Number})
			i += opLen
			continue
		}
		// Identifier / keyword / type / builtin / function call / struct field.
		if isIdentStart(ch) {
			j := i + 1
			for j < n && isIdentChar(text[j]) {
				j++
			}
			word := text[i:j]
			isSelector := i > 0 && text[i-1] == '.'
			isCall := j < n && text[j] == '('
			isDeclCallOrGeneric := j < n && (text[j] == '(' || text[j] == '[')

			switch {
			case i == typeDeclStart && j == typeDeclEnd:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Type})
			case isStructField && i == fieldStart && j == fieldEnd:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			case !isSelector && goKeywords[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Keyword})
			case !isSelector && goConsts[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			case !isSelector && goTypes[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Type})
			case !isSelector && isCall && goBuiltins[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Warning})
			case !isSelector && isDeclCallOrGeneric && isFuncDeclName(text, i):
				// Match GitHub Dark Default: function & generic declarations are purple, call sites stay default FG.
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Func})
			case isSelector && !isCall && i < typeZoneStart && !isTypeDecl && !(isFuncSig && i < funcSigEnd) && !isTypeQualifiedSelector(text, i):
				// Field/member selector after dot (e.g. c.kMHAF32..., t.VerifiedAt, http.StatusOK).
				// Skip type positions (e.g. unsafe.Pointer in struct field defs, *sync.Mutex, []pkg.Type, func sigs).
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}

	if len(overlays) == 0 {
		return base, out
	}
	return overlays, out
}

func goOperatorLen(text string, i int) int {
	ch := text[i]
	if i+1 < len(text) {
		b := text[i+1]
		switch {
		case (ch == ':' || ch == '!' || ch == '=' || ch == '<' || ch == '>' ||
			ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '%' ||
			ch == '&' || ch == '|' || ch == '^') && b == '=':
			return 2
		case ch == '&' && b == '&',
			ch == '|' && b == '|',
			ch == '<' && (b == '-' || b == '<'),
			ch == '>' && b == '>',
			ch == '+' && b == '+',
			ch == '-' && b == '-':
			return 2
		}
	}
	switch ch {
	case '=', '<', '>', '+', '-', '*', '/', '%', '&', '|', '^', '!':
		return 1
	}
	return 0
}

// findGoFuncBodyBrace returns the byte index of the top-level '{' opening a Go
// function body (parenDepth == 0 and outside strings/comments), skipping braces
// inside parameter types such as interface{} or struct{...}.
func findGoFuncBodyBrace(text string) int {
	n := len(text)
	paren := 0
	bracket := 0
	typeBrace := 0
	for i := 0; i < n; i++ {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			break
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' {
			i += 2
			for i+1 < n && (text[i] != '*' || text[i+1] != '/') {
				i++
			}
			i++ // loop i++ advances past '/'
			continue
		}
		if ch == '`' {
			i++
			for i < n && text[i] != '`' {
				i++
			}
			continue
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
					break
				}
				i++
			}
			continue
		}
		switch ch {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '{':
			if paren == 0 && bracket == 0 && typeBrace == 0 {
				// Skip return-type literals like "func F() interface{} {" or "struct{} {".
				k := i - 1
				for k >= 0 && (text[k] == ' ' || text[k] == '\t') {
					k--
				}
				end := k + 1
				for k >= 0 && isIdentChar(text[k]) {
					k--
				}
				if kw := text[k+1 : end]; kw == "interface" || kw == "struct" {
					typeBrace++
					continue
				}
				return i
			}
			if typeBrace > 0 {
				typeBrace++
			}
		case '}':
			if typeBrace > 0 {
				typeBrace--
			}
		}
	}
	return -1
}

// isTypeQualifiedSelector reports whether a selector starting at start (right after '.')
// is preceded by a Go type prefix such as '*', '[]', or 'map['.
func isTypeQualifiedSelector(text string, dotIdentStart int) bool {
	k := dotIdentStart - 1 // '.'
	if k <= 0 {
		return false
	}
	k-- // last char of receiver ident
	for k >= 0 && isIdentChar(text[k]) {
		k--
	}
	if k < 0 {
		return false
	}
	if text[k] == '*' {
		return true
	}
	if text[k] == ']' {
		// Empty slice type "[]pkg.Type" is a type prefix; indexed expression "items[i].Field" is not.
		return k > 0 && text[k-1] == '['
	}
	return false
}

// detectGoStructFieldDef detects single-line Go struct field declarations such as
// "    kDFlash2DynConv1D unsafe.Pointer" or "    Name string `json:\"name\"`".
func detectGoStructFieldDef(text string) (fieldStart, fieldEnd, typeStart int, ok bool) {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n || !isIdentStart(text[i]) {
		return 0, 0, 0, false
	}
	fieldStart = i
	for i < n && isIdentChar(text[i]) {
		i++
	}
	fieldEnd = i
	name := text[fieldStart:fieldEnd]
	if goKeywords[name] || goConsts[name] || goTypes[name] {
		return 0, 0, 0, false
	}
	wsStart := i
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i == wsStart || i >= n {
		return 0, 0, 0, false
	}
	typeStart = i
	rest := text[typeStart:]
	switch {
	case rest[0] == '*',
		strings.HasPrefix(rest, "[]"),
		strings.HasPrefix(rest, "map["),
		strings.HasPrefix(rest, "chan "),
		strings.HasPrefix(rest, "<-chan "),
		strings.HasPrefix(rest, "func("),
		strings.HasPrefix(rest, "interface{"),
		strings.HasPrefix(rest, "struct{"):
		return fieldStart, fieldEnd, typeStart, true
	case rest[0] == '[':
		j := 1
		for j < len(rest) && ((rest[j] >= '0' && rest[j] <= '9') || rest[j] == '.') {
			j++
		}
		if j > 1 && j < len(rest) && rest[j] == ']' {
			return fieldStart, fieldEnd, typeStart, true
		}
	case isIdentStart(rest[0]):
		j := 1
		for j < len(rest) && isIdentChar(rest[j]) {
			j++
		}
		tok := rest[:j]
		if goKeywords[tok] || goConsts[tok] {
			return 0, 0, 0, false
		}
		// Optional package qualifier: pkg.Type
		if j < len(rest) && rest[j] == '.' && j+1 < len(rest) && isIdentStart(rest[j+1]) {
			j++
			for j < len(rest) && isIdentChar(rest[j]) {
				j++
			}
		}
		after := strings.TrimLeft(rest[j:], " \t")
		if after == "" || strings.HasPrefix(after, "//") || strings.HasPrefix(after, "/*") ||
			after[0] == '`' || after[0] == ',' || after[0] == '}' {
			return fieldStart, fieldEnd, typeStart, true
		}
	}
	return 0, 0, 0, false
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentChar(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func isFuncDeclName(text string, start int) bool {
	end := start
	for end > 0 && (text[end-1] == ' ' || text[end-1] == '\t') {
		end--
	}
	lo := 0
	for lo < end && (text[lo] == ' ' || text[lo] == '\t') {
		lo++
	}
	prefix := text[lo:end]
	if prefix == "func" {
		return true
	}
	if (!strings.HasPrefix(prefix, "func (") && !strings.HasPrefix(prefix, "func(")) || prefix[len(prefix)-1] != ')' {
		return false
	}
	openIdx := strings.IndexByte(prefix, '(')
	depth := 0
	for i := openIdx; i < len(prefix); i++ {
		switch prefix[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(prefix)-1 {
				return false
			}
		}
	}
	return depth == 0
}

// detectGoTypeDeclName locates the declared identifier in "type Foo ..." or "type Foo[T any] ...".
func detectGoTypeDeclName(text string) (start, end int) {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i+5 > n || text[i:i+4] != "type" || (text[i+4] != ' ' && text[i+4] != '\t') {
		return -1, -1
	}
	i += 5
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n || !isIdentStart(text[i]) {
		return -1, -1
	}
	start = i
	for i < n && isIdentChar(text[i]) {
		i++
	}
	return start, i
}

// scanGoDirectivePrefix returns the end offset of a Go compiler or linter directive
// prefix such as "//go:build", "//go:embed", "//go:noinline", or "//nolint(:...)".
func scanGoDirectivePrefix(text string, start int) int {
	rest := text[start+2:]
	if strings.HasPrefix(rest, "go:") && len(rest) > 3 && isIdentStart(rest[3]) {
		j := start + 6
		for j < len(text) && (isIdentChar(text[j]) || text[j] == '_') {
			j++
		}
		return j
	}
	if strings.HasPrefix(rest, "nolint") && (len(rest) == 6 || rest[6] == ':' || rest[6] == ' ' || rest[6] == '\t') {
		j := start + 8
		if j < len(text) && text[j] == ':' {
			j++
			for j < len(text) && (isIdentChar(text[j]) || text[j] == ',' || text[j] == '-') {
				j++
			}
		}
		return j
	}
	return start
}

// appendGoInterpretedString emits pal.String spans for a Go "..." literal while
// highlighting backslash escapes (\n, \", \x00, \u1234) and fmt verbs (%s, %+v, %06x, %w).
func appendGoInterpretedString(spans []Span, text string, start int, pal Palette) ([]Span, int) {
	n := len(text)
	escFG := pal.Warning
	if escFG == 0 || escFG == pal.String {
		escFG = pal.Type
	}
	segStart := start
	j := start + 1
	for j < n {
		ch := text[j]
		if ch == '"' {
			j++
			break
		}
		if ch == '\\' {
			escEnd := scanGoStringEscape(text, j)
			if escFG != pal.String {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: escEnd, FG: escFG})
				segStart = escEnd
			}
			j = escEnd
			continue
		}
		if ch == '%' && escFG != pal.String {
			if verbEnd := scanGoFmtVerb(text, j); verbEnd > j {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: verbEnd, FG: escFG})
				segStart = verbEnd
				j = verbEnd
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

func scanGoStringEscape(text string, i int) int {
	n := len(text)
	if i+1 >= n {
		return n
	}
	switch text[i+1] {
	case 'x':
		end := min(i+4, n)
		j := i + 2
		for j < end && isCSSHexDigit(text[j]) {
			j++
		}
		return j
	case 'u':
		end := min(i+6, n)
		j := i + 2
		for j < end && isCSSHexDigit(text[j]) {
			j++
		}
		return j
	case 'U':
		end := min(i+10, n)
		j := i + 2
		for j < end && isCSSHexDigit(text[j]) {
			j++
		}
		return j
	case '0', '1', '2', '3', '4', '5', '6', '7':
		end := min(i+4, n)
		j := i + 2
		for j < end && text[j] >= '0' && text[j] <= '7' {
			j++
		}
		return j
	default:
		return i + 2
	}
}

func scanGoFmtVerb(text string, i int) int {
	n := len(text)
	j := i + 1
	if j >= n || text[j] == '"' {
		return i
	}
	if text[j] == '%' {
		return j + 1
	}
	hasFlag := false
	for j < n {
		switch text[j] {
		case '+', '-', '#', ' ', '0':
			hasFlag = true
			j++
			continue
		}
		break
	}
	consumeArgIndex := func() bool {
		if j < n && text[j] == '[' {
			k := j + 1
			for k < n && text[k] >= '0' && text[k] <= '9' {
				k++
			}
			if k > j+1 && k < n && text[k] == ']' {
				j = k + 1
				return true
			}
		}
		return false
	}
	_ = consumeArgIndex()
	hasWidth := false
	if j < n && text[j] == '*' {
		hasWidth = true
		j++
	} else {
		wStart := j
		for j < n && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		hasWidth = j > wStart
	}
	hasPrec := false
	if j < n && text[j] == '.' {
		hasPrec = true
		j++
		_ = consumeArgIndex()
		if j < n && text[j] == '*' {
			j++
		} else {
			for j < n && text[j] >= '0' && text[j] <= '9' {
				j++
			}
		}
	}
	_ = consumeArgIndex()
	if j >= n {
		return i
	}
	switch text[j] {
	case 'v', 'T', 't', 'b', 'c', 'd', 'o', 'O', 'q', 'x', 'X', 'U', 's', 'p', 'w':
		return j + 1
	case 'e', 'E', 'f', 'F', 'g', 'G':
		// Avoid false-matching URL hex escapes like "%2f" or "%2e" when width has no flag or precision.
		if hasWidth && !hasFlag && !hasPrec {
			return i
		}
		return j + 1
	default:
		return i
	}
}
