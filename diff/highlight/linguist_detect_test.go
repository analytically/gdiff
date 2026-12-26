package highlight

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func testLinguistPalette() Palette {
	return Palette{
		FG:      tcell.NewRGBColor(212, 212, 212),
		Muted:   tcell.NewRGBColor(110, 118, 129),
		Accent:  tcell.NewRGBColor(88, 166, 255),
		Keyword: tcell.NewRGBColor(255, 123, 114),
		Type:    tcell.NewRGBColor(121, 192, 255),
		Func:    tcell.NewRGBColor(210, 168, 255),
		String:  tcell.NewRGBColor(165, 214, 255),
		Number:  tcell.NewRGBColor(242, 204, 96),
		Warning: tcell.NewRGBColor(255, 166, 87),
		Comment: tcell.NewRGBColor(139, 148, 158),
	}
}

func spanColorFor(line string, spans []Span, substr string) tcell.Color {
	for _, sp := range spans {
		if sp.Start >= 0 && sp.End <= len(line) && line[sp.Start:sp.End] == substr {
			return sp.FG
		}
	}
	return tcell.ColorDefault
}

func TestGoModAndGoSumNativeHighlighting(t *testing.T) {
	h := New("github-dark")
	pal := testLinguistPalette()
	h.SetPalette(pal)

	modLine := "replace github.com/old/pkg v1.2.3 => ./local/pkg // override"
	spans := h.Line("go.mod", modLine)
	if got := spanColorFor(modLine, spans, "replace"); got != pal.Keyword {
		t.Fatalf("expected 'replace' Keyword, got %v (spans=%+v)", got, spans)
	}
	if got := spanColorFor(modLine, spans, "github.com/old/pkg"); got != pal.Type {
		t.Fatalf("expected module path Type, got %v", got)
	}
	if got := spanColorFor(modLine, spans, "v1.2.3"); got != pal.Number {
		t.Fatalf("expected version Number, got %v", got)
	}
	if got := spanColorFor(modLine, spans, "=>"); got != pal.Keyword {
		t.Fatalf("expected '=>' Keyword, got %v", got)
	}
	if got := spanColorFor(modLine, spans, "// override"); got != pal.Comment {
		t.Fatalf("expected trailing comment Comment, got %v", got)
	}

	sumLine := "github.com/gdamore/tcell/v2 v2.8.1/go.mod h1:abcdef012345="
	sumSpans := h.Line("go.sum", sumLine)
	if got := spanColorFor(sumLine, sumSpans, "github.com/gdamore/tcell/v2"); got != pal.Type {
		t.Fatalf("expected go.sum module Type, got %v", got)
	}
	if got := spanColorFor(sumLine, sumSpans, "v2.8.1"); got != pal.Number {
		t.Fatalf("expected go.sum version Number, got %v", got)
	}
	if got := spanColorFor(sumLine, sumSpans, "/go.mod"); got != pal.Keyword {
		t.Fatalf("expected '/go.mod' Keyword, got %v", got)
	}
	if got := spanColorFor(sumLine, sumSpans, "h1:"); got != pal.Func {
		t.Fatalf("expected 'h1:' Func, got %v", got)
	}
	if got := spanColorFor(sumLine, sumSpans, "abcdef012345="); got != pal.String {
		t.Fatalf("expected digest String, got %v", got)
	}
}

