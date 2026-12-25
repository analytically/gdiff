package watch

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestClassifyPathAndEventBatch(t *testing.T) {
	repo := filepath.Join(string(filepath.Separator), "tmp", "repo")
	gitDir := filepath.Join(repo, ".git")
	extGitDir := filepath.Join(string(filepath.Separator), "tmp", "common", ".git", "worktrees", "wt1")

	tests := []struct {
		name     string
		repo     string
		gitDir   string
		path     string
		wantRel  string
		wantFull bool
		wantOK   bool
	}{
		{name: "working tree file", repo: repo, gitDir: gitDir, path: filepath.Join(repo, "pkg", "a.go"), wantRel: "pkg/a.go", wantOK: true},
		{name: "git HEAD triggers full", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "HEAD"), wantFull: true, wantOK: true},
		{name: "git index triggers full", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "index"), wantFull: true, wantOK: true},
		{name: "git packed-refs triggers full", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "packed-refs"), wantFull: true, wantOK: true},
		{name: "slashed branch ref triggers full", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "refs", "heads", "feat", "x"), wantFull: true, wantOK: true},
		{name: "git lockfile ignored", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "index.lock"), wantOK: false},
		{name: "git object noise ignored", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "objects", "ab", "1234"), wantOK: false},
		{name: "git gdiff internal state ignored", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "gdiff", "reviews.json"), wantOK: false},
		{name: "git REBASE_HEAD triggers full", repo: repo, gitDir: gitDir, path: filepath.Join(gitDir, "REBASE_HEAD"), wantFull: true, wantOK: true},
		{name: "DS_Store ignored", repo: repo, gitDir: gitDir, path: filepath.Join(repo, "pkg", ".DS_Store"), wantOK: false},
		{name: "linked worktree external gitDir HEAD", repo: repo, gitDir: extGitDir, path: filepath.Join(extGitDir, "HEAD"), wantFull: true, wantOK: true},
		{name: "repo root itself ignored", repo: repo, gitDir: gitDir, path: repo, wantOK: false},
		{name: "path outside repo ignored", repo: repo, gitDir: gitDir, path: filepath.Join(string(filepath.Separator), "tmp", "other", "x.go"), wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rel, full, ok := classifyPath(test.repo, test.gitDir, test.path)
			if rel != test.wantRel || full != test.wantFull || ok != test.wantOK {
				t.Fatalf("classifyPath(%q) = (rel=%q, full=%v, ok=%v), want (%q, %v, %v)",
					test.path, rel, full, ok, test.wantRel, test.wantFull, test.wantOK)
			}
		})
	}

	if needsSeparateGitWatch(repo, gitDir) {
		t.Fatalf("expected nested .git not to require a separate watch root")
	}
	if !needsSeparateGitWatch(repo, extGitDir) {
		t.Fatalf("expected linked worktree external gitDir to require a separate watch root")
	}

	var b eventBatch
	for i := range maxIncrementalPaths + 1 {
		b.addPath(fmt.Sprintf("f_%d.go", i))
	}
	ev := b.flush()
	if !ev.FullRefresh || len(ev.Paths) != 0 {
		t.Fatalf("expected >%d paths to coalesce into FullRefresh, got %+v", maxIncrementalPaths, ev)
	}
	if !b.empty() {
		t.Fatalf("expected batch empty after flush")
	}
	b.addPath("a.go")
	b.markFull()
	if ev := b.flush(); !ev.FullRefresh || len(ev.Paths) != 0 {
		t.Fatalf("expected markFull to force FullRefresh, got %+v", ev)
	}
}
