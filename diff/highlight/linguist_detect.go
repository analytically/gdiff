package highlight

import (
	"path/filepath"
	"strings"

	"github.com/alecthomas/chroma/v3/lexers"
)

// ResolveLanguageOverride maps a GitHub Linguist language name or alias
// (e.g. from `.gitattributes` `linguist-language=Go` or Vim/Emacs modelines)
// to a synthetic filename recognized by native lexers or Chroma fallback.
func ResolveLanguageOverride(langName string) string {
	s := strings.TrimSpace(langName)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	// Normalize spaces/underscores for multi-word Linguist names ("Objective-C", "JSON with Comments", "Protocol Buffer").
	norm := strings.ReplaceAll(strings.ReplaceAll(low, " ", "-"), "_", "-")
	switch norm {
	case "go", "golang":
		return "override.go"
	case "go-module", "go-mod", "gomod", "go.mod", "go-work", "gowork":
		return "go.mod"
	case "go-checksums", "go-sum", "gosum", "go.sum":
		return "go.sum"
	case "c":
		return "override.c"
	case "c++", "cpp", "cxx":
		return "override.cpp"
	case "objective-c", "objc", "obj-c", "objective-c++", "obj-c++", "objc++":
		return "override.mm"
	case "cuda":
		return "override.cu"
	case "opencl":
		return "override.cl"
	case "metal":
		return "override.metal"
	case "glsl", "hlsl", "shaderlab":
		return "override.glsl"
	case "rust", "rs":
		return "override.rs"
	case "python", "python3", "py", "starlark", "bazel", "bzl", "cython", "sage":
		return "override.py"
	case "javascript", "js", "node", "ecmascript":
		return "override.js"
	case "jsx":
		return "override.jsx"
	case "typescript", "ts":
		return "override.ts"
	case "tsx":
		return "override.tsx"
	case "java":
		return "override.java"
	case "kotlin", "kt":
		return "override.kt"
	case "swift":
		return "override.swift"
	case "zig", "zon":
		return "override.zig"
	case "blood":
		return "override.blood"
	case "ruby", "rb", "jruby", "rake":
		return "override.rb"
	case "shell", "sh", "bash", "zsh", "ksh", "dash", "ash", "fish", "gentoo-ebuild":
		return "override.sh"
	case "powershell", "pwsh", "posh":
		return "override.ps1"
	case "batchfile", "dosbatch", "bat", "cmd":
		return "override.bat"
	case "nix", "nixos":
		return "override.nix"
	case "sql", "plpgsql", "plsql", "tsql", "mysql", "postgresql", "sqlite":
		return "override.sql"
	case "html", "xhtml":
		return "override.html"
	case "xml", "svg", "xsd", "xslt", "plist", "xaml":
		return "override.xml"
	case "vue":
		return "override.vue"
	case "svelte":
		return "override.svelte"
	case "jinja", "jinja2", "django", "html+django", "html+jinja":
		return "override.j2"
	case "css", "postcss":
		return "override.css"
	case "scss", "sass":
		return "override.scss"
	case "less":
		return "override.less"
	case "hcl", "terraform", "opentofu":
		return "override.tf"
	case "protocol-buffer", "protobuf", "proto":
		return "override.proto"
	case "dockerfile", "containerfile", "docker":
		return "Dockerfile"
	case "json":
		return "override.json"
	case "json-with-comments", "jsonc", "json5", "jsonl":
		return "override.jsonc"
	case "yaml", "yml":
		return "override.yaml"
	case "toml":
		return "override.toml"
	case "ini", "gitconfig", "properties", "dosini":
		return "override.ini"
	case "markdown", "md", "mdx", "rmarkdown":
		return "override.md"
	case "assembly", "asm", "nasm", "gas", "unix-assembly":
		return "override.s"
	case "ptx", "nvidia-ptx":
		return "override.ptx"
	case "nvidia-sass", "cuda-sass":
		return "override.sass"
	case "ignore-list", "gitignore":
		return ".gitignore"
	case "git-attributes", "gitattributes", "codeowners":
		return ".gitattributes"
	case "elixir", "ex":
		return "override.ex"
	case "c#", "csharp":
		return "override.cs"
	case "f#", "fsharp":
		return "chroma:FSharp"
	case "makefile", "make":
		return "Makefile"
	case "cmake":
		return "CMakeLists.txt"
	case "just", "justfile":
		return "Justfile"
	case "matlab", "octave":
		return "chroma:MATLAB"
	case "prolog":
		return "chroma:Prolog"
	case "coq", "rocq", "rocq-prover":
		return "chroma:Coq"
	case "verilog":
		return "chroma:verilog"
	case "systemverilog":
		return "chroma:systemverilog"
	case "perl", "cperl":
		return "override.pl"
	case "raku", "perl6", "perl-6":
		return "override.raku"
	case "php":
		return "override.php"
	case "lua":
		return "override.lua"
	case "r":
		return "override.r"
	case "julia":
		return "override.jl"
	case "dart":
		return "override.dart"
	case "scala", "scala2", "scala3", "sbt", "dotty":
		return "override.scala"
	case "groovy":
		return "override.groovy"
	case "haskell":
		return "override.hs"
	case "ocaml":
		return "override.ml"
	case "erlang":
		return "override.erl"
	case "clojure":
		return "override.clj"
	case "graphql":
		return "override.graphql"
	case "diff", "patch":
		return "override.diff"
	case "vim-script", "vim", "viml":
		return "override.vim"
	case "awk":
		return "override.awk"
	case "tcl":
		return "override.tcl"
	case "text", "plain-text", "fundamental", "none":
		return ""
	default:
		if !strings.ContainsAny(norm, "/\\ \t") {
			syn := ResolveFenceLangFile(norm)
			if strings.HasPrefix(syn, "chroma:") || detectLangPath(syn, fastExtLower(syn)) != langNone || lexers.Match(syn) != nil {
				return syn
			}
		}
		return ""
	}
}

