package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	hclKeywords = map[string]bool{
		"resource": true, "data": true, "variable": true, "output": true, "locals": true,
		"module": true, "provider": true, "terraform": true, "moved": true, "import": true,
		"check": true, "removed": true, "dynamic": true, "content": true, "for_each": true,
		"count": true, "for": true, "in": true, "if": true, "else": true,
		"endif": true, "endfor": true, "true": true, "false": true, "null": true,
		"provisioner": true, "connection": true, "lifecycle": true, "precondition": true, "postcondition": true,
	}
	hclTypes = map[string]bool{
		"string": true, "number": true, "bool": true, "list": true, "map": true,
		"set": true, "object": true, "tuple": true, "any": true,
	}

	protoKeywords = map[string]bool{
		"syntax": true, "edition": true, "package": true, "import": true, "public": true,
		"weak": true, "option": true, "message": true, "enum": true, "service": true,
		"rpc": true, "returns": true, "stream": true, "oneof": true, "repeated": true,
		"optional": true, "required": true, "reserved": true, "extensions": true, "to": true,
		"max": true, "extend": true, "group": true, "true": true, "false": true,
	}
	protoTypes = map[string]bool{
		"double": true, "float": true, "int32": true, "int64": true, "uint32": true,
		"uint64": true, "sint32": true, "sint64": true, "fixed32": true, "fixed64": true,
		"sfixed32": true, "sfixed64": true, "bool": true, "string": true, "bytes": true,
		"map": true, "any": true,
	}

	hclIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(hclKeywords)+len(hclTypes))
		for k := range hclTypes {
			m[k] = exTokType
		}
		for k := range hclKeywords {
			switch k {
			case "true", "false", "null":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		return m
	}()

	protoIdentMap = func() map[string]uint8 {
		m := make(map[string]uint8, len(protoKeywords)+len(protoTypes)+2)
		for k := range protoKeywords {
			switch k {
			case "true", "false":
				m[k] = exTokConst
			default:
				m[k] = exTokKeyword
			}
		}
		for k := range protoTypes {
			m[k] = exTokType
		}
		m["inf"] = exTokConst
		m["nan"] = exTokConst
		return m
	}()
)

// ---------------- HCL / Terraform ----------------

func scanHCLInterpExprEndDepth(text string, exprStart, depth int) int {
	n := len(text)
	if depth > 24 {
		return n
	}
	k := exprStart
	b := 1
	for k < n && b > 0 {
		c := text[k]
		if c == '#' || (c == '/' && k+1 < n && text[k+1] == '/') {
			return n
		}
		if c == '/' && k+1 < n && text[k+1] == '*' {
			k += 2
			for k+1 < n && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			if k+1 >= n {
				return n
			}
			k += 2
			continue
		}
		if c == '"' {
			k = scanHCLDoubleStringEndDepth(text, k, depth+1)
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
	return n
}

func scanHCLDoubleStringEnd(text string, start int) int {
	return scanHCLDoubleStringEndDepth(text, start, 0)
}

func scanHCLDoubleStringEndDepth(text string, start, depth int) int {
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
			j += 2
			continue
		}
		if c == '$' || c == '%' {
			if j+2 < n && text[j+1] == c && text[j+2] == '{' {
				j += 3
				continue
			}
			if j+1 < n && text[j+1] == '{' {
				closeBrace := scanHCLInterpExprEndDepth(text, j+2, depth+1)
				if closeBrace >= n {
					return n
				}
				j = closeBrace + 1
				continue
			}
		}
		j++
	}
	return n
}

func nextHCLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == stateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	}
	for i < n {
		ch := text[i]
		if ch == '#' || (ch == '/' && i+1 < n && text[i+1] == '/') {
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
		if ch == '"' {
			i = scanHCLDoubleStringEnd(text, i)
			continue
		}
		i++
	}
	return StateNormal
}

func highlightHCLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	return highlightHCLLineStateInto(nil, text, pal, in, 0)
}

