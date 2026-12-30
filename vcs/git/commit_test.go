package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestCommitMetaAndAgentReviewPack(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@ex.com", "GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@ex.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\nvar x = 1\n"), 0o644)
	run("add", "a.go")
	run("commit", "-qm", "root commit")

	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\nvar x = 2\n"), 0o644)
	run("commit", "-qa", "-m", "second commit", "-m", "detailed rationale")

	notes := []changeset.Note{{FilePath: "a.go", Line: 2, Summary: "Use const", Rationale: "Immutable"}}
	pack, meta, err := BuildAgentReviewPack(context.Background(), repo, "HEAD", notes, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Subject != "second commit" || !strings.Contains(meta.RebaseCommand(), "git rebase -i --autosquash ") {
		t.Fatalf("unexpected meta: %+v rebase=%q", meta, meta.RebaseCommand())
	}
	for _, want := range []string{"# Review commit", "detailed rationale", "Use const", "Immutable", "var x = 2", "git commit --fixup="} {
		if !strings.Contains(pack, want) {
			t.Errorf("review pack missing %q in:\n%s", want, pack)
		}
	}

	// Argument injection: --output=<victim> must never overwrite files.
	victim := filepath.Join(t.TempDir(), "victim.txt")
	_ = os.WriteFile(victim, []byte("original"), 0o600)
	if _, err := LoadCommitMeta(context.Background(), repo, "--output="+victim); err == nil {
		t.Fatal("LoadCommitMeta(--output=...) succeeded unexpectedly")
	}
	if data, _ := os.ReadFile(victim); string(data) != "original" {
		t.Fatalf("LoadCommitMeta(--output=...) overwrote victim file with %q", string(data))
	}

	// Annotated tag must peel cleanly without prepending "tag v1.0.0" to CommitMeta.Hash.
	run("tag", "-a", "v1.0.0", "-m", "release v1.0.0")
	tagMeta, err := LoadCommitMeta(context.Background(), repo, "v1.0.0")
	if err != nil {
		t.Fatalf("LoadCommitMeta(annotated tag): %v", err)
	}
	if strings.Contains(tagMeta.Hash, "tag ") || strings.Contains(tagMeta.Hash, "\n") || len(tagMeta.Hash) < 40 {
		t.Fatalf("annotated tag corrupted CommitMeta.Hash = %q", tagMeta.Hash)
	}

	// Merge commit must render first-parent diff in SourceShow and BuildAgentReviewPack.
	run("checkout", "-qb", "feature")
	_ = os.WriteFile(filepath.Join(repo, "feat.go"), []byte("package a\nvar feat = 42\n"), 0o644)
	run("add", "feat.go")
	run("commit", "-qm", "add feat")
	run("checkout", "-q", "main")
	_ = os.WriteFile(filepath.Join(repo, "main_only.go"), []byte("package a\n"), 0o644)
	run("add", "main_only.go")
	run("commit", "-qm", "main commit")
	run("merge", "--no-ff", "-qm", "merge feature", "feature")

	mergePack, _, err := BuildAgentReviewPack(context.Background(), repo, "HEAD", nil, nil, nil)
	if err != nil || !strings.Contains(mergePack, "var feat = 42") {
		t.Fatalf("merge commit BuildAgentReviewPack missing diff: err=%v\n%s", err, mergePack)
	}
	mergeEntries, err := LoadIndex(context.Background(), changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"})
	if err != nil || len(mergeEntries) == 0 {
		t.Fatalf("merge commit SourceShow LoadIndex returned empty: entries=%+v err=%v", mergeEntries, err)
	}
	if (CommitMeta{Parents: ""}).IsMerge() || (CommitMeta{Parents: "aaa1111"}).IsMerge() {
		t.Fatal("expected 0 or 1 parent commits not reported as merge")
	}
	two := CommitMeta{Parents: "aaa1111111 bbb2222222"}
	if !two.IsMerge() || len(two.ParentHashes()) != 2 {
		t.Fatalf("expected 2-parent commit reported as merge, got %v", two.ParentHashes())
	}

	// Single-pass LoadCommitIndexAndDiffs must match LoadIndex + LoadFileDiffBatch.
	showOpts := changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}
	spEntries, spDiffs, err := LoadCommitIndexAndDiffs(context.Background(), showOpts, 12)
	if err != nil {
		t.Fatalf("LoadCommitIndexAndDiffs: %v", err)
	}
	if len(spEntries) != len(mergeEntries) || len(spDiffs) != len(mergeEntries) {
		t.Fatalf("LoadCommitIndexAndDiffs mismatch: got %d entries / %d diffs, want %d", len(spEntries), len(spDiffs), len(mergeEntries))
	}
	if len(spDiffs[0].Hunks) == 0 || len(spDiffs[0].Hunks[0].Lines) == 0 {
		t.Fatalf("expected parsed hunk lines in single-pass diff, got %+v", spDiffs[0])
	}

	// Persistent cat-file --batch-check / --batch and git diff-pairs integration.
	t.Cleanup(CloseCatFileCaches)
	sizes := batchObjectSizes(context.Background(), repo, []string{"HEAD:a.go", "HEAD:nonexistent.go"})
	if sizes["HEAD:a.go"] <= 0 {
		t.Fatalf("expected positive size for HEAD:a.go, got %v", sizes)
	}
	if _, exists := sizes["HEAD:nonexistent.go"]; exists {
		t.Fatalf("did not expect nonexistent.go in sizes: %v", sizes)
	}
	blob, err := readBlobBounded(context.Background(), repo, "HEAD:a.go", 1024)
	if err != nil || !strings.Contains(string(blob), "var x = 2") {
		t.Fatalf("readBlobBounded(HEAD:a.go) failed: err=%v blob=%q", err, blob)
	}
	if _, err := readBlobBounded(context.Background(), repo, "HEAD:a.go", 2); err == nil {
		t.Fatal("expected readBlobBounded to reject blob exceeding maxBytes")
	}
	// Verify stream remained synchronized after rejecting oversized blob.
	blob2, err := readBlobBounded(context.Background(), repo, "HEAD:a.go", 1024)
	if err != nil || string(blob2) != string(blob) {
		t.Fatalf("cat-file stream desynced after oversized reject: err=%v blob=%q", err, blob2)
	}
	// Reject newline injection and non-blob objects without desyncing stream.
	if _, err := readBlobBounded(context.Background(), repo, "HEAD:a.go\nHEAD:a.go", 1024); err == nil {
		t.Fatal("expected readBlobBounded to reject newline-injected spec")
	}
	if _, err := readBlobBounded(context.Background(), repo, "HEAD", 1024*1024); err == nil || !strings.Contains(err.Error(), "not blob") {
		t.Fatalf("expected non-blob rejection for HEAD, got %v", err)
	}
	blob3, err := readBlobBounded(context.Background(), repo, "HEAD:a.go", 1024)
	if err != nil || string(blob3) != string(blob) {
		t.Fatalf("cat-file stream desynced after non-blob reject: err=%v blob=%q", err, blob3)
	}
	// Closed worker must refuse to respawn an orphan process.
	rc := getRepoCatFiles(repo)
	CloseCatFileCaches()
	if _, err := rc.batch.readBlob("HEAD:a.go", 1024); err == nil {
		t.Fatal("expected closed cat-file worker to refuse restart")
	}
	if gitSupportsDiffPairs() {
		rawTree, err := runGit(context.Background(), repo, "diff-tree", "--root", "-m", "--no-commit-id", "--first-parent", "-r", "--raw", "--no-renames", "-z", "HEAD")
		if err != nil {
			t.Fatalf("diff-tree: %v", err)
		}
		te := parseDiffTreeRawZ(rawTree)
		if len(te) == 0 {
			t.Fatal("expected non-empty diff-tree entries")
		}
		var pairs []byte
		for _, item := range te {
			pairs = append(pairs, item.rawBytes...)
		}
		dp, err := runDiffPairs(context.Background(), showOpts, pairs)
		if err != nil || !strings.Contains(string(dp), "diff --git") {
			t.Fatalf("runDiffPairs failed: err=%v out=%q", err, dp)
		}
	}
}

func TestPopulateBinarySizesUsesPersistentBatchCheck(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com",
			"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	oldBytes := append([]byte{0, 1, 2, 3}, bytes.Repeat([]byte("a"), 120)...)
	newBytes := append([]byte{0, 1, 2, 3}, bytes.Repeat([]byte("b"), 240)...)
	if err := os.WriteFile(filepath.Join(repo, "img with space.bin"), oldBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "img with space.bin")
	run("commit", "-qm", "add bin")
	if err := os.WriteFile(filepath.Join(repo, "img with space.bin"), newBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "img with space.bin")
	run("commit", "-qm", "mod bin")

	t.Cleanup(CloseCatFileCaches)
	CloseCatFileCaches()

	ctx := context.Background()
	fd := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}, &fd)
	if !fd.HasSizes || fd.OldSize != int64(len(oldBytes)) || fd.NewSize != int64(len(newBytes)) {
		t.Fatalf("unexpected binary sizes: has=%v old=%d (want %d) new=%d (want %d)",
			fd.HasSizes, fd.OldSize, len(oldBytes), fd.NewSize, len(newBytes))
	}
	// Verify persistent cat-file --batch-check worker was actually initialized & reused.
	rc := getRepoCatFiles(repo)
	rc.check.mu.Lock()
	started := rc.check.cmd != nil
	rc.check.mu.Unlock()
	if !started {
		t.Fatal("expected populateBinarySizes to use persistent cat-file --batch-check worker instead of forking cat-file -s")
	}

	// Verify staged index binary lookup (":path") works through batchObjectSizes too.
	stagedBytes := append([]byte{0, 9}, bytes.Repeat([]byte("c"), 300)...)
	if err := os.WriteFile(filepath.Join(repo, "img with space.bin"), stagedBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "img with space.bin")
	fdStaged := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceStaged}, &fdStaged)
	if !fdStaged.HasSizes || fdStaged.OldSize != int64(len(newBytes)) || fdStaged.NewSize != int64(len(stagedBytes)) {
		t.Fatalf("unexpected staged binary sizes: has=%v old=%d (want %d) new=%d (want %d)",
			fdStaged.HasSizes, fdStaged.OldSize, len(newBytes), fdStaged.NewSize, len(stagedBytes))
	}

	checkIndex := func(want []byte) {
		t.Helper()
		spec := ":" + fd.Entry.Path
		if b, err := readBlobBounded(ctx, repo, spec, 1024); err != nil || !bytes.Equal(b, want) {
			t.Errorf("stale index contents via batch (%d bytes, want %d): %v", len(b), len(want), err)
		}
		if b := readBlobsBounded(ctx, repo, []string{spec}, 1024)[spec]; !bytes.Equal(b, want) {
			t.Errorf("stale index contents via batch-command (%d bytes, want %d)", len(b), len(want))
		}
	}
	checkIndex(stagedBytes)
	// Verify working-tree, added, deleted, range, ref, missing, and early-return paths.
	wtBytes := append([]byte{0, 5}, bytes.Repeat([]byte("w"), 400)...)
	if err := os.WriteFile(filepath.Join(repo, "img with space.bin"), wtBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	fdWT := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree}, &fdWT)
	if !fdWT.HasSizes || fdWT.OldSize != int64(len(stagedBytes)) || fdWT.NewSize != int64(len(wtBytes)) {
		t.Fatalf("unexpected working-tree binary sizes: has=%v old=%d new=%d", fdWT.HasSizes, fdWT.OldSize, fdWT.NewSize)
	}
	fdAdded := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusAdded, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD~1"}, &fdAdded)
	if !fdAdded.HasSizes || fdAdded.OldSize != 0 || fdAdded.NewSize != int64(len(oldBytes)) {
		t.Fatalf("unexpected added binary sizes: has=%v old=%d new=%d", fdAdded.HasSizes, fdAdded.OldSize, fdAdded.NewSize)
	}
	fdDeleted := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusDeleted, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}, &fdDeleted)
	if !fdDeleted.HasSizes || fdDeleted.OldSize != int64(len(oldBytes)) || fdDeleted.NewSize != 0 {
		t.Fatalf("unexpected deleted binary sizes: has=%v old=%d new=%d", fdDeleted.HasSizes, fdDeleted.OldSize, fdDeleted.NewSize)
	}
	fdRange := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceRange, From: "HEAD~1", To: "HEAD"}, &fdRange)
	if !fdRange.HasSizes || fdRange.OldSize != int64(len(oldBytes)) || fdRange.NewSize != int64(len(newBytes)) {
		t.Fatalf("unexpected range binary sizes: has=%v old=%d new=%d", fdRange.HasSizes, fdRange.OldSize, fdRange.NewSize)
	}
	fdRef := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "img with space.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceRef, Target: "HEAD"}, &fdRef)
	if !fdRef.HasSizes || fdRef.OldSize != int64(len(newBytes)) || fdRef.NewSize != int64(len(wtBytes)) {
		t.Fatalf("unexpected ref binary sizes: has=%v old=%d new=%d", fdRef.HasSizes, fdRef.OldSize, fdRef.NewSize)
	}
	fdMissing := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "does-not-exist.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}, &fdMissing)
	if fdMissing.HasSizes {
		t.Fatalf("expected missing binary to leave HasSizes=false, got %+v", fdMissing)
	}
	fdUnsafe := changeset.FileDiff{
		Entry:  changeset.FileEntry{Path: "bad\npath.bin", Status: changeset.StatusModified, Binary: true},
		Binary: true,
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}, &fdUnsafe)
	if fdUnsafe.HasSizes {
		t.Fatalf("expected newline-injected binary path to leave HasSizes=false, got %+v", fdUnsafe)
	}
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo}, nil)
	populateBinarySizes(ctx, changeset.Options{RepoDir: ""}, &fdAdded)
	// Stage another blob while the persistent batch worker is still running.
	if err := os.WriteFile(filepath.Join(repo, fd.Entry.Path), oldBytes, 0644); err != nil {
		t.Fatal(err)
	}
	run("add", fd.Entry.Path)
	checkIndex(oldBytes)
	if err := os.WriteFile(filepath.Join(repo, fd.Entry.Path), newBytes[:55], 0644); err != nil {
		t.Fatal(err)
	}
	fd.OldSize, fd.NewSize = 0, 0
	populateBinarySizes(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree}, &fd)
	if fd.OldSize != int64(len(oldBytes)) || fd.NewSize != 55 {
		t.Errorf("expected index vs disk sizes, got %d %d", fd.OldSize, fd.NewSize)
	}
}