// DetectLangByShebang maps a '#!' first line to a synthetic filename so
// extensionless scripts get syntax highlighting (matching GitHub Linguist's
// interpreter table, including `env -S`, `uv run --script`, `deno`, `bun`, `tsx`).
func DetectLangByShebang(firstLine string) string {
	if !strings.HasPrefix(firstLine, "#!") {
		return ""
	}
	line := strings.TrimSpace(firstLine[2:])
	fields := splitShebangFields(line)
	if len(fields) == 0 {
		return ""
	}
	cmd := filepath.Base(fields[0])
	rest := fields[1:]
	if cmd == "env" {
		cmd, rest = unwrapEnvCommand(rest)
		if cmd == "" {
			return ""
		}
	}
	// Unwrap modern polyglot script runners (`uv run`, `go run`, `cargo -Zscript`, `npx tsx`, `busybox sh`).
	switch cmd {
	case "uv":
		// PEP 723 inline metadata scripts: `#!/usr/bin/env -S uv run --script`
		return "script.py"
	case "go":
		if len(rest) > 0 && rest[0] == "run" {
			return "script.go"
		}
	case "cargo":
		return "script.rs"
	case "npx", "pnpm", "yarn":
		for _, tok := range rest {
			if strings.HasPrefix(tok, "-") {
				continue
			}
			if syn := mapInterpreterToFile(filepath.Base(tok)); syn != "" {
				return syn
			}
			break
		}
	case "busybox":
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			if syn := mapInterpreterToFile(filepath.Base(rest[0])); syn != "" {
				return syn
			}
		}
		return "script.sh"
	}
	return mapInterpreterToFile(cmd)
}

