package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
)

func TestIgnoreWhitespaceExcludesSpaceOnlyDiffs(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Dev",
			"GIT_AUTHOR_EMAIL=dev@example.com",
			"GIT_COMMITTER_NAME=Dev",
			"GIT_COMMITTER_EMAIL=dev@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "ws.go"), []byte("package p\nfunc f() { return }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "ws.go")
	run("commit", "-m", "init")

	// Whitespace-only edit.
	if err := os.WriteFile(filepath.Join(dir, "ws.go"), []byte("package p\nfunc  f()   {   return   }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	withWS, err := LoadIndex(ctx, changeset.Options{Source: changeset.SourceWorkingTree, RepoDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(withWS) != 1 {
		t.Fatalf("expected 1 modified file with whitespace shown, got %d", len(withWS))
	}
	noWS, err := LoadIndex(ctx, changeset.Options{Source: changeset.SourceWorkingTree, RepoDir: dir, IgnoreWhitespace: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(noWS) != 0 {
		t.Fatalf("expected 0 modified files with IgnoreWhitespace=true, got %+v", noWS)
	}
}
