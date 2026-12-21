package diff

import (
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func FuzzIndexAndParsePatch(f *testing.F) {
	f.Add([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n-old\n+new\n"))
	f.Add([]byte("diff --git a/bin b/bin\nGIT binary patch\nliteral 0\n"))
	f.Add([]byte("--- a/x\n+++ b/x\n@@ -0,0 +1,1 @@\n+hello\n"))
	f.Add([]byte(""))
	f.Add([]byte("@@ -9999999999999999999,1 +1,1 @@\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		slices := IndexPatch(data)
		for _, sl := range slices {
			if sl.Offset < 0 || sl.Length < 0 || sl.Offset+sl.Length > len(data) {
				t.Fatalf("out-of-bounds slice: offset=%d len=%d total=%d", sl.Offset, sl.Length, len(data))
			}
			fd := ParseSingleFile(data[sl.Offset:sl.Offset+sl.Length], sl.Entry)
			_ = DetectMovedBlocks([]changeset.FileDiff{fd}, 3)
		}
		_ = ParseSingleFile(data, changeset.FileEntry{Path: "fuzz.go"})
	})
}

func FuzzComputeWordDiff(f *testing.F) {
	f.Add("const oldVal = 1", "const newVal = 2")
	f.Add("日本語テスト", "日本語デモ")
	f.Add("the others against", "the others only against")
	f.Add("ch_lifecycle, {inbox,parallel}", "ch_lifecycle, {a,b}")
	f.Add("stubs. It panics after Start. old tail", "stubs. It panics after Start. new tail")
	f.Add("", "abc")
	f.Add("a\x00b\xffc", "a\x00d\xffc")

	f.Fuzz(func(t *testing.T, oldLine, newLine string) {
		os, ns := ComputeWordDiff(oldLine, newLine)
		assertWordDiffInvariants(t, oldLine, newLine, os, ns)
	})
}

func FuzzAnalyzeGoFile(f *testing.F) {
	f.Add([]byte("package p\nfunc A() int { return 1 }\n"), []byte("package p\nfunc B() int { return 1 }\n"))
	f.Add([]byte("package "), []byte("func ("))
	f.Add([]byte(""), []byte(""))

	f.Fuzz(func(t *testing.T, oldSrc, newSrc []byte) {
		_ = AnalyzeGoFile("fuzz.go", oldSrc, newSrc)
	})
}
