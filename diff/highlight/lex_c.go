package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	cKeywords = map[string]bool{
		// C / C23 / C++23 control, storage, and qualifiers.
		"alignas": true, "alignof": true, "and": true, "asm": true, "auto": true,
		"break": true, "case": true, "catch": true, "class": true, "co_await": true,
		"co_return": true, "co_yield": true, "concept": true, "const": true,
		"const_cast": true, "consteval": true, "constexpr": true, "constinit": true,
		"continue": true, "decltype": true, "default": true, "delete": true,
		"do": true, "dynamic_cast": true, "else": true, "enum": true, "explicit": true,
		"export": true, "extern": true, "final": true, "for": true, "friend": true,
		"goto": true, "if": true, "inline": true, "mutable": true, "namespace": true,
		"new": true, "noexcept": true, "not": true, "operator": true, "or": true,
		"override": true, "private": true, "protected": true, "public": true,
		"register": true, "reinterpret_cast": true, "requires": true, "restrict": true,
		"return": true, "sizeof": true, "static": true, "static_assert": true,
		"static_cast": true, "struct": true, "switch": true, "template": true,
		"this": true, "thread_local": true, "throw": true, "try": true, "typedef": true,
		"typeid": true, "typename": true, "typeof": true, "typeof_unqual": true,
		"union": true, "using": true, "virtual": true, "volatile": true, "while": true,
		"_Alignas": true, "_Alignof": true, "_Atomic": true, "_Bool": true,
		"_Complex": true, "_Generic": true, "_Noreturn": true, "_Static_assert": true,
		"_Thread_local": true,
		// OpenCL / CUDA / Metal / GLSL qualifiers.
		"kernel": true, "__kernel": true, "global": true, "__global": true,
		"local": true, "__local": true, "constant": true, "__constant": true,
		"__private": true, "__restrict__": true, "__attribute__": true,
		"__device__": true, "__host__": true, "__shared__": true, "__managed__": true,
		"__forceinline__": true, "__noinline__": true, "__launch_bounds__": true, "__inline__": true,
		"device": true, "thread": true, "threadgroup": true, "uniform": true,
		"varying": true, "buffer": true, "in": true, "out": true, "inout": true,
		"layout": true, "precision": true, "highp": true, "mediump": true, "lowp": true,
	}

	cTypes = map[string]bool{
		// Primitives & fixed-width integer/char types.
		"void": true, "bool": true, "char": true, "signed": true, "unsigned": true,
		"short": true, "int": true, "long": true, "float": true, "double": true,
		"half": true, "bfloat16": true, "size_t": true, "ssize_t": true,
		"ptrdiff_t": true, "intptr_t": true, "uintptr_t": true, "wchar_t": true,
		"char8_t": true, "char16_t": true, "char32_t": true,
		"int8_t": true, "int16_t": true, "int32_t": true, "int64_t": true,
		"uint8_t": true, "uint16_t": true, "uint32_t": true, "uint64_t": true,
		"uchar": true, "ushort": true, "uint": true, "ulong": true,
		// OpenCL / CUDA / Metal / GLSL vector, matrix, BF16, and FP8 types.
		"__half": true, "__half2": true, "__nv_bfloat16": true, "__nv_bfloat162": true,
		"nv_bfloat16": true, "nv_bfloat162": true, "__nv_fp8_e4m3": true, "__nv_fp8_e5m2": true,
		"dim3": true, "float2": true, "float3": true, "float4": true, "float8": true, "float16": true,
		"half2": true, "half3": true, "half4": true, "half8": true, "half16": true,
		"int2": true, "int3": true, "int4": true, "int8": true, "int16": true,
		"uint2": true, "uint3": true, "uint4": true, "uint8": true, "uint16": true,
		"uchar2": true, "uchar4": true, "uchar8": true, "uchar16": true,
		"char2": true, "char4": true, "char8": true, "char16": true,
		"short2": true, "short4": true, "short8": true, "short16": true,
		"ushort2": true, "ushort4": true, "ushort8": true, "ushort16": true,
		"long2": true, "long4": true, "ulong2": true, "ulong4": true,
		"double2": true, "double4": true, "vec2": true, "vec3": true, "vec4": true,
		"dvec2": true, "dvec3": true, "dvec4": true, "bvec2": true, "bvec3": true, "bvec4": true,
		"ivec2": true, "ivec3": true, "ivec4": true, "uvec2": true, "uvec3": true, "uvec4": true,
		"mat2": true, "mat3": true, "mat4": true, "sampler2D": true, "samplerCube": true,
		"FILE": true, "std": true,
	}

	cppScopedTypes = map[string]bool{
		"string": true, "string_view": true, "wstring": true, "u8string": true,
		"vector": true, "array": true, "span": true, "deque": true, "list": true,
		"map": true, "unordered_map": true, "set": true, "unordered_set": true,
		"multimap": true, "multiset": true, "pair": true, "tuple": true,
		"optional": true, "variant": true, "any": true, "expected": true,
		"unique_ptr": true, "shared_ptr": true, "weak_ptr": true, "function": true,
		"atomic": true, "mutex": true, "shared_mutex": true, "lock_guard": true,
		"unique_lock": true, "condition_variable": true, "thread": true, "jthread": true,
		"future": true, "promise": true, "byte": true, "nullptr_t": true,
		"filesystem": true, "chrono": true, "ranges": true, "views": true,
	}

	cConstants = map[string]bool{
		"true": true, "false": true, "NULL": true, "nullptr": true,
		"INFINITY": true, "NAN": true, "FLT_MAX": true, "FLT_MIN": true,
		"INT_MAX": true, "INT_MIN": true, "UINT_MAX": true, "SIZE_MAX": true,
	}
)

