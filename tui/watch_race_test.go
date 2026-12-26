package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/watch"
	"github.com/gdamore/tcell/v2"
)

func TestScheduleWatchIndexRefreshNoRaceWithUIThreadMutations(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	repo := t.TempDir()
	gitEnv := append(os.Environ(),
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=a@b",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=a@b",
	)
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = gitEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-qb", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package p\nvar A = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.go")
	runGit("commit", "-qm", "init")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package p\nvar A = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "new_untracked.go"), []byte("package p\nvar U = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 30)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := New(changeset.Options{
		Source:  changeset.SourceWorkingTree,
		RepoDir: repo,
	})
	app.screen = sim
	app.width, app.height = 120, 30
	app.runCtx = ctx

	entries := []changeset.FileEntry{{Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}}
	app.applyEntries(entries)

	// Trigger both FullRefresh and unmatched-path probe goroutines while mutating UI-owned
	// generation and opts fields on the UI thread (reproducing the CI race in commits_test.go).
	for iter := 0; iter < 15; iter++ {
		app.onWatchEvent(ctx, watch.Event{FullRefresh: true})
		app.onWatchEvent(ctx, watch.Event{Paths: []string{"new_untracked.go"}})
		app.applyEntries(entries)
		app.onIndexRefreshed(entries)
		app.setMode(changeset.ModeSplit)
		app.toggleIgnoreComments()
		saved := app.captureReviewState()
		app.restoreReviewState(saved)
	}

	cancel()
	app.wg.Wait()
}
