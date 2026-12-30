package highlight

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func auditTestPalette() Palette {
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

func assertStateParity(t *testing.T, h *Highlighter, file, line string, in, want LexState) []Span {
	t.Helper()
	gotNext := h.NextLexState(file, line, in)
	spans, gotLine := h.LineState(file, line, in)
	if gotNext != gotLine {
		t.Fatalf("%s (%q, in=%v): NextLexState=%v != LineState=%v", file, line, in, gotNext, gotLine)
	}
	if want != LexState(0xffffffff) && gotLine != want {
		t.Fatalf("%s (%q, in=%v): state=%v, want %v", file, line, in, gotLine, want)
	}
	return spans
}

func assertTokenColor(t *testing.T, file, line string, spans []Span, tok string, wantFG tcell.Color) {
	t.Helper()
	for _, sp := range spans {
		if sp.Start >= 0 && sp.End <= len(line) && line[sp.Start:sp.End] == tok && sp.FG == wantFG {
			return
		}
	}
	var dump []string
	for _, sp := range spans {
		dump = append(dump, line[sp.Start:sp.End]+":"+sp.FG.String())
	}
	t.Fatalf("%s: expected token %q with FG=%v in %q; got %v", file, tok, wantFG, line, dump)
}

func TestLexerAuditWave1StateDivergenceAndRecursion(t *testing.T) {
	pal := auditTestPalette()
	h := New("github-dark")
	h.SetPalette(pal)

	// 1. highlighter.go: Chroma extLexerCache filename collision & uppercase poisoning.
	t.Run("ChromaCacheFilenameAndCase", func(t *testing.T) {
		ch := New("github-dark")
		ch.SetPalette(pal)
		_ = ch.Line("foo.conf", "a = 1")
		if spans := ch.Line("nginx.conf", "server { listen 80; }"); len(spans) == 0 {
			t.Fatalf("nginx.conf lost highlighting after foo.conf poisoned .conf cache")
		}
		// Uppercase .EX must not poison .ex or diverge on Elixir heredocs.
		assertStateParity(t, ch, "app.EX", `@doc """`, StateNormal, stateTripleDouble)
		assertStateParity(t, ch, "app.ex", `@doc """`, StateNormal, stateTripleDouble)
		if spans := ch.Line("app.EX", `defmodule Foo do`); len(spans) == 0 {
			t.Fatalf("app.EX failed to highlight via case-folded extension fallback")
		}
	})

	// 2. go.mod: nextGoModLexState vs highlightGoModLineState parity on ` and '.
	t.Run("GoModParity", func(t *testing.T) {
		assertStateParity(t, h, "go.mod", "module `foo/*bar`", StateNormal, StateNormal)
		assertStateParity(t, h, "go.mod", "require example.com/foo'bar /* open", StateNormal, stateBlockComment)
		assertStateParity(t, h, "go.mod", "module `a//b` /* open", StateNormal, stateBlockComment)
	})

	// 3. Rust: scanRustAttributeEnd must skip r#ident before raw-string prefix check.
	t.Run("RustAttrRawIdentParity", func(t *testing.T) {
		assertStateParity(t, h, "lib.rs", `#[r#r"\" ]"] /*`, StateNormal, stateBlockComment)
		assertStateParity(t, h, "lib.rs", `#[r#r#"a" ]"#] /*`, StateNormal, StateNormal)
	})

	// 4. Blood: nextBloodLexState must skip @attr, and scanBloodInterpExprEndDepth must skip @attr and r#ident.
	t.Run("BloodAttrAndRawIdentParity", func(t *testing.T) {
		assertStateParity(t, h, "main.blood", `@r"open`, StateNormal, StateNormal)
		assertStateParity(t, h, "main.blood", `@a.r#"open`, StateNormal, StateNormal)
		assertStateParity(t, h, "main.blood", `@b"${"r"open`, StateNormal, StateNormal)
		// Interpolation containing @r"\" }" or r#r"\" }" must not close early at inner '}'.
		for _, line := range []string{
			`let s = "${@r"\" }"} tail"`,
			`let s = "${r#r"\" }"} tail"`,
		} {
			spans := h.Line("main.blood", line)
			wantClose := strings.Index(line, "} tail")
			foundClose := false
			for _, sp := range spans {
				if sp.Start == wantClose && sp.End == wantClose+1 && sp.FG == pal.Accent {
					foundClose = true
				}
			}
			if !foundClose {
				t.Fatalf("Blood interpolation closed early on %q: spans=%+v", line, spans)
			}
		}
	})

	// 5. Python: 1.r""" / 1.f"..." state parity and method calls on numeric literals.
	t.Run("PythonNumberMethodAndStateParity", func(t *testing.T) {
		assertStateParity(t, h, "a.py", `1.r"""`, StateNormal, statePyRawTripleDouble)
		assertStateParity(t, h, "a.py", `1.f"{"\""}" """`, StateNormal, stateTripleDouble)
		sp1 := h.Line("a.py", `x = 1.0.is_integer()`)
		assertTokenColor(t, "a.py", `x = 1.0.is_integer()`, sp1, "1.0", pal.Number)
		assertTokenColor(t, "a.py", `x = 1.0.is_integer()`, sp1, "is_integer", pal.Func)
		sp2 := h.Line("a.py", `n = 0x10.bit_length()`)
		assertTokenColor(t, "a.py", `n = 0x10.bit_length()`, sp2, "0x10", pal.Number)
		assertTokenColor(t, "a.py", `n = 0x10.bit_length()`, sp2, "bit_length", pal.Func)
	})

	// 6. Swift: 13x nested "\(...)" must have NextLexState == LineState parity.
	t.Run("SwiftNestedInterpParity", func(t *testing.T) {
		for d := 10; d <= 16; d++ {
			line := strings.Repeat("\x22\\(", d) + strings.Repeat(")\x22", d) + " /*"
			assertStateParity(t, h, "V.swift", line, StateNormal, LexState(0xffffffff))
		}
	})

	// 7. JS/TS: deep template nesting bounded (no stack blowup) and parity across depths.
	t.Run("JSTemplateDepthGuard", func(t *testing.T) {
		for d := 10; d <= 30; d++ {
			line := strings.Repeat("`${", d) + strings.Repeat("}`", d) + " /*"
			assertStateParity(t, h, "a.ts", line, StateNormal, LexState(0xffffffff))
		}
		deep := strings.Repeat("`${", 50000)
		if got := h.NextLexState("a.ts", deep, StateNormal); got != stateRawString {
			t.Fatalf("deep JS template opener: got %v, want stateRawString", got)
		}
	})

	// 8. HCL: deep string/interpolation nesting bounded (no stack blowup) and parity across depths.
	t.Run("HCLInterpDepthGuard", func(t *testing.T) {
		for d := 10; d <= 30; d++ {
			line := strings.Repeat("\"${", d) + strings.Repeat("}\"", d) + " /*"
			assertStateParity(t, h, "main.tf", line, StateNormal, LexState(0xffffffff))
		}
		deep := strings.Repeat("\"${", 50000)
		if got := h.NextLexState("main.tf", deep, StateNormal); got != StateNormal {
			t.Fatalf("deep HCL unclosed double string: got %v, want StateNormal", got)
		}
	})

	// 9. JS/TS: template expression containing ident.digits (${A.000000}) must advance and preserve state parity.
	t.Run("JSTemplateIdentDotDigitsNoHang", func(t *testing.T) {
		assertStateParity(t, h, "app.tsx", `${A.000000}`+"` /*", stateRawString, stateBlockComment)
		assertStateParity(t, h, "app.tsx", "const s = `${A.000000}`; /*", StateNormal, stateBlockComment)
	})
}

func TestLexerAuditWave2LinearTimeHotPaths(t *testing.T) {
	pal := auditTestPalette()
	cases := []struct {
		name string
		lang langID
		line string
	}{
		{"JS_JSXUnclosedBrace", langJS, strings.Repeat("<a{", 8000) + ">"},
		{"JS_RegexClassTrail", langJS, strings.Repeat("/[", 8000) + "]"},
		{"Ruby_RegexClassTrail", langRuby, strings.Repeat("/[", 8000) + "]"},
		{"Ruby_PercentMismatch", langRuby, strings.Repeat("%(", 8000) + "]"},
		{"Ruby_PercentNestedUnclosed", langRuby, strings.Repeat("%(", 8000) + ")"},
		{"SQL_BracketTrail", langSQL, strings.Repeat("[", 15000) + "]"},
		{"MD_LinkUnbalancedParen", langMarkdown, strings.Repeat("[a](", 5000) + ")"},
		{"MD_AutolinkSpace", langMarkdown, strings.Repeat("<http:// ", 3000) + ">"},
		{"C_AttrUnclosed", langC, strings.Repeat("[[(", 6000) + "]]"},
		{"Rust_AttrUnclosed", langRust, strings.Repeat("#[", 10000) + "]"},
		{"Go_NestedIndex", langGo, strings.Repeat("a[", 5000) + "0" + strings.Repeat("]", 5000)},
		{"Go_SigParenThrash", langGo, "func f(" + strings.Repeat("T, func(U), ", 2000) + "T)"},
		{"Go_FieldKeyBackwalk", langGo, strings.Repeat("a: 1, ", 5000)},
		{"Go_IfCompositeLitScan", langGo, "if " + strings.Repeat("a{}||", 5000) + "a{}"},
		{"Go_MutableChainScan", langGo, strings.Repeat("Aa, ", 5000) + "Aa"},
	}

	const budget = 40 * time.Millisecond
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			_, _ = highlightLangLineState(tc.lang, tc.line, pal, StateNormal)
			_ = nextLangLexState(tc.lang, tc.line, StateNormal)
			if elapsed := time.Since(start); elapsed > budget {
				t.Fatalf("%s took %v (> %v budget for len=%d)", tc.name, elapsed, budget, len(tc.line))
			}
		})
	}
}

