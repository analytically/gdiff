package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

func isMarkdownExt(ext string) bool {
	return ext == ".md" || ext == ".mdx" || ext == ".markdown"
}

// ResolveFenceLangFile normalizes a Markdown fenced code block info language
// (e.g. "python", "golang", "typescript", "rust", "dockerfile") to a synthetic
// filename recognized by fast_lex and Chroma fallback.
func ResolveFenceLangFile(fenceLang string) string {
	s := strings.TrimSpace(fenceLang)
	if s == "" {
		return ""
	}
	if spIdx := strings.IndexAny(s, " \t{,;"); spIdx >= 0 {
		s = s[:spIdx]
	}
	low := strings.ToLower(strings.TrimPrefix(s, "."))
	switch low {
	case "go", "golang":
		return "fence.go"
	case "rs", "rust":
		return "fence.rs"
	case "py", "python", "python3", "pyi", "starlark", "bzl":
		return "fence.py"
	case "js", "javascript", "mjs", "cjs", "node":
		return "fence.js"
	case "jsx":
		return "fence.jsx"
	case "ts", "typescript", "mts", "cts":
		return "fence.ts"
	case "tsx":
		return "fence.tsx"
	case "c", "h":
		return "fence.c"
	case "cpp", "c++", "cc", "cxx", "hpp", "hxx":
		return "fence.cpp"
	case "cuda", "cu", "cuh":
		return "fence.cu"
	case "opencl", "cl":
		return "fence.cl"
	case "metal":
		return "fence.metal"
	case "glsl", "hlsl", "wgsl", "shader":
		return "fence.glsl"
	case "sql", "postgres", "postgresql", "psql", "mysql", "sqlite", "plsql", "tsql":
		return "fence.sql"
	case "java":
		return "fence.java"
	case "kt", "kts", "kotlin":
		return "fence.kt"
	case "swift":
		return "fence.swift"
	case "zig":
		return "fence.zig"
	case "rb", "ruby":
		return "fence.rb"
	case "html", "htm", "xhtml":
		return "fence.html"
	case "xml", "svg", "xaml", "plist":
		return "fence.xml"
	case "vue":
		return "fence.vue"
	case "svelte":
		return "fence.svelte"
	case "jinja", "jinja2", "j2":
		return "fence.j2"
	case "css":
		return "fence.css"
	case "scss":
		return "fence.scss"
	case "less":
		return "fence.less"
	case "hcl", "tf", "tfvars", "terraform":
		return "fence.tf"
	case "proto", "protobuf", "proto3":
		return "fence.proto"
	case "dockerfile", "docker", "containerfile":
		return "Dockerfile"
	case "json":
		return "fence.json"
	case "jsonc", "json5", "jsonl", "ndjson":
		return "fence.jsonc"
	case "yaml", "yml":
		return "fence.yaml"
	case "toml", "ini":
		return "fence.toml"
	case "sh", "bash", "zsh", "shell", "console", "ksh", "dash", "ash", "fish":
		return "fence.sh"
	case "nix":
		return "fence.nix"
	case "asm", "s", "nasm", "x86", "arm64", "aarch64":
		return "fence.s"
	case "ptx":
		return "fence.ptx"
	case "sass":
		return "fence.sass"
	case "gitignore", "ignore", "dockerignore":
		return ".gitignore"
	case "gitattributes":
		return ".gitattributes"
	case "md", "markdown", "mdx":
		return "fence.md"
	case "ex", "exs", "elixir":
		return "fence.ex"
	case "cs", "csharp", "c#":
		return "fence.cs"
	case "makefile", "make", "mk":
		return "Makefile"
	case "graphql", "gql":
		return "fence.graphql"
	default:
		return "fence." + low
	}
}

func resolveMarkdownFenceLangID(lang string) uint32 {
	f := ResolveFenceLangFile(lang)
	if f == "" {
		return 0
	}
	ext := fastExtLower(f)
	if ext == ".go" {
		return 1
	}
	if fastL := detectFastLangPath(f, ext); fastL != langNone {
		return 1 + uint32(fastL)
	}
	return 0
}

func sanitizeMarkdownSubState(langID uint32, sub LexState) LexState {
	if langID == 0 || langID == 1+uint32(langShell) {
		return StateNormal
	}
	if uint32(sub) <= 0x1fff {
		return sub
	}
	switch sub.base() {
	case StateRustRaw:
		return rustRawStateForHashes(min(int(sub>>8), 31))
	case StateBlockComment:
		return StateBlockComment | LexState(uint32(min(int(sub>>8), 31))<<8)
	default:
		return StateNormal
	}
}

