package diff

import (
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

// assertDifftHunkInvariants enforces structural invariants across every AST hunk
// produced by parseDifftJSON / BuildDifftStructuralDiff:
//  1. No touching same-symbol hunks (would emit a duplicate banner with 0 skipped lines).
//  2. No silently skipped lines inside a hunk (NewNum/OldNum step strictly by +1).
//  3. No full-line ASTSpans (>=90% of trimmed text) or ASTSpans on unpaired lines.
//  4. No misleading "✕ removed <sym>" / "✦ added <sym>" headers for enclosing symbols.
//  5. Line counts in hunk metadata match actual lines slice contents.
func assertDifftHunkInvariants(t testing.TB, fd changeset.FileDiff) {
	t.Helper()
	for hi, hk := range fd.Hunks {
		if len(hk.Lines) == 0 {
			t.Fatalf("hunk %d is empty: %+v", hi, hk)
		}
		if idx := strings.LastIndex(hk.Header, "@@"); idx >= 0 {
			suf := strings.TrimSpace(hk.Header[idx+2:])
			if (strings.HasPrefix(suf, "✕ removed ") || strings.HasPrefix(suf, "✦ added ")) &&
				len(strings.Fields(suf)) > 2 {
				t.Fatalf("hunk %d has misleading whole-symbol verb for enclosing decl: %q", hi, hk.Header)
			}
		}

		if hi > 0 {
			prev := fd.Hunks[hi-1]
			if hunkHeaderSuffix(prev.Header) == hunkHeaderSuffix(hk.Header) {
				if hk.OldStart == prev.OldStart+prev.OldCount && hk.NewStart == prev.NewStart+prev.NewCount {
					t.Fatalf("hunks %d and %d touch with zero gap under same symbol: %q then %q", hi-1, hi, prev.Header, hk.Header)
				}
			}
		}

		oldCnt, newCnt := 0, 0
		prevOld, prevNew := 0, 0
		for li, ln := range hk.Lines {
			if ln.Kind == changeset.LineContext || ln.Kind == changeset.LineDelete {
				oldCnt++
				if prevOld > 0 && ln.OldNum != prevOld+1 {
					t.Fatalf("hunk %d line %d OldNum jumped %d -> %d (%q)", hi, li, prevOld, ln.OldNum, ln.Text)
				}
				prevOld = ln.OldNum
			}
			if ln.Kind == changeset.LineContext || ln.Kind == changeset.LineAdd {
				newCnt++
				if prevNew > 0 && ln.NewNum != prevNew+1 {
					t.Fatalf("hunk %d line %d NewNum jumped %d -> %d (%q)", hi, li, prevNew, ln.NewNum, ln.Text)
				}
				prevNew = ln.NewNum
			}
			if len(ln.ASTSpans) > 0 {
				if ln.Kind == changeset.LineContext {
					t.Fatalf("hunk %d line %d context line must not carry ASTSpans", hi, li)
				}
				trimLen := len(strings.TrimSpace(ln.Text))
				covered := 0
				for _, sp := range ln.ASTSpans {
					if sp.Start < 0 || sp.End > len(ln.Text) || sp.Start >= sp.End {
						t.Fatalf("hunk %d line %d invalid ASTSpan %+v for len=%d", hi, li, sp, len(ln.Text))
					}
					covered += sp.End - sp.Start
				}
				if trimLen > 0 && covered*10 >= trimLen*9 {
					t.Fatalf("hunk %d line %d has full-line ASTSpans (%d/%d) on %q", hi, li, covered, trimLen, ln.Text)
				}
			}
		}
		if oldCnt != hk.OldCount || newCnt != hk.NewCount {
			t.Fatalf("hunk %d count mismatch: header (%d,%d) vs actual (%d,%d)", hi, hk.OldCount, hk.NewCount, oldCnt, newCnt)
		}
	}
}

func TestDifftRealWorldOpenCLInvariants(t *testing.T) {
	if !HasDifft() {
		t.Skip("difft not installed")
	}
	ctx := context.Background()

	oldCL := []byte(strings.Join([]string{
		"__attribute__((intel_reqd_sub_group_size(32)))",
		"kernel void layer_norm_quant_u8(",
		"    const global float * restrict x,",
		"    const global float * restrict g,",
		"    const global float * restrict b,",
		"    global uchar * restrict y,",
		"    int rows,",
		"    int dim",
		") {",
		"    int r = get_group_id(0);",
		"    int lid = get_sub_group_local_id();",
		"    if (r >= rows) return;",
		"",
		"    local float smem[2][64];",
		"    float sum = 0.0f;",
		"    for (int i = lid; i < dim; i += 32) {",
		"        sum += x[r * dim + i];",
		"    }",
		"    int dummy0 = 0;",
		"    int dummy1 = 1;",
		"    int dummy2 = 2;",
		"    int dummy3 = 3;",
		"    int dummy4 = 4;",
		"    int dummy5 = 5;",
		"    vstore4(h0, lid, smem[0]);",
		"    barrier(CLK_LOCAL_MEM_FENCE);",
		"    y[r] = (uchar)(sum + dummy0 + dummy1 + dummy2 + dummy3 + dummy4 + dummy5);",
		"}",
	}, "\n") + "\n")

	newCL := []byte(strings.Join([]string{
		"__attribute__((intel_reqd_sub_group_size(16)))",
		"kernel void layer_norm_quant_u8(",
		"    const global float * restrict x,",
		"    const global float * restrict g,",
		"    const global float * restrict b,",
		"    global uchar * restrict y,",
		"    int rows,",
		"    int dim",
		") {",
		"    int r = get_group_id(0);",
		"    int tid = get_local_id(0);",
		"    int sg = get_sub_group_id();",
		"    int lid = get_sub_group_local_id();",
		"    if (r >= rows) return;",
		"",
		"    local float sgA[2][4];",
		"    local float sgB[2][4];",
		"    float sum = 0.0f;",
		"    for (int i = lid; i < dim; i += 16) {",
		"        sum += x[r * dim + i];",
		"    }",
		"    int dummy0 = 0;",
		"    int dummy1 = 1;",
		"    int dummy2 = 2;",
		"    int dummy3 = 3;",
		"    int dummy4 = 4;",
		"    int dummy5 = 5;",
		"    ((local float4 *)smem[0])[lid] = h0;",
		"    barrier(CLK_LOCAL_MEM_FENCE);",
		"    y[r] = (uchar)(sum + tid + sg + dummy0 + dummy1 + dummy2 + dummy3 + dummy4 + dummy5);",
		"}",
	}, "\n") + "\n")

	entry := changeset.FileEntry{Path: "layer_norm_quant_u8.cl", Status: changeset.StatusModified}
	fd, ok := BuildDifftStructuralDiff(ctx, entry, oldCL, newCL)
	if !ok || len(fd.Hunks) == 0 {
		t.Fatalf("expected OpenCL AST diff hunks, ok=%v hunks=%d", ok, len(fd.Hunks))
	}
	assertDifftHunkInvariants(t, fd)
}

func FuzzParseDifftJSON(f *testing.F) {
	oldS := "kernel void k() {\n    int a = 1;\n    int b = 2;\n    int c = 3;\n    int d = 4;\n}\n"
	newS := "kernel void k() {\n    int x = 0;\n    int a = 1;\n    int b = 2;\n    int c = 3;\n    int d = 99;\n}\n"
	f.Add(oldS, newS, `{"language":"C","status":"changed","aligned_lines":[[0,0],[1,2],[2,3],[3,4],[5,6]],"chunks":[[{"rhs":{"line_number":1,"changes":[{"start":4,"end":14}]}},{"lhs":{"line_number":4,"changes":[{"start":12,"end":13}]},"rhs":{"line_number":5,"changes":[{"start":12,"end":14}]}}]]}`)
	f.Add(oldS, newS, `{"language":"C","status":"changed","aligned_lines":[[0,0],[2,1],[3,2],[4,3],[6,5]],"chunks":[[{"lhs":{"line_number":1}},{"lhs":{"line_number":5},"rhs":{"line_number":4}}]]}`)
	f.Add(oldS, newS, `{"language":"C","status":"changed","aligned_lines":[[0,0],[1,1]],"chunks":[[{"lhs":{"line_number":2}}],[{"rhs":{"line_number":3}}]]}`)
	f.Add(oldS, newS, `{not json`)

	entry := changeset.FileEntry{Path: "fuzz.cl", Status: changeset.StatusModified}
	f.Fuzz(func(t *testing.T, o, n, raw string) {
		fd, ok := parseDifftJSON(entry, []byte(o), []byte(n), []byte(raw))
		if !ok {
			return
		}
		assertDifftHunkInvariants(t, fd)
	})
}
