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

func initExtraGitRepo(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Alice",
			"GIT_AUTHOR_EMAIL=alice@example.com",
			"GIT_COMMITTER_NAME=Alice",
			"GIT_COMMITTER_EMAIL=alice@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	return dir, run
}

func TestGitDirMergeBaseCommitsAndStructuralPaths(t *testing.T) {
	ctx := context.Background()
	repo, run := initExtraGitRepo(t)

	// GitDir resolves .git inside repo.
	gd, err := GitDir(ctx, repo)
	if err != nil || filepath.Base(gd) != ".git" {
		t.Fatalf("GitDir = %q err=%v", gd, err)
	}

	// Base commit with a Go file and a binary file.
	goFile := filepath.Join(repo, "calc.go")
	binFile := filepath.Join(repo, "blob.bin")
	if err := os.WriteFile(goFile, []byte("package calc\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binFile, []byte{0x00, 0x01, 0x02, 0x03}, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "initial commit")
	baseHash := run("rev-parse", "HEAD")

	// Branch commit modifies calc.go and blob.bin.
	run("checkout", "-b", "feat")
	if err := os.WriteFile(goFile, []byte("package calc\n\nfunc Add(a, b int) int {\n\treturn a + b + 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binFile, []byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05}, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "feat: adjust calc and bin")

	// ResolveMergeBase resolves main vs feat to baseHash.
	mb, err := ResolveMergeBase(ctx, repo, "main", "feat")
	if err != nil || mb != baseHash {
		t.Fatalf("ResolveMergeBase = %q, want %q (err=%v)", mb, baseHash, err)
	}

	// LoadRecentCommits returns both commits with formatted day.
	commits, err := LoadRecentCommits(ctx, repo, 10)
	if err != nil || len(commits) != 2 || commits[0].Day == "" {
		t.Fatalf("LoadRecentCommits: len=%d err=%v", len(commits), err)
	}
	if got := formatCommitDay("2026-01-15"); got != "Jan 15, 2026" {
		t.Fatalf("formatCommitDay = %q", got)
	}
	if got := formatCommitDay("bad-date"); got != "bad-date" {
		t.Fatalf("formatCommitDay invalid = %q", got)
	}

	// LoadIndex + LoadFileDiff for range populates binary old/new sizes on FileDiff.
	rangeOpts := changeset.Options{RepoDir: repo, Source: changeset.SourceRange, From: "main", To: "feat"}
	entries, err := LoadIndex(ctx, rangeOpts)
	if err != nil || len(entries) != 2 {
		t.Fatalf("LoadIndex range: len=%d err=%v", len(entries), err)
	}
	var sawBin bool
	for _, e := range entries {
		if e.Path == "blob.bin" {
			sawBin = true
			bfd := LoadFileDiff(ctx, rangeOpts, e)
			if !bfd.Binary || bfd.OldSize != 4 || bfd.NewSize != 6 {
				t.Fatalf("unexpected binary sizes: %+v", bfd)
			}
		}
	}
	if !sawBin {
		t.Fatal("expected blob.bin in range index")
	}

	// ReadOldSideFile / ReadNewSideFile and LoadFileStructuralDiff across sources.
	calcEntry := changeset.FileEntry{Path: "calc.go", Status: changeset.StatusModified}
	showOpts := changeset.Options{RepoDir: repo, Source: changeset.SourceShow, Target: "HEAD"}
	oldSrc, err := ReadOldSideFile(ctx, showOpts, calcEntry.Path, 1<<20)
	if err != nil || !strings.Contains(string(oldSrc), "return a + b\n") {
		t.Fatalf("ReadOldSideFile show failed: %q err=%v", oldSrc, err)
	}
	newSrc, err := ReadNewSideFile(ctx, showOpts, calcEntry.Path, 1<<20)
	if err != nil || !strings.Contains(string(newSrc), "return a + b + 1") {
		t.Fatalf("ReadNewSideFile show failed: %q err=%v", newSrc, err)
	}
	if fd, ok := LoadFileStructuralDiff(ctx, showOpts, calcEntry); !ok || !fd.Loaded {
		t.Fatalf("LoadFileStructuralDiff(SourceShow) failed: ok=%v fd=%+v", ok, fd)
	}
	if fd, ok := LoadFileStructuralDiff(ctx, rangeOpts, calcEntry); !ok || !fd.Loaded {
		t.Fatalf("LoadFileStructuralDiff(SourceRange) failed: ok=%v fd=%+v", ok, fd)
	}

	// Working tree edit + RefreshEntriesStats + LoadFileStructuralDiff(SourceWorkingTree).
	if err := os.WriteFile(goFile, []byte("package calc\n\nfunc Add(a, b int) int {\n\treturn a + b + 2\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtOpts := changeset.Options{RepoDir: repo, Source: changeset.SourceWorkingTree}
	refreshed, err := RefreshEntriesStats(ctx, wtOpts, []string{"calc.go"})
	if err != nil {
		t.Fatalf("RefreshEntriesStats: %v", err)
	}
	wtEntry, ok := refreshed["calc.go"]
	if !ok || wtEntry.Added == 0 {
		t.Fatalf("expected updated Added count, got %+v", refreshed)
	}
	if fd, ok := LoadFileStructuralDiff(ctx, wtOpts, wtEntry); !ok || !fd.Loaded {
		t.Fatalf("LoadFileStructuralDiff(SourceWorkingTree) failed: ok=%v", ok)
	}

	// SourceFiles index & structural diff.
	left := filepath.Join(t.TempDir(), "left.go")
	right := filepath.Join(t.TempDir(), "right.go")
	if err := os.WriteFile(left, []byte("package p\nfunc F() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(right, []byte("package p\nfunc F() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileOpts := changeset.Options{Source: changeset.SourceFiles, From: left, To: right}
	fEntries, err := LoadIndex(ctx, fileOpts)
	if err != nil || len(fEntries) != 1 || fEntries[0].Added != 1 || fEntries[0].Deleted != 1 {
		t.Fatalf("loadFilesIndex: entries=%+v err=%v", fEntries, err)
	}
	if fd, ok := LoadFileStructuralDiff(ctx, fileOpts, fEntries[0]); !ok || !fd.Loaded {
		t.Fatalf("LoadFileStructuralDiff(SourceFiles) failed: ok=%v", ok)
	}
}

func TestCompactAgeVariants(t *testing.T) {
	cases := map[int64]string{
		5:               "Now",
		3 * 60:          "3m",
		2 * 3600:        "2h",
		4 * 86400:       "4d",
		60 * 86400:      "2mo",
		400 * 86400:     "1y",
		3 * 365 * 86400: "3y",
	}
	for in, want := range cases {
		if got := CompactAge(in); got != want {
			t.Fatalf("CompactAge(%d) = %q, want %q", in, got, want)
		}
	}
}