func packMarkdownFenceState(isTilde bool, fenceLen int, langID uint32, sub LexState) LexState {
	fl := uint32(min(max(fenceLen, 3), 15))
	var tildeBit uint32
	if isTilde {
		tildeBit = 1 << 8
	}
	cleanSub := uint32(sanitizeMarkdownSubState(langID, sub)) & 0x1fff
	return StateMarkdownFence | LexState(tildeBit|(fl<<9)|((langID&0x3f)<<13)|(cleanSub<<19))
}

func unpackMarkdownFenceState(st LexState) (isTilde bool, fenceLen int, langID uint32, sub LexState) {
	v := uint32(st)
	isTilde = (v & (1 << 8)) != 0
	fenceLen = int((v >> 9) & 0xf)
	if fenceLen < 3 {
		fenceLen = 3
	}
	langID = (v >> 13) & 0x3f
	sub = LexState((v >> 19) & 0x1fff)
	return isTilde, fenceLen, langID, sub
}

func matchMarkdownFenceCloser(text string, isTilde bool, minLen int) (ws, fenceEnd int, ok bool) {
	n := len(text)
	for ws < n && text[ws] == ' ' {
		ws++
	}
	if ws > 3 || ws >= n {
		return 0, 0, false
	}
	want := byte('`')
	if isTilde {
		want = '~'
	}
	if text[ws] != want {
		return 0, 0, false
	}
	j := ws
	for j < n && text[j] == want {
		j++
	}
	if j-ws < minLen {
		return 0, 0, false
	}
	fenceEnd = j
	for j < n {
		if text[j] != ' ' && text[j] != '\t' && text[j] != '\r' {
			return 0, 0, false
		}
		j++
	}
	return ws, fenceEnd, true
}

func matchMarkdownFenceOpener(text string) (ws, fenceEnd, langStart, langEnd int, isTilde bool, ok bool) {
	n := len(text)
	for ws < n && text[ws] == ' ' {
		ws++
	}
	if ws > 3 || ws+2 >= n {
		return 0, 0, 0, 0, false, false
	}
	fc := text[ws]
	if (fc != '`' && fc != '~') || text[ws+1] != fc || text[ws+2] != fc {
		return 0, 0, 0, 0, false, false
	}
	j := ws + 3
	for j < n && text[j] == fc {
		j++
	}
	fenceEnd = j
	if fc == '`' {
		for k := fenceEnd; k < n; k++ {
			if text[k] == '`' {
				return 0, 0, 0, 0, false, false
			}
		}
	}
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	langStart = j
	for j < n && (isFastIdentPart(text[j]) || text[j] == '+' || text[j] == '-' || text[j] == '#' || text[j] == '.') {
		j++
	}
	langEnd = j
	return ws, fenceEnd, langStart, langEnd, fc == '~', true
}

func nextMarkdownFenceSubState(langID uint32, text string, subIn LexState) LexState {
	if langID == 0 {
		return StateNormal
	}
	if langID == 1 {
		return nextGoLexState(text, subIn)
	}
	fastL := fastLang(langID - 1)
	switch fastL {
	case langHTML:
		return nextHTMLLexState(text, subIn)
	case langC:
		return nextCLexState(text, subIn)
	case langRust:
		return nextRustLexState(text, subIn)
	case langJS:
		return nextJSLexState(text, subIn)
	case langPy:
		return nextPyLexState(text, subIn)
	case langSQL:
		return nextSQLLexState(text, subIn)
	case langJava, langSwift, langKotlin, langZig:
		return nextJVMOrSwiftLexState(fastL, text, subIn)
	case langHCL:
		return nextHCLLexState(text, subIn)
	case langCSS:
		return nextCSSLexState(text, subIn)
	case langProto:
		return nextProtoLexState(text, subIn)
	case langJSON:
		return nextJSONLexState(text, subIn)
	case langTOML:
		return nextTOMLLexState(text, subIn)
	case langNix:
		return nextNixLexState(text, subIn)
	case langDockerfile:
		return nextDockerfileLexState(text, subIn)
	case langAsm:
		return nextAsmLexState(text, subIn)
	case langPTX:
		return nextPTXLexState(text, subIn)
	default:
		return StateNormal
	}
}

