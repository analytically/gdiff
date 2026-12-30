package highlight

import "strings"

var cssValueKeywords = map[string]bool{
	"auto": true, "none": true, "inherit": true, "initial": true, "unset": true,
	"revert": true, "solid": true, "dashed": true, "dotted": true, "flex": true,
	"inline-flex": true, "grid": true, "inline-grid": true, "block": true, "inline": true,
	"inline-block": true, "contents": true, "relative": true, "absolute": true, "fixed": true,
	"sticky": true, "static": true, "hidden": true, "visible": true, "scroll": true,
	"clip": true, "pointer": true, "default": true, "transparent": true, "currentcolor": true,
	"bold": true, "normal": true, "italic": true, "nowrap": true, "wrap": true,
	"center": true, "left": true, "right": true, "top": true, "bottom": true,
	"row": true, "column": true, "space-between": true, "space-around": true, "stretch": true,
	"ease": true, "ease-in": true, "ease-out": true, "ease-in-out": true, "linear": true,
	"infinite": true, "both": true, "forwards": true, "backwards": true, "border-box": true,
	"content-box": true, "cover": true, "contain": true,
}

// ---------------- HTML / XML / Vue / Svelte / Jinja / CSHTML ----------------

func matchHTMLTagStart(text string, i int) (brEnd, nameEnd int, isClose, ok bool) {
	n := len(text)
	if i+1 >= n || text[i] != '<' {
		return 0, 0, false, false
	}
	isClose = text[i+1] == '/'
	brEnd = i + 1
	if isClose {
		brEnd++
	}
	if brEnd >= n || !isFastIdentStart(text[brEnd]) {
		return 0, 0, false, false
	}
	j := brEnd + 1
	for j < n && (isFastIdentPart(text[j]) || text[j] == '-' || text[j] == ':' || text[j] == '.') {
		j++
	}
	// Require a valid tag delimiter after tag name so `<string,` or `i<len(arr)` inside `<script>` isn't treated as a tag.
	if j < n && text[j] != ' ' && text[j] != '\t' && text[j] != '\r' && text[j] != '>' && (text[j] != '/' || j+1 >= n || text[j+1] != '>') {
		return 0, 0, false, false
	}
	return brEnd, j, isClose, true
}

func isSvelteBlockBrace(text string, i int) bool {
	// Matches Svelte `{#if ...}`, `{#each ...}`, `{#await ...}`, `{#key ...}`, `{#snippet ...}`, `{:else...}`, `{/if...}`, `{@html ...}`, `{@const ...}`, `{@render ...}`.
	rest := text[i+1:]
	if len(rest) < 2 || !isFastIdentStart(rest[1]) {
		return false
	}
	switch rest[0] {
	case ':', '/', '@':
		return true
	case '#':
		// If `#}` appears before `}`, it's a Jinja `{# comment #}`.
		closeBrace := strings.IndexByte(rest, '}')
		if closeBrace <= 0 {
			return false
		}
		return rest[closeBrace-1] != '#'
	}
	return false
}

func scanHTMLTemplateBlock(text string, i int) (end int, isComment, ok bool) {
	n := len(text)
	if i+1 >= n || text[i] != '{' {
		return 0, false, false
	}
	if isSvelteBlockBrace(text, i) {
		j := i + 2
		b := 1
		for j < n && b > 0 {
			if text[j] == '"' || text[j] == '\'' {
				q := text[j]
				j++
				for j < n && text[j] != q {
					if text[j] == '\\' && j+1 < n {
						j++
					}
					j++
				}
				if j < n {
					j++
				}
				continue
			}
			switch text[j] {
			case '{':
				b++
			case '}':
				b--
				if b == 0 {
					return j + 1, false, true
				}
			}
			j++
		}
		return n, false, true
	}
	c1 := text[i+1]
	if c1 == '{' || c1 == '%' || c1 == '#' {
		closeCh := byte('}')
		switch c1 {
		case '%':
			closeCh = '%'
		case '#':
			closeCh = '#'
		}
		j := i + 2
		for j+1 < n && (text[j] != closeCh || text[j+1] != '}') {
			j++
		}
		end = n
		if j+1 < n {
			end = j + 2
		}
		return end, c1 == '#', true
	}
	return 0, false, false
}

const (
	htmlRawNone uint8 = iota
	htmlRawScript
	htmlRawStyle
)

