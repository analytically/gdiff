package diff

import (
	"bytes"
	"strings"
	"testing"
)

func TestRound2ParserBudgetsMnemonicScopeAndNonUTF8WordDiff(t *testing.T) {
	// 1. ParseSingleFile must stop on git log -p --summary lines (" mode change ...") and "---"
	// after hunk budget reaches 0, and must not wipe text hunks on trailing "Binary files ...".
	patch := strings.Join([]string{
		"diff --git i/run.sh w/run.sh",
		"--- i/run.sh",
		"+++ w/run.sh",
		"@@ -1,1 +1,1 @@",
		"-echo old",
		"+echo new",
		" mode change 100644 => 100755 run.sh",
		"---",
		"Binary files i/other.bin and w/other.bin differ",
		"",
	}, "\n")
	slices := IndexPatch([]byte(patch))
	if len(slices) == 0 || slices[0].Entry.Path != "run.sh" {
		t.Fatalf("expected mnemonic i/w prefixes stripped to run.sh, got %+v", slices)
	}
	fd := ParseSingleFile([]byte(patch), slices[0].Entry)
	if fd.Binary {
		t.Fatalf("trailing Binary files line wiped parsed text hunks")
	}
	if len(fd.Hunks) != 1 || len(fd.Hunks[0].Lines) != 2 {
		t.Fatalf("expected 2 hunk lines without 'mode change' or '---', got %+v", fd.Hunks)
	}

	// 2. scopeCFamilyDiff must not panic on identical >= 16 KiB C files.
	var big bytes.Buffer
	for i := 0; i < 600; i++ {
		big.WriteString("int fn_block_item(int x) { return x + 1; }\n")
	}
	src := big.Bytes()
	_, _, off := scopeCFamilyDiff(src, src, ".c")
	if off != 0 {
		t.Fatalf("expected offset 0 for identical C inputs, got %d", off)
	}

	// 3. ComputeWordDiff must detect changed non-UTF-8 bytes (e.g. Latin-1 \xe9 vs \xe8).
	oldSpans, newSpans := ComputeWordDiff("caf\xe9", "caf\xe8")
	if len(oldSpans) == 0 || len(newSpans) == 0 {
		t.Fatalf("ComputeWordDiff missed distinct non-UTF-8 bytes: old=%+v new=%+v", oldSpans, newSpans)
	}
}