func nextMarkdownLexState(text string, in LexState) LexState {
	if len(text) == 0 {
		return emptyLineLexState(in)
	}
	if in.base() == StateMarkdownFence {
		isTilde, fenceLen, langID, subIn := unpackMarkdownFenceState(in)
		if _, _, ok := matchMarkdownFenceCloser(text, isTilde, fenceLen); ok {
			return StateNormal
		}
		subOut := nextMarkdownFenceSubState(langID, text, subIn)
		return packMarkdownFenceState(isTilde, fenceLen, langID, subOut)
	}
	if ws, fenceEnd, langStart, langEnd, isTilde, ok := matchMarkdownFenceOpener(text); ok {
		langID := resolveMarkdownFenceLangID(text[langStart:langEnd])
		return packMarkdownFenceState(isTilde, fenceEnd-ws, langID, StateNormal)
	}
	return StateNormal
}

func highlightMarkdownLine(text string, pal Palette) []Span {
	spans, _ := highlightMarkdownLineState(text, pal, StateNormal)
	return spans
}

func highlightMarkdownLineState(text string, pal Palette, in LexState) ([]Span, LexState) {
	n := len(text)
	if n == 0 {
		return nil, emptyLineLexState(in)
	}
	if in.base() == StateMarkdownFence {
		isTilde, fenceLen, langID, subIn := unpackMarkdownFenceState(in)
		if ws, fenceEnd, ok := matchMarkdownFenceCloser(text, isTilde, fenceLen); ok {
			return appendSpan(nil, n, Span{Start: ws, End: fenceEnd, FG: pal.Muted}), StateNormal
		}
		if langID == 0 {
			return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Type}), in
		}
		var spans []Span
		var subOut LexState
		if langID == 1 {
			spans, subOut = enhanceGoLineState(text, nil, pal, subIn)
		} else {
			spans, subOut = highlightFastLineState(fastLang(langID-1), text, pal, subIn)
		}
		return spans, packMarkdownFenceState(isTilde, fenceLen, langID, subOut)
	}

	// Leading horizontal whitespace (CommonMark block starters allow at most 3 leading spaces, no tabs).
	ws := 0
	hasLeadingTab := false
	for ws < n && (text[ws] == ' ' || text[ws] == '\t') {
		if text[ws] == '\t' {
			hasLeadingTab = true
		}
		ws++
	}
	if ws >= n {
		return nil, StateNormal
	}
	canStartBlock := !hasLeadingTab && ws <= 3

	// 1. Horizontal rule: 3+ matching '-', '*', or '_' with only optional whitespace.
	if canStartBlock {
		if c := text[ws]; c == '-' || c == '*' || c == '_' {
			count := 0
			hrOK := true
			for j := ws; j < n; j++ {
				b := text[j]
				if b == c {
					count++
				} else if b != ' ' && b != '\t' {
					hrOK = false
					break
				}
			}
			if hrOK && count >= 3 {
				return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Muted}), StateNormal
			}
		}
	}

	// 2. Fenced code block delimiter (```go, ```mermaid, ~~~, etc.).
	if ws2, fenceEnd, langStart, langEnd, isTilde, ok := matchMarkdownFenceOpener(text); ok {
		spans := appendSpan(nil, n, Span{Start: ws2, End: fenceEnd, FG: pal.Muted})
		var langID uint32
		if langEnd > langStart {
			langStr := text[langStart:langEnd]
			langID = resolveMarkdownFenceLangID(langStr)
			fg := pal.Type
			if asciiEqualFold(langStr, "mermaid") {
				fg = pal.Keyword
			}
			spans = appendSpan(spans, n, Span{Start: langStart, End: langEnd, FG: fg, Bold: true})
		}
		if langEnd < n {
			spans = appendSpan(spans, n, Span{Start: langEnd, End: n, FG: pal.Muted})
		}
		return spans, packMarkdownFenceState(isTilde, fenceEnd-ws2, langID, StateNormal)
	}

	// 3. ATX headings (# .. ###### followed by whitespace).
	if canStartBlock && text[ws] == '#' {
		j := ws + 1
		for j < n && text[j] == '#' && j-ws <= 6 {
			j++
		}
		hashes := j - ws
		if hashes <= 6 && j < n && (text[j] == ' ' || text[j] == '\t') {
			var fg tcell.Color
			switch hashes {
			case 1:
				fg = pal.Keyword
			case 2:
				fg = pal.Accent
			case 3:
				fg = pal.Type
			default:
				fg = pal.Func
			}
			spans := appendSpan(nil, n, Span{Start: ws, End: j, FG: fg, Bold: true})
			spans = appendSpan(spans, n, Span{Start: j, End: n, FG: fg, Bold: true})
			return spans, StateNormal
		}
	}

	// 4. GitHub-style alert callouts (> [!NOTE], > [!WARNING], ...) and blockquotes (> ...).
	if canStartBlock && text[ws] == '>' {
		j := ws + 1
		for j < n && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		if j+4 < n && text[j] == '[' && text[j+1] == '!' {
			closeIdx := strings.IndexByte(text[j+2:], ']')
			if closeIdx > 0 {
				kind := text[j+2 : j+2+closeIdx]
				badgeFG, isAlert := markdownAlertColor(kind, pal)
				if isAlert {
					badgeEnd := j + 2 + closeIdx + 1
					spans := appendSpan(nil, n, Span{Start: 0, End: j, FG: pal.Muted})
					spans = appendSpan(spans, n, Span{Start: j, End: badgeEnd, FG: badgeFG, Bold: true})
					if badgeEnd < n {
						spans = highlightMarkdownInlineInto(spans, text, badgeEnd, n, pal, pal.FG, false, true, 0)
					}
					return spans, StateNormal
				}
			}
		}
		spans := appendSpan(nil, n, Span{Start: ws, End: ws + 1, FG: pal.Accent, Bold: true})
		return highlightMarkdownInlineInto(spans, text, ws+1, n, pal, pal.Muted, false, true, 0), StateNormal
	}

	// 5. List item (-, *, +, or 1. / 1)) with optional task checkbox ([ ], [x], [X]).
	if markerEnd, afterMarkerWS, ok := matchMarkdownListMarker(text, ws); ok {
		spans := appendSpan(nil, n, Span{Start: ws, End: markerEnd, FG: pal.Warning, Bold: true})
		contentStart := afterMarkerWS
		if contentStart+3 <= n && text[contentStart] == '[' &&
			(text[contentStart+1] == ' ' || text[contentStart+1] == 'x' || text[contentStart+1] == 'X') &&
			text[contentStart+2] == ']' && (contentStart+3 == n || text[contentStart+3] == ' ' || text[contentStart+3] == '\t') {
			boxEnd := contentStart + 3
			for boxEnd < n && (text[boxEnd] == ' ' || text[boxEnd] == '\t') {
				boxEnd++
			}
			bfg := pal.Muted
			if text[contentStart+1] != ' ' {
				bfg = pal.String
			}
			spans = appendSpan(spans, n, Span{Start: contentStart, End: boxEnd, FG: bfg, Bold: true})
			contentStart = boxEnd
		}
		return highlightMarkdownInlineInto(spans, text, contentStart, n, pal, pal.FG, false, false, 0), StateNormal
	}

	// 6. Table rows (lines starting with pipe delimiter after optional whitespace).
	if text[ws] == '|' {
		var spans []Span
		segStart := 0
		for i := 0; i < n; i++ {
			if text[i] == '\\' && i+1 < n {
				i++
				continue
			}
			if text[i] == '|' {
				if i > segStart {
					spans = appendMarkdownTableCell(spans, text, segStart, i, pal)
				}
				spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Muted})
				segStart = i + 1
			}
		}
		if segStart < n {
			spans = appendMarkdownTableCell(spans, text, segStart, n, pal)
		}
		return spans, StateNormal
	}

	return highlightMarkdownInlineInto(nil, text, 0, n, pal, pal.FG, false, false, 0), StateNormal
}

