package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	cKeywords = map[string]bool{
		// ISO C89/C99/C11/C23 control, storage, qualifiers, and operators.
		"alignas": true, "alignof": true, "asm": true, "auto": true,
		"break": true, "case": true, "const": true, "constexpr": true,
		"continue": true, "default": true, "do": true, "else": true,
		"enum": true, "extern": true, "for": true, "goto": true,
		"if": true, "inline": true, "register": true, "restrict": true,
		"return": true, "sizeof": true, "static": true, "static_assert": true,
		"struct": true, "switch": true, "thread_local": true, "typedef": true,
		"typeof": true, "typeof_unqual": true, "union": true, "volatile": true,
		"while":    true,
		"_Alignas": true, "_Alignof": true, "_Atomic": true, "_Bool": true,
		"_Complex": true, "_Generic": true, "_Imaginary": true, "_Noreturn": true,
		"_Static_assert": true, "_Thread_local": true,
		// GNU C / GCC / Clang compiler keywords.
		"__asm__": true, "__asm": true, "__volatile__": true, "__volatile": true,
		"__inline__": true, "__inline": true, "__const__": true, "__const": true,
		"__signed__": true, "__signed": true, "__unsigned__": true,
		"__typeof__": true, "__typeof": true, "__alignof__": true, "__alignof": true,
		"__extension__": true, "__restrict__": true, "__restrict": true,
		"__attribute__": true, "__attribute": true, "__thread": true,
		"__label__": true, "__auto_type": true,
	}

	cppKeywords = map[string]bool{
		// C++ / C++23 keywords & CUDA/OpenCL double-underscore qualifiers.
		"and": true, "catch": true, "class": true, "co_await": true,
		"co_return": true, "co_yield": true, "concept": true,
		"const_cast": true, "consteval": true, "constinit": true,
		"decltype": true, "delete": true, "dynamic_cast": true, "explicit": true,
		"export": true, "final": true, "friend": true, "mutable": true,
		"namespace": true, "new": true, "noexcept": true, "not": true,
		"operator": true, "or": true, "override": true, "private": true,
		"protected": true, "public": true, "reinterpret_cast": true,
		"requires": true, "static_cast": true, "template": true, "this": true,
		"throw": true, "try": true, "typeid": true, "typename": true,
		"using": true, "virtual": true,
		"__kernel": true, "__global": true, "__local": true, "__constant": true,
		"__private": true, "__device__": true, "__host__": true, "__shared__": true,
		"__global__": true, "__constant__": true, "__align__": true,
		"__grid_constant__": true, "__cluster_dims__": true,
		"__managed__": true, "__forceinline__": true, "__noinline__": true,
		"__launch_bounds__": true,
	}

	shaderKeywords = map[string]bool{
		// OpenCL / Metal / GLSL / HLSL bareword qualifiers.
		"kernel": true, "global": true, "local": true, "constant": true,
		"device": true, "thread": true, "threadgroup": true, "uniform": true,
		"varying": true, "buffer": true, "in": true, "out": true, "inout": true,
		"layout": true, "precision": true, "highp": true, "mediump": true, "lowp": true,
	}

	cTypes = map[string]bool{
		// Primitives & ISO C / POSIX / BSD / Linux fixed-width integer/char types.
		"void": true, "bool": true, "char": true, "signed": true, "unsigned": true,
		"short": true, "int": true, "long": true, "float": true, "double": true,
		"size_t": true, "ssize_t": true, "ptrdiff_t": true, "intptr_t": true,
		"uintptr_t": true, "wchar_t": true, "char8_t": true, "char16_t": true,
		"char32_t": true, "va_list": true,
		"int8_t": true, "int16_t": true, "int32_t": true, "int64_t": true,
		"uint8_t": true, "uint16_t": true, "uint32_t": true, "uint64_t": true,
		"uchar": true, "unchar": true, "ushort": true, "uint": true, "ulong": true,
		"u_char": true, "u_short": true, "u_int": true, "u_long": true,
		"u8": true, "u16": true, "u32": true, "u64": true,
		"s8": true, "s16": true, "s32": true, "s64": true,
		"__u8": true, "__u16": true, "__u32": true, "__u64": true,
		"__s8": true, "__s16": true, "__s32": true, "__s64": true,
		"__le16": true, "__le32": true, "__le64": true,
		"__be16": true, "__be32": true, "__be64": true,
		"FILE": true,
	}

	cppTypes = map[string]bool{
		// C++ / OpenCL / CUDA / Metal / GLSL vector, matrix, BF16, FP8, and std types.
		"std": true, "half": true, "bfloat16": true,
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
	}

	cppScopedTypes = map[string]bool{
		"string": true, "string_view": true, "wstring": true, "u8string": true,
		"vector": true, "array": true, "span": true, "mdspan": true,
		"deque": true, "list": true, "stack": true, "queue": true, "priority_queue": true,
		"map": true, "unordered_map": true, "flat_map": true,
		"set": true, "unordered_set": true, "flat_set": true,
		"multimap": true, "multiset": true, "pair": true, "tuple": true, "bitset": true,
		"optional": true, "variant": true, "any": true, "expected": true, "monostate": true,
		"unique_ptr": true, "shared_ptr": true, "weak_ptr": true, "function": true,
		"atomic": true, "atomic_ref": true, "memory_order": true,
		"mutex": true, "shared_mutex": true, "recursive_mutex": true, "timed_mutex": true,
		"lock_guard": true, "unique_lock": true, "scoped_lock": true, "shared_lock": true,
		"condition_variable": true, "latch": true, "barrier": true,
		"thread": true, "jthread": true, "stop_token": true,
		"future": true, "promise": true, "byte": true, "nullptr_t": true,
		"filesystem": true, "chrono": true, "ranges": true, "views": true,
		"exception": true, "runtime_error": true, "logic_error": true,
		"invalid_argument": true, "out_of_range": true, "bad_alloc": true,
		"system_error": true, "error_code": true, "errc": true, "exception_ptr": true,
		"ifstream": true, "ofstream": true, "fstream": true,
		"istringstream": true, "ostringstream": true, "stringstream": true,
		"istream": true, "ostream": true, "iostream": true,
		"streamsize": true, "streamoff": true,
		"mt19937": true, "mt19937_64": true, "random_device": true,
		"true_type": true, "false_type": true, "milli": true, "micro": true, "nano": true,
		"source_location": true, "regex": true, "complex": true,
		"initializer_list": true, "reference_wrapper": true, "type_info": true, "type_index": true,
	}

	cConstants = map[string]bool{
		"true": true, "false": true, "NULL": true, "nullptr": true, "__func__": true,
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
	cFlagCPP     uint8 = 1 << 5
	cFlagShader  uint8 = 1 << 6
)

