package highlight

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func scalaTestPalette() Palette {
	return Palette{
		FG:      tcell.ColorWhite,
		Keyword: tcell.ColorRed,
		Type:    tcell.ColorBlue,
		Func:    tcell.ColorPurple,
		String:  tcell.ColorGreen,
		Number:  tcell.ColorYellow,
		Comment: tcell.ColorGray,
		Accent:  tcell.ColorTeal,
		Warning: tcell.ColorOrange,
	}
}

func TestScalaNativeLexerTokens(t *testing.T) {
	pal := scalaTestPalette()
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

	// 1. Native detection across Scala ecosystem extensions, fences, modelines, shebangs.
	for _, path := range []string{"src/Main.scala", "script.sc", "build.sbt", "build.mill"} {
		if got := detectLangPath(path, fastExtLower(path)); got != langScala {
			t.Fatalf("detectLangPath(%q) = %v, want langScala", path, got)
		}
		if !SupportsMultilineState(path) {
			t.Fatalf("SupportsMultilineState(%q) = false, want true", path)
		}
	}
	for _, fence := range []string{"scala", "scala2", "scala3", "sbt", "dotty"} {
		if got := ResolveFenceLangFile(fence); got != "fence.scala" {
			t.Fatalf("ResolveFenceLangFile(%q) = %q, want fence.scala", fence, got)
		}
		if got := ResolveLanguageOverride(fence); got != "override.scala" {
			t.Fatalf("ResolveLanguageOverride(%q) = %q, want override.scala", fence, got)
		}
	}
	for _, shebang := range []string{"#!/usr/bin/env scala", "#!/usr/bin/env scala-cli", "#!/usr/bin/env amm", "#!/usr/bin/env mill"} {
		if got := DetectLangByShebang(shebang); got != "script.scala" {
			t.Fatalf("DetectLangByShebang(%q) = %q, want script.scala", shebang, got)
		}
	}

	// 2. Scala 2 + Scala 3 keywords, types, functions, constants, and case classes.
	decl := `sealed trait Result[+E, +A] derives Eq`
	expectTok("App.scala", decl, "sealed", pal.Keyword)
	expectTok("App.scala", decl, "trait", pal.Keyword)
	expectTok("App.scala", decl, "Result", pal.Type)
	expectTok("App.scala", decl, "derives", pal.Keyword)
	expectTok("App.scala", decl, "Eq", pal.Type)

	ccLine := `final case class User(id: Long, active: Boolean = true, bio: Option[String] = null)`
	expectTok("App.scala", ccLine, "final", pal.Keyword)
	expectTok("App.scala", ccLine, "case", pal.Keyword)
	expectTok("App.scala", ccLine, "class", pal.Keyword)
	expectTok("App.scala", ccLine, "User", pal.Type)
	expectTok("App.scala", ccLine, "Long", pal.Type)
	expectTok("App.scala", ccLine, "Boolean", pal.Type)
	expectTok("App.scala", ccLine, "true", pal.Number)
	expectTok("App.scala", ccLine, "Option", pal.Type)
	expectTok("App.scala", ccLine, "String", pal.Type)
	expectTok("App.scala", ccLine, "null", pal.Number)

	scala3Line := `opaque type UserId = Long; inline given [T](using Show[T]): Codec[T] = summon[Codec[T]]`
	expectTok("App.scala", scala3Line, "opaque", pal.Keyword)
	expectTok("App.scala", scala3Line, "type", pal.Keyword)
	expectTok("App.scala", scala3Line, "UserId", pal.Type)
	expectTok("App.scala", scala3Line, "inline", pal.Keyword)
	expectTok("App.scala", scala3Line, "given", pal.Keyword)
	expectTok("App.scala", scala3Line, "using", pal.Keyword)
	expectTok("App.scala", scala3Line, "Show", pal.Type)
	expectTok("App.scala", scala3Line, "Codec", pal.Type)

	defLine := `transparent inline def compute[A](xs: List[A]): Int = xs.map(x => process(x)).size`
	expectTok("App.scala", defLine, "transparent", pal.Keyword)
	expectTok("App.scala", defLine, "inline", pal.Keyword)
	expectTok("App.scala", defLine, "def", pal.Keyword)
	expectTok("App.scala", defLine, "compute", pal.Func)
	expectTok("App.scala", defLine, "List", pal.Type)
	expectTok("App.scala", defLine, "Int", pal.Type)
	expectTok("App.scala", defLine, "map", pal.Func)
	expectTok("App.scala", defLine, "process", pal.Func)

	// Parameterless def still highlights method name as Func.
	expectTok("App.scala", `override def isEmpty: Boolean = false`, "isEmpty", pal.Func)
	expectTok("App.scala", `override def isEmpty: Boolean = false`, "false", pal.Number)

	// 3. Context-aware Scala 3 soft keywords: `end` and `as`.
	expectTok("S3.scala", `  end match`, "end", pal.Keyword)
	expectTok("S3.scala", `  end MyService`, "end", pal.Keyword)
	expectTok("S3.scala", `  end MyService`, "MyService", pal.Type)
	for _, sp := range h.Line("S3.scala", `val end = start + 10`) {
		if `val end = start + 10`[sp.Start:sp.End] == "end" && sp.FG == pal.Keyword {
			t.Fatalf("variable `end` must not be highlighted as keyword")
		}
	}
	expectTok("S3.scala", `import scala.collection.mutable.{Map as MMap}`, "import", pal.Keyword)
	expectTok("S3.scala", `import scala.collection.mutable.{Map as MMap}`, "as", pal.Keyword)
	expectTok("S3.scala", `import scala.collection.mutable.{Map as MMap}`, "MMap", pal.Type)
	for _, sp := range h.Line("S3.scala", `val as = xs.toList`) {
		if `val as = xs.toList`[sp.Start:sp.End] == "as" && sp.FG == pal.Keyword {
			t.Fatalf("variable `as` outside import/export must not be highlighted as keyword")
		}
	}

	// 4. Annotations vs pattern binders (@).
	expectTok("Ann.scala", `@tailrec @main def run(): Unit = ()`, "@tailrec", pal.Type)
	expectTok("Ann.scala", `@tailrec @main def run(): Unit = ()`, "@main", pal.Type)
	expectTok("Ann.scala", `@tailrec @main def run(): Unit = ()`, "run", pal.Func)
	// Pattern binder `x@Some(y)` must NOT highlight `@Some` as annotation.
	patLine := `case x@Some(y) => y`
	expectTok("Ann.scala", patLine, "case", pal.Keyword)
	expectTok("Ann.scala", patLine, "Some", pal.Type)
	for _, sp := range h.Line("Ann.scala", patLine) {
		if patLine[sp.Start:sp.End] == "@Some" {
			t.Fatalf("pattern binder `@Some` must not be lexed as annotation: spans=%+v", h.Line("Ann.scala", patLine))
		}
	}

	// 5. Backtick identifiers (including keyword escapes and comment-like contents).
	btLine := "def `should parse /* ok */`(): Int = obj.`type`"
	expectTok("Bt.scala", btLine, "`should parse /* ok */`", pal.Func)
	expectTok("Bt.scala", btLine, "Int", pal.Type)
	for _, sp := range h.Line("Bt.scala", btLine) {
		if sp.FG == pal.Comment {
			t.Fatalf("comment markers inside backtick identifier must not start comment: spans=%+v", h.Line("Bt.scala", btLine))
		}
	}
	assertStateParity(t, h, "Bt.scala", btLine, StateNormal, StateNormal)

	// 6. Char literals vs Scala 2 'symbol literals.
	symLine := `val c = '\n'; val q = '\''; val u = '\u0041'; val s = 'mySymbol`
	expectTok("Sym.scala", symLine, `'\n'`, pal.String)
	expectTok("Sym.scala", symLine, `'\''`, pal.String)
	expectTok("Sym.scala", symLine, `'\u0041'`, pal.String)
	expectTok("Sym.scala", symLine, `'mySymbol`, pal.Accent)

	// 7. Numbers and method calls on numeric literals.
	numLine := `val a = 0xCAFE_BABEL; val b = 0b1010_0101; val c = 1_000.5f; val d = .25d`
	expectTok("Num.scala", numLine, "0xCAFE_BABEL", pal.Number)
	expectTok("Num.scala", numLine, "0b1010_0101", pal.Number)
	expectTok("Num.scala", numLine, "1_000.5f", pal.Number)
	expectTok("Num.scala", numLine, ".25d", pal.Number)

	numMethodLine := `val e = 1.to(10); val f = 1.0.toInt; val g = 0xff.toHexString`
	expectTok("Num.scala", numMethodLine, "1", pal.Number)
	expectTok("Num.scala", numMethodLine, "to", pal.Func)
	expectTok("Num.scala", numMethodLine, "10", pal.Number)
	expectTok("Num.scala", numMethodLine, "1.0", pal.Number)
	expectTok("Num.scala", numMethodLine, "0xff", pal.Number)
	for _, sp := range h.Line("Num.scala", numMethodLine) {
		tok := numMethodLine[sp.Start:sp.End]
		if tok == "0xff.toHexString" || tok == "1.0.toInt" {
			t.Fatalf("numeric literal must not swallow method name: %q", tok)
		}
	}

	// Backtick containing `}` inside `${...}` interpolation must not close early.
	btInterp := "val x = s\"${obj.`}`}\" /*"
	assertStateParity(t, h, "Bt.scala", btInterp, StateNormal, stateBlockComment)

	// 8. Strings & single-line interpolators (s, f, raw, custom sql) + nested interpolation.
	sLine := `val msg = s"hi $name, ${xs.map(x => s"$x!")} $$100\n"`
	expectTok("Str.scala", sLine, "s", pal.Func)
	expectTok("Str.scala", sLine, "$name", pal.Accent)
	expectTok("Str.scala", sLine, "${", pal.Accent)
	expectTok("Str.scala", sLine, "map", pal.Func)
	expectTok("Str.scala", sLine, "$x", pal.Accent)
	expectTok("Str.scala", sLine, "$$", pal.Warning)
	expectTok("Str.scala", sLine, `\n`, pal.Warning)

	fLine := `val out = f"$name%-10s = ${pi}%2.2f%%"`
	expectTok("Str.scala", fLine, "f", pal.Func)
	expectTok("Str.scala", fLine, "$name", pal.Accent)
	expectTok("Str.scala", fLine, "%-10s", pal.Warning)
	expectTok("Str.scala", fLine, "%2.2f", pal.Warning)
	expectTok("Str.scala", fLine, "%%", pal.Warning)

	rawLine := `val r = raw"a\nb $name"`
	expectTok("Str.scala", rawLine, "raw", pal.Func)
	expectTok("Str.scala", rawLine, "$name", pal.Accent)
	for _, sp := range h.Line("Str.scala", rawLine) {
		if rawLine[sp.Start:sp.End] == `\n` && sp.FG == pal.Warning {
			t.Fatalf("raw\"...\" should not highlight \\n as escape: spans=%+v", h.Line("Str.scala", rawLine))
		}
	}

	// Keyword before `"` must remain Keyword, NOT an interpolator prefix.
	kwStrLine := `return"ok"`
	expectTok("Str.scala", kwStrLine, "return", pal.Keyword)
	expectTok("Str.scala", kwStrLine, `"ok"`, pal.String)
}

