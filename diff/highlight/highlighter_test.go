package highlight

import (
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v3"
	"github.com/gdamore/tcell/v2"
)

func TestHighlighterCachesAndBounds(t *testing.T) {
	h := New("github-dark")
	line := `func main() { fmt.Println("hello") }`
	s1 := h.Line("main.go", line)
	if len(s1) == 0 {
		t.Fatal("expected Go syntax spans")
	}
	s2 := h.Line("main.go", line)
	if len(s2) != len(s1) {
		t.Fatal("cache hit returned different span count")
	}
	if h.Line("main.go", strings.Repeat("a", maxLineBytes+1)) != nil {
		t.Fatal("expected nil for oversized line")
	}
	h.SetStyle("bw")
	if got := h.Line("main.go", ""); got != nil {
		t.Fatal("expected nil for empty line")
	}
}

func TestHighlighterChromaBoundsRustNixGoBlockCommentsAndStyleFallback(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	// 1. Chroma EnsureNL lexer (Makefile) must never emit Span.End > len(text).
	mkText := "# build"
	for _, sp := range h.Line("Makefile", mkText) {
		if sp.Start < 0 || sp.End > len(mkText) || sp.Start >= sp.End {
			t.Fatalf("Makefile span %+v out of bounds for len=%d", sp, len(mkText))
		}
	}

	// 2. Rust lifetimes ('a) must not swallow the line as a string literal.
	rsLine := "pub fn borrow<'a>(s: &str) -> Result<usize, Error> {"
	foundResultType := false
	for _, sp := range h.Line("lib.rs", rsLine) {
		if rsLine[sp.Start:sp.End] == "Result" && sp.FG == pal.Type {
			foundResultType = true
		}
		if sp.FG == pal.String {
			t.Fatalf("Rust lifetime falsely lexed %q as string literal", rsLine[sp.Start:sp.End])
		}
	}
	if !foundResultType {
		t.Fatalf("expected Result highlighted as Type after Rust lifetime 'a")
	}

	// 3. Nix primed identifier x' must not swallow = 1; in as string.
	nixLine := `let x' = 1; in "ok"`
	for _, sp := range h.Line("flake.nix", nixLine) {
		if sp.FG == pal.String && nixLine[sp.Start:sp.End] != `"ok"` {
			t.Fatalf("Nix primed ident falsely lexed %q as string", nixLine[sp.Start:sp.End])
		}
	}

	// 4. Go /* don't */ block comment must not open a rune literal on apostrophe.
	goLine := `res := compute(/* don't allocate */ input, "ok")`
	foundComment, foundOKStr := false, false
	for _, sp := range h.Line("main.go", goLine) {
		tok := goLine[sp.Start:sp.End]
		if tok == "/* don't allocate */" && sp.FG == pal.Comment && sp.Italic {
			foundComment = true
		}
		if tok == `"ok"` && sp.FG == pal.String {
			foundOKStr = true
		}
	}
	if !foundComment || !foundOKStr {
		t.Fatalf("Go block comment corrupted line lexing: comment=%v str=%v spans=%+v", foundComment, foundOKStr, h.Line("main.go", goLine))
	}

	// 5. New("bw") without SetPalette must not emit Tokyo-Night RGB colors.
	bw := New("bw")
	for _, sp := range bw.Line("main.go", `func main() { return }`) {
		if r, _, _ := sp.FG.RGB(); r >= 0 && sp.FG != tcell.ColorDefault {
			t.Fatalf("expected bw style to avoid hardcoded dark RGB palette, got %+v", sp)
		}
	}

	// 6. Markdown double-backtick code spans, C hex 0x1e+offset, and TOML [[array]] # comment.
	mdLine := "Use ``foo`` and **bold** ``bar`` here"
	foundBold := false
	for _, sp := range h.Line("README.md", mdLine) {
		if mdLine[sp.Start:sp.End] == "**bold**" && sp.Bold {
			foundBold = true
		}
	}
	if !foundBold {
		t.Fatalf("double-backtick Markdown spans swallowed **bold**: %+v", h.Line("README.md", mdLine))
	}

	cLine := "int x = 0x1e+offset;"
	for _, sp := range h.Line("k.c", cLine) {
		if sp.FG == pal.Number && cLine[sp.Start:sp.End] != "0x1e" {
			t.Fatalf("C hex literal swallowed operator/ident: %q", cLine[sp.Start:sp.End])
		}
	}

	tomlLine := "[[package]] # lock"
	tomlSpans := h.Line("Cargo.toml", tomlLine)
	if len(tomlSpans) < 2 || tomlLine[tomlSpans[0].Start:tomlSpans[0].End] != "[[package]]" || tomlSpans[len(tomlSpans)-1].FG != pal.Comment {
		t.Fatalf("TOML [[package]] # lock mislexed: %+v", tomlSpans)
	}

	// 7. Shell/TOML literal single-quoted strings ending in '\' and Rust '\'' char literal.
	shLine := `awk -F'\' '{print $1}' # split`
	shSpans := h.Line("run.sh", shLine)
	if len(shSpans) == 0 || shSpans[len(shSpans)-1].FG != pal.Comment {
		t.Fatalf("Shell single-quoted '\\\\' swallowed trailing comment: %+v", shSpans)
	}
	tomlLit := `dir = 'C:\Users\admin\' # path`
	tLitSpans := h.Line("cfg.toml", tomlLit)
	if len(tLitSpans) == 0 || tLitSpans[len(tLitSpans)-1].FG != pal.Comment {
		t.Fatalf("TOML literal string 'C:\\...\\' swallowed trailing comment: %+v", tLitSpans)
	}
	rsChar := `let q = '\'';`
	foundEscChar := false
	for _, sp := range h.Line("lib.rs", rsChar) {
		if sp.FG == pal.String && rsChar[sp.Start:sp.End] == `'\''` {
			foundEscChar = true
		}
	}
	if !foundEscChar {
		t.Fatalf("Rust escaped single-quote char literal mislexed: %+v", h.Line("lib.rs", rsChar))
	}
}

