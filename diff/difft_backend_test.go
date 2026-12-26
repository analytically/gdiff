package diff

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestParseDifftJSON(t *testing.T) {
	entry := changeset.FileEntry{Path: "kernel.cl", Status: changeset.StatusModified}
	oldSrc := []byte("kernel void k(global float *x) {\n    int a = 1;\n    return;\n}\n")
	newSrc := []byte("kernel void k(global float *x) {\n    int a = 2; // changed\n    return;\n}\n")

	raw := []byte(`{"language":"C","status":"changed","chunks":[[{"lhs":{"line_number":1},"rhs":{"line_number":1}}]]}`)
	fd, ok := parseDifftJSON(entry, oldSrc, newSrc, raw)
	if !ok || len(fd.Hunks) != 1 {
		t.Fatalf("expected 1 AST hunk, ok=%v hunks=%d", ok, len(fd.Hunks))
	}
	hk := fd.Hunks[0]
	if !strings.Contains(hk.Header, "~ modified") || hk.OldStart != 2 || hk.NewStart != 2 {
		t.Fatalf("unexpected hunk header/range: %+v", hk)
	}
	if len(hk.Lines) != 2 || hk.Lines[0].Kind != changeset.LineDelete || hk.Lines[1].Kind != changeset.LineAdd {
		t.Fatalf("unexpected hunk lines: %+v", hk.Lines)
	}
	if !strings.Contains(hk.Lines[0].Text, "int a = 1;") || !strings.Contains(hk.Lines[1].Text, "int a = 2;") {
		t.Fatalf("unexpected line texts: %+v", hk.Lines)
	}

	// Multi-line chunk groups deletes before adds (-1, -2, +1, +2) for readable unified output.
	multiRaw := []byte(`{"language":"C","status":"changed","chunks":[[{"lhs":{"line_number":0},"rhs":{"line_number":0}},{"lhs":{"line_number":1},"rhs":{"line_number":1}}]]}`)
	fdMulti, ok := parseDifftJSON(entry, oldSrc, newSrc, multiRaw)
	if !ok || len(fdMulti.Hunks) != 1 || len(fdMulti.Hunks[0].Lines) != 4 {
		t.Fatalf("expected 4 lines in grouped hunk, ok=%v hunks=%+v", ok, fdMulti.Hunks)
	}
	ml := fdMulti.Hunks[0].Lines
	if ml[0].Kind != changeset.LineDelete || ml[1].Kind != changeset.LineDelete || ml[2].Kind != changeset.LineAdd || ml[3].Kind != changeset.LineAdd {
		t.Fatalf("expected deletes grouped before adds, got %+v", ml)
	}

	// Formatting/comment-only unchanged status yields a clean 0-hunk AST result.
	unchanged := []byte(`{"language":"C++","status":"unchanged","chunks":[]}`)
	fdUnchanged, ok := parseDifftJSON(entry, oldSrc, newSrc, unchanged)
	if !ok || len(fdUnchanged.Hunks) != 0 {
		t.Fatalf("expected 0-hunk unchanged AST diff, ok=%v hunks=%d", ok, len(fdUnchanged.Hunks))
	}

	// Plain Text fallback returns ok=false so gdiff falls back to normal line diff.
	textFallback := []byte(`{"language":"Text (parse errors)","status":"changed","chunks":[]}`)
	if _, ok := parseDifftJSON(entry, oldSrc, newSrc, textFallback); ok {
		t.Fatalf("expected Text fallback to return ok=false")
	}

	// Heavily rewritten line (>=90% changed) sets ASTSuppressed=true so UI does not re-highlight via ComputeWordDiff.
	oldRewrite := []byte("alpha beta gamma delta\n")
	newRewrite := []byte("11111 2222 33333 44444\n")
	fullChange := []byte(`{"language":"C","status":"changed","chunks":[[{"lhs":{"line_number":0,"changes":[{"start":0,"end":22,"highlight":"normal"}]},"rhs":{"line_number":0,"changes":[{"start":0,"end":22,"highlight":"normal"}]}}]]}`)
	fdSup, ok := parseDifftJSON(entry, oldRewrite, newRewrite, fullChange)
	if !ok || len(fdSup.Hunks) != 1 || len(fdSup.Hunks[0].Lines) != 2 {
		t.Fatalf("expected 1 hunk with 2 lines, ok=%v hunks=%+v", ok, fdSup.Hunks)
	}
	if !fdSup.Hunks[0].Lines[0].ASTSuppressed || !fdSup.Hunks[0].Lines[1].ASTSuppressed {
		t.Fatalf("expected ASTSuppressed=true on >=90%% rewritten lines, got %+v", fdSup.Hunks[0].Lines)
	}
	sr := fdSup.Hunks[0].SplitRows[0]
	if !sr.OldASTSuppressed || !sr.NewASTSuppressed {
		t.Fatalf("expected SplitRow ASTSuppressed propagated, got %+v", sr)
	}
}

