package highlight

import "github.com/gdamore/tcell/v2"

var (
	javaKeywords = map[string]bool{
		"abstract": true, "assert": true, "break": true, "case": true, "catch": true,
		"class": true, "const": true, "continue": true, "default": true, "do": true,
		"else": true, "enum": true, "exports": true, "extends": true, "false": true,
		"final": true, "finally": true, "for": true, "goto": true, "if": true,
		"implements": true, "import": true, "instanceof": true, "interface": true, "module": true,
		"native": true, "new": true, "non-sealed": true, "null": true, "open": true,
		"opens": true, "package": true, "permits": true, "private": true, "protected": true,
		"provides": true, "public": true, "record": true, "requires": true, "return": true,
		"sealed": true, "static": true, "strictfp": true, "super": true, "switch": true,
		"synchronized": true, "this": true, "throw": true, "throws": true, "to": true,
		"transient": true, "true": true, "try": true, "uses": true, "var": true,
		"volatile": true, "when": true, "while": true, "with": true, "yield": true,
	}
	javaTypes = map[string]bool{
		"boolean": true, "byte": true, "char": true, "double": true, "float": true,
		"int": true, "long": true, "short": true, "void": true,
	}

	kotlinKeywords = map[string]bool{
		"abstract": true, "actual": true, "annotation": true, "as": true, "break": true,
		"by": true, "catch": true, "class": true, "companion": true, "const": true,
		"constructor": true, "continue": true, "crossinline": true, "data": true, "delegate": true,
		"do": true, "dynamic": true, "else": true, "enum": true, "expect": true,
		"external": true, "false": true, "final": true, "finally": true, "for": true,
		"fun": true, "get": true, "if": true, "import": true, "in": true,
		"infix": true, "init": true, "inline": true, "inner": true, "interface": true,
		"internal": true, "is": true, "it": true, "lateinit": true, "noinline": true,
		"null": true, "object": true, "open": true, "operator": true, "out": true,
		"override": true, "package": true, "private": true, "protected": true, "public": true,
		"reified": true, "return": true, "sealed": true, "set": true, "super": true,
		"suspend": true, "tailrec": true, "this": true, "throw": true, "true": true,
		"try": true, "typealias": true, "val": true, "var": true, "vararg": true,
		"value": true, "when": true, "where": true, "while": true,
	}

	swiftKeywords = map[string]bool{
		"actor": true, "any": true, "as": true, "associatedtype": true, "async": true,
		"await": true, "borrowing": true, "break": true, "case": true, "catch": true,
		"class": true, "consuming": true, "continue": true, "convenience": true, "default": true,
		"defer": true, "deinit": true, "distributed": true, "do": true, "dynamic": true,
		"else": true, "enum": true, "extension": true, "fallthrough": true, "false": true,
		"fileprivate": true, "final": true, "for": true, "func": true, "get": true,
		"guard": true, "if": true, "import": true, "in": true, "indirect": true,
		"infix": true, "init": true, "inout": true, "internal": true, "is": true,
		"isolated": true, "lazy": true, "let": true, "macro": true, "mutating": true,
		"nil": true, "nonisolated": true, "nonmutating": true, "open": true, "operator": true,
		"optional": true, "override": true, "package": true, "postfix": true, "precedencegroup": true,
		"prefix": true, "private": true, "protocol": true, "public": true, "repeat": true,
		"required": true, "rethrows": true, "return": true, "self": true, "Self": true,
		"sending": true, "set": true, "some": true, "static": true, "struct": true,
		"subscript": true, "super": true, "switch": true, "throw": true, "throws": true,
		"true": true, "try": true, "typealias": true, "unowned": true, "var": true,
		"weak": true, "where": true, "while": true, "willSet": true, "didSet": true,
	}

	zigKeywords = map[string]bool{
		"addrspace": true, "align": true, "allowzero": true, "and": true, "anyframe": true,
		"asm": true, "async": true, "await": true, "break": true, "callconv": true,
		"catch": true, "comptime": true, "const": true, "continue": true, "defer": true,
		"else": true, "enum": true, "errdefer": true, "error": true, "export": true,
		"extern": true, "false": true, "fn": true, "for": true, "if": true,
		"inline": true, "linksection": true, "noalias": true, "noinline": true, "nosuspend": true,
		"null": true, "opaque": true, "or": true, "orelse": true, "packed": true,
		"pub": true, "resume": true, "return": true, "struct": true, "suspend": true,
		"switch": true, "test": true, "threadlocal": true, "true": true, "try": true,
		"undefined": true, "union": true, "unreachable": true, "usingnamespace": true, "var": true,
		"volatile": true, "while": true,
	}
	zigTypes = map[string]bool{
		"isize": true, "usize": true,
		"c_char": true, "c_short": true, "c_ushort": true, "c_int": true, "c_uint": true,
		"c_long": true, "c_ulong": true, "c_longlong": true, "c_ulonglong": true, "c_void": true,
		"f16": true, "f32": true, "f64": true, "f80": true, "f128": true,
		"bool": true, "anyopaque": true, "void": true, "noreturn": true, "type": true,
		"anyerror": true, "comptime_int": true, "comptime_float": true, "anytype": true,
	}

	javaIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(javaKeywords)+len(javaTypes))
		for k := range javaTypes {
			m[k] = exTokType
		}
		for k := range javaKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	kotlinIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(kotlinKeywords))
		for k := range kotlinKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	swiftIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(swiftKeywords))
		for k := range swiftKeywords {
			switch k {
			case "true", "false", "nil":
				m[k] = exTokConst
			case "Self":
				m[k] = exTokType
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	zigIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(zigKeywords)+len(zigTypes))
		for k := range zigTypes {
			m[k] = exTokType
		}
		for k := range zigKeywords {
			switch k {
			case "true", "false", "null", "undefined":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()
)

func jvmBlockCommentDepth(in LexState, nested bool) int {
	if !nested {
		if in == stateBlockComment {
			return 1
		}
		return 0
	}
	if in.base() == stateBlockComment {
		return 1 + int(in>>8)
	}
	return 0
}

func jvmBlockCommentState(depth int, nested bool) LexState {
	if depth <= 0 {
		return StateNormal
	}
	if !nested || depth == 1 {
		return stateBlockComment
	}
	return stateBlockComment | LexState(uint32(min(depth-1, 255))<<8)
}

func scanBlockCommentDepth(text string, start, depth int, nested bool) (end, remDepth int) {
	n := len(text)
	j := start
	for j+1 < n {
		if nested && text[j] == '/' && text[j+1] == '*' {
			depth++
			j += 2
			continue
		}
		if text[j] == '*' && text[j+1] == '/' {
			depth--
			j += 2
			if depth == 0 {
				return j, 0
			}
			continue
		}
		j++
	}
	return n, depth
}

func scanKotlinInterpExprEnd(text string, exprStart, limit int) int {
	return scanKotlinInterpExprEndDepth(text, exprStart, limit, 0)
}

func scanKotlinTripleQuoteDepth(text string, start, depth int) (end int, closed bool) {
	n := len(text)
	if depth > 24 {
		return n, false
	}
	for j := start; j < n; j++ {
		if text[j] == '$' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanKotlinInterpExprEndDepth(text, j+2, n, depth+1)
			if closeBrace >= n {
				return n, false
			}
			j = closeBrace
			continue
		}
		if j+2 < n && text[j] == '"' && text[j+1] == '"' && text[j+2] == '"' {
			return j + 3, true
		}
	}
	return n, false
}

func scanSwiftTripleRawBody(text string, start, hashes int) (end int, closed bool) {
	n := len(text)
	for j := start; j+2+hashes < n; j++ {
		if text[j] != '"' || text[j+1] != '"' || text[j+2] != '"' {
			continue
		}
		ok := true
		for h := 0; h < hashes; h++ {
			if text[j+3+h] != '#' {
				ok = false
				break
			}
		}
		if ok {
			return j + 3 + hashes, true
		}
	}
	return n, false
}

func hasHexFloatExp(text string, start int) bool {
	n := len(text)
	j := start
	for j < n && (isHexDigit(text[j]) || text[j] == '_') {
		j++
	}
	if j >= n || (text[j] != 'p' && text[j] != 'P') {
		return false
	}
	j++
	if j < n && (text[j] == '+' || text[j] == '-') {
		j++
	}
	return j < n && text[j] >= '0' && text[j] <= '9'
}

func scanKotlinInterpExprEndDepth(text string, exprStart, limit, depth int) int {
	if depth > 24 {
		return limit
	}
	k := exprStart
	b := 1
	for k < limit && b > 0 {
		c := text[k]
		if c == '/' && k+1 < limit && text[k+1] == '/' {
			return limit
		}
		if c == '/' && k+1 < limit && text[k+1] == '*' {
			endC, rem := scanBlockCommentDepth(text[:limit], k+2, 1, true)
			if rem > 0 {
				return limit
			}
			k = endC
			continue
		}
		if c == '`' {
			k++
			for k < limit && text[k] != '`' {
				k++
			}
			if k < limit {
				k++
			}
			continue
		}
		if c == '"' {
			if k+2 < limit && text[k+1] == '"' && text[k+2] == '"' {
				endTri, _ := scanKotlinTripleQuoteDepth(text[:limit], k+3, depth+1)
				k = endTri
				continue
			}
			k = scanKotlinDoubleStringEndDepth(text[:limit], k, depth+1)
			continue
		}
		if c == '\'' {
			k++
			for k < limit {
				if text[k] == '\\' && k+1 < limit {
					k += 2
					continue
				}
				if text[k] == '\'' {
					k++
					break
				}
				k++
			}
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

func scanKotlinDoubleStringEnd(text string, start int) int {
	return scanKotlinDoubleStringEndDepth(text, start, 0)
}

func scanKotlinDoubleStringEndDepth(text string, start, depth int) int {
	n := len(text)
	j := start + 1
	for j < n {
		c := text[j]
		if c == '\\' && j+1 < n {
			j += 2
			continue
		}
		if c == '"' {
			return j + 1
		}
		if c == '$' && j+1 < n && text[j+1] == '{' {
			closeBrace := scanKotlinInterpExprEndDepth(text, j+2, n, depth+1)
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

func scanSwiftInterpExprEndDepth(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	p := 1
	for k < n && p > 0 {
		c := text[k]
		if c == '/' && k+1 < n && text[k+1] == '/' {
			return n
		}
		if c == '/' && k+1 < n && text[k+1] == '*' {
			endC, rem := scanBlockCommentDepth(text, k+2, 1, true)
			if rem > 0 {
				return n
			}
			k = endC
			continue
		}
		if c == '#' {
			if bodyStart, hashes, triple, ok := matchSwiftRawPrefix(text, k); ok {
				var end int
				if triple {
					end, _ = scanSwiftTripleRawBody(text, bodyStart, hashes)
				} else {
					end, _ = scanHashRawStringBody(text, bodyStart, hashes)
				}
				k = end
				continue
			}
		}
		if c == '"' {
			if k+2 < n && text[k+1] == '"' && text[k+2] == '"' {
				endTri, _ := scanPyTripleQuote(text, k+3, '"')
				k = endTri
				continue
			}
			k = scanSwiftDoubleStringEndDepth(text, k, depth+1)
			continue
		}
		switch c {
		case '(':
			p++
		case ')':
			p--
			if p == 0 {
				return k
			}
		}
		k++
	}
	return n
}

func scanSwiftDoubleStringEnd(text string, start int) int {
	return scanSwiftDoubleStringEndDepth(text, start, 0)
}

func scanSwiftDoubleStringEndDepth(text string, start, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	j := start + 1
	for j < n {
		c := text[j]
		if c == '"' {
			return j + 1
		}
		if c == '\\' && j+1 < n {
			if text[j+1] == '(' {
				closeParen := scanSwiftInterpExprEndDepth(text, j+2, depth+1)
				if closeParen >= n {
					return n
				}
				j = closeParen + 1
				continue
			}
			j += 2
			continue
		}
		j++
	}
	return n
}

func nextJVMOrSwiftLexState(lang langID, text string, in LexState) LexState {
	n := len(text)
	i := 0
	rawTriple := lang == langKotlin
	nestedBlock := lang == langKotlin || lang == langSwift
	if initDepth := jvmBlockCommentDepth(in, nestedBlock); initDepth > 0 && lang != langZig {
		end, rem := scanBlockCommentDepth(text, 0, initDepth, nestedBlock)
		if rem > 0 {
			return jvmBlockCommentState(rem, nestedBlock)
		}
		i = end
	} else if (in == stateTripleDouble || in == stateLiteralTripleDouble) && lang != langZig {
		var end int
		var closed bool
		if lang == langKotlin {
			end, closed = scanKotlinTripleQuoteDepth(text, 0, 0)
		} else {
			end, closed = scanTripleQuote(text, 0, '"', rawTriple || in == stateLiteralTripleDouble)
		}
		if !closed {
			return in
		}
		i = end
	} else if lang == langSwift {
		if hashes, ok := rustRawHashesFromState(in); ok && hashes > 0 {
			end, closed := scanSwiftTripleRawBody(text, 0, hashes)
			if !closed {
				return in
			}
			i = end
		}
	}
	for i < n {
		ch := text[i]
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return StateNormal
		}
		if ch == '/' && i+1 < n && text[i+1] == '*' && lang != langZig {
			end, rem := scanBlockCommentDepth(text, i+2, 1, nestedBlock)
			if rem > 0 {
				return jvmBlockCommentState(rem, nestedBlock)
			}
			i = end
			continue
		}
		if lang == langZig && ch == '\\' && i+1 < n && text[i+1] == '\\' {
			return StateNormal
		}
		if lang == langZig && ch == '@' && i+1 < n && text[i+1] == '"' {
			j := i + 2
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
		if lang == langSwift && ch == '#' {
			if bodyStart, hashes, triple, ok := matchSwiftRawPrefix(text, i); ok {
				if triple {
					end, closed := scanSwiftTripleRawBody(text, bodyStart, hashes)
					if !closed {
						return rustRawStateForHashes(hashes)
					}
					i = end
					continue
				}
				end, _ := scanHashRawStringBody(text, bodyStart, hashes)
				i = end
				continue
			}
		}
		if ch == '"' && lang != langZig && i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
			var end int
			var closed bool
			if lang == langKotlin {
				end, closed = scanKotlinTripleQuoteDepth(text, i+3, 0)
			} else {
				end, closed = scanTripleQuote(text, i+3, '"', rawTriple)
			}
			if !closed {
				if rawTriple {
					return stateLiteralTripleDouble
				}
				return stateTripleDouble
			}
			i = end
			continue
		}
		if ch == '"' {
			switch lang {
			case langKotlin:
				i = scanKotlinDoubleStringEnd(text, i)
			case langSwift:
				i = scanSwiftDoubleStringEnd(text, i)
			default:
				i++
				for i < n {
					if text[i] == '\\' && i+1 < n {
						i += 2
						continue
					}
					if text[i] == '"' {
						i++
						break
					}
					i++
				}
			}
			continue
		}
		if ch == '\'' || (lang == langKotlin && ch == '`') {
			q := ch
			i++
			for i < n {
				if text[i] == '\\' && q != '`' && i+1 < n {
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

func matchSwiftRawPrefix(text string, i int) (bodyStart, hashes int, triple, ok bool) {
	n := len(text)
	j := i
	for j < n && text[j] == '#' && j-i <= 8 {
		j++
	}
	if j > i && j < n && text[j] == '"' {
		if j+2 < n && text[j+1] == '"' && text[j+2] == '"' {
			return j + 3, j - i, true, true
		}
		return j + 1, j - i, false, true
	}
	return 0, 0, false, false
}

func highlightJVMOrSwiftLineState(lang langID, text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightJVMOrSwiftLineStateInto(nil, lang, text, pal, in, 0)
}

func highlightJVMOrSwiftLineStateInto(spans []Span, lang langID, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	rawTriple := lang == langKotlin
	nestedBlock := lang == langKotlin || lang == langSwift
	if initDepth := jvmBlockCommentDepth(in, nestedBlock); initDepth > 0 && lang != langZig {
		end, rem := scanBlockCommentDepth(text, 0, initDepth, nestedBlock)
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		if rem > 0 {
			return spans, jvmBlockCommentState(rem, nestedBlock)
		}
		i = end
	} else if (in == stateTripleDouble || in == stateLiteralTripleDouble) && lang != langZig {
		var end int
		var closed bool
		if lang == langKotlin {
			end, closed = scanKotlinTripleQuoteDepth(text, 0, 0)
			spans = appendKotlinTemplateRange(spans, text, 0, end, pal, true, depth)
		} else {
			end, closed = scanTripleQuote(text, 0, '"', rawTriple || in == stateLiteralTripleDouble)
			spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		}
		if !closed {
			return spans, in
		}
		i = end
	} else if lang == langSwift {
		if hashes, ok := rustRawHashesFromState(in); ok && hashes > 0 {
			end, closed := scanSwiftTripleRawBody(text, 0, hashes)
			spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
			if !closed {
				return spans, in
			}
			i = end
		}
	}

	var identMap map[string]uint8
	switch lang {
	case langJava:
		identMap = javaIdentMap
	case langKotlin:
		identMap = kotlinIdentMap
	case langSwift:
		identMap = swiftIdentMap
	case langZig:
		identMap = zigIdentMap
	}
	afterFuncKw := false
	funAngleDepth := 0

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
		if ch == '/' && i+1 < n && text[i+1] == '*' && lang != langZig {
			end, rem := scanBlockCommentDepth(text, i+2, 1, nestedBlock)
			if rem > 0 {
				out = jvmBlockCommentState(rem, nestedBlock)
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if lang == langZig && ch == '\\' && i+1 < n && text[i+1] == '\\' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.String})
			break
		}
		if lang == langZig && ch == '@' && i+1 < n && text[i+1] == '"' {
			j := i + 2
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			i = j
			continue
		}
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || (lang == langJava && text[j] == '.')) {
				j++
			}
			fg := pal.Accent
			if lang == langZig {
				fg = pal.Func
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			i = j
			continue
		}
		if lang == langSwift && ch == '$' && i+1 < n && isFastIdentPart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if lang == langSwift && ch == '#' {
			if bodyStart, hashes, triple, ok := matchSwiftRawPrefix(text, i); ok {
				if triple {
					end, closed := scanSwiftTripleRawBody(text, bodyStart, hashes)
					spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
					if !closed {
						out = rustRawStateForHashes(hashes)
						break
					}
					i = end
					continue
				}
				end, _ := scanHashRawStringBody(text, bodyStart, hashes)
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				i = end
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				j := i + 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
		}
		if ch == '"' && lang != langZig && i+2 < n && text[i+1] == '"' && text[i+2] == '"' {
			var end int
			var closed bool
			if lang == langKotlin {
				end, closed = scanKotlinTripleQuoteDepth(text, i+3, 0)
				spans = appendKotlinTemplateRange(spans, text, i, end, pal, true, depth)
			} else {
				end, closed = scanTripleQuote(text, i+3, '"', rawTriple)
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
			}
			if !closed {
				if rawTriple {
					out = stateLiteralTripleDouble
				} else {
					out = stateTripleDouble
				}
				break
			}
			i = end
			continue
		}
		if ch == '"' {
			switch lang {
			case langKotlin:
				var end int
				spans, end = appendKotlinDoubleString(spans, text, i, pal, depth)
				i = end
			case langSwift:
				var end int
				spans, end = appendSwiftDoubleString(spans, text, i, pal, depth)
				i = end
			case langJava:
				var end int
				spans, end = appendCInterpretedString(spans, text, i, pal)
				i = end
			default:
				var end int
				spans, end = appendEscapedDoubleString(spans, text, i, pal, false)
				i = end
			}
			if funAngleDepth == 0 {
				afterFuncKw = false
			}
			continue
		}
		if ch == '\'' || (lang == langKotlin && ch == '`') {
			q := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' && q != '`' {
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
			fg := pal.String
			if lang == langKotlin && q == '`' && afterFuncKw && funAngleDepth == 0 && (j >= n || text[j] != '.') {
				fg = pal.Func
				afterFuncKw = false
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			i = j
			continue
		}
		if (ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) ||
			(lang == langJava && ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n {
				c := text[j]
				if isFastIdentPart(c) {
					j++
					continue
				}
				if c == '.' && j+1 < n && (((!isHex) && ((text[j+1] >= '0' && text[j+1] <= '9') || (lang == langJava && !isFastIdentStart(text[j+1]) && text[j+1] != '.'))) ||
					(isHex && lang != langKotlin && hasHexFloatExp(text, j+1))) {
					j++
					continue
				}
				if !isHex && (c == '+' || c == '-') && (text[j-1] == 'e' || text[j-1] == 'E') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
					j++
					continue
				}
				if isHex && (c == '+' || c == '-') && (text[j-1] == 'p' || text[j-1] == 'P') && j+1 < n && text[j+1] >= '0' && text[j+1] <= '9' {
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
			word := text[i:j]
			if lang == langJava && word == "non" && j+7 <= n && text[j:j+7] == "-sealed" && (j+7 == n || !isFastIdentPart(text[j+7])) {
				j += 7
				word = text[i:j]
			}
			if (lang == langJava || lang == langKotlin) && (word == "package" || word == "import") {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if lang == langJava && k+6 <= n && text[k:k+6] == "static" && (k+6 == n || !isFastIdentPart(text[k+6])) {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 6, FG: pal.Keyword})
					k += 6
					for k < n && (text[k] == ' ' || text[k] == '\t') {
						k++
					}
				}
				qStart := k
				for k < n && (isFastIdentPart(text[k]) || text[k] == '.' || text[k] == '*') {
					k++
				}
				if k > qStart && pal.FG != tcell.ColorDefault {
					spans = appendSpan(spans, n, Span{Start: qStart, End: k, FG: pal.FG})
				}
				i = k
				continue
			}
			var tok uint8
			if len(word) >= 2 && len(word) <= 16 {
				tok = identMap[word]
			}
			switch tok {
			case exTokKeyword, exTokConst:
				fg := pal.Keyword
				if tok == exTokConst {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				if funAngleDepth == 0 {
					afterFuncKw = (lang == langSwift && word == "func") || (lang == langKotlin && word == "fun") || (lang == langZig && word == "fn")
				}
				i = j
				continue
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			if lang == langZig && isZigIntType(word) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			// Keep Kotlin receiver types (`fun User.toSlug()`) colored as Type while preserving `afterFuncKw` for `toSlug`.
			isKotlinReceiver := afterFuncKw && funAngleDepth == 0 && lang == langKotlin && j < n && (text[j] == '.' || text[j] == '?' || text[j] == '<')
			if (afterFuncKw && funAngleDepth == 0 && !isKotlinReceiver) || (j < n && text[j] == '(') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				afterFuncKw = false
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
		if afterFuncKw && lang == langKotlin {
			if ch == '<' {
				funAngleDepth++
				i++
				continue
			}
			if ch == '>' && funAngleDepth > 0 {
				funAngleDepth--
				i++
				continue
			}
			if funAngleDepth > 0 || ch == '.' || ch == '?' {
				i++
				continue
			}
		}
		afterFuncKw = false
		funAngleDepth = 0
		i++
	}
	return spans, out
}

func appendKotlinDoubleString(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int) {
	end := scanKotlinDoubleStringEnd(text, start)
	return appendKotlinTemplateRange(spans, text, start, end, pal, false, depth), end
}

func appendKotlinTemplateRange(spans []Span, text string, start, end int, pal Palette, isRaw bool, depth int) []Span {
	n := len(text)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start
	if !isRaw && j < end && text[j] == '"' {
		j++
	}
	for j < end {
		c := text[j]
		if !isRaw && c == '\\' {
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
		if c == '$' && j+1 < end {
			if text[j+1] == '{' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanKotlinInterpExprEnd(text, exprStart, end)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightJVMOrSwiftLineStateInto(spans, langKotlin, text[exprStart:k], pal, StateNormal, depth+1)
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
			if isFastIdentStart(text[j+1]) {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				k := j + 2
				for k < end && isFastIdentPart(text[k]) {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.Accent})
				j = k
				segStart = j
				continue
			}
		}
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans
}

func appendSwiftDoubleString(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int) {
	n := len(text)
	end := scanSwiftDoubleStringEnd(text, start)
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	canHighlightEsc := escFG != tcell.ColorDefault && escFG != pal.String
	segStart := start
	j := start + 1
	for j < end {
		c := text[j]
		if c == '"' {
			break
		}
		if c == '\\' && j+1 < end {
			if text[j+1] == '(' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanSwiftInterpExprEndDepth(text[:end], exprStart, 1)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightJVMOrSwiftLineStateInto(spans, langSwift, text[exprStart:k], pal, StateNormal, depth+1)
					shiftSpansFrom(spans, mark, exprStart)
				}
				if k < end && text[k] == ')' {
					spans = appendSpan(spans, n, Span{Start: k, End: k + 1, FG: pal.Accent})
					j = k + 1
					segStart = j
					continue
				}
				j = k
				segStart = j
				continue
			}
			escEnd := min(scanUnicodeBraceOrHexEscape(text, j), end)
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
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans, end
}

// isZigIntType matches arbitrary bit-width Zig signed/unsigned integer types (i0..i65535, u0..u65535).
func isZigIntType(word string) bool {
	if len(word) < 2 || len(word) > 6 || (word[0] != 'u' && word[0] != 'i') {
		return false
	}
	val := 0
	for i := 1; i < len(word); i++ {
		c := word[i]
		if c < '0' || c > '9' {
			return false
		}
		val = val*10 + int(c-'0')
	}
	return val <= 65535
}
