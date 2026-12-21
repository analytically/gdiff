package highlight

import (
	"testing"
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
