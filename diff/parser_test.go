package diff

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestIndexAndParseSingleFile(t *testing.T) {
	patch := `diff --git a/foo.go b/foo.go
index 1111111..2222222 100644
--- a/foo.go
+++ b/foo.go
@@ -1,4 +1,5 @@
 package main
 
-func hello() { return }
+func hello(name string) {
+	return
+}
diff --git a/old.go b/new.go
similarity index 90%
rename from old.go
rename to new.go
--- a/old.go
+++ b/new.go
@@ -1,2 +1,2 @@
-package old
+package new
`
	raw := []byte(patch)
	slices := IndexPatch(raw)
	if len(slices) != 2 {
		t.Fatalf("expected 2 slices, got %d", len(slices))
	}
	if slices[0].Entry.Path != "foo.go" || slices[0].Entry.Added != 3 || slices[0].Entry.Deleted != 1 {
		t.Fatalf("unexpected slice 0: %+v", slices[0].Entry)
	}
	if slices[1].Entry.Status != changeset.StatusRenamed || slices[1].Entry.OldPath != "old.go" || slices[1].Entry.Path != "new.go" {
		t.Fatalf("unexpected slice 1: %+v", slices[1].Entry)
	}

	fd := ParseSingleFile(raw[slices[0].Offset:slices[0].Offset+slices[0].Length], slices[0].Entry)
	if len(fd.Hunks) != 1 {
		t.Fatalf("expected 1 hunk, got %d", len(fd.Hunks))
	}
	hk := fd.Hunks[0]
	if len(hk.Lines) != 6 {
		t.Fatalf("expected 6 unified lines, got %d", len(hk.Lines))
	}
	// 2 context + 1 context (blank) + max(1 del, 3 add) = 3 context + 3 split rows? Wait:
	// "package main", "", del(1)/add(3) => 2 + 3 = 5 split rows!
	if len(hk.SplitRows) != 5 {
		t.Fatalf("expected 5 split rows, got %d", len(hk.SplitRows))
	}
	if !hk.SplitRows[2].Paired {
		t.Fatalf("expected row 2 to be paired delete/add")
	}
	if hk.SplitRows[3].HasOld || !hk.SplitRows[3].HasNew {
		t.Fatalf("expected row 3 to be add-only: %+v", hk.SplitRows[3])
	}
}

