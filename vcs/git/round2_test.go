package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestRound2NoExtDiffRegularFilesTimezoneAndUnmerged(t *testing.T) {
	repo := t.TempDir()
	gitRun := func(envExtra []string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=a@b",
			"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=a@b",
		)
		cmd.Env = append(cmd.Env, envExtra...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitRun(nil, "init", "-qb", "main")
	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package p\nfunc Old() {}\n"), 0o644)
	gitRun(nil, "add", "a.go")
	gitRun([]string{
		"GIT_AUTHOR_DATE=2026-05-01T14:00:00+05:00",
		"GIT_COMMITTER_DATE=2026-05-01T14:00:00+05:00",
	}, "commit", "-qm", "init")

	// 1. LoadCommitMeta must not stamp a bogus UTC 'Z' onto +05:00 local wall time 14:00:00.
	meta, err := LoadCommitMeta(context.Background(), repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(meta.Date, "14:00:00Z") {
		t.Fatalf("LoadCommitMeta stamped bogus UTC Z onto +05:00 wall clock: %q", meta.Date)
	}

	// 2. AnalyzeStructural must ignore diff.external in .git/config (pass --no-ext-diff).
	marker := filepath.Join(t.TempDir(), "ext_diff_ran")
	gitRun(nil, "config", "diff.external", "/bin/sh -c 'touch "+marker+"'")
	_ = os.WriteFile(filepath.Join(repo, "a.go"), []byte("package p\nfunc New() {}\n"), 0o644)
	rep, err := AnalyzeStructural(context.Background(), repo, "", nil)
	if err != nil {
		t.Fatalf("AnalyzeStructural error: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("AnalyzeStructural executed untrusted diff.external!")
	}
	if len(rep.Symbols) == 0 {
		t.Fatalf("AnalyzeStructural failed when diff.external was configured")
	}

	// 3. ReadNewSideFile in SourceFiles must reject FIFOs without blocking.
	fifo := filepath.Join(t.TempDir(), "pipe.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err == nil {
		if _, err := ReadNewSideFile(context.Background(), changeset.Options{
			Source: changeset.SourceFiles,
			From:   filepath.Join(repo, "a.go"),
			To:     fifo,
		}, "pipe.fifo", 1024); err == nil {
			t.Fatalf("expected ReadNewSideFile to reject FIFO")
		}
	}

	// 4. parseRawAndNumstatZ must deduplicate unmerged ('U') conflict records.
	rawConflict := []byte(":000000 100644 0000000 0000000 U\x00c.txt\x00:100644 100644 1111111 0000000 M\x00c.txt\x000\t0\tc.txt\x004\t1\tc.txt\x00")
	entries, nums := parseRawAndNumstatZ(rawConflict)
	if len(entries) != 1 || entries[0].Status != changeset.StatusUnmerged {
		t.Fatalf("expected 1 deduplicated StatusUnmerged entry, got %+v", entries)
	}
	if nums["c.txt"].added != 4 || nums["c.txt"].deleted != 1 {
		t.Fatalf("expected merged numstat {4,1}, got %+v", nums["c.txt"])
	}
}