var cIdentMap = func() map[string]uint8 {
	m := make(map[string]uint8, len(cKeywords)+len(cppKeywords)+len(shaderKeywords)+len(cTypes)+len(cppTypes)+len(cppScopedTypes)+len(cConstants))
	for k := range cTypes {
		m[k] = cTokType
	}
	for k := range cppTypes {
		m[k] = cTokType | cFlagCPP
	}
	for k := range cKeywords {
		m[k] = cTokKeyword
	}
	for k := range cppKeywords {
		m[k] = cTokKeyword | cFlagCPP
	}
	for k := range shaderKeywords {
		m[k] = cTokKeyword | cFlagShader
	}
	for k := range cConstants {
		m[k] = cTokConst
	}
	for k := range cppScopedTypes {
		m[k] |= cFlagScoped
	}
	return m
}()

func isCPreprocDirective(dir string) bool {
	switch dir {
	case "include", "include_next", "define", "undef",
		"if", "ifdef", "ifndef", "elif", "elifdef", "elifndef", "else", "endif",
		"line", "error", "warning", "pragma", "embed",
		"import", "ident", "sccs", "assert", "unassert":
		return true
	}
	return false
}

func lookupCIdent(word string) uint8 {
	if len(word) < 2 || len(word) > 20 {
		return cTokNone
	}
	return cIdentMap[word]
}

