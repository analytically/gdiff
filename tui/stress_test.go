package tui

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

// TestSidebarNeverCollapsesToSingleFileWhileScrolling checks that scrolling
// through a large multi-directory diff keeps the full sidebar tree visible.
func TestSidebarNeverCollapsesToSingleFileWhileScrolling(t *testing.T) {
	entries := make([]changeset.FileEntry, 0, 120)
	dirs := []string{
		"packages/core/nlp",
		"packages/domain/app/logbook/infer",
		"packages/domain/app/logbook/service",
		"packages/ui/web/src/components",
		"packages/tools/ml/dataprep",
		"docs/content/docs",
	}
	idx := 0
	for _, d := range dirs {
		for j := 0; j < 20; j++ {
			ext := ".go"
			if strings.Contains(d, "ui/web") {
				ext = ".tsx"
			} else if strings.Contains(d, "docs/") {
				ext = ".mdx"
			}
			entries = append(entries, changeset.FileEntry{
				Index:   idx,
				Path:    d + "/file_" + string(rune('a'+(j%26))) + ext,
				Status:  changeset.StatusModified,
				Added:   10 + j,
				Deleted: 4,
			})
			idx++
		}
	}

	app := New(changeset.Options{
		Mode:        changeset.ModeSplit,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(220, 48)
	app.screen = sim
	app.width, app.height = 220, 48
	app.applyEntries(entries)

	// Scroll down to bottom, back up, drag scrollbar, jump files.
	sw := app.sidebarWidth()
	maxScroll := app.totalStreamRows() - (app.height - 2)
	for _, sy := range []int{0, 100, 500, 1200, maxScroll, maxScroll - 50, 200, 0} {
		app.scrollY = sy
		app.clampScroll(app.height - 2)
		app.syncSidebarToActive()
		app.render()

		nonEmpty := 0
		for y := 1; y < app.height-1; y++ {
			line := strings.TrimSpace(readSimRow(sim, y, sw))
			if line != "" {
				nonEmpty++
			}
		}
		if nonEmpty < 20 {
			t.Fatalf("at scrollY=%d (active=%d, sidebarCursor=%d, sidebarScroll=%d, rows=%d): sidebar only showed %d rows!\n%s",
				app.scrollY, app.activeFileIdx(), app.sidebarCursor, app.sidebarScroll, len(app.sidebarRows(sw)), nonEmpty,
				readSimScreen(sim, sw, app.height))
		}
	}
}

// benchRepoDir returns the repository path set via GDIFF_BENCH_REPO, or skips the benchmark.
func benchRepoDir(b *testing.B) string {
	b.Helper()
	repo := os.Getenv("GDIFF_BENCH_REPO")
	if repo == "" {
		b.Skip("set GDIFF_BENCH_REPO to run real-repository stress benchmarks")
	}
	return repo
}

// BenchmarkScrollStressRealRepo benchmarks scrolling and rendering across real mixed-language diffs.
func BenchmarkScrollStressRealRepo(b *testing.B) {
	repo := benchRepoDir(b)
	opts := changeset.Options{
		RepoDir:          repo,
		Source:           changeset.SourceRef,
		Target:           "origin/main",
		ExcludeUntracked: true,
		Pathspecs:        []string{":!*_test.go"},
		Mode:             changeset.ModeSplit,
		ShowSidebar:      true,
		LineNumbers:      true,
		HunkHeaders:      true,
		TabWidth:         4,
		Theme:            "github-dark-default",
	}
	ctx := context.Background()
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) == 0 {
		b.Skipf("real repo diff unavailable: %v (len=%d)", err, len(entries))
	}
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		b.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(220, 60)
	app.screen = sim
	app.width, app.height = 220, 60
	app.applyEntries(entries)
	// Load ALL patches upfront to simulate worst-case scrolling through a fully loaded review.
	for i := range entries {
		fd := git.LoadFileDiff(ctx, opts, app.slots[i].entry)
		app.onPatchLoaded(i, fd)
	}
	total := app.totalStreamRows() - 58
	if total < 1 {
		total = 1
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		app.scrollY = (i * 17) % total
		app.syncSidebarToActive()
		app.render()
	}
}

// BenchmarkHighlightAndWordDiffStress isolates highlight + word-diff cost across real repo files.
func BenchmarkHighlightAndWordDiffStress(b *testing.B) {
	repo := benchRepoDir(b)
	opts := changeset.Options{
		RepoDir:          repo,
		Source:           changeset.SourceRef,
		Target:           "origin/main",
		ExcludeUntracked: true,
		Pathspecs:        []string{":!*_test.go"},
		Mode:             changeset.ModeUnified,
		ShowSidebar:      true,
		LineNumbers:      true,
		HunkHeaders:      true,
		TabWidth:         4,
		Theme:            "github-dark-default",
	}
	ctx := context.Background()
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) == 0 {
		b.Skipf("real repo diff unavailable: %v (len=%d)", err, len(entries))
	}
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		b.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(220, 60)
	app.screen = sim
	app.width, app.height = 220, 60
	app.applyEntries(entries)
	for i := range entries {
		fd := git.LoadFileDiff(ctx, opts, app.slots[i].entry)
		app.onPatchLoaded(i, fd)
	}
	total := app.totalStreamRows() - 58
	if total < 1 {
		total = 1
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		app.scrollY = (i * 31) % total
		app.syncSidebarToActive()
		app.render()
	}
}