func TestLexerAuditWave3MultilineAndLexical(t *testing.T) {
	pal := auditTestPalette()
	h := New("github-dark")
	h.SetPalette(pal)

	// 1. Rust nested /* ... */ block comments.
	t.Run("RustNestedBlockComments", func(t *testing.T) {
		line := `/* outer /* inner */ still comment */ let x = 1;`
		sp := assertStateParity(t, h, "lib.rs", line, StateNormal, StateNormal)
		assertTokenColor(t, "lib.rs", line, sp, `/* outer /* inner */ still comment */`, pal.Comment)
		assertTokenColor(t, "lib.rs", line, sp, "let", pal.Keyword)

		st1 := h.NextLexState("lib.rs", `/* outer`, StateNormal)
		assertStateParity(t, h, "lib.rs", `/* outer`, StateNormal, st1)
		st2 := h.NextLexState("lib.rs", `  /* inner */`, st1)
		if st2 == StateNormal {
			t.Fatalf("inner */ closed outer Rust block comment prematurely")
		}
		assertStateParity(t, h, "lib.rs", `  /* inner */`, st1, st2)
		sp3 := assertStateParity(t, h, "lib.rs", `  still comment */ let y = 2;`, st2, StateNormal)
		assertTokenColor(t, "lib.rs", `  still comment */ let y = 2;`, sp3, "  still comment */", pal.Comment)
		assertTokenColor(t, "lib.rs", `  still comment */ let y = 2;`, sp3, "let", pal.Keyword)
	})

	// 2. Python f-strings (# in format spec, if"{x}" false isFmt, unclosed quote limit).
	t.Run("PythonFStringsAndQuotes", func(t *testing.T) {
		assertStateParity(t, h, "a.py", `s = f"{255:#x}"; doc = """`, StateNormal, stateTripleDouble)
		ln := `print(f"{255:#x}", len(xs))`
		sp := h.Line("a.py", ln)
		assertTokenColor(t, "a.py", ln, sp, "len", pal.Warning)

		ifStr := `if"{len(x)}":`
		spIf := h.Line("a.py", ifStr)
		assertTokenColor(t, "a.py", ifStr, spIf, `"{len(x)}"`, pal.String)

		unclosedEsc := `s = "a\"`
		spEsc := h.Line("a.py", unclosedEsc)
		assertTokenColor(t, "a.py", unclosedEsc, spEsc, `\"`, pal.Warning)
	})

	// 3. JS/TS: /=/ regex, regexes inside `${...}`, and 1.0.toFixed(2).
	t.Run("JSRegexTemplatesNumbers", func(t *testing.T) {
		eqRe := `s.replace(/=/, "a/b /*")`
		sp := assertStateParity(t, h, "a.ts", eqRe, StateNormal, StateNormal)
		assertTokenColor(t, "a.ts", eqRe, sp, `/=/`, pal.Warning)
		assertTokenColor(t, "a.ts", eqRe, sp, `"a/b /*"`, pal.String)

		tplRe1 := "const s = `${/`/.test(x)}`"
		assertStateParity(t, h, "a.ts", tplRe1, StateNormal, StateNormal)

		tplRe2 := "const s = `${x.replace(/}/g, '')}`"
		sp2 := assertStateParity(t, h, "a.ts", tplRe2, StateNormal, StateNormal)
		assertTokenColor(t, "a.ts", tplRe2, sp2, "''", pal.String)

		numMeth := `const s = 1.0.toFixed(2)`
		spNum := h.Line("a.ts", numMeth)
		assertTokenColor(t, "a.ts", numMeth, spNum, "1.0", pal.Number)
		assertTokenColor(t, "a.ts", numMeth, spNum, "toFixed", pal.Func)
	})

	// 4. Ruby: /=/, $", regexes & special globals in #{}, ?#/?", #{} inside %Q{}.
	t.Run("RubyRegexGlobalsInterpPercent", func(t *testing.T) {
		eqRe := `s.gsub(/=/, "a/b")`
		spEq := h.Line("job.rb", eqRe)
		assertTokenColor(t, "job.rb", eqRe, spEq, `/=/`, pal.Warning)
		assertTokenColor(t, "job.rb", eqRe, spEq, `"a/b"`, pal.String)

		gLine := `$" << "foo.rb"`
		spG := h.Line("job.rb", gLine)
		assertTokenColor(t, "job.rb", gLine, spG, `$"`, pal.Accent)
		assertTokenColor(t, "job.rb", gLine, spG, `"foo.rb"`, pal.String)

		for _, ln := range []string{
			`"#{s.gsub(/#/, '')}" + 1`,
			`"#{s.match(/"/)}" + 1`,
			`"#{s.gsub(/}/, '')}" + 1`,
			`"#{$'} rest" + 1`,
		} {
			sp := h.Line("job.rb", ln)
			assertTokenColor(t, "job.rb", ln, sp, "1", pal.Number)
		}

		chLine := `if ch == ?# || ch == ?"`
		spCh := h.Line("job.rb", chLine)
		assertTokenColor(t, "job.rb", chLine, spCh, `?#`, pal.String)
		assertTokenColor(t, "job.rb", chLine, spCh, `?"`, pal.String)

		pctLine := `s = %Q{#{x.gsub("}", "")}} + 1`
		spPct := h.Line("job.rb", pctLine)
		assertTokenColor(t, "job.rb", pctLine, spPct, "1", pal.Number)
	})

	// 5. Swift/Kotlin: Swift #"""..."""#, comments & backticks in interp, hex methods, Kotlin triple+interp.
	t.Run("SwiftAndKotlinLexical", func(t *testing.T) {
		st1 := h.NextLexState("V.swift", `let s = #"""`, StateNormal)
		if st1 == StateNormal {
			t.Fatalf("expected Swift #\"\"\" to enter multiline raw string state")
		}
		assertStateParity(t, h, "V.swift", `let s = #"""`, StateNormal, st1)
		sp2 := assertStateParity(t, h, "V.swift", `hello /* not a comment */`, st1, st1)
		assertTokenColor(t, "V.swift", `hello /* not a comment */`, sp2, `hello /* not a comment */`, pal.String)
		sp3 := assertStateParity(t, h, "V.swift", `"""#; let x = 1`, st1, StateNormal)
		assertTokenColor(t, "V.swift", `"""#; let x = 1`, sp3, `"""#`, pal.String)
		assertTokenColor(t, "V.swift", `"""#; let x = 1`, sp3, "let", pal.Keyword)

		assertStateParity(t, h, "V.swift", `let s = #"""foo "# bar"""#`, StateNormal, StateNormal)

		assertStateParity(t, h, "R.kt", `val s = "${x /* " */}" /*`, StateNormal, stateBlockComment)
		assertStateParity(t, h, "V.swift", `let s = "\(x /* " */)" /*`, StateNormal, stateBlockComment)
		btKt := "val s = \"${`a}b`}\" + 1"
		spBt := h.Line("R.kt", btKt)
		assertTokenColor(t, "R.kt", btKt, spBt, "1", pal.Number)

		ktHex := `val m = 0xff.and(mask)`
		spKtHex := h.Line("R.kt", ktHex)
		assertTokenColor(t, "R.kt", ktHex, spKtHex, "0xff", pal.Number)
		assertTokenColor(t, "R.kt", ktHex, spKtHex, "and", pal.Func)

		swHex := `let b = 0xff.bigEndian`
		spSwHex := h.Line("V.swift", swHex)
		assertTokenColor(t, "V.swift", swHex, spSwHex, "0xff", pal.Number)

		ktTri := `val s = """outer ${"""inner"""} end"""`
		assertStateParity(t, h, "R.kt", ktTri, StateNormal, StateNormal)
	})

	// 6. Web: CSS url( "..." ) with leading space & HTML CRLF multiline <script\r.
	t.Run("CSSUrlSpaceAndHTMLCRLF", func(t *testing.T) {
		css1 := `background: url( "https://example.com/*" );`
		sp1 := assertStateParity(t, h, "a.css", css1, StateNormal, StateNormal)
		assertTokenColor(t, "a.css", css1, sp1, `"https://example.com/*"`, pal.String)

		css2 := `background: url( "a)b" ) /* open`
		assertStateParity(t, h, "a.css", css2, StateNormal, stateBlockComment)

		st1 := h.NextLexState("i.html", "<script\r", StateNormal)
		if st1 != stateHTMLScriptTag {
			t.Fatalf("expected <script\\r to enter stateHTMLScriptTag, got %v", st1)
		}
		assertStateParity(t, h, "i.html", "<script\r", StateNormal, stateHTMLScriptTag)
		st2 := h.NextLexState("i.html", "  type=\"module\">\r", st1)
		if st2.base() != stateHTMLScript {
			t.Fatalf("expected <script ...>\\r to enter stateHTMLScript, got %v", st2)
		}
		assertStateParity(t, h, "i.html", "  type=\"module\">\r", st1, st2)
		spClose := assertStateParity(t, h, "i.html", "</script\r", st2, StateNormal)
		assertTokenColor(t, "i.html", "</script\r", spClose, "script", pal.Keyword)
	})

	// 7. TOML: 4- and 5-quote triple closers ("""" and '''').
	t.Run("TOMLFourAndFiveQuotes", func(t *testing.T) {
		ln1 := `s = """hello "world"""" # comment`
		sp1 := assertStateParity(t, h, "c.toml", ln1, StateNormal, StateNormal)
		assertTokenColor(t, "c.toml", ln1, sp1, "# comment", pal.Comment)

		assertStateParity(t, h, "c.toml", `arr = ["""a"""", """b"""]`, StateNormal, StateNormal)
		assertStateParity(t, h, "c.toml", `arr = ['''a'''', '''b''']`, StateNormal, StateNormal)
	})

	// 8. Shell: ANSI-C $'it\'s' inside $(...) and unquoted ${var:-<<EOF}.
	t.Run("ShellAnsiCAndParamHeredoc", func(t *testing.T) {
		ln1 := `x="$(echo $'it\'s')" # comment`
		sp1 := h.Line("run.sh", ln1)
		assertTokenColor(t, "run.sh", ln1, sp1, "# comment", pal.Comment)

		stHd := h.NextLexState("run.sh", `x="$(echo $'it\'s')" cat <<EOF`, StateNormal)
		if stHd == StateNormal {
			t.Fatalf("expected heredoc after ANSI-C quote in $(...) to enter heredoc state")
		}

		if st := h.NextLexState("run.sh", `x=${var:-<<EOF}`, StateNormal); st != StateNormal {
			t.Fatalf("unquoted ${var:-<<EOF} falsely opened heredoc state %v", st)
		}
	})

	// 9. Nix: '' continuation escape at col 0 and primed foo'' inside ${...}.
	t.Run("NixMultilineEscapeAndPrimedIdent", func(t *testing.T) {
		sp1 := assertStateParity(t, h, "flake.nix", "''${true}", stateNixMultilineString, stateNixMultilineString)
		for _, sp := range sp1 {
			if "''${true}"[sp.Start:sp.End] == "${" && sp.FG == pal.Accent {
				t.Fatalf("escaped ''$ at start of Nix multiline continuation falsely opened interpolation: %+v", sp1)
			}
		}
		assertStateParity(t, h, "flake.nix", "'''''", stateNixMultilineString, StateNormal)
		assertStateParity(t, h, "flake.nix", `x = "${foo''}" /*`, StateNormal, stateBlockComment)
	})

	// 10. HCL: comments inside ${...} interpolation.
	t.Run("HCLCommentsInInterp", func(t *testing.T) {
		assertStateParity(t, h, "main.tf", `x = "${ /* } */ "/*" }"`, StateNormal, StateNormal)
	})
}