func TestMultilineLexStateAndLineLimit(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	// Lines between 1024 and 4096 bytes are highlighted instead of dropped.
	longLine := `const msg = "` + strings.Repeat("a", 1500) + `"`
	if spans := h.Line("main.go", longLine); len(spans) == 0 {
		t.Fatalf("expected line of len=%d to be highlighted", len(longLine))
	}

	// Go multiline block comment carries StateBlockComment across lines.
	sp1, st1 := h.LineState("main.go", "/* start comment", StateNormal)
	if st1 != StateBlockComment || len(sp1) != 1 || sp1[0].FG != pal.Comment {
		t.Fatalf("expected Go opener to enter StateBlockComment, got st=%v spans=%+v", st1, sp1)
	}
	sp2, st2 := h.LineState("main.go", "still inside comment", st1)
	if st2 != StateBlockComment || len(sp2) != 1 || sp2[0].FG != pal.Comment {
		t.Fatalf("expected Go continuation to stay StateBlockComment, got st=%v spans=%+v", st2, sp2)
	}
	sp3, st3 := h.LineState("main.go", "end */ return x", st2)
	if st3 != StateNormal || len(sp3) < 2 || sp3[0].FG != pal.Comment || sp3[1].FG != pal.Keyword {
		t.Fatalf("expected Go closer to return to StateNormal and highlight return, got st=%v spans=%+v", st3, sp3)
	}
	// Stray '*' and '/' inside block comment closer line must not close early.
	spStar, stStar := h.LineState("main.go", "a * b / c */ return y", StateBlockComment)
	if stStar != StateNormal || len(spStar) < 2 || spStar[0].End != len("a * b / c */") || spStar[1].FG != pal.Keyword {
		t.Fatalf("expected Go closer with stray */ chars to close at exact '*/', got st=%v spans=%+v", stStar, spStar)
	}

	// Go multiline raw string carries StateRawString across lines.
	rp1, rt1 := h.LineState("main.go", "const q = `SELECT *", StateNormal)
	if rt1 != StateRawString {
		t.Fatalf("expected Go raw string opener to enter StateRawString, got %v spans=%+v", rt1, rp1)
	}
	rp2, rt2 := h.LineState("main.go", "FROM users", rt1)
	if rt2 != StateRawString || len(rp2) != 1 || rp2[0].FG != pal.String {
		t.Fatalf("expected Go raw string continuation to highlight String, got st=%v spans=%+v", rt2, rp2)
	}
	rp3, rt3 := h.LineState("main.go", "WHERE id = 1`; return q", rt2)
	if rt3 != StateNormal || len(rp3) < 2 || rp3[0].FG != pal.String || rp3[1].FG != pal.Keyword {
		t.Fatalf("expected Go raw string closer to return to StateNormal and highlight return, got st=%v spans=%+v", rt3, rp3)
	}

	// C multiline block comment carries StateBlockComment across lines.
	cp1, ct1 := h.LineState("kernel.cl", "/* warp layout", StateNormal)
	if ct1 != StateBlockComment || len(cp1) != 1 || cp1[0].FG != pal.Comment {
		t.Fatalf("expected C opener to enter StateBlockComment, got st=%v spans=%+v", ct1, cp1)
	}
	cp2, ct2 := h.LineState("kernel.cl", "end */ int x = 1;", ct1)
	if ct2 != StateNormal || len(cp2) < 2 || cp2[0].FG != pal.Comment || cp2[1].FG != pal.Type {
		t.Fatalf("expected C closer to return to StateNormal and highlight int, got st=%v spans=%+v", ct2, cp2)
	}

	// Oversized line (>maxLineBytes) closing a multiline comment or raw string still resets state.
	bigCommentClose := strings.Repeat("x", maxLineBytes+10) + " */"
	if _, got := h.LineState("main.go", bigCommentClose, StateBlockComment); got != StateNormal {
		t.Fatalf("expected oversized block comment closer to reset to StateNormal, got %v", got)
	}
	bigRawClose := strings.Repeat("y", maxLineBytes+10) + "`"
	if _, got := h.LineState("main.go", bigRawClose, StateRawString); got != StateNormal {
		t.Fatalf("expected oversized raw string closer to reset to StateNormal, got %v", got)
	}

	// Rust and TypeScript multiline block comments keep StateBlockComment across lines.
	for _, f := range []string{"comments.rs", "app.ts", "view.tsx"} {
		_, rs1 := h.LineState(f, "/** A doc comment.", StateNormal)
		if rs1 != StateBlockComment {
			t.Fatalf("%s: expected opener to enter StateBlockComment, got %v", f, rs1)
		}
		rsSp, rs2 := h.LineState(f, " * This line has changed.", rs1)
		if rs2 != StateBlockComment || len(rsSp) != 1 || rsSp[0].FG != pal.Comment {
			t.Fatalf("%s: expected continuation line colored Comment in StateBlockComment, got st=%v spans=%+v", f, rs2, rsSp)
		}
		_, rs3 := h.LineState(f, " */", rs2)
		if rs3 != StateNormal {
			t.Fatalf("%s: expected closer to return to StateNormal, got %v", f, rs3)
		}
	}

	// TypeScript primitive types highlight in pal.Type.
	tsLine := "  name: string;"
	foundTSStr := false
	for _, sp := range h.Line("types.ts", tsLine) {
		if tsLine[sp.Start:sp.End] == "string" && sp.FG == pal.Type {
			foundTSStr = true
		}
	}
	if !foundTSStr {
		t.Fatalf("expected TS primitive 'string' highlighted as Type, got %+v", h.Line("types.ts", tsLine))
	}

	// Nix attribute keys highlight in pal.Func.
	nixLine := `  pname = "difftastic";`
	foundNixKey := false
	for _, sp := range h.Line("default.nix", nixLine) {
		if nixLine[sp.Start:sp.End] == "pname" && sp.FG == pal.Func {
			foundNixKey = true
		}
	}
	if !foundNixKey {
		t.Fatalf("expected Nix attribute key 'pname' highlighted as Func, got %+v", h.Line("default.nix", nixLine))
	}

	// .pascal extension resolves via Chroma .pas alias.
	if spans := h.Line("hello.pascal", "program Hello; begin end."); len(spans) == 0 {
		t.Fatalf("expected .pascal file highlighted via .pas alias")
	}

	// JS/TS template literal containing '/*' must not enter StateBlockComment in NextLexState.
	if got := h.NextLexState("app.ts", "const s = `/* not a comment`;", StateNormal); got != StateNormal {
		t.Fatalf("expected JS/TS backtick literal with '/*' to stay StateNormal, got %v", got)
	}

	// Nix '==' equality must not highlight LHS identifier as an attribute key (pal.Func).
	nixEq := "if a == b then 1 else 2"
	for _, sp := range h.Line("flake.nix", nixEq) {
		if nixEq[sp.Start:sp.End] == "a" && sp.FG == pal.Func {
			t.Fatalf("expected Nix '==' LHS 'a' not highlighted as Func attr key, got %+v", h.Line("flake.nix", nixEq))
		}
	}
}

