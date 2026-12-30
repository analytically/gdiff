package highlight

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestCLexerLinuxKernelIdioms(t *testing.T) {
	pal := Palette{
		FG: 1, Muted: 2, Accent: 3, Keyword: 4, Type: 5,
		Func: 6, String: 7, Number: 8, Warning: 9, Error: 10, Comment: 11,
	}
	h := New("github-dark-default")
	h.SetPalette(pal)

	expectTok := func(file, line, tok string, wantFG tcell.Color) {
		t.Helper()
		spans := h.Line(file, line)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == wantFG {
				return
			}
		}
		t.Fatalf("%s: token %q in %q expected FG=%v, got spans=%+v", file, tok, line, wantFG, spans)
	}
	forbidFG := func(file, line, tok string, badFG tcell.Color) {
		t.Helper()
		spans := h.Line(file, line)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == badFG {
				t.Fatalf("%s: token %q in %q must not have FG=%v, got spans=%+v", file, tok, line, badFG, spans)
			}
		}
	}

	// 1. Pure C (.c) must not highlight C++ or GPU/shader barewords as keywords.
	cDecl := `static int probe(struct device *device, void *private, u8 *in, u8 *out, u32 *buffer)`
	expectTok("drv.c", cDecl, "static", pal.Keyword)
	expectTok("drv.c", cDecl, "struct", pal.Keyword)
	expectTok("drv.c", cDecl, "u8", pal.Type)
	expectTok("drv.c", cDecl, "u32", pal.Type)
	for _, ident := range []string{"device", "private", "in", "out", "buffer"} {
		forbidFG("drv.c", cDecl, ident, pal.Keyword)
	}

	cVars := `int new = 0, class = 1, local = 2, global = 3, thread = 4, layout = 5, template = 6, override = 7, final = 8, kernel = 9;`
	for _, ident := range []string{"new", "class", "local", "global", "thread", "layout", "template", "override", "final", "kernel"} {
		forbidFG("drv.c", cVars, ident, pal.Keyword)
	}
	forbidFG("drv.c", `goto out;`, "out", pal.Keyword)
	forbidFG("drv.c", `out:`, "out", pal.Keyword)
	forbidFG("drv.c", `v4l2_std_id std; int half = len / 2;`, "std", pal.Type)
	forbidFG("drv.c", `v4l2_std_id std; int half = len / 2;`, "half", pal.Type)

	// Pure C (.c) does not have C++11 R"( raw strings — including inside [[...]] attributes.
	if st := h.NextLexState("drv.c", `const char *p = R"(hello`, StateNormal); st != StateNormal {
		t.Fatalf("drv.c must not enter stateRawString on R\"(, got %v", st)
	}
	if _, st := h.LineState("drv.c", `const char *p = R"(hello`, StateNormal); st != StateNormal {
		t.Fatalf("drv.c LineState must not enter stateRawString on R\"(, got %v", st)
	}
	cAttrRaw := `[[a(R"(x"y)")]] /* open`
	if gotNext, gotLine := h.NextLexState("drv.c", cAttrRaw, StateNormal), func() LexState { _, s := h.LineState("drv.c", cAttrRaw, StateNormal); return s }(); gotNext != gotLine || gotNext != StateNormal {
		t.Fatalf("drv.c [[...]] with R\"( parity mismatch: NextLexState=%v LineState=%v (want StateNormal)", gotNext, gotLine)
	}

	// 2. Headers (.h) and C++ (.cpp) must not highlight shader barewords, and must suppress
	//    keywords/types after '.' or '->' and after struct/union/enum tags.
	hStruct := `struct device *dev; struct class *cls; struct thread *t; struct export *e;`
	for _, tag := range []string{"device", "class", "thread", "export"} {
		forbidFG("dev.h", hStruct, tag, pal.Keyword)
	}
	expectTok("dev.h", `struct __attribute__((packed)) hdr { __le32 magic; };`, "__attribute__", pal.Keyword)
	expectTok("dev.h", `struct __attribute__((packed)) hdr { __le32 magic; };`, "__le32", pal.Type)

	memberLine := `dev->private = obj.class; val.u64 = reg->u32; .new = init_fn, .out = buf;`
	for _, f := range []string{"drv.c", "dev.h", "engine.cpp"} {
		forbidFG(f, memberLine, "private", pal.Keyword)
		forbidFG(f, memberLine, "class", pal.Keyword)
		forbidFG(f, memberLine, "new", pal.Keyword)
		forbidFG(f, memberLine, "out", pal.Keyword)
		forbidFG(f, memberLine, "u64", pal.Type)
		forbidFG(f, memberLine, "u32", pal.Type)
	}

	// 3. Multiline macro stringification (#lock, #expr, #__type) must not be treated as a preprocessor directive.
	stringify1 := `	#lock, &__key, LD_WAIT_CONFIG);	\`
	forbidFG("spinlock.h", stringify1, "#lock", pal.Keyword)
	stringify2 := `	#expr, __FILE__, __LINE__, __func__);	\`
	forbidFG("mega_common.h", stringify2, "#expr", pal.Keyword)
	expectTok("mega_common.h", stringify2, "__func__", pal.Number)
	expectTok("mega_common.h", stringify2, "__FILE__", pal.Number)
	stringify3 := `	#__type, #__target, __sel);	\`
	forbidFG("debug.c", stringify3, "#__type", pal.Keyword)

	// Real preprocessor directives still highlight as Keyword.
	expectTok("spinlock.h", `#include <linux/kernel.h>`, "#include", pal.Keyword)
	expectTok("spinlock.h", `#include <linux/kernel.h>`, "<linux/kernel.h>", pal.String)
	expectTok("spinlock.h", `  #  define LOCK_INIT(x) do { } while (0)`, "#  define", pal.Keyword)
	expectTok("spinlock.h", `  #  define LOCK_INIT(x) do { } while (0)`, "LOCK_INIT", pal.Func)
	expectTok("spinlock.h", `#ifdef CONFIG_SMP`, "#ifdef", pal.Keyword)

	// 4. GNU C keywords, C99 __func__, and Linux/POSIX/ISO C types.
	gnuLine := `__extension__ __asm__ __volatile__("" : : : "memory"); __auto_type p = (__typeof__(x))0;`
	for _, kw := range []string{"__extension__", "__asm__", "__volatile__", "__auto_type", "__typeof__"} {
		expectTok("arch.c", gnuLine, kw, pal.Keyword)
	}
	gnuLine2 := `static __inline void f(int *__restrict a, __const__ __signed__ int b) { __label__ done; __thread int tls; }`
	for _, kw := range []string{"__inline", "__restrict", "__const__", "__signed__", "__label__", "__thread"} {
		expectTok("arch.c", gnuLine2, kw, pal.Keyword)
	}
	typesLine := `u8 a; u16 b; u32 c; u64 d; s8 e; s16 f; s32 g; s64 h; __u32 u; __s64 s; __le16 le; __be64 be; va_list ap; u_long ul;`
	for _, ty := range []string{"u8", "u16", "u32", "u64", "s8", "s16", "s32", "s64", "__u32", "__s64", "__le16", "__be64", "va_list", "u_long"} {
		expectTok("types.c", typesLine, ty, pal.Type)
	}

	// 5. C++ (.cpp/.h) and Shader (.cl/.metal/.glsl) dialects remain accurate.
	cppLine := `enum class Mode { A }; class Impl : public Base { public: virtual void run() override; std::thread th; std::vector<float4> v; };`
	for _, kw := range []string{"enum", "class", "public", "virtual", "override"} {
		expectTok("engine.cpp", cppLine, kw, pal.Keyword)
	}
	for _, ty := range []string{"std", "thread", "vector", "float4"} {
		expectTok("engine.cpp", cppLine, ty, pal.Type)
	}
	expectTok("engine.cpp", `p->template cast<int>(); x.operator+(y);`, "template", pal.Keyword)
	expectTok("engine.cpp", `p->template cast<int>(); x.operator+(y);`, "operator", pal.Keyword)
	forbidFG("engine.cpp", `int out = 0, device = 1, buffer = 2, local = 3;`, "out", pal.Keyword)
	forbidFG("engine.cpp", `int out = 0, device = 1, buffer = 2, local = 3;`, "device", pal.Keyword)
	forbidFG("engine.cpp", `int out = 0, device = 1, buffer = 2, local = 3;`, "buffer", pal.Keyword)
	forbidFG("engine.cpp", `int out = 0, device = 1, buffer = 2, local = 3;`, "local", pal.Keyword)

	shaderLine := `kernel void f(global const half *in, device float *out, thread float *tmp)`
	for _, kw := range []string{"kernel", "global", "in", "device", "out", "thread"} {
		expectTok("gemm.metal", shaderLine, kw, pal.Keyword)
	}
	expectTok("gemm.metal", shaderLine, "half", pal.Type)
}

