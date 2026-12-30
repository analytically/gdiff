package highlight

import (
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v3/lexers"
)

// langID identifies one of the 29 native zero-regex highlighters (or langNone for Chroma fallback).
type langID uint8

const (
	langNone langID = iota
	langGo
	langGoMod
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
	langCPP
	langShader
	langAsm
	langPTX
	langIgnore
	langGitAttributes
	langSQL
	langJava
	langSwift
	langKotlin
	langScala
	langRuby
	langHTML
	langCSS
	langHCL
	langProto
	langDockerfile
	langZig
	langBlood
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

func detectLang(ext string) langID {
	switch ext {
	case ".go":
		return langGo
	case ".md", ".mdx", ".markdown", ".mdown", ".mkd", ".mkdn", ".qmd", ".rmd":
		return langMarkdown
	case ".js", ".jsx", ".mjs", ".cjs", ".es6", ".pac", ".ts", ".tsx", ".mts", ".cts":
		return langJS
	case ".json", ".jsonc", ".json5", ".jsonl", ".ndjson", ".geojson", ".topojson",
		".har", ".webmanifest", ".avsc", ".gltf", ".tfstate", ".sarif",
		".swift-format", ".swcrc", ".prettierrc", ".babelrc", ".eslintrc",
		".jshintrc", ".jscsrc", ".stylelintrc", ".htmlhintrc", ".arcconfig", ".watchmanconfig":
		return langJSON
	case ".yaml", ".yml", ".clang-format", ".clang-tidy", ".clangd", ".cmake-format",
		".sublime-syntax", ".yamllint", ".gemrc", ".cff", ".rviz", ".mir", ".eyaml":
		return langYAML
	case ".toml":
		return langTOML
	case ".sh", ".bash", ".zsh", ".ksh", ".ash", ".dash", ".bats", ".ebuild", ".eclass",
		".env", ".envrc", ".direnvrc", ".bashrc", ".bash_profile", ".bash_login", ".bash_logout",
		".bash_aliases", ".profile", ".zshrc", ".zprofile", ".zshenv", ".zlogin", ".zlogout",
		".kshrc", ".shrc":
		return langShell
	case ".nix":
		return langNix
	case ".py", ".pyi", ".pyw", ".bzl", ".star", ".gyp", ".gypi", ".wsgi", ".tac":
		return langPython
	case ".rs":
		return langRust
	case ".c":
		return langC
	case ".h", ".cc", ".cpp", ".cxx", ".c++", ".hh", ".hpp", ".hxx", ".h++",
		".ipp", ".tpp", ".txx", ".ixx", ".cppm", ".ino",
		".mm", ".cu", ".cuh":
		return langCPP
	case ".cl", ".metal",
		".glsl", ".hlsl", ".hlsli", ".vert", ".frag", ".comp", ".geom", ".tesc", ".tese":
		return langShader
	case ".s", ".asm", ".nasm":
		return langAsm
	case ".ptx", ".sass":
		return langPTX
	case ".gitattributes":
		return langGitAttributes
	case ".gitignore", ".ignore", ".dockerignore", ".eslintignore", ".prettierignore",
		".styluaignore", ".hgignore", ".npmignore", ".gcloudignore", ".vercelignore",
		".helmignore", ".cursorignore", ".aiderignore", ".eleventyignore", ".nxignore",
		".cvsignore", ".bzrignore", ".p4ignore", ".rgignore", ".fdignore",
		".licenseignore", ".unacceptablelanguageignore", ".bazelignore":
		return langIgnore
	case ".sql", ".ddl", ".dml", ".pgsql", ".psql", ".cql":
		return langSQL
	case ".java", ".jav":
		return langJava
	case ".swift":
		return langSwift
	case ".kt", ".kts":
		return langKotlin
	case ".scala", ".sc", ".sbt", ".mill":
		return langScala
	case ".rb", ".ru", ".rake", ".gemspec", ".podspec", ".irbrc", ".pryrc":
		return langRuby
	case ".html", ".htm", ".xml", ".svg", ".xhtml", ".vue", ".svelte",
		".xsd", ".xsl", ".xslt", ".wsdl", ".rss", ".atom", ".mathml",
		".props", ".targets", ".xaml", ".slnx", ".wxs", ".cshtml", ".jinja2", ".j2",
		".csproj", ".vbproj", ".fsproj", ".nuspec", ".resx", ".plist",
		".urdf", ".fxml", ".glade", ".ui":
		return langHTML
	case ".css", ".scss", ".less", ".pcss", ".postcss":
		return langCSS
	case ".tf", ".tfvars", ".hcl", ".tofu", ".nomad":
		return langHCL
	case ".proto":
		return langProto
	case ".dockerfile", ".containerfile":
		return langDockerfile
	case ".zig", ".zon":
		return langZig
	case ".blood":
		return langBlood
	default:
		return langNone
	}
}

// detectLangByFilename matches exact filenames from GitHub Linguist's languages.yml
// before generic extension routing (e.g. go.mod, Cargo.lock, flake.lock, BUILD.bazel, Gemfile).
func detectLangByFilename(base string) langID {
	switch base {
	case "go.mod", "go.work", "go.sum", "go.work.sum":
		return langGoMod
	case "Cargo.lock", "Cargo.toml.orig", "Gopkg.lock", "poetry.lock", "uv.lock", "pdm.lock", "pylock.toml", "Pipfile", "rust-toolchain":
		return langTOML
	case "flake.lock", "composer.lock", "Pipfile.lock", "Package.resolved", "mcmod.info", "MODULE.bazel.lock":
		return langJSON
	case "yarn.lock", "Chart.lock", "pubspec.lock", "Podfile.lock":
		return langYAML
	case "Gemfile", "Rakefile", "Brewfile", "Podfile", "Fastfile", "Vagrantfile",
		"Guardfile", "Thorfile", "Berksfile", "Dangerfile", "Capfile", "Puppetfile",
		"Appfile", "Deliverfile", "Matchfile", "Scanfile", "Snapfile", "Gymfile":
		return langRuby
	case "BUILD", "BUILD.bazel", "WORKSPACE", "WORKSPACE.bazel", "MODULE.bazel",
		"BUCK", "Tiltfile", "SConstruct", "SConscript", "Snakefile", "wscript":
		return langPython
	case "PKGBUILD", "APKBUILD":
		return langShell
	case "CODEOWNERS":
		return langGitAttributes
	}
	if asciiEqualFold(base, "Dockerfile") || asciiEqualFold(base, "Containerfile") {
		return langDockerfile
	}
	return langNone
}

func detectLangPath(filePath, ext string) langID {
	base := fastBaseName(filePath)
	if l := detectLangByFilename(base); l != langNone {
		return l
	}
	if base == "attributes" && (strings.HasSuffix(filePath, "/info/attributes") || filePath == "info/attributes") {
		return langGitAttributes
	}
	if base == "exclude" && (strings.HasSuffix(filePath, "/info/exclude") || filePath == "info/exclude") {
		return langIgnore
	}
	if l := detectLang(ext); l != langNone {
		return l
	}
	if asciiHasPrefixFold(base, "Dockerfile.") || asciiHasPrefixFold(base, "Containerfile.") {
		// Never classify Chroma-backed code files (e.g. dockerfile.lua, dockerfile.gleam) as Dockerfiles.
		if !isChromaCodeExt(ext) {
			return langDockerfile
		}
		return langNone
	}
	if strings.HasPrefix(base, ".env.") {
		return langShell
	}
	return langNone
}

var (
	chromaCodeExtOnce sync.Once
	chromaCodeExts    map[string]bool
)

// isChromaCodeExt reports whether ext is a registered Chroma v3 code extension
// (excluding Docker itself and common Dockerfile variant suffixes like .build, .slim, .service, .tmpl).
func isChromaCodeExt(ext string) bool {
	if ext == "" {
		return false
	}
	chromaCodeExtOnce.Do(func() {
		m := make(map[string]bool, 512)
		for _, l := range lexers.All() {
			cfg := l.Config()
			if cfg == nil {
				continue
			}
			switch cfg.Name {
			case "Docker", "INI", "SYSTEMD", "plaintext", "Cheetah", "Slim":
				continue
			}
			for _, fn := range cfg.Filenames {
				if strings.HasPrefix(fn, "*.") && !strings.ContainsAny(fn[2:], "*?[") {
					m[strings.ToLower(fn[1:])] = true
				}
			}
		}
		for _, variant := range []string{".core", ".load", ".batch", ".d", ".io", ".os", ".pr", ".run", ".tst"} {
			delete(m, variant)
		}
		chromaCodeExts = m
	})
	return chromaCodeExts[ext]
}

var nativeLangCacheKeys = [...]string{
	langNone:          "",
	langGo:            ":go",
	langGoMod:         ":gomod",
	langMarkdown:      ":md",
	langJS:            ":js",
	langJSON:          ":json",
	langYAML:          ":yaml",
	langTOML:          ":toml",
	langShell:         ":sh",
	langNix:           ":nix",
	langPython:        ":py",
	langRust:          ":rs",
	langC:             ":c",
	langCPP:           ":cpp",
	langShader:        ":shader",
	langAsm:           ":asm",
	langPTX:           ":ptx",
	langIgnore:        ":ignore",
	langGitAttributes: ":gitattrs",
	langSQL:           ":sql",
	langJava:          ":java",
	langSwift:         ":swift",
	langKotlin:        ":kotlin",
	langScala:         ":scala",
	langRuby:          ":ruby",
	langHTML:          ":html",
	langCSS:           ":css",
	langHCL:           ":hcl",
	langProto:         ":proto",
	langDockerfile:    ":dockerfile",
	langZig:           ":zig",
	langBlood:         ":blood",
}

func langCacheKey(lang langID) string {
	if int(lang) < len(nativeLangCacheKeys) {
		return nativeLangCacheKeys[lang]
	}
	return ":native"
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
	case "gomod", "go.mod", "go-module", "gowork", "go.work":
		return "go.mod"
	case "gosum", "go.sum", "go-checksums":
		return "go.sum"
	case "rs", "rust":
		return "fence.rs"
	case "py", "python", "python3", "pyi", "pycon", "bazel", "starlark", "bzl":
		return "fence.py"
	case "js", "javascript", "mjs", "cjs", "node", "es6":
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
	case "objc", "obj-c", "objective-c", "objectivec", "obj-c++", "objective-c++", "mm":
		return "fence.mm"
	case "cuda", "cu", "cuh":
		return "fence.cu"
	case "opencl", "cl":
		return "fence.cl"
	case "metal":
		return "fence.metal"
	case "glsl", "hlsl", "shader":
		return "fence.glsl"
	case "sql", "postgres", "postgresql", "psql", "plpgsql", "mysql", "sqlite", "plsql", "tsql":
		return "fence.sql"
	case "java":
		return "fence.java"
	case "kt", "kts", "kotlin":
		return "fence.kt"
	case "scala", "scala2", "scala3", "sbt", "dotty":
		return "fence.scala"
	case "swift":
		return "fence.swift"
	case "zig", "zon":
		return "fence.zig"
	case "blood":
		return "fence.blood"
	case "rb", "ruby", "jruby", "macruby", "rake":
		return "fence.rb"
	case "html", "htm", "xhtml":
		return "fence.html"
	case "xml", "svg", "xaml", "plist", "xsd", "xsl", "xslt", "rss", "atom":
		return "fence.xml"
	case "vue":
		return "fence.vue"
	case "svelte":
		return "fence.svelte"
	case "jinja", "jinja2", "j2", "django":
		return "fence.j2"
	case "css", "postcss", "pcss":
		return "fence.css"
	case "scss":
		return "fence.scss"
	case "less":
		return "fence.less"
	case "hcl", "tf", "tfvars", "terraform", "opentofu", "tofu":
		return "fence.tf"
	case "proto", "protobuf", "proto3", "protocol-buffer":
		return "fence.proto"
	case "dockerfile", "docker", "containerfile":
		return "Dockerfile"
	case "json", "geojson", "topojson", "har":
		return "fence.json"
	case "jsonc", "json5", "jsonl", "ndjson", "json-with-comments":
		return "fence.jsonc"
	case "yaml", "yml":
		return "fence.yaml"
	case "toml":
		return "fence.toml"
	case "ini", "cfg", "dosini", "gitconfig":
		return "fence.ini"
	case "sh", "bash", "zsh", "shell", "console", "shell-session", "sh-session", "ksh", "dash", "ash", "fish", "env":
		return "fence.sh"
	case "pwsh", "powershell", "posh", "ps1":
		return "fence.ps1"
	case "bat", "batch", "batchfile", "dosbatch", "cmd":
		return "fence.bat"
	case "nix", "nixos":
		return "fence.nix"
	case "asm", "s", "nasm", "gas", "assembly", "x86", "arm64", "aarch64":
		return "fence.s"
	case "ptx":
		return "fence.ptx"
	case "sass":
		return "fence.scss"
	case "gitignore", "ignore", "dockerignore":
		return ".gitignore"
	case "gitattributes", "codeowners":
		return ".gitattributes"
	case "md", "markdown", "mdx", "pandoc":
		return "fence.md"
	case "ex", "exs", "elixir":
		return "fence.ex"
	case "cs", "csharp", "c#":
		return "fence.cs"
	case "fs", "fsharp", "f#":
		return "chroma:FSharp"
	case "makefile", "make", "mk", "bsdmake", "mf":
		return "Makefile"
	case "cmake":
		return "CMakeLists.txt"
	case "just", "justfile":
		return "Justfile"
	case "diff", "patch", "udiff":
		return "fence.diff"
	case "graphql", "gql":
		return "fence.graphql"
	case "matlab", "octave":
		return "chroma:MATLAB"
	case "prolog":
		return "chroma:Prolog"
	case "coq", "rocq":
		return "chroma:Coq"
	case "verilog", "v":
		return "chroma:verilog"
	case "systemverilog", "sv":
		return "chroma:systemverilog"
	default:
		return "fence." + low
	}
}

