package highlight

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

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

const (
	goTokNone uint8 = iota
	goTokKeyword
	goTokConst
	goTokType
	goTokBuiltin
)

var goIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(goKeywords)+len(goConsts)+len(goTypes)+len(goBuiltins))
	for k := range goBuiltins {
		m[k] = goTokBuiltin
	}
	for k := range goTypes {
		m[k] = goTokType
	}
	for k := range goConsts {
		m[k] = goTokConst
	}
	for k := range goKeywords {
		m[k] = goTokKeyword
	}
	return m
}()

// lookupGoIdent classifies Go keywords, constants, primitive types, and builtins
// using zero-hash length+word register comparisons (verified against goIdentMap in tests).
func lookupGoIdent(word string) uint8 {
	if len(word) < 2 || word[0] < 'a' || word[0] > 'v' {
		return goTokNone
	}
	switch len(word) {
	case 2:
		if word == "if" || word == "go" {
			return goTokKeyword
		}
	case 3:
		switch word {
		case "for", "var", "map":
			return goTokKeyword
		case "nil":
			return goTokConst
		case "int", "any":
			return goTokType
		case "len", "cap", "new", "max", "min":
			return goTokBuiltin
		}
	case 4:
		switch word {
		case "func", "type", "case", "else", "chan", "goto":
			return goTokKeyword
		case "true", "iota":
			return goTokConst
		case "bool", "byte", "int8", "rune", "uint":
			return goTokType
		case "make", "copy", "imag", "real":
			return goTokBuiltin
		}
	case 5:
		switch word {
		case "range", "const", "defer", "break":
			return goTokKeyword
		case "false":
			return goTokConst
		case "error", "int16", "int32", "int64", "uint8":
			return goTokType
		case "close", "clear", "panic", "print":
			return goTokBuiltin
		}
	case 6:
		switch word {
		case "return", "struct", "switch", "select", "import":
			return goTokKeyword
		case "string", "uint16", "uint32", "uint64":
			return goTokType
		case "append", "delete":
			return goTokBuiltin
		}
	case 7:
		switch word {
		case "package", "default":
			return goTokKeyword
		case "float32", "float64", "uintptr":
			return goTokType
		case "complex", "println", "recover":
			return goTokBuiltin
		}
	case 8:
		if word == "continue" {
			return goTokKeyword
		}
	case 9:
		if word == "interface" {
			return goTokKeyword
		}
		if word == "complex64" {
			return goTokType
		}
	case 10:
		if word == "comparable" || word == "complex128" {
			return goTokType
		}
	case 11:
		if word == "fallthrough" {
			return goTokKeyword
		}
	}
	return goTokNone
}

