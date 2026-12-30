package search

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
)

func TestParseRGLine(t *testing.T) {
	m, ok := parseRGLine("pkg/app.go:42:9:return fmt.Errorf(\"a:b\")")
	if !ok || m.File != "pkg/app.go" || m.Line != 42 || m.Col != 9 || m.Text != `return fmt.Errorf("a:b")` {
		t.Fatalf("unexpected parseRGLine result: ok=%v m=%+v", ok, m)
	}
	if _, ok := parseRGLine("bad line"); ok {
		t.Fatal("expected malformed line rejected")
	}
}

func TestRunRipgrepModifiedVsRepoAndFallback(t *testing.T) {
	t.Run("ripgrep", func(t *testing.T) {
		if !HasRipgrep() {
			t.Skip("rg not installed")
		}
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "changed.go"), []byte("package p\nfunc Needle() {}\n"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "other.go"), []byte("package p\nfunc NeedleToo() {}\n"), 0o600)

		// Modified scope returns only changed.go.
		modHits, _ := Run(context.Background(), dir, "needle", ScopeModified, []string{"changed.go"}, nil, 50)
		if len(modHits) != 1 || modHits[0].File != "changed.go" || !modHits[0].Modified {
			t.Fatalf("expected only changed.go in modified scope, got %+v", modHits)
		}

		// Repo scope returns both files (marking changed.go Modified=true).
		repoHits, _ := Run(context.Background(), dir, "needle", ScopeRepo, []string{"changed.go"}, nil, 50)
		if len(repoHits) != 2 {
			t.Fatalf("expected 2 hits in repo scope, got %+v", repoHits)
		}

		// Leading-dash query must not be treated as an rg flag.
		_ = os.WriteFile(filepath.Join(dir, "flags.txt"), []byte("pass --hide-mermaid now\n"), 0o600)
		flagHits, _ := Run(context.Background(), dir, "--hide-mermaid", ScopeRepo, nil, nil, 50)
		if len(flagHits) != 1 || flagHits[0].File != "flags.txt" {
			t.Fatalf("expected dash query hit in flags.txt, got %+v", flagHits)
		}

		// Hidden tracked files (.github/workflows/ci.yml) found in ScopeRepo, while .git is ignored.
		_ = os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, ".github", "workflows", "ci.yml"), []byte("name: HiddenWorkflowHit\n"), 0o600)
		_ = os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("HiddenWorkflowHit\n"), 0o600)
		hiddenHits, _ := Run(context.Background(), dir, "HiddenWorkflowHit", ScopeRepo, nil, nil, 50)
		if len(hiddenHits) != 1 || hiddenHits[0].File != ".github/workflows/ci.yml" {
			t.Fatalf("expected hidden dotfile hit excluding .git, got %+v", hiddenHits)
		}

		// Deleted line in loaded diff is still found in ScopeModified even when absent from working tree on disk!
		delFD := diff.ParseSingleFile([]byte("diff --git a/changed.go b/changed.go\n--- a/changed.go\n+++ b/changed.go\n@@ -1,2 +1,1 @@\n package p\n-const LegacyDeletedConst = 99\n"), changeset.FileEntry{Path: "changed.go"})
		delHits, _ := Run(context.Background(), dir, "LegacyDeletedConst", ScopeModified, []string{"changed.go"}, []changeset.FileDiff{delFD}, 50)
		if len(delHits) == 0 {
			t.Fatalf("ScopeModified missed deleted diff line when rg was active")
		}
	})

	t.Run("in_memory_fallback", func(t *testing.T) {
		// In-memory fallback (no repoDir).
		fd := diff.ParseSingleFile([]byte("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1,1 +1,2 @@\n package p\n+var MemNeedle = 1\n"), changeset.FileEntry{Path: "x.go"})
		memHits, backend := Run(context.Background(), "", "memneedle", ScopeModified, []string{"x.go"}, []changeset.FileDiff{fd}, 50)
		if backend != "mem" || len(memHits) != 1 || memHits[0].Line != 2 {
			t.Fatalf("expected mem fallback hit on line 2, got backend=%q hits=%+v", backend, memHits)
		}

		// Smart-case and multi-byte UTF-8 byte column accuracy in searchInMemory.
		utfFD := diff.ParseSingleFile([]byte("diff --git a/u.go b/u.go\n--- a/u.go\n+++ b/u.go\n@@ -1,1 +1,2 @@\n+var İ_foo = 1\n+var loweronly = 2\n"), changeset.FileEntry{Path: "u.go"})
		if upperMiss, _ := Run(context.Background(), "", "LowerOnly", ScopeModified, []string{"u.go"}, []changeset.FileDiff{utfFD}, 50); len(upperMiss) != 0 {
			t.Fatalf("smart-case uppercase query falsely matched lowercase line: %+v", upperMiss)
		}
		utfHits, _ := Run(context.Background(), "", "foo", ScopeModified, []string{"u.go"}, []changeset.FileDiff{utfFD}, 50)
		// "var İ_foo": "var " (4) + "İ" (2 bytes) + "_" (1) = byte index 7 -> 1-based Col = 8.
		if len(utfHits) != 1 || utfHits[0].Col != 8 {
			t.Fatalf("expected UTF-8 byte Col=8 for 'var İ_foo', got %+v", utfHits)
		}
	})
}

func TestSearchStopsAtResultLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	for _, bin := range []string{"rg", "git"} {
		if err := os.WriteFile(filepath.Join(root, bin), []byte("#!/bin/sh\nprintf 'file:1:1:target\\n'\ni=0\nwhile [ $i -lt 10000 ]; do printf 'file:1:1:target\\n' || exit; i=$((i+1)); done\n: > "+bin+".done\n"), 0700); err != nil {
			t.Fatal(err)
		}
		var hits []Match
		var err error
		if bin == "git" {
			hits, err = runGitGrepRef(t.Context(), root, "HEAD", "target", nil, 1)
		} else {
			hits, err = runRipgrep(t.Context(), root, "target", ScopeRepo, nil, nil, 1)
		}
		if len(hits) != 1 || err != nil {
			t.Fatal(hits, err)
		}
		if _, err := os.Stat(filepath.Join(root, bin+".done")); err == nil {
			t.Errorf("%s consumed all results", bin)
		}
	}
}

func TestRepeatedFoldedPrefix(t *testing.T) {
	text := strings.Repeat("a", 250000) + "B"
	q := strings.Repeat("a", 4096) + "b"
	start := time.Now()
	if got := IndexSmartCase(text, q); got != len(text)-len(q) {
		t.Fatal(got)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("repeated prefix took %v", elapsed)
	}
}
