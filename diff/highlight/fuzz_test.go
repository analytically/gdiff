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
	files := []string{"a.ts", "b.tsx", "c.json", "d.yaml", "e.toml", "f.sh", "g.nix", "h.py", "i.rs", "j.c", "k.cpp", "l.cl"}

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

	h := New("github-dark-default")
	pal := defaultPalette()
	h.SetPalette(pal)
	files := []string{"main.go", "kernel.cl", "engine.cpp", "mod.c"}

	f.Fuzz(func(t *testing.T, body string) {
		if len(body) > 8192 {
			body = body[:8192]
		}
		lines := strings.Split(body, "\n")
		for _, file := range files {
			for _, initSt := range []LexState{StateNormal, StateBlockComment, StateRawString} {
				if initSt == StateRawString && file != "main.go" {
					continue
				}
				st := initSt
				for _, ln := range lines {
					spans, next := h.LineState(file, ln, st)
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
