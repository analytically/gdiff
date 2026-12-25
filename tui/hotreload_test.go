package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
)

func TestHotReloadStateRoundTripAndCleanup(t *testing.T) {
	if got := cleanExecutablePath("/usr/local/bin/gdiff (deleted)"); got != "/usr/local/bin/gdiff" {
		t.Fatalf("cleanExecutablePath got %q", got)
	}
	if got := cleanExecutablePath("/usr/local/bin/gdiff"); got != "/usr/local/bin/gdiff" {
		t.Fatalf("cleanExecutablePath unchanged got %q", got)
	}
	if exe := resolveExecutablePath(); exe == "" || !filepath.IsAbs(exe) {
		t.Fatalf("expected absolute executable path from resolveExecutablePath, got %q", exe)
	}

	app := New(changeset.Options{Source: changeset.SourceWorkingTree})
	app.showCommitsSidebar = true
	app.commitHash = "deadbeef1234"
	app.commitHdrCustomRows = 6
	app.commitHdrScroll = 2
	app.scrollY = 14
	app.scrollX = 3
	app.sidebarFilter = "foo"
	app.unreadCommits = map[string]bool{"aaa": true, "bbb": true}

	st := app.captureReloadState()
	path, err := writeReloadState(st)
	if err != nil {
		t.Fatalf("writeReloadState: %v", err)
	}
	t.Setenv(hotReloadStateEnv, path)

	loaded := consumeReloadState()
	if loaded == nil {
		t.Fatalf("expected consumeReloadState to return state")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected temp state file removed after consume, stat err=%v", err)
	}
	if os.Getenv(hotReloadStateEnv) != "" {
		t.Fatalf("expected %s unset after consume", hotReloadStateEnv)
	}
	if !loaded.CommitsMode || loaded.CommitHash != "deadbeef1234" || loaded.CommitHdrCustomRows != 6 ||
		loaded.CommitHdrScroll != 2 || loaded.ScrollY != 14 || loaded.ScrollX != 3 || loaded.SidebarFilter != "foo" {
		t.Fatalf("unexpected reloaded state: %+v", loaded)
	}
	slices.Sort(loaded.UnreadCommits)
	if !slices.Equal(loaded.UnreadCommits, []string{"aaa", "bbb"}) {
		t.Fatalf("unexpected unread commits: %+v", loaded.UnreadCommits)
	}

	restored := New(changeset.Options{Source: changeset.SourceWorkingTree})
	restored.applyReloadState(loaded)
	if restored.commitHdrCustomRows != 6 || restored.commitHdrScroll != 2 ||
		restored.scrollY != 14 || restored.scrollX != 3 || restored.sidebarFilter != "foo" ||
		!restored.unreadCommits["aaa"] || !restored.unreadCommits["bbb"] || restored.statusMsg != "reloaded" {
		t.Fatalf("applyReloadState did not restore fields properly")
	}
}

func TestHotReloadEnvAndFileIdentity(t *testing.T) {
	base := []string{"PATH=/usr/bin", hotReloadStateEnv + "=/old.json", "TERM=xterm"}
	got := envWithReloadState(base, "/new.json")
	if !slices.Contains(got, hotReloadStateEnv+"=/new.json") {
		t.Fatalf("expected new state env var, got %+v", got)
	}
	if slices.Contains(got, hotReloadStateEnv+"=/old.json") {
		t.Fatalf("expected old state env var removed, got %+v", got)
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "gdiff")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fi1, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}
	id1 := fileIdentityOf(fi1)
	if !isExecutableFile(fi1) {
		t.Fatalf("expected executable file")
	}
	if fileIdentityChanged(id1, id1) {
		t.Fatalf("identical file should not report changed")
	}

	// Atomic rename replacement with new content.
	tmp := bin + ".new"
	if err := os.WriteFile(tmp, []byte("#!/bin/sh\necho updated\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(tmp, future, future)
	if err := os.Rename(tmp, bin); err != nil {
		t.Fatal(err)
	}
	fi2, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}
	if !fileIdentityChanged(id1, fileIdentityOf(fi2)) {
		t.Fatalf("expected replaced binary to report changed")
	}
}

func TestHotReloadRestoresScrollAndFocusInCommitsMode(t *testing.T) {
	app := New(changeset.Options{
		Source:  changeset.SourceWorkingTree,
		RepoDir: t.TempDir(),
	})
	app.showCommitsSidebar = true
	app.focusSidebar = false
	app.commitHash = "deadbeef1234"
	app.commitsCursor = 4
	app.commitsScroll = 3
	app.commitsManualScroll = true
	app.commitHdrCustomRows = 5
	app.commitHdrScroll = 2
	app.scrollY = 27
	app.scrollX = 6
	app.sidebarCursor = 2
	app.sidebarScroll = 1
	app.slots = []fileSlot{{entry: changeset.FileEntry{Index: 0, Path: "pkg/a.go"}}}
	app.layout.offsets = []int{0}

	st := app.captureReloadState()
	path, err := writeReloadState(st)
	if err != nil {
		t.Fatalf("writeReloadState: %v", err)
	}
	t.Setenv(hotReloadStateEnv, path)
	loaded := consumeReloadState()
	if loaded == nil {
		t.Fatal("expected reloaded state")
	}

	restored := New(changeset.Options{
		Source:  changeset.SourceWorkingTree,
		RepoDir: app.opts.RepoDir,
	})
	restored.width, restored.height = 120, 30
	restored.applyReloadState(loaded)

	if restored.focusSidebar {
		t.Fatal("expected focusSidebar=false preserved after commits reload")
	}
	if !restored.commitRestore.active || restored.commitRestore.scrollY != 27 || restored.commitRestore.hdrScroll != 2 {
		t.Fatalf("expected active commitRestore with scrollY=27 hdrScroll=2, got %+v", restored.commitRestore)
	}
	if restored.commitsCursor != 4 || restored.commitsScroll != 3 || !restored.commitsManualScroll {
		t.Fatalf("expected commits cursor/scroll preserved, got cursor=%d scroll=%d manual=%v",
			restored.commitsCursor, restored.commitsScroll, restored.commitsManualScroll)
	}

	// Simulate async commit load finishing: applyLoadedCommit must restore scrollY, scrollX, commitHdrScroll.
	lines := make([]changeset.DiffLine, 60)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineContext, OldNum: i + 1, NewNum: i + 1, Text: "x"}
	}
	entry := changeset.FileEntry{Index: 0, Path: "pkg/a.go", Status: changeset.StatusModified}
	fd := changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,60 +1,60 @@", OldStart: 1, OldCount: 60, NewStart: 1, NewCount: 60, Lines: lines}},
	}
	meta := git.CommitMeta{Hash: "deadbeef1234", Short: "deadbee", Subject: "test"}
	restored.applyLoadedCommit(meta, []changeset.FileEntry{entry}, []changeset.FileDiff{fd})
	if restored.scrollY != 27 || restored.scrollX != 6 || restored.commitHdrScroll != 2 {
		t.Fatalf("expected applyLoadedCommit to restore scrollY=27 scrollX=6 hdrScroll=2, got y=%d x=%d hdr=%d",
			restored.scrollY, restored.scrollX, restored.commitHdrScroll)
	}
}