func markdownAlertColor(kind string, pal Palette) (tcell.Color, bool) {
	switch kind {
	case "NOTE":
		return pal.Accent, true
	case "TIP":
		return pal.String, true
	case "IMPORTANT":
		return pal.Keyword, true
	case "WARNING":
		return pal.Warning, true
	case "CAUTION":
		return pal.Error, true
	default:
		return 0, false
	}
}

func matchMarkdownListMarker(text string, ws int) (markerEnd, afterWS int, ok bool) {
	n := len(text)
	j := ws
	ch := text[j]
	if ch == '-' || ch == '*' || ch == '+' {
		j++
	} else if ch >= '0' && ch <= '9' {
		for j < n && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j >= n || (text[j] != '.' && text[j] != ')') {
			return 0, 0, false
		}
		j++
	} else {
		return 0, 0, false
	}
	if j >= n || (text[j] != ' ' && text[j] != '\t') {
		return 0, 0, false
	}
	markerEnd = j
	for j < n && (text[j] == ' ' || text[j] == '\t') {
		j++
	}
	return markerEnd, j, true
}

func appendMarkdownTableCell(spans []Span, text string, start, end int, pal Palette) []Span {
	a, b := start, end
	for a < b && (text[a] == ' ' || text[a] == '\t') {
		a++
	}
	for b > a && (text[b-1] == ' ' || text[b-1] == '\t') {
		b--
	}
	if b-a >= 3 {
		k := a
		if text[k] == ':' {
			k++
		}
		dashes := 0
		for k < b && text[k] == '-' {
			dashes++
			k++
		}
		if dashes >= 3 && (k == b || (k+1 == b && text[k] == ':')) {
			n := len(text)
			dStart := a
			if text[a] == ':' {
				spans = appendSpan(spans, n, Span{Start: a, End: a + 1, FG: pal.Accent, Bold: true})
				dStart++
			}
			dEnd := b
			if text[b-1] == ':' {
				dEnd--
			}
			spans = appendSpan(spans, n, Span{Start: dStart, End: dEnd, FG: pal.Muted})
			if text[b-1] == ':' {
				spans = appendSpan(spans, n, Span{Start: b - 1, End: b, FG: pal.Accent, Bold: true})
			}
			return spans
		}
	}
	return highlightMarkdownInlineInto(spans, text, start, end, pal, pal.FG, false, false, 0)
}