func classifyHTMLRawTag(tagName string, isClose bool) uint8 {
	if isClose {
		return htmlRawNone
	}
	if asciiEqualFold(tagName, "script") {
		return htmlRawScript
	}
	if asciiEqualFold(tagName, "style") {
		return htmlRawStyle
	}
	return htmlRawNone
}

func packHTMLSubState(base, sub LexState) LexState {
	return base | ((sub & 0xff) << 8)
}

func findHTMLRawTextClose(text string, start int, tag string) int {
	n := len(text)
	need := 2 + len(tag)
	for k := start; k+need <= n; k++ {
		if text[k] == '<' && text[k+1] == '/' && asciiEqualFold(text[k+2:k+need], tag) {
			endName := k + need
			if endName == n || text[endName] == '>' || text[endName] == ' ' || text[endName] == '\t' || text[endName] == '\r' ||
				(text[endName] == '/' && endName+1 < n && text[endName+1] == '>') {
				return k
			}
		}
	}
	return -1
}

func nextHTMLLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	pendingRaw := htmlRawNone
	var pendingSub LexState

	switch in.base() {
	case stateHTMLComment:
		j := 0
		for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
			j++
		}
		if j+2 >= n {
			return stateHTMLComment
		}
		i = j + 3
	case stateHTMLTag, stateHTMLScriptTag, stateHTMLStyleTag:
		var closed, selfClosed bool
		i, closed, selfClosed = skipHTMLTagAttrs(text, 0)
		if !closed {
			return in
		}
		if !selfClosed {
			switch in {
			case stateHTMLScriptTag:
				pendingRaw = htmlRawScript
			case stateHTMLStyleTag:
				pendingRaw = htmlRawStyle
			}
		}
	case stateHTMLScript:
		pendingRaw = htmlRawScript
		pendingSub = LexState((in >> 8) & 0xff)
	case stateHTMLStyle:
		pendingRaw = htmlRawStyle
		pendingSub = LexState((in >> 8) & 0xff)
	}

	for {
		if pendingRaw != htmlRawNone {
			tag := "script"
			baseSt := stateHTMLScript
			if pendingRaw == htmlRawStyle {
				tag = "style"
				baseSt = stateHTMLStyle
			}
			closeAt := findHTMLRawTextClose(text, i, tag)
			if closeAt < 0 {
				subOut := pendingSub
				if i < n {
					if pendingRaw == htmlRawScript {
						subOut = nextJSLexState(text[i:], pendingSub)
					} else {
						subOut = nextCSSLexState(text[i:], pendingSub)
					}
				}
				return packHTMLSubState(baseSt, subOut)
			}
			i = closeAt
			pendingRaw = htmlRawNone
			pendingSub = StateNormal
		}
		if i >= n {
			break
		}
		ch := text[i]
		if ch == '<' {
			if i+3 < n && text[i+1] == '!' && text[i+2] == '-' && text[i+3] == '-' {
				j := i + 4
				for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
					j++
				}
				if j+2 >= n {
					return stateHTMLComment
				}
				i = j + 3
				continue
			}
			if i+8 < n && text[i+1:i+9] == "![CDATA[" {
				j := i + 9
				for j+2 < n && (text[j] != ']' || text[j+1] != ']' || text[j+2] != '>') {
					j++
				}
				if j+2 < n {
					i = j + 3
				} else {
					i = n
				}
				continue
			}
			if i+1 < n && (text[i+1] == '!' || text[i+1] == '?') {
				j := i + 2
				for j < n && text[j] != '>' {
					j++
				}
				if j < n {
					j++
				}
				i = j
				continue
			}
			if brEnd, nameEnd, isClose, ok := matchHTMLTagStart(text, i); ok {
				rawKind := classifyHTMLRawTag(text[brEnd:nameEnd], isClose)
				var closed, selfClosed bool
				i, closed, selfClosed = skipHTMLTagAttrs(text, nameEnd)
				if !closed && !isClose {
					switch rawKind {
					case htmlRawScript:
						return stateHTMLScriptTag
					case htmlRawStyle:
						return stateHTMLStyleTag
					default:
						return stateHTMLTag
					}
				}
				if closed && !selfClosed && rawKind != htmlRawNone {
					pendingRaw = rawKind
					pendingSub = StateNormal
				}
				continue
			}
		}
		if ch == '{' {
			if endTpl, _, ok := scanHTMLTemplateBlock(text, i); ok {
				i = endTpl
				continue
			}
		}
		i++
	}
	return StateNormal
}

