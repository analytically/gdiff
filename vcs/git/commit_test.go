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
}