const (
	cTokKindMask uint8 = 0x07
	cTokNone     uint8 = 0
	cTokConst    uint8 = 1
	cTokKeyword  uint8 = 2
	cTokType     uint8 = 3
	cFlagScoped  uint8 = 1 << 4
)

var cIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(cKeywords)+len(cTypes)+len(cppScopedTypes)+len(cConstants))
	for k := range cTypes {
		m[k] = cTokType
	}
	for k := range cKeywords {
		m[k] = cTokKeyword
	}
	for k := range cConstants {
		m[k] = cTokConst
	}
	for k := range cppScopedTypes {
		m[k] |= cFlagScoped
	}
	return m
}()

func lookupCIdent(word string) uint8 {
	if len(word) < 2 || len(word) > 20 {
		return cTokNone
	}
	return cIdentMap[word]
}

// highlightCLine lexes a single line of C, C++, OpenCL, CUDA, Metal, or GLSL
// without Chroma regex overhead. Zero allocations on lines without highlights.
func highlightCLine(text string, pal Palette) []Span {
	spans, _ := highlightCLineState(text, pal, StateNormal)
	return spans
}

func nextCLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	switch in {
	case stateBlockComment:
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	case stateRawString:
		idx := strings.Index(text, ")\"")
		if idx < 0 {
			return stateRawString
		}
		i = idx + 2
	}
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if in == StateNormal && i < n && text[i] == '#' {
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		dirStart := j
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		dir := text[dirStart:j]
		i = j
		switch dir {
		case "include", "include_next":
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && (text[i] == '<' || text[i] == '"') {
				closeCh := byte('>')
				if text[i] == '"' {
					closeCh = '"'
				}
				k := i + 1
				for k < n && text[k] != closeCh {
					k++
				}
				if k < n {
					k++
				}
				i = k
			}
		case "define", "undef", "ifdef", "ifndef", "elifdef", "elifndef":
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && isFastIdentStart(text[i]) {
				k := i + 1
				for k < n && isFastIdentPart(text[k]) {
					k++
				}
				i = k
			}
		}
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
		if ch == 'R' || ch == 'u' || ch == 'U' || ch == 'L' {
			if _, delimStart, ok := matchCPPRawStringPrefix(text, i); ok {
				parenIdx := strings.IndexByte(text[delimStart:], '(')
				if parenIdx >= 0 && parenIdx <= 16 {
					delim := text[delimStart : delimStart+parenIdx]
					validDelim := true
					for di := 0; di < len(delim); di++ {
						b := delim[di]
						if b == ' ' || b == '\t' || b == ')' || b == '\\' || b == '"' {
							validDelim = false
							break
						}
					}
					if validDelim {
						bodyStart := delimStart + parenIdx + 1
						closer := ")" + delim + "\""
						if closeRel := strings.Index(text[bodyStart:], closer); closeRel >= 0 {
							i = bodyStart + closeRel + len(closer)
							continue
						} else if delim == "" {
							return stateRawString
						}
						return StateNormal
					}
				}
			}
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
		if (ch >= '0' && ch <= '9') || ch == '.' {
			if endNum := scanCNumberEnd(text, i); endNum > i {
				i = endNum
				continue
			}
		}
		i++
	}
	return StateNormal
}

func highlightCLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, in
	}
	var spans []Span
	i := 0
	out := StateNormal
	switch in {
	case stateBlockComment:
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	case stateRawString:
		idx := strings.Index(text, ")\"")
		if idx < 0 {
			return appendSpan(spans, n, Span{Start: 0, End: n, FG: pal.String}), stateRawString
		}
		end := idx + 2
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
		i = end
	}

	// Skip leading indentation.
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	isPreproc := false
	noCPPAttrClose := false
	failedCPPAttr := 0
	var cppParenMap map[int]int
	cppParenMapBuilt := false
	lastCPPAttrClose := -2
	// Preprocessor directive (#include, #define, #pragma, #if, ...).
	if in == StateNormal && i < n && text[i] == '#' {
		isPreproc = true
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		dirStart := j
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		dir := text[dirStart:j]
		spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
		i = j
		switch dir {
		case "include", "include_next":
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && (text[i] == '<' || text[i] == '"') {
				closeCh := byte('>')
				if text[i] == '"' {
					closeCh = '"'
				}
				k := i + 1
				for k < n && text[k] != closeCh {
					k++
				}
				if k < n {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.String})
				i = k
			}
		case "define", "undef", "ifdef", "ifndef", "elifdef", "elifndef":
			for i < n && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < n && isFastIdentStart(text[i]) {
				k := i + 1
				for k < n && isFastIdentPart(text[k]) {
					k++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Func})
				i = k
			}
		}
	}

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		// Line comment.
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// Block comment.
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
		// Macro line continuation backslash at EOL.
		if ch == '\\' && i+1 == n {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Muted})
			break
		}
		// C++20 / C23 [[attribute]] syntax.
		if ch == '[' && i+1 < n && text[i+1] == '[' && !noCPPAttrClose {
			if lastCPPAttrClose != -2 && i+2 > lastCPPAttrClose {
				noCPPAttrClose = true
			} else {
				var attrEnd int
				if cppParenMapBuilt {
					attrEnd = scanCPPAttributeMapped(text, i, cppParenMap)
				} else {
					attrEnd = scanCPPAttribute(text, i)
				}
				if attrEnd > i {
					spans = appendSpan(spans, n, Span{Start: i, End: attrEnd, FG: pal.Accent})
					i = attrEnd
					continue
				}
				if lastCPPAttrClose == -2 {
					lastCPPAttrClose = strings.LastIndex(text, "]]")
					if lastCPPAttrClose < i+2 {
						noCPPAttrClose = true
					}
				}
				if !noCPPAttrClose && !cppParenMapBuilt {
					failedCPPAttr++
					if failedCPPAttr >= 4 {
						cppParenMap = precomputeCPPParenMap(text, i)
						cppParenMapBuilt = true
					}
				}
			}
		}
		// CUDA kernel launch chevrons <<< ... >>>.
		if (ch == '<' || ch == '>') && i+2 < n && text[i+1] == ch && text[i+2] == ch && (i+3 >= n || text[i+3] != '=') {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 3, FG: pal.Keyword, Bold: true})
			i += 3
			continue
		}
		// C++11 Raw string literal: R"delim(...)delim" (with optional u8/u/U/L prefix), or prefixed L"...", u"...", U"...", u8"...".
		if ch == 'R' || ch == 'u' || ch == 'U' || ch == 'L' {
			if rawStart, delimStart, ok := matchCPPRawStringPrefix(text, i); ok {
				parenIdx := strings.IndexByte(text[delimStart:], '(')
				if parenIdx >= 0 && parenIdx <= 16 {
					delim := text[delimStart : delimStart+parenIdx]
					validDelim := true
					for di := 0; di < len(delim); di++ {
						b := delim[di]
						if b == ' ' || b == '\t' || b == ')' || b == '\\' || b == '"' {
							validDelim = false
							break
						}
					}
					if validDelim {
						bodyStart := delimStart + parenIdx + 1
						closer := ")" + delim + "\""
						if closeRel := strings.Index(text[bodyStart:], closer); closeRel >= 0 {
							end := bodyStart + closeRel + len(closer)
							spans = appendSpan(spans, n, Span{Start: rawStart, End: end, FG: pal.String})
							i = end
							continue
						} else if delim == "" {
							spans = appendSpan(spans, n, Span{Start: rawStart, End: n, FG: pal.String})
							return spans, stateRawString
						} else {
							spans = appendSpan(spans, n, Span{Start: rawStart, End: n, FG: pal.String})
							return spans, StateNormal
						}
					}
				}
			}
			if pLen := matchCPPStringPrefix(text, i); pLen > 0 {
				spans = appendSpan(spans, n, Span{Start: i, End: i + pLen, FG: pal.Keyword})
				i += pLen
				ch = text[i]
			}
		}
		// String / char literal with escape & printf verb highlighting.
		if ch == '"' || ch == '\'' {
			if ch == '"' {
				var end int
				spans, end = appendCInterpretedString(spans, text, i, pal)
				i = end
			} else {
				j := i + 1
				for j < n {
					if text[j] == '\\' && j+1 < n {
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
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
				i = j
			}
			continue
		}
		// Numeric literal (decimal, leading-dot .5f, hex, binary, float, C++ digit separators, suffixes).
		if (ch >= '0' && ch <= '9') || ch == '.' {
			if endNum := scanCNumberEnd(text, i); endNum > i {
				spans = appendSpan(spans, n, Span{Start: i, End: endNum, FG: pal.Number})
				i = endNum
				continue
			}
		}
		// Identifiers, keywords, types, constants, namespaces, and function calls.
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			afterScope := i >= 2 && text[i-1] == ':' && text[i-2] == ':'
			tok := lookupCIdent(word)
			kind := tok & cTokKindMask
			switch {
			case isPreproc && word == "defined":
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			case kind == cTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case !afterScope && kind == cTokKeyword:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			case kind == cTokType || isCTypedefName(word) || (afterScope && (tok&cFlagScoped != 0 || (j < n && text[j] == '<'))):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case j+1 < n && text[j] == ':' && text[j+1] == ':':
				// Namespace or scoped class (std::vector, ns::Foo).
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case isFollowedByCall(text, j):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			case isAllCapsMacro(word):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case isCPascalType(word):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func matchCPPRawStringPrefix(text string, i int) (rawStart, delimStart int, ok bool) {
	if i > 0 && isFastIdentPart(text[i-1]) {
		return 0, 0, false
	}
	n := len(text)
	if text[i] == 'R' && i+1 < n && text[i+1] == '"' {
		return i, i + 2, true
	}
	if (text[i] == 'L' || text[i] == 'u' || text[i] == 'U') && i+2 < n && text[i+1] == 'R' && text[i+2] == '"' {
		return i, i + 3, true
	}
	if text[i] == 'u' && i+3 < n && text[i+1] == '8' && text[i+2] == 'R' && text[i+3] == '"' {
		return i, i + 4, true
	}
	return 0, 0, false
}

func matchCPPStringPrefix(text string, i int) int {
	if i > 0 && isFastIdentPart(text[i-1]) {
		return 0
	}
	n := len(text)
	if (text[i] == 'L' || text[i] == 'u' || text[i] == 'U') && i+1 < n && (text[i+1] == '"' || text[i+1] == '\'') {
		return 1
	}
	if text[i] == 'u' && i+2 < n && text[i+1] == '8' && (text[i+2] == '"' || text[i+2] == '\'') {
		return 2
	}
	return 0
}

func scanCNumberEnd(text string, i int) int {
	n := len(text)
	ch := text[i]
	isDigitStart := ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1]))
	isDotStart := ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.'))
	if !isDigitStart && !isDotStart {
		return i
	}
	isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
	j := i + 1
	for j < n && (isFastIdentPart(text[j]) || text[j] == '.' || (text[j] == '\'' && j+1 < n && isFastIdentPart(text[j+1]))) {
		j++
	}
	isExp := (!isHex && (text[j-1] == 'e' || text[j-1] == 'E')) || (isHex && (text[j-1] == 'p' || text[j-1] == 'P'))
	if j+1 < n && (text[j] == '+' || text[j] == '-') && isExp && text[j+1] >= '0' && text[j+1] <= '9' {
		j++
		for j < n && (isFastIdentPart(text[j]) || (text[j] == '\'' && j+1 < n && isFastIdentPart(text[j+1]))) {
			j++
		}
	}
	return j
}