func TestComputeWordDiff(t *testing.T) {
	oldS, newS := ComputeWordDiff("func foo(a int) error", "func bar(a string) error")
	if len(oldS) == 0 || len(newS) == 0 {
		t.Fatalf("expected non-empty spans, got old=%v new=%v", oldS, newS)
	}
	if oldS[0] != (changeset.Span{Start: 5, End: 8}) {
		t.Fatalf("unexpected first old span: %+v (text=%q)", oldS[0], "func foo(a int) error"[oldS[0].Start:oldS[0].End])
	}
	if newS[0] != (changeset.Span{Start: 5, End: 8}) {
		t.Fatalf("unexpected first new span: %+v (text=%q)", newS[0], "func bar(a string) error"[newS[0].Start:newS[0].End])
	}

	// Identical strings produce nil spans.
	a, b := ComputeWordDiff("same line", "same line")
	if a != nil || b != nil {
		t.Fatalf("expected nil spans for equal lines")
	}

	// Oversized line returns safely without hanging.
	huge := make([]byte, maxWordDiffBytes+10)
	for i := range huge {
		huge[i] = 'a'
	}
	a, b = ComputeWordDiff(string(huge), string(huge)+"b")
	if a != nil || b != nil {
		t.Fatalf("expected nil spans for oversized lines")
	}

	// Whitespace-only alignment changes (e.g. gofmt struct padding) highlight the added spaces like GitHub.
	a, b = ComputeWordDiff("mu    sync.Mutex", "mu             sync.Mutex")
	if a != nil || len(b) != 1 || b[0] != (changeset.Span{Start: 6, End: 15}) {
		t.Fatalf("expected added alignment spaces [6:15], got old=%v new=%v", a, b)
	}
	a, b = ComputeWordDiff("dirty map[uint16]map[string]entry", "dirty          map[uint16]map[string]entry")
	if a != nil || len(b) != 1 || b[0] != (changeset.Span{Start: 6, End: 15}) {
		t.Fatalf("expected added alignment spaces [6:15], got old=%v new=%v", a, b)
	}

	// Numeric/identifier changes snap to whole word boundaries (25 vs 27, not 5 vs 7).
	a, b = ComputeWordDiff("25 packages import it", "27 packages import it")
	if len(a) != 1 || a[0] != (changeset.Span{Start: 0, End: 2}) || len(b) != 1 || b[0] != (changeset.Span{Start: 0, End: 2}) {
		t.Fatalf("expected whole-token spans [0:2], got old=%v new=%v", a, b)
	}

	// 2-char operators stay atomic ("!=" vs "==" highlights both chars, not just "!" vs "=").
	oldOp := "rq4CapPages > 0 && (useSealKV != (gl.rq4PageMeans != nil))"
	newOp := "rq4CapPages > 0 && gl.pagedKV.ReleasedCount() == 0 &&"
	_, b = ComputeWordDiff(oldOp, newOp)
	foundFullEq := false
	for _, sp := range b {
		if sp.Start >= 0 && sp.End <= len(newOp) && strings.Contains(newOp[sp.Start:sp.End], "== 0") {
			foundFullEq = true
		}
	}
	if !foundFullEq {
		t.Fatalf("expected full '== 0' highlighted atomically, got new spans=%v (%q)", b, newOp)
	}

	// Mostly unrelated paired lines suppress noisy solid red/green full-line blocks.
	a, b = ComputeWordDiff("    #pragma unroll 1", "    int unmaskedTile = (windowRadius == 0);")
	if a != nil || b != nil {
		t.Fatalf("expected nil spans for unrelated lines, got old=%v new=%v", a, b)
	}
	a, b = ComputeWordDiff("        if (windowRadius >= 0)", "            int r = rStart;")
	if a != nil || b != nil {
		t.Fatalf("expected nil spans for unrelated rewritten loop lines, got old=%v new=%v", a, b)
	}

	// Coalesce inserted phrase across accidentally LCS-matched space tokens into one continuous pill.
	oldPhrase := "ch_lifecycle replays against the repo"
	newPhrase := "ch_lifecycle, inbox and parallel replays against the repo"
	a, b = ComputeWordDiff(oldPhrase, newPhrase)
	if len(b) != 1 || newPhrase[b[0].Start:b[0].End] != ", inbox and parallel" {
		t.Fatalf("expected single continuous inserted pill %q, got new=%v (old=%v)", ", inbox and parallel", b, a)
	}

	// Coalesce across accidentally LCS-matched comma inside changed phrase/brace list.
	oldList := "VERIFICATION.md; per-model test, The model index, harness, running instructions, rules, and overview live in core"
	newList := "VERIFICATION.md; per-model test, and cep/quint/{inbox,parallel} against both. rules, and overview live in core"
	a, b = ComputeWordDiff(oldList, newList)
	if len(b) != 1 || newList[b[0].Start:b[0].End] != "and cep/quint/{inbox,parallel} against both." {
		t.Fatalf("expected single continuous pill bridging comma in {inbox,parallel}, got new=%v (old=%v)", b, a)
	}
	if len(a) != 1 || oldList[a[0].Start:a[0].End] != "The model index, harness, running instructions," {
		t.Fatalf("expected single continuous old pill bridging commas, got old=%v", a)
	}

	// Coalesce across accidentally LCS-matched '/' inside a changed path token (acme-org/design).
	oldSlash := "See the full syntax reference in docs/old/guide and more details here"
	newSlash := "See the full syntax reference in acme-org/design and more details here"
	a, b = ComputeWordDiff(oldSlash, newSlash)
	if len(b) != 1 || newSlash[b[0].Start:b[0].End] != "acme-org/design" {
		t.Fatalf("expected single continuous pill bridging '/' in path, got new=%v (old=%v)", b, a)
	}

	// Leading/trailing spaces never stick to the edges of word-diff pills ("only", not " only").
	oldOnly := "ch_lifecycle replays against the real cep.Engine, the others against in-test machines"
	newOnly := "ch_lifecycle, inbox and parallel replay against the real code, the others only against in-test machines"
	_, b = ComputeWordDiff(oldOnly, newOnly)
	for _, sp := range b {
		got := newOnly[sp.Start:sp.End]
		if strings.HasPrefix(got, " ") || strings.HasSuffix(got, " ") {
			t.Fatalf("expected no leading/trailing space inside pill, got %q", got)
		}
	}

	// Rewritten sentence tail with a strong shared prefix keeps word-diff highlights.
	oldSent := "stubs. It panics after Start. platform/shadow/wiring.go calls it on the replay graph with a very long rewritten ending clause."
	newSent := "stubs. It panics after Start. Shadow replays run with it so that they do not add extra state or allocate extra buffers during replay."
	a, b = ComputeWordDiff(oldSent, newSent)
	if len(a) == 0 || len(b) == 0 {
		t.Fatalf("expected word-diff pills when lines share a strong prefix, got old=%v new=%v", a, b)
	}
}

