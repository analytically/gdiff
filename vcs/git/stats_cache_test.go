package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitStatsCacheAndFastLoad(t *testing.T) {
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	t.Setenv("HOME", cacheHome)
	t.Setenv("LocalAppData", cacheHome)

	repo := t.TempDir()
	if rel, err := filepath.Rel(cacheHome, commitStatsCachePath(repo)); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("commit stats test must use a private cache")
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\n2\n3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "initial")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\ntwo\n3\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "second")

	ctx := context.Background()

	// Cold cache: LoadRecentCommitsFast returns both commits immediately with missingStats populated.
	commits, missing, err := LoadRecentCommitsFast(ctx, repo, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || len(missing) != 2 {
		t.Fatalf("expected 2 commits and 2 missing stats on cold cache, got %d/%d", len(commits), len(missing))
	}

	// Non-hex arguments are safely ignored by LoadCommitStatsBatch.
	batch, err := LoadCommitStatsBatch(ctx, repo, append(missing, "--exec=evil"))
	if err != nil {
		t.Fatal(err)
	}
	if len(batch) != 2 {
		t.Fatalf("expected 2 batch stats, got %+v", batch)
	}
	headStats := batch[commits[0].Hash]
	if headStats != [2]int{2, 1} {
		t.Fatalf("expected HEAD stats [2,1], got %v", headStats)
	}

	// Persist atomically and verify 0600 perms and no stray temp files.
	if err := SaveCommitStatsCache(repo, batch); err != nil {
		t.Fatal(err)
	}
	cp := commitStatsCachePath(repo)
	fi, err := os.Stat(cp)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 cache file, err=%v mode=%v", err, fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(cp))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".stats-") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}

	// Warm cache: zero missing stats and exact +2/-1 hydrated immediately.
	warm, warmMissing, err := LoadRecentCommitsFast(ctx, repo, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(warmMissing) != 0 {
		t.Fatalf("expected 0 missing stats on warm cache, got %v", warmMissing)
	}
	if warm[0].Added != 2 || warm[0].Deleted != 1 {
		t.Fatalf("expected hydrated HEAD +2/-1, got +%d/-%d", warm[0].Added, warm[0].Deleted)
	}

	// Corrupt cache is ignored gracefully.
	if err := os.WriteFile(cp, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadCommitStatsCache(repo); got != nil {
		t.Fatalf("expected nil on corrupt cache, got %+v", got)
	}
}