func TestExtensionAliases(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	cases := []struct {
		file string
		line string
	}{
		{"events.ndjson", `{"foo": 17, "ok": true}`},
		{"view.mm", `#include <stdio.h>`},
		{"Directory.Build.props", `<PropertyGroup><Target>net8</Target></PropertyGroup>`},
		{"build.targets", `<Project Sdk="Microsoft.NET.Sdk" />`},
		{"ItemPage.xaml", `<Grid x:Name="Root" />`},
		{"solution.slnx", `<Solution><Project Path="a.csproj" /></Solution>`},
		{"config.gitconfig", `[core]`},
		{"pkg.nimble", `version = "1.0.0"`},
		{"crowdsale.vy", `def foo(x: uint256) -> bool:`},
		{"theme.less", `.btn { color: #ff0000; }`},
		{"tmpl.jinja2", `<div class="x">{{ name }}</div>`},
		{"hello.pascal", `program Hello; begin end.`},
	}
	for _, tc := range cases {
		if spans := h.Line(tc.file, tc.line); len(spans) == 0 {
			t.Fatalf("expected non-empty highlight spans for %s (%q)", tc.file, tc.line)
		}
	}
}

func TestIgnoreFileHighlighting(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	for _, file := range []string{".gitignore", ".dockerignore", ".gitattributes", ".hgignore"} {
		cmt := h.Line(file, "# build artifacts")
		if len(cmt) != 1 || cmt[0].FG != pal.Comment || !cmt[0].Italic {
			t.Fatalf("%s: expected italic comment span, got %+v", file, cmt)
		}
	}
	neg := h.Line(".gitignore", "!dist/keep.txt")
	if len(neg) == 0 || neg[0].FG != pal.Keyword || neg[0].End != 1 {
		t.Fatalf("expected leading '!' highlighted as Keyword, got %+v", neg)
	}
	dir := h.Line(".gitignore", "node_modules/")
	if len(dir) == 0 || dir[0].FG != pal.Type || dir[0].End != len("node_modules/") {
		t.Fatalf("expected trailing-slash dir highlighted as Type, got %+v", dir)
	}
	glob := h.Line(".gitignore", "*.log")
	hasGlob := false
	for _, sp := range glob {
		if "*.log"[sp.Start:sp.End] == "*" && sp.FG == pal.Accent {
			hasGlob = true
		}
	}
	if !hasGlob {
		t.Fatalf("expected '*' wildcard highlighted as Accent, got %+v", glob)
	}
	// .ignore (ripgrep) uses the same ignore-file rules.
	ig := h.Line(".ignore", "!vendor/")
	if len(ig) < 2 || ig[0].FG != pal.Keyword || ig[1].FG != pal.Type {
		t.Fatalf("expected .ignore '!vendor/' highlighted as Keyword+Type, got %+v", ig)
	}
}

