package highlight

import "strings"

// langID identifies one of the 25 native zero-regex highlighters (or langNone for Chroma fallback).
type langID uint8

const (
	langNone langID = iota
	langGo
	langMarkdown
	langJS
	langJSON
	langYAML
	langTOML
	langShell
	langNix
	langPython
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

// Shared compact identifier token classification flags used across domain lexers.
const (
	exTokKindMask uint8 = 0x07
	exTokNone     uint8 = 0
	exTokKeyword  uint8 = 1
	exTokConst    uint8 = 2
	exTokType     uint8 = 3
	exTokFunc     uint8 = 4
	exFlagRegex   uint8 = 1 << 4
)

func isMarkdownExt(ext string) bool {
	return ext == ".md" || ext == ".mdx" || ext == ".markdown"
}

func detectLang(ext string) langID {
	switch ext {
	case ".go":
		return langGo
	case ".md", ".mdx", ".markdown":
		return langMarkdown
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
		return langPython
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

func detectLangPath(filePath, ext string) langID {
	if l := detectLang(ext); l != langNone {
		return l
	}
	// Never classify Elixir files (e.g. dockerfile.ex) with dedicated multiline Chroma handling as Dockerfiles.
	if ext == ".ex" || ext == ".exs" {
		return langNone
	}
	base := fastBaseName(filePath)
	if asciiEqualFold(base, "Dockerfile") || asciiEqualFold(base, "Containerfile") ||
		asciiHasPrefixFold(base, "Dockerfile.") || asciiHasPrefixFold(base, "Containerfile.") {
		return langDockerfile
	}
	return langNone
}

func langCacheKey(ext string, lang langID) string {
	if lang == langDockerfile || ext == "" {
		return ":dockerfile"
	}
	return ext
}

// ResolveFenceLangFile normalizes a Markdown fenced code block info language
// (e.g. "python", "golang", "typescript", "rust", "dockerfile") to a synthetic
// filename recognized by native lexers and Chroma fallback.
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

func nextLangLexState(lang langID, text string, in LexState) LexState {
	switch lang {
	case langGo:
		return nextGoLexState(text, in)
	case langMarkdown:
		return nextMarkdownLexState(text, in)
	case langHTML:
		return nextHTMLLexState(text, in)
	case langC:
		return nextCLexState(text, in)
	case langRust:
		return nextRustLexState(text, in)
	case langJS:
		return nextJSLexState(text, in)
	case langPython:
		return nextPyLexState(text, in)
	case langSQL:
		return nextSQLLexState(text, in)
	case langJava, langSwift, langKotlin, langZig:
		return nextJVMOrSwiftLexState(lang, text, in)
	case langHCL:
		return nextHCLLexState(text, in)
	case langCSS:
		return nextCSSLexState(text, in)
	case langProto:
		return nextProtoLexState(text, in)
	case langJSON:
		return nextJSONLexState(text, in)
	case langTOML:
		return nextTOMLLexState(text, in)
	case langNix:
		return nextNixLexState(text, in)
	case langDockerfile:
		return nextDockerfileLexState(text, in)
	case langAsm:
		return nextAsmLexState(text, in)
	case langPTX:
		return nextPTXLexState(text, in)
	default:
		return StateNormal
	}
}

func highlightLangLine(lang langID, text string, pal Palette) []Span {
	spans, _ := highlightLangLineState(lang, text, pal, StateNormal)
	return spans
}

func highlightLangLineState(lang langID, text string, pal Palette, in LexState) ([]Span, LexState) {
	if len(text) == 0 {
		return nil, emptyLineLexState(in)
	}
	switch lang {
	case langGo:
		return highlightGoLineState(text, pal, in)
	case langMarkdown:
		return highlightMarkdownLineState(text, pal, in)
	case langC:
		return highlightCLineState(text, pal, in)
	case langRust:
		return highlightRustLineState(text, pal, in)
	case langJS:
		return highlightJSLineState(text, pal, in)
	case langPython:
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
	case langSQL:
		return highlightSQLLineState(text, pal, in)
	case langJava, langSwift, langKotlin, langZig:
		return highlightJVMOrSwiftLineState(lang, text, pal, in)
	case langRuby:
		return highlightRubyLine(text, pal), StateNormal
	case langHTML:
		return highlightHTMLLineState(text, pal, in)
	case langCSS:
		return highlightCSSLineState(text, pal, in)
	case langHCL:
		return highlightHCLLineState(text, pal, in)
	case langProto:
		return highlightProtoLineState(text, pal, in)
	case langDockerfile:
		return highlightDockerfileLineState(text, pal, in)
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
