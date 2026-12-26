package highlight

import "unicode/utf8"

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
	langGitAttributes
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
	case ".json", ".jsonc", ".json5", ".jsonl", ".ndjson", ".geojson", ".swift-format", ".swcrc", ".prettierrc":
		return langJSON
	case ".yaml", ".yml", ".clang-format", ".clang-tidy", ".cmake-format", ".sublime-syntax":
		return langYAML
	case ".toml":
		return langTOML
	case ".sh", ".bash", ".zsh", ".ksh", ".ash", ".dash", ".bats", ".envrc", ".bashrc", ".zshrc", ".zprofile", ".zshenv":
		return langShell
	case ".nix":
		return langNix
	case ".py", ".pyi":
		return langPy
	case ".rs":
		return langRust
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx",
		".mm", ".cu", ".cuh", ".cl", ".metal", ".glsl", ".hlsl", ".vert", ".frag", ".comp":
		return langC
	case ".s", ".asm", ".nasm":
		return langAsm
	case ".ptx", ".sass":
		return langPTX
	case ".gitattributes":
		return langGitAttributes
	case ".gitignore", ".ignore", ".dockerignore", ".eslintignore", ".prettierignore", ".styluaignore", ".hgignore", ".licenseignore", ".unacceptablelanguageignore", ".bazelignore":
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
		".props", ".targets", ".xaml", ".slnx", ".wxs", ".cshtml", ".jinja2", ".j2",
		".csproj", ".vbproj", ".fsproj", ".nuspec", ".resx", ".plist":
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
	// Never classify source files with dedicated non-fastLang routes (e.g. dockerfile.go, dockerfile.md, dockerfile.ex) as Dockerfiles.
	if ext == ".go" || isMarkdownExt(ext) || ext == ".ex" || ext == ".exs" {
		return langNone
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

var (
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
		"return": true, "select": true, "set": true, "then": true, "true": true,
		"unset": true, "until": true, "while": true,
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
		if in == StateDockerCont {
			return nil, StateNormal
		}
		return nil, in
	}
	switch lang {
	case langC:
		return highlightCLineState(text, pal, in)
	case langRust:
		return highlightRustLineState(text, pal, in)
	case langJS:
		return highlightJSLineState(text, pal, in)
	case langPy:
		return highlightPyLineState(text, pal, in)
	case langJSON:
		return highlightJSONLineState(text, pal, in)
	case langYAML:
		return highlightYAMLLine(text, pal), StateNormal
	case langTOML:
		return highlightTOMLLineState(text, pal, in)
	case langShell:
		return highlightShellLine(text, pal), StateNormal
	case langNix:
		return highlightNixLineState(text, pal, in)
	case langAsm:
		return highlightAsmLineState(text, pal, in)
	case langPTX:
		return highlightPTXLineState(text, pal, in)
	case langIgnore:
		return highlightIgnoreOrAttrsLine(text, pal, false), StateNormal
	case langGitAttributes:
		return highlightIgnoreOrAttrsLine(text, pal, true), StateNormal
	case langSQL, langJava, langSwift, langKotlin, langRuby, langHTML, langCSS, langHCL, langProto, langDockerfile, langZig:
		return highlightExtraFastLineState(lang, text, pal, in)
	default:
		return nil, StateNormal
	}
}

