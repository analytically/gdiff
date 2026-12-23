package diff

import (
	"bytes"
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

func FuzzParseDifftJSONAndNetBraceDepth(f *testing.F) {
	f.Add(
		[]byte("kernel void k(global float *x) {\n    int a = 1;\n}\n"),
		[]byte("kernel void k(global float *x) {\n    int a = 2;\n}\n"),
		[]byte(`{"language":"C","status":"changed","chunks":[[{"lhs":{"line_number":1,"changes":[{"start":12,"end":13,"highlight":"normal"}]},"rhs":{"line_number":1,"changes":[{"start":12,"end":13,"highlight":"normal"}]}}]]}`),
		0,
	)
	f.Add(
		[]byte("// { comment\nconst char *s = \"{\";\nvoid f() {\n}\n"),
		[]byte("// } comment\nconst char *s = \"}\";\nvoid f() {\n}\n"),
		[]byte(`{"language":"C","status":"changed","chunks":[[{"lhs":{"line_number":0,"changes":[{"start":0,"end":999,"highlight":"normal"}]},"rhs":{"line_number":0,"changes":[{"start":-5,"end":999,"highlight":"normal"}]}}]]}`),
		1,
	)
	f.Add([]byte("a\n"), []byte("b\n"), []byte(`{"language":"Text (parse errors)"}`), 0)
	f.Add([]byte("/* unclosed {"), []byte("'\\' {"), []byte("{invalid"), -3)

	f.Fuzz(func(t *testing.T, oldSrc, newSrc, rawJSON []byte, offset int) {
		if len(oldSrc) > 4096 {
			oldSrc = oldSrc[:4096]
		}
		if len(newSrc) > 4096 {
			newSrc = newSrc[:4096]
		}
		if len(rawJSON) > 8192 {
			rawJSON = rawJSON[:8192]
		}
		if offset < -2 {
			offset = -2
		}
		if offset > 5 {
			offset = 5
		}
		if d := netBraceDepth(bytes.SplitAfter(oldSrc, []byte("\n"))); d < 0 {
			t.Fatalf("negative netBraceDepth: %d", d)
		}
		_, _, _ = scopeCFamilyDiff(oldSrc, newSrc, ".cl")

		entry := changeset.FileEntry{Path: "fuzz.cl", Status: changeset.StatusModified}
		fd, ok := parseDifftJSONWithOffset(entry, oldSrc, newSrc, rawJSON, offset)
		if !ok {
			return
		}
		for _, hk := range fd.Hunks {
			for _, ln := range hk.Lines {
				if ln.ASTSuppressed && len(ln.ASTSpans) != 0 {
					t.Fatalf("ASTSuppressed line must not carry ASTSpans: %+v", ln)
				}
				prevEnd := 0
				for _, sp := range ln.ASTSpans {
					if sp.Start < 0 || sp.End <= sp.Start || sp.End > len(ln.Text) || sp.Start < prevEnd {
						t.Fatalf("invalid/overlapping ASTSpan %+v for text len=%d", sp, len(ln.Text))
					}
					prevEnd = sp.End
				}
			}
			for _, sr := range hk.SplitRows {
				if sr.OldASTSuppressed && len(sr.OldASTSpans) != 0 {
					t.Fatalf("OldASTSuppressed SplitRow must not carry OldASTSpans: %+v", sr)
				}
				if sr.NewASTSuppressed && len(sr.NewASTSpans) != 0 {
					t.Fatalf("NewASTSuppressed SplitRow must not carry NewASTSpans: %+v", sr)
				}
			}
		}
	})
}
