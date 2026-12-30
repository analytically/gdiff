package highlight

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzHighlightMarkdownAndGo(f *testing.F) {
	f.Add("# Heading **bold** [link](https://example.com) `code`")
	f.Add("> [!WARNING] watch out")
	f.Add("```mermaid")
	f.Add("func (a *App) Run(x int) string { return `json:\"x\"` } // comment")
	f.Add("`unterminated")
	f.Add("\"escaped\\")
	f.Add("'\xff'")
	f.Add("")

	h := New("tokyonight-night")
	pal := defaultPalette()
	h.SetPalette(pal)

	f.Fuzz(func(t *testing.T, line string) {
		for _, file := range []string{"README.md", "main.go"} {
			spans := h.Line(file, line)
			for _, sp := range spans {
				if sp.Start < 0 || sp.End < sp.Start || sp.End > len(line) {
					t.Fatalf("%s: invalid span %+v for line len=%d (%q)", file, sp, len(line), line)
				}
			}
		}
	})
}

func FuzzFastLexAllLanguages(f *testing.F) {
	f.Add(`export const x: number = 42; // hi`)
	f.Add(`"key": "val\"escaped\\`)
	f.Add(`steps: [1, 2] # yaml`)
	f.Add(`[section]`)
	f.Add(`echo "${FOO}" # shell`)
	f.Add(`let pkgs = import ./.; in pkgs`)
	f.Add(`def f(x): return 'unclosed\`)
	f.Add(`pub fn main() { /* unclosed`)
	f.Add(`#include <vector>`)
	f.Add(`#define FOO(x) ((x) + 1.5e-3f)`)
	f.Add(`kernel void k(global const half *p) { return 1'024ULL; }`)
	f.Add(`pub fn greet(name: view str) -> str needs { std.sys.Fs } { "hi $$${name} $name" }`)
	f.Add(`sealed trait Res[+A] derives Eq; given [T](using Show[T]): Codec[T] = s"v=$x ${f"$y%2.2f"}"`)
	f.Add("\xff\xc0\"a\\")
	f.Add("")

	h := New("github-dark-default")
	pal := defaultPalette()
	h.SetPalette(pal)
	files := []string{
		"a.ts", "b.tsx", "c.json", "d.yaml", "e.toml", "f.sh", "g.nix", "h.py", "i.rs", "j.c", "k.cpp", "l.cl",
		"m.sql", "n.java", "o.swift", "p.kt", "q.rb", "r.html", "s.css", "t.tf", "u.proto", "Dockerfile", "v.zig", "w.blood", "x.scala",
	}

	f.Fuzz(func(t *testing.T, line string) {
		for _, file := range files {
			spans := h.Line(file, line)
			for _, sp := range spans {
				if sp.Start < 0 || sp.End < sp.Start || sp.End > len(line) {
					t.Fatalf("%s: invalid span %+v for len=%d (%q)", file, sp, len(line), line)
				}
			}
		}
	})
}

func FuzzHighlightLineState(f *testing.F) {
	f.Add("/* open\nstill open\nend */ return x\n")
	f.Add("const s = `line1\nline2\nline3`; return s\n")
	f.Add("/* a */ /* b\nc */ `d\ne` // tail\n")
	f.Add("/* '\"\n\"\\*/ int x = 1;\n")
	f.Add("	kFoo unsafe.Pointer\n	if c.bar, err = fn(\"x\"); err != nil {\n")
	f.Add("items[0].Name = pkg.Fn(a, b)\n")
	f.Add("func OneLine() { return c.Bar }\n")
	f.Add("\xff\xc0/*\n`\n*/")
	f.Add("")

	f.Add("<!-- open\nstill comment\n--> <div attr=\"<!-- not comment -->\">ok</div>\n")
	f.Add("<div\n  class=\"card\"\n  @click=\"go\"\n>\n")
	f.Add("SELECT 'C:\\' /* open\nstill sql\n*/ FROM `/*not*/` -- /*not\n")
	f.Add("AS $$\nSELECT 'x';\n$$ LANGUAGE sql;\n")
	f.Add("val s = \"\"\"open\nline2\\\"\n\"\"\" /* kt\nend */\n")
	f.Add("let r = r#\"open \"quote\"\nend\"#; const t = `a ${1 + `b`}\nc`;\n")
	f.Add("doc = r'''raw\\'''\n'''open\nend'''\n")
	f.Add("script = ''\n  ''$escaped ${pkgs.stdenv}\n'';\nA''\n'A'./*0\n00A0''0\n./A0''\n")
	f.Add("RUN echo hi \\\n  # mid comment\n  && echo done\n")
	f.Add("`${\"`\n\"\\(\"\n\"#{\"\n\"${\"\n")
	f.Add("#include <foo/*bar.h>\n[[ /* attr */ ]]\n[[ /* open ]]\n1e+4'932; /*\n")
	f.Add("'r\"open\n#[ /* ]\nr###\"multi \"##\n\"###;\n")
	f.Add("x.in /[/*]/\n</> /[/*]/\n<div sep={\"}\"} a=\"1\" />\na! / b! / c\n")
	f.Add("f\"{d['}']}\" # ok\nf\"{\\\"}\" \"\"\"\nre.compile(r\"\\\"#\\\"\")\n")
	f.Add("SELECT [a/*b], 1e-- /*\n\"hi \\(\"/*x*/\")\" /*\n/* outer /* inner */ */\n")
	f.Add("[a#] \"\"\"\n\"${\"/*\"}\" /*\nurl(https://a.b/c) /*\ns = ''a''\\''''\n")
	f.Add("a @r\"\"\"\na @f\"{\"#\"}\" \"\"\"\n[[deprecated(R\"(\" )]]\n[[my_attr(1'000) /* ' )]]\n")
	f.Add("$url(http://a); /*\n.url(http://a) {} /*\na { x: #aurl(http://a) /*\nurl(a'b) '){}'/*\n")
	f.Add("/* outer /* inner\ninner */ still outer\nouter */ val x = 1\n")
	f.Add("x = \"hello ${\"/*\"}\"\nx = ''script ${\"''\"} tail''\nval s = \"outer ${\"inner ${\"}\"}\"}\" /*\n")
	f.Add("let s = \"val = \\(#\")\"#)\" /*\n\\$${\"/*\"}\n")
	f.Add("```golang\nfunc F() { /* open\nend */ }\n```\n~~~dockerfile\nRUN a \\\n\nUSER b\n~~~\n")
	f.Add("pub fn f() { let s = r#\"open \"quote\"\nend\"#; let t = \"$$${r#\"}\"#} $x\" }\n")
	f.Add("val q = s\"\"\"open ${\"\"\"inner\"\"\"}\n  $name ${x + 1}\"\"\"\" /* outer /* inner */\nstill */ val ok = `a/*b`\n")
	f.Add("<script\n  lang=\"ts\">\nconst s = `a\nb`; /* c\n*/</script><style>.a { /*\n*/ }</style>\n")

	h := New("github-dark-default")
	pal := defaultPalette()
	h.SetPalette(pal)
	files := []string{
		"main.go", "go.mod", "README.md", "main.c", "kernel.cl", "engine.cpp", "lib.rs", "main.blood", "app.tsx", "train.py",
		"q.sql", "S.java", "V.swift", "R.kt", "App.scala", "i.html", "App.vue", "t.css", "m.tf", "s.proto",
		"c.jsonc", "cfg.toml", "flake.nix", "Dockerfile", "k.asm", "k.ptx",
	}

	rustRaw1 := rustRawStateForHashes(1)
	rustRaw2 := rustRawStateForHashes(2)
	rustRaw3 := rustRawStateForHashes(3)
	mdGoFence := packMarkdownFenceState(false, 3, resolveMarkdownFenceLang("go"), StateNormal)
	mdDockerContFence := packMarkdownFenceState(true, 3, resolveMarkdownFenceLang("dockerfile"), stateDockerCont)
	htmlScriptComment := packHTMLSubState(stateHTMLScript, stateBlockComment)
	htmlStyleComment := packHTMLSubState(stateHTMLStyle, stateBlockComment)
	nestedBlockDepth2 := stateBlockComment | (1 << 8)
	sqlNamedDollar := sqlDollarStateForTag("$body$")
	scalaInterpDoubleBrace1 := packScalaStringState(scalaStrInterpDouble, 1)
	scalaInterpTripleBrace2 := packScalaStringState(scalaStrInterpTriple, 2)
	cppRawTriple := cppRawStringState(`""`)
	cppRawJSON := cppRawStringState("json")

	validInitState := func(file string, st LexState) bool {
		if st == StateNormal {
			return true
		}
		switch file {
		case "main.go", "app.tsx":
			return st == stateBlockComment || st == stateRawString
		case "kernel.cl", "engine.cpp":
			return st == stateBlockComment || st == stateRawString || st == cppRawTriple || st == cppRawJSON
		case "go.mod":
			return st == stateBlockComment
		case "README.md":
			return st == mdGoFence || st == mdDockerContFence
		case "lib.rs":
			return st == stateBlockComment || st == nestedBlockDepth2 || st == stateRawString || st == rustRaw1 || st == rustRaw2 || st == rustRaw3
		case "main.blood":
			return st == stateRawString || st == rustRaw1 || st == rustRaw2 || st == rustRaw3
		case "train.py":
			return st == stateTripleDouble || st == stateTripleSingle || st == statePyRawTripleDouble || st == statePyRawTripleSingle
		case "q.sql":
			return st == stateBlockComment || st == stateSQLDollarQuote || st == sqlNamedDollar
		case "S.java":
			return st == stateBlockComment || st == stateTripleDouble
		case "V.swift":
			return st == stateBlockComment || st == stateTripleDouble || st == nestedBlockDepth2 || st == rustRaw1 || st == rustRaw2
		case "R.kt":
			return st == stateBlockComment || st == stateLiteralTripleDouble || st == nestedBlockDepth2
		case "App.scala":
			return st == stateBlockComment || st == nestedBlockDepth2 || st == stateLiteralTripleDouble ||
				st == stateScalaInterpTriple || st == stateScalaFmtTriple ||
				st == scalaInterpDoubleBrace1 || st == scalaInterpTripleBrace2
		case "i.html", "App.vue":
			return st == stateHTMLComment || st == stateHTMLTag || st == stateHTMLScriptTag || st == stateHTMLStyleTag ||
				st == stateHTMLScript || st == htmlScriptComment || st == stateHTMLStyle || st == htmlStyleComment
		case "cfg.toml":
			return st == stateTripleDouble || st == stateLiteralTripleSingle
		case "flake.nix":
			return st == stateBlockComment || st == stateNixMultilineString
		case "Dockerfile":
			return st == stateDockerCont
		default:
			return st == stateBlockComment
		}
	}

	allStates := []LexState{
		StateNormal, stateBlockComment, stateRawString,
		stateTripleDouble, stateTripleSingle,
		statePyRawTripleDouble, statePyRawTripleSingle,
		stateLiteralTripleDouble, stateLiteralTripleSingle,
		stateHTMLComment, stateHTMLTag, stateHTMLScriptTag, stateHTMLStyleTag,
		stateHTMLScript, htmlScriptComment, stateHTMLStyle, htmlStyleComment,
		mdGoFence, mdDockerContFence,
		rustRaw1, rustRaw2, rustRaw3,
		stateSQLDollarQuote, sqlNamedDollar, stateNixMultilineString, stateDockerCont,
		nestedBlockDepth2, stateScalaInterpTriple, stateScalaFmtTriple,
		scalaInterpDoubleBrace1, scalaInterpTripleBrace2,
		cppRawTriple, cppRawJSON,
	}

	f.Fuzz(func(t *testing.T, body string) {
		if len(body) > 8192 {
			body = body[:8192]
		}
		lines := strings.Split(body, "\n")
		for _, file := range files {
			for _, initSt := range allStates {
				if !validInitState(file, initSt) {
					continue
				}
				st := initSt
				for _, ln := range lines {
					wantNext := h.NextLexState(file, ln, st)
					spans, next := h.LineState(file, ln, st)
					if next != wantNext {
						t.Fatalf("%s st=%d LineState next=%d != NextLexState=%d for %q", file, st, next, wantNext, ln)
					}
					prevEnd := 0
					valid := utf8.ValidString(ln)
					for _, sp := range spans {
						if sp.Start < 0 || sp.End <= sp.Start || sp.End > len(ln) {
							t.Fatalf("%s st=%d invalid span %+v for len=%d (%q)", file, st, sp, len(ln), ln)
						}
						if sp.Start < prevEnd {
							t.Fatalf("%s st=%d overlapping span %+v prevEnd=%d (%q)", file, st, sp, prevEnd, ln)
						}
						if valid && !utf8.ValidString(ln[sp.Start:sp.End]) {
							t.Fatalf("%s st=%d span splits UTF-8: %q in %q", file, st, ln[sp.Start:sp.End], ln)
						}
						prevEnd = sp.End
					}
					st = next
				}
			}
		}
	})
}