func TestNetBraceDepthIgnoresStringsAndComments(t *testing.T) {
	lines := [][]byte{
		[]byte("// unmatched opening brace {\n"),
		[]byte("/* block comment with { { { */\n"),
		[]byte(`const char *s = "{ { }";` + "\n"),
		[]byte("char c = '{';\n"),
		[]byte("void foo() {\n"),
		[]byte("    return;\n"),
		[]byte("}\n"),
	}
	if got := netBraceDepth(lines); got != 0 {
		t.Fatalf("expected netBraceDepth=0 ignoring comments/strings/chars, got %d", got)
	}
	// Verify positive depth, escaped quote inside string, unmatched '}', and multiline block comment.
	unclosed := [][]byte{
		[]byte("/* multi\n"),
		[]byte("line { */\n"),
		[]byte(`const char *q = "\"{";` + "\n"),
		[]byte("void g() {\n"),
	}
	if got := netBraceDepth(unclosed); got != 1 {
		t.Fatalf("expected netBraceDepth=1, got %d", got)
	}
	if got := netBraceDepth([][]byte{[]byte("}\n")}); got != 0 {
		t.Fatalf("expected unmatched '}' clamped at 0, got %d", got)
	}
	// Verify disjoint chunk split on >1 line gap with large enough separation to stay 2 distinct hunks.
	oldDis := []byte("l0\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\n")
	newDis := []byte("L0\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nL10\n")
	disjointRaw := []byte(`{"language":"C","status":"changed","chunks":[[{"lhs":{"line_number":0},"rhs":{"line_number":0}},{"lhs":{"line_number":10},"rhs":{"line_number":10}}]]}`)
	fdDis, ok := parseDifftJSON(
		changeset.FileEntry{Path: "d.c", Status: changeset.StatusModified},
		oldDis,
		newDis,
		disjointRaw,
	)
	if !ok || len(fdDis.Hunks) != 2 {
		t.Fatalf("expected 2 distinct hunks for widely disjoint chunk, ok=%v hunks=%d", ok, len(fdDis.Hunks))
	}
}

func TestDifftTabWidthOption(t *testing.T) {
	if !HasDifft() {
		t.Skip("difft not installed")
	}
	entry := changeset.FileEntry{Path: "main.c", Status: changeset.StatusModified}
	oldSrc := []byte("int main() {\n\tint x = 1;\n\treturn x;\n}\n")
	newSrc := []byte("int main() {\n\tint x = 2;\n\treturn x;\n}\n")
	fd, ok := BuildDifftStructuralDiffWithOptions(context.Background(), entry, oldSrc, newSrc, DifftOptions{TabWidth: 8})
	if !ok || len(fd.Hunks) == 0 {
		t.Fatalf("expected valid difft AST hunk with TabWidth=8, ok=%v hunks=%d", ok, len(fd.Hunks))
	}
	// Verify cache key separates distinct tab widths.
	k4 := difftCacheKey{ext: ".c", status: entry.Status, tabWidth: 4}
	k8 := difftCacheKey{ext: ".c", status: entry.Status, tabWidth: 8}
	if k4 == k8 {
		t.Fatalf("expected difftCacheKey to distinguish tabWidth")
	}
}