func TestBoundedBufAndEdgeCases(t *testing.T) {
	var bb boundedBuf
	bb.max = 8
	if _, err := bb.Write([]byte("1234")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := bb.Write([]byte("56789")); !errors.Is(err, errPatchTooLarge) {
		t.Fatalf("expected errPatchTooLarge from max cap, got %v", err)
	}
	var budget atomic.Int64
	budget.Store(6)
	var b1, b2 boundedBuf
	b1.max, b1.budget = 100, &budget
	b2.max, b2.budget = 100, &budget
	if _, err := b1.Write([]byte("abcd")); err != nil {
		t.Fatalf("b1 write failed: %v", err)
	}
	if _, err := b2.Write([]byte("efg")); !errors.Is(err, errPatchTooLarge) {
		t.Fatalf("expected errPatchTooLarge from shared budget, got %v", err)
	}
	// Empty/single-worker/unsharded runDiffPairsShardedWithLimit edge cases.
	if out, err := runDiffPairsShardedWithLimit(context.Background(), changeset.Options{}, nil, 4, 1024); err != nil || out != nil {
		t.Fatalf("expected nil,nil for empty pairs, got out=%v err=%v", out, err)
	}
	// parseDiffTreeRawZ edge cases.
	for _, tc := range [][]byte{
		nil,
		[]byte("headerless\x00path\x00"),
		[]byte(":100644 100644 0 0\x00path\x00"),
		[]byte(":100644 100644 0 0 R100\x00onlyone\x00"),
		[]byte(":100644 100644 0 0 R100\x00\x00new.go\x00"),
		[]byte(":100644 100644 0 0 R100\x00old.go\x00\x00"),
		[]byte(":100644 100644 0 0 M\x00"),
		[]byte(":100644 100644 0 0 M\x00\x00"),
	} {
		if got := parseDiffTreeRawZ(tc); len(got) != 0 {
			t.Fatalf("expected 0 entries for %q, got %+v", tc, got)
		}
	}
}

func TestDiffTreeRenameParsingAndShardedDiffPairs(t *testing.T) {
	// Unit-test parseDiffTreeRawZ with M, R100, and C095 records.
	raw := []byte(":100644 100644 1111111 2222222 M\x00a.go\x00" +
		":100644 100644 3333333 3333333 R100\x00old/dir/x.go\x00new/dir/x.go\x00" +
		":100644 100644 4444444 5555555 C095\x00src.go\x00dst.go\x00")
	got := parseDiffTreeRawZ(raw)
	if len(got) != 3 {
		t.Fatalf("expected 3 entries (M, R100, C095), got %d: %+v", len(got), got)
	}
	if got[1].status != changeset.StatusRenamed || got[1].oldPath != "old/dir/x.go" || got[1].path != "new/dir/x.go" {
		t.Fatalf("rename entry misparsed: %+v", got[1])
	}
	wantRenameRaw := ":100644 100644 3333333 3333333 R100\x00old/dir/x.go\x00new/dir/x.go\x00"
	if string(got[1].rawBytes) != wantRenameRaw {
		t.Fatalf("rename rawBytes = %q, want %q", got[1].rawBytes, wantRenameRaw)
	}
	if got[2].oldPath != "src.go" || got[2].path != "dst.go" {
		t.Fatalf("copy entry misparsed: %+v", got[2])
	}

	// Malformed rename/copy record with empty oldPath must be skipped.
	bad := []byte(":100644 100644 3333333 3333333 R100\x00\x00new/only.go\x00")
	if gotBad := parseDiffTreeRawZ(bad); len(gotBad) != 0 {
		t.Fatalf("expected malformed rename with empty oldPath to be skipped, got %+v", gotBad)
	}

	if !gitSupportsDiffPairs() {
		t.Skip("git diff-pairs not supported")
	}

	// Build a >64-file repo with both modifications and renames; verify sharded diff-pairs matches git show -M exactly.
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com",
			"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	for i := 0; i < 80; i++ {
		p := filepath.Join(repo, fmt.Sprintf("f_%02d.go", i))
		content := fmt.Sprintf("package p\nfunc F%02d() int {\n\tx := %d\n\treturn x\n}\n", i, i)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-qm", "init 80")

	// Modify 40 files and rename 40 files.
	for i := 0; i < 40; i++ {
		p := filepath.Join(repo, fmt.Sprintf("f_%02d.go", i))
		content := fmt.Sprintf("package p\nfunc F%02d() int {\n\tx := %d\n\treturn x + 1\n}\n", i, i)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := 40; i < 80; i++ {
		oldP := filepath.Join(repo, fmt.Sprintf("f_%02d.go", i))
		newP := filepath.Join(repo, fmt.Sprintf("renamed_%02d.go", i))
		if err := os.Rename(oldP, newP); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-A")
	run("commit", "-qm", "mod40 rename40")

	ctx := context.Background()
	opts := changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}
	rawTree, err := runGit(ctx, repo, "diff-tree", "--root", "-m", "--no-commit-id", "--first-parent", "-r", "--raw", "-M", "-z", "--end-of-options", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	treeEntries := parseDiffTreeRawZ(rawTree)
	if len(treeEntries) != 80 {
		t.Fatalf("expected 80 diff-tree entries, got %d", len(treeEntries))
	}
	shardedRaw, err := runDiffPairsSharded(ctx, opts, treeEntries, 4)
	if err != nil {
		t.Fatalf("runDiffPairsSharded: %v", err)
	}
	// Shared byte budget must cap combined output across shards and return errPatchTooLarge.
	if _, berr := runDiffPairsShardedWithLimit(ctx, opts, treeEntries, 4, len(shardedRaw)/2); !errors.Is(berr, errPatchTooLarge) {
		t.Fatalf("expected errPatchTooLarge when combined output exceeds shared limit, got %v", berr)
	}
	// Single-worker and below-threshold paths produce identical bytes.
	singleRaw, err := runDiffPairsShardedWithLimit(ctx, opts, treeEntries, 1, maxSinglePassCommitPatchBytes)
	if err != nil || !bytes.Equal(singleRaw, shardedRaw) {
		t.Fatalf("maxWorkers=1 mismatch: err=%v len=%d want=%d", err, len(singleRaw), len(shardedRaw))
	}
	smallRaw, err := runDiffPairsShardedWithLimit(ctx, opts, treeEntries[:8], 4, maxSinglePassCommitPatchBytes)
	if err != nil || len(smallRaw) == 0 {
		t.Fatalf("below-threshold runDiffPairsShardedWithLimit failed: err=%v len=%d", err, len(smallRaw))
	}
	// Two-pass loader with preloadMax=0 and preloadMax=5.
	tpEntries, tpDiffs, err := loadCommitTwoPass(ctx, opts, 0)
	if err != nil || len(tpEntries) != 80 || tpDiffs != nil {
		t.Fatalf("loadCommitTwoPass(0): entries=%d diffs=%v err=%v", len(tpEntries), tpDiffs, err)
	}
	tpEntries2, tpDiffs2, err := loadCommitTwoPass(ctx, opts, 5)
	if err != nil || len(tpEntries2) != 80 || len(tpDiffs2) != 5 {
		t.Fatalf("loadCommitTwoPass(5): entries=%d diffs=%d err=%v", len(tpEntries2), len(tpDiffs2), err)
	}
	// Canceled context must return context.Canceled promptly without falling back to git show.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, _, cerr := LoadCommitFastFirst(cctx, opts, 12); !errors.Is(cerr, context.Canceled) {
		t.Fatalf("expected context.Canceled from LoadCommitFastFirst on canceled ctx, got %v", cerr)
	}
	showRaw, err := runGit(ctx, repo, buildGitDiffCommand(opts, "--patch", "-U3")...)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(shardedRaw, showRaw) {
		t.Fatalf("sharded diff-pairs output differs from git show -M (got %d bytes, want %d bytes)", len(shardedRaw), len(showRaw))
	}

	// Verify LoadCommitFastFirst matches LoadCommitIndexAndDiffs on this 80-file commit.
	ffEntries, ffDiffs, _, err := LoadCommitFastFirst(ctx, opts, 12)
	if err != nil {
		t.Fatalf("LoadCommitFastFirst: %v", err)
	}
	spEntries, spDiffs, err := LoadCommitIndexAndDiffs(ctx, opts, 12)
	if err != nil {
		t.Fatalf("LoadCommitIndexAndDiffs: %v", err)
	}
	if len(ffEntries) != len(spEntries) || len(ffDiffs) != len(spDiffs) {
		t.Fatalf("count mismatch: ff=%d/%d sp=%d/%d", len(ffEntries), len(ffDiffs), len(spEntries), len(spDiffs))
	}
	for i := range spEntries {
		if ffEntries[i] != spEntries[i] {
			t.Fatalf("entry[%d] mismatch:\nff=%+v\nsp=%+v", i, ffEntries[i], spEntries[i])
		}
	}
}

func TestLoadCommitFastFirstDeferralAndRename(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com",
			"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	if err := os.WriteFile(filepath.Join(repo, "small.go"), []byte("package p\nvar A = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "old_name.go"), []byte("package p\nvar B = 1\nfunc Keep() int { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// >1 MiB text file so LoadCommitFastFirst defers it via fastFirstBlobThreshold.
	bigBase := bytes.Repeat([]byte("line of data for huge file\n"), 42000)
	if err := os.WriteFile(filepath.Join(repo, "huge.txt"), bigBase, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "base")

	if err := os.WriteFile(filepath.Join(repo, "small.go"), []byte("package p\nvar A = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, "old_name.go"), filepath.Join(repo, "new_name.go")); err != nil {
		t.Fatal(err)
	}
	bigMod := append(bytes.Clone(bigBase), []byte("appended line\n")...)
	if err := os.WriteFile(filepath.Join(repo, "huge.txt"), bigMod, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-qm", "mixed fast+big+rename")

	t.Cleanup(CloseCatFileCaches)
	ctx := context.Background()
	opts := changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}
	entries, diffs, plan, err := LoadCommitFastFirst(ctx, opts, 12)
	if err != nil {
		t.Fatalf("LoadCommitFastFirst: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(entries), entries)
	}
	if plan == nil || len(plan.Indices) != 1 {
		t.Fatalf("expected 1 deferred huge file, got %+v", plan)
	}
	// Normal file must be loaded immediately; huge file deferred.
	hugeIdx := plan.Indices[0]
	if diffs[hugeIdx].Loaded {
		t.Fatalf("expected huge file at idx %d to be deferred (Loaded=false)", hugeIdx)
	}
	// LoadDeferredCommitDiffs must hydrate the deferred huge file cleanly.
	defDiffs := LoadDeferredCommitDiffs(ctx, opts, entries, plan, false)
	if len(defDiffs) != 1 || !defDiffs[0].Loaded || len(defDiffs[0].Hunks) == 0 {
		t.Fatalf("expected hydrated deferred diff, got %+v", defDiffs)
	}
	// Verify rename entry preserved its OldPath.
	var sawRename bool
	for _, e := range entries {
		if e.Path == "new_name.go" {
			sawRename = e.Status == changeset.StatusRenamed && e.OldPath == "old_name.go"
		}
	}
	if !sawRename {
		t.Fatalf("expected rename entry old_name.go -> new_name.go, got %+v", entries)
	}

	// Non-SourceShow, bad ref, and empty-target fallback paths.
	wtEntries, _, wtPlan, err := LoadCommitFastFirst(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree}, 12)
	if err != nil || wtPlan != nil || len(wtEntries) != 0 {
		t.Fatalf("unexpected working-tree LoadCommitFastFirst: entries=%d plan=%v err=%v", len(wtEntries), wtPlan, err)
	}
	if _, _, _, err := LoadCommitFastFirst(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "--bad"}, 12); err == nil {
		t.Fatal("expected error for invalid ref")
	}
	if e, _, _, err := LoadCommitFastFirst(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: ""}, 0); err != nil || len(e) != 3 {
		t.Fatalf("expected empty target to default to HEAD with 3 entries, got len=%d err=%v", len(e), err)
	}
}

func TestBatchCommandPipelineAndStructuralZeroFork(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com",
			"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	a1 := "package p\nfunc A() int { return 1 }\n"
	a2 := "package p\nfunc A() int { return 2 }\n"
	b1 := "package p\nfunc B() int { return 10 }\n"
	b2 := "package p\nfunc B() int { return 20 }\n"
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte(a1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte(b1), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "v1")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte(a2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte(b2), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "v2")

	t.Cleanup(CloseCatFileCaches)
	CloseCatFileCaches()

	ctx := context.Background()
	specs := []string{"HEAD^:a.go", "HEAD:a.go", "HEAD^:b.go", "HEAD:b.go", "HEAD:missing.go", "HEAD", "HEAD:a.go\nHEAD:b.go"}
	blobs := readBlobsBounded(ctx, repo, specs, 1024)
	if string(blobs["HEAD^:a.go"]) != a1 || string(blobs["HEAD:a.go"]) != a2 || string(blobs["HEAD^:b.go"]) != b1 || string(blobs["HEAD:b.go"]) != b2 {
		t.Fatalf("readBlobsBounded returned wrong contents: %+v", blobs)
	}
	if _, ok := blobs["HEAD:missing.go"]; ok {
		t.Fatal("expected missing blob omitted")
	}
	if _, ok := blobs["HEAD"]; ok {
		t.Fatal("expected non-blob commit omitted")
	}
	if _, ok := blobs["HEAD:a.go\nHEAD:b.go"]; ok {
		t.Fatal("expected newline-injected spec omitted")
	}
	// Oversized blobs must be skipped without desyncing the --batch-command stream.
	tiny := readBlobsBounded(ctx, repo, []string{"HEAD:a.go"}, 4)
	if len(tiny) != 0 {
		t.Fatalf("expected oversized blob skipped, got %+v", tiny)
	}
	after := readBlobsBounded(ctx, repo, []string{"HEAD:b.go"}, 1024)
	if string(after["HEAD:b.go"]) != b2 {
		t.Fatalf("batch-command stream desynced after oversized reject: %+v", after)
	}
	// Verify persistent batch-command worker stayed open and reused.
	if gitSupportsBatchCommand() {
		rc := getRepoCatFiles(repo)
		rc.cmd.mu.Lock()
		started := rc.cmd.cmd != nil
		rc.cmd.mu.Unlock()
		if !started {
			t.Fatal("expected persistent --batch-command worker to be started")
		}
	}

	// Verify splitShowStatAndPatch handles stat+patch, stat-only, patch-only, and empty.
	stat, patch := splitShowStatAndPatch([]byte(" a.go | 2 +-\n 1 file changed, 1 insertion(+), 1 deletion(-)\n\ndiff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n"))
	if !strings.Contains(string(stat), "1 file changed") || !strings.HasPrefix(string(patch), "diff --git a/a.go b/a.go") {
		t.Fatalf("splitShowStatAndPatch failed: stat=%q patch=%q", stat, patch)
	}
	sOnly, pOnly := splitShowStatAndPatch([]byte("stat only\n"))
	if string(sOnly) != "stat only" || len(pOnly) != 0 {
		t.Fatalf("stat-only split failed: stat=%q patch=%q", sOnly, pOnly)
	}
	sEmpty, pStart := splitShowStatAndPatch([]byte("diff --git a/x b/x\n"))
	if len(sEmpty) != 0 || string(pStart) != "diff --git a/x b/x\n" {
		t.Fatalf("patch-only split failed: stat=%q patch=%q", sEmpty, pStart)
	}

	// Verify structural diff & patch analyzer use persistent batch-command cleanly.
	patchOut, err := runGit(ctx, repo, "show", "--first-parent", "--format=", "--patch", "-M", "-U3", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	rep := analyzeStructuralFromPatchOpts(ctx, repo, "HEAD", patchOut, false)
	if len(rep.Symbols) < 2 {
		t.Fatalf("expected structural symbol changes for A and B, got %+v", rep.Symbols)
	}
	fd, ok := LoadFileStructuralDiff(ctx, changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}, changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified})
	if !ok || len(fd.Hunks) == 0 {
		t.Fatalf("LoadFileStructuralDiff failed: ok=%v fd=%+v", ok, fd)
	}
	// Verify BuildAgentReviewPack still emits both stat summary and patch.
	pack, _, err := BuildAgentReviewPack(ctx, repo, "HEAD", nil, nil, nil)
	if err != nil || !strings.Contains(pack, "2 insertions(+)") || !strings.Contains(pack, "diff --git a/a.go b/a.go") {
		t.Fatalf("BuildAgentReviewPack missing stat or patch: err=%v\n%s", err, pack)
	}

	// Multi-chunk (>maxCatFileBatchSpecs) readBlobsBounded and >32-file analyzeStructuralFromPatchOpts.
	const manyFiles = 75
	for i := 0; i < manyFiles; i++ {
		p := filepath.Join(repo, fmt.Sprintf("m_%02d.go", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("package p\nfunc M%02d() int { return 1 }\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-qm", "many v1")
	manySpecs := make([]string, 0, manyFiles*2)
	for i := 0; i < manyFiles; i++ {
		name := fmt.Sprintf("m_%02d.go", i)
		p := filepath.Join(repo, name)
		if err := os.WriteFile(p, []byte(fmt.Sprintf("package p\nfunc M%02d() int { return 2 }\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		manySpecs = append(manySpecs, "HEAD^:"+name, "HEAD:"+name)
	}
	run("add", ".")
	run("commit", "-qm", "many v2")
	manyBlobs := readBlobsBounded(ctx, repo, manySpecs, 1024)
	if len(manyBlobs) != manyFiles*2 {
		t.Fatalf("expected %d blobs across multiple batches, got %d", manyFiles*2, len(manyBlobs))
	}
	manyPatch, err := runGit(ctx, repo, "show", "--first-parent", "--format=", "--patch", "-M", "-U3", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	manyRep := analyzeStructuralFromPatchOpts(ctx, repo, "HEAD", manyPatch, false)
	if len(manyRep.Symbols) != manyFiles {
		t.Fatalf("expected %d symbol changes across chunked structural batches, got %d", manyFiles, len(manyRep.Symbols))
	}
}
