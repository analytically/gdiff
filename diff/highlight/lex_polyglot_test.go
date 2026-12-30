package highlight

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestSOTAFastLexAllLanguagesAndStates(t *testing.T) {
	pal := Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xe0, 0xaf, 0x68),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x8b, 0x94, 0x9e),
	}
	h := New("github-dark")
	h.SetPalette(pal)

	expectTok := func(file, line, tok string, wantFG tcell.Color) {
		t.Helper()
		spans := h.Line(file, line)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == wantFG {
				return
			}
		}
		var dump []string
		for _, sp := range spans {
			dump = append(dump, line[sp.Start:sp.End]+":"+sp.FG.String())
		}
		t.Fatalf("%s: expected token %q with FG=%v in %q; got %v", file, tok, wantFG, line, dump)
	}

	// 1. Go: leading-dot float, generic type params, legacy +build, generic decl, escapes/verbs.
	expectTok("a.go", "// +build darwin,arm64", "// +build", pal.Keyword)
	expectTok("a.go", "func Scale[T ~float64](x T) T { return x * .25e-2 }", "Scale", pal.Func)
	expectTok("a.go", "func Scale[T ~float64](x T) T { return x * .25e-2 }", "T", pal.Type)
	expectTok("a.go", "func Scale[T ~float64](x T) T { return x * .25e-2 }", "float64", pal.Type)
	expectTok("a.go", "func Scale[T ~float64](x T) T { return x * .25e-2 }", ".25e-2", pal.Number)

	// 2. C++ / CUDA: [[nodiscard]], <<<grid, block>>>, R"delim(...)delim", std::vector, printf %zu.
	cppLine := `[[nodiscard]] std::vector<__nv_fp8_e4m3> run() { kern<<<grid, blk>>>(R"sql(SELECT "x" /* ok */)sql", "n=%zu\n"); }`
	expectTok("k.cu", cppLine, "[[nodiscard]]", pal.Accent)
	expectTok("k.cu", cppLine, "vector", pal.Type)
	expectTok("k.cu", cppLine, "__nv_fp8_e4m3", pal.Type)
	expectTok("k.cu", cppLine, "<<<", pal.Keyword)
	expectTok("k.cu", cppLine, ">>>", pal.Keyword)
	expectTok("k.cu", cppLine, `R"sql(SELECT "x" /* ok */)sql"`, pal.String)
	expectTok("k.cu", cppLine, "%zu", pal.Warning)

	// Multiline C++ R"(...)" state.
	_, cSt := h.LineState("k.cpp", `const char* q = R"(SELECT *`, StateNormal)
	if cSt != stateRawString {
		t.Fatalf("expected C++ multiline R\"( to enter stateRawString, got %v", cSt)
	}
	cSp2, cSt2 := h.LineState("k.cpp", `FROM users)"; int y = 1;`, cSt)
	if cSt2 != StateNormal || len(cSp2) < 2 || cSp2[0].FG != pal.String {
		t.Fatalf("expected C++ R\"(...) closer to return StateNormal, got st=%v spans=%+v", cSt2, cSp2)
	}

	// 3. Rust: #[derive(...)], u64/usize primitive types, println! macro, r#"..."# raw string, format {x:?}.
	rsLine := `#[derive(Debug)] pub fn dump(n: u64) { let raw = r#"hi "world" /* ok */"#; println!("n={n:#x}\n"); }`
	expectTok("lib.rs", rsLine, "#[derive(Debug)]", pal.Accent)
	expectTok("lib.rs", rsLine, "u64", pal.Type)
	expectTok("lib.rs", rsLine, `r#"hi "world" /* ok */"#`, pal.String)
	expectTok("lib.rs", rsLine, "println!", pal.Func)
	expectTok("lib.rs", rsLine, "{n:#x}", pal.Warning)

	_, rSt := h.LineState("lib.rs", `let s = r#"multi`, StateNormal)
	if rSt != rustRawStateForHashes(1) {
		t.Fatalf("expected Rust r#\" opener to enter rustRawStateForHashes(1), got %v", rSt)
	}
	_, rSt2 := h.LineState("lib.rs", `end"#;`, rSt)
	if rSt2 != StateNormal {
		t.Fatalf("expected Rust \"# closer to return StateNormal, got %v", rSt2)
	}
	_, rSt3 := h.LineState("lib.rs", `let s = r###"multi "## still open`, StateNormal)
	if rSt3 != rustRawStateForHashes(3) {
		t.Fatalf("expected Rust r###\" opener to enter rustRawStateForHashes(3), got %v", rSt3)
	}
	_, rSt4 := h.LineState("lib.rs", `end"###;`, rSt3)
	if rSt4 != StateNormal {
		t.Fatalf("expected Rust \"### closer to return StateNormal, got %v", rSt4)
	}

	// 4. JS / TS / TSX: regex literal with quotes, template ${expr}, JSX component & attributes.
	tsLine := "const re = /foo \"bar\" \\/\\*/gi; const msg = `hi ${user.count + 1}`; return <Card title=\"ok\" active={true} />;"
	expectTok("App.tsx", tsLine, `/foo "bar" \/\*/gi`, pal.Warning)
	expectTok("App.tsx", tsLine, "${", pal.Accent)
	expectTok("App.tsx", tsLine, "1", pal.Number)
	expectTok("App.tsx", tsLine, "Card", pal.Type)
	expectTok("App.tsx", tsLine, "title", pal.Func)

	// 5. Python: @decorator, f-string {x:.2f}, builtin types/funcs, raw r"""path\""" closer.
	pyLine := `@app.get("/items") def list_items(self, limit: int) -> list[str]: return [f"item={limit:.2f}\n" for _ in range(limit)]`
	expectTok("api.py", pyLine, "@app.get", pal.Accent)
	expectTok("api.py", pyLine, "self", pal.Accent)
	expectTok("api.py", pyLine, "int", pal.Type)
	expectTok("api.py", pyLine, "list", pal.Type)
	expectTok("api.py", pyLine, "str", pal.Type)
	expectTok("api.py", pyLine, "range", pal.Warning)
	expectTok("api.py", pyLine, `\n`, pal.Warning)
	if got := h.NextLexState("api.py", `pat = re.compile(r"\"#\"")`, StateNormal); got != StateNormal {
		t.Fatalf("expected raw Python r\"\\\"#\\\"\" to close cleanly without leaking comment/string state, got %v", got)
	}
	if got := h.NextLexState("api.py", `doc = r"""has \" escaped"""`, StateNormal); got != StateNormal {
		t.Fatalf("expected raw Python r\"\"\"...\"\"\" to close on same line, got %v", got)
	}

	// 6. Zig: arbitrary bit-width u7 / i24, @"escaped", @import.
	zigLine := `const std = @import("std"); pub fn pack(x: u7, y: i24) void { _ = @"a-b"; }`
	expectTok("main.zig", zigLine, "@import", pal.Func)
	expectTok("main.zig", zigLine, "u7", pal.Type)
	expectTok("main.zig", zigLine, "i24", pal.Type)
	expectTok("main.zig", zigLine, `@"a-b"`, pal.Func)

	// 7. Kotlin & Swift: raw """path\""", $interp / \(interp), #"raw"#, $0.
	if got := h.NextLexState("App.kt", `val re = """\d+\"""`, StateNormal); got != StateNormal {
		t.Fatalf("expected Kotlin raw triple string ending in \\\"\"\" to close, got %v", got)
	}
	expectTok("App.kt", `fun <T> `+"`fetch user`"+`(id: String) = "hi $id and ${id.length}"`, "`fetch user`", pal.Func)
	expectTok("App.kt", `fun <T> `+"`fetch user`"+`(id: String) = "hi $id and ${id.length}"`, "$id", pal.Accent)
	expectTok("App.swift", `let s = "count=\(items.count)" + #"raw "ok""#; items.map { $0.id }`, `\(`, pal.Accent)
	expectTok("App.swift", `let s = "count=\(items.count)" + #"raw "ok""#; items.map { $0.id }`, `#"raw "ok""#`, pal.String)
	expectTok("App.swift", `let s = "count=\(items.count)" + #"raw "ok""#; items.map { $0.id }`, "$0", pal.Accent)

	// 8. Ruby: def self.perform, %w[...], /regex/, "hi #{name}".
	rbLine := `def self.perform(tags = %i[fast safe]) return "hi #{tags.first}" if name =~ /\A[a-z]+\z/i end`
	expectTok("job.rb", rbLine, "self", pal.Keyword)
	expectTok("job.rb", rbLine, "perform", pal.Func)
	expectTok("job.rb", rbLine, "%i[fast safe]", pal.Number)
	expectTok("job.rb", rbLine, "#{", pal.Accent)
	expectTok("job.rb", rbLine, `/\A[a-z]+\z/i`, pal.Warning)

	// 9. SQL & Protobuf: Postgres ::type cast, $$...$$ multiline, rpc method name.
	sqlLine := `SELECT COALESCE(payload::jsonb, '{}'::custom_type), CURRENT_TIMESTAMP FROM [dbo].[events]`
	expectTok("q.sql", sqlLine, "COALESCE", pal.Func)
	expectTok("q.sql", sqlLine, "::", pal.Keyword)
	expectTok("q.sql", sqlLine, "jsonb", pal.Type)
	expectTok("q.sql", sqlLine, "custom_type", pal.Type)
	expectTok("q.sql", sqlLine, "CURRENT_TIMESTAMP", pal.Func)
	expectTok("q.sql", sqlLine, "[dbo]", pal.Type)
	_, sqlSt := h.LineState("q.sql", "CREATE FUNCTION f() RETURNS void AS $$", StateNormal)
	if sqlSt != stateSQLDollarQuote {
		t.Fatalf("expected SQL $$ opener to enter stateSQLDollarQuote, got %v", sqlSt)
	}
	_, sqlSt2 := h.LineState("q.sql", "$$ LANGUAGE sql;", sqlSt)
	if sqlSt2 != StateNormal {
		t.Fatalf("expected SQL $$ closer to return StateNormal, got %v", sqlSt2)
	}
	expectTok("a.proto", `rpc StreamItems (SearchReq) returns (stream SearchResp) [deprecated = true];`, "StreamItems", pal.Func)
	expectTok("a.proto", `rpc StreamItems (SearchReq) returns (stream SearchResp) [deprecated = true];`, "deprecated", pal.Func)

	// 10. Markdown (zero-regex), HTML multiline tag, CSS, JSONC, YAML, TOML, HCL, Shell, Nix, Dockerfile, ASM, SASS.
	expectTok("README.md", "Check ~~old~~ and _clean_ emphasis, ![logo](a.png), <https://example.com>, keep snake_case_ok", "old", pal.Muted)
	for _, sp := range h.Line("README.md", "keep snake_case_ok plain") {
		t.Fatalf("did not expect snake_case_ok italicized in Markdown, got %+v", sp)
	}
	_, htmlSt := h.LineState("App.vue", `<Button`, StateNormal)
	if htmlSt != stateHTMLTag {
		t.Fatalf("expected multiline <Button opener to enter stateHTMLTag, got %v", htmlSt)
	}
	htmlSp2, htmlSt2 := h.LineState("App.vue", `  @click="save" :disabled="busy">`, htmlSt)
	if htmlSt2 != StateNormal || len(htmlSp2) < 3 {
		t.Fatalf("expected multiline HTML tag closer to highlight attrs and return StateNormal, got st=%v spans=%+v", htmlSt2, htmlSp2)
	}
	expectTok("a.scss", `&[data-theme="dark"] { margin-top: -0.75rem; background: url(https://cdn/bg.png); }`, "&", pal.Keyword)
	expectTok("a.scss", `&[data-theme="dark"] { margin-top: -0.75rem; background: url(https://cdn/bg.png); }`, "data-theme", pal.Func)
	expectTok("a.scss", `&[data-theme="dark"] { margin-top: -0.75rem; background: url(https://cdn/bg.png); }`, "-0.75rem", pal.Number)
	expectTok("a.scss", `&[data-theme="dark"] { margin-top: -0.75rem; background: url(https://cdn/bg.png); }`, "https://cdn/bg.png", pal.String)
	expectTok("a.jsonc", `{"key": "a\nb", "neg": -1.5e-3} /* note */`, `\n`, pal.Warning)
	expectTok("a.jsonc", `{"key": "a\nb", "neg": -1.5e-3} /* note */`, "-1.5e-3", pal.Number)
	expectTok("ci.yml", `"on": { push: &def { ref: ${{ github.sha }} } }`, `"on"`, pal.Func)
	expectTok("ci.yml", `"on": { push: &def { ref: ${{ github.sha }} } }`, "&def", pal.Accent)
	expectTok("ci.yml", `"on": { push: &def { ref: ${{ github.sha }} } }`, "${{ github.sha }}", pal.Accent)
	expectTok("cfg.toml", `ui.display.mode = "split\n" # dotted`, "ui.display.mode", pal.Func)
	expectTok("main.tf", `bucket = "prod-${var.region}-logs"`, "${", pal.Accent)
	expectTok("main.tf", `bucket = "prod-${var.region}-logs"`, "var", pal.Type)
	expectTok("run.sh", `FOO="hi ${USER:-guest} $(uname -s)" printf --verbose`, "FOO", pal.Func)
	expectTok("run.sh", `FOO="hi ${USER:-guest} $(uname -s)" printf --verbose`, "${USER:-guest}", pal.Accent)
	expectTok("run.sh", `FOO="hi ${USER:-guest} $(uname -s)" printf --verbose`, "$(uname -s)", pal.Accent)
	expectTok("run.sh", `FOO="hi ${USER:-guest} $(uname -s)" printf --verbose`, "--verbose", pal.Type)
	_, nixSt := h.LineState("flake.nix", `script = ''`, StateNormal)
	if nixSt != stateNixMultilineString {
		t.Fatalf("expected Nix '' opener to enter stateNixMultilineString, got %v", nixSt)
	}
	nixSp2, nixSt2 := h.LineState("flake.nix", `  echo ${pkgs.hello}''`, nixSt)
	if nixSt2 != StateNormal || len(nixSp2) < 3 {
		t.Fatalf("expected Nix '' closer with ${...} to return StateNormal, got st=%v spans=%+v", nixSt2, nixSp2)
	}
	expectTok("Dockerfile", "# syntax=docker/dockerfile:1", "# syntax=", pal.Keyword)
	_, dkSt := h.LineState("Dockerfile", `RUN apt-get update \`, StateNormal)
	if dkSt != stateDockerCont {
		t.Fatalf("expected Dockerfile trailing backslash to enter stateDockerCont, got %v", dkSt)
	}
	dkSp2, dkSt2 := h.LineState("Dockerfile", `  user add app`, dkSt)
	if dkSt2 != StateNormal {
		t.Fatalf("expected Dockerfile continuation end to return StateNormal, got %v", dkSt2)
	}
	for _, sp := range dkSp2 {
		if strings.EqualFold("  user add app"[sp.Start:sp.End], "user") && sp.Bold {
			t.Fatalf("did not expect 'user' on RUN continuation line highlighted as bold USER instruction: %+v", dkSp2)
		}
	}
	expectTok("avx512.s", "\tVFMADD231PS Z0, Z1, Z2 {k1}{z}", "{k1}", pal.Accent)
	expectTok("kernel.sass", "\t@!P0 FFMA R4, R8, UR2, RZ;", "P0", pal.Type)
	expectTok("kernel.sass", "\t@!P0 FFMA R4, R8, UR2, RZ;", "R4", pal.Type)
	expectTok("kernel.sass", "\t@!P0 FFMA R4, R8, UR2, RZ;", "UR2", pal.Type)
	expectTok("kernel.sass", "\t@!P0 FFMA R4, R8, UR2, RZ;", "RZ", pal.Type)
	expectTok(".gitattributes", "*.go diff=golang eol=lf", "diff", pal.Func)
	expectTok(".gitattributes", "*.go diff=golang eol=lf", "golang", pal.String)
}

func TestRound1ReviewRegressions(t *testing.T) {
	pal := Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xe0, 0xaf, 0x68),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x8b, 0x94, 0x9e),
	}
	h := New("github-dark")
	h.SetPalette(pal)

	findTok := func(file, line, tok string) (Span, bool) {
		for _, sp := range h.Line(file, line) {
			if line[sp.Start:sp.End] == tok {
				return sp, true
			}
		}
		return Span{}, false
	}

	// 1. Multi-byte UTF-8 escape sequence must never split UTF-8 codepoint boundaries.
	for _, f := range []string{"a.go", "a.c", "a.ts", "a.py", "a.java", "a.json", "a.toml"} {
		ln := `x = "\é"`
		for _, sp := range h.Line(f, ln) {
			if sp.Start == 6 || sp.End == 6 {
				t.Fatalf("%s: span split multi-byte UTF-8 char \\é at byte 6: %+v", f, sp)
			}
		}
	}

	// 2. ColorDefault ("bw"/"mono" themes): attribute-free ColorDefault spans must be omitted,
	// while bold/italic/underline spans with ColorDefault are preserved.
	bwH := New("bw")
	bwH.SetPalette(Palette{}) // all tcell.ColorDefault
	for _, sp := range bwH.Line("a.go", `func Foo(x int) string { return "hi" } // comment`) {
		if sp.FG == tcell.ColorDefault && !sp.Bold && !sp.Italic && !sp.Underline {
			t.Fatalf("bw theme emitted no-op ColorDefault span that could clobber diff ink: %+v", sp)
		}
	}
	mdBW := bwH.Line("README.md", "# Heading with **bold** and *italic*")
	if len(mdBW) == 0 {
		t.Fatalf("expected Markdown bold/italic spans preserved in bw palette")
	}

	// 3. dockerfile.go (Go source file) vs Dockerfile.prod / go.Dockerfile routing & cache key isolation.
	if sp, ok := findTok("pkg/dockerfile/dockerfile.go", "func Parse() error { return nil }", "func"); !ok || sp.FG != pal.Keyword {
		t.Fatalf("expected pkg/dockerfile/dockerfile.go to highlight as Go source, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("Dockerfile.prod", "FROM golang:1.23 AS builder", "FROM"); !ok || sp.FG != pal.Keyword || !sp.Bold {
		t.Fatalf("expected Dockerfile.prod FROM to highlight as Dockerfile instruction, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("go.Dockerfile", "FROM alpine:3.20", "FROM"); !ok || sp.FG != pal.Keyword || !sp.Bold {
		t.Fatalf("expected go.Dockerfile FROM to highlight as Dockerfile instruction, got ok=%v sp=%+v", ok, sp)
	}
	// Dockerfile empty line ends stateDockerCont; comment inside continuation keeps stateDockerCont.
	if got := h.NextLexState("Dockerfile", "", stateDockerCont); got != StateNormal {
		t.Fatalf("expected empty line in Dockerfile to terminate stateDockerCont, got %v", got)
	}
	if got := h.NextLexState("Dockerfile", "  # mid-run comment", stateDockerCont); got != stateDockerCont {
		t.Fatalf("expected comment line inside Dockerfile continuation to preserve stateDockerCont, got %v", got)
	}

	// 4. O(N) bounded nested interpolation depth across JS, Swift, Ruby, HCL, Nix.
	deepJS := "`" + strings.Repeat("${`", 512) + "x" + strings.Repeat("`}", 512) + "`"
	_ = h.Line("a.ts", deepJS)
	deepSwift := `"` + strings.Repeat(`\( "`, 512) + "x" + strings.Repeat(`" )`, 512) + `"`
	_ = h.Line("a.swift", deepSwift)
	deepHCL := `"` + strings.Repeat(`${"`, 512) + "x" + strings.Repeat(`"}`, 512) + `"`
	_ = h.Line("a.tf", deepHCL)

	// 5. Go regressions: 0x1e+offset, multiplication vs pointer selector, type assertions, generic struct fields.
	if sp, ok := findTok("a.go", "y := 0x1e+offset", "0x1e"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected 0x1e hex literal without eating +offset, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "area := 2*math.Pi + 2 * math.E", "Pi"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected 2*math.Pi value selector highlighted in Number color, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "var mu *sync.Mutex", "Mutex"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected pointer type *sync.Mutex highlighted in Type color, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "f, ok := w.(http.Flusher)", "Flusher"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected w.(http.Flusher) type assertion highlighted in Type color, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "fn := func(x int) pkg.Option[string] { return c.Val }", "Option"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected anonymous func return pkg.Option highlighted in Type color, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "fn := func(x int) pkg.Option[string] { return c.Val }", "Val"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected anonymous func body c.Val highlighted in Number color, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "\tVal atomic.Pointer[pkg.Config]", "Val"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected generic struct field name Val highlighted in Number color, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.go", "\tVal atomic.Pointer[pkg.Config]", "Config"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected generic struct field type arg pkg.Config highlighted in Type color, got ok=%v sp=%+v", ok, sp)
	}

	// 6. C / Rust / JS / Python / ASM / PTX regressions.
	if got := h.NextLexState("a.cpp", `#include <foo/*bar.h>`, StateNormal); got != StateNormal {
		t.Fatalf("expected #include <foo/*bar.h> not to leak block comment, got %v", got)
	}
	if got := h.NextLexState("a.cpp", `[[ /* attr comment */ nodiscard ]] int x;`, StateNormal); got != StateNormal {
		t.Fatalf("expected [[ /* ... */ ]] to stay StateNormal, got %v", got)
	}
	if got := h.NextLexState("a.cpp", `[[ /* open comment ]]`, StateNormal); got != stateBlockComment {
		t.Fatalf("expected [[ /* open comment ]] to enter stateBlockComment, got %v", got)
	}
	if got := h.NextLexState("a.rs", `let lt = 'r; let s = "open`, StateNormal); got != StateNormal {
		t.Fatalf("expected Rust lifetime 'r before unclosed string not to misparse, got %v", got)
	}
	if got := h.NextLexState("a.rs", `#[ /* open ]`, StateNormal); got != stateBlockComment {
		t.Fatalf("expected Rust #[ /* open ] to enter stateBlockComment, got %v", got)
	}
	if got := h.NextLexState("a.tsx", `const y = x.in / a; /* open`, StateNormal); got != stateBlockComment {
		t.Fatalf("expected JS property x.in / a not to start regex over /* open, got %v", got)
	}
	if sp, ok := findTok("a.tsx", `return <div sep={"}"} label="ok" />;`, "label"); !ok || sp.FG != pal.Func {
		t.Fatalf("expected JSX attribute after sep={\"}\"} highlighted as Func, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.py", `k = type(x)`, "type"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected Python builtin type(x) highlighted as Type, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.py", `type Point = tuple[float, float]`, "type"); !ok || sp.FG != pal.Keyword {
		t.Fatalf("expected Python 3.12 'type Point =' highlighted as Keyword, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.s", "1: movq [16+rbx], %rax", "rbx"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected ASM register rbx inside [16+rbx] highlighted as Type, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.ptx", ".visible .func (.param .b32 retval) my_func(.param .u64 ptr)", "my_func"); !ok || sp.FG != pal.Func {
		t.Fatalf("expected PTX .func (.param ...) my_func highlighted as Func, got ok=%v sp=%+v", ok, sp)
	}

	// 7. SQL, Swift, Kotlin, HTML/Svelte, CSS, HCL, TOML, YAML, JSON, Shell, Nix, Ruby, Proto, Markdown.
	if got := h.NextLexState("q.sql", "SELECT [col/*name] FROM t", StateNormal); got != StateNormal {
		t.Fatalf("expected SQL bracketed [col/*name] not to enter stateBlockComment, got %v", got)
	}
	if got := h.NextLexState("a.swift", `let s = "hi \("/*not*/")" /* open`, StateNormal); got != stateBlockComment {
		t.Fatalf("expected Swift string inside \\(...) not to eat /* open, got %v", got)
	}
	if got := h.NextLexState("a.kt", "/* outer /* nested */ still open", StateNormal); got != stateBlockComment {
		t.Fatalf("expected Kotlin nested /* /* */ to remain in stateBlockComment, got %v", got)
	}
	if sp, ok := findTok("a.kt", "fun User.toSlug(): String = name", "toSlug"); !ok || sp.FG != pal.Func {
		t.Fatalf("expected Kotlin extension function receiver fun User.toSlug() highlighted as Func, got ok=%v sp=%+v", ok, sp)
	}
	if got := h.NextLexState("a.svelte", "{#if count > 0}", StateNormal); got != StateNormal {
		t.Fatalf("expected Svelte {#if ...} not to enter stateHTMLTag, got %v", got)
	}
	if sp, ok := findTok("a.css", `.a { color: red; } .b:hover { display: flex; }`, ".b"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected second CSS rule selector .b on same line highlighted as Type, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.css", `.a { content: "{"; } .b { color: blue; }`, "color"); !ok || sp.FG != pal.Type {
		t.Fatalf("expected CSS brace inside string literal not to corrupt rule state, got ok=%v sp=%+v", ok, sp)
	}
	if got := h.NextLexState("a.css", `a { background: url(https://cdn.example.com/a.png); } /* open`, StateNormal); got != stateBlockComment {
		t.Fatalf("expected CSS url(https://...) not to swallow trailing /* open as // comment, got %v", got)
	}
	if sp, ok := findTok("a.json", "  [8080, 8443]", "8080"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected JSON multiline array numbers highlighted, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.toml", `fmt = "%Y-%m-%d"`, `"%Y-%m-%d"`); !ok || sp.FG != pal.String {
		t.Fatalf("expected quoted TOML date format string highlighted as String, not Number, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.toml", `[target.'cfg(unix)'.dependencies] # table`, `[target.'cfg(unix)'.dependencies]`); !ok || sp.FG != pal.Type || !sp.Bold {
		t.Fatalf("expected TOML table header with quoted segment highlighted, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.toml", `cfg.'unix'.enabled = true`, `'unix'`); !ok || sp.FG != pal.Func {
		t.Fatalf("expected TOML dotted key quoted segment highlighted as Func, got ok=%v sp=%+v", ok, sp)
	}
	if got := h.NextLexState("a.toml", `arr = [1 # ] """`, StateNormal); got != StateNormal {
		t.Fatalf("expected TOML comment inside [...] not to trigger triple-quote state, got %v", got)
	}
	if sp, ok := findTok("a.yaml", "  - - name: build", "name"); !ok || sp.FG != pal.Func {
		t.Fatalf("expected nested YAML sequence '- - name: build' key highlighted, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("a.yaml", "image_tag: 1.22-alpine", "1.22-alpine"); ok && sp.FG == pal.Number {
		t.Fatalf("did not expect YAML unquoted string 1.22-alpine highlighted as Number: %+v", sp)
	}
	if sp, ok := findTok("a.sh", "DIR=in", "in"); ok && sp.FG == pal.Keyword {
		t.Fatalf("did not expect shell variable value DIR=in highlighted as Keyword: %+v", sp)
	}
	if sp, ok := findTok("a.proto", "  string message = 1;", "message"); ok && sp.FG == pal.Keyword {
		t.Fatalf("did not expect Protobuf field named 'message' highlighted as Keyword: %+v", sp)
	}
	if sp, ok := findTok("README.md", "    # indented code block", "# indented code block"); ok && sp.Bold {
		t.Fatalf("did not expect 4-space indented CommonMark code line highlighted as ATX heading: %+v", sp)
	}
	if sp, ok := findTok("README.md", "See [Diff](https://en.wikipedia.org/wiki/Diff_(utility)) now", "https://en.wikipedia.org/wiki/Diff_(utility)"); !ok || sp.FG != pal.Muted {
		t.Fatalf("expected balanced parentheses in Markdown URL highlighted intact, got ok=%v sp=%+v", ok, sp)
	}
}

func TestRound2ReviewRegressions(t *testing.T) {
	pal := Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xe0, 0xaf, 0x68),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x8b, 0x94, 0x9e),
	}
	h := New("github-dark")
	h.SetPalette(pal)

	assertStateEq := func(file, line string, in, want LexState) {
		t.Helper()
		next := h.NextLexState(file, line, in)
		_, lsNext := h.LineState(file, line, in)
		if next != lsNext {
			t.Fatalf("%s (%q, in=%v): NextLexState=%v != LineState=%v", file, line, in, next, lsNext)
		}
		if next != want {
			t.Fatalf("%s (%q, in=%v): got state=%v, want=%v", file, line, in, next, want)
		}
	}

	findTok := func(file, line, tok string) (Span, bool) {
		for _, sp := range h.Line(file, line) {
			if line[sp.Start:sp.End] == tok {
				return sp, true
			}
		}
		return Span{}, false
	}

	// 1. Python '@' before string prefixes (`a @r"""`, `a @f"{"#"}" """`) and `match (x, y):`.
	assertStateEq("train.py", `a @r"""`, StateNormal, statePyRawTripleDouble)
	assertStateEq("train.py", `a @f"{"#"}" """`, StateNormal, stateTripleDouble)
	if sp, ok := findTok("train.py", "match (x, y):", "match"); !ok || sp.FG != pal.Keyword {
		t.Fatalf("expected Python 'match (x, y):' soft keyword highlighted, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("train.py", "res = match(x)", "match"); !ok || sp.FG != pal.Func {
		t.Fatalf("expected Python call 'match(x)' highlighted as Func, got ok=%v sp=%+v", ok, sp)
	}

	// 2. C++ [[...]] attributes containing C++11 raw strings or C++14 digit separators.
	assertStateEq("engine.cpp", `[[deprecated(R"(" )]]`, StateNormal, stateRawString)
	assertStateEq("engine.cpp", `[[my_attr(1'000) /* ' )]]`, StateNormal, stateBlockComment)

	// 3. Chroma fallback CRLF byte-length preservation & "bw" bold/italic retention.
	crlfLua := "x = 1\r\ny = \"é\""
	for _, sp := range h.Line("script.lua", crlfLua) {
		if sp.Start == 13 || sp.End == 13 {
			t.Fatalf("Chroma CRLF shifted offset and split UTF-8 rune 'é': %+v", sp)
		}
	}
	bwH := New("bw")
	bwH.SetPalette(Palette{})
	if len(bwH.Line("script.lua", "function f() -- comment")) == 0 {
		t.Fatalf("expected Chroma 'bw' theme to preserve bold/italic spans")
	}

	// 4. Go mid-line block-comment close before raw string & field selector.
	goCloseLine := "note */ s := `hello` + cfg.Host"
	goCloseSpans, _ := h.LineState("main.go", goCloseLine, stateBlockComment)
	foundRawStr, foundHostSel := false, false
	for _, sp := range goCloseSpans {
		tok := goCloseLine[sp.Start:sp.End]
		if tok == "`hello`" && sp.FG == pal.String {
			foundRawStr = true
		}
		if tok == "Host" && sp.FG == pal.Number {
			foundHostSel = true
		}
	}
	if !foundRawStr || !foundHostSel {
		t.Fatalf("expected mid-line Go comment close to keep raw string String (%v) and cfg.Host Number (%v): %+v", foundRawStr, foundHostSel, goCloseSpans)
	}

	// 5. CSS url(...) LineState == NextLexState equivalence across prefixed tokens, units, and selectors.
	assertStateEq("t.css", "$url(http://a); /*", StateNormal, StateNormal)
	assertStateEq("t.css", ".url(http://a) {} /*", StateNormal, stateBlockComment)
	assertStateEq("t.css", "a { x: #aurl(http://a) /*", StateNormal, stateBlockComment)
	assertStateEq("t.css", "url(a'b) '){}'/*", StateNormal, StateNormal)

	// 6. Kotlin & Swift multiline nested /* /* */ */ block comments with depth payload.
	depth2 := stateBlockComment | (1 << 8)
	assertStateEq("R.kt", "/* outer /* inner", StateNormal, depth2)
	assertStateEq("R.kt", "still inside", depth2, depth2)
	assertStateEq("R.kt", "inner */ still outer", depth2, stateBlockComment)
	assertStateEq("R.kt", "outer */ val x = 1", stateBlockComment, StateNormal)
	assertStateEq("V.swift", "/* outer /* inner", StateNormal, depth2)
	assertStateEq("V.swift", "inner */ outer */ let x = 1", depth2, StateNormal)

	// 7. Nix, Kotlin, Ruby, Swift nested string interpolations.
	assertStateEq("flake.nix", `x = "hello ${"/*"}"`, StateNormal, StateNormal)
	assertStateEq("flake.nix", `x = ''script ${"''"} tail''`, StateNormal, StateNormal)
	assertStateEq("R.kt", `val s = "outer ${"inner ${"}"}"} /* open"`, StateNormal, StateNormal)
	assertStateEq("V.swift", `let s = "val = \(#")"#)" /* open`, StateNormal, stateBlockComment)
	if sp, ok := findTok("job.rb", `msg = "outer #{ "inner #{"}"}" } tail" + 1`, "1"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected Ruby nested #{...} string to close cleanly before '+ 1', got ok=%v sp=%+v", ok, sp)
	}

	// 8. Shell heredoc opener immunity to quotes inside "${...}" / "$(...)" and nested-paren arithmetic.
	assertStateEq("run.sh", `echo "${FOO:-"<<EOF"}"`, StateNormal, StateNormal)
	assertStateEq("run.sh", `out="$(grep "<<EOF" file)"`, StateNormal, StateNormal)
	assertStateEq("run.sh", `mask=$(( (1 + (offset)) << shift ))`, StateNormal, StateNormal)

	// 9. SQL REPLACE keyword vs REPLACE(...) function call, Java non-sealed, HCL var.count / \$${, Markdown \| & ***bold-italic***.
	if sp, ok := findTok("q.sql", "CREATE OR REPLACE VIEW v AS SELECT REPLACE(name, 'a', 'b')", "REPLACE"); !ok || sp.FG != pal.Keyword {
		t.Fatalf("expected first SQL REPLACE in CREATE OR REPLACE highlighted as Keyword, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("Shape.java", "public non-sealed class Circle extends Shape {}", "non-sealed"); !ok || sp.FG != pal.Keyword {
		t.Fatalf("expected Java 'non-sealed' highlighted as Keyword, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("main.tf", "x = var.count + var.string", "count"); ok && sp.FG == pal.Keyword {
		t.Fatalf("did not expect HCL attribute var.count highlighted as Keyword: %+v", sp)
	}
	if sp, ok := findTok("README.md", "| `string \\| number` | ok |", "`string \\| number`"); !ok || sp.FG != pal.Number {
		t.Fatalf("expected Markdown GFM escaped pipe inside table cell preserved, got ok=%v sp=%+v", ok, sp)
	}
	if sp, ok := findTok("README.md", "Check ***bold-italic*** text", "*bold-italic*"); !ok || !sp.Bold || !sp.Italic {
		t.Fatalf("expected Markdown ***bold-italic*** to carry both Bold and Italic, got ok=%v sp=%+v", ok, sp)
	}

	// 10. O(N) linear scaling checks on formerly quadratic unclosed delimiter sequences.
	_, _ = h.LineState("lib.rs", strings.Repeat("#[", 20000), StateNormal)
	_, _ = h.LineState("app.tsx", strings.Repeat("/[", 20000), StateNormal)
	_, _ = h.LineState("app.tsx", strings.Repeat("(<a ", 15000), StateNormal)
	_ = h.Line("engine.cpp", strings.Repeat("[[", 2000))
	_ = h.Line("main.go", strings.Repeat("a[", 2000))
	_ = h.Line("ci.yml", "/usr/local/"+strings.Repeat("a", 4000))
	_ = h.Line("cfg.toml", strings.Repeat("a.", 2000))
	_ = h.Line("README.md", strings.Repeat("*a ", 1300))
	_ = h.Line("README.md", strings.Repeat("[", 4000))
	_ = h.Line("App.svelte", strings.Repeat("{:a ", 1000))
	_ = h.Line("theme.css", strings.Repeat("}(", 2000))
	_ = h.Line("job.rb", strings.Repeat("%(", 2000))
	_ = h.Line(".gitignore", strings.Repeat("[", 4000))

	// 11. Exact bijection check between zero-hash lookupGoIdent and goIdentMap.
	for k, want := range goIdentMap {
		if got := lookupGoIdent(k); got != want {
			t.Fatalf("lookupGoIdent(%q) = %d, want %d", k, got, want)
		}
	}
	for _, nonKw := range []string{"", "a", "Context", "Errorf", "fallthroug", "fallthroughs", "interfaces"} {
		if got := lookupGoIdent(nonKw); got != goTokNone {
			t.Fatalf("lookupGoIdent(%q) = %d, want goTokNone", nonKw, got)
		}
	}
}

func TestPolyglotMarkdownFencesAndHTMLScriptStyle(t *testing.T) {
	pal := Palette{
		FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
		Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
		Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
		Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72),
		Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57),
		Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff),
		String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff),
		Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff),
		Warning: tcell.NewRGBColor(0xe0, 0xaf, 0x68),
		Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
		Comment: tcell.NewRGBColor(0x8b, 0x94, 0x9e),
	}
	h := New("github-dark")
	h.SetPalette(pal)

	step := func(file, line string, in LexState) ([]Span, LexState) {
		t.Helper()
		wantNext := h.NextLexState(file, line, in)
		spans, gotNext := h.LineState(file, line, in)
		if gotNext != wantNext {
			t.Fatalf("%s (%q, in=%v): LineState=%v != NextLexState=%v", file, line, in, gotNext, wantNext)
		}
		return spans, gotNext
	}
	hasTok := func(line string, spans []Span, tok string, wantFG tcell.Color) bool {
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == wantFG {
				return true
			}
		}
		return false
	}

	// 1. Raw Markdown fenced code block (```golang) with nested Go multiline block comment.
	_, mdSt := step("README.md", "```golang", StateNormal)
	if mdSt.base() != stateMarkdownFence {
		t.Fatalf("expected ```golang to enter stateMarkdownFence, got %v", mdSt)
	}
	ln1 := "func Add(a, b int) int { /* multi"
	sp1, mdSt := step("README.md", ln1, mdSt)
	if !hasTok(ln1, sp1, "func", pal.Keyword) || !hasTok(ln1, sp1, "Add", pal.Func) || !hasTok(ln1, sp1, "/* multi", pal.Comment) {
		t.Fatalf("expected Go tokens highlighted inside Markdown fence, got %+v", sp1)
	}
	ln2 := "still comment */ return a + b }"
	sp2, mdSt := step("README.md", ln2, mdSt)
	if !hasTok(ln2, sp2, "still comment */", pal.Comment) || !hasTok(ln2, sp2, "return", pal.Keyword) {
		t.Fatalf("expected nested Go block comment closer & return highlighted inside fence, got %+v", sp2)
	}
	_, mdSt = step("README.md", "```", mdSt)
	if mdSt != StateNormal {
		t.Fatalf("expected closing ``` to return StateNormal, got %v", mdSt)
	}

	// 4-backtick outer fence ignores 3-backtick inner line; tilde ~~~sql tracks $$...$$; ```dockerfile clears continuation on blank line.
	_, st4 := step("README.md", "````rust", StateNormal)
	_, st4 = step("README.md", "```", st4)
	if st4.base() != stateMarkdownFence {
		t.Fatalf("expected 3-backtick line not to close 4-backtick fence, got %v", st4)
	}
	_, st4 = step("README.md", "`````", st4)
	if st4 != StateNormal {
		t.Fatalf("expected 5-backtick closer to close 4-backtick fence, got %v", st4)
	}
	_, dkMd := step("README.md", "```dockerfile", StateNormal)
	_, dkMd = step("README.md", `RUN apt-get update \`, dkMd)
	_, dkMd = step("README.md", "", dkMd)
	dkSp, _ := step("README.md", "USER app", dkMd)
	if !hasTok("USER app", dkSp, "USER", pal.Keyword) {
		t.Fatalf("expected blank line inside ```dockerfile fence to end RUN continuation and highlight USER: %+v", dkSp)
	}

	// 2. HTML / Vue / Svelte <script> and <style> polyglot blocks (single-line, multiline, multiline tag opener, self-closing).
	inlineHTML := `<script>export const count: number = 42;</script><div class="ok">hi</div>`
	inlSp, inlSt := step("App.vue", inlineHTML, StateNormal)
	if inlSt != StateNormal || !hasTok(inlineHTML, inlSp, "const", pal.Keyword) || !hasTok(inlineHTML, inlSp, "number", pal.Type) || !hasTok(inlineHTML, inlSp, "42", pal.Number) || !hasTok(inlineHTML, inlSp, "div", pal.Keyword) {
		t.Fatalf("expected inline <script> TS + trailing <div> highlighted cleanly, st=%v spans=%+v", inlSt, inlSp)
	}
	if _, selfSt := step("index.html", `<script src="/bundle.js" />`, StateNormal); selfSt != StateNormal {
		t.Fatalf("expected self-closing <script ... /> to stay StateNormal, got %v", selfSt)
	}
	_, vSt := step("App.vue", `<script`, StateNormal)
	if vSt != stateHTMLScriptTag {
		t.Fatalf("expected multiline <script opener to enter stateHTMLScriptTag, got %v", vSt)
	}
	_, vSt = step("App.vue", `  setup lang="ts">`, vSt)
	if vSt.base() != stateHTMLScript {
		t.Fatalf("expected <script ...> close to enter stateHTMLScript, got %v", vSt)
	}
	tsBody := "const msg = `hello ${user.name}`; /* open"
	tsSp, vSt := step("App.vue", tsBody, vSt)
	if !hasTok(tsBody, tsSp, "const", pal.Keyword) || !hasTok(tsBody, tsSp, "${", pal.Accent) || !hasTok(tsBody, tsSp, "/* open", pal.Comment) {
		t.Fatalf("expected TS inside <script> highlighted, got %+v", tsSp)
	}
	tsClose := "still comment */ export default msg;"
	tsSp2, vSt := step("App.vue", tsClose, vSt)
	if !hasTok(tsClose, tsSp2, "still comment */", pal.Comment) || !hasTok(tsClose, tsSp2, "export", pal.Keyword) {
		t.Fatalf("expected multiline JS comment inside <script> to close and highlight export, got %+v", tsSp2)
	}
	_, vSt = step("App.vue", `</script>`, vSt)
	if vSt != StateNormal {
		t.Fatalf("expected </script> to return StateNormal, got %v", vSt)
	}

	_, sSt := step("App.vue", `<style lang="scss">`, StateNormal)
	if sSt.base() != stateHTMLStyle {
		t.Fatalf("expected <style> to enter stateHTMLStyle, got %v", sSt)
	}
	cssLn := `.card:hover { color: #7aa2f7; /* multi`
	cssSp, sSt := step("App.vue", cssLn, sSt)
	if !hasTok(cssLn, cssSp, ".card", pal.Type) || !hasTok(cssLn, cssSp, "color", pal.Type) || !hasTok(cssLn, cssSp, "#7aa2f7", pal.Number) {
		t.Fatalf("expected SCSS inside <style> highlighted, got %+v", cssSp)
	}
	_, sSt = step("App.vue", `end */ }</style>`, sSt)
	if sSt != StateNormal {
		t.Fatalf("expected </style> to return StateNormal, got %v", sSt)
	}

	// 3. SupportsMultilineState coverage check across all stateful modes.
	for _, f := range []string{"a.go", "README.md", "k.cu", "lib.rs", "main.blood", "app.tsx", "api.py", "q.sql", "A.java", "V.swift", "R.kt", "App.scala", "m.zig", "App.vue", "a.scss", "m.tf", "s.proto", "c.jsonc", "c.toml", "run.sh", "flake.nix", "Dockerfile", "k.s", "k.ptx", "plug.ex"} {
		if !SupportsMultilineState(f) {
			t.Fatalf("expected SupportsMultilineState(%q) == true", f)
		}
	}
	for _, f := range []string{"ci.yml", "job.rb", ".gitignore", ".gitattributes"} {
		if SupportsMultilineState(f) {
			t.Fatalf("expected SupportsMultilineState(%q) == false", f)
		}
	}
}