func highlightHCLLineStateInto(spans []Span, text string, pal Palette, in LexState, depth int) ([]Span, LexState) {
	n := len(text)
	i := 0
	out := StateNormal
	if in == stateBlockComment {
		var open bool
		var cSpans []Span
		cSpans, i, open = consumeBlockCommentPrefix(text, pal)
		if len(cSpans) > 0 {
			spans = appendSpan(spans, n, cSpans[0])
		}
		if open {
			return spans, stateBlockComment
		}
	}
	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
		}
		if ch == '#' || (ch == '/' && i+1 < n && text[i+1] == '/') {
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
				out = stateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '"' {
			var end int
			spans, end = appendHCLDoubleString(spans, text, i, pal, depth)
			i = end
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || (text[j] == '-' && j+1 < n && isFastIdentPart(text[j+1]))) {
				j++
			}
			word := text[i:j]
			afterDot := i > 0 && text[i-1] == '.'
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !afterDot && k < n && text[k] == '=' && (k+1 >= n || (text[k+1] != '=' && text[k+1] != '>')) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			if !afterDot && j < n && text[j] == '.' && isHCLNamespace(word) {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			var hTok uint8
			if !afterDot && len(word) >= 2 && len(word) <= 15 {
				hTok = hclIdentMap[word]
			}
			switch hTok {
			case exTokKeyword:
				fg := pal.Keyword
				if j < n && text[j] == '(' && asciiEqualFold(word, "replace") {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			case exTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			default:
				if j < n && text[j] == '(' {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				}
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func isHCLNamespace(word string) bool {
	switch word {
	case "var", "local", "module", "data", "each", "self", "path", "terraform":
		return true
	}
	return false
}

func appendHCLDoubleString(spans []Span, text string, start int, pal Palette, depth int) ([]Span, int) {
	n := len(text)
	end := scanHCLDoubleStringEnd(text, start)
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
		if c == '\\' {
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
		if c == '$' || c == '%' {
			if j+2 < end && text[j+1] == c && text[j+2] == '{' {
				j += 3
				continue
			}
			if j+1 < end && text[j+1] == '{' {
				if j > segStart {
					spans = appendSpan(spans, n, Span{Start: segStart, End: j, FG: pal.String})
				}
				spans = appendSpan(spans, n, Span{Start: j, End: j + 2, FG: pal.Accent})
				exprStart := j + 2
				k := scanHCLInterpExprEndDepth(text[:end], exprStart, 1)
				if k > exprStart && depth+1 < maxInterpDepth {
					mark := len(spans)
					spans, _ = highlightHCLLineStateInto(spans, text[exprStart:k], pal, StateNormal, depth+1)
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
		}
		j++
	}
	if end > segStart {
		spans = appendSpan(spans, n, Span{Start: segStart, End: end, FG: pal.String})
	}
	return spans, end
}

// ---------------- Protocol Buffers ----------------

func nextProtoLexState(text string, in LexState) LexState {
	return nextJSONLexState(text, in)
}

func highlightProtoLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	if in == stateBlockComment {
		var open bool
		spans, i, open = consumeBlockCommentPrefix(text, pal)
		if open {
			return spans, stateBlockComment
		}
	}
	afterDecl := byte(0) // 't' after message/enum/service/oneof, 'f' after rpc
	bracketDepth := 0
	inOption := false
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
				out = stateBlockComment
			}
			spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if ch == '[' {
			bracketDepth++
			i++
			continue
		}
		if ch == ']' && bracketDepth > 0 {
			bracketDepth--
			i++
			continue
		}
		if ch == ';' {
			inOption = false
			afterDecl = 0
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			if ch == '"' {
				var end int
				spans, end = appendEscapedDoubleString(spans, text, i, pal, false)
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
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
				i = j
			}
			continue
		}
		if ((ch >= '0' && ch <= '9') || (ch == '-' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9')) && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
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
			if afterDecl != 0 {
				fg := pal.Type
				if afterDecl == 'f' {
					fg = pal.Func
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				afterDecl = 0
				i = j
				continue
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t' || text[k] == ')') {
				k++
			}
			// Field or option name before '=' (e.g. `string message = 1;`, `[deprecated = true]`):
			// never highlight `message` or `max` as a keyword when used as a field name.
			if k < n && text[k] == '=' && word != "syntax" && word != "edition" {
				if bracketDepth > 0 || inOption {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				}
				i = j
				continue
			}
			var pTok uint8
			if len(word) >= 2 && len(word) <= 12 {
				pTok = protoIdentMap[word]
			}
			if (bracketDepth > 0 || inOption) && pTok != exTokKeyword && k < n && text[k] == '.' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
			switch pTok {
			case exTokType:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			case exTokConst:
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			case exTokKeyword:
				switch word {
				case "message", "enum", "service", "oneof":
					afterDecl = 't'
				case "rpc":
					afterDecl = 'f'
				case "option":
					inOption = true
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			default:
				if word[0] >= 'A' && word[0] <= 'Z' {
					fg := pal.Type
					if len(word) > 1 && isAllCapsMacro(word) {
						fg = pal.Number
					}
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
				}
			}
			i = j
			continue
		}
		if ch != ' ' && ch != '\t' {
			afterDecl = 0
		}
		i++
	}
	return spans, out
}