func scanCPPAttribute(text string, start int) int {
	return scanCPPAttributeMapped(text, start, nil)
}

func precomputeCPPParenMap(text string, start int) map[int]int {
	n := len(text)
	var stack []int
	matches := make(map[int]int)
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
		if c == '"' || c == '\'' {
			q := c
			j++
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
			continue
		}
		if c == '(' {
			stack = append(stack, j)
		} else if c == ')' && len(stack) > 0 {
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			matches[open] = j
		}
		j++
	}
	return matches
}

func scanCPPAttributeMapped(text string, start int, parenMap map[int]int) int {
	n := len(text)
	j := start + 2
	depth := 0
	for j+1 < n {
		if text[j] == '/' && (text[j+1] == '/' || text[j+1] == '*') {
			// Abort fast single-span [[...]] when comments appear inside so main loop lexes comments accurately.
			return start
		}
		if text[j] == '[' && text[j+1] == '[' && depth == 0 {
			return start
		}
		if text[j] == 'R' || text[j] == 'u' || text[j] == 'U' || text[j] == 'L' {
			if _, delimStart, ok := matchCPPRawStringPrefix(text, j); ok {
				parenIdx := strings.IndexByte(text[delimStart:], '(')
				if parenIdx >= 0 && parenIdx <= 16 {
					delim := text[delimStart : delimStart+parenIdx]
					validDelim := true
					for di := 0; di < len(delim); di++ {
						b := delim[di]
						if b == ' ' || b == '\t' || b == ')' || b == '\\' || b == '"' {
							validDelim = false
							break
						}
					}
					if validDelim {
						bodyStart := delimStart + parenIdx + 1
						closer := ")" + delim + "\""
						closeRel := strings.Index(text[bodyStart:], closer)
						if closeRel < 0 {
							return start
						}
						j = bodyStart + closeRel + len(closer)
						continue
					}
				}
			}
		}
		if (text[j] >= '0' && text[j] <= '9') || text[j] == '.' {
			if endNum := scanCNumberEnd(text, j); endNum > j {
				j = endNum
				continue
			}
		}
		if text[j] == '"' || text[j] == '\'' {
			q := text[j]
			j++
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
			continue
		}
		if text[j] == '(' {
			if parenMap != nil {
				closeP, ok := parenMap[j]
				if !ok {
					return start
				}
				j = closeP + 1
				continue
			}
			depth++
		} else if text[j] == ')' && depth > 0 {
			depth--
		} else if depth == 0 && text[j] == ']' && text[j+1] == ']' {
			return j + 2
		}
		j++
	}
	return start
}

