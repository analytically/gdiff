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
	switch in {
	case stateBlockComment:
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	case stateRawString:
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

func highlightGoLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	if len(text) == 0 {
		return nil, in
	}
	var spans []Span
	n := len(text)
	i := 0
	out := StateNormal
	switch in {
	case stateBlockComment:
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
	case stateRawString:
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
	isInterfaceMethodSig := false
	funcSigStart := ws
	funcSigEnd := n
	if isFuncSig {
		funcSigEnd = funcSigStart + findGoFuncSigEnd(text[funcSigStart:])
	}
	isTypeDecl := !isFuncSig && (strings.HasPrefix(trimmed, "type ") || strings.HasPrefix(trimmed, "type\t"))
	typeDeclStart, typeDeclEnd := -1, -1
	if isTypeDecl {
		ts, te := detectGoTypeDeclName(text[i:])
		if ts >= 0 {
			typeDeclStart, typeDeclEnd = i+ts, i+te
		}
	}
	if i == 0 && !isFuncSig && !isTypeDecl {
		if nameLen, ok := detectGoInterfaceMethodSig(trimmed); ok {
			isFuncSig = true
			isInterfaceMethodSig = true
			funcSigStart = ws + nameLen
			funcSigEnd = n
		} else if retEnd, ok := detectGoMultilineReturnSig(trimmed); ok {
			isFuncSig = true
			funcSigStart = ws + 1
			funcSigEnd = ws + retEnd
		}
	}
	fieldStart, fieldEnd, typeZoneStart, isStructField := -1, -1, n, false
	if i == 0 && !isFuncSig && !isTypeDecl {
		fieldStart, fieldEnd, typeZoneStart, isStructField = detectGoStructFieldDef(text)
		if !isStructField {
			fieldStart, fieldEnd, typeZoneStart = -1, -1, n
		}
	}
	isVarDecl, varTypeStart, varTypeEnd := false, n, n
	if !isFuncSig && !isTypeDecl && !isStructField && (strings.HasPrefix(trimmed, "var ") || strings.HasPrefix(trimmed, "var\t")) {
		if vts, vte, ok := detectGoVarDeclTypeZone(text, ws); ok {
			isVarDecl, varTypeStart, varTypeEnd = true, vts, vte
		}
	}
	isConstDecl, constNameStart, constNameEnd, constTypeStart, constTypeEnd := false, -1, -1, n, n
	if i == 0 && !isFuncSig && !isTypeDecl && !isStructField && !isVarDecl {
		if cns, cne, cts, cte, ok := detectGoConstSpec(text, ws, trimmed); ok {
			isConstDecl, constNameStart, constNameEnd, constTypeStart, constTypeEnd = true, cns, cne, cts, cte
		}
	}
	isMultilineParam, multilineParamTypeStart := false, n
	if i == 0 && !isFuncSig && !isTypeDecl && !isStructField && !isVarDecl && !isConstDecl {
		if off, ok := detectGoMultilineParam(trimmed); ok {
			isMultilineParam, multilineParamTypeStart = true, ws+off
		}
	}

	var delimStack [32]byte
	var delimPos [32]int
	var parenNamedPos [32]int
	for k := range parenNamedPos {
		parenNamedPos[k] = -1
	}
	var parenNamedVal [32]bool
	delimDepth := 0
	braceDepth := 0
	stmtStart := ws
	codeEnd := -1
	mutChainEnd := -1
	mutChainRes := false
	genericChecks := 0
	var goBracketMap map[int]int
	goBracketMapBuilt := false
	expectTypeExpr := false
	expectTypeAfterParen := false
	var nextBracketTag byte

	checkGenericBracket := func(brStart int, wantNext byte) bool {
		if goBracketMapBuilt {
			closeIdx, ok := goBracketMap[brStart]
			if !ok || closeIdx+1 >= n || text[closeIdx+1] != wantNext {
				return false
			}
			return isGoGenericBracketInner(text, brStart, closeIdx)
		}
		genericChecks++
		if genericChecks >= 4 {
			goBracketMap = precomputeGoBracketMap(text, brStart)
			goBracketMapBuilt = true
			closeIdx, ok := goBracketMap[brStart]
			if !ok || closeIdx+1 >= n || text[closeIdx+1] != wantNext {
				return false
			}
			return isGoGenericBracketInner(text, brStart, closeIdx)
		}
		end, ok := isGoGenericBracketArgs(text, brStart)
		return ok && end < n && text[end] == wantNext
	}
	checkCompositeLit := func(i, j int) bool {
		if j < n && text[j] == '{' {
			if strings.HasPrefix(trimmed, "if ") || strings.HasPrefix(trimmed, "if\t") ||
				strings.HasPrefix(trimmed, "for ") || strings.HasPrefix(trimmed, "for\t") ||
				strings.HasPrefix(trimmed, "switch ") || strings.HasPrefix(trimmed, "switch\t") {
				prev := byte(0)
				if i > 0 {
					prev = text[i-1]
				}
				if codeEnd < 0 {
					codeEnd = len(stripTrailingGoComment(text))
				}
				if prev != '&' && prev != '.' && prev != '(' && j+1 >= codeEnd {
					return false
				}
			}
			return true
		}
		return j < n && text[j] == '[' && checkGenericBracket(j, '{')
	}
	checkMutable := func(i, j int) bool {
		if j <= mutChainEnd {
			return mutChainRes
		}
		res, endPos := isGoMutableIdentContextSpan(text, i, j)
		if endPos > j {
			mutChainEnd = endPos
			mutChainRes = res
		}
		return res
	}

	// Scan line while respecting strings and comments.
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		var topDelim byte
		if delimDepth > 0 && delimDepth-1 < len(delimStack) {
			topDelim = delimStack[delimDepth-1]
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
			expectTypeExpr = false
			var end int
			spans, end = appendGoInterpretedString(spans, text, i, pal)
			i = end
			continue
		}
		// Raw string literal / struct tag.
		if ch == '`' {
			expectTypeExpr = false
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
			expectTypeExpr = false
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
			expectTypeExpr = false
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
			isSelector := i > 0 && text[i-1] == '.' && (i < 2 || text[i-2] != '.')
			isCall := j < n && text[j] == '('
			hasDotAfter := j < n && text[j] == '.'
			hasBracketAfter := j < n && text[j] == '['
			inSig := isFuncSig && i >= funcSigStart && i < funcSigEnd
			inDeclTypeZone := topDelim != 'A' && !inSig && ((isStructField && i >= typeZoneStart) ||
				(isTypeDecl && i > typeDeclEnd && braceDepth == 0) ||
				(isVarDecl && i >= varTypeStart && i < varTypeEnd) ||
				(isConstDecl && i >= constTypeStart && i < constTypeEnd) ||
				(isMultilineParam && i >= multilineParamTypeStart))

			if isSelector {
				switch {
				case isCall || (hasBracketAfter && !expectTypeExpr && !inDeclTypeZone && !inSig && topDelim != 'T' && topDelim != 'M' && checkGenericBracket(j, '(')):
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
					if hasBracketAfter {
						nextBracketTag = 'T'
					}
					expectTypeExpr = false
				case !hasDotAfter && (expectTypeExpr || topDelim == 'T' || topDelim == 'M' || inDeclTypeZone || inSig ||
					checkCompositeLit(i, j) || isGoFollowedByStructTag(text, j) ||
					(word[0] >= 'A' && word[0] <= 'Z' && (isTypeQualifiedSelector(text, i) || isGoParenPtrTypeConv(text, i, j) || isGoCasePtrTypeAt(text, stmtStart, i, word)))):
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
					if hasBracketAfter {
						nextBracketTag = 'T'
					}
					expectTypeExpr = false
				default:
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
					expectTypeExpr = false
				}
				i = j
				continue
			}

			tokKind := lookupGoIdent(word)
			switch {
			case i == typeDeclStart && j == typeDeclEnd:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				if hasBracketAfter {
					nextBracketTag = 'T'
				}
				expectTypeExpr = false
			case isStructField && i >= fieldStart && j <= fieldEnd:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				expectTypeExpr = false
			case isConstDecl && i >= constNameStart && j <= constNameEnd:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				expectTypeExpr = false
			case tokKind == goTokKeyword:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				switch word {
				case "chan":
					expectTypeExpr = true
				case "map":
					expectTypeExpr = false
					if hasBracketAfter {
						nextBracketTag = 'M'
					}
				case "func":
					expectTypeExpr = false
					if !inSig {
						isFuncSig = true
						funcSigStart = i
						funcSigEnd = i + findGoFuncSigEnd(text[i:])
					}
				default:
					expectTypeExpr = false
				}
			case tokKind == goTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				expectTypeExpr = false
			case tokKind == goTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				expectTypeExpr = false
			case tokKind == goTokBuiltin && isCall && (!isInterfaceMethodSig || i != ws):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Warning})
				expectTypeExpr = false
				if word == "new" {
					expectTypeAfterParen = true
				}
			case isCall:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				expectTypeExpr = false
			case hasBracketAfter && isFuncDeclName(text, i) && hasGoGenericFuncParams(text, j):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				nextBracketTag = 'T'
				expectTypeExpr = false
			case hasBracketAfter && !expectTypeExpr && !inDeclTypeZone && !inSig && topDelim != 'T' && topDelim != 'M' && checkGenericBracket(j, '('):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				nextBracketTag = 'T'
				expectTypeExpr = false
			case hasDotAfter:
				// Package or receiver qualifier before '.' stays default FG; keep expectTypeExpr alive for []pkg.Type / chan pkg.Type.
			case !expectTypeExpr && !inDeclTypeZone && !inSig && isGoCompositeLitFieldKeyAt(text, stmtStart, i, j, ws, topDelim):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case expectTypeExpr || topDelim == 'T' || topDelim == 'M' || inDeclTypeZone ||
				(inSig && topDelim != 'A' && isGoSigIdentTypeFast(text, funcSigStart, funcSigEnd, i, j, delimDepth, topDelim, &delimPos, &parenNamedPos, &parenNamedVal)) ||
				checkCompositeLit(i, j) || isGoFollowedByStructTag(text, j) ||
				(word[0] >= 'A' && word[0] <= 'Z' && (isGoParenPtrTypeConv(text, i, j) || isGoCasePtrTypeAt(text, stmtStart, i, word))):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				if hasBracketAfter {
					nextBracketTag = 'T'
				}
				expectTypeExpr = false
			case !inSig && (!isVarDecl || i >= varTypeStart) && (!isMultilineParam || i >= multilineParamTypeStart) &&
				!hasBracketAfter && len(word) >= 2 && word[0] >= 'A' && word[0] <= 'Z' && !checkMutable(i, j):
				// Unqualified exported/PascalCase enum & package constants (e.g. ModelRAP, SourceECMWF, StateNormal, EOF).
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				expectTypeExpr = false
			default:
				expectTypeExpr = false
			}
			i = j
			continue
		}

		// Track delimiter stack and Go type-prefix continuations.
		switch ch {
		case '[':
			if nextBracketTag == 0 && i+1 < n && text[i+1] == ']' && (i == 0 || (!isIdentChar(text[i-1]) && text[i-1] != ')')) {
				expectTypeExpr = true
				i += 2
				continue
			}
			tag := byte('[')
			if nextBracketTag != 0 {
				tag = nextBracketTag
				nextBracketTag = 0
			} else if expectTypeExpr ||
				(isStructField && i >= typeZoneStart) ||
				(isVarDecl && i >= varTypeStart && i < varTypeEnd) ||
				(isMultilineParam && i >= multilineParamTypeStart) ||
				(isFuncSig && i >= funcSigStart && i < funcSigEnd && topDelim == '(') {
				if i == 0 || !isIdentChar(text[i-1]) {
					tag = 'A'
				}
			}
			if delimDepth < len(delimStack) {
				delimStack[delimDepth] = tag
				delimPos[delimDepth] = i
			}
			delimDepth++
			expectTypeExpr = false
			i++
			continue
		case ']':
			var popped byte
			if delimDepth > 0 {
				delimDepth--
				if delimDepth < len(delimStack) {
					popped = delimStack[delimDepth]
				}
			}
			expectTypeExpr = popped == 'M' || popped == 'A'
			nextBracketTag = 0
			i++
			continue
		case '(':
			isTypeAssert := i > 0 && text[i-1] == '.'
			if delimDepth < len(delimStack) {
				delimStack[delimDepth] = '('
				delimPos[delimDepth] = i
			}
			delimDepth++
			expectTypeExpr = isTypeAssert || expectTypeAfterParen
			expectTypeAfterParen = false
			nextBracketTag = 0
			i++
			continue
		case ')':
			if delimDepth > 0 {
				delimDepth--
			}
			expectTypeExpr = false
			expectTypeAfterParen = false
			nextBracketTag = 0
			i++
			continue
		case '{':
			if delimDepth < len(delimStack) {
				delimStack[delimDepth] = '{'
				delimPos[delimDepth] = i
			}
			delimDepth++
			braceDepth++
			stmtStart = i + 1
			expectTypeExpr = false
			expectTypeAfterParen = false
			nextBracketTag = 0
			i++
			continue
		case ';':
			stmtStart = i + 1
			expectTypeExpr = false
			expectTypeAfterParen = false
			nextBracketTag = 0
			i++
			continue
		case '}':
			if delimDepth > 0 {
				delimDepth--
			}
			if braceDepth > 0 {
				braceDepth--
			}
			expectTypeExpr = false
			expectTypeAfterParen = false
			nextBracketTag = 0
			i++
			continue
		case '*':
			nextBracketTag = 0
			i++
			continue
		case '~':
			expectTypeExpr = true
			nextBracketTag = 0
			i++
			continue
		case '<':
			if i+1 < n && text[i+1] == '-' {
				nextBracketTag = 0
				i += 2
				continue
			}
		case '.':
			if i+1 < n && text[i+1] == '(' {
				i++
				continue
			}
			if !expectTypeExpr || i == 0 || !isIdentChar(text[i-1]) {
				expectTypeExpr = false
			}
			nextBracketTag = 0
			i++
			continue
		}
		expectTypeExpr = false
		expectTypeAfterParen = false
		nextBracketTag = 0
		i++
	}

	return spans, out
}