func splitShebangFields(s string) []string {
	var out []string
	n := len(s)
	i := 0
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			j := i + 1
			for j < n && s[j] != q {
				if q == '"' && s[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				j++
			}
			inner := s[i+1 : j]
			// Expand `env -S "uv run --script"` quoted split-strings into tokens.
			out = append(out, strings.Fields(inner)...)
			if j < n {
				j++
			}
			i = j
			continue
		}
		j := i
		for j < n && s[j] != ' ' && s[j] != '\t' && s[j] != '\r' {
			j++
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

func unwrapEnvCommand(args []string) (string, []string) {
	for i := 0; i < len(args); i++ {
		f := args[i]
		if f == "--" {
			if i+1 < len(args) {
				return filepath.Base(args[i+1]), args[i+2:]
			}
			return "", nil
		}
		if strings.HasPrefix(f, "-") {
			// Skip env flags that take a separate argument (-u VAR, -C DIR, -P PATH).
			if f == "-u" || f == "--unset" || f == "-C" || f == "--chdir" || f == "-P" || f == "-a" || f == "--argv0" {
				i++
			}
			continue
		}
		if eq := strings.IndexByte(f, '='); eq > 0 {
			continue
		}
		return filepath.Base(f), args[i+1:]
	}
	return "", nil
}

func stripTrailingVersion(cmd string) string {
	// Normalize e.g. "python3.13" -> "python", "ruby3.3" -> "ruby", "lua5.4" -> "lua", "php8.3" -> "php".
	end := len(cmd)
	for end > 0 {
		c := cmd[end-1]
		if (c >= '0' && c <= '9') || c == '.' {
			end--
			continue
		}
		break
	}
	if end > 0 && end < len(cmd) {
		if cmd[end-1] == '-' && end > 1 {
			end--
		}
		return cmd[:end]
	}
	return cmd
}

func mapInterpreterToFile(cmd string) string {
	low := strings.ToLower(cmd)
	base := stripTrailingVersion(low)
	switch {
	case low == "sh" || low == "bash" || low == "zsh" || low == "dash" || low == "ksh" ||
		low == "ash" || low == "mksh" || low == "pdksh" || low == "csh" || low == "tcsh" || low == "fish":
		return "script.sh"
	case base == "python" || base == "pypy" || low == "micropython" || low == "jython":
		return "script.py"
	case low == "tsx" || low == "ts-node":
		return "script.ts"
	case low == "node" || low == "nodejs" || low == "deno" || low == "bun" ||
		low == "qjs" || low == "d8" || low == "rhino" || low == "osascript":
		return "script.js"
	case base == "ruby" || low == "jruby" || low == "macruby" || low == "rake":
		return "script.rb"
	case base == "perl" || low == "cperl":
		return "script.pl"
	case low == "raku" || low == "rakudo":
		return "script.raku"
	case base == "lua" || base == "luajit":
		return "script.lua"
	case base == "tclsh" || base == "wish" || low == "expect":
		return "script.tcl"
	case low == "awk" || low == "gawk" || low == "mawk" || low == "nawk":
		return "script.awk"
	case low == "sed" || low == "gsed":
		return "script.sed"
	case base == "php":
		return "script.php"
	case low == "elixir":
		return "script.exs"
	case low == "escript":
		return "script.erl"
	case low == "groovy":
		return "script.groovy"
	case low == "kotlin" || low == "kotlinc":
		return "script.kts"
	case low == "swift":
		return "script.swift"
	case low == "scala" || low == "scala-cli" || low == "amm" || low == "mill":
		return "script.scala"
	case low == "rscript":
		return "script.r"
	case low == "julia":
		return "script.jl"
	case low == "pwsh" || low == "powershell":
		return "script.ps1"
	case low == "nix-shell":
		return "script.sh"
	case low == "dart":
		return "script.dart"
	case low == "crystal":
		return "script.cr"
	case low == "guile" || low == "racket":
		return "script.scm"
	case low == "sbcl":
		return "script.lisp"
	case low == "gorun":
		return "script.go"
	case low == "rust-script" || low == "run-cargo-script":
		return "script.rs"
	case low == "blood":
		return "script.blood"
	case low == "make" || low == "gmake":
		return "Makefile"
	default:
		return ""
	}
}

// DetectLangByModeline inspects the top and bottom lines for Vim (`vim: ft=...`)
// and Emacs (`-*- mode: ... -*-` / `-*- lang -*-`) editor modelines, matching
// GitHub Linguist's `lib/linguist/strategy/modeline.rb`.
func DetectLangByModeline(lines []string) string {
	const window = 5
	n := len(lines)
	for i := 0; i < n && i < window; i++ {
		if syn := parseSingleModeline(lines[i]); syn != "" {
			return syn
		}
	}
	start := max(window, n-window)
	for i := start; i < n; i++ {
		if syn := parseSingleModeline(lines[i]); syn != "" {
			return syn
		}
	}
	return ""
}

func parseSingleModeline(line string) string {
	if len(line) > 512 {
		return ""
	}
	low := strings.ToLower(line)
	// Emacs modeline: -*- mode: python; indent-tabs-mode: nil -*- or -*- python -*-
	if s := strings.Index(low, "-*-"); s >= 0 {
		rest := low[s+3:]
		if e := strings.Index(rest, "-*-"); e >= 0 {
			body := strings.TrimSpace(rest[:e])
			if body != "" {
				if strings.Contains(body, ":") {
					for _, part := range strings.Split(body, ";") {
						kv := strings.SplitN(part, ":", 2)
						if len(kv) == 2 && strings.TrimSpace(kv[0]) == "mode" {
							val := strings.TrimSpace(kv[1])
							if syn := ResolveLanguageOverride(val); syn != "" {
								return syn
							}
						}
					}
				} else if !strings.ContainsAny(body, " \t;") {
					if syn := ResolveLanguageOverride(body); syn != "" {
						return syn
					}
				}
			}
		}
	}
	// Vim modeline: `vim: set ft=yaml:` or `vi: filetype=python`
	for _, tag := range []string{"vim:", "vi:", "ex:"} {
		idx := strings.Index(low, tag)
		if idx < 0 {
			continue
		}
		if idx > 0 {
			prev := low[idx-1]
			if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') || prev == '_' {
				continue
			}
		}
		rest := low[idx+len(tag):]
		for _, key := range []string{"filetype=", "ft=", "syntax="} {
			if k := strings.Index(rest, key); k >= 0 {
				if k > 0 && rest[k-1] >= 'a' && rest[k-1] <= 'z' {
					continue
				}
				val := rest[k+len(key):]
				end := 0
				for end < len(val) {
					c := val[end]
					if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '+' || c == '#' || c == '.' {
						end++
						continue
					}
					break
				}
				if end > 0 {
					if syn := ResolveLanguageOverride(val[:end]); syn != "" {
						return syn
					}
				}
			}
		}
	}
	return ""
}

// ResolvePathWithContent applies GitHub Linguist's ordered detection cascade
// (`.gitattributes` override -> Vim/Emacs modelines -> exact filenames ->
// shebang / `#!nix-shell -i` / `exec` -> XML header -> `heuristics.yml` content disambiguation)
// and returns the effective path to pass to Highlighter.
func ResolvePathWithContent(filePath, langOverride string, sampleLines []string) string {
	if langOverride != "" {
		if syn := ResolveLanguageOverride(langOverride); syn != "" {
			return syn
		}
	}
	ext := fastExtLower(filePath)
	base := fastBaseName(filePath)

	// Exact filename matches win before generic extensions/shebangs.
	if detectLangByFilename(base) != langNone {
		return filePath
	}

	// Editor modelines apply to extensionless or generic/ambiguous template/config extensions.
	if isModelineEligibleExt(ext) && len(sampleLines) > 0 {
		if syn := DetectLangByModeline(sampleLines); syn != "" {
			return syn
		}
	}

	// Shebang + `#!nix-shell -i <interp>` + polyglot `exec <interp>` for extensionless or template/unknown extensions.
	if len(sampleLines) > 0 && isShebangEligiblePath(filePath, ext) {
		if syn := detectShebangCascade(sampleLines); syn != "" {
			return syn
		}
	}

	// Ambiguous extension content disambiguation (`heuristics.yml`).
	if len(sampleLines) > 0 {
		if syn := disambiguateByContent(ext, sampleLines); syn != "" {
			return syn
		}
	}

	// XML header fallback (`<?xml ...`) for custom/unrecognized extensions.
	if len(sampleLines) > 0 && detectLangPath(filePath, ext) == langNone && isXMLHeader(sampleLines) {
		return "heuristic.xml"
	}

	return filePath
}

func isModelineEligibleExt(ext string) bool {
	switch ext {
	case "", ".inc", ".in", ".tmpl", ".tpl", ".conf", ".cfg", ".rc", ".local", ".example", ".sample", ".dist":
		return true
	}
	return false
}

func isShebangEligiblePath(filePath, ext string) bool {
	if ext == "" || isModelineEligibleExt(ext) {
		return true
	}
	if detectLangPath(filePath, ext) != langNone || chromaMatchAlias(ext) != "" {
		return false
	}
	return lexers.Match(filePath) == nil
}

func detectShebangCascade(lines []string) string {
	first := lines[0]
	// Check `#!nix-shell -i <interpreter>` on line 2 when line 1 is `#!/usr/bin/env nix-shell`.
	if strings.HasPrefix(first, "#!") && strings.Contains(first, "nix-shell") && len(lines) > 1 {
		second := strings.TrimSpace(lines[1])
		if strings.HasPrefix(second, "#!") && strings.Contains(second, "nix-shell") {
			fields := splitShebangFields(second[2:])
			for i := 0; i+1 < len(fields); i++ {
				if fields[i] == "-i" {
					if syn := mapInterpreterToFile(filepath.Base(fields[i+1])); syn != "" {
						return syn
					}
				}
			}
		}
	}
	syn := DetectLangByShebang(first)
	// Tcl/Guile/Node polyglot `#!/bin/sh` + `exec tclsh "$0" "$@"` wrapper on lines 2-4.
	if syn == "script.sh" {
		limit := min(len(lines), 5)
		for i := 1; i < limit; i++ {
			t := strings.TrimSpace(lines[i])
			if strings.HasPrefix(t, "exec ") {
				fields := splitShebangFields(t[5:])
				if len(fields) > 0 {
					if sub := mapInterpreterToFile(filepath.Base(fields[0])); sub != "" && sub != "script.sh" {
						return sub
					}
				}
			}
		}
	}
	return syn
}

func isXMLHeader(lines []string) bool {
	for i := 0; i < len(lines) && i < 3; i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		return strings.HasPrefix(t, "<?xml ") || strings.HasPrefix(t, "<?xml?>")
	}
	return false
}

