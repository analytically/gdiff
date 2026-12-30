package highlight

import (
	"testing"
	"unicode/utf8"
)

// TestSyntaxLexerGoldenCorpus exercises every native fast lexer (Markdown, Go,
// JS/TS/TSX, JSON, YAML, TOML, Shell, Nix, Python, Rust) against tricky real-world
// snippets inspired by difftastic/chroma testdata, enforcing strict span invariants.
func TestSyntaxLexerGoldenCorpus(t *testing.T) {
	h := New("github-dark")
	pal := defaultPalette()
	h.SetPalette(pal)

	cases := []struct {
		file  string
		lines []string
	}{
		{
			file: "main.go",
			lines: []string{
				`package main`,
				`import ("fmt"; "context")`,
				`type Config struct { Name string ` + "`json:\"name,omitempty\"`" + ` }`,
				`func (c *Config) Load(ctx context.Context, n int) (bool, error) { // comment`,
				`    raw := ` + "`multi\\nraw`" + `, esc := "hi \"world\" \\", ch := '\n'`,
				`    return n > 0 && true, fmt.Errorf("bad: %v", nil)`,
			},
		},
		{
			file: "README.md",
			lines: []string{
				`# H1 Title`,
				`### 11. LLM batch (` + "`BatchState`" + `)`,
				`**bold ` + "`code`" + `** and *italic* and [docs](https://example.com/a)`,
				`> [!WARNING] Watch out for ` + "`nil`" + ` pointers`,
				`- [x] done **task**`,
				`| ` + "`col1`" + ` | [link](pkg/) |`,
				"```mermaid",
				`---`,
				"`unclosed backtick **and bold",
			},
		},
		{
			file: "app.tsx",
			lines: []string{
				`export const greet = async (name: string): Promise<string> => {`,
				"  return `hello ${name}`; // template",
				`  const s = "escaped \"quote\" \\"; const n = 0xff_10;`,
				`  /* unclosed block comment`,
			},
		},
		{
			file: "config.json",
			lines: []string{
				`{"name": "gdiff", "port": 8080, "ok": true, "err": null}`,
				`  "escaped": "a\"b\\c\nd"`,
				`  "unterminated`,
			},
		},
		{
			file: "dag.yaml",
			lines: []string{
				`name: pipeline # comment`,
				`  steps: ["clean", 'split', 42, true]`,
			},
		},
		{
			file: "config.toml",
			lines: []string{
				`[ui.display]`,
				`mode = "unified" # default`,
				`wheel_lines = 3`,
			},
		},
		{
			file: "run.sh",
			lines: []string{
				`#!/usr/bin/env bash`,
				`export FOO="${BAR:-default}" # inline comment`,
				`echo 'literal $VAR' && exit 0`,
			},
		},
		{
			file: "flake.nix",
			lines: []string{
				`{ pkgs ? import <nixpkgs> {} }:`,
				`let msg = "hi ${pkgs.name}"; in pkgs.mkShell { inherit msg; } # nix`,
			},
		},
		{
			file: "train.py",
			lines: []string{
				`@dataclass`,
				`def step(x: int, msg: str = "ok") -> None: # comment`,
				`    return f"val={x}" if x >= 0 else None`,
			},
		},
		{
			file: "lib.rs",
			lines: []string{
				`pub fn parse<'a>(s: &'a str) -> Result<usize, ()> { // rust`,
				`    let x: u64 = 1_024; Ok(x as usize)`,
				`    /* block comment */`,
			},
		},
		{
			file: "unicode.go",
			lines: []string{
				`// 日本語コメント 🚀`,
				`const s = "こんにちは世界"`,
			},
		},
		{
			file: "attention_fp16_flash.cl",
			lines: []string{
				`#define PAGED512_ONLINE_SOFTMAX_FAST(idx) \`,
				`#pragma unroll 1`,
				`kernel void mha_f32_gqa_fp16_paged_d512(global const half * restrict k) {`,
				`    local float smemL[2][8]; // 64 B`,
				`    float m_max[4] = {-INFINITY, -INFINITY, 0.0f, 1.5e-3f};`,
				`    barrier(CLK_LOCAL_MEM_FENCE);`,
				`}`,
			},
		},
		{
			file: "engine.cpp",
			lines: []string{
				`#include <vector>`,
				`#include "engine.hpp"`,
				`constexpr uint64_t kMaxBatch = 1'024ULL;`,
				`static inline std::vector<float4> Run(size_t n, void* ptr = nullptr) noexcept {`,
				`    return {}; /* block comment */`,
				`}`,
			},
		},
		{
			file: "query.sql",
			lines: []string{
				`SELECT u.id, COUNT(o.total) AS orders, 'it''s ok', E'line\n2' FROM "users" u`,
				`WHERE u.active = TRUE AND u.region = $1 AND u.tag = :tag /* inline */ -- summary`,
			},
		},
		{
			file: "Service.java",
			lines: []string{
				`package com.example.api;`,
				`import static java.util.Objects.requireNonNull;`,
				`@Override public final CompletableFuture<User> fetch(String id, int ms) { return client.get("/u/" + id, 2500); }`,
			},
		},
		{
			file: "ViewModel.swift",
			lines: []string{
				`#if canImport(SwiftUI)`,
				`@MainActor public func refresh(limit: Int = 50) async throws -> [FeedItem] { nil }`,
				`#endif`,
			},
		},
		{
			file: "Repository.kt",
			lines: []string{
				`package com.squareup.moshi`,
				`suspend fun ` + "`load profile`" + `(id: String): Result<UserProfile> = api.getUser(id)`,
			},
		},
		{
			file: "worker.rb",
			lines: []string{
				`def perform(account_id, retry_count: 3, mode: :fast)`,
				`  @client.enqueue!($global_queue, active?: true) # enqueue`,
				`end`,
			},
		},
		{
			file: "index.html",
			lines: []string{
				`<!DOCTYPE html>`,
				`<div class="card" data-tpl="<!-- attr -->">{{ user.name }} &amp; <!-- comment --></div>`,
			},
		},
		{
			file: "theme.css",
			lines: []string{
				`@media (prefers-color-scheme: dark) {`,
				`  .card:hover > #title { --accent: #7aa2f7; color: var(--accent); padding: 0.75rem 1rem !important; }`,
				`}`,
			},
		},
		{
			file: "main.tf",
			lines: []string{
				`resource "aws_s3_bucket" "artifacts" {`,
				`  bucket = "prod-builds" # bucket name`,
				`  force_destroy = false`,
				`}`,
			},
		},
		{
			file: "service.proto",
			lines: []string{
				`syntax = "proto3";`,
				`message SearchRequest { repeated string tags = 1; int64 limit = 2; Status status = 3; } // proto`,
			},
		},
		{
			file: "Dockerfile.prod",
			lines: []string{
				`# syntax=docker/dockerfile:1`,
				`FROM golang:1.25-alpine AS builder`,
				`RUN --mount=type=cache,target=/root/.cache CGO_ENABLED=0 go build -o /app ./cmd/app`,
				`EXPOSE 8080`,
			},
		},
		{
			file: "alloc.zig",
			lines: []string{
				`const std = @import("std");`,
				`pub fn allocBuf(allocator: std.mem.Allocator, n: usize) ![]u8 { return try allocator.alloc(u8, n); }`,
			},
		},
		{
			file: "shop.blood",
			lines: []string{
				`namespace shop`,
				`@derive(std.Json, Eq, Show)`,
				`pub struct Item { name: str, price: u64, qty: u64 = 1 }`,
				`pub fn Item.total(item: view Item) -> u64 needs { std.sys.Fs } fails { IoError } {`,
				`    let msg = "total for $name: $$${item.price * item.qty}\n"`,
				`    let raw = r#"raw "quote" $literal"#; let bytes = b"hi\x00"`,
				`    item.price * item.qty // compute total`,
				`}`,
			},
		},
		{
			file: "Service.scala",
			lines: []string{
				`import scala.collection.mutable.{Map as MMap}`,
				`sealed trait Result[+E, +A] derives Eq`,
				`final case class User(id: Long, name: String)`,
				`@tailrec def compute[A](xs: List[A])(using Show[A]): String = f"$xs%s = ${xs.size}%04d%%"`,
				"val q = s\"\"\"SELECT * FROM users WHERE name = ${`user`}\"\"\" /* outer /* inner */ */",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			for _, ln := range tc.lines {
				spans := h.Line(tc.file, ln)
				prevEnd := 0
				valid := utf8.ValidString(ln)
				for i, sp := range spans {
					if sp.Start < 0 || sp.End <= sp.Start || sp.End > len(ln) {
						t.Fatalf("%s invalid span[%d]=%+v for len=%d line=%q", tc.file, i, sp, len(ln), ln)
					}
					if i > 0 && sp.Start < prevEnd {
						t.Fatalf("%s overlapping span[%d]=%+v prevEnd=%d line=%q", tc.file, i, sp, prevEnd, ln)
					}
					if valid && !utf8.ValidString(ln[sp.Start:sp.End]) {
						t.Fatalf("%s span[%d] splits UTF-8: %q in %q", tc.file, i, ln[sp.Start:sp.End], ln)
					}
					prevEnd = sp.End
				}
			}
		})
	}
}

