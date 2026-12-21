package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherDetectsRecreatedDirAfterRename(t *testing.T) {
	repo := t.TempDir()
	gitDir := filepath.Join(repo, ".git")
	_ = os.MkdirAll(filepath.Join(gitDir, "refs", "heads"), 0o755)
	_ = os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

	fooDir := filepath.Join(repo, "pkg", "foo")
	barDir := filepath.Join(repo, "pkg", "bar")
	if err := os.MkdirAll(fooDir, 0o755); err != nil {
		t.Fatal(err)
	}

	w := New(repo, gitDir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan Event, 16)
	go func() { _ = w.Run(ctx, nil, out) }()
	time.Sleep(80 * time.Millisecond)

	// Rename pkg/foo -> pkg/bar, drain rename event.
	if err := os.Rename(fooDir, barDir); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	for len(out) > 0 {
		<-out
	}

	// Recreate pkg/foo and write pkg/foo/new.go: must still emit a watch event!
	if err := os.MkdirAll(fooDir, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(fooDir, "new.go"), []byte("package foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-out:
	case <-time.After(1500 * time.Millisecond):
		t.Fatalf("watcher missed write in recreated pkg/foo after directory rename")
	}
}