func TestIndexAndParseFormatPatchLogPPlainMultiFileAndDirBPath(t *testing.T) {
	// 1. git format-patch "-- " trailer after hunk must NOT be swallowed as a deleted line.
	formatPatch := []byte("From 1111111 Mon Sep 17 00:00:00 2001\n" +
		"Subject: [PATCH] demo\n\n" +
		"diff --git a/a.go b/a.go\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/a.go\n+++ b/a.go\n" +
		"@@ -1,2 +1,2 @@\n" +
		" package a\n" +
		"-var x = 1\n" +
		"+var x = 2\n" +
		"-- \n2.56.1\n")
	slices := IndexPatch(formatPatch)
	if len(slices) != 1 || slices[0].Entry.Deleted != 1 {
		t.Fatalf("format-patch Deleted = %d, want 1 (slices=%+v)", slices[0].Entry.Deleted, slices)
	}
	fd := ParseSingleFile(formatPatch[slices[0].Offset:slices[0].Offset+slices[0].Length], slices[0].Entry)
	if len(fd.Hunks) != 1 || len(fd.Hunks[0].Lines) != 3 || fd.Entry.Deleted != 1 {
		t.Fatalf("format-patch ParseSingleFile absorbed '-- ' trailer: lines=%+v deleted=%d", fd.Hunks[0].Lines, fd.Entry.Deleted)
	}

	// 2. git log -p with subsequent commit message lines after hunk must not append fake context lines.
	logP := []byte("commit aaaaaaa\n\n    first\n\n" +
		"diff --git a/f.go b/f.go\n--- a/f.go\n+++ b/f.go\n" +
		"@@ -1,1 +1,1 @@\n-old\n+new\n\ncommit bbbbbbb\nAuthor: Ada\n\n    second commit message\n\n" +
		"diff --git a/g.go b/g.go\n--- a/g.go\n+++ b/g.go\n" +
		"@@ -1,1 +1,1 @@\n-g1\n+g2\n")
	ls := IndexPatch(logP)
	if len(ls) != 2 {
		t.Fatalf("log -p slices = %d, want 2", len(ls))
	}
	fd0 := ParseSingleFile(logP[ls[0].Offset:ls[0].Offset+ls[0].Length], ls[0].Entry)
	if len(fd0.Hunks[0].Lines) != 2 {
		t.Fatalf("log -p hunk 0 absorbed subsequent commit header: got %d lines (%+v)", len(fd0.Hunks[0].Lines), fd0.Hunks[0].Lines)
	}

	// 3. Multi-file plain unified diff (diff -ru without "diff --git").
	plain := []byte("--- a/one.txt\t2026-01-01\n+++ b/one.txt\t2026-01-02\n@@ -1,1 +1,1 @@\n-1\n+2\n" +
		"--- a/two.txt\t2026-01-01\n+++ b/two.txt\t2026-01-02\n@@ -1,1 +1,1 @@\n-a\n+b\n")
	ps := IndexPatch(plain)
	if len(ps) != 2 || ps[0].Entry.Path != "one.txt" || ps[1].Entry.Path != "two.txt" {
		t.Fatalf("multi-file plain diff slices = %+v, want 2 files [one.txt, two.txt]", ps)
	}

	// 4. Directory containing " b/" in path ("dir b/icon.png").
	oldP, newP := parseDiffGitPaths("diff --git a/dir b/icon.png b/dir b/icon.png")
	if oldP != "dir b/icon.png" || newP != "dir b/icon.png" {
		t.Fatalf("parseDiffGitPaths('dir b/icon.png') = (%q, %q), want ('dir b/icon.png', 'dir b/icon.png')", oldP, newP)
	}
}

func TestUntrackedNewline(t *testing.T) {
	for _, s := range []string{"x", "x\n"} {
		fd := BuildUntrackedDiff(changeset.FileEntry{}, []byte(s))
		if fd.Hunks[0].Lines[0].NoNewline != (s == "x") {
			t.Errorf("missing newline flag wrong for %q", s)
		}
	}
}
