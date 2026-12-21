package diff

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func makeBenchPatch(files, hunksPerFile int) []byte {
	var b bytes.Buffer
	for f := 0; f < files; f++ {
		fmt.Fprintf(&b, "diff --git a/pkg/file%d.go b/pkg/file%d.go\n", f, f)
		fmt.Fprintf(&b, "--- a/pkg/file%d.go\n+++ b/pkg/file%d.go\n", f, f)
		for h := 0; h < hunksPerFile; h++ {
			base := h*20 + 1
			fmt.Fprintf(&b, "@@ -%d,6 +%d,7 @@ func f%d()\n", base, base, h)
			fmt.Fprintf(&b, " \tctx := context.Background()\n")
			fmt.Fprintf(&b, "-\tval := oldHelper(%d, \"alpha\")\n", h)
			fmt.Fprintf(&b, "+\tval := newHelper(%d, \"beta\", ctx)\n", h)
			fmt.Fprintf(&b, "+\tif val == nil { return nil }\n")
			fmt.Fprintf(&b, " \treturn val\n")
		}
	}
	return b.Bytes()
}

func BenchmarkIndexPatch300Files(b *testing.B) {
	patch := makeBenchPatch(300, 3)
	b.SetBytes(int64(len(patch)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = IndexPatch(patch)
	}
}

func BenchmarkParseSingleFile(b *testing.B) {
	patch := makeBenchPatch(1, 20)
	slices := IndexPatch(patch)
	entry := slices[0].Entry
	raw := patch[slices[0].Offset : slices[0].Offset+slices[0].Length]
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ParseSingleFile(raw, entry)
	}
}

func BenchmarkComputeWordDiff(b *testing.B) {
	oldLine := `	return computeValue(ctx, cfg.Timeout, "legacy-endpoint", retryCount)`
	newLine := `	return computeValue(ctx, cfg.Deadline, "modern-endpoint", maxRetries)`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = ComputeWordDiff(oldLine, newLine)
	}
	_ = changeset.Span{}
}