func TestDifftStructuralOpenCLAndCPP(t *testing.T) {
	if !HasDifft() {
		t.Skip("difft not installed")
	}
	ctx := context.Background()

	// OpenCL .cl kernel: whitespace/formatting-only change reports 0 structural AST changes.
	clOld := []byte("kernel void k(global float *x) {\n    int a = 1;\n    return;\n}\n")
	clFmt := []byte("kernel void k(global float *x) {\n        int   a =   1;\n    return;\n}\n")
	entryCL := changeset.FileEntry{Path: "flash.cl", Status: changeset.StatusModified}
	if fd, ok := BuildDifftStructuralDiff(ctx, entryCL, clOld, clFmt); !ok || len(fd.Hunks) != 0 {
		t.Fatalf("expected 0 structural hunks for OpenCL whitespace-only change, ok=%v hunks=%d", ok, len(fd.Hunks))
	}

	// OpenCL .cl kernel: real semantic change produces an OpenCL AST hunk (even with >250 qualifiers).
	var padOld, padNew strings.Builder
	for i := 0; i < 250; i++ {
		padOld.WriteString("kernel void pad(global const float * restrict p) {}\n")
		padNew.WriteString("kernel void pad(global const float * restrict p) {}\n")
	}
	padOld.WriteString(string(clOld))
	padNew.WriteString("kernel void k(global double *x) {\n    int a = 2;\n    return;\n}\n")
	fdCL, ok := BuildDifftStructuralDiff(ctx, entryCL, []byte(padOld.String()), []byte(padNew.String()))
	if !ok || len(fdCL.Hunks) == 0 || !strings.Contains(fdCL.Hunks[0].Header, "kernel k") {
		t.Fatalf("expected semantic 'kernel k' AST hunk on large .cl kernel, ok=%v hunks=%+v", ok, fdCL.Hunks)
	}
	// Verify original unsanitized OpenCL qualifier text is preserved in hunk output.
	foundKernel := false
	for _, ln := range fdCL.Hunks[0].Lines {
		if strings.Contains(ln.Text, "kernel void k(global ") {
			foundKernel = true
			break
		}
	}
	if !foundKernel {
		t.Fatalf("expected original unsanitized 'kernel void k(global ' qualifier in hunk output, got %+v", fdCL.Hunks[0].Lines)
	}

	// C++ file: semantic change produces a C++ AST hunk.
	cppOld := []byte("int add(int a, int b) { return a + b; }\n")
	cppNew := []byte("int add(int a, int b) { return a - b; }\n")
	entryCPP := changeset.FileEntry{Path: "math.cpp", Status: changeset.StatusModified}
	fdCPP, ok := BuildDifftStructuralDiff(ctx, entryCPP, cppOld, cppNew)
	if !ok || len(fdCPP.Hunks) == 0 || !strings.Contains(fdCPP.Hunks[0].Header, "fn add") {
		t.Fatalf("expected semantic 'fn add' AST hunk for C++, ok=%v hunks=%+v", ok, fdCPP.Hunks)
	}
}

func TestMaskOpenCLQualifiersPreservesLiteralsAndComments(t *testing.T) {
	src := strings.Join([]string{
		`kernel void k(global const char * restrict p) {`,
		`    // global local constant private comment`,
		`    /* __kernel __global __local block comment */`,
		`    const char *s = "global \"local\" constant";`,
		`    char c = 'x';`,
		`    local int x = 1;`,
		`}`,
	}, "\n")
	masked := string(maskOpenCLQualifiers([]byte(src)))
	if len(masked) != len(src) {
		t.Fatalf("masked length mismatch: got %d want %d", len(masked), len(src))
	}
	lines := strings.Split(masked, "\n")
	// Code qualifiers must be replaced with spaces.
	if strings.Contains(lines[0], "kernel") || strings.Contains(lines[0], "global") || strings.Contains(lines[0], "restrict") {
		t.Fatalf("expected qualifiers masked on signature line, got %q", lines[0])
	}
	if strings.Contains(lines[5], "local") {
		t.Fatalf("expected 'local' masked on code line, got %q", lines[5])
	}
	// Comments and string/char literals must stay untouched.
	if lines[1] != `    // global local constant private comment` {
		t.Fatalf("line comment was modified: %q", lines[1])
	}
	if lines[2] != `    /* __kernel __global __local block comment */` {
		t.Fatalf("block comment was modified: %q", lines[2])
	}
	if lines[3] != `    const char *s = "global \"local\" constant";` {
		t.Fatalf("string literal was modified: %q", lines[3])
	}
	if lines[4] != `    char c = 'x';` {
		t.Fatalf("char literal was modified: %q", lines[4])
	}
}