func disambiguateByContent(ext string, lines []string) string {
	switch ext {
	case ".sass":
		if isSassStylesheetSample(lines) {
			return "heuristic.scss"
		}
	case ".mod":
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if strings.HasPrefix(t, "module ") || (strings.HasPrefix(t, "go 1.") && len(t) >= 6) {
				return "go.mod"
			}
		}
	case ".m":
		objcScore, matlabScore := 0, 0
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == "" {
				continue
			}
			if strings.HasPrefix(t, "#import ") || strings.HasPrefix(t, "#include ") ||
				strings.HasPrefix(t, "@interface ") || strings.HasPrefix(t, "@implementation ") ||
				strings.HasPrefix(t, "@protocol ") || strings.HasPrefix(t, "@property") ||
				strings.Contains(t, "NS_ASSUME_NONNULL") {
				objcScore += 2
			}
			if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") {
				objcScore++
			}
			if strings.HasPrefix(t, "%") || strings.HasPrefix(t, "function ") ||
				strings.HasPrefix(t, "function [") || strings.HasPrefix(t, "classdef ") {
				matlabScore += 2
			}
		}
		if objcScore > matlabScore && objcScore > 0 {
			return "heuristic.mm"
		}
		if matlabScore > objcScore && matlabScore > 0 {
			return "chroma:MATLAB"
		}
	case ".v":
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == "" {
				continue
			}
			if strings.HasPrefix(t, "module ") || t == "endmodule" || strings.HasPrefix(t, "`timescale") ||
				strings.HasPrefix(t, "always @") || strings.HasPrefix(t, "always_ff") || strings.HasPrefix(t, "wire ") {
				return "chroma:systemverilog"
			}
			if strings.HasPrefix(t, "Require Import ") || strings.HasPrefix(t, "Require Export ") ||
				strings.HasPrefix(t, "Theorem ") || strings.HasPrefix(t, "Lemma ") ||
				strings.HasPrefix(t, "Inductive ") || t == "Proof." || t == "Qed." {
				return "chroma:Coq"
			}
		}
	case ".pl", ".pm":
		prologScore, perlScore := 0, 0
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if strings.HasPrefix(t, "use strict") || strings.HasPrefix(t, "use warnings") ||
				strings.HasPrefix(t, "package ") || strings.HasPrefix(t, "my $") || strings.HasPrefix(t, "our $") ||
				strings.HasPrefix(t, "sub ") {
				perlScore += 2
			}
			if strings.HasPrefix(t, ":- ") || strings.HasPrefix(t, ":-module(") ||
				(strings.Contains(t, " :- ") && strings.HasSuffix(t, ".")) {
				prologScore += 2
			}
		}
		if prologScore > perlScore && prologScore > 0 {
			return "chroma:Prolog"
		}
	case ".inc":
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == "" {
				continue
			}
			if strings.HasPrefix(t, "<?php") {
				return "heuristic.php"
			}
			if strings.HasPrefix(t, "#include ") || strings.HasPrefix(t, "#ifndef ") ||
				strings.HasPrefix(t, "#ifdef ") || strings.HasPrefix(t, "#pragma once") {
				return "heuristic.h"
			}
			if strings.HasPrefix(t, "%include ") || strings.HasPrefix(t, "section .") || strings.HasPrefix(t, ";") {
				return "heuristic.asm"
			}
		}
	}
	return ""
}

