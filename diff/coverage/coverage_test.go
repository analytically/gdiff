package coverage

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestGoCoverprofileAndDiffCoverage(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/example/app\n\ngo 1.25\n"), 0o644)
	cover := filepath.Join(dir, "cover.out")
	body := `mode: atomic
github.com/example/app/pkg/foo.go:10.1,12.2 2 1
github.com/example/app/pkg/foo.go:14.1,16.2 2 0
github.com/example/app/pkg/foo.go:15.1,15.5 1 3
`
	if err := os.WriteFile(cover, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	found, ok := AutoDiscover(dir)
	if !ok || found != cover {
		t.Fatalf("AutoDiscover failed: %q %v", found, ok)
	}

	prof, err := LoadFile(cover, dir)
	if err != nil {
		t.Fatal(err)
	}
	if prof.Format != "go" {
		t.Fatalf("expected format go, got %s", prof.Format)
	}
	if prof.LineState("pkg/foo.go", 11) != StateCovered {
		t.Fatal("expected line 11 covered")
	}
	if prof.LineState("pkg/foo.go", 14) != StateUncovered {
		t.Fatal("expected line 14 uncovered")
	}
	// Overlapping covered range wins on line 15.
	if prof.LineState("pkg/foo.go", 15) != StateCovered {
		t.Fatal("expected line 15 covered (overlapping hit)")
	}
	if prof.LineState("pkg/foo.go", 1) != StateUnknown {
		t.Fatal("expected line 1 unknown")
	}

	cov, tot := prof.FileDiffCoverage("pkg/foo.go", []int{1, 10, 11, 14, 15, 16})
	if cov != 3 || tot != 5 {
		t.Fatalf("expected 3/5 diff coverage, got %d/%d", cov, tot)
	}
	ranges := prof.UncoveredRanges("pkg/foo.go", []int{14, 16, 17})
	want := []string{"14", "16"}
	if !reflect.DeepEqual(ranges, want) {
		t.Fatalf("expected %v, got %v", want, ranges)
	}
}

func TestLCOVParsing(t *testing.T) {
	dir := t.TempDir()
	lcov := filepath.Join(dir, "lcov.info")
	body := `TN:
SF:` + filepath.Join(dir, "src/index.ts") + `
DA:1,4
DA:2,0
DA:3,0
end_of_record
`
	if err := os.WriteFile(lcov, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	prof, err := LoadFile(lcov, dir)
	if err != nil {
		t.Fatal(err)
	}
	if prof.Format != "lcov" {
		t.Fatalf("expected lcov format, got %s", prof.Format)
	}
	if prof.LineState("src/index.ts", 1) != StateCovered {
		t.Fatal("expected line 1 covered")
	}
	ranges := prof.UncoveredRanges("src/index.ts", []int{1, 2, 3})
	if !reflect.DeepEqual(ranges, []string{"2-3"}) {
		t.Fatalf("unexpected uncovered ranges: %v", ranges)
	}
}

func TestCoverageNoBasenameCrossContaminationAndCommentedGoMod(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module \"github.com/example/app\" // comment\n"), 0o644)
	cover := filepath.Join(dir, "cover.out")
	body := `mode: set
github.com/example/app/cmd/gdiff/main.go:10.1,12.2 1 1
github.com/example/app/svc1/handler.go:5.1,6.2 1 1
github.com/example/app/svc2/handler.go:5.1,6.2 1 0
`
	if err := os.WriteFile(cover, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	prof, err := LoadFile(cover, dir)
	if err != nil {
		t.Fatal(err)
	}
	if prof.LineState("cmd/gdiff/main.go", 10) != StateCovered {
		t.Fatal("expected quoted/commented go.mod module prefix stripped cleanly")
	}
	// Root main.go is NOT in cover.out and must never borrow cmd/gdiff/main.go's coverage!
	if got := prof.LineState("main.go", 10); got != StateUnknown {
		t.Fatalf("root main.go falsely inherited cmd/gdiff/main.go coverage: got %v, want StateUnknown", got)
	}
	// Ambiguous suffix handler.go must return StateUnknown deterministically.
	for range 10 {
		if got := prof.LineState("handler.go", 5); got != StateUnknown {
			t.Fatalf("ambiguous handler.go matched subpackage coverage: got %v", got)
		}
	}

	// AutoDiscover must ignore escaping symlinks.
	symRepo := t.TempDir()
	if err := os.Symlink(cover, filepath.Join(symRepo, "cover.out")); err != nil {
		t.Fatal(err)
	}
	if got, ok := AutoDiscover(symRepo); ok {
		t.Fatalf("AutoDiscover followed escaping symlink: %q", got)
	}
}

func TestAutoDiscoverRustLLVMCovAndStaleness(t *testing.T) {
	dir := t.TempDir()
	lcovDir := filepath.Join(dir, "target", "llvm-cov")
	if err := os.MkdirAll(lcovDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lcovPath := filepath.Join(lcovDir, "lcov.info")
	body := "SF:src/lib.rs\nDA:1,1\nDA:2,0\nend_of_record\n"
	if err := os.WriteFile(lcovPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := AutoDiscover(dir)
	if !ok || got != lcovPath {
		t.Fatalf("AutoDiscover = (%q, %v), want (%q, true)", got, ok, lcovPath)
	}
	prof, err := LoadFile(got, dir)
	if err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(dir, "src", "lib.rs")
	if err := os.MkdirAll(filepath.Dir(srcFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, []byte("fn a() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Backdate lcov.info so src/lib.rs is newer.
	past := time.Now().Add(-1 * time.Minute)
	if err := os.Chtimes(lcovPath, past, past); err != nil {
		t.Fatal(err)
	}
	prof.ModTime = past
	if !prof.IsFileStale(srcFile) {
		t.Fatal("expected src/lib.rs newer than lcov.info to be stale")
	}
	if err := os.Chtimes(srcFile, past, past); err != nil {
		t.Fatal(err)
	}
	if prof.IsFileStale(srcFile) {
		t.Fatal("expected src/lib.rs matching lcov.info mtime not to be stale")
	}
}