func TestLexerAuditWave4PrecisionRoutingAndSQL(t *testing.T) {
	pal := auditTestPalette()
	h := New("github-dark")
	h.SetPalette(pal)

	// 1. Go ~T type-approximation operator in multiline interface constraints.
	t.Run("GoTildeTypeApprox", func(t *testing.T) {
		ln1 := "\t~MyInt"
		sp1 := h.Line("main.go", ln1)
		assertTokenColor(t, "main.go", ln1, sp1, "MyInt", pal.Type)

		ln2 := "\t~pkg.MyInt"
		sp2 := h.Line("main.go", ln2)
		assertTokenColor(t, "main.go", ln2, sp2, "MyInt", pal.Type)
	})

	// 2. ASM: segment prefix fs:[0x28] and ARM64 #:lo12:my_sym must not highlight as bold Func labels.
	t.Run("AsmSegmentAndRelocNotLabel", func(t *testing.T) {
		x86 := `    mov rax, fs:[0x28]`
		spX86 := h.Line("k.asm", x86)
		assertTokenColor(t, "k.asm", x86, spX86, "fs", pal.Type)

		arm := `    add x0, x0, #:lo12:my_sym`
		spArm := h.Line("k.s", arm)
		for _, sp := range spArm {
			if arm[sp.Start:sp.End] == "lo12:" && sp.FG == pal.Func {
				t.Fatalf("ARM64 relocation lo12: mis-highlighted as Func label: %+v", spArm)
			}
		}

		// Real labels at start of line still highlight as bold Func.
		lbl := `L1: L2: mov rax, rbx`
		spLbl := h.Line("k.asm", lbl)
		assertTokenColor(t, "k.asm", lbl, spLbl, "L1:", pal.Func)
		assertTokenColor(t, "k.asm", lbl, spLbl, "L2:", pal.Func)
	})

	// 3. Dockerfile: dotted version 1.25-alpine must not half-highlight '25' as Number.
	t.Run("DockerfileNumberBoundary", func(t *testing.T) {
		ln := `FROM golang:1.25-alpine AS builder`
		sp := h.Line("Dockerfile", ln)
		for _, s := range sp {
			if ln[s.Start:s.End] == "25" && s.FG == pal.Number {
				t.Fatalf("Dockerfile half-highlighted '25' in 1.25-alpine as Number: %+v", sp)
			}
		}
		exp := `EXPOSE 8080`
		assertTokenColor(t, "Dockerfile", exp, h.Line("Dockerfile", exp), "8080", pal.Number)
	})

	// 4. SQL: leading-dot floats (.5) and named $body$...$body$ multiline dollar quotes.
	t.Run("SQLFloatsAndNamedDollarQuotes", func(t *testing.T) {
		flt := `SELECT .5, 1.25e-2`
		spFlt := h.Line("q.sql", flt)
		assertTokenColor(t, "q.sql", flt, spFlt, ".5", pal.Number)
		assertTokenColor(t, "q.sql", flt, spFlt, "1.25e-2", pal.Number)

		l1 := `CREATE FUNCTION f() RETURNS text AS $body$`
		st1 := h.NextLexState("q.sql", l1, StateNormal)
		if st1 == StateNormal {
			t.Fatalf("expected named $body$ opener to enter dollar-quote state")
		}
		assertStateParity(t, h, "q.sql", l1, StateNormal, st1)

		l2 := `  SELECT 'it''s /* not comment */' $other$;`
		sp2 := assertStateParity(t, h, "q.sql", l2, st1, st1)
		assertTokenColor(t, "q.sql", l2, sp2, l2, pal.String)

		l3 := `$body$ LANGUAGE sql;`
		sp3 := assertStateParity(t, h, "q.sql", l3, st1, StateNormal)
		assertTokenColor(t, "q.sql", l3, sp3, "$body$", pal.String)
		assertTokenColor(t, "q.sql", l3, sp3, "LANGUAGE", pal.Keyword)
	})

	// 5. Routing & Detection: modeline banner fallback, F# (not Forth), Raku, MODULE.bazel.lock, dockerfile.lua.
	t.Run("RoutingAndModelineFixes", func(t *testing.T) {
		if got := ResolvePathWithContent("deploy", "", []string{"#!/bin/bash", "# -*-*-*-*-", "echo hello"}); got != "script.sh" {
			t.Fatalf("banner comment hijacked bash shebang: got %q, want script.sh", got)
		}
		if got := ResolvePathWithContent("tool", "", []string{"#!/usr/bin/env python3", "# -*- generated -*-", "def f(): pass"}); got != "script.py" {
			t.Fatalf("generated banner hijacked python shebang: got %q, want script.py", got)
		}

		// F# must route to Chroma FSharp (not Forth), highlighting 'let' as Keyword.
		fsLine := `let add x y = x + y`
		assertTokenColor(t, "fsharp", fsLine, h.Line(ResolveLanguageOverride("fsharp"), fsLine), "let", pal.Keyword)
		assertTokenColor(t, "f#", fsLine, h.Line(ResolveFenceLangFile("f#"), fsLine), "let", pal.Keyword)

		// Raku override and shebang must produce non-empty highlighting.
		rakuLine := `my $x = 42;`
		if sp := h.Line(ResolveLanguageOverride("raku"), rakuLine); len(sp) == 0 {
			t.Fatalf("ResolveLanguageOverride(raku) produced no spans")
		}
		if sp := h.Line(DetectLangByShebang("#!/usr/bin/env raku"), rakuLine); len(sp) == 0 {
			t.Fatalf("DetectLangByShebang(raku) produced no spans")
		}

		// MODULE.bazel.lock is JSON, not Python.
		if got := detectLangPath("MODULE.bazel.lock", ".lock"); got != langJSON {
			t.Fatalf("MODULE.bazel.lock routed to %v, want langJSON", got)
		}

		// Lowercase dockerfile.<code-ext> must not be hijacked as langDockerfile (for any Chroma-backed code ext),
		// while Dockerfile.<variant> stays langDockerfile.
		for _, p := range []string{
			"queries/dockerfile.lua", "dockerfile.php", "dockerfile.cs", "dockerfile.hs",
			"dockerfile.gleam", "dockerfile.odin", "dockerfile.sol", "dockerfile.wgsl",
			"dockerfile.mojo", "dockerfile.bicep", "dockerfile.graphql", "dockerfile.vhdl",
		} {
			if got := detectLangPath(p, fastExtLower(p)); got == langDockerfile {
				t.Fatalf("%s falsely routed to langDockerfile", p)
			}
		}
		for _, p := range []string{
			"Dockerfile.prod", "Dockerfile.build", "Dockerfile.slim", "Dockerfile.service",
			"Dockerfile.image", "Dockerfile.target", "Dockerfile.tmpl", "Containerfile.dev",
		} {
			if got := detectLangPath(p, fastExtLower(p)); got != langDockerfile {
				t.Fatalf("%s routed to %v, want langDockerfile", p, got)
			}
		}
	})
}