func TestExactFilenamesAndLockCacheIsolation(t *testing.T) {
	h := New("github-dark")
	pal := testLinguistPalette()
	h.SetPalette(pal)

	// Cargo.lock (TOML) and flake.lock (JSON) share `.lock` but must never collide in the line cache.
	sharedLine := `"version" = "1.0.0"`
	tomlSpans := h.Line("Cargo.lock", sharedLine)
	jsonSpans := h.Line("flake.lock", `"version": "1.0.0"`)
	if len(tomlSpans) == 0 || len(jsonSpans) == 0 {
		t.Fatalf("expected both Cargo.lock and flake.lock highlighted: toml=%+v json=%+v", tomlSpans, jsonSpans)
	}

	owners := "/diff/highlight/* @analytically/core-team"
	ownerSpans := h.Line(".github/CODEOWNERS", owners)
	if got := spanColorFor(owners, ownerSpans, "@analytically/core-team"); got != pal.Type {
		t.Fatalf("expected CODEOWNERS @team highlighted as Type, got %v (spans=%+v)", got, ownerSpans)
	}

	for _, f := range []string{"Gemfile", "Rakefile", "Fastfile", "BUILD.bazel", "Tiltfile", "PKGBUILD", ".env.production"} {
		if detectLangPath(f, fastExtLower(f)) == langNone {
			t.Errorf("expected native lexer match for exact filename %q", f)
		}
	}
}