func TestDifftOverrideAndSkipsAddedDeleted(t *testing.T) {
	if got := difftOverrideForPath("shader.metal"); got != "*.metal:C++" {
		t.Fatalf("expected *.metal:C++, got %q", got)
	}
	if got := difftOverrideForPath("kernel.cl"); got != "*.cl:C" {
		t.Fatalf("expected *.cl:C, got %q", got)
	}
	if got := difftOverrideForPath("vec.cuh"); got != "*.cuh:C++" {
		t.Fatalf("expected *.cuh:C++, got %q", got)
	}
	ctx := context.Background()
	for _, st := range []changeset.ChangeStatus{changeset.StatusAdded, changeset.StatusDeleted, changeset.StatusUntracked} {
		entry := changeset.FileEntry{Path: "a.cpp", Status: st}
		if _, ok := BuildDifftStructuralDiff(ctx, entry, []byte("int a = 1;\n"), []byte("int a = 2;\n")); ok {
			t.Fatalf("expected status %v to skip difft", st)
		}
	}
}

func TestDifftContextEnclosingSymbolAndASTSpans(t *testing.T) {
	entry := changeset.FileEntry{Path: "attention_fp16_flash.cl", Status: changeset.StatusModified}
	oldSrc := []byte(strings.Join([]string{
		"kernel void mha_f32_gqa_q8_0_paged_d128(global float *x) {",
		"    local half smemQ[32][128];",
		"    vstore4(h0, lid, smemK[kr]);",
		"    barrier(CLK_LOCAL_MEM_FENCE);",
		"}",
	}, "\n") + "\n")
	newSrc := []byte(strings.Join([]string{
		"kernel void mha_f32_gqa_q8_0_paged_d128(global float *x) {",
		"    local half smemQ[32][128];",
		"    ((local half4 *)smemK[kr])[lid] = h0;",
		"    barrier(CLK_LOCAL_MEM_FENCE);",
		"}",
	}, "\n") + "\n")

	raw := []byte(`{
		"language":"C",
		"status":"changed",
		"aligned_lines":[[0,0],[1,1],[3,3],[4,4]],
		"chunks":[[{
			"lhs":{"line_number":2,"changes":[{"start":4,"end":11},{"start":12,"end":14},{"start":14,"end":15},{"start":16,"end":19},{"start":19,"end":20}]},
			"rhs":{"line_number":2,"changes":[{"start":4,"end":6},{"start":12,"end":17},{"start":18,"end":20},{"start":30,"end":31},{"start":31,"end":34},{"start":34,"end":35},{"start":36,"end":37},{"start":38,"end":40}]}
		}]]
	}`)
	fd, ok := parseDifftJSON(entry, oldSrc, newSrc, raw)
	if !ok || len(fd.Hunks) != 1 {
		t.Fatalf("expected 1 hunk, ok=%v hunks=%+v", ok, fd.Hunks)
	}
	hk := fd.Hunks[0]
	if !strings.Contains(hk.Header, "kernel mha_f32_gqa_q8_0_paged_d128") {
		t.Fatalf("expected enclosing kernel name in header, got %q", hk.Header)
	}
	if len(hk.Lines) != 6 { // 2 lead ctx + 1 del + 1 add + 2 trail ctx
		t.Fatalf("expected 6 lines with context, got %d: %+v", len(hk.Lines), hk.Lines)
	}
	if hk.Lines[0].Kind != changeset.LineContext || hk.Lines[5].Kind != changeset.LineContext {
		t.Fatalf("expected leading and trailing context lines, got %+v", hk.Lines)
	}
	addLine := hk.Lines[3]
	if len(addLine.ASTSpans) != 2 {
		t.Fatalf("expected 2 coalesced AST spans on add line (bridging 'local' and leaving smemK[kr] clean), got %+v", addLine.ASTSpans)
	}
	first := addLine.Text[addLine.ASTSpans[0].Start:addLine.ASTSpans[0].End]
	second := addLine.Text[addLine.ASTSpans[1].Start:addLine.ASTSpans[1].End]
	if first != "((local half4 *)" || second != "[lid] = h0" {
		t.Fatalf("unexpected AST span slices: %q, %q", first, second)
	}

	// Pure line deletion inside a kernel must show "~ modified kernel ..." (never "✕ removed kernel ...")
	// and preserve surrounding aligned context lines.
	delRaw := []byte(`{
		"language":"C",
		"status":"changed",
		"aligned_lines":[[0,0],[1,1],[3,2],[4,3]],
		"chunks":[[{"lhs":{"line_number":2}}]]
	}`)
	newDel := []byte(strings.Join([]string{
		"kernel void mha_f32_gqa_q8_0_paged_d128(global float *x) {",
		"    local half smemQ[32][128];",
		"    barrier(CLK_LOCAL_MEM_FENCE);",
		"}",
	}, "\n") + "\n")
	fdDel, ok := parseDifftJSON(entry, oldSrc, newDel, delRaw)
	if !ok || len(fdDel.Hunks) != 1 {
		t.Fatalf("expected 1 pure-delete hunk, ok=%v hunks=%+v", ok, fdDel.Hunks)
	}
	dhk := fdDel.Hunks[0]
	if !strings.Contains(dhk.Header, "~ modified kernel mha_f32_gqa_q8_0_paged_d128") {
		t.Fatalf("expected '~ modified kernel ...' (not removed kernel), got %q", dhk.Header)
	}
	if len(dhk.Lines) != 5 { // 2 lead ctx + 1 del + 2 trail ctx
		t.Fatalf("expected 5 lines with context on pure-delete chunk, got %d: %+v", len(dhk.Lines), dhk.Lines)
	}
}

