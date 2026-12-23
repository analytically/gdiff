package highlight

import "strings"

var (
	cKeywords = map[string]bool{
		// C / C++20 control, storage, and qualifiers.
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
		"typeid": true, "typename": true, "union": true, "using": true, "virtual": true,
		"volatile": true, "while": true,
		// OpenCL / CUDA / Metal / GLSL qualifiers.
		"kernel": true, "__kernel": true, "global": true, "__global": true,
		"local": true, "__local": true, "constant": true, "__constant": true,
		"__private": true, "__restrict__": true, "__attribute__": true,
		"__device__": true, "__host__": true, "__shared__": true,
		"__forceinline__": true, "__launch_bounds__": true, "__inline__": true,
		"device": true, "thread": true, "threadgroup": true, "uniform": true,
		"varying": true, "buffer": true, "in": true, "out": true, "inout": true,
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
		// OpenCL / CUDA vector & half types.
		"float2": true, "float3": true, "float4": true, "float8": true, "float16": true,
		"half2": true, "half3": true, "half4": true, "half8": true, "half16": true,
		"int2": true, "int3": true, "int4": true, "int8": true, "int16": true,
		"uint2": true, "uint3": true, "uint4": true, "uint8": true, "uint16": true,
		"uchar2": true, "uchar4": true, "uchar8": true, "uchar16": true,
		"char2": true, "char4": true, "char8": true, "char16": true,
		"short2": true, "short4": true, "short8": true, "short16": true,
		"ushort2": true, "ushort4": true, "ushort8": true, "ushort16": true,
		"long2": true, "long4": true, "ulong2": true, "ulong4": true,
		"double2": true, "double4": true, "vec2": true, "vec3": true, "vec4": true,
		"ivec2": true, "ivec3": true, "ivec4": true, "uvec2": true, "uvec4": true,
		"mat2": true, "mat3": true, "mat4": true, "FILE": true, "std": true,
	}

	cConstants = map[string]bool{
		"true": true, "false": true, "NULL": true, "nullptr": true,
		"INFINITY": true, "NAN": true, "FLT_MAX": true, "FLT_MIN": true,
		"INT_MAX": true, "INT_MIN": true, "UINT_MAX": true, "SIZE_MAX": true,
	}
)

// highlightCLine lexes a single line of C, C++, OpenCL, CUDA, Metal, or GLSL
// without Chroma regex overhead. Zero allocations on lines without highlights.
func highlightCLine(text string, pal Palette) []Span {
	spans, _ := highlightCLineState(text, pal, StateNormal)
	return spans
}

func highlightCLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, in
	}
	var spans []Span
	i := 0
	out := StateNormal
	if in == StateBlockComment {
		j := 0
		for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
			j++
		}
		if j+1 >= n {
			return appendSpan(spans, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), StateBlockComment
		}
		end := j + 2
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		i = end
	}
	// Skip leading indentation.
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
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
		spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
		i = j
		// #include <header.h> or "header.h"
		switch dir {
		case "include":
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
		case "define", "undef", "ifdef", "ifndef":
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
				out = StateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// String / char literal.
		if ch == '"' || ch == '\'' {
			quote := ch
			j := i + 1
			for j < n {
				if text[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if text[j] == quote {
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
			continue
		}
		// Numeric literal (decimal, hex, binary, float, C++ digit separators, suffixes).
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			isHex := ch == '0' && i+1 < n && (text[i+1] == 'x' || text[i+1] == 'X')
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.' || (text[j] == '\'' && j+1 < n && isFastIdentPart(text[j+1]))) {
				j++
			}
			// Handle scientific exponent sign (1e-5f, 1.5E+3 for decimal; 0x1p-3 for hex float).
			isExp := (!isHex && (text[j-1] == 'e' || text[j-1] == 'E')) || text[j-1] == 'p' || text[j-1] == 'P'
			if j < n && (text[j] == '+' || text[j] == '-') && isExp {
				j++
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		// Identifiers, keywords, types, constants, namespaces, and function calls.
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			switch {
			case cConstants[word]:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case cKeywords[word]:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			case cTypes[word] || isCTypedefName(word):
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
	hasLower := false
	for i := 1; i < len(word); i++ {
		if word[i] >= 'a' && word[i] <= 'z' {
			hasLower = true
			break
		}
	}
	return hasLower
}

func isFollowedByCall(text string, j int) bool {
	n := len(text)
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	return j < n && text[j] == '('
}