func scanMarkdownCodeSpan(text string, i, end int) (tokEnd int, ok bool) {
	ticks := 1
	for i+ticks < end && text[i+ticks] == '`' {
		ticks++
	}
	for j := i + ticks; j+ticks <= end; {
		if text[j] != '`' {
			j++
			continue
		}
		run := 1
		for j+run < end && text[j+run] == '`' {
			run++
		}
		if run == ticks {
			return j + ticks, true
		}
		j += run
	}
	return i + ticks, false
}

// findMarkdownEmphasisClose finds a closing 1- or 2-char delimiter (`*`, `_`, `~`) while skipping
// backslash escapes and inline backtick code spans, and not matching `**` when searching for single `*`.
func findMarkdownEmphasisClose(text string, openIdx, end int, delim byte, count int) int {
	j := openIdx + count
	for j+count <= end {
		c := text[j]
		if c == '\\' && j+1 < end {
			j += 2
			continue
		}
		if c == '`' {
			nextIdx, _ := scanMarkdownCodeSpan(text, j, end)
			j = nextIdx
			continue
		}
		if c == delim {
			run := 1
			for j+run < end && text[j+run] == delim {
				run++
			}
			if count == 2 && run >= 2 && j > openIdx+2 {
				closeAt := j + (run - 2)
				if delim == '_' && closeAt+2 < end && isFastIdentPart(text[closeAt+2]) {
					j += run
					continue
				}
				return closeAt
			}
			if count == 1 && run == 1 && j > openIdx+1 && text[j-1] != ' ' {
				if delim == '_' && j+1 < end && isFastIdentPart(text[j+1]) {
					j++
					continue
				}
				return j
			}
			j += run
			continue
		}
		j++
	}
	return -1
}

// scanMarkdownLink scans `[label](url)` or `![alt](url)` with balanced `[...]` and `(...)`.
func scanMarkdownLink(text string, brOpen, end int) (labelEnd, urlStart, tokEnd int, ok bool) {
	depth := 1
	j := brOpen + 1
	for j < end && depth > 0 {
		c := text[j]
		if c == '\\' && j+1 < end {
			j += 2
			continue
		}
		if c == '`' {
			nextIdx, _ := scanMarkdownCodeSpan(text, j, end)
			j = nextIdx
			continue
		}
		if c == '[' {
			depth++
		} else if c == ']' {
			depth--
			if depth == 0 {
				break
			}
		}
		j++
	}
	if depth != 0 || j+2 >= end || text[j+1] != '(' {
		return 0, 0, 0, false
	}
	labelEnd = j
	urlStart = j + 2
	pDepth := 1
	k := urlStart
	for k < end && pDepth > 0 {
		c := text[k]
		if c == '\\' && k+1 < end {
			k += 2
			continue
		}
		if c == '(' {
			pDepth++
		} else if c == ')' {
			pDepth--
			if pDepth == 0 {
				break
			}
		}
		k++
	}
	if pDepth != 0 || k == urlStart {
		return 0, 0, 0, false
	}
	return labelEnd, urlStart, k + 1, true
}

