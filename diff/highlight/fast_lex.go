package highlight

import "unicode"

type fastLang uint8

const (
	langNone fastLang = iota
	langJS
	langJSON
	langYAML
	langTOML
	langShell
	langNix
	langPy
	langRust
	langC
	langAsm
	langPTX
	langIgnore
	langSQL
	langJava
	langSwift
	langKotlin
	langRuby
	langHTML
	langCSS
	langHCL
	langProto
	langDockerfile
	langZig
)

func detectFastLang(ext string) fastLang {
	switch ext {
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
		return langJS
	case ".json", ".jsonc", ".ndjson", ".swift-format", ".swcrc", ".prettierrc":
		return langJSON
	case ".yaml", ".yml", ".clang-format", ".clang-tidy", ".cmake-format", ".sublime-syntax":
		return langYAML
	case ".toml":
		return langTOML
	case ".sh", ".bash", ".zsh", ".envrc":
		return langShell
	case ".nix":
		return langNix
	case ".py", ".pyi":
		return langPy
	case ".rs":
		return langRust
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx",
		".mm", ".cu", ".cuh", ".cl", ".metal", ".glsl", ".vert", ".frag", ".comp":
		return langC
	case ".s", ".asm", ".nasm":
		return langAsm
	case ".ptx", ".sass":
		return langPTX
	case ".gitignore", ".ignore", ".gitattributes", ".dockerignore", ".eslintignore", ".prettierignore", ".styluaignore", ".hgignore", ".licenseignore", ".unacceptablelanguageignore", ".bazelignore":
		return langIgnore
	case ".sql":
		return langSQL
	case ".java":
		return langJava
	case ".swift":
		return langSwift
	case ".kt", ".kts":
		return langKotlin
	case ".rb", ".ru", ".rake", ".gemspec":
		return langRuby
	case ".html", ".htm", ".xml", ".svg", ".xhtml", ".vue", ".svelte",
		".props", ".targets", ".xaml", ".slnx", ".wxs", ".cshtml", ".jinja2", ".j2":
		return langHTML
	case ".css", ".scss", ".less":
		return langCSS
	case ".tf", ".tfvars", ".hcl":
		return langHCL
	case ".proto":
		return langProto
	case ".dockerfile", ".containerfile":
		return langDockerfile
	case ".zig":
		return langZig
	default:
		return langNone
	}
}

func detectFastLangPath(filePath, ext string) fastLang {
	if l := detectFastLang(ext); l != langNone {
		return l
	}
	base := fastBaseName(filePath)
	if asciiEqualFold(base, "Dockerfile") || asciiEqualFold(base, "Containerfile") ||
		asciiHasPrefixFold(base, "Dockerfile.") || asciiHasPrefixFold(base, "Containerfile.") {
		return langDockerfile
	}
	return langNone
}

func fastLangCacheKey(ext string, lang fastLang) string {
	if lang == langDockerfile || ext == "" {
		return ":dockerfile"
	}
	return ext
}

func fastLangHasBlockComment(lang fastLang) bool {
	switch lang {
	case langC, langJS, langRust, langSQL, langJava, langSwift, langKotlin, langCSS, langHCL, langProto:
		return true
	default:
		return false
	}
}

func fastLangHasTripleQuote(lang fastLang) bool {
	switch lang {
	case langPy, langJava, langSwift, langKotlin:
		return true
	default:
		return false
	}
}