func TestScala3EvolutionThrough310(t *testing.T) {
	pal := scalaTestPalette()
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

	// 1. Scala 3.5+ / 3.10 `//> using` runner/REPL directives.
	dir1 := `//> using scala 3.10`
	expectTok("App.scala", dir1, "//> using", pal.Keyword)
	expectTok("App.scala", dir1, "scala", pal.Type)
	for _, sp := range h.Line("App.scala", dir1) {
		if dir1[sp.Start:sp.End] == "//> using" && sp.Italic {
			t.Fatalf("expected non-italic Keyword for //> using directive, got %+v", sp)
		}
	}
	dir2 := `//> using dep "org.typelevel::cats-core:2.12.0"`
	expectTok("App.scala", dir2, "//> using", pal.Keyword)
	expectTok("App.scala", dir2, "dep", pal.Type)
	expectTok("App.scala", dir2, `"org.typelevel::cats-core:2.12.0"`, pal.String)

	// 2. Scala 3.8 preview / 3.9 LTS & 3.10 stable `into` soft modifier (SIP-71).
	intoTrait := `into trait Text`
	expectTok("S310.scala", intoTrait, "into", pal.Keyword)
	expectTok("S310.scala", intoTrait, "trait", pal.Keyword)
	expectTok("S310.scala", intoTrait, "Text", pal.Type)

	intoParam := `def append(elems: into IterableOnce[Int], other: into[String]): Unit`
	expectTok("S310.scala", intoParam, "into", pal.Keyword)
	expectTok("S310.scala", intoParam, "IterableOnce", pal.Type)
	forbidFG("S310.scala", `val into = buf.into(x)`, "into", pal.Keyword)
	expectTok("S310.scala", `buf.into(x)`, "into", pal.Func)

	// 3. Scala 3.5–3.10 `tracked`, `consume`, `update`, and `throws` context-aware soft keywords.
	trackedLine := `class Box(tracked val elem: Any)`
	expectTok("S310.scala", trackedLine, "tracked", pal.Keyword)
	expectTok("S310.scala", trackedLine, "val", pal.Keyword)
	forbidFG("S310.scala", `val tracked = item.tracked`, "tracked", pal.Keyword)

	consumeLine := `consume def close(consume res: File): Unit`
	expectTok("S310.scala", consumeLine, "consume", pal.Keyword)
	expectTok("S310.scala", consumeLine, "close", pal.Func)
	expectTok("S310.scala", consumeLine, "File", pal.Type)
	forbidFG("S310.scala", `queue.consume(item)`, "consume", pal.Keyword)
	expectTok("S310.scala", `queue.consume(item)`, "consume", pal.Func)

	updateLine := `update def push(x: Int): Unit`
	expectTok("S310.scala", updateLine, "update", pal.Keyword)
	expectTok("S310.scala", updateLine, "push", pal.Func)
	forbidFG("S310.scala", `arr.update(0, 42)`, "update", pal.Keyword)
	expectTok("S310.scala", `arr.update(0, 42)`, "update", pal.Func)

	throwsLine := `def read(p: Path): String throws IOException`
	expectTok("S310.scala", throwsLine, "throws", pal.Keyword)
	expectTok("S310.scala", throwsLine, "IOException", pal.Type)
	forbidFG("S310.scala", `val throws = dice.throws()`, "throws", pal.Keyword)

	// 4. Context-aware soft modifiers `open`, `extension`, `using`, `derives` do not hijack normal identifiers/calls.
	expectTok("S310.scala", `open class Base`, "open", pal.Keyword)
	expectTok("S310.scala", `file.open()`, "open", pal.Func)
	forbidFG("S310.scala", `val open = file.open()`, "open", pal.Keyword)

	expectTok("S310.scala", `extension [A](xs: List[A]) def headOpt: Option[A] = xs.headOption`, "extension", pal.Keyword)
	forbidFG("S310.scala", `val extension = path.extension`, "extension", pal.Keyword)

	expectTok("S310.scala", `run(using Config.default)`, "using", pal.Keyword)
	expectTok("S310.scala", `using(resource) { r => r }`, "using", pal.Func)

	// 5. Scala 3.6–3.10 Named Tuples (SIP-58), SIP-64 aggregated context bounds, and 3.10 `\s` space escape.
	ntLine := `val bob: (name: String, age: Int) = (name = "Bob\sJr", age = 33); val sp = '\s'`
	expectTok("S310.scala", ntLine, "String", pal.Type)
	expectTok("S310.scala", ntLine, "Int", pal.Type)
	expectTok("S310.scala", ntLine, `\s`, pal.Warning)
	expectTok("S310.scala", ntLine, `'\s'`, pal.String)
	expectTok("S310.scala", ntLine, "33", pal.Number)

	cbLine := `def render[T: {Show, Eq}](x: T): String = x.toString`
	expectTok("S310.scala", cbLine, "render", pal.Func)
	expectTok("S310.scala", cbLine, "Show", pal.Type)
	expectTok("S310.scala", cbLine, "Eq", pal.Type)

	// 6. Scala 3.10 `inline trait` & `@unroll` annotation.
	itLine := `inline trait Fast; def f(x: Int, @unroll y: Int = 0): Int = x + y`
	expectTok("S310.scala", itLine, "inline", pal.Keyword)
	expectTok("S310.scala", itLine, "trait", pal.Keyword)
	expectTok("S310.scala", itLine, "@unroll", pal.Type)

	// 7. Soft keywords used as method names after `def` or as operands in expressions must not hijack highlighting.
	expectTok("S310.scala", `def into[B](f: Int => B): B = f(1)`, "into", pal.Func)
	expectTok("S310.scala", `def open: Boolean = true`, "open", pal.Func)
	expectTok("S310.scala", `def update[A](k: Int, v: A): Unit = ()`, "update", pal.Func)
	forbidFG("S310.scala", `val x = using + 1`, "using", pal.Keyword)
	forbidFG("S310.scala", `if (using && ready) ok`, "using", pal.Keyword)
	expectTok("S310.scala", `  using ctx: Context`, "using", pal.Keyword)
	forbidFG("S310.scala", `if (inline && ok) x`, "inline", pal.Keyword)
	forbidFG("S310.scala", `if (inline != 0) x`, "inline", pal.Keyword)
	forbidFG("S310.scala", `val inline : Int = 1`, "inline", pal.Keyword)

	// 8. Hex/binary `L` suffix must not swallow identifier characters (`0xFFLong` is not `0xFFL` + `ong`).
	for _, sp := range h.Line("S310.scala", `val z = 0xFFLong`) {
		if `val z = 0xFFLong`[sp.Start:sp.End] == "0xFFL" {
			t.Fatalf("0xFFLong must not split as 0xFFL + ong")
		}
	}
}