func TestDifftCacheAndEqualFastPath(t *testing.T) {
	if !HasDifft() {
		t.Skip("difft not installed")
	}
	ctx := context.Background()
	entry := changeset.FileEntry{Path: "same.cpp", Status: changeset.StatusModified}
	same := []byte("int x = 1;\n")
	if fd, ok := BuildDifftStructuralDiff(ctx, entry, same, same); !ok || len(fd.Hunks) != 0 {
		t.Fatalf("expected exact-equal fast path ok=true 0 hunks, got ok=%v hunks=%d", ok, len(fd.Hunks))
	}
	oldB := []byte("int cacheTest(int a) { return a + 1; }\n")
	newB := []byte("int cacheTest(int a) { return a + 2; }\n")
	e2 := changeset.FileEntry{Path: "cache.cpp", Status: changeset.StatusModified}
	fd1, ok1 := BuildDifftStructuralDiff(ctx, e2, oldB, newB)
	if !ok1 || len(fd1.Hunks) == 0 {
		t.Fatalf("expected first difft call to succeed, ok=%v", ok1)
	}
	// Mutating returned slice must NOT corrupt the cached entry.
	fd1.Hunks[0].Header = "CORRUPTED"
	fd2, ok2 := BuildDifftStructuralDiff(ctx, e2, oldB, newB)
	if !ok2 || len(fd2.Hunks) == 0 || fd2.Hunks[0].Header == "CORRUPTED" {
		t.Fatalf("expected deep-cloned cache hit, got ok=%v hdr=%q", ok2, fd2.Hunks[0].Header)
	}
}

