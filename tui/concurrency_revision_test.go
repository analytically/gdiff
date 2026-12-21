package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func init() {
	// Prevent TUI unit tests from clobbering the developer's live Wayland/X11/macOS clipboard.
	clipboardCopyFn = func(_ string) string { return "test-stub" }
}

func initTestRepo(t *testing.T) (string, func(author, date string, args ...string) string) {
	t.Helper()
	dir := t.TempDir()
	gitRun := func(author, date string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME="+author,
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME="+author,
			"GIT_COMMITTER_EMAIL=test@example.com",
			"GIT_AUTHOR_DATE="+date,
			"GIT_COMMITTER_DATE="+date,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitRun("Alice", "2026-01-01T00:00:00Z", "init", "-qb", "main")
	return dir, gitRun
}

func TestRunWithScreenConcurrentWorkersAndVisiblePaddingNoRace(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("GDIFF_MCP_DISABLE", "1")
	repo, gitRun := initTestRepo(t)

	for i := 0; i < 30; i++ {
		name := fmt.Sprintf("pkg%02d.go", i)
		_ = os.WriteFile(filepath.Join(repo, name), []byte(fmt.Sprintf("package p\nfunc F%d() int { return %d }\n", i, i)), 0o644)
	}
	gitRun("Alice", "2026-01-01T00:00:00Z", "add", ".")
	gitRun("Alice", "2026-01-01T00:00:00Z", "commit", "-qm", "initial 30 files")

	for i := 0; i < 30; i++ {
		name := fmt.Sprintf("pkg%02d.go", i)
		_ = os.WriteFile(filepath.Join(repo, name), []byte(fmt.Sprintf("package p\nfunc F%d() int { return %d }\n", i, i+100)), 0o644)
	}

	opts := changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Blame:       true,
		Structural:  true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	}
	entries, err := git.LoadIndex(context.Background(), opts)
	if err != nil || len(entries) != 30 {
		t.Fatalf("LoadIndex: len=%d err=%v", len(entries), err)
	}

	// 1. Verify scrollY is NOT passed as file-index padding to visibleFileRange.
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(120, 12)
	app.screen = sim
	app.width, app.height = 120, 12
	ctx, cancel := context.WithCancel(context.Background())
	app.runCtx = ctx
	app.applyEntries(entries)
	for i := range entries {
		app.onPatchLoaded(i, git.LoadFileDiff(ctx, opts, entries[i]))
	}
	app.scrollY = 120 // high row scroll offset!
	app.enqueueStructuralVisible()
	app.enqueueBlameVisible()

	structQueued, blameQueued := 0, 0
	for i := range app.slots {
		if app.slots[i].structuralLoading || app.slots[i].structuralReady {
			structQueued++
		}
		if app.slots[i].blameLoading || app.slots[i].blame != nil {
			blameQueued++
		}
	}
	cancel()
	app.wg.Wait()
	sim.Fini()

	if structQueued > 10 || blameQueued > 10 {
		t.Fatalf("expected bounded visible-only structural/blame queueing (<=10 of 30), got structural=%d blame=%d", structQueued, blameQueued)
	}

	// 2. Run full RunWithScreen loop concurrently with background workers under -race.
	app2 := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
		Mode:        changeset.ModeAuto,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim2 := tcell.NewSimulationScreen("UTF-8")
	if err := sim2.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim2.Fini()
	sim2.SetSize(130, 28)

	runCtx, runCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer runCancel()
	done := make(chan error, 1)
	go func() {
		done <- app2.RunWithScreen(runCtx, sim2, entries)
	}()

	for _, r := range []rune{'j', 'j', 'G', 'g', 'm', 'j', 'q'} {
		time.Sleep(8 * time.Millisecond)
		_ = sim2.PostEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunWithScreen failed: %v", err)
		}
	case <-runCtx.Done():
		t.Fatal("RunWithScreen timed out")
	}
}