func TestFastScreenANSIOutput(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(40, 10)

	var out bytes.Buffer
	fs := newFastScreen(sim, &out)
	fs.useRaw = true
	fs.resizeBuf(40, 10)

	st := tcell.StyleDefault.Foreground(tcell.NewRGBColor(88, 166, 255)).Background(tcell.NewRGBColor(13, 17, 23)).Bold(true)
	fs.PutStrStyled(2, 1, "hello", st)
	fs.Show()
	first := out.String()
	if !strings.HasPrefix(first, "\x1b[?2026h") || !strings.HasSuffix(first, "\x1b[0m\x1b[?2026l") {
		t.Fatalf("expected DEC 2026 synchronized output wrapper, got %q", first)
	}
	if !strings.Contains(first, "hello") || !strings.Contains(first, "38;2;88;166;255") {
		t.Fatalf("expected styled text in first frame, got %q", first)
	}

	// Unchanged second frame emits zero cell updates.
	out.Reset()
	fs.Show()
	second := out.String()
	if strings.Contains(second, "hello") || strings.Contains(second, "\x1b[2J") {
		t.Fatalf("expected diffed empty second frame, got %q", second)
	}

	// Changing 1 rune emits only that cell.
	out.Reset()
	fs.Put(2, 1, "H", st)
	fs.Show()
	third := out.String()
	if !strings.Contains(third, "\x1b[2;3H") || !strings.Contains(third, "mH\x1b[0m") || strings.Contains(third, "ello") {
		t.Fatalf("expected single-cell diff update, got %q", third)
	}
}

func TestSidebarClampAndTabFocus(t *testing.T) {
	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{
			Index:  i,
			Path:   "dir/file_" + string(rune('a'+(i%26))) + ".go",
			Status: changeset.StatusModified,
			Added:  5,
		}
	}
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(140, 20)
	app.screen = sim
	app.width, app.height = 140, 20
	app.applyEntries(entries)

	// Simulate stale sidebarScroll pinned to bottom (e.g. after resize/collapse).
	rows := app.sidebarRows(app.sidebarWidth())
	app.sidebarScroll = len(rows) - 1
	app.sidebarCursor = len(rows) - 1
	app.render()
	wantMax := len(rows) - app.sidebarPanelH()
	if app.sidebarScroll != wantMax {
		t.Fatalf("expected sidebarScroll clamped to %d, got %d", wantMax, app.sidebarScroll)
	}

	// Wheel down in diff pane keeps sidebar synced to active file.
	app.scrollY = 0
	app.handleMouse(tcell.NewEventMouse(100, 10, tcell.WheelDown, tcell.ModNone))
	active := app.activeFileIdx()
	if pos, ok := app.sidebarFileToRow[active]; ok && app.sidebarCursor != pos {
		t.Fatalf("expected wheel down to sync sidebar cursor to %d, got %d", pos, app.sidebarCursor)
	}

	// Tab cycles diff -> agent -> files sidebar without entering inputFilter mode.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !app.commitPromptFocused || app.inputMode != inputNone {
		t.Fatalf("expected first Tab to focus agent box without opening filter input (prompt=%v input=%v)", app.commitPromptFocused, app.inputMode)
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !app.focusSidebar || app.commitPromptFocused || app.inputMode != inputNone {
		t.Fatalf("expected second Tab to focus sidebar without opening filter input (focus=%v prompt=%v input=%v)", app.focusSidebar, app.commitPromptFocused, app.inputMode)
	}
}

func BenchmarkFastScreenScrollRealRepo(b *testing.B) {
	repo := benchRepoDir(b)
	opts := changeset.Options{
		RepoDir:          repo,
		Source:           changeset.SourceRef,
		Target:           "origin/main",
		ExcludeUntracked: true,
		Pathspecs:        []string{":!*_test.go"},
		Mode:             changeset.ModeSplit,
		ShowSidebar:      true,
		LineNumbers:      true,
		HunkHeaders:      true,
		TabWidth:         4,
		Theme:            "github-dark-default",
	}
	ctx := context.Background()
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil || len(entries) == 0 {
		b.Skipf("real repo diff unavailable: %v (len=%d)", err, len(entries))
	}
	app := New(opts)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		b.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(220, 60)
	fs := newFastScreen(sim, io.Discard)
	fs.useRaw = true
	fs.resizeBuf(220, 60)
	app.screen = fs
	app.width, app.height = 220, 60
	app.applyEntries(entries)
	for i := range entries {
		fd := git.LoadFileDiff(ctx, opts, app.slots[i].entry)
		app.onPatchLoaded(i, fd)
	}
	total := app.totalStreamRows() - 58
	if total < 1 {
		total = 1
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		app.scrollY = (i * 17) % total
		app.syncSidebarToActive()
		app.render()
	}
}