func appendCInterpretedString(spans []Span, text string, start int, pal Palette) ([]Span, int) {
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
		if ch == '%' && canHighlightEsc {
			if verbEnd := scanCFmtVerb(text, j); verbEnd > j {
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

func scanCFmtVerb(text string, i int) int {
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
	wStart := j
	if j < n && text[j] == '*' {
		j++
	} else {
		for j < n && text[j] >= '0' && text[j] <= '9' {
			j++
		}
	}
	hasWidth := j > wStart
	hasPrec := false
	if j < n && text[j] == '.' {
		hasPrec = true
		j++
		if j < n && text[j] == '*' {
			j++
		} else {
			for j < n && text[j] >= '0' && text[j] <= '9' {
				j++
			}
		}
	}
	// Length modifiers: hh, h, l, ll, z, j, t, L.
	if j < n {
		switch text[j] {
		case 'h', 'l':
			if j+1 < n && text[j+1] == text[j] {
				j += 2
			} else {
				j++
			}
		case 'z', 'j', 't', 'L':
			j++
		}
	}
	if j >= n {
		return i
	}
	switch text[j] {
	case 'd', 'i', 'u', 'o', 'x', 'X', 'c', 's', 'p', 'n':
		return j + 1
	case 'f', 'F', 'e', 'E', 'g', 'G', 'a', 'A':
		if hasWidth && !hasFlag && !hasPrec {
			return i
		}
		return j + 1
	default:
		return i
	}
}

func isCTypedefName(word string) bool {
	return len(word) > 2 && strings.HasSuffix(word, "_t")
}

func isAllCapsMacro(word string) bool {
	if len(word) < 3 {
		return false
	}
	hasLetter := false
	for i := 0; i < len(word); i++ {
		b := word[i]
		if b >= 'A' && b <= 'Z' {
			hasLetter = true
			continue
		}
		if (b >= '0' && b <= '9') || b == '_' {
			continue
		}
		return false
	}
	return hasLetter
}

func isCPascalType(word string) bool {
	if len(word) < 2 || word[0] < 'A' || word[0] > 'Z' {
		return false
	}
	for i := 1; i < len(word); i++ {
		if word[i] >= 'a' && word[i] <= 'z' {
			return true
		}
	}
	return false
}

func isFollowedByCall(text string, j int) bool {
	n := len(text)
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	return j < n && text[j] == '('
}