func nextGoLexState(text string, in LexState) LexState {
	n := len(text)
	if n == 0 {
		return in
	}
	i := 0
	if in == stateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	} else if in == stateRawString {
		idx := strings.IndexByte(text, '`')
		if idx < 0 {
			return stateRawString
		}
		i = idx + 1
	}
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
			return stateBlockComment
		}
		if ch == '`' {
			j := i + 1
			for j < n && text[j] != '`' {
				j++
			}
			if j < n {
				i = j + 1
				continue
			}
			return stateRawString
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

// highlightGoLine produces semantic Go syntax spans (functions, methods, builtins,
// primitive types, constants, struct tags, string escapes/verbs, and italic comments).
func highlightGoLine(text string, pal Palette) []Span {
	spans, _ := highlightGoLineState(text, pal, StateNormal)
	return spans
}

func highlightGoLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	if len(text) == 0 {
		return nil, in
	}
	var spans []Span
	n := len(text)
	i := 0
	out := StateNormal
	if in == stateBlockComment {
		j := 0
		for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
			j++
		}
		if j+1 >= n {
			return appendSpan(spans, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), stateBlockComment
		}
		end := j + 2
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		i = end
	} else if in == stateRawString {
		j := 0
		for j < n && text[j] != '`' {
			j++
		}
		if j >= n {
			return appendSpan(spans, n, Span{Start: 0, End: n, FG: pal.String}), stateRawString
		}
		end := j + 1
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		i = end
	}
	ws := i
	for ws < n && (text[ws] == ' ' || text[ws] == '\t') {
		ws++
	}
	trimmed := text[ws:]
	isFuncSig := strings.HasPrefix(trimmed, "func ") || strings.HasPrefix(trimmed, "func\t") || strings.HasPrefix(trimmed, "func(")
	funcSigStart := i
	funcSigEnd := n
	if !isFuncSig && strings.Index(text[i:], "func(") >= 0 {
		if rel := findInlineGoFuncLiteral(text[i:]); rel >= 0 {
			isFuncSig = true
			funcSigStart = i + rel
		}
	}
	if isFuncSig {
		if brace := findGoFuncBodyBrace(text[funcSigStart:]); brace >= 0 {
			funcSigEnd = funcSigStart + brace
		}
	}
	isTypeDecl := strings.HasPrefix(trimmed, "type ") || strings.HasPrefix(trimmed, "type\t")
	typeDeclStart, typeDeclEnd := -1, -1
	if isTypeDecl {
		ts, te := detectGoTypeDeclName(text[i:])
		if ts >= 0 {
			typeDeclStart, typeDeclEnd = i+ts, i+te
		}
	}
	fieldStart, fieldEnd, typeZoneStart, isStructField := -1, -1, n, false
	if i == 0 && !isFuncSig && !isTypeDecl {
		fieldStart, fieldEnd, typeZoneStart, isStructField = detectGoStructFieldDef(text)
		if !isStructField {
			fieldStart, fieldEnd, typeZoneStart = -1, -1, n
		}
	}

	// Scan line while respecting strings and comments.
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		// Line comment or Go compiler/linter directive (//go:build, //go:embed, //nolint).
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			if dirEnd := scanGoDirectivePrefix(text, i); dirEnd > i {
				spans = appendSpan(spans, n, Span{Start: i, End: dirEnd, FG: pal.Keyword})
				if dirEnd < n {
					spans = appendSpan(spans, n, Span{Start: dirEnd, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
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
				out = stateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// Double-quoted string literal with escape sequence & fmt verb highlighting.
		if ch == '"' {
			var end int
			spans, end = appendGoInterpretedString(spans, text, i, pal)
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
				out = stateRawString
			}
			fg := pal.String
			// Struct tags (e.g. `json:"name,omitempty"`) stand out nicely in type cyan.
			if out == StateNormal && (isStructField || isGoStructTagContext(text, i, j)) {
				fg = pal.Type
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		// Numeric literal (including leading-dot .5, hex/bin/oct/imag, and signed exponents like 1.5e-3, 0x1p-2).
		if (ch >= '0' && ch <= '9' && (i == 0 || !isIdentChar(text[i-1]))) ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isIdentChar(text[i-1]) && text[i-1] != '.'))) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isIdentChar(c) || c == '.' {
					j++
					continue
				}
				prev := text[j-1]
				isExp := (!isHex && (prev == 'e' || prev == 'E')) || (isHex && (prev == 'p' || prev == 'P'))
				if (c == '+' || c == '-') && isExp && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				break
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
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

			var tokKind uint8
			if !isSelector {
				tokKind = lookupGoIdent(word)
			}

			switch {
			case i == typeDeclStart && j == typeDeclEnd:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case isStructField && i == fieldStart && j == fieldEnd:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case tokKind == goTokKeyword:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			case tokKind == goTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case tokKind == goTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case tokKind == goTokBuiltin && isCall:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Warning})
			case !isSelector && (isCall || j < n && text[j] == '[') && isFuncDeclName(text, i) && (isCall || hasGoGenericFuncParams(text, j)):
				// Match GitHub Dark Default: function & generic declarations are purple, call sites stay default FG.
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			case isSelector && !isCall && i < typeZoneStart && !isTypeDecl && !(isFuncSig && i >= funcSigStart && i < funcSigEnd) && !isTypeQualifiedSelector(text, i):
				// Field/member selector after dot (e.g. c.kMHAF32..., t.VerifiedAt, http.StatusOK).
				// Skip type positions (e.g. unsafe.Pointer in struct field defs, *sync.Mutex, []pkg.Type, func sigs).
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		// Assignment, comparison, and arithmetic operators (matches GitHub Dark Default #79c0ff).
		if asciiClassLUT[ch]&ccGoOp != 0 {
			if opLen := goOperatorLen(text, i); opLen > 0 {
				spans = appendSpan(spans, n, Span{Start: i, End: i + opLen, FG: pal.Number})
				i += opLen
				continue
			}
		}
		i++
	}

	return spans, out
}