func TestShebangModelineAndHeuristicsCascade(t *testing.T) {
	shebangCases := []struct {
		line string
		want string
	}{
		{"#!/usr/bin/env -S uv run --script", "script.py"},
		{"#!/usr/bin/env -u PYTHONPATH python3.13 -u", "script.py"},
		{`#!/usr/bin/env -S "deno run --allow-net"`, "script.js"},
		{"#!/usr/bin/env npx tsx", "script.ts"},
		{"#!/usr/bin/env fish", "script.sh"},
		{"#!/usr/bin/env pwsh", "script.ps1"},
	}
	for _, tc := range shebangCases {
		if got := DetectLangByShebang(tc.line); got != tc.want {
			t.Errorf("DetectLangByShebang(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}

	// nix-shell two-line interpreter directive.
	if got := ResolvePathWithContent("bin/deploy", "", []string{
		"#!/usr/bin/env nix-shell",
		"#!nix-shell -i python3 -p python3Packages.requests",
	}); got != "script.py" {
		t.Fatalf("expected nix-shell -i python3 -> script.py, got %q", got)
	}

	// Vim & Emacs modelines (top and bottom).
	if got := ResolvePathWithContent("etc/custom_config", "", []string{
		"key: value",
		"# vim: set ft=yaml:",
	}); got != "override.yaml" {
		t.Fatalf("expected Vim modeline -> override.yaml, got %q", got)
	}
	if got := ResolvePathWithContent("scripts/tool", "", []string{
		"# -*- mode: ruby; coding: utf-8 -*-",
		"puts 'hi'",
	}); got != "override.rb" {
		t.Fatalf("expected Emacs modeline -> override.rb, got %q", got)
	}
	// Unambiguous .go files must ignore modeline-like comments in test strings.
	if got := ResolvePathWithContent("parser_test.go", "", []string{"// vim: ft=yaml"}); got != "parser_test.go" {
		t.Fatalf("expected .go extension not overridden by modeline comment, got %q", got)
	}

	// .gitattributes linguist-language override beats everything.
	if got := ResolvePathWithContent("views/email.tmpl", "HTML", []string{"<div>hi</div>"}); got != "override.html" {
		t.Fatalf("expected linguist-language=HTML -> override.html, got %q", got)
	}

	// Ambiguous extensions: .sass CSS vs NVIDIA GPU SASS, .m Obj-C vs MATLAB, .v SystemVerilog vs Coq, .pl Prolog.
	if got := ResolvePathWithContent("styles/button.sass", "", []string{
		"$primary: #3b82f6",
		"@mixin pill",
		"  background-color: $primary",
	}); got != "heuristic.scss" {
		t.Fatalf("expected web .sass -> heuristic.scss, got %q", got)
	}
	if got := ResolvePathWithContent("cuda/kernel.sass", "", []string{
		"/*0000*/ @!P0 FFMA R4, R8, UR2, RZ;",
	}); got != "cuda/kernel.sass" {
		t.Fatalf("expected GPU .sass to remain cuda/kernel.sass (langPTX), got %q", got)
	}
	if got := ResolvePathWithContent("ios/App.m", "", []string{
		"#import <Foundation/Foundation.h>",
		"@interface App : NSObject",
	}); got != "heuristic.mm" {
		t.Fatalf("expected Obj-C .m -> heuristic.mm, got %q", got)
	}
	if got := ResolvePathWithContent("dsp/filter.m", "", []string{
		"% Butterworth filter",
		"function [b, a] = design_filter(order)",
	}); got != "chroma:MATLAB" {
		t.Fatalf("expected MATLAB .m -> chroma:MATLAB, got %q", got)
	}
	if got := ResolvePathWithContent("rtl/alu.v", "", []string{
		"`timescale 1ns/1ps",
		"module alu(input wire clk);",
	}); got != "chroma:systemverilog" {
		t.Fatalf("expected Verilog .v -> chroma:systemverilog, got %q", got)
	}
	if got := ResolvePathWithContent("proofs/Nat.v", "", []string{
		"Require Import Arith.",
		"Theorem add_comm : forall n m, n + m = m + n.",
	}); got != "chroma:Coq" {
		t.Fatalf("expected Coq .v -> chroma:Coq, got %q", got)
	}
	if got := ResolvePathWithContent("logic/rules.pl", "", []string{
		"ancestor(X, Y) :- parent(X, Y).",
	}); got != "chroma:Prolog" {
		t.Fatalf("expected Prolog .pl -> chroma:Prolog, got %q", got)
	}

	// Verify both direct single-line .sass CSS and Chroma explicit "chroma:MATLAB" tokenize cleanly.
	h := New("github-dark")
	pal := testLinguistPalette()
	h.SetPalette(pal)
	cssSassLine := "$primary: #3b82f6"
	if spans := h.Line("styles/theme.sass", cssSassLine); len(spans) == 0 {
		t.Fatal("expected single-line styles/theme.sass CSS variable to produce highlight spans")
	}
	if spans := h.Line("chroma:MATLAB", "function y = sq(x)"); len(spans) == 0 {
		t.Fatal("expected chroma:MATLAB explicit lexer lookup to produce highlight spans")
	}

	// Shebang detection on template/unknown extensions (e.g. .git/hooks/pre-commit.sample, bin/run.tool).
	if got := ResolvePathWithContent("hooks/pre-commit.sample", "", []string{"#!/bin/sh", "echo ok"}); got != "script.sh" {
		t.Fatalf("expected pre-commit.sample shebang -> script.sh, got %q", got)
	}
	if got := ResolvePathWithContent("bin/runner.tool", "", []string{"#!/usr/bin/env python3"}); got != "script.py" {
		t.Fatalf("expected runner.tool shebang -> script.py, got %q", got)
	}

	// Multiline block comment closing before property in Indented .sass stays CSS.
	_, st := h.LineState("styles/theme.sass", "$primary: /* comment", StateNormal)
	closeLine := "   end */ background-color: #3b82f6"
	spans, st2 := h.LineState("styles/theme.sass", closeLine, st)
	if st2 != StateNormal || len(spans) < 2 {
		t.Fatalf("expected .sass multiline block comment close + CSS property highlighted, got st=%v spans=%+v", st2, spans)
	}
}

func TestAdversarialTDDShebangGoRunAndRustScript(t *testing.T) {
	if got := DetectLangByShebang("#!/usr/bin/env -S go run"); got != "script.go" {
		t.Fatalf("expected env -S go run shebang -> script.go, got %q", got)
	}
	if got := DetectLangByShebang("#!/usr/bin/env rust-script"); got != "script.rs" {
		t.Fatalf("expected rust-script shebang -> script.rs, got %q", got)
	}
	if got := DetectLangByShebang("#!/usr/bin/env -S cargo -Zscript"); got != "script.rs" {
		t.Fatalf("expected cargo -Zscript shebang -> script.rs, got %q", got)
	}
}