func nextLangLexState(lang langID, text string, in LexState) LexState {
	switch lang {
	case langGo:
		return nextGoLexState(text, in)
	case langGoMod:
		return nextGoModLexState(text, in)
	case langMarkdown:
		return nextMarkdownLexState(text, in)
	case langHTML:
		return nextHTMLLexState(text, in)
	case langC, langCPP, langShader:
		return nextCLexStateForLang(lang, text, in)
	case langRust:
		return nextRustLexState(text, in)
	case langBlood:
		return nextBloodLexState(text, in)
	case langJS:
		return nextJSLexState(text, in)
	case langPython:
		return nextPyLexState(text, in)
	case langSQL:
		return nextSQLLexState(text, in)
	case langJava, langSwift, langKotlin, langZig:
		return nextJVMOrSwiftLexState(lang, text, in)
	case langScala:
		return nextScalaLexState(text, in)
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
	case langGoMod:
		return highlightGoModLineState(text, pal, in)
	case langMarkdown:
		return highlightMarkdownLineState(text, pal, in)
	case langC, langCPP, langShader:
		return highlightCLineStateForLang(lang, text, pal, in)
	case langRust:
		return highlightRustLineState(text, pal, in)
	case langBlood:
		return highlightBloodLineState(text, pal, in)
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
	case langScala:
		return highlightScalaLineState(text, pal, in)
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
		if text[j] == '@' {
			endOwner := j + 1
			for endOwner < trimmedEnd && text[endOwner] != ' ' && text[endOwner] != '\t' {
				endOwner++
			}
			spans = appendSpan(spans, n, Span{Start: j, End: endOwner, FG: pal.Type})
			j = endOwner
			continue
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