func isSassStylesheetSample(lines []string) bool {
	cssScore, gpuScore := 0, 0
	for _, ln := range lines {
		if isGPUSassLine(ln) {
			gpuScore += 2
		} else if isSassStylesheetLine(ln) {
			cssScore += 2
		}
	}
	return cssScore > gpuScore
}

// isGPUSassLine checks for NVIDIA CUDA SASS assembly markers (`/*0000*/`, `@!P0`, `.headerflags`, `;` instruction end).
func isGPUSassLine(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return false
	}
	if strings.HasPrefix(t, "/*") && len(t) >= 8 && t[6] == '*' && t[7] == '/' &&
		isHexDigitASCII(t[2]) && isHexDigitASCII(t[3]) {
		return true
	}
	if strings.HasPrefix(t, "@P") || strings.HasPrefix(t, "@!P") || strings.HasPrefix(t, "@UP") || strings.HasPrefix(t, "@!UP") ||
		strings.HasPrefix(t, ".headerflags") || strings.HasPrefix(t, ".section") || strings.HasPrefix(t, "Function :") {
		return true
	}
	if strings.HasSuffix(t, ";") && (strings.Contains(t, " R") || strings.Contains(t, ", RZ") || strings.Contains(t, " UR") || strings.Contains(t, "c[0x")) {
		return true
	}
	return false
}

