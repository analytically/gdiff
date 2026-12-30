package highlight

import (
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

var dockerfileInstructions = map[string]bool{
	"from": true, "run": true, "cmd": true, "label": true, "maintainer": true,
	"expose": true, "env": true, "add": true, "copy": true, "entrypoint": true,
	"volume": true, "user": true, "workdir": true, "arg": true, "onbuild": true,
	"stopsignal": true, "healthcheck": true, "shell": true,
}

func nextDockerfileLexState(text string, in LexState) LexState {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t' || text[i] == '\r') {
		i++
	}
	if i >= n {
		// Blank lines terminate Dockerfile backslash continuations.
		return StateNormal
	}
	if text[i] == '#' {
		// Comment lines inside Dockerfile backslash continuations preserve continuation state.
		return in
	}
	end := n
	for end > i && (text[end-1] == ' ' || text[end-1] == '\t' || text[end-1] == '\r') {
		end--
	}
	if end > i && text[end-1] == '\\' {
		// Count consecutive trailing backslashes (`\\` is an escaped backslash, odd count is line continuation).
		bs := 0
		for k := end - 1; k >= i && text[k] == '\\'; k-- {
			bs++
		}
		if bs&1 == 1 {
			return stateDockerCont
		}
	}
	return StateNormal
}

func highlightDockerfileLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t' || text[i] == '\r') {
		i++
	}
	if i >= n {
		return nil, StateNormal
	}
	if text[i] == '#' {
		j := i + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		k := j
		for k < n && isFastIdentStart(text[k]) {
			k++
		}
		if k > j && k < n && text[k] == '=' && (asciiEqualFold(text[j:k], "syntax") || asciiEqualFold(text[j:k], "escape") || asciiEqualFold(text[j:k], "check")) {
			spans := appendSpan(nil, n, Span{Start: i, End: k + 1, FG: pal.Keyword})
			if k+1 < n {
				spans = appendSpan(spans, n, Span{Start: k + 1, End: n, FG: pal.String})
			}
			return spans, in
		}
		return appendSpan(nil, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), in
	}

	out := nextDockerfileLexState(text, in)
	var spans []Span
	escFG := pal.Warning
	if escFG == tcell.ColorDefault || escFG == pal.String {
		escFG = pal.Type
	}
	var lowBuf [32]byte
	isFrom := false
	if in != stateDockerCont && isFastIdentStart(text[i]) {
		j := i + 1
		for j < n && isFastIdentPart(text[j]) {
			j++
		}
		low := lowerASCIIBytes(text[i:j], lowBuf[:])
		if dockerfileInstructions[string(low)] && (j == n || text[j] == ' ' || text[j] == '\t') {
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword, Bold: true})
			isFrom = bytesEqual(low, "from")
			i = j
		}
	}

	for i < n {
		ch := text[i]
		if ch == '\\' {
			rest := i + 1
			for rest < n && (text[rest] == ' ' || text[rest] == '\t' || text[rest] == '\r') {
				rest++
			}
			if rest == n {
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
				break
			}
			_, w := utf8.DecodeRuneInString(text[i+1:])
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1 + w, FG: escFG})
			i += 1 + w
			continue
		}
		if ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			spans = appendSpan(spans, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if ch == '"' {
			var end int
			spans, end = appendShellDoubleString(spans, text, i, pal)
			i = end
			continue
		}
		if ch == '\'' {
			j := i + 1
			for j < n && text[j] != '\'' {
				j++
			}
			if j < n {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.String})
			i = j
			continue
		}
		if ch == '-' && i+2 < n && text[i+1] == '-' && isFastIdentStart(text[i+2]) && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			j := i + 3
			for j < n && (isFastIdentPart(text[j]) || text[j] == '-') {
				j++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Type})
			i = j
			continue
		}
		if ch == '$' && i+1 < n {
			if endExp := scanShellDollarExpansion(text, i); endExp > i {
				spans = appendSpan(spans, n, Span{Start: i, End: endExp, FG: pal.Accent})
				i = endExp
				continue
			}
		}
		if ch >= '0' && ch <= '9' && (i == 0 || (!isFastIdentPart(text[i-1]) && text[i-1] != '.' && text[i-1] != '/')) {
			j := i + 1
			for j < n && (text[j] >= '0' && text[j] <= '9') {
				j++
			}
			if j == n || (!isFastIdentPart(text[j]) && text[j] != '.' && text[j] != '/') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Number})
				i = j
				continue
			}
		}
		if isFastIdentStart(ch) && (i == 0 || (text[i-1] != '/' && text[i-1] != '.' && text[i-1] != '-' && text[i-1] != '=')) {
			j := i + 1
			for j < n && isFastIdentPart(text[j]) {
				j++
			}
			word := text[i:j]
			if j < n && text[j] == '=' {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Func})
				i = j + 1
				continue
			}
			if isFrom && asciiEqualFold(word, "as") && (j == n || text[j] == ' ' || text[j] == '\t') {
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: pal.Keyword})
				i = j
				continue
			}
			if shKeywords[word] && (j == n || text[j] == ' ' || text[j] == '\t' || text[j] == ';') {
				fg := pal.Keyword
				if word == "true" || word == "false" {
					fg = pal.Number
				}
				spans = appendSpan(spans, n, Span{Start: i, End: j, FG: fg})
			}
			i = j
			continue
		}
		i++
	}
	return spans, out
}
