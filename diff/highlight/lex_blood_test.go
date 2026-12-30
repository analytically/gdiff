package highlight

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func bloodTestPalette() Palette {
	return Palette{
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
}

func TestBloodNativeLexerTokens(t *testing.T) {
	pal := bloodTestPalette()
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

	// 1. Native detection for .blood files (including package.blood / workspace.blood).
	if got := detectLangPath("src/main.blood", ".blood"); got == langNone {
		t.Fatalf("expected native lexer for .blood, got langNone")
	}
	if got := ResolveFenceLangFile("blood"); got != "fence.blood" {
		t.Fatalf("ResolveFenceLangFile(blood) = %q, want fence.blood", got)
	}
	if got := ResolveLanguageOverride("Blood"); got != "override.blood" {
		t.Fatalf("ResolveLanguageOverride(Blood) = %q, want override.blood", got)
	}
	if got := DetectLangByShebang("#!/usr/bin/env blood"); got != "script.blood" {
		t.Fatalf("DetectLangByShebang(blood) = %q, want script.blood", got)
	}
	if !SupportsMultilineState("main.blood") {
		t.Fatalf("expected SupportsMultilineState(main.blood) == true")
	}

	// 2. Declarations, methods, primitive types, effects (needs/fails), and visibility.
	fnLine := `pub fn Item.total(item: view Item, limit: u64) -> u64 needs { std.sys.Fs } fails { IoError } {`
	expectTok("shop.blood", fnLine, "pub", pal.Keyword)
	expectTok("shop.blood", fnLine, "fn", pal.Keyword)
	expectTok("shop.blood", fnLine, "Item", pal.Type)
	expectTok("shop.blood", fnLine, "total", pal.Func)
	expectTok("shop.blood", fnLine, "view", pal.Keyword)
	expectTok("shop.blood", fnLine, "u64", pal.Type)
	expectTok("shop.blood", fnLine, "needs", pal.Keyword)
	expectTok("shop.blood", fnLine, "Fs", pal.Type)
	expectTok("shop.blood", fnLine, "fails", pal.Keyword)
	expectTok("shop.blood", fnLine, "IoError", pal.Type)

	// Generic function declaration after fn keyword.
	genFn := `pub fn map<T>(xs: view [T]) -> T {`
	expectTok("lib.blood", genFn, "map", pal.Func)
	expectTok("lib.blood", genFn, "view", pal.Keyword)

	// 3. Attributes (@derive, dotted @http.get), services, layers, structs, enums.
	attrLine := `@derive(std.Json, Eq, Show) @http.get(path: "/users/{id}")`
	expectTok("api.blood", attrLine, "@derive", pal.Accent)
	expectTok("api.blood", attrLine, "Json", pal.Type)
	expectTok("api.blood", attrLine, "@http.get", pal.Accent)
	expectTok("api.blood", attrLine, `"/users/{id}"`, pal.String)

	svcLine := `service Users { layer Users.Live: Users { provide MemFs } }`
	expectTok("api.blood", svcLine, "service", pal.Keyword)
	expectTok("api.blood", svcLine, "Users", pal.Type)
	expectTok("api.blood", svcLine, "layer", pal.Keyword)
	expectTok("api.blood", svcLine, "Live", pal.Type)
	expectTok("api.blood", svcLine, "provide", pal.Keyword)
	expectTok("api.blood", svcLine, "MemFs", pal.Type)

	// 4. Control flow, structured concurrency, testing/verification, ownership, constants.
	ctrlLine := `test "race" { scope { fork race defer errdefer match x { .Web => fail none, _ => return true } } }`
	for _, kw := range []string{"test", "scope", "fork", "race", "defer", "errdefer", "match", "fail", "return"} {
		expectTok("t.blood", ctrlLine, kw, pal.Keyword)
	}
	expectTok("t.blood", ctrlLine, "Web", pal.Type)
	expectTok("t.blood", ctrlLine, "none", pal.Number)
	expectTok("t.blood", ctrlLine, "true", pal.Number)

	// 5. Strings, escapes, $$ literal dollar, $ident and ${expr} interpolation, byte strings, char literals.
	strLine := `let msg = "hi $name, cost=$$${item.price + 1}\n"; let raw = b"ok\x00"; let ch = '\n'`
	expectTok("s.blood", strLine, "let", pal.Keyword)
	expectTok("s.blood", strLine, "$name", pal.Accent)
	expectTok("s.blood", strLine, "$$", pal.Warning)
	expectTok("s.blood", strLine, "${", pal.Accent)
	expectTok("s.blood", strLine, "1", pal.Number)
	expectTok("s.blood", strLine, "}", pal.Accent)
	expectTok("s.blood", strLine, `\n`, pal.Warning)
	expectTok("s.blood", strLine, "b", pal.Keyword)
	expectTok("s.blood", strLine, `\x00`, pal.Warning)
	expectTok("s.blood", strLine, `'\n'`, pal.String)

	// Nested string with braces inside ${...} interpolation must not close early.
	nestedInterp := `let s = "out=${fmt("a}b", 42)} end"`
	expectTok("s.blood", nestedInterp, "${", pal.Accent)
	expectTok("s.blood", nestedInterp, "fmt", pal.Func)
	expectTok("s.blood", nestedInterp, `"a}b"`, pal.String)
	expectTok("s.blood", nestedInterp, "42", pal.Number)
	expectTok("s.blood", nestedInterp, "}", pal.Accent)

	// 6. Numbers (hex, bin, oct, underscores, floats, exponents, suffixes, range 1..10).
	numLine := `let a = 0xFF_00 + 0b1010_0101 + 0o755 + 1_024u64 + 1.5e-3_f64 + 0x1e+offset`
	expectTok("n.blood", numLine, "0xFF_00", pal.Number)
	expectTok("n.blood", numLine, "0b1010_0101", pal.Number)
	expectTok("n.blood", numLine, "0o755", pal.Number)
	expectTok("n.blood", numLine, "1_024u64", pal.Number)
	expectTok("n.blood", numLine, "1.5e-3_f64", pal.Number)
	expectTok("n.blood", numLine, "0x1e", pal.Number)

	// 7. Raw identifiers r#type / r#test must NOT highlight as keywords,
	// and raw identifiers in function position highlight as Func.
	rawIdentLine := `let r#test = r#type + 1`
	for _, sp := range h.Line("r.blood", rawIdentLine) {
		tok := rawIdentLine[sp.Start:sp.End]
		if (tok == "test" || tok == "type" || tok == "r#test" || tok == "r#type") && sp.FG == pal.Keyword {
			t.Fatalf("raw identifier %q must not be highlighted as Keyword", tok)
		}
	}
	rawFnLine := `pub fn Item.r#match(x: i64) { r#test(x) }`
	expectTok("r.blood", rawFnLine, "Item", pal.Type)
	expectTok("r.blood", rawFnLine, "r#match", pal.Func)
	expectTok("r.blood", rawFnLine, "r#test", pal.Func)

	// 8. Comments: // and /// are comments, /* is NOT a block comment in Blood.
	cmtLine := `/// doc comment for main`
	cmtSpans := h.Line("c.blood", cmtLine)
	if len(cmtSpans) != 1 || cmtSpans[0].FG != pal.Comment || !cmtSpans[0].Italic {
		t.Fatalf("expected doc comment span, got %+v", cmtSpans)
	}
	if st := h.NextLexState("c.blood", `let x = /* not block`, StateNormal); st != StateNormal {
		t.Fatalf("Blood has no /* block comments; expected StateNormal, got %v", st)
	}

	// 9. Raw strings r"...", r#"..."#, br#"..."# (single-line and multiline).
	rawLine := `let q = r#"hello "world" $not_interp"#; let b = br#"raw\bytes"#`
	expectTok("raw.blood", rawLine, `r#"hello "world" $not_interp"#`, pal.String)
	expectTok("raw.blood", rawLine, `br#"raw\bytes"#`, pal.String)

	_, st1 := h.LineState("raw.blood", `let sql = r##"SELECT * "# still open`, StateNormal)
	if st1 != rustRawStateForHashes(2) {
		t.Fatalf("expected r##\" opener to enter rustRawStateForHashes(2), got %v", st1)
	}
	if got := h.NextLexState("raw.blood", `let sql = r##"SELECT * "# still open`, StateNormal); got != st1 {
		t.Fatalf("NextLexState mismatch on Blood raw string opener: %v != %v", got, st1)
	}
	sp2, st2 := h.LineState("raw.blood", `FROM users"##; return sql`, st1)
	if st2 != StateNormal || len(sp2) < 2 || sp2[0].FG != pal.String || sp2[1].FG != pal.Keyword {
		t.Fatalf("expected Blood raw string closer to return StateNormal and highlight return, got st=%v spans=%+v", st2, sp2)
	}
	if got := h.NextLexState("raw.blood", `FROM users"##; return sql`, st1); got != StateNormal {
		t.Fatalf("NextLexState mismatch on Blood raw string closer: %v != StateNormal", got)
	}

	// 10. Markdown fenced ```blood block with multiline raw string.
	_, mdSt := h.LineState("README.md", "```blood", StateNormal)
	if mdSt.base() != stateMarkdownFence {
		t.Fatalf("expected ```blood to enter stateMarkdownFence, got %v", mdSt)
	}
	mdLine := `pub fn greet(name: str) -> str { "hello, $name" }`
	mdSp, mdSt := h.LineState("README.md", mdLine, mdSt)
	foundPub, foundGreet, foundInterp := false, false, false
	for _, sp := range mdSp {
		tok := mdLine[sp.Start:sp.End]
		if tok == "pub" && sp.FG == pal.Keyword {
			foundPub = true
		}
		if tok == "greet" && sp.FG == pal.Func {
			foundGreet = true
		}
		if tok == "$name" && sp.FG == pal.Accent {
			foundInterp = true
		}
	}
	if !foundPub || !foundGreet || !foundInterp {
		t.Fatalf("expected Blood tokens highlighted inside ```blood fence: pub=%v greet=%v interp=%v spans=%+v", foundPub, foundGreet, foundInterp, mdSp)
	}
	_, mdSt = h.LineState("README.md", "```", mdSt)
	if mdSt != StateNormal {
		t.Fatalf("expected closing ``` to return StateNormal, got %v", mdSt)
	}

	// 11. Shell heredoc <<BLOOD highlights embedded Blood code.
	_, shSt := h.LineState("run.sh", `cat <<'BLOOD' > main.blood`, StateNormal)
	if shSt == StateNormal {
		t.Fatalf("expected shell heredoc <<'BLOOD' to enter heredoc state")
	}
	hdLine := `pub fn main() -> void { let n: i64 = 42 }`
	hdSp, _ := h.LineState("run.sh", hdLine, shSt)
	foundHDPub, foundHDI64 := false, false
	for _, sp := range hdSp {
		tok := hdLine[sp.Start:sp.End]
		if tok == "pub" && sp.FG == pal.Keyword {
			foundHDPub = true
		}
		if tok == "i64" && sp.FG == pal.Type {
			foundHDI64 = true
		}
	}
	if !foundHDPub || !foundHDI64 {
		t.Fatalf("expected Blood tokens highlighted in shell heredoc: pub=%v i64=%v spans=%+v", foundHDPub, foundHDI64, hdSp)
	}
}

func TestBloodEdgeCasesAndManifests(t *testing.T) {
	pal := bloodTestPalette()
	h := New("github-dark")
	h.SetPalette(pal)

	// 1. Escaped $$ before {expr} must NOT open interpolation, and \$ must not interpolate.
	escDollar := `let s = "$${not_interp} \${also_not} \$var"`
	for _, sp := range h.Line("e.blood", escDollar) {
		if sp.FG == pal.Accent {
			t.Fatalf("escaped dollar falsely opened interpolation: %q in %q", escDollar[sp.Start:sp.End], escDollar)
		}
	}

	// 2. Raw string inside ${...} interpolation containing '}' must not prematurely close interpolation.
	rawInInterp := `let s = "v=${r#"}"#} after"`
	foundRaw := false
	foundClose := false
	for _, sp := range h.Line("e.blood", rawInInterp) {
		tok := rawInInterp[sp.Start:sp.End]
		if tok == `r#"}"#` && sp.FG == pal.String {
			foundRaw = true
		}
		if tok == "}" && sp.Start == len(`let s = "v=${r#"}"#`) && sp.FG == pal.Accent {
			foundClose = true
		}
	}
	if !foundRaw || !foundClose {
		t.Fatalf("raw string inside ${...} mislexed: foundRaw=%v foundClose=%v spans=%+v", foundRaw, foundClose, h.Line("e.blood", rawInInterp))
	}

	// 3. UTF-8 rune after backslash escape must not split UTF-8 bytes.
	utf8Esc := `let u = "\日"`
	for _, sp := range h.Line("e.blood", utf8Esc) {
		tok := utf8Esc[sp.Start:sp.End]
		if tok == `\日` && sp.FG != pal.Warning {
			t.Fatalf("expected UTF-8 escape span colored Warning, got %+v", sp)
		}
	}

	// 4. Range literal 1..10 must highlight 1 and 10 separately without eating '..'.
	rangeLine := `for i in 1..10 { let x = b'a' }`
	var nums []string
	foundByteChar := false
	for _, sp := range h.Line("e.blood", rangeLine) {
		tok := rangeLine[sp.Start:sp.End]
		if sp.FG == pal.Number {
			nums = append(nums, tok)
		}
		if tok == `b'a'` && sp.FG == pal.String {
			foundByteChar = true
		}
	}
	if len(nums) != 2 || nums[0] != "1" || nums[1] != "10" || !foundByteChar {
		t.Fatalf("expected 1..10 numbers [1 10] and b'a' string, got nums=%v byteChar=%v", nums, foundByteChar)
	}

	// 5. package.blood and workspace.blood manifest files highlight natively.
	pkgLine := `Package { name: "my_app", caps: [.Fs, .Clock] }`
	foundPkg, foundFs := false, false
	for _, sp := range h.Line("package.blood", pkgLine) {
		tok := pkgLine[sp.Start:sp.End]
		if tok == "Package" && sp.FG == pal.Type {
			foundPkg = true
		}
		if tok == "Fs" && sp.FG == pal.Type {
			foundFs = true
		}
	}
	if !foundPkg || !foundFs {
		t.Fatalf("expected package.blood types highlighted: Package=%v Fs=%v", foundPkg, foundFs)
	}

	// 6. Multiline raw string inside Markdown ```blood fence preserves state cleanly.
	_, mdSt := h.LineState("README.md", "```blood", StateNormal)
	_, mdSt = h.LineState("README.md", `let q = r#"line 1`, mdSt)
	contSp, mdSt := h.LineState("README.md", `line 2 still raw`, mdSt)
	if len(contSp) != 1 || contSp[0].FG != pal.String {
		t.Fatalf("expected multiline raw string continuation inside ```blood fence to highlight String, got %+v", contSp)
	}
	closeSp, mdSt := h.LineState("README.md", `end"#; return q`, mdSt)
	if len(closeSp) < 2 || closeSp[0].FG != pal.String || closeSp[1].FG != pal.Keyword {
		t.Fatalf("expected multiline raw string closer inside ```blood fence to highlight String+Keyword, got %+v", closeSp)
	}
	_, mdSt = h.LineState("README.md", "```", mdSt)
	if mdSt != StateNormal {
		t.Fatalf("expected closing ``` to return StateNormal, got %v", mdSt)
	}

	// 7. Real-world bloodykernel idioms: `shareable` modifier, single-letter service/type `K`,
	//    and contextual `own`/`view`/`scope` not hijacking functions, variables, or struct fields.
	expectTok := func(line, tok string, wantFG tcell.Color) {
		t.Helper()
		spans := h.Line("kern.blood", line)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == wantFG {
				return
			}
		}
		t.Fatalf("token %q in %q expected FG=%v, got spans=%+v", tok, line, wantFG, spans)
	}
	forbidFG := func(line, tok string, badFG tcell.Color) {
		t.Helper()
		spans := h.Line("kern.blood", line)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == badFG {
				t.Fatalf("token %q in %q must not have FG=%v, got spans=%+v", tok, line, badFG, spans)
			}
		}
	}

	svcLine := `shareable extern service K {`
	expectTok(svcLine, "shareable", pal.Keyword)
	expectTok(svcLine, "extern", pal.Keyword)
	expectTok(svcLine, "service", pal.Keyword)
	expectTok(svcLine, "K", pal.Type)

	fnOwn := `@overflow(wrap) @inline fn own(w: World, f: u64) -> bool needs { K, std.Unsafe } { if own(w, f) { true } else { false } }`
	expectTok(fnOwn, "own", pal.Func)
	expectTok(fnOwn, "K", pal.Type)
	forbidFG(fnOwn, "own", pal.Keyword)

	forbidFG(`let own = group_worth(w, x); part * own / n`, "own", pal.Keyword)
	forbidFG(`let g = w.procs[me(w)].own.group`, "own", pal.Keyword)
	forbidFG(`pub struct Wall { scope: u64 = 0, view: u32 = 0 }`, "scope", pal.Keyword)
	forbidFG(`pub struct Wall { scope: u64 = 0, view: u32 = 0 }`, "view", pal.Keyword)
	forbidFG(`if q.scope & what != 0 { w.sp.view = 0 }`, "scope", pal.Keyword)
	forbidFG(`if q.scope & what != 0 { w.sp.view = 0 }`, "view", pal.Keyword)

	// Ownership modifiers and scope blocks still highlight as Keyword in keyword position.
	expectTok(`fn copy(item: view Item, buf: own [u8]) -> view str { scope { work() } }`, "view", pal.Keyword)
	expectTok(`fn copy(item: view Item, buf: own [u8]) -> view str { scope { work() } }`, "own", pal.Keyword)
	expectTok(`fn copy(item: view Item, buf: own [u8]) -> view str { scope { work() } }`, "scope", pal.Keyword)
	expectTok(`let r = scope s { work(s) }`, "scope", pal.Keyword)
	expectTok(`fn f(p: own *u8, t: own (i32, i32)) -> view Item`, "own", pal.Keyword)
	expectTok(`fn f(p: own *u8, t: own (i32, i32)) -> view Item`, "view", pal.Keyword)

	// Contextual soft keywords must NOT trigger in expression/condition positions.
	forbidFG(`if own and ready { return }`, "own", pal.Keyword)
	forbidFG(`if scope { step() }`, "scope", pal.Keyword)
	forbidFG(`if x == scope { step() }`, "scope", pal.Keyword)
	forbidFG(`if x > scope { step() }`, "scope", pal.Keyword)
	forbidFG(`if x + scope { step() }`, "scope", pal.Keyword)
	forbidFG(`while scope { step() }`, "scope", pal.Keyword)
	expectTok(`x => scope { step() }`, "scope", pal.Keyword)
	expectTok(`fn f() -> scope { step() }`, "scope", pal.Keyword)

	// Blood interpolation expression edge cases: @a.b, r#ident, r"...", b"...", b'x', 'x', nested {}, // comment.
	interpEdge := `let s = "${r#type} ${r#"a}"#} ${b"x}"} ${b'}'} ${'{'} ${if a { 1 } else { 2 }} ${"inner}"} ${@http.get fn_call()}"`
	expectTok(interpEdge, "@http.get", pal.Accent)
	expectTok(interpEdge, `"inner}"`, pal.String)
	expectTok(interpEdge, `b'}'`, pal.String)
	expectTok(interpEdge, `'{'`, pal.String)
	if st := h.NextLexState("kern.blood", interpEdge, StateNormal); st != StateNormal {
		t.Fatalf("expected StateNormal for Blood interpEdge, got %v", st)
	}
	for _, parityLine := range []string{
		`let a = b"hello\"\x{41}\u{1F600}\u{12"; let c = b'x'; let d = 'y'; let e = '`,
		`let s = "${ // unclosed comment`,
		`let s = "${r#"unclosed raw`,
		`let s = "${'unclosed}"`,
		`let x = r#type + r#match`,
	} {
		_, stL := h.LineState("kern.blood", parityLine, StateNormal)
		if stN := h.NextLexState("kern.blood", parityLine, StateNormal); stN != stL {
			t.Fatalf("Blood parity mismatch on %q: line=%v next=%v", parityLine, stL, stN)
		}
	}
}
