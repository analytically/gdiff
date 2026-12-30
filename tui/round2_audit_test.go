package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/watch"
	"github.com/gdamore/tcell/v2"
)

func newTestSimScreen(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("sim.Init: %v", err)
	}
	t.Cleanup(func() { sim.Fini() })
	sim.SetSize(w, h)
	return sim
}

func screenRowText(sim tcell.SimulationScreen, y, w int) string {
	var b strings.Builder
	for x := range w {
		str, _, width := sim.Get(x, y)
		if width == 0 {
			continue
		}
		if str == "" {
			b.WriteByte(' ')
		} else {
			b.WriteString(str)
		}
	}
	return b.String()
}

func TestRound2TUIAuditFindings(t *testing.T) {
	t.Run("zero_byte_blame_marks_non_nil_maps", func(t *testing.T) {
		t.Setenv("GDIFF_MCP_DISABLE", "1")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		sim := newTestSimScreen(t, 120, 30)
		app := New(changeset.Options{
			Mode:        changeset.ModeUnified,
			Blame:       true,
			LineNumbers: true,
		})
		entries := []changeset.FileEntry{{Path: "empty.txt", Status: changeset.StatusAdded}}
		done := make(chan error, 1)
		go func() {
			done <- app.RunWithScreen(ctx, sim, entries)
		}()
		// Wait briefly for initial render, then post a nil/nil blameLoadedEvent (0-byte file) and quit.
		time.Sleep(25 * time.Millisecond)
		_ = sim.PostEvent(&blameLoadedEvent{
			when:     time.Now(),
			gen:      1,
			idx:      0,
			blame:    nil,
			oldBlame: nil,
			err:      nil,
		})
		_ = sim.PostEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("RunWithScreen: %v", err)
			}
		case <-time.After(3 * time.Second):
			cancel()
			t.Fatal("RunWithScreen timed out")
		}
		if app.slots[0].blame == nil || app.slots[0].oldBlame == nil {
			t.Fatalf("0-byte blame left nil maps (blame=%v, oldBlame=%v), causing infinite blame reload loop",
				app.slots[0].blame != nil, app.slots[0].oldBlame != nil)
		}
	})

	t.Run("commit_cache_ignores_non_source_show", func(t *testing.T) {
		app := New(changeset.Options{
			Source: changeset.SourceWorkingTree,
		})
		app.commitHash = "deadbeef1234567890"
		app.applyEntries([]changeset.FileEntry{{Path: "dirty.go", Status: changeset.StatusModified, Added: 3}})
		app.cacheCurrentCommit(app.commitHash)
		if len(app.commitCache) != 0 {
			t.Fatalf("cacheCurrentCommit cached working-tree slots under commit hash: len=%d, want 0", len(app.commitCache))
		}
	})

	t.Run("wrap_scroll_and_scrollbar_bounds", func(t *testing.T) {
		sim := newTestSimScreen(t, 100, 26)
		app := New(changeset.Options{
			Mode: changeset.ModeUnified,
			Wrap: true,
		})
		app.screen = sim
		app.width, app.height = 100, 26
		app.applyEntries([]changeset.FileEntry{{Path: "wrap.go", Status: changeset.StatusModified, Added: 8}})
		fd := changeset.FileDiff{
			Entry:  app.slots[0].entry,
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Header:   "@@ -1,1 +1,8 @@",
				OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 8,
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineAdd, NewNum: 1, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 2, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 3, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 4, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 5, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 6, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 7, Text: strings.Repeat("long_identifier_", 20)},
					{Kind: changeset.LineAdd, NewNum: 8, Text: strings.Repeat("long_identifier_", 20)},
				},
			}},
		}
		app.onPatchLoaded(0, fd)
		// totalStreamRows() (~11) < bodyH() (23), but Wrap is true so scrolling down to row 8 must work!
		app.snapToDiff(8)
		if app.scrollY != 8 {
			t.Fatalf("snapToDiff(8) with Wrap=true clamped scrollY=%d, want 8", app.scrollY)
		}

		// Now test drawScrollbar when totalStreamRows() > bodyH and scrollY > totalStreamRows()-bodyH (due to Wrap).
		many := make([]changeset.DiffLine, 30)
		for i := range many {
			many[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "line"}
		}
		app.onPatchLoaded(0, changeset.FileDiff{
			Entry:  app.slots[0].entry,
			Loaded: true,
			Hunks:  []changeset.Hunk{{Header: "@@ -1,1 +1,30 @@", OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 30, Lines: many}},
		})
		sim.Clear()
		app.scrollY = app.totalStreamRows() - 1
		// Draw scrollbar in rows [2, 12) (h=10); rows >= 12 must remain untouched!
		app.drawScrollbar(99, 2, 10)
		for ry := 12; ry < 26; ry++ {
			s, _, _ := sim.Get(99, ry)
			if s != " " && s != "" {
				t.Fatalf("drawScrollbar overflowed track at y=%d with glyph %q", ry, s)
			}
		}
	})

	t.Run("session_navigate_line_comment_and_reload_clears_commit", func(t *testing.T) {
		sim := newTestSimScreen(t, 100, 30)
		app := New(changeset.Options{
			Mode:   changeset.ModeUnified,
			Source: changeset.SourceShow,
			Target: "HEAD",
		})
		app.screen = sim
		app.width, app.height = 100, 30
		app.commitHash = "deadbeef1234567890"
		app.commitShort = "deadbee"
		app.applyEntries([]changeset.FileEntry{
			{Path: "a.go", Status: changeset.StatusModified, Added: 2},
			{Path: "b.go", Status: changeset.StatusModified, Added: 1},
		})
		app.onPatchLoaded(0, changeset.FileDiff{
			Entry:  app.slots[0].entry,
			Loaded: true,
			Hunks: []changeset.Hunk{
				{
					Header: "@@ -1,2 +1,3 @@", OldStart: 1, OldCount: 2, NewStart: 1, NewCount: 3,
					Lines: []changeset.DiffLine{
						{Kind: changeset.LineContext, OldNum: 1, NewNum: 1, Text: "package a"},
						{Kind: changeset.LineAdd, NewNum: 2, Text: "var x = 1"},
						{Kind: changeset.LineContext, OldNum: 2, NewNum: 3, Text: ""},
					},
				},
				{
					Header: "@@ -20,2 +21,3 @@", OldStart: 20, OldCount: 2, NewStart: 21, NewCount: 3,
					Lines: []changeset.DiffLine{
						{Kind: changeset.LineContext, OldNum: 20, NewNum: 21, Text: "func f() {"},
						{Kind: changeset.LineAdd, NewNum: 22, Text: "\treturn"},
						{Kind: changeset.LineContext, OldNum: 21, NewNum: 23, Text: "}"},
					},
				},
			},
		})
		app.onPatchLoaded(1, changeset.FileDiff{
			Entry:  app.slots[1].entry,
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Header: "@@ -10,1 +10,2 @@", OldStart: 10, OldCount: 1, NewStart: 10, NewCount: 2,
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineContext, OldNum: 10, NewNum: 10, Text: "package b"},
					{Kind: changeset.LineAdd, NewNum: 11, Text: "// b"},
				},
			}},
		})
		app.notes = []changeset.Note{{
			ID:       "c-b1",
			FilePath: "b.go",
			Hunk:     1,
			Summary:  "check b",
			Kind:     "agent",
		}}

		// 1) Navigate by file + line into hunk 2.
		app.onSessionCommand(context.Background(), session.Request{
			Action:   "navigate",
			FilePath: "a.go",
			Side:     "new",
			Line:     22,
		})
		if app.selectedHunk != 1 {
			t.Fatalf("navigate --line 22: selectedHunk=%d, want 1", app.selectedHunk)
		}
		if app.scrollY == 0 {
			t.Fatalf("navigate --line 22 left scrollY=0, want hunk 2 offset")
		}
		snap := app.buildSessionSnapshot("sess-test")
		if snap.CurrentLine != 22 {
			t.Fatalf("snapshot CurrentLine=%d, want 22", snap.CurrentLine)
		}

		// 2) Navigate with both FilePath and CommentID must honor CommentID.
		app.onSessionCommand(context.Background(), session.Request{
			Action:    "navigate",
			FilePath:  "b.go",
			CommentID: "c-b1",
		})
		if app.activeFileIdx() != 1 {
			t.Fatalf("navigate --file b.go --comment c-b1: activeFileIdx=%d, want 1", app.activeFileIdx())
		}

		// 3) Reloading into working-tree diff must clear stale commitHash/commitShort.
		dir, _ := initTestRepo(t)
		app.opts.RepoDir = dir
		app.applySessionReload(t.Context(), session.Request{
			Action:     "reload",
			ReloadArgs: []string{"diff"},
		})
		app.wg.Wait()
		for sim.HasPendingEvent() {
			if ev, ok := sim.PollEvent().(*indexRefreshedEvent); ok {
				if ev.err != nil {
					t.Fatal(ev.err)
				}
				app.applyManualRefresh(ev)
			}
		}
		if app.commitHash != "" || app.commitShort != "" {
			t.Fatalf("applySessionReload(diff) kept commitHash=%q commitShort=%q, want empty", app.commitHash, app.commitShort)
		}
	})

	t.Run("watch_incremental_tracks_loaded_count_png_cache_and_dirty_inflight", func(t *testing.T) {
		app := New(changeset.Options{Mode: changeset.ModeUnified})
		entry := changeset.FileEntry{Path: "icon.png", Status: changeset.StatusModified, Added: 1}
		app.applyEntries([]changeset.FileEntry{entry})
		fd1 := changeset.FileDiff{
			Entry:  entry,
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Header: "@@ -1,1 +1,1 @@", OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 1,
				Lines: []changeset.DiffLine{{Kind: changeset.LineAdd, NewNum: 1, Text: "v1"}},
			}},
		}
		app.onPatchLoaded(0, fd1)
		if app.loadedCount != 1 {
			t.Fatalf("initial loadedCount=%d, want 1", app.loadedCount)
		}
		app.pngCache = map[string][]byte{"icon.png": {0x89, 0x50}}

		app.onWatchEvent(context.Background(), watch.Event{Paths: []string{"icon.png"}})
		if app.loadedCount != 0 {
			t.Fatalf("after incremental invalidation loadedCount=%d, want 0", app.loadedCount)
		}
		if app.slots[0].rawDiff != nil {
			t.Fatalf("after incremental invalidation rawDiff should be nil")
		}
		if _, ok := app.pngCache["icon.png"]; ok {
			t.Fatalf("after incremental invalidation pngCache[icon.png] was not evicted")
		}

		app.onPatchLoaded(0, fd1)
		if app.loadedCount != 1 {
			t.Fatalf("after reload loadedCount=%d, want 1", app.loadedCount)
		}

		// Simulate file changing AGAIN while worker already has idx 0 in-flight.
		app.slots[0].diff = nil
		app.slots[0].rawDiff = nil
		app.loadedCount = 0
		app.mu.Lock()
		app.inFlight[0] = true
		app.mu.Unlock()
		app.onWatchEvent(context.Background(), watch.Event{Paths: []string{"icon.png"}})
		// Stale in-flight worker finishes: dirtyInFlight must re-invalidate & re-enqueue!
		app.onPatchLoaded(0, fd1)
		if app.slots[0].diff != nil {
			t.Fatalf("stale in-flight patch was retained after mid-flight watch event; want re-invalidated for reload")
		}
	})

	t.Run("expand_tabs_cjk_display_width_and_wide_selection", func(t *testing.T) {
		// '漢' occupies 2 display columns, so a 4-column tab stop advances by 2 spaces ("漢  x").
		got := expandTabs("漢\tx", 4)
		if got != "漢  x" {
			t.Fatalf("expandTabs(\"漢\\tx\", 4) = %q, want %q", got, "漢  x")
		}

		// Wide glyph selection highlight on SimulationScreen must not overwrite continuation cells with ' '.
		sim := newTestSimScreen(t, 80, 20)
		app := New(changeset.Options{Mode: changeset.ModeUnified, LineNumbers: true})
		app.screen = sim
		app.width, app.height = 80, 20
		entry := changeset.FileEntry{Path: "cjk.go", Status: changeset.StatusModified, Added: 1}
		app.applyEntries([]changeset.FileEntry{entry})
		app.onPatchLoaded(0, changeset.FileDiff{
			Entry:  entry,
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Header: "@@ -1,0 +1,1 @@", OldStart: 1, OldCount: 0, NewStart: 1, NewCount: 1,
				Lines: []changeset.DiffLine{{Kind: changeset.LineAdd, NewNum: 1, Text: "漢字\tok"}},
			}},
		})
		app.render()
		if len(app.codeRows) == 0 {
			t.Fatal("expected rendered codeRows")
		}
		cr := app.codeRows[0]
		// Select across "漢字\to" (cols 0..5: 漢=0..1, 字=2..3, \t->space at 4..5? 漢字=4 cols, tab=4 cols -> cols 0..8, 'o' at col 8).
		app.sel = textSelection{
			active:  true,
			side:    cr.side,
			anchorY: cr.y,
			anchorX: cr.startX,
			headY:   cr.y,
			headX:   cr.startX + 9,
		}
		if selTxt := app.selectedText(); selTxt != "漢字    ok" {
			t.Fatalf("selectedText() = %q, want %q", selTxt, "漢字    ok")
		}
		app.render()
		s0, _, w0 := sim.Get(cr.startX, cr.y)
		if s0 != "漢" || w0 != 2 {
			t.Fatalf("wide glyph corrupted after applySelectionHighlight: str=%q width=%d", s0, w0)
		}

		// Also verify fastScreen.highlightCellBG updates both cells of a width-2 glyph.
		var out bytes.Buffer
		fs := newFastScreen(sim, &out)
		fs.useRaw = true
		fs.Put(0, 0, "漢", tcell.StyleDefault)
		selBG := tcell.NewRGBColor(40, 60, 90)
		fs.highlightCellBG(0, 0, selBG)
		if fs.back[0].styleID != fs.back[1].styleID {
			t.Fatalf("fastScreen.highlightCellBG did not sync continuation cell styleID (%d vs %d)",
				fs.back[0].styleID, fs.back[1].styleID)
		}
	})

	t.Run("commits_mode_ignore_mode_clears_cache_and_preloads_total_lines", func(t *testing.T) {
		app := New(changeset.Options{Mode: changeset.ModeUnified, ShowSidebar: true})
		app.width, app.height = 140, 40
		app.showCommitsSidebar = true
		app.focusSidebar = false // Tab focused diff pane: Up/Down and j/k scroll diff instead of switching commits
		app.commits = []git.CommitMeta{
			{Hash: "1111111", Short: "1111111", Subject: "first"},
			{Hash: "2222222", Short: "2222222", Subject: "second"},
		}
		app.commitsCursor = 1
		app.savedReview = &savedReviewState{}
		entry := changeset.FileEntry{Path: "main.go", Status: changeset.StatusModified, Added: 2}
		fd := changeset.FileDiff{
			Entry:  entry,
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Header: "@@ -1,1 +1,2 @@", OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 2,
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineContext, OldNum: 1, NewNum: 1, Text: "package main"},
					{Kind: changeset.LineAdd, NewNum: 2, Text: "var x = 1"},
				},
			}},
		}
		app.applyLoadedCommit(app.commits[1], []changeset.FileEntry{entry}, []changeset.FileDiff{fd}, 25)
		if app.slots[0].totalLines != 25 || !fileHasExpandableGaps(&app.slots[0]) {
			t.Fatalf("applyLoadedCommit did not preserve preloaded totalLines=25 (got %d)", app.slots[0].totalLines)
		}
		app.cacheCurrentCommit(app.commits[1].Hash)
		if len(app.commitCache) != 1 {
			t.Fatalf("expected 1 cached commit before setIgnoreMode, got %d", len(app.commitCache))
		}
		app.setIgnoreMode(context.Background(), changeset.IgnoreWhitespace)
		if len(app.commitCache) != 0 || !app.savedReview.dirty || app.commitsCursor != 1 {
			t.Fatalf("setIgnoreMode in commits mode: cache=%d dirty=%v cursor=%d, want cache=0 dirty=true cursor=1",
				len(app.commitCache), app.savedReview.dirty, app.commitsCursor)
		}
	})

	t.Run("jump_note_filters_hidden_sorts_and_resolves_line_hunk", func(t *testing.T) {
		app := New(changeset.Options{Mode: changeset.ModeUnified, NoAgentNotes: true})
		app.width, app.height = 120, 30
		app.applyEntries([]changeset.FileEntry{
			{Path: "a.go", Status: changeset.StatusModified, Added: 2},
			{Path: "b.go", Status: changeset.StatusModified, Added: 1},
		})
		app.onPatchLoaded(0, changeset.FileDiff{
			Entry:  app.slots[0].entry,
			Loaded: true,
			Hunks: []changeset.Hunk{
				{
					Header: "@@ -1,1 +1,2 @@", OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 2,
					Lines: []changeset.DiffLine{
						{Kind: changeset.LineContext, OldNum: 1, NewNum: 1, Text: "p1"},
						{Kind: changeset.LineAdd, NewNum: 2, Text: "p2"},
					},
				},
				{
					Header: "@@ -50,1 +51,2 @@", OldStart: 50, OldCount: 1, NewStart: 51, NewCount: 2,
					Lines: []changeset.DiffLine{
						{Kind: changeset.LineContext, OldNum: 50, NewNum: 51, Text: "p51"},
						{Kind: changeset.LineAdd, NewNum: 52, Text: "p52"},
					},
				},
			},
		})
		app.onPatchLoaded(1, changeset.FileDiff{
			Entry:  app.slots[1].entry,
			Loaded: true,
			Hunks: []changeset.Hunk{{
				Header: "@@ -1,1 +1,2 @@", OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 2,
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineContext, OldNum: 1, NewNum: 1, Text: "b1"},
					{Kind: changeset.LineAdd, NewNum: 2, Text: "b2"},
				},
			}},
		})

		// Hidden agent note on a.go hunk 1, plus two user notes appended out-of-order:
		// b.go first, then a.go line 52 (with Hunk==0 so jumpNote must resolve hunk 2!).
		app.notes = []changeset.Note{
			{FilePath: "a.go", Hunk: 1, Kind: "agent", Summary: "hidden agent note"},
			{FilePath: "b.go", Hunk: 1, Kind: "user", Summary: "second in stream"},
			{FilePath: "a.go", Line: 52, Side: "new", Kind: "user", Summary: "first in stream (hunk 2)"},
		}
		app.scrollY = 0
		app.jumpNote(1)
		wantHunk2 := app.layout.offsets[0] + hunkLandingOffset(&app.slots[0], 1)
		if app.scrollY != wantHunk2 {
			t.Fatalf("first jumpNote(1) landed on scrollY=%d, want a.go hunk 2 (%d)", app.scrollY, wantHunk2)
		}
		app.jumpNote(1)
		wantFileB := app.layout.offsets[1] + hunkLandingOffset(&app.slots[1], 0)
		if app.scrollY != wantFileB {
			t.Fatalf("second jumpNote(1) landed on scrollY=%d, want b.go (%d)", app.scrollY, wantFileB)
		}
	})

	t.Run("expanded_context_old_line_numbers_and_blame", func(t *testing.T) {
		sim := newTestSimScreen(t, 110, 24)
		app := New(changeset.Options{
			Mode:        changeset.ModeUnified,
			LineNumbers: true,
			Blame:       true,
		})
		app.screen = sim
		app.width, app.height = 110, 24
		entry := changeset.FileEntry{Path: "ctx.go", Status: changeset.StatusModified, Added: 2}
		app.applyEntries([]changeset.FileEntry{entry})
		// Hunk 0 adds 2 net lines (OldStart=1,OldCount=1 -> next old line is 2; NewStart=1,NewCount=3 -> next new line is 4).
		app.onPatchLoaded(0, changeset.FileDiff{
			Entry:  entry,
			Loaded: true,
			Hunks: []changeset.Hunk{
				{
					Header: "@@ -1,1 +1,3 @@", OldStart: 1, OldCount: 1, NewStart: 1, NewCount: 3,
					Lines: []changeset.DiffLine{
						{Kind: changeset.LineContext, OldNum: 1, NewNum: 1, Text: "package ctx"},
						{Kind: changeset.LineAdd, NewNum: 2, Text: "var a = 1"},
						{Kind: changeset.LineAdd, NewNum: 3, Text: "var b = 2"},
					},
				},
				{
					Header: "@@ -10,1 +12,1 @@", OldStart: 10, OldCount: 1, NewStart: 12, NewCount: 1,
					Lines: []changeset.DiffLine{
						{Kind: changeset.LineContext, OldNum: 10, NewNum: 12, Text: "func end() {}"},
					},
				},
			},
		})
		app.slots[0].blame = map[int]changeset.BlameLine{
			4: {Hash: "abcdef1", Author: "Alice", Age: "2d"},
		}
		app.slots[0].expandedGaps = map[int]gapState{
			1: {topLines: []string{"const mid = 42"}},
		}
		app.layout.updateFile(app.slots, 0, false, app.opts.HunkHeaders)
		app.render()

		found := false
		for y := range 24 {
			row := screenRowText(sim, y, 110)
			if strings.Contains(row, "const mid = 42") {
				found = true
				if !strings.Contains(row, "Alice") {
					t.Fatalf("expanded context row missing blame author 'Alice': %q", row)
				}
				if !strings.Contains(row, "   2    4 ") {
					t.Fatalf("expanded context row has wrong old/new line numbers (want '   2    4 '): %q", row)
				}
			}
		}
		if !found {
			t.Fatal("expanded context row 'const mid = 42' not rendered")
		}
	})

	t.Run("cjk_marquee_display_width_and_panning", func(t *testing.T) {
		// 10 CJK runes = 20 display columns. In a 12-column marquee gap, it must clip to <= 12 cols and pan!
		s := "漢字テスト漢字テスト"
		sliced := marqueeSliceAt(s, 12, 0)
		if w := textDisplayWidth(sliced); w > 12 {
			t.Fatalf("marqueeSliceAt display width = %d (> 12) for %q", w, sliced)
		}
		app := New(changeset.Options{})
		app.showCommitsSidebar = true
		app.marqueeText = s
		app.marqueeGap = [2]int{20, 32} // gapW = 12 cols (< 20 display cols)
		app.panMarqueeTo(4)
		if app.currentMarqueeOffset() != 4 {
			t.Fatalf("panMarqueeTo(4) on 20-col CJK marquee gave offset=%d, want 4", app.currentMarqueeOffset())
		}
	})

	t.Run("modal_wheel_isolation_and_unicode_agent_picker", func(t *testing.T) {
		sim := newTestSimScreen(t, 120, 32)
		app := New(changeset.Options{Mode: changeset.ModeUnified})
		app.screen = sim
		app.width, app.height = 120, 32
		many := make([]changeset.DiffLine, 50)
		for i := range many {
			many[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "line"}
		}
		entry := changeset.FileEntry{Path: "m.go", Status: changeset.StatusModified, Added: 50}
		app.applyEntries([]changeset.FileEntry{entry})
		app.onPatchLoaded(0, changeset.FileDiff{
			Entry:  entry,
			Loaded: true,
			Hunks:  []changeset.Hunk{{Header: "@@ -1,0 +1,50 @@", OldStart: 1, OldCount: 0, NewStart: 1, NewCount: 50, Lines: many}},
		})
		app.scrollY = 5
		app.activeMenu = menuView
		app.menuBox = [4]int{1, 1, 24, 12}

		// Wheel event OUTSIDE menuBox while dropdown menu is open must NOT scroll background diff.
		app.handleMouse(tcell.NewEventMouse(90, 20, tcell.WheelDown, tcell.ModNone))
		if app.scrollY != 5 {
			t.Fatalf("wheel outside open menu scrolled background diff to scrollY=%d, want 5", app.scrollY)
		}

		// Unicode title with byte-expanding lowercase ('Ⱥ' -> 'ⱥ') must not panic in drawAgentPicker!
		app.activeMenu = menuNone
		app.showAgentPicker = true
		app.agentFilter = "target"
		app.agentSessions = []agents.Session{{
			ID:       "sess-u",
			Provider: agents.ProviderClaude,
			Title:    "ȺbC Target",
		}}
		app.drawAgentPicker(120, 32)
	})

	t.Run("fastscreen_fini_resets_terminal_protocols", func(t *testing.T) {
		sim := tcell.NewSimulationScreen("UTF-8")
		if err := sim.Init(); err != nil {
			t.Fatalf("sim.Init: %v", err)
		}
		var out bytes.Buffer
		fs := newFastScreen(sim, &out)
		fs.useRaw = true
		fs.lastTitle = "gdiff · main"
		fs.activeImage = 7
		fs.Fini()
		s := out.String()
		for _, seq := range []string{"\x1b]8;;\x07", "\x1b]9;4;0\x07", "\x1b_Ga=d", "\x1b]2;\x07", "\x1b[?2026l\x1b[0m\x1b[?25h"} {
			if !strings.Contains(s, seq) {
				t.Fatalf("fastScreen.Fini() missing cleanup sequence %q in %q", seq, s)
			}
		}
	})
}
