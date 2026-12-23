package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