func skipHTMLTagAttrs(text string, i int) (int, bool, bool) {
	n := len(text)
	for i < n {
		c := text[i]
		if c == '>' {
			return i + 1, true, false
		}
		if c == '/' && i+1 < n && text[i+1] == '>' {
			return i + 2, true, true
		}
		if c == '"' || c == '\'' {
			q := c
			k := i + 1
			for k < n && text[k] != q {
				k++
			}
			if k < n {
				k++
			}
			i = k
			continue
		}
		if c == '{' {
			k := i + 1
			b := 1
			for k < n && b > 0 {
				if text[k] == '"' || text[k] == '\'' {
					q := text[k]
					k++
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					continue
				}
				switch text[k] {
				case '{':
					b++
				case '}':
					b--
				}
				k++
			}
			i = k
			continue
		}
		i++
	}
	return n, false, false
}

func appendHTMLTagAttrs(spans []Span, text string, i int, pal Palette) ([]Span, int, bool, bool) {
	n := len(text)
	for i < n {
		c := text[i]
		if c == '>' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
			return spans, i + 1, true, false
		}
		if c == '/' && i+1 < n && text[i+1] == '>' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Muted})
			return spans, i + 2, true, true
		}
		if c == '"' || c == '\'' {
			q := c
			k := i + 1
			for k < n && text[k] != q {
				k++
			}
			if k < n {
				k++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.String})
			i = k
			continue
		}
		if c == '{' {
			k := i + 1
			b := 1
			for k < n && b > 0 {
				if text[k] == '"' || text[k] == '\'' {
					q := text[k]
					k++
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					continue
				}
				switch text[k] {
				case '{':
					b++
				case '}':
					b--
				}
				k++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Accent})
			i = k
			continue
		}
		if isFastIdentStart(c) || c == ':' || c == '@' || c == '#' {
			k := i + 1
			for k < n && (isFastIdentPart(text[k]) || text[k] == '-' || text[k] == ':' || text[k] == '.') {
				k++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: k, FG: pal.Func})
			i = k
			continue
		}
		i++
	}
	return spans, n, false, false
}

func highlightHTMLLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	var spans []Span
	i := 0
	out := StateNormal
	pendingRaw := htmlRawNone
	var pendingSub LexState

	switch in.base() {
	case stateHTMLComment:
		j := 0
		for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
			j++
		}
		if j+2 >= n {
			return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), stateHTMLComment
		}
		end := j + 3
		spans = appendSpan(spans, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		i = end
	case stateHTMLTag, stateHTMLScriptTag, stateHTMLStyleTag:
		var closed, selfClosed bool
		spans, i, closed, selfClosed = appendHTMLTagAttrs(spans, text, 0, pal)
		if !closed {
			return spans, in
		}
		if !selfClosed {
			switch in {
			case stateHTMLScriptTag:
				pendingRaw = htmlRawScript
			case stateHTMLStyleTag:
				pendingRaw = htmlRawStyle
			}
		}
	case stateHTMLScript:
		pendingRaw = htmlRawScript
		pendingSub = LexState((in >> 8) & 0xff)
	case stateHTMLStyle:
		pendingRaw = htmlRawStyle
		pendingSub = LexState((in >> 8) & 0xff)
	}

	for {
		if pendingRaw != htmlRawNone {
			tag := "script"
			baseSt := stateHTMLScript
			if pendingRaw == htmlRawStyle {
				tag = "style"
				baseSt = stateHTMLStyle
			}
			closeAt := findHTMLRawTextClose(text, i, tag)
			if closeAt < 0 {
				subOut := pendingSub
				if i < n {
					if pendingRaw == htmlRawScript {
						mark := len(spans)
						spans, subOut = highlightJSLineStateInto(spans, text[i:], pal, pendingSub, 0)
						shiftSpansFrom(spans, mark, i)
					} else {
						var cssSpans []Span
						cssSpans, subOut = highlightCSSLineState(text[i:], pal, pendingSub)
						for _, sp := range cssSpans {
							sp.Start += i
							sp.End += i
							spans = appendSpan(spans, n, sp)
						}
					}
				}
				return spans, packHTMLSubState(baseSt, subOut)
			}
			if closeAt > i {
				if pendingRaw == htmlRawScript {
					mark := len(spans)
					spans, _ = highlightJSLineStateInto(spans, text[i:closeAt], pal, pendingSub, 0)
					shiftSpansFrom(spans, mark, i)
				} else {
					cssSpans, _ := highlightCSSLineState(text[i:closeAt], pal, pendingSub)
					for _, sp := range cssSpans {
						sp.Start += i
						sp.End += i
						spans = appendSpan(spans, n, sp)
					}
				}
			}
			i = closeAt
			pendingRaw = htmlRawNone
			pendingSub = StateNormal
		}
		if i >= n {
			break
		}
		ch := text[i]
		if ch == '<' {
			if i+3 < n && text[i+1] == '!' && text[i+2] == '-' && text[i+3] == '-' {
				j := i + 4
				for j+2 < n && (text[j] != '-' || text[j+1] != '-' || text[j+2] != '>') {
					j++
				}
				end := n
				if j+2 < n {
					end = j + 3
				} else {
					out = stateHTMLComment
				}
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
				i = end
				continue
			}
			if i+8 < n && text[i+1:i+9] == "![CDATA[" {
				j := i + 9
				for j+2 < n && (text[j] != ']' || text[j+1] != ']' || text[j+2] != '>') {
					j++
				}
				end := n
				if j+2 < n {
					end = j + 3
				}
				spans = appendSpan(spans, n, Span{Start: i, End: end, FG: pal.String})
				i = end
				continue
			}
			if i+1 < n && (text[i+1] == '!' || text[i+1] == '?') {
				j := i + 2
				for j < n && text[j] != '>' {
					j++
				}
				if j < n {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			if brEnd, nameEnd, isClose, ok := matchHTMLTagStart(text, i); ok {
				rawKind := classifyHTMLRawTag(text[brEnd:nameEnd], isClose)
				spans = appendSpan(spans, n, Span{Start: i, End: brEnd, FG: pal.Muted})
				tagFG := pal.Keyword
				if text[brEnd] >= 'A' && text[brEnd] <= 'Z' {
					tagFG = pal.Type
				}
				spans = appendSpan(spans, n, Span{Start: brEnd, End: nameEnd, FG: tagFG})
				var closed, selfClosed bool
				spans, i, closed, selfClosed = appendHTMLTagAttrs(spans, text, nameEnd, pal)
				if !closed && !isClose {
					switch rawKind {
					case htmlRawScript:
						out = stateHTMLScriptTag
					case htmlRawStyle:
						out = stateHTMLStyleTag
					default:
						out = stateHTMLTag
					}
					break
				}
				if closed && !selfClosed && rawKind != htmlRawNone {
					pendingRaw = rawKind
					pendingSub = StateNormal
				}
				continue
			}
		}
		if ch == '{' {
			if endTpl, isComment, ok := scanHTMLTemplateBlock(text, i); ok {
				fg := pal.Accent
				italic := false
				if isComment {
					fg = pal.Comment
					italic = pal.commentItalic()
				}
				spans = appendSpan(spans, n, Span{Start: i, End: endTpl, FG: fg, Italic: italic})
				i = endTpl
				continue
			}
		}
		if ch == '@' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '&' && i+2 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '#') {
			j := i + 2
			for j < n && j < i+12 && (isFastIdentPart(text[j]) || text[j] == '#') {
				j++
			}
			if j < n && text[j] == ';' {
				spans = appendSpan(spans, n, Span{Start: i, End: j + 1, FG: pal.Number})
				i = j + 1
				continue
			}
		}
		i++
	}
	return spans, out
}

// ---------------- CSS / SCSS / Less ----------------

func cssHasBraceBeforeSemi(text string, start int) bool {
	n := len(text)
	paren := 0
	for k := start; k < n; k++ {
		c := text[k]
		if c == '/' && k+1 < n && text[k+1] == '/' {
			return false
		}
		if c == '/' && k+1 < n && text[k+1] == '*' {
			k += 2
			for k+1 < n && (text[k] != '*' || text[k+1] != '/') {
				k++
			}
			k++
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			k++
			for k < n && text[k] != q {
				if text[k] == '\\' && k+1 < n {
					k++
				}
				k++
			}
			continue
		}
		if c == '}' {
			return false
		}
		if c == '(' {
			paren++
		} else if c == ')' && paren > 0 {
			paren--
		} else if paren == 0 {
			if c == '{' {
				return true
			}
			if c == ';' {
				return false
			}
		}
	}
	return false
}

func nextCSSLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	if in == stateBlockComment {
		idx := strings.Index(text, "*/")
		if idx < 0 {
			return stateBlockComment
		}
		i = idx + 2
	}
	inSelector := cssHasBraceBeforeSemi(text, i)
	inValue := false
	var lowBuf [32]byte
	for i < n {
		ch := text[i]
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
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			return StateNormal
		}
		if ch == '{' {
			inSelector = false
			inValue = false
			i++
			continue
		}
		if ch == ';' {
			inValue = false
			i++
			continue
		}
		if ch == '}' {
			inValue = false
			i++
			inSelector = cssHasBraceBeforeSemi(text, i)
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
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == '@' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			i += 2
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
				i++
			}
			continue
		}
		if ch == '!' && i+1 < n && isFastIdentStart(text[i+1]) {
			i += 2
			for i < n && isFastIdentPart(text[i]) {
				i++
			}
			continue
		}
		if ch == '$' && i+1 < n && isFastIdentStart(text[i+1]) {
			i += 2
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
				i++
			}
			continue
		}
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !inSelector && k < n && text[k] == ':' {
				inValue = true
				i = k + 1
				continue
			}
			i = j
			continue
		}
		if ch == '#' && i+1 < n {
			if text[i+1] == '{' {
				j := i + 2
				for j < n && text[j] != '}' {
					if text[j] == '"' || text[j] == '\'' {
						q := text[j]
						j++
						for j < n && text[j] != q {
							if text[j] == '\\' && j+1 < n {
								j++
							}
							j++
						}
						if j < n {
							j++
						}
						continue
					}
					j++
				}
				if j < n {
					j++
				}
				i = j
				continue
			}
			if inValue {
				j := i + 1
				for j < n && isHexDigit(text[j]) {
					j++
				}
				if j > i+1 {
					i = j
					continue
				}
			} else if isFastIdentStart(text[i+1]) || text[i+1] == '-' {
				i += 2
				for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
					i++
				}
				continue
			}
		}
		if inSelector && ch == '&' {
			i++
			continue
		}
		if inSelector && ch == '[' {
			j := i + 1
			stoppedAtComment := false
			for j < n && text[j] != ']' {
				if text[j] == '/' && j+1 < n && (text[j+1] == '*' || text[j+1] == '/') {
					stoppedAtComment = true
					break
				}
				if text[j] == '"' || text[j] == '\'' {
					q := text[j]
					k := j + 1
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					j = k
					continue
				}
				if isFastIdentStart(text[j]) || text[j] == '-' {
					k := j + 1
					for k < n && (isFastIdentPart(text[k]) || text[k] == '-') {
						k++
					}
					j = k
					continue
				}
				j++
			}
			if !stoppedAtComment && j < n {
				j++
			}
			i = j
			continue
		}
		if inSelector && ch == '.' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			i += 2
			for i < n && (isFastIdentPart(text[i]) || text[i] == '-') {
				i++
			}
			continue
		}
		if inSelector && ch == ':' && i+1 < n {
			j := i + 1
			if j < n && text[j] == ':' {
				j++
			}
			if j < n && (isFastIdentStart(text[j]) || text[j] == '-') {
				for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
					j++
				}
				i = j
				continue
			}
		}
		if (ch >= '0' && ch <= '9') ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') ||
			(inValue && ch == '-' && i+1 < n && ((text[i+1] >= '0' && text[i+1] <= '9') || (text[i+1] == '.' && i+2 < n && text[i+2] >= '0' && text[i+2] <= '9'))) {
			j := i + 1
			for j < n && ((text[j] >= '0' && text[j] <= '9') || text[j] == '.') {
				j++
			}
			for j < n && (isFastIdentStart(text[j]) || text[j] == '%') {
				j++
			}
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			if inSelector {
				i = j
				continue
			}
			if !inValue {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n && text[k] == ':' {
					inValue = true
					i = k + 1
					continue
				}
			}
			if j < n && text[j] == '(' {
				low := lowerASCIIBytes(text[i:j], lowBuf[:])
				if bytesEqual(low, "url") {
					ws := j + 1
					for ws < n && (text[ws] == ' ' || text[ws] == '\t') {
						ws++
					}
					if ws < n && text[ws] != '"' && text[ws] != '\'' {
						k := ws
						for k < n && text[k] != ')' {
							if text[k] == '/' && k+1 < n && text[k+1] == '*' {
								break
							}
							k++
						}
						i = k
						continue
					}
				}
			}
			i = j
			continue
		}
		i++
	}
	return StateNormal
}

func highlightCSSLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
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

	inSelector := cssHasBraceBeforeSemi(text, i)
	inValue := false
	var lowBuf [32]byte

	for i < n {
		ch := text[i]
		if ch == ' ' || ch == '\t' {
			i++
			continue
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
		if ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '{' {
			inSelector = false
			inValue = false
			i++
			continue
		}
		if ch == ';' {
			inValue = false
			i++
			continue
		}
		if ch == '}' {
			inValue = false
			i++
			inSelector = cssHasBraceBeforeSemi(text, i)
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
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			continue
		}
		if ch == '@' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			i = j
			continue
		}
		if ch == '!' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
			i = j
			continue
		}
		if ch == '$' && i+1 < n && isFastIdentStart(text[i+1]) {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
			k := j
			for k < n && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if !inSelector && k < n && text[k] == ':' {
				inValue = true
				i = k + 1
				continue
			}
			i = j
			continue
		}
		if ch == '#' && i+1 < n {
			if text[i+1] == '{' {
				j := i + 2
				for j < n && text[j] != '}' {
					if text[j] == '"' || text[j] == '\'' {
						q := text[j]
						j++
						for j < n && text[j] != q {
							if text[j] == '\\' && j+1 < n {
								j++
							}
							j++
						}
						if j < n {
							j++
						}
						continue
					}
					j++
				}
				if j < n {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Accent})
				i = j
				continue
			}
			if inValue {
				j := i + 1
				for j < n && isHexDigit(text[j]) {
					j++
				}
				if j > i+1 {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
					i = j
					continue
				}
			} else if isFastIdentStart(text[i+1]) || text[i+1] == '-' {
				j := i + 2
				for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j
				continue
			}
		}
		if inSelector && ch == '&' {
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
			i++
			continue
		}
		if inSelector && ch == '[' {
			j := i + 1
			stoppedAtComment := false
			for j < n && text[j] != ']' {
				if text[j] == '/' && j+1 < n && (text[j+1] == '*' || text[j+1] == '/') {
					stoppedAtComment = true
					break
				}
				if text[j] == '"' || text[j] == '\'' {
					q := text[j]
					k := j + 1
					for k < n && text[k] != q {
						if text[k] == '\\' && k+1 < n {
							k++
						}
						k++
					}
					if k < n {
						k++
					}
					spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.String})
					j = k
					continue
				}
				if isFastIdentStart(text[j]) || text[j] == '-' {
					k := j + 1
					for k < n && (isFastIdentPart(text[k]) || text[k] == '-') {
						k++
					}
					spans = appendSpan(spans, n, Span{Start: j, End: k, FG: pal.Func})
					j = k
					continue
				}
				j++
			}
			if !stoppedAtComment && j < n {
				j++
			}
			i = j
			continue
		}
		if inSelector && ch == '.' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '-') {
			j := i + 2
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if inSelector && ch == ':' && i+1 < n {
			j := i + 1
			if j < n && text[j] == ':' {
				j++
			}
			if j < n && (isFastIdentStart(text[j]) || text[j] == '-') {
				for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
					j++
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
		}
		if (ch >= '0' && ch <= '9') ||
			(ch == '.' && i+1 < n && text[i+1] >= '0' && text[i+1] <= '9') ||
			(inValue && ch == '-' && i+1 < n && ((text[i+1] >= '0' && text[i+1] <= '9') || (text[i+1] == '.' && i+2 < n && text[i+2] >= '0' && text[i+2] <= '9'))) {
			j := i + 1
			for j < n && ((text[j] >= '0' && text[j] <= '9') || text[j] == '.') {
				j++
			}
			for j < n && (isFastIdentStart(text[j]) || text[j] == '%') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			if inSelector {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			if !inValue {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n && text[k] == ':' {
					spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
					inValue = true
					i = k + 1
					continue
				}
			}
			if j < n && text[j] == '(' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				low := lowerASCIIBytes(text[i:j], lowBuf[:])
				if bytesEqual(low, "url") {
					ws := j + 1
					for ws < n && (text[ws] == ' ' || text[ws] == '\t') {
						ws++
					}
					if ws < n && text[ws] != '"' && text[ws] != '\'' {
						k := ws
						for k < n && text[k] != ')' {
							if text[k] == '/' && k+1 < n && text[k+1] == '*' {
								break
							}
							k++
						}
						if k > ws {
							spans = appendSpan(spans, n, Span{Start: ws, End: k, FG: pal.String})
						}
						i = k
						continue
					}
				}
				i = j
				continue
			}
			word := text[i:j]
			isValKw := false
			if len(word) >= 3 && len(word) <= 16 {
				if !hasASCIIUpper(word) {
					isValKw = cssValueKeywords[word]
				} else {
					low := lowerASCIIBytes(word, lowBuf[:])
					isValKw = cssValueKeywords[string(low)]
				}
			}
			if isValKw {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}
