package highlight

import (
	"strings"
	"unicode"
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

// enhanceGoLine overlays crisp semantic Go highlighting (functions, methods,
// builtins, primitive types, constants, struct tags, and italic comments) on top
// of chroma spans so Go diffs pop cleanly across every theme.
func enhanceGoLine(text string, base []Span, pal Palette) []Span {
	if len(text) == 0 {
		return base
	}
	var overlays []Span
	n := len(text)

	// Scan line while respecting strings and comments.
	for i := 0; i < n; {
		ch := text[i]
		// Line comment -> comment tint.
		if ch == '/' && i+1 < n && text[i+1] == '/' {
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
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		// Double-quoted string literal -> skip (leave chroma string color intact).
		if ch == '"' {
			j := i + 1
			for j < n {
				if text[j] == '\\' {
					j += 2
					continue
				}
				if text[j] == '"' {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.String})
			i = j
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
			}
			fg := pal.String
			// Struct tags (e.g. `json:"name,omitempty"`) stand out nicely in type cyan.
			if strings.Contains(text[i:j], ":") && strings.Contains(text[i:j], `"`) {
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
		// Numeric literal.
		if ch >= '0' && ch <= '9' && (i == 0 || !isIdentChar(text[i-1])) {
			j := i + 1
			for j < n && (isIdentChar(text[j]) || text[j] == '.') {
				j++
			}
			overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		// Identifier / keyword / type / builtin / function call.
		if isIdentStart(ch) {
			j := i + 1
			for j < n && isIdentChar(text[j]) {
				j++
			}
			word := text[i:j]
			isSelector := i > 0 && text[i-1] == '.'
			isCall := j < n && text[j] == '('

			switch {
			case !isSelector && goKeywords[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Keyword})
			case !isSelector && goConsts[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			case !isSelector && goTypes[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Type})
			case !isSelector && isCall && goBuiltins[word]:
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Warning})
			case isCall && isFuncDeclName(text, i):
				// Match GitHub Dark Default: function declarations are purple, call sites stay default FG.
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Func})
			case isSelector && len(word) > 0 && unicode.IsUpper(rune(word[0])):
				// Exported selector after dot (e.g. t.VerifiedAt, c.Notes, http.StatusOK).
				// Matches GitHub Dark Default's sky-blue variable.other.member color.
				overlays = appendSpan(overlays, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}

	if len(overlays) == 0 {
		return base
	}
	return overlays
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
	return prefix == "func" || (strings.HasPrefix(prefix, "func (") && strings.HasSuffix(prefix, ")"))
}