func TestHistoricalRevisionContextExpandBlameSearchAndCopy(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	c0Lines := []string{"package p", "var a = 1", "var b = 2", "var c = 3", "var d = 4", "var e = 5", "var f = 6", "var g = 7", "var target = \"BASE\"", ""}
	_ = os.WriteFile(filepath.Join(repo, "hist.go"), []byte(strings.Join(c0Lines, "\n")), 0o644)
	gitRun("BaseAuthor", "2026-01-01T00:00:00Z", "add", "hist.go")
	gitRun("BaseAuthor", "2026-01-01T00:00:00Z", "commit", "-qm", "base commit")

	c1Lines := []string{"package p", "// HISTORICAL_HEADER", "var b = 2", "var c = 3", "var d = 4", "var e = 5", "var f = 6", "var g = 7", "var target = \"HISTORICAL_TOKEN\"", ""}
	_ = os.WriteFile(filepath.Join(repo, "hist.go"), []byte(strings.Join(c1Lines, "\n")), 0o644)
	gitRun("HistAuthor", "2026-01-02T00:00:00Z", "commit", "-qam", "historical commit c1")
	c1 := gitRun("HistAuthor", "2026-01-02T00:00:00Z", "rev-parse", "HEAD")

	c2Lines := []string{"package p", "// MODERN_HEADER", "var b = 2", "var c = 3", "var d = 4", "var e = 5", "var f = 6", "var g = 7", "var target = \"MODERN_TOKEN\"", ""}
	_ = os.WriteFile(filepath.Join(repo, "hist.go"), []byte(strings.Join(c2Lines, "\n")), 0o644)
	gitRun("ModernAuthor", "2026-01-03T00:00:00Z", "commit", "-qam", "modern commit c2")

	// Dirty the working tree with totally different text so disk reads would return wrong lines.
	_ = os.WriteFile(filepath.Join(repo, "hist.go"), []byte("package p\n// WORKING_TREE_POLLUTION\n"), 0o644)

	opts := changeset.Options{
		Source:      changeset.SourceShow,
		Target:      c1,
		RepoDir:     repo,
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		HunkHeaders: true,
		Blame:       true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	}
	entries, err := git.LoadIndex(context.Background(), opts)
	if err != nil || len(entries) != 1 {
		t.Fatalf("LoadIndex c1: %v %+v", err, entries)
	}

	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.runCtx = ctx
	app.applyEntries(entries)
	app.onPatchLoaded(0, git.LoadFileDiff(ctx, opts, entries[0]))

	// 1. readNewFileLines must read c1 from git, NOT dirty working tree on disk.
	lines, err := app.readNewFileLines(ctx, "hist.go")
	if err != nil || len(lines) < 9 || !strings.Contains(lines[1], "HISTORICAL_HEADER") {
		t.Fatalf("readNewFileLines returned working tree instead of c1: err=%v lines=%v", err, lines)
	}

	// 2. Blame on SourceShow(c1) must attribute line 9 to HistAuthor and deleted line 2 to BaseAuthor (never uncommitted).
	app.enqueueBlameVisible()
	app.wg.Wait()
	for sim.HasPendingEvent() {
		ev := sim.PollEvent()
		if bev, ok := ev.(*blameLoadedEvent); ok {
			app.slots[bev.idx].blameLoading = false
			app.slots[bev.idx].blame = bev.blame
			app.slots[bev.idx].oldBlame = bev.oldBlame
		}
	}
	if got := app.slots[0].blame[9].Author; got != "HistAuthor" {
		t.Fatalf("expected new-side blame at c1 line 9 = HistAuthor, got %q (map=%+v)", got, app.slots[0].blame)
	}
	if got := app.slots[0].oldBlame[2].Author; got != "BaseAuthor" {
		t.Fatalf("expected old-side blame at c1^ line 2 = BaseAuthor, got %q (map=%+v)", got, app.slots[0].oldBlame)
	}

	// 3. ScopeModified search in SourceShow(c1) must NOT match WORKING_TREE_POLLUTION from disk.
	app.showSearchModal = true
	app.searchScope = search.ScopeModified
	app.searchBuf = "WORKING_TREE_POLLUTION"
	app.triggerSearch(ctx)
	app.wg.Wait()
	for sim.HasPendingEvent() {
		if sev, ok := sim.PollEvent().(*searchResultsEvent); ok {
			app.searchMatches = sev.matches
		}
	}
	if len(app.searchMatches) != 0 {
		t.Fatalf("ScopeModified search in SourceShow leaked working tree matches: %+v", app.searchMatches)
	}

	// 4. copyCommitForAgent in non-SourceShow mode (e.g. Commits mode / SourceRange) must prefer app.commitHash over HEAD.
	var copiedMu sync.Mutex
	var copied string
	origClip := clipboardCopyFn
	clipboardCopyFn = func(s string) string {
		copiedMu.Lock()
		copied = s
		copiedMu.Unlock()
		return "captured"
	}
	defer func() { clipboardCopyFn = origClip }()

	app.opts.Source = changeset.SourceWorkingTree
	app.commitHash = c1
	app.copyCommitForAgent(ctx)
	copiedMu.Lock()
	gotCopied := copied
	copiedMu.Unlock()
	if !strings.Contains(gotCopied, "historical commit c1") || strings.Contains(gotCopied, "modern commit c2") {
		t.Fatalf("copyCommitForAgent copied HEAD instead of active commitHash c1:\n%s", gotCopied)
	}
}

func TestStatusDiffOptionsForStagedAndMixedPaths(t *testing.T) {
	base := changeset.Options{Theme: "nord"}
	stagedOnly := statusPathDiffOptions(base, "/repo", vcs.StatusPath{Path: "a.go", Index: "modified", Worktree: "unchanged"})
	if stagedOnly.Source != changeset.SourceStaged || !stagedOnly.Staged {
		t.Fatalf("expected SourceStaged for staged-only file, got %+v", stagedOnly)
	}
	mixed := statusPathDiffOptions(base, "/repo", vcs.StatusPath{Path: "b.go", Index: "added", Worktree: "modified"})
	if mixed.Source != changeset.SourceRef || mixed.Target != "HEAD" {
		t.Fatalf("expected SourceRef HEAD for mixed staged+unstaged file, got %+v", mixed)
	}
	unstaged := statusPathDiffOptions(base, "/repo", vcs.StatusPath{Path: "c.go", Index: "unchanged", Worktree: "modified"})
	if unstaged.Source != changeset.SourceWorkingTree || unstaged.Staged {
		t.Fatalf("expected SourceWorkingTree for unstaged file, got %+v", unstaged)
	}
}
