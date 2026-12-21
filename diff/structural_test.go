package diff

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestDetectMovedBlocks(t *testing.T) {
	patchA := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -10,5 +10,2 @@
 func keep() {}
-func helper(x int) int {
-	y := x * 2
-	return y + 1
-}
`)
	patchB := []byte(`diff --git a/b.go b/b.go
--- a/b.go
+++ b/b.go
@@ -1,2 +1,6 @@
 package p
+func helper(x int) int {
+    y := x * 2
+    return y + 1
+}
`)
	fA := ParseSingleFile(patchA, changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified})
	fB := ParseSingleFile(patchB, changeset.FileEntry{Path: "b.go", Status: changeset.StatusModified})

	moved := DetectMovedBlocks([]changeset.FileDiff{fA, fB}, 3)
	if len(moved) != 1 {
		t.Fatalf("expected 1 moved block, got %d: %+v", len(moved), moved)
	}
	m := moved[0]
	if m.SrcFile != "a.go" || m.DstFile != "b.go" || m.LineCount != 4 {
		t.Fatalf("unexpected moved block: %+v", m)
	}
	idx := IndexMovedLines(moved)
	if !idx[MovedLineKey{File: "a.go", Side: "old", Line: 11}] || !idx[MovedLineKey{File: "b.go", Side: "new", Line: 2}] {
		t.Fatalf("expected moved line lookup keys to match: %+v", idx)
	}
}

func TestAnalyzeGoFile(t *testing.T) {
	oldSrc := []byte(`package p

func OldName(x int) int {
	return x + 1
}

func SigChange(a int) int {
	return a
}

func BodyChange(a int) int {
	return a + 1
}

type Gone struct{}
`)
	newSrc := []byte(`package p

func NewName(x int) int {
	return x + 1
}

func SigChange(a int, b int) int {
	return a
}

func BodyChange(a int) int {
	return a + 2
}

type Added struct{}
`)
	changes := AnalyzeGoFile("sample.go", oldSrc, newSrc)
	got := map[string]SymbolKind{}
	for _, c := range changes {
		key := string(c.Kind) + ":" + c.Name
		if c.OldName != "" {
			key = string(c.Kind) + ":" + c.OldName + "->" + c.Name
		}
		got[key] = c.Kind
	}
	for _, want := range []string{
		"renamed:OldName->NewName",
		"signature:SigChange",
		"modified:BodyChange",
		"added:Added",
		"removed:Gone",
	} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing expected symbol change %q in %+v", want, changes)
		}
	}
	md := FormatStructuralSummary(StructuralReport{Symbols: changes})
	if !strings.Contains(md, "renamed func `OldName` → `NewName`") {
		t.Fatalf("unexpected markdown summary:\n%s", md)
	}
}

func TestEnclosingSymbol(t *testing.T) {
	lines := []string{
		"package p",
		"func (a *App) render() {",
		"  x := 1",
		"}",
	}
	if got := EnclosingSymbol(lines, 3); got != "render" {
		t.Fatalf("expected 'render', got %q", got)
	}
}

func BenchmarkDetectMovedBlocks(b *testing.B) {
	var delLines, addLines strings.Builder
	delLines.WriteString("diff --git a/old.go b/old.go\n--- a/old.go\n+++ a/old.go\n@@ -1,60 +1,1 @@\n package p\n")
	addLines.WriteString("diff --git a/new.go b/new.go\n--- a/new.go\n+++ a/new.go\n@@ -1,1 +1,60 @@\n package p\n")
	for i := 0; i < 60; i++ {
		delLines.WriteString("-func line" + string(rune('A'+i%26)) + "() { return 42 }\n")
		addLines.WriteString("+func line" + string(rune('A'+i%26)) + "() { return 42 }\n")
	}
	fA := ParseSingleFile([]byte(delLines.String()), changeset.FileEntry{Path: "old.go", Status: changeset.StatusModified})
	fB := ParseSingleFile([]byte(addLines.String()), changeset.FileEntry{Path: "new.go", Status: changeset.StatusModified})
	files := []changeset.FileDiff{fA, fB}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = DetectMovedBlocks(files, 3)
	}
}
