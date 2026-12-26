package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestToggleIgnoreCommentsInvalidatesStructuralCacheAndPersistsPref(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	repo := t.TempDir()
	gitEnv := append(os.Environ(),
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=a@b",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=a@b",
	)
	runGitCmd := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = gitEnv
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGitCmd("init", "-qb", "main")
	goPath := filepath.Join(repo, "svc.go")
	oldGo := "package svc\n\n// Greet old comment.\nfunc Greet() string {\n\t// inline old\n\treturn \"hi\"\n}\n"
	if err := os.WriteFile(goPath, []byte(oldGo), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCmd("add", "svc.go")
	runGitCmd("commit", "-qm", "init svc.go")

	// Working-tree edit changes ONLY comments.
	newGo := "package svc\n\n// Greet updated comment.\nfunc Greet() string {\n\t// inline updated\n\treturn \"hi\"\n}\n"
	if err := os.WriteFile(goPath, []byte(newGo), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	opts := changeset.Options{
		Source:         changeset.SourceWorkingTree,
		RepoDir:        repo,
		Structural:     true,
		IgnoreComments: false,
		PersistPrefs:   true,
	}
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) != 1 {
		t.Fatalf("LoadIndex: err=%v entries=%+v", err, entries)
	}

	app := New(opts)
	app.applyEntries(entries)
	rawFD := git.LoadFileDiff(ctx, app.opts, entries[0])
	app.onPatchLoaded(0, rawFD)

	sfd1, ok := git.LoadFileStructuralDiff(ctx, app.opts, entries[0])
	if !ok || len(sfd1.Hunks) == 0 {
		t.Fatalf("expected non-empty Go AST hunks when IgnoreComments=false, ok=%v hunks=%+v", ok, sfd1.Hunks)
	}
	app.onStructuralLoaded(0, sfd1, ok)
	if !app.slots[0].structuralReady || app.slots[0].structuralDiff == nil || len(app.slots[0].diff.Hunks) == 0 {
		t.Fatalf("expected structural diff applied with comment hunk")
	}

	sigBefore := app.commitOptionsSig()
	app.toggleIgnoreComments()
	if !app.opts.IgnoreComments {
		t.Fatalf("expected toggleIgnoreComments to enable opts.IgnoreComments")
	}
	if sigAfter := app.commitOptionsSig(); sigAfter == sigBefore {
		t.Fatalf("expected commitOptionsSig to change when IgnoreComments toggles: %q", sigAfter)
	}
	if app.slots[0].structuralReady || app.slots[0].structuralDiff != nil {
		t.Fatalf("expected toggleIgnoreComments to invalidate cached slot.structuralDiff")
	}
	prefs := config.LoadPreferences()
	if prefs.IgnoreComments == nil || !*prefs.IgnoreComments {
		t.Fatalf("expected IgnoreComments=true persisted in preferences.json, got %+v", prefs.IgnoreComments)
	}

	sfd2, ok := git.LoadFileStructuralDiff(ctx, app.opts, entries[0])
	if !ok || len(sfd2.Hunks) != 0 {
		t.Fatalf("expected 0 Go AST hunks when IgnoreComments=true, ok=%v hunks=%+v", ok, sfd2.Hunks)
	}
	app.onStructuralLoaded(0, sfd2, ok)
	if len(app.slots[0].diff.Hunks) != 0 {
		t.Fatalf("expected 0 rendered hunks on slot after IgnoreComments=true reload, got %+v", app.slots[0].diff.Hunks)
	}
}

func TestEnqueueStructuralVisibleSupportsSourceFilesWithoutRepoDir(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "left.go")
	right := filepath.Join(dir, "right.go")
	if err := os.WriteFile(left, []byte("package p\n// old\nfunc X() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(right, []byte("package p\n// new\nfunc X() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 40)

	opts := changeset.Options{
		Source:         changeset.SourceFiles,
		From:           left,
		To:             right,
		RepoDir:        "",
		Structural:     true,
		IgnoreComments: true,
	}
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) != 1 {
		t.Fatalf("LoadIndex(SourceFiles): err=%v entries=%+v", err, entries)
	}

	app := New(opts)
	app.screen = sim
	app.width, app.height = 120, 40
	app.runCtx = ctx
	app.applyEntries(entries)
	app.onPatchLoaded(0, git.LoadFileDiff(ctx, opts, entries[0]))

	app.enqueueStructuralVisible()
	app.wg.Wait()

	if !sim.HasPendingEvent() {
		t.Fatalf("expected enqueueStructuralVisible to post structuralLoadedEvent for SourceFiles with empty RepoDir")
	}
	ev := sim.PollEvent()
	sev, ok := ev.(*structuralLoadedEvent)
	if !ok {
		t.Fatalf("expected *structuralLoadedEvent, got %T", ev)
	}
	app.onStructuralLoaded(sev.idx, sev.diff, sev.ok)
	if !app.slots[0].structuralReady || len(app.slots[0].diff.Hunks) != 0 {
		t.Fatalf("expected 0 AST hunks for comment-only SourceFiles diff, ready=%v hunks=%+v",
			app.slots[0].structuralReady, app.slots[0].diff.Hunks)
	}
}