// highlightCLine lexes a single line of C, C++, OpenCL, CUDA, Metal, or GLSL
// without Chroma regex overhead. Zero allocations on lines without highlights.
func highlightCLine(text string, pal Palette) []Span {
	spans, _ := highlightCLineStateForLang(langShader, text, pal, StateNormal)
	return spans
}

func nextCLexStateForLang(lang langID, text string, in LexState) LexState {
	n := len(text)
	i := 0
	switch in.base() {
	case stateBlockComment:
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	case stateRawString:
		if lang != langC {
			end, closed := scanCPPRawStringClose(text, 0, in)
			if !closed {
				return in
			}
			i = end
		}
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
		if isCPreprocDirective(dir) {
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
		if lang != langC && (ch == 'R' || ch == 'u' || ch == 'U' || ch == 'L') {
			if _, end, delim, closed, ok := scanCPPRawStringOnLine(text, i); ok {
				if closed {
					i = end
					continue
				}
				return cppRawStringState(delim)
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

func highlightCLineStateForLang(lang langID, text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, in
	}
	var spans []Span
	i := 0
	out := StateNormal
	switch in.base() {
	case stateBlockComment:
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	case stateRawString:
		if lang != langC {
			end, closed := scanCPPRawStringClose(text, 0, in)
			if !closed {
				return appendSpan(spans, n, Span{Start: 0, End: n, FG: pal.String}), in
			}
			spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.String})
			i = end
		}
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
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		dirStart := j
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		dir := text[dirStart:j]
		if isCPreprocDirective(dir) {
			isPreproc = true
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
	}

	afterMember := false
	tagKw := ""
	inCudaLaunch := false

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
			afterMember = false
			tagKw = ""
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
				allowRawStr := lang != langC
				if cppParenMapBuilt {
					attrEnd = scanCPPAttributeMapped(text, i, cppParenMap, allowRawStr)
				} else {
					attrEnd = scanCPPAttribute(text, i, allowRawStr)
				}
				if attrEnd > i {
					spans = appendSpan(spans, n, Span{Start: i, End: attrEnd, FG: pal.Accent})
					afterMember = false
					tagKw = ""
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
						cppParenMap = precomputeCPPParenMap(text, i, allowRawStr)
						cppParenMapBuilt = true
					}
				}
			}
		}
		// CUDA kernel launch chevrons <<< ... >>> (only match >>> after an open <<< on the line so C++ nested `>>>` templates stay punctuation).
		if lang != langC && ((ch == '<') || (ch == '>' && inCudaLaunch)) && i+2 < n && text[i+1] == ch && text[i+2] == ch && (i+3 >= n || text[i+3] != '=') {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 3, FG: pal.Keyword, Bold: true})
			inCudaLaunch = ch == '<'
			afterMember = false
			tagKw = ""
			i += 3
			continue
		}
		// C++11 Raw string literal: R"delim(...)delim" (with optional u8/u/U/L prefix), or prefixed L"...", u"...", U"...", u8"...".
		if ch == 'R' || ch == 'u' || ch == 'U' || ch == 'L' {
			if lang != langC {
				if rawStart, end, delim, closed, ok := scanCPPRawStringOnLine(text, i); ok {
					spans = appendSpan(spans, n, Span{Start: rawStart, End: end, FG: pal.String})
					if !closed {
						return spans, cppRawStringState(delim)
					}
					afterMember = false
					tagKw = ""
					i = end
					continue
				}
			}
			if pLen := matchCPPStringPrefix(text, i); pLen > 0 {
				spans = appendSpan(spans, n, Span{Start: i, End: i + pLen, FG: pal.Keyword})
				afterMember = false
				tagKw = ""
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
			afterMember = false
			tagKw = ""
			continue
		}
		// Numeric literal (decimal, leading-dot .5f, hex, binary, float, C++ digit separators, suffixes).
		if (ch >= '0' && ch <= '9') || ch == '.' {
			if endNum := scanCNumberEnd(text, i); endNum > i {
				spans = appendSpan(spans, n, Span{Start: i, End: endNum, FG: pal.Number})
				afterMember = false
				tagKw = ""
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
			wasAfterMember := afterMember
			afterMember = false
			wasTagKw := tagKw
			tagKw = ""

			word := text[i:j]
			afterScope := lang != langC && i >= 2 && text[i-1] == ':' && text[i-2] == ':'
			hasScopeAfter := lang != langC && j+1 < n && text[j] == ':' && text[j+1] == ':'
			tok := lookupCIdent(word)
			kind := tok & cTokKindMask
			if (tok&cFlagShader != 0 && lang != langShader) || (tok&cFlagCPP != 0 && lang == langC) {
				kind = cTokNone
			}
			allowMemberKw := !wasAfterMember || (lang != langC && (word == "template" || word == "operator"))
			allowTagKw := wasTagKw == "" || word == "__attribute__" || word == "__attribute" ||
				word == "alignas" || word == "_Alignas" || (lang != langC && word == "__align__") ||
				(wasTagKw == "enum" && lang != langC && (word == "class" || word == "struct"))
			switch {
			case isPreproc && word == "defined":
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			case !wasAfterMember && kind == cTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case !afterScope && allowMemberKw && allowTagKw && kind == cTokKeyword:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				if word == "struct" || word == "union" || word == "enum" {
					tagKw = word
				}
			case hasScopeAfter:
				// Namespace or scoped class (std::vector, ns::Foo, x.Base::foo).
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case (!wasAfterMember && (kind == cTokType || isCTypedefName(word))) || (afterScope && tok&cFlagScoped != 0):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case isFollowedByCall(text, j):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			case lang != langC && !isCPascalType(word) && isFollowedByTemplateCall(text, j):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
			case afterScope && j < n && text[j] == '<':
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case isAllCapsMacro(word):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case isCPascalType(word):
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			}
			i = j
			continue
		}
		if ch == '.' {
			isEllipsis := (i >= 2 && text[i-1] == '.' && text[i-2] == '.') || (i+1 < n && text[i+1] == '.')
			afterMember = !isEllipsis
			tagKw = ""
			i++
			continue
		}
		if ch == '-' && i+1 < n && text[i+1] == '>' {
			afterMember = true
			tagKw = ""
			i += 2
			continue
		}
		afterMember = false
		tagKw = ""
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

func scanCPPAttribute(text string, start int, allowRawStr bool) int {
	return scanCPPAttributeMapped(text, start, nil, allowRawStr)
}

func precomputeCPPParenMap(text string, start int, allowRawStr bool) map[int]int {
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
		if allowRawStr && (c == 'R' || c == 'u' || c == 'U' || c == 'L') {
			if _, end, _, closed, ok := scanCPPRawStringOnLine(text, j); ok {
				if !closed {
					break
				}
				j = end
				continue
			}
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

func scanCPPAttributeMapped(text string, start int, parenMap map[int]int, allowRawStr bool) int {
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
		if allowRawStr && (text[j] == 'R' || text[j] == 'u' || text[j] == 'U' || text[j] == 'L') {
			if _, end, _, closed, ok := scanCPPRawStringOnLine(text, j); ok {
				if !closed {
					return start
				}
				j = end
				continue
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

func isValidCPPRawDelimChar(b byte) bool {
	return b > 0x20 && b < 0x7f && b != '(' && b != ')' && b != '\\'
}

func isValidCPPRawDelim(delim string) bool {
	for i := 0; i < len(delim); i++ {
		if !isValidCPPRawDelimChar(delim[i]) {
			return false
		}
	}
	return true
}

func scanCPPRawStringOnLine(text string, i int) (rawStart, end int, delim string, closed, ok bool) {
	rawStart, delimStart, matched := matchCPPRawStringPrefix(text, i)
	if !matched {
		return 0, 0, "", false, false
	}
	parenIdx := strings.IndexByte(text[delimStart:], '(')
	if parenIdx < 0 || parenIdx > 16 {
		return 0, 0, "", false, false
	}
	delim = text[delimStart : delimStart+parenIdx]
	if !isValidCPPRawDelim(delim) {
		return 0, 0, "", false, false
	}
	bodyStart := delimStart + parenIdx + 1
	closer := ")" + delim + "\""
	if closeRel := strings.Index(text[bodyStart:], closer); closeRel >= 0 {
		return rawStart, bodyStart + closeRel + len(closer), delim, true, true
	}
	return rawStart, len(text), delim, false, true
}

func cppRawStringState(delim string) LexState {
	if delim == "" {
		return stateRawString
	}
	if delim == `""` {
		// Reserve ID 1 for the common R"""(...)""" delimiter so it also fits inside 13-bit Markdown fence sub-states.
		return stateRawString | (1 << 8)
	}
	var h uint32 = 2166136261
	for i := 0; i < len(delim); i++ {
		h ^= uint32(delim[i])
		h *= 16777619
	}
	h &= 0xffffff
	if h < 2 {
		h += 2
	}
	return stateRawString | LexState(h<<8)
}

func scanCPPRawStringClose(text string, start int, in LexState) (int, bool) {
	if in == stateRawString {
		idx := strings.Index(text[start:], ")\"")
		if idx < 0 {
			return len(text), false
		}
		return start + idx + 2, true
	}
	n := len(text)
	for j := start; j < n; j++ {
		if text[j] != ')' {
			continue
		}
		limit := min(n, j+18)
		for k := j + 1; k < limit; k++ {
			b := text[k]
			if b == '"' && k > j+1 && cppRawStringState(text[j+1:k]) == in {
				return k + 1, true
			}
			if !isValidCPPRawDelimChar(b) {
				break
			}
		}
	}
	return n, false
}

func isFollowedByCall(text string, j int) bool {
	n := len(text)
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	return j < n && text[j] == '('
}

func isFollowedByTemplateCall(text string, j int) bool {
	n := len(text)
	if j >= n || text[j] != '<' {
		return false
	}
	// CUDA kernel launch: foo<<<grid, block>>>(args)
	if j+2 < n && text[j+1] == '<' && text[j+2] == '<' && (j+3 >= n || text[j+3] != '=') {
		return true
	}
	if j+1 < n && (text[j+1] == '<' || text[j+1] == '=') {
		return false
	}
	limit := min(n, j+128)
	angleDepth := 1
	parenDepth := 0
	for k := j + 1; k < limit; k++ {
		c := text[k]
		switch c {
		case ';', '{', '}':
			return false
		case '"', '\'':
			q := c
			k++
			for k < limit {
				if text[k] == '\\' && k+1 < limit {
					k += 2
					continue
				}
				if text[k] == q {
					break
				}
				k++
			}
			continue
		case '/':
			if k+1 < limit && (text[k+1] == '/' || text[k+1] == '*') {
				return false
			}
		case '&', '|':
			if angleDepth == 1 && parenDepth == 0 && k+1 < limit && text[k+1] == c {
				return false
			}
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			} else {
				return false
			}
		case '<':
			if k+1 < limit && (text[k+1] == '<' || text[k+1] == '=') {
				k++
				continue
			}
			if parenDepth == 0 {
				angleDepth++
			}
		case '>':
			if k+1 < limit && text[k+1] == '=' {
				k++
				continue
			}
			if parenDepth == 0 {
				angleDepth--
				if angleDepth == 0 {
					m := k + 1
					for m < n && (text[m] == ' ' || text[m] == '\t') {
						m++
					}
					return m < n && (text[m] == '(' || (m+2 < n && text[m] == '<' && text[m+1] == '<' && text[m+2] == '<'))
				}
			}
		}
	}
	return false
}