var (
	jsKeywords = map[string]bool{
		"async": true, "await": true, "break": true, "case": true, "catch": true,
		"class": true, "const": true, "continue": true, "default": true, "delete": true,
		"do": true, "else": true, "enum": true, "export": true, "extends": true,
		"false": true, "finally": true, "for": true, "from": true, "function": true,
		"if": true, "implements": true, "import": true, "in": true, "instanceof": true,
		"interface": true, "let": true, "new": true, "null": true, "of": true,
		"private": true, "protected": true, "public": true, "readonly": true, "return": true,
		"static": true, "super": true, "switch": true, "this": true, "throw": true,
		"true": true, "try": true, "type": true, "typeof": true, "undefined": true,
		"var": true, "void": true, "while": true, "yield": true, "as": true, "satisfies": true,
	}
	pyKeywords = map[string]bool{
		"False": true, "None": true, "True": true, "and": true, "as": true,
		"assert": true, "async": true, "await": true, "break": true, "class": true,
		"continue": true, "def": true, "del": true, "elif": true, "else": true,
		"except": true, "finally": true, "for": true, "from": true, "global": true,
		"if": true, "import": true, "in": true, "is": true, "lambda": true,
		"match": true, "nonlocal": true, "not": true, "or": true, "pass": true,
		"raise": true, "return": true, "self": true, "try": true, "while": true,
		"with": true, "yield": true,
	}
	rustKeywords = map[string]bool{
		"as": true, "async": true, "await": true, "break": true, "const": true,
		"continue": true, "crate": true, "dyn": true, "else": true, "enum": true,
		"extern": true, "false": true, "fn": true, "for": true, "if": true,
		"impl": true, "in": true, "let": true, "loop": true, "match": true,
		"mod": true, "move": true, "mut": true, "pub": true, "ref": true,
		"return": true, "self": true, "Self": true, "static": true, "struct": true,
		"super": true, "trait": true, "true": true, "type": true, "unsafe": true,
		"use": true, "where": true, "while": true,
	}
	nixKeywords = map[string]bool{
		"assert": true, "builtins": true, "else": true, "false": true, "if": true,
		"import": true, "in": true, "inherit": true, "let": true, "null": true,
		"or": true, "rec": true, "then": true, "true": true, "with": true,
	}
	shKeywords = map[string]bool{
		"case": true, "do": true, "done": true, "elif": true, "else": true,
		"esac": true, "export": true, "false": true, "fi": true, "for": true,
		"function": true, "if": true, "in": true, "local": true, "readonly": true,
		"return": true, "set": true, "then": true, "true": true, "unset": true,
		"while": true,
	}
	dataKeywords = map[string]bool{
		"true": true, "false": true, "null": true, "yes": true, "no": true,
	}
	tsTypes = map[string]bool{
		"string": true, "number": true, "boolean": true, "any": true,
		"unknown": true, "never": true, "object": true, "symbol": true, "bigint": true,
	}
)

func highlightFastLine(lang fastLang, text string, pal Palette) []Span {
	spans, _ := highlightFastLineState(lang, text, pal, StateNormal)
	return spans
}