func TestDifftSplitsDisjointChunksAndDropsFullLineSpans(t *testing.T) {
	entry := changeset.FileEntry{Path: "k.cl", Status: changeset.StatusModified}
	oldSrc := []byte("kernel void k() {\n    int a = 1;\n    int b = 2;\n    int c = 3;\n    int m1 = 0;\n    int m2 = 0;\n    int m3 = 0;\n    int d = 4;\n}\n")
	newSrc := []byte("kernel void k() {\n    return;\n    int a = 1;\n    int b = 2;\n    int c = 3;\n    int m1 = 0;\n    int m2 = 0;\n    int m3 = 0;\n    int d = 99;\n}\n")

	// Chunk jumps from RHS line 1 (pure add) to RHS line 8 (modified line) with 6 unchanged lines between.
	raw := []byte(`{
		"language":"C",
		"status":"changed",
		"aligned_lines":[[0,0],[1,2],[2,3],[3,4],[4,5],[5,6],[6,7],[8,9]],
		"chunks":[[
			{"rhs":{"line_number":1,"changes":[{"start":4,"end":11}]}},
			{"lhs":{"line_number":7,"changes":[{"start":12,"end":13}]},"rhs":{"line_number":8,"changes":[{"start":12,"end":14}]}}
		]]
	}`)
	fd, ok := parseDifftJSON(entry, oldSrc, newSrc, raw)
	if !ok || len(fd.Hunks) != 2 {
		t.Fatalf("expected disjoint chunk split into 2 hunks, ok=%v hunks=%d", ok, len(fd.Hunks))
	}
	// Purely added line must NOT carry full-line ASTSpans (preserves syntax highlighting).
	for _, ln := range fd.Hunks[0].Lines {
		if ln.Kind == changeset.LineAdd && len(ln.ASTSpans) != 0 {
			t.Fatalf("expected no full-line ASTSpans on pure-added line %q, got %+v", ln.Text, ln.ASTSpans)
		}
	}
	// Modified line keeps its surgical ASTSpan ("99").
	foundModified := false
	for _, ln := range fd.Hunks[1].Lines {
		if ln.Kind == changeset.LineAdd && len(ln.ASTSpans) == 1 {
			if ln.Text[ln.ASTSpans[0].Start:ln.ASTSpans[0].End] == "99" {
				foundModified = true
			}
		}
	}
	if !foundModified {
		t.Fatalf("expected surgical ASTSpan '99' preserved on modified line, got %+v", fd.Hunks[1].Lines)
	}

	// Touching hunks with the same enclosing symbol merge into one seamless hunk (no duplicate banner).
	touchOld := []byte("kernel void k() {\n    int r = 0;\n    int lid = 0;\n    if (r) return;\n\n    int z = 0;\n}\n")
	touchNew := []byte("kernel void k() {\n    int r = 0;\n    int tid = 0;\n    int lid = 0;\n    if (r) return;\n\n    local float sg;\n    int z = 0;\n}\n")
	touchRaw := []byte(`{
		"language":"C",
		"status":"changed",
		"aligned_lines":[[0,0],[1,1],[2,3],[3,4],[4,5],[5,7],[6,8]],
		"chunks":[
			[{"rhs":{"line_number":2}}],
			[{"rhs":{"line_number":6}}]
		]
	}`)
	fdTouch, ok := parseDifftJSON(entry, touchOld, touchNew, touchRaw)
	if !ok || len(fdTouch.Hunks) != 1 {
		t.Fatalf("expected touching same-symbol hunks merged into 1, ok=%v hunks=%d: %+v", ok, len(fdTouch.Hunks), fdTouch.Hunks)
	}
}

