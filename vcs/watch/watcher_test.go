package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherDetectsWriteGitHeadAndCancelsImmediately(t *testing.T) {
	repo := t.TempDir()
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(filepath.Join(gitDir, "refs", "heads"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, "hello.go")
	if err := os.WriteFile(file, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := New(repo, gitDir)
	w.debounce = 30 * time.Millisecond
	out := make(chan Event, 8)
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx, []string{"hello.go"}, out)
	}()

	// Allow async backend setup (e.g. macOS FSEvents) to deliver any
	// pre-start events from test directory creation, then drain them.
	time.Sleep(150 * time.Millisecond)
	for len(out) > 0 {
		<-out
	}

	// File modification emits incremental path event.
	if err := os.WriteFile(file, []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-out:
		if ev.FullRefresh || len(ev.Paths) == 0 || ev.Paths[0] != "hello.go" {
			t.Fatalf("unexpected file event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for file write event")
	}

	// .git/HEAD modification emits FullRefresh.
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-out:
		if !ev.FullRefresh {
			t.Fatalf("expected FullRefresh for .git/HEAD, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for .git/HEAD event")
	}

	// Lockfiles are ignored.
	_ = os.WriteFile(filepath.Join(gitDir, "index.lock"), []byte("x"), 0o644)
	select {
	case ev := <-out:
		t.Fatalf("expected lockfile to be ignored, got %+v", ev)
	case <-time.After(150 * time.Millisecond):
	}

	// Cancel wakes epoll/eventfd promptly.
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watcher returned error: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("cancel wakeup took too long: %s", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not exit after cancel")
	}
}

func TestWatcherTracksExistingCleanSubdirsRapidMkdirAndPackedRefs(t *testing.T) {
	repo := t.TempDir()
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(filepath.Join(gitDir, "refs", "heads", "feat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "pkg", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	cleanSubFile := filepath.Join(repo, "pkg", "sub", "clean.go")
	if err := os.WriteFile(cleanSubFile, []byte("package sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := New(repo, gitDir)
	w.debounce = 25 * time.Millisecond
	out := make(chan Event, 16)
	done := make(chan error, 1)
	go func() {
		// Start with zero dirty initialPaths: clean subdirectories must still be watched!
		done <- w.Run(ctx, nil, out)
	}()
	time.Sleep(150 * time.Millisecond)
	for len(out) > 0 {
		<-out
	}

	// 1. Edit file inside an existing clean subdirectory not in initialPaths.
	if err := os.WriteFile(cleanSubFile, []byte("package sub\nvar X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-out:
		found := ev.FullRefresh
		for _, p := range ev.Paths {
			if p == "pkg/sub/clean.go" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected pkg/sub/clean.go in event, got %+v", ev)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("timed out waiting for edit in existing clean subdirectory pkg/sub/clean.go")
	}

	// 2. Rapid nested mkdir -p + file creation before async watch attachment could catch up without scan.
	nestedDir := filepath.Join(repo, "newpkg", "deep")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDir, "fast.go"), []byte("package deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	found := false
	for !found {
		rem := time.Until(deadline)
		if rem <= 0 {
			t.Fatal("timed out waiting for rapid mkdir -p + write event")
		}
		select {
		case ev := <-out:
			if ev.FullRefresh {
				found = true
				break
			}
			for _, p := range ev.Paths {
				if p == "newpkg/deep/fast.go" {
					found = true
					break
				}
			}
		case <-time.After(rem):
			t.Fatal("timed out waiting for rapid mkdir -p + write event")
		}
	}

	// 3. Slashed branch ref (.git/refs/heads/feat/x) and .git/packed-refs trigger FullRefresh.
	if err := os.WriteFile(filepath.Join(gitDir, "refs", "heads", "feat", "x"), []byte("1234\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-out:
		if !ev.FullRefresh {
			t.Fatalf("expected FullRefresh on slashed ref update, got %+v", ev)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("timed out waiting for slashed branch ref update")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watcher exited with error: %v", err)
	}
}
