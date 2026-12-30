package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestLoadIndexAndLazyFileDiff(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\nvar x = 1\n"), 0o644)
	run("add", "a.go")
	run("commit", "-qm", "init")
	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\nvar x = 2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "u.txt"), []byte("untracked\nline2\n"), 0o644)

	ctx := context.Background()
	root, err := FindRepoRoot(ctx, repo)
	if err != nil || root == "" {
		t.Fatalf("FindRepoRoot: %s err=%v", root, err)
	}
	entries, err := LoadIndex(ctx, changeset.Options{RepoDir: root, Source: changeset.SourceWorkingTree})
	if err != nil || len(entries) != 2 {
		t.Fatalf("LoadIndex: %+v err=%v", entries, err)
	}
	fd := LoadFileDiff(ctx, changeset.Options{RepoDir: root, Source: changeset.SourceWorkingTree}, entries[0])
	if !fd.Loaded || len(fd.Hunks) != 1 || fd.Entry.Added != 1 || fd.Entry.Deleted != 1 {
		t.Fatalf("unexpected diff: %+v", fd)
	}
	untracked := LoadFileDiff(ctx, changeset.Options{RepoDir: root, Source: changeset.SourceWorkingTree}, entries[1])
	if !untracked.Loaded || untracked.Entry.Added != 2 {
		t.Fatalf("unexpected untracked diff: %+v", untracked)
	}

	partial, err := RefreshEntriesStats(ctx, changeset.Options{RepoDir: root, Source: changeset.SourceWorkingTree}, []string{"a.go"})
	if err != nil || partial["a.go"].RawIdentity != entries[0].RawIdentity {
		t.Errorf("full vs partial index identity: %q vs %q: %v", entries[0].RawIdentity, partial["a.go"].RawIdentity, err)
	}
	// Exclude untracked returns only tracked modification.
	tracked, err := LoadIndex(ctx, changeset.Options{RepoDir: root, Source: changeset.SourceWorkingTree, ExcludeUntracked: true})
	if err != nil || len(tracked) != 1 {
		t.Fatalf("expected 1 tracked entry, got %+v err=%v", tracked, err)
	}
}