func TestResolveDifftPathPrefersPATHAndFallsBackToBundled(t *testing.T) {
	dir := t.TempDir()
	fakeExe := filepath.Join(dir, "gdiff")
	bundled := filepath.Join(dir, "gdiff-difft")
	if err := os.WriteFile(bundled, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notFound := func(string) (string, error) { return "", os.ErrNotExist }
	exeFn := func() (string, error) { return fakeExe, nil }

	// Non-executable bundled helper is ignored.
	if p, ok := resolveDifftPath(notFound, exeFn); ok && p == bundled {
		t.Fatalf("expected non-executable bundled difft to be ignored, got %q", p)
	}

	// Executable bundled helper is found when PATH lookup fails.
	if err := os.Chmod(bundled, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, ok := resolveDifftPath(notFound, exeFn); !ok || p != bundled {
		t.Fatalf("expected bundled fallback %q, got (%q, %v)", bundled, p, ok)
	}

	// System difft on PATH always wins over the bundled helper.
	systemFound := func(string) (string, error) { return "/usr/bin/difft", nil }
	if p, ok := resolveDifftPath(systemFound, exeFn); !ok || p != "/usr/bin/difft" {
		t.Fatalf("expected PATH difft to win, got (%q, %v)", p, ok)
	}
}

func TestDifftIgnoreCommentsFlagCacheAndRunDifft(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "difft-args.log")
	fakeDifft := filepath.Join(dir, "difft")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> " + argsLog + "\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$a\" = \"side-by-side\" ]; then\n" +
		"    printf 'side-by-side-ok\\n'\n" +
		"    exit 0\n" +
		"  fi\n" +
		"done\n" +
		"printf '{\"language\":\"C\",\"status\":\"unchanged\",\"chunks\":[]}'\n"
	if err := os.WriteFile(fakeDifft, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// Ensure difftOnce has executed before temporarily overriding difftPath.
	_ = HasDifft()
	origPath := difftPath
	difftPath = fakeDifft
	t.Cleanup(func() {
		difftPath = origPath
		difftCacheMu.Lock()
		difftCache = make(map[difftCacheKey]difftCacheEntry, 32)
		difftCacheOrder = nil
		difftCacheMu.Unlock()
	})

	ctx := context.Background()
	entry := changeset.FileEntry{Path: "comment_only.c", Status: changeset.StatusModified}
	oldSrc := []byte("int f(void) {\n    // old comment\n    return 1;\n}\n")
	newSrc := []byte("int f(void) {\n    // new comment\n    return 1;\n}\n")

	// 1. IgnoreComments: false -> must NOT pass --ignore-comments.
	fdFalse, ok := BuildDifftStructuralDiffWithOptions(ctx, entry, oldSrc, newSrc, DifftOptions{
		TabWidth:       4,
		IgnoreComments: false,
	})
	if !ok || len(fdFalse.Hunks) != 0 {
		t.Fatalf("expected fake difft call (IgnoreComments=false) to succeed, ok=%v", ok)
	}

	// 2. IgnoreComments: true on identical inputs -> must NOT collide with cached IgnoreComments=false
	// entry and MUST pass --ignore-comments before "--".
	fdTrue, ok := BuildDifftStructuralDiffWithOptions(ctx, entry, oldSrc, newSrc, DifftOptions{
		TabWidth:       4,
		IgnoreComments: true,
	})
	if !ok || len(fdTrue.Hunks) != 0 {
		t.Fatalf("expected fake difft call (IgnoreComments=true) to succeed, ok=%v", ok)
	}

	rawLog, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("read fake difft log: %v", err)
	}
	invocations := strings.Split(strings.TrimSpace(string(rawLog)), "\n")
	if len(invocations) != 2 {
		t.Fatalf("expected 2 distinct difft invocations (cache separated by IgnoreComments), got %d:\n%s", len(invocations), string(rawLog))
	}
	if strings.Contains(invocations[0], "--ignore-comments") {
		t.Fatalf("did not expect --ignore-comments when IgnoreComments=false: %q", invocations[0])
	}
	ignIdx := strings.Index(invocations[1], "--ignore-comments")
	sepIdx := strings.Index(invocations[1], " -- ")
	if ignIdx < 0 || (sepIdx >= 0 && ignIdx > sepIdx) {
		t.Fatalf("expected --ignore-comments before '--' when IgnoreComments=true: %q", invocations[1])
	}

	// 3. RunDifftWithOptions passes --ignore-comments before "--" when IgnoreComments=true.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	oldFile := filepath.Join(dir, "old.c")
	newFile := filepath.Join(dir, "new.c")
	_ = os.WriteFile(oldFile, oldSrc, 0o600)
	_ = os.WriteFile(newFile, newSrc, 0o600)
	out, err := RunDifftWithOptions(ctx, oldFile, newFile, 100, false, DifftOptions{IgnoreComments: true})
	if err != nil || !strings.Contains(out, "side-by-side-ok") {
		t.Fatalf("RunDifftWithOptions failed: err=%v out=%q", err, out)
	}
	rawLog2, _ := os.ReadFile(argsLog)
	lines2 := strings.Split(strings.TrimSpace(string(rawLog2)), "\n")
	lastCall := lines2[len(lines2)-1]
	if !strings.Contains(lastCall, "--ignore-comments") {
		t.Fatalf("expected RunDifftWithOptions to pass --ignore-comments, got %q", lastCall)
	}
}