func highlightFastLineState(lang fastLang, text string, pal Palette, in LexState) ([]Span, LexState) {
	if len(text) == 0 {
		return nil, in
	}
	if lang == langC {
		return highlightCLineState(text, pal, in)
	}
	if lang == langAsm {
		return highlightAsmLine(text, pal), StateNormal
	}
	if lang == langPTX {
		return highlightPTXLine(text, pal), StateNormal
	}
	if lang == langIgnore {
		return highlightIgnoreLine(text, pal), StateNormal
	}
	switch lang {
	case langSQL, langJava, langSwift, langKotlin, langRuby, langHTML, langCSS, langHCL, langProto, langDockerfile, langZig:
		return highlightExtraFastLineState(lang, text, pal, in)
	}
	var spans []Span
	startIdx := 0
	out := StateNormal
	slashComment := lang == langJS || lang == langJSON || lang == langRust
	if in == StateBlockComment && (lang == langJS || lang == langRust) {
		j := 0
		for j+1 < len(text) && (text[j] != '*' || text[j+1] != '/') {
			j++
		}
		if j+1 >= len(text) {
			return appendSpan(spans, len(text), Span{Start: 0, End: len(text), FG: pal.Comment, Italic: pal.commentItalic()}), StateBlockComment
		}
		end := j + 2
		spans = appendSpan(spans, len(text), Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
		startIdx = end
	} else if lang == langPy && (in == StatePyTripleDouble || in == StatePyTripleSingle) {
		q := byte('"')
		if in == StatePyTripleSingle {
			q = '\''
		}
		end, closed := scanPyTripleQuote(text, 0, q)
		spans = appendSpan(spans, len(text), Span{Start: 0, End: end, FG: pal.String})
		if !closed {
			return spans, in
		}
		startIdx = end
	}
	// TOML section or [[array-of-tables]] header styling (continuing to scan trailing comments).
	if in == StateNormal && lang == langTOML {
		trim := 0
		for trim < len(text) && (text[trim] == ' ' || text[trim] == '\t') {
			trim++
		}
		if trim < len(text) && text[trim] == '[' {
			isDouble := trim+1 < len(text) && text[trim+1] == '['
			end := trim + 1
			if isDouble {
				end++
			}
			for end < len(text) && text[end] != ']' {
				end++
			}
			if end < len(text) {
				end++
				if isDouble && end < len(text) && text[end] == ']' {
					end++
				}
				spans = appendSpan(spans, len(text), Span{Start: trim, End: end, FG: pal.Type, Bold: true})
				startIdx = end
			}
		}
	}

	hashComment := lang == langYAML || lang == langTOML || lang == langShell || lang == langNix || lang == langPy
	allowBacktick := lang == langJS || lang == langShell
	kw := fastKeywordSet(lang)

	n := len(text)
	for i := startIdx; i < n; {
		ch := text[i]
		// Line comments.
		if slashComment && ch == '/' && i+1 < n && text[i+1] == '/' {
			spans = appendSpan(spans, len(text), Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		if slashComment && ch == '/' && i+1 < n && text[i+1] == '*' {
			j := i + 2
			for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
				j++
			}
			end := n
			if j+1 < n {
				end = j + 2
			} else if lang == langJS || lang == langRust {
				out = StateBlockComment
			}
			spans = appendSpan(spans, len(text), Span{Start: i, End: end, FG: pal.Comment, Italic: pal.commentItalic()})
			i = end
			continue
		}
		if hashComment && ch == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || lang == langYAML || lang == langTOML) {
			spans = appendSpan(spans, len(text), Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
			break
		}
		// Rust lifetimes ('a, 'static) vs character literals ('x', '\n').
		if lang == langRust && ch == '\'' {
			if endChar, ok := scanRustCharLiteral(text, i); ok {
				spans = appendSpan(spans, len(text), Span{Start: i, End: endChar, FG: pal.String})
				i = endChar
				continue
			}
			if i+1 < n && isFastIdentStart(text[i+1]) {
				j := i + 2
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
				spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			i++
			continue
		}
		// Nix multiline ''...'' strings (lone ' is part of primed identifiers like x').
		if lang == langNix && ch == '\'' {
			if i+1 < n && text[i+1] == '\'' {
				j := i + 2
				for j+1 < n && (text[j] != '\'' || text[j+1] != '\'') {
					j++
				}
				end := n
				if j+1 < n {
					end = j + 2
				}
				spans = appendSpan(spans, len(text), Span{Start: i, End: end, FG: pal.String})
				i = end
				continue
			}
			i++
			continue
		}
		// Python triple-quoted multiline strings ("""...""" / '''...''').
		if lang == langPy && (ch == '"' || ch == '\'') && i+2 < n && text[i+1] == ch && text[i+2] == ch {
			end, closed := scanPyTripleQuote(text, i+3, ch)
			spans = appendSpan(spans, len(text), Span{Start: i, End: end, FG: pal.String})
			if !closed {
				if ch == '"' {
					out = StatePyTripleDouble
				} else {
					out = StatePyTripleSingle
				}
				break
			}
			i = end
			continue
		}
		// Strings: double, single, or backtick.
		if ch == '"' || ch == '\'' || (allowBacktick && ch == '`') {
			quote := ch
			noBackslashEscape := quote == '`' || (quote == '\'' && (lang == langShell || lang == langTOML || lang == langYAML))
			j := i + 1
			for j < n {
				if text[j] == '\\' && !noBackslashEscape {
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
			fg := pal.String
			if lang == langJSON {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n && text[k] == ':' {
					fg = pal.Func
				}
			}
			spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: fg})
			i = j
			continue
		}
		// Numbers.
		if ch >= '0' && ch <= '9' && (i == 0 || !isFastIdentPart(text[i-1])) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || text[j] == '.') {
				j++
			}
			spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: pal.Number})
			i = j
			continue
		}
		// Identifiers / keywords / keys / types / function calls.
		if isFastIdentStart(ch) {
			j := i + 1
			for j < n && (isFastIdentPart(text[j]) || (lang == langYAML || lang == langTOML || lang == langNix) && text[j] == '-' || lang == langNix && text[j] == '\'') {
				j++
			}
			word := text[i:j]
			if (lang == langYAML || lang == langTOML || lang == langNix) && j < n {
				k := j
				for k < n && (text[k] == ' ' || text[k] == '\t') {
					k++
				}
				if k < n {
					isAttrAssign := (lang == langTOML && text[k] == '=') || (lang == langNix && text[k] == '=' && (k+1 >= n || text[k+1] != '='))
					if ((lang == langYAML || lang == langTOML) && text[k] == ':') || isAttrAssign {
						spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: pal.Func})
						i = j
						continue
					}
				}
			}
			if kw != nil && kw[word] {
				fg := pal.Keyword
				if word == "true" || word == "false" || word == "null" || word == "nil" || word == "None" || word == "True" || word == "False" || word == "undefined" {
					fg = pal.Number
				}
				spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: fg})
				i = j
				continue
			}
			if lang == langJS && tsTypes[word] {
				spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: pal.Type})
				i = j
				continue
			}
			if lang == langJS || lang == langPy || lang == langRust || lang == langNix {
				if j < n && text[j] == '(' {
					spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: pal.Func})
					i = j
					continue
				}
				if len(word) > 1 && unicode.IsUpper(rune(word[0])) && (lang == langJS || lang == langPy || lang == langRust) {
					fg := pal.Type
					if isAllCapsMacro(word) {
						fg = pal.Number
					}
					spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: fg})
					i = j
					continue
				}
			}
			i = j
			continue
		}
		// Shell / Nix $var interpolation hint.
		if (lang == langShell || lang == langNix) && ch == '$' && i+1 < n && (isFastIdentStart(text[i+1]) || text[i+1] == '{') {
			j := i + 1
			if text[j] == '{' {
				j++
				for j < n && text[j] != '}' {
					j++
				}
				if j < n {
					j++
				}
			} else {
				for j < n && isFastIdentPart(text[j]) {
					j++
				}
			}
			spans = appendSpan(spans, len(text), Span{Start: i, End: j, FG: pal.Accent})
			i = j
			continue
		}
		i++
	}
	return spans, out
}