func TestScalaMultilineStatesFencesAndHeredocs(t *testing.T) {
	pal := scalaTestPalette()
	h := New("github-dark-default")
	h.SetPalette(pal)

	// 1. Nested block comments across lines with exact NextLexState == LineState parity.
	_, st1 := h.LineState("A.scala", `/* outer /* inner`, StateNormal)
	assertStateParity(t, h, "A.scala", `/* outer /* inner`, StateNormal, st1)
	if st1 == StateNormal {
		t.Fatalf("expected nested block comment state, got StateNormal")
	}
	_, st2 := h.LineState("A.scala", `close inner */ still outer`, st1)
	assertStateParity(t, h, "A.scala", `close inner */ still outer`, st1, st2)
	if st2 == StateNormal {
		t.Fatalf("closing only inner comment must remain in outer block comment")
	}
	sp3, st3 := h.LineState("A.scala", `close outer */ val ok = 1`, st2)
	assertStateParity(t, h, "A.scala", `close outer */ val ok = 1`, st2, StateNormal)
	if st3 != StateNormal {
		t.Fatalf("closing outer comment must return StateNormal, got %v", st3)
	}
	assertTokenColor(t, "A.scala", `close outer */ val ok = 1`, sp3, "val", pal.Keyword)

	// 2. Plain triple-quoted multiline string (no $ interpolation, literal \, trailing extra quotes).
	_, pst1 := h.LineState("A.scala", `val doc = """line1 $notInterp \n`, StateNormal)
	assertStateParity(t, h, "A.scala", `val doc = """line1 $notInterp \n`, StateNormal, stateLiteralTripleDouble)
	spP2, pst2 := h.LineState("A.scala", `  "quoted"""" + "tail"`, pst1)
	assertStateParity(t, h, "A.scala", `  "quoted"""" + "tail"`, pst1, StateNormal)
	if pst2 != StateNormal {
		t.Fatalf("expected 4-quote closer to end triple string, got %v", pst2)
	}
	assertTokenColor(t, "A.scala", `  "quoted"""" + "tail"`, spP2, `"tail"`, pal.String)

	// 3. Interpolated multiline s"""...""" and f"""...""" preserve interpolation on continuation lines.
	openS := `val q = sql"""SELECT * FROM users`
	spS1, sst1 := h.LineState("A.scala", openS, StateNormal)
	assertStateParity(t, h, "A.scala", openS, StateNormal, sst1)
	assertTokenColor(t, "A.scala", openS, spS1, "sql", pal.Func)
	if sst1 == StateNormal || sst1 == stateLiteralTripleDouble {
		t.Fatalf("expected interpolated triple-quote state, got %v", sst1)
	}
	contS := `  WHERE id = ${user.id} AND name = $name""" // done`
	spS2, sst2 := h.LineState("A.scala", contS, sst1)
	assertStateParity(t, h, "A.scala", contS, sst1, StateNormal)
	if sst2 != StateNormal {
		t.Fatalf("expected closer to return StateNormal, got %v", sst2)
	}
	assertTokenColor(t, "A.scala", contS, spS2, "${", pal.Accent)
	assertTokenColor(t, "A.scala", contS, spS2, "$name", pal.Accent)
	assertTokenColor(t, "A.scala", contS, spS2, "// done", pal.Comment)

	// f"""...""" continuation highlights format specifier.
	_, fst1 := h.LineState("A.scala", `val report = f"""`, StateNormal)
	contF := `  total = ${sum}%04d%%"""`
	spF2, fst2 := h.LineState("A.scala", contF, fst1)
	assertStateParity(t, h, "A.scala", contF, fst1, StateNormal)
	if fst2 != StateNormal {
		t.Fatalf("expected f-triple closer to return StateNormal, got %v", fst2)
	}
	assertTokenColor(t, "A.scala", contF, spF2, "%04d", pal.Warning)
	assertTokenColor(t, "A.scala", contF, spF2, "%%", pal.Warning)

	// Nested """ inside s"""${"""inner"""}""" must not close outer triple string early.
	nestedTri := `val x = s"""outer ${"""inner"""} tail""" /*`
	assertStateParity(t, h, "A.scala", nestedTri, StateNormal, stateBlockComment)

	// Numeric literal suffix/prefix adjacent to `"""` must not trigger interpolator state divergence.
	assertStateParity(t, h, "A.scala", `""0B"""`, StateNormal, stateLiteralTripleDouble)
	assertStateParity(t, h, "A.scala", `0x1f"""`, StateNormal, stateLiteralTripleDouble)
	assertStateParity(t, h, "A.scala", `1L"""`, StateNormal, stateLiteralTripleDouble)

	// 4. Markdown ```scala fence with multiline s"""...""" string.
	_, mdSt := h.LineState("README.md", "```scala", StateNormal)
	if mdSt.base() != stateMarkdownFence {
		t.Fatalf("expected ```scala to enter stateMarkdownFence, got %v", mdSt)
	}
	mdSp1, mdSt2 := h.LineState("README.md", `val s = s"""hello $user`, mdSt)
	assertStateParity(t, h, "README.md", `val s = s"""hello $user`, mdSt, mdSt2)
	assertTokenColor(t, "README.md", `val s = s"""hello $user`, mdSp1, "val", pal.Keyword)
	assertTokenColor(t, "README.md", `val s = s"""hello $user`, mdSp1, "$user", pal.Accent)
	mdSp2, mdSt3 := h.LineState("README.md", `  ${count}""" + "!"`, mdSt2)
	assertStateParity(t, h, "README.md", `  ${count}""" + "!"`, mdSt2, mdSt3)
	assertTokenColor(t, "README.md", `  ${count}""" + "!"`, mdSp2, "${", pal.Accent)

	// 5. Shell heredoc <<SCALA and redirect > build.sbt.
	_, shSt := h.LineState("run.sh", `cat <<'SCALA' > Main.scala`, StateNormal)
	if shSt == StateNormal {
		t.Fatalf("expected heredoc state for <<'SCALA'")
	}
	hdSp, _ := h.LineState("run.sh", `given Ordering[Int] = Ordering.Int`, shSt)
	assertTokenColor(t, "run.sh", `given Ordering[Int] = Ordering.Int`, hdSp, "given", pal.Keyword)
	assertTokenColor(t, "run.sh", `given Ordering[Int] = Ordering.Int`, hdSp, "Ordering", pal.Type)

	// 6. Linear-time & recursion bounds on pathological inputs.
	deepInterp := strings.Repeat(`s"${`, 40000)
	t0 := time.Now()
	if got := h.NextLexState("A.scala", deepInterp, StateNormal); got != StateNormal {
		t.Fatalf("deep unclosed single-line s-string: got %v, want StateNormal", got)
	}
	if d := time.Since(t0); d > 100*time.Millisecond {
		t.Fatalf("deep Scala interpolation took %v (expected <100ms)", d)
	}
	for d := 10; d <= 30; d++ {
		line := strings.Repeat(`s"${`, d) + strings.Repeat(`}"`, d) + " /*"
		assertStateParity(t, h, "A.scala", line, StateNormal, LexState(0xffffffff))
	}
}