func TestLoadFileDiffBatchWithMnemonicPrefix(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	run("config", "diff.mnemonicPrefix", "true")
	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("# old\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "notes.md"), []byte("line 1\n"), 0o644)
	run("add", "README.md", "notes.md")
	run("commit", "-qm", "init")
	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("# new\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "notes.md"), []byte("line 1\nline 2\n"), 0o644)

	ctx := context.Background()
	opts := changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree, ExcludeUntracked: true}
	entries, err := LoadIndex(ctx, opts)
	if err != nil || len(entries) != 2 {
		t.Fatalf("LoadIndex: %+v err=%v", entries, err)
	}
	diffs := LoadFileDiffBatch(ctx, opts, entries)
	for i, d := range diffs {
		if !d.Loaded || len(d.Hunks) == 0 {
			t.Fatalf("expected non-empty batched diff for %s with diff.mnemonicPrefix=true, got %+v", entries[i].Path, d)
		}
	}
}

func TestUntrackedSymlinkConfinementBracketPathsStashAndRenameCollision(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-qb", "main")
	bracketDir := filepath.Join(repo, "app", "users", "[id]")
	_ = os.MkdirAll(bracketDir, 0o755)
	bracketFile := filepath.Join(bracketDir, "page.tsx")
	_ = os.WriteFile(bracketFile, []byte("export default function P() { return 1 }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "handler.go"), []byte("package p\nfunc Old1() {}\nfunc Old2() {}\nfunc Old3() {}\n"), 0o644)
	run("add", ".")
	run("commit", "-qm", "init")

	// 1. Untracked symlink escaping repoDir must NOT leak host file content.
	outside := filepath.Join(t.TempDir(), "id_rsa")
	_ = os.WriteFile(outside, []byte("PRIVATE_KEY_MATERIAL\n"), 0o600)
	_ = os.Symlink(outside, filepath.Join(repo, "leak.txt"))
	symDiff := LoadFileDiff(context.Background(), changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree}, changeset.FileEntry{
		Path:      "leak.txt",
		Status:    changeset.StatusUntracked,
		Untracked: true,
	})
	for _, hk := range symDiff.Hunks {
		for _, ln := range hk.Lines {
			if ln.Text == "PRIVATE_KEY_MATERIAL" {
				t.Fatalf("LoadFileDiff dereferenced untracked symlink and leaked host file content!")
			}
		}
	}
	_ = os.Remove(filepath.Join(repo, "leak.txt"))

	// 2. Bracket path [id]/page.tsx must load diff and blame cleanly via --literal-pathspecs.
	_ = os.WriteFile(bracketFile, []byte("export default function P() { return 2 }\n"), 0o644)
	entries, err := LoadIndex(context.Background(), changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree, ExcludeUntracked: true})
	if err != nil || len(entries) != 1 {
		t.Fatalf("LoadIndex bracket path: %+v err=%v", entries, err)
	}
	bfd := LoadFileDiff(context.Background(), changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree}, entries[0])
	if len(bfd.Hunks) == 0 {
		t.Fatalf("LoadFileDiff failed on bracket path %q: %+v", entries[0].Path, bfd)
	}
	if blameMap, err := LoadFileBlame(context.Background(), repo, entries[0].Path); err != nil || len(blameMap) == 0 {
		t.Fatalf("LoadFileBlame failed on bracket path %q: map=%+v err=%v", entries[0].Path, blameMap, err)
	}

	// 3. Stash show must load file diffs without 'Too many revisions specified'.
	run("stash", "push", "-qm", "wip bracket")
	stashOpts := changeset.Options{RepoDir: repo, Source: changeset.SourceStash, Target: "stash@{0}"}
	sEntries, err := LoadIndex(context.Background(), stashOpts)
	if err != nil || len(sEntries) != 1 {
		t.Fatalf("LoadIndex stash: %+v err=%v", sEntries, err)
	}
	sfd := LoadFileDiff(context.Background(), stashOpts, sEntries[0])
	if sfd.LoadErr != nil || len(sfd.Hunks) == 0 {
		t.Fatalf("LoadFileDiff stash failed: err=%v hunks=%d", sfd.LoadErr, len(sfd.Hunks))
	}

	// 4. Rename handler.go -> legacy_handler.go + new handler.go must not merge both files' hunks.
	run("mv", "handler.go", "legacy_handler.go")
	_ = os.WriteFile(filepath.Join(repo, "handler.go"), []byte("package p\nfunc BrandNew() {}\n"), 0o644)
	run("add", "handler.go", "legacy_handler.go")
	stEntries, err := LoadIndex(context.Background(), changeset.Options{RepoDir: repo, Source: changeset.SourceStaged})
	if err != nil || len(stEntries) != 2 {
		t.Fatalf("LoadIndex staged rename+new: %+v err=%v", stEntries, err)
	}
	for _, se := range stEntries {
		if se.Path == "legacy_handler.go" {
			rfd := LoadFileDiff(context.Background(), changeset.Options{RepoDir: repo, Source: changeset.SourceStaged}, se)
			for _, hk := range rfd.Hunks {
				for _, ln := range hk.Lines {
					if ln.Text == "func BrandNew() {}" {
						t.Fatalf("LoadFileDiff merged replacement handler.go hunk into renamed legacy_handler.go!")
					}
				}
			}
		}
	}
}

func TestFilesRelativeToReviewDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, file := range []string{"before.go", "after.go"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("package x\nvar V = \""+file+"\"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	opts := changeset.Options{RepoDir: dir, Source: changeset.SourceFiles, From: "before.go", To: "after.go"}
	entries, err := LoadIndex(t.Context(), opts)
	if err != nil || len(entries) != 1 {
		t.Fatal(err, entries)
	}
	if fd, ok := LoadFileStructuralDiff(t.Context(), opts, entries[0]); !ok || len(fd.Hunks) == 0 {
		t.Fatal("missing structural file comparison")
	}
	for _, read := range []func(context.Context, changeset.Options, string, int64) ([]byte, error){ReadOldSideFile, ReadNewSideFile} {
		if b, err := read(t.Context(), opts, entries[0].Path, 1024); err != nil || len(b) == 0 {
			t.Fatal(err)
		}
	}
}