func TestCPPLexerBasaltIdioms(t *testing.T) {
	pal := Palette{
		FG: 1, Muted: 2, Accent: 3, Keyword: 4, Type: 5,
		Func: 6, String: 7, Number: 8, Warning: 9, Error: 10, Comment: 11,
	}
	h := New("github-dark-default")
	h.SetPalette(pal)

	expectTok := func(file, line, tok string, wantFG tcell.Color) {
		t.Helper()
		spans := h.Line(file, line)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && sp.FG == wantFG {
				return
			}
		}
		t.Fatalf("%s: token %q in %q expected FG=%v, got spans=%+v", file, tok, line, wantFG, spans)
	}

	// 1. CUDA C++ qualifiers found across basalt (.cu / .cuh).
	cudaLine := `__global__ __cluster_dims__(2, 1, 1) void gemm(const __grid_constant__ Params p); __constant__ float lut[64]; struct __align__(16) Vec {};`
	for _, kw := range []string{"__global__", "__cluster_dims__", "__grid_constant__", "__constant__", "__align__"} {
		expectTok("ops.cu", cudaLine, kw, pal.Keyword)
	}

	// 2. C++11 R"""(...)""" (quotes in delimiter) and multiline custom-delimiter raw strings.
	singleTriple := `const char* s = R"""({"foo": "bar"})""";`
	expectTok("schema_test.cpp", singleTriple, `R"""({"foo": "bar"})"""`, pal.String)

	openTriple := `const char* s = R"""({`
	sp1, st1 := h.LineState("schema_test.cpp", openTriple, StateNormal)
	if gotNext := h.NextLexState("schema_test.cpp", openTriple, StateNormal); gotNext != st1 {
		t.Fatalf("R\"\"\"( opener parity mismatch: line=%v next=%v", st1, gotNext)
	}
	if st1 == StateNormal || st1.base() != stateRawString {
		t.Fatalf("expected R\"\"\"( to enter custom stateRawString, got %v (spans=%+v)", st1, sp1)
	}
	// Bare )" inside R"""( must NOT close it.
	spMid, stMid := h.LineState("schema_test.cpp", `  "expr": "a )"`, st1)
	if gotNext := h.NextLexState("schema_test.cpp", `  "expr": "a )"`, st1); gotNext != stMid || stMid != st1 {
		t.Fatalf("bare )\" must not close R\"\"\"(: line=%v next=%v want=%v", stMid, gotNext, st1)
	}
	if len(spMid) != 1 || spMid[0].FG != pal.String {
		t.Fatalf("expected whole continuation line in R\"\"\"( to be String, got %+v", spMid)
	}
	closeTriple := `})""", int x = 1;`
	sp2, st2 := h.LineState("schema_test.cpp", closeTriple, stMid)
	if gotNext := h.NextLexState("schema_test.cpp", closeTriple, stMid); gotNext != st2 || st2 != StateNormal {
		t.Fatalf("R\"\"\"( closer parity mismatch: line=%v next=%v", st2, gotNext)
	}
	if len(sp2) < 2 || closeTriple[sp2[0].Start:sp2[0].End] != `})"""` || sp2[0].FG != pal.String {
		t.Fatalf("expected }) \"\"\" closing span as String, got %+v", sp2)
	}

	// Custom alphanumeric delimiter R"json(...)json" across multiple lines.
	_, jst1 := h.LineState("cfg.cpp", `auto s = R"json({`, StateNormal)
	if gotNext := h.NextLexState("cfg.cpp", `auto s = R"json({`, StateNormal); gotNext != jst1 || jst1.base() != stateRawString {
		t.Fatalf("R\"json( opener failed: line=%v next=%v", jst1, gotNext)
	}
	_, jstMid := h.LineState("cfg.cpp", `  "a": ")notjson"`, jst1)
	if jstMid != jst1 {
		t.Fatalf("wrong delimiter must not close R\"json(, got %v", jstMid)
	}
	_, jst2 := h.LineState("cfg.cpp", `})json";`, jstMid)
	if gotNext := h.NextLexState("cfg.cpp", `})json";`, jstMid); gotNext != jst2 || jst2 != StateNormal {
		t.Fatalf("R\"json( closer failed: line=%v next=%v", jst2, gotNext)
	}

	// 3. Templated function calls & CUDA kernel launches (including templated kernel launches).
	tplLine := `auto p = dalloc<float>(n); auto q = std::make_unique<Node>(x); auto u = std::bit_cast<uint32_t>(f); gemm<<<grid, block>>>(p, q); quantize_kernel<128, 4><<<grid, block>>>(p);`
	for _, fn := range []string{"dalloc", "make_unique", "bit_cast", "gemm", "quantize_kernel"} {
		expectTok("ops.cu", tplLine, fn, pal.Func)
	}
	// Known std:: types and PascalCase types with <...>(...) remain Type, not Func.
	expectTok("ops.cpp", `auto v = std::vector<int>(10); auto m = MyTensor<float>(n);`, "vector", pal.Type)
	expectTok("ops.cpp", `auto v = std::vector<int>(10); auto m = MyTensor<float>(n);`, "MyTensor", pal.Type)

	// 4. Standard C++ std:: scoped types found in basalt.
	stdLine := `std::mt19937 rng; std::ifstream in; std::error_code ec; std::exception ex; std::recursive_mutex mu;`
	for _, ty := range []string{"mt19937", "ifstream", "error_code", "exception", "recursive_mutex"} {
		expectTok("engine.cpp", stdLine, ty, pal.Type)
	}

	// 5. Template call edge cases (bit-shifts, comparisons, char/string literals, negative cases)
	//    plus prefixed raw/normal strings, printf verbs, and attribute paren-map coverage.
	tplEdge := `launch<1 << 4>(x); tag<'>'>(y); wrap<">>">(z); check<(N >= 4)>(w);`
	for _, fn := range []string{"launch", "tag", "wrap", "check"} {
		expectTok("ops.cu", tplEdge, fn, pal.Func)
	}
	for _, noFn := range []string{
		`if (a<b && c>(d)) {}`,
		`if (a<b || c>(d)) {}`,
		`int x = a<b; int y = c>(d);`,
		`foo<a { b }>(x)`,
		`foo<a // >(x)`,
		`foo<a /* >(x) */`,
		`foo<a)>(x)`,
		`a<<b; a<=b;`,
	} {
		spans := h.Line("ops.cpp", noFn)
		for _, sp := range spans {
			tok := noFn[sp.Start:sp.End]
			if (tok == "a" || tok == "foo") && sp.FG == pal.Func {
				t.Fatalf("unexpected Func highlight for %q in %q: %+v", tok, noFn, spans)
			}
		}
	}

	// Prefixed C++ raw strings, invalid raw delimiters, and prefixed string/char literals.
	prefRaw := `LR"(a)" uR"(b)" UR"(c)" u8R"(d)" L"wide" u"u16" U"u32" u8"utf8" u8'x'`
	for _, tok := range []string{`LR"(a)"`, `uR"(b)"`, `UR"(c)"`, `u8R"(d)"`} {
		expectTok("str.cpp", prefRaw, tok, pal.String)
	}
	for _, pfx := range []string{"L", "u", "U", "u8"} {
		expectTok("str.cpp", prefRaw, pfx, pal.Keyword)
	}
	// Invalid raw string delimiter (space or backslash before '(') must not enter stateRawString.
	if st := h.NextLexState("str.cpp", `R"bad delim(foo`, StateNormal); st != StateNormal {
		t.Fatalf("invalid raw delim with space must not enter stateRawString, got %v", st)
	}
	if _, st := h.LineState("str.cpp", `R"bad\delim(foo`, StateNormal); st != StateNormal {
		t.Fatalf("invalid raw delim with backslash must not enter stateRawString, got %v", st)
	}

	// Printf format verbs (flags, dynamic width/prec, length modifiers, %%, %10f guard, trailing %).
	fmtLine := `printf("%#08llx %+*.*f %% %hhd %td %jd %Lf %10f %5.2f %q %", a, b, c, d, e, f, g, h);`
	for _, verb := range []string{"%#08llx", "%+*.*f", "%%", "%hhd", "%td", "%jd", "%Lf", "%5.2f"} {
		expectTok("fmt.c", fmtLine, verb, pal.Warning)
	}
	for _, notVerb := range []string{"%10f", "%q"} {
		for _, sp := range h.Line("fmt.c", fmtLine) {
			if fmtLine[sp.Start:sp.End] == notVerb && sp.FG == pal.Warning {
				t.Fatalf("did not expect %q to highlight as printf verb", notVerb)
			}
		}
	}

	// Preprocessor defined(), #include "..." parity, #define parity, and scoped non-call template types.
	expectTok("hdr.h", `#if defined(CONFIG_SMP) && !defined(CONFIG_UP)`, "defined", pal.Keyword)
	expectTok("hdr.hpp", `ns::my_template<int> val;`, "my_template", pal.Type)
	if st := h.NextLexState("hdr.h", `#include "foo/*bar.h"`, StateNormal); st != StateNormal {
		t.Fatalf("#include \"foo/*bar.h\" must return StateNormal, got %v", st)
	}
	if st := h.NextLexState("hdr.h", `#define MY_MACRO(x) "/* ok" /* open`, StateNormal); st != stateBlockComment {
		t.Fatalf("#define with trailing /* open must enter stateBlockComment, got %v", st)
	}
	// Template call scanner edge cases: escaped quote in literal, nested template args, limit exit.
	expectTok("ops.cpp", `wrap<"\"\"">(x); nested<Foo<int>>(y);`, "wrap", pal.Func)
	expectTok("ops.cpp", `wrap<"\"\"">(x); nested<Foo<int>>(y);`, "nested", pal.Func)

	// Nested C++ templates closing with `>>>` must NOT be mis-highlighted as CUDA launch chevrons,
	// while real `<<<...>>>` launches still highlight both chevrons as Bold Keyword.
	nestedTpl := `std::vector<std::vector<std::vector<int>>> v; foo<Bar<Baz<int>>>(x);`
	for _, sp := range h.Line("tpl.cpp", nestedTpl) {
		if nestedTpl[sp.Start:sp.End] == ">>>" && sp.FG == pal.Keyword {
			t.Fatalf("nested template closer >>> in %q must not highlight as CUDA chevron Keyword: %+v", nestedTpl, h.Line("tpl.cpp", nestedTpl))
		}
	}
	expectTok("tpl.cpp", nestedTpl, "foo", pal.Func)
	cudaLaunch := `gemm<<<grid, block>>>(std::vector<std::vector<std::vector<int>>>{});`
	expectTok("ops.cu", cudaLaunch, "<<<", pal.Keyword)
	expectTok("ops.cu", cudaLaunch, ">>>", pal.Keyword)
	kwChevrons := 0
	for _, sp := range h.Line("ops.cu", cudaLaunch) {
		if cudaLaunch[sp.Start:sp.End] == ">>>" && sp.FG == pal.Keyword {
			kwChevrons++
		}
	}
	if kwChevrons != 1 {
		t.Fatalf("expected exactly 1 >>> CUDA chevron Keyword in %q, got %d", cudaLaunch, kwChevrons)
	}

	// Markdown ```cpp fence preserves R"""(...)""" multiline state via reserved ID 1.
	_, mdCpp := h.LineState("README.md", "```cpp", StateNormal)
	_, mdCpp1 := h.LineState("README.md", `auto s = R"""({`, mdCpp)
	spMdCpp2, mdCpp2 := h.LineState("README.md", `  "k": "v"`, mdCpp1)
	if len(spMdCpp2) != 1 || spMdCpp2[0].FG != pal.String {
		t.Fatalf("expected ```cpp fence R\"\"\"( continuation to highlight String, got %+v", spMdCpp2)
	}
	_, mdCpp3 := h.LineState("README.md", `})""";`, mdCpp2)
	_, _, _, mdCppSub3 := unpackMarkdownFenceState(mdCpp3)
	if mdCppSub3 != StateNormal {
		t.Fatalf("expected }) \"\"\" in ```cpp fence to return to StateNormal sub-state, got %v", mdCppSub3)
	}

	// Pathological 5+ [[ attributes triggering precomputeCPPParenMap with strings, chars, comments, and R"(")" raw string.
	pathAttr := `[[a(1) [[b(2) [[c(3) [[d("x\"" /* c */ 'a') [[e(R"(")")]] /* open`
	spPath, stPath := h.LineState("attr.cpp", pathAttr, StateNormal)
	if gotNext := h.NextLexState("attr.cpp", pathAttr, StateNormal); gotNext != stPath || stPath != stateBlockComment {
		t.Fatalf("precomputeCPPParenMap with R\"(\")\" parity mismatch: line=%v next=%v", stPath, gotNext)
	}
	foundAttrE := false
	for _, sp := range spPath {
		if pathAttr[sp.Start:sp.End] == `[[e(R"(")")]]` && sp.FG == pal.Accent {
			foundAttrE = true
		}
	}
	if !foundAttrE {
		t.Fatalf("expected [[e(R\"(\")\")]] to highlight as Accent after precomputeCPPParenMap, got %+v", spPath)
	}
	// Also exercise precomputeCPPParenMap hitting // comment, unclosed /* comment, and unclosed R"(.
	pathAttrCmt := `[[a(1) [[b(2) [[c(3) [[d(4) // ]]`
	if _, st := h.LineState("attr.cpp", pathAttrCmt, StateNormal); st != StateNormal {
		t.Fatalf("expected StateNormal for unclosed [[ with // ]], got %v", st)
	}
	pathAttrBlk := `[[a(1) [[b(2) [[c(3) [[d(4) /* ]]`
	if _, st := h.LineState("attr.cpp", pathAttrBlk, StateNormal); st != stateBlockComment {
		t.Fatalf("expected stateBlockComment for unclosed [[ with /* ]], got %v", st)
	}
	pathAttrRawOpen := `[[a(1) [[b(2) [[c(3) [[d(4) R"( ]]`
	if _, st := h.LineState("attr.cpp", pathAttrRawOpen, StateNormal); st != stateRawString {
		t.Fatalf("expected stateRawString for unclosed [[ with R\"( ]], got %v", st)
	}
	// C/C++ string escape variants (\x, \u, \U, octal, UTF-8 escaped char) via scanGoStringEscape.
	escLine := `const char *s = "\x1b\u0041\U0001F600\033\λ\n";`
	for _, esc := range []string{`\x1b`, `\u0041`, `\U0001F600`, `\033`, `\λ`, `\n`} {
		expectTok("esc.c", escLine, esc, pal.Warning)
	}
	// Unclosed long template-like expression exercises the 128-byte bound in isFollowedByTemplateCall.
	longTpl := `foo<` + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" + `>(x)`
	for _, sp := range h.Line("ops.cpp", longTpl) {
		if longTpl[sp.Start:sp.End] == "foo" && sp.FG == pal.Func {
			t.Fatalf("expected >128-byte template args to fall back cleanly without panic")
		}
	}
}