func scanGoBalancedClose(s string, openIdx int, openCh, closeCh byte) int {
	n := len(s)
	depth := 0
	for i := openIdx; i < n; i++ {
		ch := s[i]
		if ch == '/' && i+1 < n && s[i+1] == '/' {
			return -1
		}
		if ch == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			for i+1 < n && (s[i] != '*' || s[i+1] != '/') {
				i++
			}
			if i+1 >= n {
				return -1
			}
			i++
			continue
		}
		if ch == '`' {
			i++
			for i < n && s[i] != '`' {
				i++
			}
			if i >= n {
				return -1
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
			if i >= n {
				return -1
			}
			continue
		}
		switch ch {
		case openCh:
			depth++
		case closeCh:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isGoGenericBracketArgs(text string, bracketStart int) (endAfterBracket int, ok bool) {
	n := len(text)
	depth := 1
	hasComma := false
	j := bracketStart + 1
	for j < n && depth > 0 {
		ch := text[j]
		if ch == '/' && j+1 < n && text[j+1] == '/' {
			return 0, false
		}
		if ch == '/' && j+1 < n && text[j+1] == '*' {
			j += 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 >= n {
				return 0, false
			}
			j += 2
			continue
		}
		switch ch {
		case '[':
			depth++
		case ']':
			depth--
		case ',', ' ':
			if ch == ',' && depth == 1 {
				hasComma = true
			}
		case ':', '"', '\'', '`', '+', '/', '%', '!', '=', '&', '|':
			return 0, false
		}
		j++
	}
	if depth != 0 || j <= bracketStart+2 {
		return 0, false
	}
	if hasComma || isGoGenericBracketInner(text, bracketStart, j-1) {
		return j, true
	}
	return 0, false
}

func precomputeGoBracketMap(text string, start int) map[int]int {
	n := len(text)
	var stack []int
	var matches map[int]int
	for j := start; j < n; {
		c := text[j]
		if c == '/' && j+1 < n && text[j+1] == '/' {
			break
		}
		if c == '/' && j+1 < n && text[j+1] == '*' {
			j += 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			if j+1 < n {
				j += 2
				continue
			}
			break
		}
		if c == '"' || c == '\'' || c == '`' {
			q := c
			j++
			for j < n {
				if q != '`' && text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == q {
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

func isGoGenericBracketInner(text string, bracketStart, closeIdx int) bool {
	if closeIdx <= bracketStart+1 {
		return false
	}
	inner := strings.TrimSpace(text[bracketStart+1 : closeIdx])
	if inner == "" || (inner[0] >= '0' && inner[0] <= '9') {
		return false
	}
	if inner[0] == '*' || inner[0] == '[' || strings.HasPrefix(inner, "<-chan") {
		return true
	}
	if isIdentStart(inner[0]) {
		k := 1
		for k < len(inner) && isIdentChar(inner[k]) {
			k++
		}
		tok := inner[:k]
		switch tok {
		case "map", "chan", "func", "struct", "interface":
			return true
		}
		if lookupGoIdent(tok) == goTokType {
			return true
		}
		if k < len(inner) && inner[k] == '.' && k+1 < len(inner) {
			return inner[k+1] >= 'A' && inner[k+1] <= 'Z'
		}
		if tok[0] >= 'A' && tok[0] <= 'Z' {
			return true
		}
		// Check for top-level comma (multi-arg generic instantiation like f[t1, t2](...)).
		if k < len(inner) {
			m := k
			for m < len(inner) && (inner[m] == ' ' || inner[m] == '\t') {
				m++
			}
			if m < len(inner) && inner[m] == ',' {
				return true
			}
		}
	}
	return false
}

func isGoTypeStartAt(s string, k int) bool {
	if k >= len(s) {
		return false
	}
	ch := s[k]
	if isIdentStart(ch) || ch == '[' {
		return true
	}
	if ch == '*' {
		return k+1 < len(s) && (isIdentStart(s[k+1]) || s[k+1] == '[' || s[k+1] == '*')
	}
	if ch == '.' {
		return strings.HasPrefix(s[k:], "...")
	}
	if ch == '<' {
		return strings.HasPrefix(s[k:], "<-chan") && len(s) > k+6 && !isIdentChar(s[k+6])
	}
	return false
}

// parenGroupHasNamedParams reports whether s[openParen:closeParen+1] contains a
// named Go parameter/return declaration (an identifier followed by whitespace and a type).
func parenGroupHasNamedParams(s string, openParen, closeParen int) bool {
	pDepth := 0
	bDepth := 0
	brDepth := 0
	for i := openParen + 1; i < closeParen; {
		ch := s[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '/' && i+1 < closeParen && s[i+1] == '*' {
			i += 2
			for i+1 < closeParen && (s[i] != '*' || s[i+1] != '/') {
				i++
			}
			i += 2
			continue
		}
		switch ch {
		case '(':
			pDepth++
			i++
			continue
		case ')':
			if pDepth > 0 {
				pDepth--
			}
			i++
			continue
		case '[':
			bDepth++
			i++
			continue
		case ']':
			if bDepth > 0 {
				bDepth--
			}
			i++
			continue
		case '{':
			brDepth++
			i++
			continue
		case '}':
			if brDepth > 0 {
				brDepth--
			}
			i++
			continue
		}
		if isIdentStart(ch) {
			j := i + 1
			for j < closeParen && isIdentChar(s[j]) {
				j++
			}
			word := s[i:j]
			if pDepth == 0 && bDepth == 0 && brDepth == 0 && word != "chan" {
				k := j
				for k < closeParen && (s[k] == ' ' || s[k] == '\t') {
					k++
				}
				if k > j && isGoTypeStartAt(s, k) {
					return true
				}
			}
			i = j
			continue
		}
		i++
	}
	return false
}

// isGoSigIdentTypeFast classifies whether non-keyword identifier text[i:j] inside a Go
// function signature [sigStart, sigEnd) is a type/type-parameter rather than a parameter name,
// reusing the main loop's O(1) delimiter stack and caching named-parameter group checks.
func isGoSigIdentTypeFast(text string, sigStart, sigEnd, i, j, delimDepth int, topDelim byte, delimPos *[32]int, parenNamedPos *[32]int, parenNamedVal *[32]bool) bool {
	if j < len(text) && text[j] == '[' {
		return true
	}
	if delimDepth == 0 {
		// Outside (...) and [...] before body '{' -> unparenthesized return type (e.g. "func F() LexState {").
		return true
	}
	topIdx := min(delimDepth-1, len(delimPos)-1)
	if delimPos[topIdx] < sigStart {
		// Outer delimiter opened before an inline func(...) literal -> at depth 0 relative to this func sig.
		return true
	}
	if topDelim == '[' || topDelim == 'T' || topDelim == 'M' {
		return true
	}
	if topDelim != '(' {
		return false
	}
	// Inside (...): check token immediately preceding text[i:j].
	p := i - 1
	for p >= sigStart && (text[p] == ' ' || text[p] == '\t') {
		p--
	}
	if p >= sigStart {
		switch text[p] {
		case '*', ']', '.', ')':
			return true
		case '-':
			if p > sigStart && text[p-1] == '<' {
				return true
			}
		}
		if isIdentChar(text[p]) {
			// Preceded by parameter name ("x Point") or "chan" ("chan Event").
			return true
		}
	}
	// At start of a comma-separated item after '(' or ','.
	k := j
	for k < sigEnd && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k > j && isGoTypeStartAt(text[:sigEnd], k) {
		// Followed by whitespace + type -> this identifier is a parameter/receiver/return name.
		return false
	}
	openParen := delimPos[topIdx]
	if openParen != parenNamedPos[topIdx] {
		closeParen := scanGoBalancedClose(text[:sigEnd], openParen, '(', ')')
		if closeParen < 0 {
			closeParen = sigEnd
		}
		parenNamedPos[topIdx] = openParen
		parenNamedVal[topIdx] = parenGroupHasNamedParams(text, openParen, closeParen)
	}
	return !parenNamedVal[topIdx]
}

func stripTrailingGoComment(s string) string {
	n := len(s)
	for i := 0; i < n; i++ {
		ch := s[i]
		if ch == '/' && i+1 < n && s[i+1] == '/' {
			return strings.TrimRight(s[:i], " \t")
		}
		if ch == '/' && i+1 < n && s[i+1] == '*' {
			j := i + 2
			for j+1 < n && (s[j] != '*' || s[j+1] != '/') {
				j++
			}
			if j+2 <= n && strings.TrimSpace(s[j+2:]) == "" {
				return strings.TrimRight(s[:i], " \t")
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
		}
	}
	return strings.TrimRight(s, " \t")
}

func detectGoInterfaceMethodSig(trimmed string) (nameLen int, ok bool) {
	n := len(trimmed)
	if n < 4 || !isIdentStart(trimmed[0]) {
		return 0, false
	}
	j := 1
	for j < n && isIdentChar(trimmed[j]) {
		j++
	}
	if j >= n || trimmed[j] != '(' {
		return 0, false
	}
	if k := lookupGoIdent(trimmed[:j]); k != goTokNone && k != goTokBuiltin {
		return 0, false
	}
	closeIdx := scanGoBalancedClose(trimmed, j, '(', ')')
	if closeIdx < 0 {
		return 0, false
	}
	clean := stripTrailingGoComment(trimmed)
	if closeIdx >= len(clean) {
		return 0, false
	}
	rest := clean[closeIdx+1:]
	if rest == "" {
		// No return type: match only if (...) contains named params ("OnEvent(ev Event)")
		// or a bare primitive type ("WriteByte(byte)").
		if parenGroupHasNamedParams(clean, j, closeIdx) {
			return j, true
		}
		inner := strings.TrimSpace(clean[j+1 : closeIdx])
		if len(inner) > 0 && isIdentStart(inner[0]) {
			k := 1
			for k < len(inner) && isIdentChar(inner[k]) {
				k++
			}
			if lookupGoIdent(inner[:k]) == goTokType && (k == len(inner) || inner[k] == ',') {
				return j, true
			}
		}
		return 0, false
	}
	k := 0
	for k < len(rest) && (rest[k] == ' ' || rest[k] == '\t') {
		k++
	}
	if k == 0 || k >= len(rest) {
		return 0, false
	}
	if strings.ContainsAny(rest[k:], "=;{") {
		return 0, false
	}
	if rest[k] == '(' {
		endRet := scanGoBalancedClose(rest, k, '(', ')')
		return j, endRet == len(rest)-1
	}
	if rest[k] == '[' {
		return j, strings.HasPrefix(rest[k:], "[]")
	}
	return j, isGoTypeStartAt(rest, k)
}

func detectGoMultilineReturnSig(trimmed string) (sigEndOffset int, ok bool) {
	if len(trimmed) < 3 || trimmed[0] != ')' {
		return 0, false
	}
	brace := findGoFuncBodyBrace(trimmed[1:])
	if brace < 0 {
		return 0, false
	}
	between := strings.TrimSpace(stripTrailingGoComment(trimmed[1 : 1+brace]))
	if between == "" {
		return 1 + brace, true
	}
	if between[0] != '(' && !isGoTypeStartAt(between, 0) {
		return 0, false
	}
	for i := 0; i < len(between); i++ {
		ch := between[i]
		if ch == '/' && i+1 < len(between) && between[i+1] == '*' {
			i += 2
			for i+1 < len(between) && (between[i] != '*' || between[i+1] != '/') {
				i++
			}
			i++
			continue
		}
		switch ch {
		case '=', ';', '&', '|', '!', '+', '/', '%', ':', '>', '"', '\'', '`':
			return 0, false
		case '<':
			if i+1 >= len(between) || between[i+1] != '-' {
				return 0, false
			}
		}
	}
	return 1 + brace, true
}

func detectGoVarDeclTypeZone(text string, ws int) (typeStart, typeEnd int, ok bool) {
	n := len(text)
	i := ws + 3 // after "var"
	for {
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i >= n || !isIdentStart(text[i]) {
			return 0, 0, false
		}
		for i < n && isIdentChar(text[i]) {
			i++
		}
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i < n && text[i] == ',' {
			i++
			continue
		}
		break
	}
	if i >= n || !isGoTypeStartAt(text, i) {
		return 0, 0, false
	}
	typeStart = i
	// Find optional '=' before comments, skipping string/rune/raw literals.
	pDepth, bDepth, brDepth := 0, 0, 0
	for k := i; k < n; k++ {
		ch := text[k]
		if ch == '/' && k+1 < n && text[k+1] == '/' {
			return typeStart, k, true
		}
		if ch == '/' && k+1 < n && text[k+1] == '*' {
			k += 2
			for k+1 < n && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			k++
			continue
		}
		if ch == '`' {
			k++
			for k < n && text[k] != '`' {
				k++
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			k++
			for k < n {
				if text[k] == '\\' && k+1 < n {
					k += 2
					continue
				}
				if text[k] == q {
					break
				}
				k++
			}
			continue
		}
		switch ch {
		case '(':
			pDepth++
		case ')':
			if pDepth > 0 {
				pDepth--
			}
		case '[':
			bDepth++
		case ']':
			if bDepth > 0 {
				bDepth--
			}
		case '{':
			brDepth++
		case '}':
			if brDepth > 0 {
				brDepth--
			}
		case '=':
			if pDepth == 0 && bDepth == 0 && brDepth == 0 {
				return typeStart, k, true
			}
		}
	}
	return typeStart, n, true
}

// detectGoConstSpec detects "const Name [Type] = expr" and indented typed const
// specs inside const(...) blocks ("    ModelECMWF Model = \"ecmwf\"").
func detectGoConstSpec(text string, ws int, trimmed string) (nameStart, nameEnd, typeStart, typeEnd int, ok bool) {
	n := len(text)
	hasConstKW := strings.HasPrefix(trimmed, "const ") || strings.HasPrefix(trimmed, "const\t")
	i := ws
	if hasConstKW {
		i += 5
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i < n && text[i] == '(' {
			return 0, 0, n, n, false
		}
	} else if ws == 0 {
		return 0, 0, n, n, false
	}
	if i >= n || !isIdentStart(text[i]) {
		return 0, 0, n, n, false
	}
	nameStart = i
	for {
		s := i
		for i < n && isIdentChar(text[i]) {
			i++
		}
		if i == s {
			return 0, 0, n, n, false
		}
		if k := lookupGoIdent(text[s:i]); k == goTokKeyword || k == goTokConst || k == goTokType {
			return 0, 0, n, n, false
		}
		nameEnd = i
		wsStart := i
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i < n && text[i] == ',' {
			i++
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			continue
		}
		if i >= n {
			return 0, 0, n, n, false
		}
		if text[i] == '=' && (i+1 >= n || text[i+1] != '=') {
			if !hasConstKW {
				return 0, 0, n, n, false
			}
			return nameStart, nameEnd, n, n, true
		}
		if i == wsStart || !isGoTypeStartAt(text, i) {
			return 0, 0, n, n, false
		}
		if !hasConstKW {
			// Go constants can only have named basic/enum types (not *T, []T, map, chan, func, struct, interface);
			// this prevents var(...) entries like "    client *http.Client = newClient()" from matching as const.
			if !isIdentStart(text[i]) {
				return 0, 0, n, n, false
			}
			te := i + 1
			for te < n && isIdentChar(text[te]) {
				te++
			}
			if lookupGoIdent(text[i:te]) == goTokKeyword {
				return 0, 0, n, n, false
			}
		}
		break
	}
	// Optional explicit type before '=' (e.g. "const A uint8 = 1" or "    ModelRAP Model = \"rap\"").
	typeStart = i
	pDepth, bDepth, brDepth := 0, 0, 0
	for k := i; k < n; k++ {
		ch := text[k]
		if ch == '/' && k+1 < n && text[k+1] == '/' {
			break
		}
		if ch == '/' && k+1 < n && text[k+1] == '*' {
			k += 2
			for k+1 < n && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			k++
			continue
		}
		if ch == '`' {
			k++
			for k < n && text[k] != '`' {
				k++
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			k++
			for k < n {
				if text[k] == '\\' && k+1 < n {
					k += 2
					continue
				}
				if text[k] == q {
					break
				}
				k++
			}
			continue
		}
		switch ch {
		case '(':
			pDepth++
		case ')':
			if pDepth > 0 {
				pDepth--
			}
		case '[':
			bDepth++
		case ']':
			if bDepth > 0 {
				bDepth--
			}
		case '{':
			brDepth++
		case '}':
			if brDepth > 0 {
				brDepth--
			}
		case '=':
			if pDepth == 0 && bDepth == 0 && brDepth == 0 && (k+1 >= n || text[k+1] != '=') && text[k-1] != '!' && text[k-1] != '<' && text[k-1] != '>' && text[k-1] != ':' {
				return nameStart, nameEnd, typeStart, k, true
			}
		}
	}
	if hasConstKW {
		return nameStart, nameEnd, typeStart, n, true
	}
	return 0, 0, n, n, false
}

// isGoMutableIdentContext reports whether text[identStart:identEnd] is used in a
// mutable/addressable variable position where a Go constant is illegal:
// address-of (&Var), unary dereference (*Ptr), inc/dec (Var++/Var--), channel send (Ch <- v),
// compound assignment (+=, |=, &^=, ...), or ":=" / "=" assignment LHS.
func isGoMutableIdentContextSpan(text string, identStart, identEnd int) (bool, int) {
	if identStart > 0 {
		switch text[identStart-1] {
		case '&':
			if identStart < 2 || (text[identStart-2] != '&' && !isIdentChar(text[identStart-2]) && text[identStart-2] != ')' && text[identStart-2] != ']') {
				return true, identEnd
			}
		case '*':
			if identStart < 2 || (!isIdentChar(text[identStart-2]) && text[identStart-2] != ')' && text[identStart-2] != ']') {
				return true, identEnd
			}
		}
	}
	n := len(text)
	if identEnd >= n {
		return false, identEnd
	}
	if identEnd+1 < n && ((text[identEnd] == '+' && text[identEnd+1] == '+') || (text[identEnd] == '-' && text[identEnd+1] == '-')) {
		return true, identEnd
	}
	k := identEnd
	for {
		for k < n && (text[k] == ' ' || text[k] == '\t') {
			k++
		}
		if k < n && text[k] == ',' {
			k++
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			s := k
			for k < n && isIdentChar(text[k]) {
				k++
			}
			if k == s {
				return false, k
			}
			continue
		}
		break
	}
	if k >= n {
		return false, k
	}
	if k+1 < n {
		switch {
		case text[k] == ':' && text[k+1] == '=',
			text[k] == '<' && text[k+1] == '-',
			(text[k] == '+' || text[k] == '-' || text[k] == '*' || text[k] == '/' ||
				text[k] == '%' || text[k] == '&' || text[k] == '|' || text[k] == '^') && text[k+1] == '=':
			return true, k
		case k+2 < n && ((text[k] == '<' && text[k+1] == '<' && text[k+2] == '=') ||
			(text[k] == '>' && text[k+1] == '>' && text[k+2] == '=') ||
			(text[k] == '&' && text[k+1] == '^' && text[k+2] == '=')):
			return true, k
		}
	}
	if text[k] == '=' && (k+1 >= n || text[k+1] != '=') {
		prev := byte(0)
		if k > 0 {
			prev = text[k-1]
		}
		return prev != '!' && prev != '<' && prev != '>', k
	}
	return false, k
}

func detectGoMultilineParam(trimmed string) (typeOffset int, ok bool) {
	if len(trimmed) < 4 || !isIdentStart(trimmed[0]) {
		return 0, false
	}
	// Fast prefix check before stripping any trailing comment: must begin with
	// non-keyword <ident>[, <ident>]* <whitespace> <typeStart>.
	i := 0
	for {
		j := i
		for j < len(trimmed) && isIdentChar(trimmed[j]) {
			j++
		}
		if j == i {
			return 0, false
		}
		if k := lookupGoIdent(trimmed[i:j]); k != goTokNone && k != goTokBuiltin {
			return 0, false
		}
		wsStart := j
		for j < len(trimmed) && (trimmed[j] == ' ' || trimmed[j] == '\t') {
			j++
		}
		if j < len(trimmed) && trimmed[j] == ',' {
			i = j + 1
			for i < len(trimmed) && (trimmed[i] == ' ' || trimmed[i] == '\t') {
				i++
			}
			continue
		}
		if j == wsStart || !isGoTypeStartAt(trimmed, j) {
			return 0, false
		}
		typeOffset = j
		break
	}
	clean := stripTrailingGoComment(trimmed)
	n := len(clean)
	if n <= typeOffset || clean[n-1] != ',' {
		return 0, false
	}
	// Verify rest up to trailing ',' has balanced delimiters and no top-level '=', ':', ';'.
	pDepth, bDepth, brDepth := 0, 0, 0
	for k := typeOffset; k < n-1; k++ {
		switch clean[k] {
		case '(':
			pDepth++
		case ')':
			pDepth--
			if pDepth < 0 {
				return 0, false
			}
		case '[':
			bDepth++
		case ']':
			bDepth--
			if bDepth < 0 {
				return 0, false
			}
		case '{':
			brDepth++
		case '}':
			brDepth--
			if brDepth < 0 {
				return 0, false
			}
		case '=', ':', ';':
			if pDepth == 0 && bDepth == 0 && brDepth == 0 {
				return 0, false
			}
		}
	}
	return typeOffset, pDepth == 0 && bDepth == 0 && brDepth == 0
}

func isGoCompositeLitFieldKeyAt(text string, stmtStart, i, j, ws int, topDelim byte) bool {
	if topDelim == '[' || topDelim == '(' || topDelim == 'T' || topDelim == 'M' || topDelim == 'A' {
		return false
	}
	n := len(text)
	k := j
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k >= n || text[k] != ':' || (k+1 < n && text[k+1] == '=') {
		return false
	}
	// Exclude switch "case Foo:" clauses while allowing "case Foo: return Span{Start: 0}".
	cStart := stmtStart
	for cStart < i && (text[cStart] == ' ' || text[cStart] == '\t') {
		cStart++
	}
	if strings.HasPrefix(text[cStart:], "case ") || strings.HasPrefix(text[cStart:], "case\t") {
		return false
	}
	// Exclude statement labels ("loop:" at EOL or "loop: for ...").
	m := k + 1
	for m < n && (text[m] == ' ' || text[m] == '\t') {
		m++
	}
	if m >= n || (text[m] == '/' && m+1 < n && (text[m+1] == '/' || text[m+1] == '*')) {
		return false
	}
	if topDelim == 0 && i == ws && isIdentStart(text[m]) {
		e := m + 1
		for e < n && isIdentChar(text[e]) {
			e++
		}
		switch text[m:e] {
		case "for", "switch", "select":
			return false
		}
	}
	return true
}

func isGoParenPtrTypeConv(text string, identStart, identEnd int) bool {
	if identEnd+1 >= len(text) || text[identEnd] != ')' || text[identEnd+1] != '(' {
		return false
	}
	k := identStart
	if k > 0 && text[k-1] == '.' {
		k--
		for k > 0 && isIdentChar(text[k-1]) {
			k--
		}
	}
	return k >= 2 && text[k-1] == '*' && text[k-2] == '('
}

func isGoCasePtrTypeAt(text string, stmtStart, identStart int, word string) bool {
	if len(word) == 0 || word[0] < 'A' || word[0] > 'Z' {
		return false
	}
	k := identStart
	if k > 0 && text[k-1] == '.' {
		k--
		for k > 0 && isIdentChar(text[k-1]) {
			k--
		}
	}
	if k == 0 || text[k-1] != '*' {
		return false
	}
	cStart := stmtStart
	for cStart < k && (text[cStart] == ' ' || text[cStart] == '\t') {
		cStart++
	}
	return strings.HasPrefix(text[cStart:], "case ") || strings.HasPrefix(text[cStart:], "case\t")
}

// findGoFuncSigEnd returns the byte offset (relative to text starting at "func")
// where a Go function signature or bodiless inline func(...) type ends: either at
// its body '{', at an outer closing/separating delimiter (')', ']', '}', ',', ';'),
// or len(text) for a multiline signature.
func findGoFuncSigEnd(text string) int {
	n := len(text)
	paren := 0
	bracket := 0
	typeBrace := 0
	for i := 0; i < n; i++ {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return n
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
			if paren == 0 && bracket == 0 && typeBrace == 0 {
				return i
			}
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if paren == 0 && bracket == 0 && typeBrace == 0 {
				return i
			}
			if bracket > 0 {
				bracket--
			}
		case ',', ';':
			if paren == 0 && bracket == 0 && typeBrace == 0 {
				return i
			}
		case '{':
			if paren == 0 && bracket == 0 && typeBrace == 0 {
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
			if paren == 0 && bracket == 0 && typeBrace == 0 {
				return i
			}
			if typeBrace > 0 {
				typeBrace--
			}
		}
	}
	return n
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
// "    kDFlash2DynConv1D unsafe.Pointer", "    Start, End int", or "    Name string `json:\"name\"`".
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
	for {
		nameStart := i
		for i < n && isIdentChar(text[i]) {
			i++
		}
		if i == nameStart {
			return 0, 0, 0, false
		}
		name := text[nameStart:i]
		if k := lookupGoIdent(name); k == goTokKeyword || k == goTokConst || k == goTokType {
			return 0, 0, 0, false
		}
		fieldEnd = i
		wsStart := i
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i < n && text[i] == ',' {
			i++
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			continue
		}
		if i == wsStart || i >= n {
			return 0, 0, 0, false
		}
		break
	}
	typeStart = i
	// Go struct fields never end with a trailing ',' (which marks multiline func parameters)
	// or contain top-level '=' assignments.
	clean := stripTrailingGoComment(text)
	if len(clean) <= typeStart || clean[len(clean)-1] == ',' {
		return 0, 0, 0, false
	}
	rest := clean[typeStart:]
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
		return fieldStart, fieldEnd, typeStart, !hasTopLevelAssign(rest)
	case rest[0] == '[':
		j := 1
		for j < len(rest) && (isIdentChar(rest[j]) || rest[j] == '.') {
			j++
		}
		if j > 1 && j+1 < len(rest) && rest[j] == ']' && (isIdentStart(rest[j+1]) || rest[j+1] == '*' || rest[j+1] == '[') {
			return fieldStart, fieldEnd, typeStart, !hasTopLevelAssign(rest)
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
			after[0] == '`' || after[0] == ';' || after[0] == '}' || after[0] == '[' {
			return fieldStart, fieldEnd, typeStart, !hasTopLevelAssign(rest)
		}
	}
	return 0, 0, 0, false
}

func hasTopLevelAssign(s string) bool {
	pDepth, bDepth, brDepth := 0, 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '`':
			i++
			for i < len(s) && s[i] != '`' {
				i++
			}
		case '"', '\'':
			q := s[i]
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == q {
					break
				}
				i++
			}
		case '(':
			pDepth++
		case ')':
			if pDepth > 0 {
				pDepth--
			}
		case '[':
			bDepth++
		case ']':
			if bDepth > 0 {
				bDepth--
			}
		case '{':
			brDepth++
		case '}':
			if brDepth > 0 {
				brDepth--
			}
		case '=':
			if pDepth == 0 && bDepth == 0 && brDepth == 0 {
				return true
			}
		}
	}
	return false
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

func isGoFollowedByStructTag(text string, identEnd int) bool {
	n := len(text)
	k := identEnd
	for k < n && (text[k] == ' ' || text[k] == '\t') {
		k++
	}
	if k == identEnd || k >= n || text[k] != '`' {
		return false
	}
	closeTick := strings.IndexByte(text[k+1:], '`')
	if closeTick < 0 {
		return false
	}
	return isGoStructTagContext(text, k, k+1+closeTick+1)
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