func highlightIgnoreOrAttrsLine(text string, pal Palette, hasGitAttrs bool) []Span {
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
	if text[i] == '\\' && i+1 < n && (text[i+1] == '#' || text[i+1] == '!') {
		spans = appendSpan(spans, n, Span{Start: i, End: i + 2, FG: pal.Warning})
		i += 2
	} else if text[i] == '!' {
		spans = appendSpan(spans, n, Span{Start: i, End: i + 1, FG: pal.Keyword})
		i++
	}
	trimmedEnd := n
	for trimmedEnd > i && (text[trimmedEnd-1] == ' ' || text[trimmedEnd-1] == '\t') {
		trimmedEnd--
	}
	patEnd := trimmedEnd
	if hasGitAttrs {
		for k := i; k < trimmedEnd; k++ {
			if (text[k] == ' ' || text[k] == '\t') && (k == i || text[k-1] != '\\') {
				patEnd = k
				break
			}
		}
	}
	isDir := patEnd > i && text[patEnd-1] == '/'
	start := i
	noCloseBracket := false
	for i < patEnd {
		ch := text[i]
		if ch == '*' || ch == '?' {
			if i > start && isDir {
				spans = appendSpan(spans, n, Span{Start: start, End: i, FG: pal.Type})
			}
			endWild := i + 1
			if ch == '*' && endWild < patEnd && text[endWild] == '*' {
				endWild++
			}
			spans = appendSpan(spans, n, Span{Start: i, End: endWild, FG: pal.Accent})
			i = endWild
			start = i
			continue
		}
		if ch == '[' && !noCloseBracket {
			closeIdx := i + 1
			for closeIdx < patEnd && text[closeIdx] != ']' {
				closeIdx++
			}
			if closeIdx < patEnd {
				if i > start && isDir {
					spans = appendSpan(spans, n, Span{Start: start, End: i, FG: pal.Type})
				}
				spans = appendSpan(spans, n, Span{Start: i, End: closeIdx + 1, FG: pal.Accent})
				i = closeIdx + 1
				start = i
				continue
			}
			noCloseBracket = true
		}
		i++
	}
	if isDir && patEnd > start {
		spans = appendSpan(spans, n, Span{Start: start, End: patEnd, FG: pal.Type})
	}
	if !hasGitAttrs {
		return spans
	}
	j := patEnd
	for j < trimmedEnd {
		for j < trimmedEnd && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		if j >= trimmedEnd {
			break
		}
		if text[j] == '-' || text[j] == '!' {
			spans = appendSpan(spans, n, Span{Start: j, End: j + 1, FG: pal.Keyword})
			j++
		}
		attrStart := j
		for j < trimmedEnd && text[j] != ' ' && text[j] != '\t' && text[j] != '=' {
			j++
		}
		if j > attrStart {
			spans = appendSpan(spans, n, Span{Start: attrStart, End: j, FG: pal.Func})
		}
		if j < trimmedEnd && text[j] == '=' {
			j++
			valStart := j
			for j < trimmedEnd && text[j] != ' ' && text[j] != '\t' {
				j++
			}
			if j > valStart {
				spans = appendSpan(spans, n, Span{Start: valStart, End: j, FG: pal.String})
			}
		}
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

func isFastIdentStart(b byte) bool {
	return asciiClassLUT[b]&ccIdentStart != 0
}

func isFastIdentPart(b byte) bool {
	return asciiClassLUT[b]&ccIdentPart != 0
}

func scanRustCharLiteral(text string, i int) (int, bool) {
	n := len(text)
	if i+2 >= n || text[i] != '\'' {
		return 0, false
	}
	if text[i+1] == '\\' {
		j := i + 3
		limit := min(i+14, n)
		for j < limit {
			if text[j] == '\'' {
				return j + 1, true
			}
			if text[j] == ' ' || text[j] == '\t' || text[j] == '"' {
				return 0, false
			}
			j++
		}
		return 0, false
	}
	if text[i+1] == '\'' {
		return 0, false
	}
	// Decode exact single UTF-8 rune followed immediately by closing '\''.
	if text[i+1] < utf8.RuneSelf {
		if i+2 < n && text[i+2] == '\'' {
			return i + 3, true
		}
		return 0, false
	}
	r, w := utf8.DecodeRuneInString(text[i+1:])
	if (r == utf8.RuneError && w == 1) || i+1+w >= n || text[i+1+w] != '\'' {
		return 0, false
	}
	return i + 1 + w + 1, true
}