func TestCLexerSemanticHighlights(t *testing.T) {
	pal := Palette{
		FG: 1, Muted: 2, Accent: 3, Keyword: 4, Type: 5,
		Func: 6, String: 7, Number: 8, Warning: 9, Error: 10, Comment: 11,
	}
	checkTok := func(line, tok string, wantFG int) {
		t.Helper()
		spans := highlightCLine(line, pal)
		for _, sp := range spans {
			if line[sp.Start:sp.End] == tok && int(sp.FG) == wantFG {
				return
			}
		}
		t.Fatalf("line %q: token %q not highlighted with FG=%d (spans=%+v)", line, tok, wantFG, spans)
	}
	checkTok(`#include <vector>`, "#include", int(pal.Keyword))
	checkTok(`#include <vector>`, "<vector>", int(pal.String))
	checkTok(`#define MAX_LEN 64`, "MAX_LEN", int(pal.Func))
	checkTok(`kernel void foo(global const half *k) {`, "kernel", int(pal.Keyword))
	checkTok(`kernel void foo(global const half *k) {`, "global", int(pal.Keyword))
	checkTok(`kernel void foo(global const half *k) {`, "half", int(pal.Type))
	checkTok(`kernel void foo(global const half *k) {`, "foo", int(pal.Func))
	checkTok(`float m[4] = {-INFINITY, 1.5e-3f, 1'024ULL};`, "INFINITY", int(pal.Number))
	checkTok(`float m[4] = {-INFINITY, 1.5e-3f, 1'024ULL};`, "1.5e-3f", int(pal.Number))
	checkTok(`float m[4] = {-INFINITY, 1.5e-3f, 1'024ULL};`, "1'024ULL", int(pal.Number))
	checkTok(`barrier(CLK_LOCAL_MEM_FENCE);`, "barrier", int(pal.Func))
	checkTok(`barrier(CLK_LOCAL_MEM_FENCE);`, "CLK_LOCAL_MEM_FENCE", int(pal.Number))
	checkTok(`std::vector<float4> v;`, "std", int(pal.Type))
	checkTok(`std::vector<float4> v;`, "float4", int(pal.Type))
	checkTok(`constexpr uint64_t x = 0; // note`, "// note", int(pal.Comment))
}