func goOperatorLen(text string, i int) int {
	ch := text[i]
	n := len(text)
	if i+2 < n {
		switch {
		case ch == '.' && text[i+1] == '.' && text[i+2] == '.',
			ch == '<' && text[i+1] == '<' && text[i+2] == '=',
			ch == '>' && text[i+1] == '>' && text[i+2] == '=',
			ch == '&' && text[i+1] == '^' && text[i+2] == '=':
			return 3
		}
	}
	if i+1 < n {
		b := text[i+1]
		switch {
		case (ch == ':' || ch == '!' || ch == '=' || ch == '<' || ch == '>' ||
			ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '%' ||
			ch == '&' || ch == '|' || ch == '^') && b == '=':
			return 2
		case ch == '&' && (b == '&' || b == '^'),
			ch == '|' && b == '|',
			ch == '<' && (b == '-' || b == '<'),
			ch == '>' && b == '>',
			ch == '+' && b == '+',
			ch == '-' && b == '-':
			return 2
		}
	}
	switch ch {
	case '=', '<', '>', '+', '-', '*', '/', '%', '&', '|', '^', '!', '~':
		return 1
	}
	return 0
}

func findInlineGoFuncLiteral(s string) int {
	n := len(s)
	for i := 0; i+5 <= n; i++ {
		ch := s[i]
		if ch == '/' && i+1 < n && s[i+1] == '/' {
			return -1
		}
		if ch == '/' && i+1 < n && s[i+1] == '*' {
			j := i + 2
			for j+1 < n && (s[j] != '*' || s[j+1] != '/') {
				j++
			}
			i = j + 1
			continue
		}
		if ch == '`' {
			i++
			for i < n && s[i] != '`' {
				i++
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			i++
			for i < n {
				if s[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if s[i] == q {
					break
				}
				i++
			}
			continue
		}
		if ch == 'f' && strings.HasPrefix(s[i:], "func(") && (i == 0 || !isIdentChar(s[i-1])) {
			return i
		}
	}
	return -1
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
			i++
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
// is preceded by a Go type prefix such as '*', '[]', or a type assertion 'x.('.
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
		// Pointer type '*pkg.Type' / 'var mu *pkg.Type' / '[]*pkg.Type' vs compact multiplication '2*math.Pi' / 'a[0]*math.Pi'.
		if k > 0 {
			prev := text[k-1]
			if isIdentChar(prev) || prev == ')' || (prev == ']' && (k < 2 || text[k-2] != '[')) {
				return false
			}
		}
		return true
	}
	if text[k] == '(' && k > 0 && text[k-1] == '.' {
		// Type assertion 'x.(pkg.Type)'.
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
	if k := lookupGoIdent(name); k == goTokKeyword || k == goTokConst || k == goTokType {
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
	case rest[0] == '*' && len(rest) > 1 && rest[1] != ' ' && rest[1] != '\t' && rest[1] != '=' && rest[1] != '/' && rest[1] != '*',
		strings.HasPrefix(rest, "[]"),
		strings.HasPrefix(rest, "map["),
		strings.HasPrefix(rest, "chan "),
		strings.HasPrefix(rest, "chan<- "),
		strings.HasPrefix(rest, "<-chan "),
		strings.HasPrefix(rest, "func("),
		strings.HasPrefix(rest, "interface{"),
		strings.HasPrefix(rest, "struct{"):
		return fieldStart, fieldEnd, typeStart, true
	case rest[0] == '[':
		j := 1
		for j < len(rest) && (isIdentChar(rest[j]) || rest[j] == '.') {
			j++
		}
		if j > 1 && j+1 < len(rest) && rest[j] == ']' && (isIdentStart(rest[j+1]) || rest[j+1] == '*' || rest[j+1] == '[') {
			return fieldStart, fieldEnd, typeStart, true
		}
	case isIdentStart(rest[0]):
		j := 1
		for j < len(rest) && isIdentChar(rest[j]) {
			j++
		}
		tok := rest[:j]
		if k := lookupGoIdent(tok); k == goTokKeyword || k == goTokConst {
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
			after[0] == '`' || after[0] == ',' || after[0] == '}' || after[0] == '[' {
			return fieldStart, fieldEnd, typeStart, true
		}
	}
	return 0, 0, 0, false
}

func isIdentStart(b byte) bool {
	return asciiClassLUT[b]&ccIdentStart != 0
}

func isIdentChar(b byte) bool {
	return asciiClassLUT[b]&ccIdentPart != 0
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
// prefix such as "//go:build", "//go:embed", "//go:noinline", "// +build", or "//nolint(:...)".
func scanGoDirectivePrefix(text string, start int) int {
	rest := text[start+2:]
	if strings.HasPrefix(rest, "go:") && len(rest) > 3 && isIdentStart(rest[3]) {
		j := start + 6
		for j < len(text) && (isIdentChar(text[j]) || text[j] == '_') {
			j++
		}
		return j
	}
	if strings.HasPrefix(rest, " +build") && (len(rest) == 7 || rest[7] == ' ' || rest[7] == '\t') {
		return start + 9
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

func hasGoGenericFuncParams(text string, bracketStart int) bool {
	n := len(text)
	depth := 1
	j := bracketStart + 1
	for j < n && depth > 0 {
		switch text[j] {
		case '[':
			depth++
		case ']':
			depth--
		case '"', '\'', '`':
			q := text[j]
			j++
			for j < n && text[j] != q {
				if q != '`' && text[j] == '\\' && j+1 < n {
					j++
				}
				j++
			}
		}
		j++
	}
	if depth != 0 {
		// Multiline generic signature `func Foo[`
		return true
	}
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	return j < n && text[j] == '('
}

func isGoStructTagContext(text string, start, end int) bool {
	raw := text[start:end]
	if len(raw) < 6 || raw[len(raw)-1] != '`' {
		return false
	}
	inner := strings.TrimLeft(raw[1:len(raw)-1], " \t")
	colon := strings.IndexByte(inner, ':')
	if colon <= 0 || colon+1 >= len(inner) || inner[colon+1] != '"' {
		return false
	}
	for i := 0; i < colon; i++ {
		c := inner[i]
		if !isIdentChar(c) && c != '-' && c != '.' {
			return false
		}
	}
	prev := start - 1
	for prev >= 0 && (text[prev] == ' ' || text[prev] == '\t') {
		prev--
	}
	if prev < 0 {
		return false
	}
	return isIdentChar(text[prev]) || text[prev] == '}' || text[prev] == ']'
}

// appendGoInterpretedString emits pal.String spans for a Go "..." literal while
// highlighting backslash escapes (\n, \", \x00, \u1234) and fmt verbs (%s, %+v, %06x, %w).
func appendGoInterpretedString(spans []Span, text string, start int, pal Palette) ([]Span, int) {
	return appendEscapedDoubleString(spans, text, start, pal, true)
}

func appendEscapedDoubleString(spans []Span, text string, start int, pal Palette, withGoFmtVerbs bool) ([]Span, int) {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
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
		if withGoFmtVerbs && ch == '%' && canHighlightEsc {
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
		for j < end && isHexDigit(text[j]) {
			j++
		}
		return j
	case 'u':
		end := min(i+6, n)
		j := i + 2
		for j < end && isHexDigit(text[j]) {
			j++
		}
		return j
	case 'U':
		end := min(i+10, n)
		j := i + 2
		for j < end && isHexDigit(text[j]) {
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
		if text[i+1] >= utf8.RuneSelf {
			_, w := utf8.DecodeRuneInString(text[i+1:])
			return i + 1 + w
		}
		return i + 2
	}
}

func scanUnicodeBraceOrHexEscape(text string, i int) int {
	n := len(text)
	if i+1 >= n {
		return n
	}
	if (text[i+1] == 'u' || text[i+1] == 'x') && i+2 < n && text[i+2] == '{' {
		j := i + 3
		for j < n && isHexDigit(text[j]) {
			j++
		}
		if j < n && text[j] == '}' {
			return j + 1
		}
		return j
	}
	return scanGoStringEscape(text, i)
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
