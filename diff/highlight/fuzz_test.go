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
	f.Add("\xff\xc0\"a\\")
	f.Add("")

	h := New("github-dark-default")
	pal := defaultPalette()
	h.SetPalette(pal)
	files := []string{
		"a.ts", "b.tsx", "c.json", "d.yaml", "e.toml", "f.sh", "g.nix", "h.py", "i.rs", "j.c", "k.cpp", "l.cl",
		"m.sql", "n.java", "o.swift", "p.kt", "q.rb", "r.html", "s.css", "t.tf", "u.proto", "Dockerfile", "v.zig",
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
	f.Add("SELECT 'C:\\' /* open\nstill sql\n*/ FROM `/*not*/` -- /*not\n")
	f.Add("val s = \"\"\"open\nline2\n\"\"\" /* kt\nend */\n")

	h := New("github-dark-default")
	pal := defaultPalette()
	h.SetPalette(pal)
	files := []string{
		"main.go", "kernel.cl", "engine.cpp", "mod.c",
		"q.sql", "S.java", "V.swift", "R.kt", "i.html", "t.css", "m.tf", "s.proto",
	}

	f.Fuzz(func(t *testing.T, body string) {
		if len(body) > 8192 {
			body = body[:8192]
		}
		lines := strings.Split(body, "\n")
		for _, file := range files {
			for _, initSt := range []LexState{StateNormal, StateBlockComment, StateRawString, StateHTMLComment, StatePyTripleDouble} {
				if initSt == StateRawString && file != "main.go" {
					continue
				}
				if initSt == StateHTMLComment && file != "i.html" {
					continue
				}
				if initSt == StateBlockComment && file == "i.html" {
					continue
				}
				if initSt == StatePyTripleDouble && file != "S.java" && file != "V.swift" && file != "R.kt" {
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