func precomputeMarkdownBracketMatches(text string, start, end int) map[int]int {
	var stack []int
	var matches map[int]int
	for j := start; j < end; {
		c := text[j]
		if c == '\\' && j+1 < end {
			j += 2
			continue
		}
		if c == '`' {
			nextIdx, _ := scanMarkdownCodeSpan(text, j, end)
			j = nextIdx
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

func scanMarkdownLinkURL(text string, labelEnd, end int) (mid, urlStart, tokEnd int, ok bool) {
	if labelEnd+2 >= end || text[labelEnd+1] != '(' {
		return 0, 0, 0, false
	}
	urlStart = labelEnd + 2
	pDepth := 1
	k := urlStart
	for k < end && pDepth > 0 {
		c := text[k]
		if c == '\\' && k+1 < end {
			k += 2
			continue
		}
		if c == '(' {
			pDepth++
		} else if c == ')' {
			pDepth--
			if pDepth == 0 {
				break
			}
		}
		k++
	}
	if pDepth != 0 || k == urlStart {
		return 0, 0, 0, false
	}
	return labelEnd, urlStart, k + 1, true
}

func highlightMarkdownInlineInto(spans []Span, text string, start, end int, pal Palette, baseFG tcell.Color, baseBold, baseItalic bool, depth int) []Span {
	if start >= end {
		return spans
	}
	n := len(text)
	emitBase := baseBold || baseItalic || baseFG != pal.FG
	plainStart := start
	flushPlain := func(to int) {
		if emitBase && to > plainStart {
			spans = appendSpan(spans, n, Span{Start: plainStart, End: to, FG: baseFG, Bold: baseBold, Italic: baseItalic})
		}
	}

	const (
		noCloseTilde2 uint8 = 1 << iota
		noCloseStar2
		noCloseUnder2
		noCloseStar1
		noCloseUnder1
	)
	var noCloseMask uint8
	noLinkBracket := false
	noLinkParen := false
	noAutoGT := false
	failedLinks := 0
	var bracketMap map[int]int
	bracketMapBuilt := false

	for i := start; i < end; {
		b := text[i]
		if b == '\\' && i+1 < end {
			i += 2
			continue
		}
		// Inline code: `...` or ``...``
		if b == '`' {
			tokEnd, ok := scanMarkdownCodeSpan(text, i, end)
			if ok {
				flushPlain(i)
				spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: pal.Number, Bold: baseBold, Italic: baseItalic})
				i = tokEnd
				plainStart = i
				continue
			}
			i = tokEnd
			continue
		}
		// GFM Strikethrough: ~~...~~
		if b == '~' && i+1 < end && text[i+1] == '~' && noCloseMask&noCloseTilde2 == 0 {
			if closePos := findMarkdownEmphasisClose(text, i, end, '~', 2); closePos >= 0 {
				flushPlain(i)
				tokEnd := closePos + 2
				if depth < 4 {
					spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
					spans = highlightMarkdownInlineInto(spans, text, i+2, closePos, pal, pal.Muted, baseBold, baseItalic, depth+1)
					spans = appendSpan(spans, n, Span{Start: closePos, End: tokEnd, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
				} else {
					spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
				}
				i = tokEnd
				plainStart = i
				continue
			}
			noCloseMask |= noCloseTilde2
		}
		// Bold: **...** or word-bounded __...__
		if (b == '*' || (b == '_' && (i == 0 || !isFastIdentPart(text[i-1])))) && i+1 < end && text[i+1] == b {
			bit := noCloseStar2
			if b == '_' {
				bit = noCloseUnder2
			}
			if noCloseMask&bit == 0 {
				if closePos := findMarkdownEmphasisClose(text, i, end, b, 2); closePos >= 0 {
					flushPlain(i)
					tokEnd := closePos + 2
					if depth < 4 && strings.ContainsAny(text[i+2:closePos], "`*[~_<") {
						var probe []Span
						probe = highlightMarkdownInlineInto(probe, text, i+2, closePos, pal, pal.Number, true, baseItalic, depth+1)
						if len(probe) > 1 || (len(probe) == 1 && (probe[0].Start != i+2 || probe[0].End != closePos || probe[0].FG != pal.Number || probe[0].Italic != baseItalic || probe[0].Underline)) {
							spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Number, Bold: true, Italic: baseItalic})
							for _, sp := range probe {
								spans = appendSpan(spans, n, sp)
							}
							spans = appendSpan(spans, n, Span{Start: closePos, End: tokEnd, FG: pal.Number, Bold: true, Italic: baseItalic})
							i = tokEnd
							plainStart = i
							continue
						}
					}
					spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: pal.Number, Bold: true, Italic: baseItalic})
					i = tokEnd
					plainStart = i
					continue
				}
				noCloseMask |= bit
			}
		}
		// Italic: *...* or word-bounded _..._
		if (b == '*' || (b == '_' && (i == 0 || !isFastIdentPart(text[i-1])))) && i+1 < end && text[i+1] != ' ' && text[i+1] != b {
			bit := noCloseStar1
			if b == '_' {
				bit = noCloseUnder1
			}
			if noCloseMask&bit == 0 {
				if closePos := findMarkdownEmphasisClose(text, i, end, b, 1); closePos >= 0 {
					flushPlain(i)
					tokEnd := closePos + 1
					if depth < 4 && strings.ContainsAny(text[i+1:closePos], "`*[~_<") {
						spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: baseFG, Bold: baseBold, Italic: true})
						spans = highlightMarkdownInlineInto(spans, text, i+1, closePos, pal, baseFG, baseBold, true, depth+1)
						spans = appendSpan(spans, n, Span{Start: closePos, End: tokEnd, FG: baseFG, Bold: baseBold, Italic: true})
					} else {
						spans = appendSpan(spans, n, Span{Start: i, End: tokEnd, FG: baseFG, Bold: baseBold, Italic: true})
					}
					i = tokEnd
					plainStart = i
					continue
				}
				noCloseMask |= bit
			}
		}
		// Image ![alt](url) or Link [label](url) with balanced brackets and URL parens.
		if !noLinkBracket && !noLinkParen && ((b == '!' && i+1 < end && text[i+1] == '[') || b == '[') {
			brOpen := i
			if b == '!' {
				brOpen++
			}
			if brOpen+3 < end {
				var mid, urlStart, tokEnd int
				var ok bool
				if bracketMapBuilt {
					if closeBr, exists := bracketMap[brOpen]; exists {
						mid, urlStart, tokEnd, ok = scanMarkdownLinkURL(text, closeBr, end)
					}
				} else {
					mid, urlStart, tokEnd, ok = scanMarkdownLink(text, brOpen, end)
					if !ok {
						if strings.IndexByte(text[brOpen+1:end], ']') < 0 {
							noLinkBracket = true
						} else if strings.IndexByte(text[brOpen+2:end], ')') < 0 {
							noLinkParen = true
						} else {
							failedLinks++
							if failedLinks >= 4 {
								bracketMap = precomputeMarkdownBracketMatches(text, brOpen, end)
								bracketMapBuilt = true
							}
						}
					}
				}
				if ok && (b == '!' || mid > brOpen+1) {
					flushPlain(i)
					if b == '!' {
						spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword, Bold: true})
					}
					if mid > brOpen+1 {
						spans = appendSpan(spans, n, Span{Start: brOpen + 1, End: mid, FG: pal.Accent, Bold: baseBold, Italic: baseItalic, Underline: true})
					}
					spans = appendSpan(spans, n, Span{Start: urlStart, End: tokEnd - 1, FG: pal.Muted, Bold: baseBold, Italic: baseItalic})
					i = tokEnd
					plainStart = i
					continue
				}
			}
		}
		// Autolink: <https://...> or <http://...> or <mailto:...>
		if !noAutoGT && b == '<' && i+8 < end {
			rest := text[i+1 : end]
			if strings.HasPrefix(rest, "https://") || strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "mailto:") {
				gt := strings.IndexByte(rest, '>')
				if gt < 0 {
					noAutoGT = true
				} else if gt > 0 && !strings.ContainsAny(rest[:gt], " \t") {
					flushPlain(i)
					tokEnd := i + 1 + gt + 1
					spans = appendSpan(spans, n, Span{Start: i + 1, End: tokEnd - 1, FG: pal.Accent, Bold: baseBold, Italic: baseItalic, Underline: true})
					i = tokEnd
					plainStart = i
					continue
				}
			}
		}
		i++
	}
	flushPlain(end)
	return spans
}