// isSassStylesheetLine reports whether a single `.sass` line uses Indented Sass CSS syntax
// (`$var:`, `@mixin`/`@include`/`@use`/`@import`, `&:hover`, or `property: value` without `;`).
func isSassStylesheetLine(line string) bool {
	if isGPUSassLine(line) {
		return false
	}
	t := strings.TrimSpace(line)
	if idx := strings.Index(t, "*/"); idx >= 0 {
		t = strings.TrimSpace(t[idx+2:])
	}
	if t == "" {
		return false
	}
	if t[0] == '$' || strings.HasPrefix(t, "&:") || strings.HasPrefix(t, "&.") || strings.HasPrefix(t, "&-") || strings.HasPrefix(t, "#{") {
		return true
	}
	if t[0] == '@' {
		for _, kw := range []string{"@use ", "@forward ", "@import ", "@mixin ", "@include ", "@extend ", "@function ", "@return ", "@media ", "@keyframes ", "@if ", "@else", "@each ", "@for "} {
			if strings.HasPrefix(t, kw) {
				return true
			}
		}
	}
	// Indented Sass property: `background-color: #fff` (lowercase CSS property before `: `, no trailing `;`).
	if !strings.HasSuffix(t, ";") {
		if colon := strings.IndexByte(t, ':'); colon > 1 && colon+1 < len(t) && (t[colon+1] == ' ' || t[colon+1] == '\t') {
			validProp := true
			for i := 0; i < colon; i++ {
				c := t[i]
				if (c < 'a' || c > 'z') && c != '-' {
					validProp = false
					break
				}
			}
			if validProp {
				return true
			}
		}
	}
	return false
}

func isHexDigitASCII(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