func TestPythonTripleQuotesAndShebang(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	// Python multiline """ docstring carries StatePyTripleDouble across lines.
	p1, s1 := h.LineState("app.py", `"""Start docstring`, StateNormal)
	if s1 != StatePyTripleDouble || len(p1) != 1 || p1[0].FG != pal.String {
		t.Fatalf("expected py opener to enter StatePyTripleDouble, got st=%v spans=%+v", s1, p1)
	}
	p2, s2 := h.LineState("app.py", `continuation line`, s1)
	if s2 != StatePyTripleDouble || len(p2) != 1 || p2[0].FG != pal.String {
		t.Fatalf("expected py continuation in StatePyTripleDouble, got st=%v spans=%+v", s2, p2)
	}
	p3, s3 := h.LineState("app.py", `end"""`, s2)
	if s3 != StateNormal || len(p3) != 1 || p3[0].FG != pal.String {
		t.Fatalf("expected py closer to return to StateNormal, got st=%v spans=%+v", s3, p3)
	}
	if got := h.NextLexState("app.py", `"""one-liner"""`, StateNormal); got != StateNormal {
		t.Fatalf("expected single-line py docstring to stay StateNormal, got %v", got)
	}
	if got := h.NextLexState("app.py", `'''open`, StateNormal); got != StatePyTripleSingle {
		t.Fatalf("expected single-triple opener to enter StatePyTripleSingle, got %v", got)
	}
	if got := h.NextLexState("app.py", `end'''`, StatePyTripleSingle); got != StateNormal {
		t.Fatalf("expected single-triple closer to return to StateNormal, got %v", got)
	}
	// Ensure LineState and NextLexState agree on opener/closer.
	if ns := h.NextLexState("app.py", `"""Start docstring`, StateNormal); ns != s1 {
		t.Fatalf("NextLexState mismatch on py opener: %v != %v", ns, s1)
	}

	// Shebang detection for extensionless scripts.
	for _, tc := range []struct{ line, want string }{
		{"#!/bin/sh", "script.sh"},
		{"#!/usr/bin/env bash", "script.sh"},
		{"#!/usr/bin/env python3", "script.py"},
		{"#!/usr/bin/env node", "script.js"},
		{"#!/usr/bin/env ruby", "script.rb"},
		{"#!/usr/bin/perl", "script.pl"},
		{"#!/usr/bin/env lua", "script.lua"},
		{"not a shebang", ""},
	} {
		if got := DetectLangByShebang(tc.line); got != tc.want {
			t.Fatalf("DetectLangByShebang(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestChromaPaletteRemapAndMoreAliases(t *testing.T) {
	h := New("github-dark")
	pal := Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x91, 0x98, 0xa1),
	}
	h.SetPalette(pal)

	// Chroma Lua number '0', string '"hi"', and comment '-- note' must remap accurately (not confuse LiteralNumber vs LiteralString).
	luaLine := `local x = 0; local s = "hi" -- note`
	gotNum, gotStr, gotCmt := false, false, false
	for _, sp := range h.Line("init.lua", luaLine) {
		tok := luaLine[sp.Start:sp.End]
		if tok == "0" && sp.FG == pal.Number {
			gotNum = true
		}
		if tok == `"hi"` && sp.FG == pal.String {
			gotStr = true
		}
		if tok == "-- note" && sp.FG == pal.Comment {
			gotCmt = true
		}
	}
	if !gotNum || !gotStr || !gotCmt {
		t.Fatalf("expected Lua number->pal.Number (%v), string->pal.String (%v), comment->pal.Comment (%v), got %+v", gotNum, gotStr, gotCmt, h.Line("init.lua", luaLine))
	}

	// Extra aliases discovered in jq/fzf/hcl/lazy.nvim/sinatra audit.
	for _, tc := range []struct{ file, line string }{
		{"tpl.j2", `<div class="a">hi</div>`},
		{"config.ru", `run MyApp`},
		{".gitmodules", `[submodule "a"]`},
		{".styluaignore", `# skip vendor`},
		{"main.wxs", `<Wix xmlns="http://schemas.microsoft.com/wix/2006/wi" />`},
		{".envrc", `if has nix; then # setup`},
		{".licenseignore", `*.md`},
		{".unacceptablelanguageignore", `# skip generated`},
		{".swift-format", `{"indentation": {"spaces": 2}}`},
		{".npmrc", `ignore-scripts=true`},
		{".cshtml", `<h2>@ViewData["Title"]</h2>`},
		{".swcrc", `{"jsc": {"target": "es2020"}}`},
		{".prettierrc", `{"singleQuote": true}`},
		{".clang-format", `BasedOnStyle: Google`},
		{".clang-tidy", `Checks: modernize-use-trailing-return-type`},
		{".cmake-format", `format:`},
		{".sublime-syntax", `name: C++`},
		{".bazelrc", `build --proto_compiler=protoc`},
		{".bazelignore", `e2e/`},
	} {
		if spans := h.Line(tc.file, tc.line); len(spans) == 0 {
			t.Fatalf("expected non-empty spans for %s (%q)", tc.file, tc.line)
		}
	}
	// Chroma TextWhitespace must not emit colored whitespace-only spans on .graphql.
	gql := `type Query { id: ID! }`
	for _, sp := range h.Line("schema.graphql", gql) {
		if strings.TrimSpace(gql[sp.Start:sp.End]) == "" {
			t.Fatalf("unexpected colored whitespace span %q (#%06x) in GraphQL", gql[sp.Start:sp.End], sp.FG.Hex())
		}
	}
}

func TestElixirHeredocsAndChromaTypeNamespaceRemap(t *testing.T) {
	h := New("github-dark")
	pal := Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x91, 0x98, 0xa1),
	}
	h.SetPalette(pal)

	// 1. Elixir @moduledoc """...""" heredoc keeps string coloring across lines.
	opener := `  @moduledoc """`
	_, st1 := h.LineState("lib/plug.ex", opener, StateNormal)
	if st1 != StatePyTripleDouble {
		t.Fatalf("expected Elixir heredoc opener to enter StatePyTripleDouble, got %v", st1)
	}
	if ns := h.NextLexState("lib/plug.ex", opener, StateNormal); ns != st1 {
		t.Fatalf("NextLexState mismatch on Elixir opener: %v != %v", ns, st1)
	}
	cont := `  The Plug specification and helpers.`
	sp2, st2 := h.LineState("lib/plug.ex", cont, st1)
	if st2 != StatePyTripleDouble || len(sp2) != 1 || sp2[0].Start != 0 || sp2[0].End != len(cont) || sp2[0].FG != pal.String {
		t.Fatalf("expected Elixir heredoc continuation colored as single String span, got st=%v spans=%+v", st2, sp2)
	}
	if ns := h.NextLexState("lib/plug.ex", cont, st1); ns != st2 {
		t.Fatalf("NextLexState mismatch on Elixir continuation: %v != %v", ns, st2)
	}
	// Closing line with trailing code highlights heredoc portion as String and code after it normally.
	closer := `  """ <> "more"`
	sp3, st3 := h.LineState("lib/plug.ex", closer, st2)
	if st3 != StateNormal || len(sp3) < 2 || sp3[0].End != len(`  """`) || sp3[0].FG != pal.String {
		t.Fatalf("expected Elixir heredoc closer to return StateNormal and color closing quotes String, got st=%v spans=%+v", st3, sp3)
	}
	if ns := h.NextLexState("lib/plug.ex", closer, st2); ns != st3 {
		t.Fatalf("NextLexState mismatch on Elixir closer: %v != %v", ns, st3)
	}
	// Single-quoted charlist heredoc and ?" codepoint guard.
	if got := h.NextLexState("test.exs", `  @doc '''`, StateNormal); got != StatePyTripleSingle {
		t.Fatalf("expected Elixir ''' opener to enter StatePyTripleSingle, got %v", got)
	}
	if got := h.NextLexState("test.exs", `  sep = ?" ; """`, StateNormal); got != StatePyTripleDouble {
		t.Fatalf("expected Elixir ?\" codepoint literal not to swallow heredoc opener, got %v", got)
	}
	if got := h.NextLexState("test.exs", `  """one-liner"""`, StateNormal); got != StateNormal {
		t.Fatalf("expected Elixir single-line heredoc to stay StateNormal, got %v", got)
	}
	// Cached StateNormal opener line must still return StatePyTripleDouble on second call.
	if _, stAgain := h.LineState("lib/plug.ex", opener, StateNormal); stAgain != StatePyTripleDouble {
		t.Fatalf("expected cached Elixir opener to preserve StatePyTripleDouble, got %v", stAgain)
	}

	// 2. Chroma NameClass maps to pal.Type (#ffa657, not older #f0883e) in Elixir, Swift, GraphQL, Proto.
	for _, tc := range []struct{ file, line, wantTok string }{
		{"lib/plug.ex", `  defmodule Plug.Conn do`, "Plug.Conn"},
		{"cmd.swift", `public struct ParsableCommand: Decodable {`, "ParsableCommand"},
		{"schema.graphql", `type Query { user(id: ID!): User }`, "Query"},
		{"msg.proto", `message Person { repeated string emails = 1; }`, "Person"},
	} {
		found := false
		for _, sp := range h.Line(tc.file, tc.line) {
			if tc.line[sp.Start:sp.End] == tc.wantTok {
				if sp.FG != pal.Type {
					t.Fatalf("%s: expected %q colored pal.Type (#%06x), got #%06x", tc.file, tc.wantTok, pal.Type.Hex(), sp.FG.Hex())
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: token %q not found in spans for %q", tc.file, tc.wantTok, tc.line)
		}
	}

	// 3. Chroma NameNamespace maps to pal.FG (not red keyword color) in Kotlin.
	// Note: adjacent pal.FG whitespace (" ") merges with the namespace span.
	for _, tc := range []struct{ file, line, wantTok string }{
		{"Adapter.kt", `package com.squareup.moshi`, "com.squareup.moshi"},
		{"Adapter.kt", `import com.squareup.moshi.JsonAdapter`, "com.squareup.moshi.JsonAdapter"},
	} {
		idx := strings.Index(tc.line, tc.wantTok)
		found := false
		for _, sp := range h.Line(tc.file, tc.line) {
			if sp.Start <= idx && idx+len(tc.wantTok) <= sp.End {
				if sp.FG != pal.FG {
					t.Fatalf("%s: expected %q colored pal.FG (#%06x), got #%06x", tc.file, tc.wantTok, pal.FG.Hex(), sp.FG.Hex())
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: token %q not found in spans for %q", tc.file, tc.wantTok, tc.line)
		}
	}

	// 4. Raw Elixir sigil heredocs (~S""", ~C''') treat backslashes literally so \""" closes.
	rawOpen := `  @doc ~S"""`
	_, rSt1 := h.LineState("lib/raw.ex", rawOpen, StateNormal)
	if rSt1 == StateNormal {
		t.Fatalf("expected ~S\"\"\" opener to enter heredoc state")
	}
	rawClose := `  path\"""`
	rSp2, rSt2 := h.LineState("lib/raw.ex", rawClose, rSt1)
	if rSt2 != StateNormal || len(rSp2) != 1 || rSp2[0].FG != pal.String || rSp2[0].End != len(rawClose) {
		t.Fatalf("expected ~S\"\"\" heredoc to close after literal \\\"\"\", got st=%v spans=%+v", rSt2, rSp2)
	}
	if ns := h.NextLexState("lib/raw.ex", rawClose, rSt1); ns != StateNormal {
		t.Fatalf("NextLexState mismatch on raw Elixir closer: got %v want StateNormal", ns)
	}
	rawCOpen := h.NextLexState("lib/raw.ex", `  @doc ~C'''`, StateNormal)
	if got := h.NextLexState("lib/raw.ex", `  x\'''`, rawCOpen); got != StateNormal {
		t.Fatalf("expected ~C''' heredoc to close after literal \\''', got %v", got)
	}
	if got := h.NextLexState("lib/raw.ex", `  ~S"""a\"""`, StateNormal); got != StateNormal {
		t.Fatalf("expected single-line ~S\"\"\"a\\\"\"\" to close and stay StateNormal, got %v", got)
	}
	// Lowercase ~s""" still escapes backslash before """.
	escOpen := h.NextLexState("lib/raw.ex", `  @doc ~s"""`, StateNormal)
	if got := h.NextLexState("lib/raw.ex", `  escaped\"""`, escOpen); got != escOpen {
		t.Fatalf("expected lowercase ~s\"\"\" to keep backslash escaping, got %v want %v", got, escOpen)
	}

	// 5. Elixir closer immediately followed by a pal.String token merges into a single span.
	adjClose := `""""more"`
	adjSp, adjSt := h.LineState("lib/plug.ex", adjClose, StatePyTripleDouble)
	if adjSt != StateNormal || len(adjSp) != 1 || adjSp[0].Start != 0 || adjSp[0].End != len(adjClose) || adjSp[0].FG != pal.String {
		t.Fatalf("expected adjacent pal.String on Elixir closer line to merge into 1 span, got st=%v spans=%+v", adjSt, adjSp)
	}

	// 6. Chroma KeywordType maps to pal.Type (#ffa657, not pal.Keyword #ff7b72).
	protoLine := `message Person { repeated string emails = 1; }`
	foundProtoType := false
	for _, sp := range h.Line("msg.proto", protoLine) {
		if protoLine[sp.Start:sp.End] == "string" {
			if sp.FG != pal.Type {
				t.Fatalf("msg.proto: expected KeywordType 'string' colored pal.Type (#%06x), got #%06x", pal.Type.Hex(), sp.FG.Hex())
			}
			foundProtoType = true
		}
	}
	if !foundProtoType {
		t.Fatalf("msg.proto: token 'string' not found in spans")
	}
}

func TestChromaV3IteratorPanicRecovery(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	it := func(yield func(chroma.Token) bool) {
		if !yield(chroma.Token{Type: chroma.Keyword, Value: "defmodule"}) {
			return
		}
		panic("simulated mid-stream regexp2 timeout")
	}
	spans := h.collectChromaSpansLocked(it, len("defmodule Foo"))
	if len(spans) != 1 || spans[0].Start != 0 || spans[0].End != len("defmodule") || spans[0].FG != pal.Keyword {
		t.Fatalf("expected partial span preserved after recovered Chroma v3 iterator panic, got %+v", spans)
	}
}