func highlightIgnoreLine(text string, pal Palette) []Span {
	n := len(text)
	if n == 0 {
		return nil
	}
	i := 0
	for i < n && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= n {
		return nil
	}
	if text[i] == '#' {
		return appendSpan(nil, n, Span{Start: i, End: n, FG: pal.Comment, Italic: pal.commentItalic()})
	}
	var spans []Span
	if text[i] == '!' {
		spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
		i++
	}
	trimmedEnd := n
	for trimmedEnd > i && (text[trimmedEnd-1] == ' ' || text[trimmedEnd-1] == '\t') {
		trimmedEnd--
	}
	isDir := trimmedEnd > i && text[trimmedEnd-1] == '/'
	start := i
	for i < trimmedEnd {
		ch := text[i]
		if ch == '*' || ch == '?' {
			if i > start && isDir {
				spans = appendSpan(spans, n, Span{Start: start, End: i, FG: pal.Type})
			}
			spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Accent})
			i++
			start = i
			continue
		}
		i++
	}
	if isDir && trimmedEnd > start {
		spans = appendSpan(spans, n, Span{Start: start, End: trimmedEnd, FG: pal.Type})
	}
	return spans
}

func scanPyTripleQuote(text string, start int, quote byte) (end int, closed bool) {
	n := len(text)
	for j := start; j < n; j++ {
		if text[j] == '\\' && j+1 < n {
			j++
			continue
		}
		if j+2 < n && text[j] == quote && text[j+1] == quote && text[j+2] == quote {
			return j + 3, true
		}
	}
	return n, false
}

func scanTripleQuote(text string, start int, quote byte, raw bool) (end int, closed bool) {
	if !raw {
		return scanPyTripleQuote(text, start, quote)
	}
	n := len(text)
	for j := start; j+2 < n; j++ {
		if text[j] == quote && text[j+1] == quote && text[j+2] == quote {
			return j + 3, true
		}
	}
	return n, false
}

func isRawElixirHeredoc(text string, i int) bool {
	return i >= 2 && text[i-2] == '~' && text[i-1] >= 'A' && text[i-1] <= 'Z' && (i == 2 || !isFastIdentPart(text[i-3]))
}

func fastKeywordSet(lang fastLang) map[string]bool {
	switch lang {
	case langJS:
		return jsKeywords
	case langPy:
		return pyKeywords
	case langRust:
		return rustKeywords
	case langNix:
		return nixKeywords
	case langShell:
		return shKeywords
	case langJSON, langYAML, langTOML:
		return dataKeywords
	default:
		return nil
	}
}

func isFastIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isFastIdentPart(b byte) bool {
	return isFastIdentStart(b) || (b >= '0' && b <= '9')
}

func scanRustCharLiteral(text string, i int) (int, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '\'' {
		return 0, false
	}
	if text[i+1] == '\\' {
		j := i + 3
		for j < n && j <= i+10 {
			if text[j] == '\'' {
				return j + 1, true
			}
			j++
		}
		return 0, false
	}
	// Single UTF-8 rune followed immediately by closing '\''
	j := i + 1
	if text[j] < 0x80 {
		if j+1 < n && text[j+1] == '\'' {
			return j + 2, true
		}
		return 0, false
	}
	for j < n && j <= i+5 {
		if text[j] == '\'' && j > i+1 {
			return j + 1, true
		}
		j++
	}
	return 0, false
}
