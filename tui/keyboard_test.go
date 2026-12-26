package tui

import (
	"fmt"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestCtrlCDismissesEveryModalWithoutQuitting(t *testing.T) {
	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	now := time.Date(2026, 12, 22, 22, 0, 0, 0, time.UTC)
	app.nowFn = func() time.Time { return now }
	app.width, app.height = 120, 28
	ctx := t.Context()

	// 1. Input mode (filter)
	app.inputMode = inputFilter
	app.inputBuf = "foo"
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.inputMode != inputNone {
		t.Fatalf("Ctrl-C in inputFilter should exit input without quitting, quit=%v mode=%v", quit, app.inputMode)
	}
	now = now.Add(2 * time.Second)

	// 2. Command Palette (also cancels live theme preview)
	app.showPalette = true
	app.paletteBuf = "theme: dracula"
	app.syncPaletteThemePreview()
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showPalette || app.themePreviewActive {
		t.Fatalf("Ctrl-C in palette should close and revert preview, quit=%v show=%v prev=%v", quit, app.showPalette, app.themePreviewActive)
	}
	now = now.Add(2 * time.Second)

	// 3. Menu dropdown
	app.activeMenu = menuView
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.activeMenu != menuNone {
		t.Fatalf("Ctrl-C in menu should close without quitting, quit=%v menu=%v", quit, app.activeMenu)
	}
	now = now.Add(2 * time.Second)

	// 4. Help overlay
	app.showHelp = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showHelp {
		t.Fatalf("Ctrl-C in help should close without quitting, quit=%v showHelp=%v", quit, app.showHelp)
	}
	now = now.Add(2 * time.Second)

	// 5. Search modal
	app.showSearchModal = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showSearchModal {
		t.Fatalf("Ctrl-C in search modal should close without quitting, quit=%v show=%v", quit, app.showSearchModal)
	}
	now = now.Add(2 * time.Second)

	// 6. Agent picker (editMsg -> filter -> closed)
	app.showAgentPicker = true
	app.agentEditMsg = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.agentEditMsg || !app.showAgentPicker {
		t.Fatalf("Ctrl-C in agentEditMsg should exit edit mode first, quit=%v edit=%v show=%v", quit, app.agentEditMsg, app.showAgentPicker)
	}
	now = now.Add(2 * time.Second)
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showAgentPicker {
		t.Fatalf("Ctrl-C in agentPicker should close without quitting, quit=%v show=%v", quit, app.showAgentPicker)
	}
	now = now.Add(2 * time.Second)

	// 7. Commit prompt bar
	app.showCommitsSidebar = true
	app.commitPromptFocused = true
	app.commitPromptBuf = "keep draft"
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.commitPromptFocused || app.commitPromptBuf != "keep draft" {
		t.Fatalf("Ctrl-C in commit prompt should blur keeping draft, quit=%v focus=%v buf=%q", quit, app.commitPromptFocused, app.commitPromptBuf)
	}
}

func TestConsistentListNavigationKeys(t *testing.T) {
	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.width, app.height = 120, 28
	ctx := t.Context()

	// Palette: End / Home / PgUp / PgDn
	app.showPalette = true
	nCmds := len(app.paletteCommands())
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	if app.paletteIdx != nCmds-1 {
		t.Fatalf("palette End expected %d, got %d", nCmds-1, app.paletteIdx)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyHome, 0, tcell.ModNone))
	if app.paletteIdx != 0 {
		t.Fatalf("palette Home expected 0, got %d", app.paletteIdx)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.paletteIdx != 10 {
		t.Fatalf("palette PgDn expected 10, got %d", app.paletteIdx)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.paletteIdx != 0 {
		t.Fatalf("palette PgUp expected 0, got %d", app.paletteIdx)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))

	// Menu: Tab/Backtab switch menus, Up wraps to last item, Down wraps to first, Home/End skip separators.
	app.activeMenu = menuView
	app.menuCursor = 0
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	viewItems := app.menuItems(menuView)
	if app.menuCursor != len(viewItems)-1 || viewItems[app.menuCursor].separator {
		t.Fatalf("menu Up wrap expected last non-sep item %d, got %d", len(viewItems)-1, app.menuCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.menuCursor != 0 {
		t.Fatalf("menu Down wrap expected 0, got %d", app.menuCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	if app.menuCursor != len(viewItems)-1 {
		t.Fatalf("menu End expected %d, got %d", len(viewItems)-1, app.menuCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyHome, 0, tcell.ModNone))
	if app.menuCursor != 0 {
		t.Fatalf("menu Home expected 0, got %d", app.menuCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.activeMenu != menuNavigate {
		t.Fatalf("menu Tab expected menuNavigate, got %v", app.activeMenu)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	if app.activeMenu != menuView {
		t.Fatalf("menu Backtab expected menuView, got %v", app.activeMenu)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))

	// Search modal: Backtab (reverse 3-tab cycle: modified -> commits -> repo), End, Home, PgDn, PgUp
	app.showSearchModal = true
	app.searchScope = search.ScopeModified
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	if app.searchScope != search.ScopeCommits {
		t.Fatalf("search Backtab expected ScopeCommits, got %v", app.searchScope)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	if app.searchScope != search.ScopeRepo {
		t.Fatalf("search second Backtab expected ScopeRepo, got %v", app.searchScope)
	}
	app.searchMatches = make([]search.Match, 15)
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	if app.searchCursor != 14 {
		t.Fatalf("search End expected 14, got %d", app.searchCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.searchCursor != 4 {
		t.Fatalf("search PgUp expected 4, got %d", app.searchCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.searchCursor != 14 {
		t.Fatalf("search PgDn expected 14, got %d", app.searchCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyHome, 0, tcell.ModNone))
	if app.searchCursor != 0 {
		t.Fatalf("search Home expected 0, got %d", app.searchCursor)
	}
	app.showSearchModal = false

	// Agent picker: PgDn / PgUp
	app.showAgentPicker = true
	app.agentSessions = make([]agents.Session, 16)
	app.agentCursor = 0
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.agentCursor != 10 {
		t.Fatalf("agent PgDn expected 10, got %d", app.agentCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.agentCursor != 0 {
		t.Fatalf("agent PgUp expected 0, got %d", app.agentCursor)
	}
	app.showAgentPicker = false

	// Commits sidebar: j/k/g/G/Home/End parity when focused
	app.showSidebar = true
	app.focusSidebar = true
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "aaa", Short: "aaa", Subject: "first"},
		{Hash: "bbb", Short: "bbb", Subject: "second"},
		{Hash: "ccc", Short: "ccc", Subject: "third"},
	}
	app.commitsCursor = 0
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'G', tcell.ModNone))
	if app.commitsCursor != 2 {
		t.Fatalf("commits G expected 2, got %d", app.commitsCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'g', tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("commits g expected 0, got %d", app.commitsCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	if app.commitsCursor != 2 {
		t.Fatalf("commits End expected 2, got %d", app.commitsCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyHome, 0, tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("commits Home expected 0, got %d", app.commitsCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone))
	if app.commitsCursor != 1 {
		t.Fatalf("commits j expected 1, got %d", app.commitsCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("commits k expected 0, got %d", app.commitsCursor)
	}

	// Wrap enabled prevents h/l/Left/Right from accumulating hidden scrollX.
	app.opts.Wrap = true
	app.scrollX = 0
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	if app.scrollX != 0 {
		t.Fatalf("expected scrollX=0 when Wrap is enabled, got %d", app.scrollX)
	}
}

func TestTabFocusInCommitsModeAndShiftTThemeReverse(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24
	ctx := t.Context()

	// Seed scrollable diff content.
	lines := make([]changeset.DiffLine, 40)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "line"}
	}
	e := changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified, Added: 40}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, changeset.FileDiff{Entry: e, Loaded: true, Hunks: []changeset.Hunk{{Header: "@@ -1,0 +1,40 @@", NewStart: 1, NewCount: 40, Lines: lines}}})

	app.showCommitsSidebar = true
	app.focusSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "aaa", Short: "aaa", Subject: "first"},
		{Hash: "bbb", Short: "bbb", Subject: "second"},
	}
	app.commitsCursor = 0

	// Tab switches focus commits -> diff -> agent -> commits.
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.focusSidebar || app.commitPromptFocused || app.statusMsg != "focus: diff" {
		t.Fatalf("expected Tab to focus diff, got focusSidebar=%v prompt=%v status=%q", app.focusSidebar, app.commitPromptFocused, app.statusMsg)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitsCursor != 0 || app.scrollY != 1 {
		t.Fatalf("expected Down in diff focus to scroll diff (cursor=0, scrollY=1), got cursor=%d scrollY=%d",
			app.commitsCursor, app.scrollY)
	}

	// Tab focuses the agent prompt box.
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.focusSidebar || !app.commitPromptFocused || app.statusMsg != "focus: agent" {
		t.Fatalf("expected Tab to focus agent prompt, got focusSidebar=%v prompt=%v status=%q", app.focusSidebar, app.commitPromptFocused, app.statusMsg)
	}

	// Tab from the agent prompt box cycles back to commits sidebar; Down moves commits cursor.
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !app.focusSidebar || app.commitPromptFocused || app.statusMsg != "focus: commits" {
		t.Fatalf("expected Tab to focus commits, got focusSidebar=%v prompt=%v status=%q", app.focusSidebar, app.commitPromptFocused, app.statusMsg)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitsCursor != 1 {
		t.Fatalf("expected Down in commits focus to move cursor to 1, got %d", app.commitsCursor)
	}

	// With sidebar hidden, Tab toggles diff <-> agent.
	app.showCommitsSidebar = false
	app.showSidebar = false
	app.focusSidebar = false
	app.commitPromptFocused = false
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !app.commitPromptFocused || app.statusMsg != "focus: agent" {
		t.Fatalf("expected Tab without sidebar to focus agent, got prompt=%v status=%q", app.commitPromptFocused, app.statusMsg)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.commitPromptFocused || app.focusSidebar || app.statusMsg != "focus: diff" {
		t.Fatalf("expected Tab from agent without sidebar to focus diff, got prompt=%v sidebar=%v status=%q", app.commitPromptFocused, app.focusSidebar, app.statusMsg)
	}

	// 't' cycles forward, 'T' (Shift+T) cycles back to original theme.
	origTheme := app.opts.Theme
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModNone))
	if app.opts.Theme == origTheme {
		t.Fatalf("expected 't' to change theme from %q", origTheme)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'T', tcell.ModNone))
	if app.opts.Theme != origTheme {
		t.Fatalf("expected 'T' to cycle theme back to %q, got %q", origTheme, app.opts.Theme)
	}
}

func TestMenuMnemonicsAltAndUnderline(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24
	ctx := t.Context()

	// Verify underlined mnemonic letters on the menu bar.
	app.render()
	for _, sp := range app.menuSpecs() {
		if sp.id == menuHelp {
			continue
		}
		r, _, st, _ := sim.GetContent(sp.left+1, 0)
		_, _, attrs := st.Decompose()
		if string(r) != sp.label[:1] || attrs&tcell.AttrUnderline == 0 {
			t.Fatalf("expected menu %q mnemonic %q underlined at x=%d, got rune=%q attrs=%v",
				sp.label, sp.label[:1], sp.left+1, r, attrs)
		}
	}

	// Alt+V, Alt+N, Alt+A, Alt+T open and switch between menus cleanly.
	cases := []struct {
		r    rune
		want menuID
	}{
		{'v', menuView},
		{'n', menuNavigate},
		{'a', menuAgent},
		{'t', menuTheme},
	}
	for _, tc := range cases {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, tc.r, tcell.ModAlt))
		if app.activeMenu != tc.want {
			t.Fatalf("expected Alt+%c to open menu %v, got %v", tc.r, tc.want, app.activeMenu)
		}
	}
}

func TestDoubleCtrlCAndShiftQQuit(t *testing.T) {
	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	now := time.Date(2026, 12, 22, 22, 6, 0, 0, time.UTC)
	app.nowFn = func() time.Time { return now }
	ctx := t.Context()

	// Single Ctrl-C with a menu open dismisses the menu and arms double-Ctrl-C.
	app.activeMenu = menuView
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.activeMenu != menuNone {
		t.Fatalf("first Ctrl-C should dismiss menu without quitting, quit=%v menu=%v", quit, app.activeMenu)
	}
	if app.statusMsg != "press Ctrl-C again to quit" {
		t.Fatalf("unexpected statusMsg after first Ctrl-C: %q", app.statusMsg)
	}

	// Second Ctrl-C within 1s quits even if another overlay opened in between.
	now = now.Add(400 * time.Millisecond)
	app.showHelp = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); !quit {
		t.Fatal("second Ctrl-C within 1s should quit")
	}

	// Expired Ctrl-C window (> 1s) dismisses instead of quitting.
	app.lastCtrlCAt = time.Time{}
	app.showHelp = true
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone))
	now = now.Add(2 * time.Second)
	app.showHelp = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showHelp {
		t.Fatalf("expired second Ctrl-C should dismiss help without quitting, quit=%v help=%v", quit, app.showHelp)
	}

	// Shift+Q ('Q') quits immediately alongside 'q'.
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'Q', tcell.ModNone)); !quit {
		t.Fatal("expected Shift+Q ('Q') to quit")
	}
}

func TestPgUpPgDnFollowsTabFocus(t *testing.T) {
	app := New(changeset.Options{
		Theme:       "github-dark-default",
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
	})
	app.width, app.height = 120, 20
	ctx := t.Context()

	// Seed enough files and diff lines to page both panes.
	entries := make([]changeset.FileEntry, 30)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: fmt.Sprintf("pkg/file_%02d.go", i), Status: changeset.StatusModified, Added: 1}
	}
	app.applyEntries(entries)
	lines := make([]changeset.DiffLine, 80)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineContext, OldNum: i + 1, NewNum: i + 1, Text: fmt.Sprintf("line %d", i)}
	}
	app.onPatchLoaded(0, changeset.FileDiff{
		Entry:  entries[0],
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,80 +1,80 @@", OldStart: 1, OldCount: 80, NewStart: 1, NewCount: 80, Lines: lines}},
	})

	// 1. Tab cycles diff -> agent -> files sidebar: PgDn/PgUp page sidebarCursor without scrolling diff.
	app.syncSidebarToActive()
	startCursor := app.sidebarCursor
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !app.commitPromptFocused {
		t.Fatal("expected first Tab from diff to focus agent box")
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !app.focusSidebar || app.commitPromptFocused {
		t.Fatal("expected second Tab from agent to focus sidebar")
	}
	fileStep := max(1, app.sidebarPanelH())
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.sidebarCursor != startCursor+fileStep {
		t.Fatalf("files PgDn expected sidebarCursor=%d, got %d", startCursor+fileStep, app.sidebarCursor)
	}
	if app.diffTargetY() != 0 {
		t.Fatalf("files PgDn must not scroll diff pane, got diffTargetY=%d", app.diffTargetY())
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.sidebarCursor != startCursor {
		t.Fatalf("files PgUp expected sidebarCursor=%d, got %d", startCursor, app.sidebarCursor)
	}

	// 2. Tab returns focus to diff pane: PgDn/PgUp scroll diff and leave sidebarCursor on active file.
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.focusSidebar {
		t.Fatal("expected second Tab to focus diff pane")
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.sidebarCursor != startCursor {
		t.Fatalf("diff PgDn expected sidebarCursor=%d, got %d", startCursor, app.sidebarCursor)
	}
	if app.diffTargetY() <= 0 {
		t.Fatalf("diff PgDn expected diffTargetY > 0, got %d", app.diffTargetY())
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.diffTargetY() != 0 {
		t.Fatalf("diff PgUp expected diffTargetY=0, got %d", app.diffTargetY())
	}

	// 3. Commits sidebar focused: PgDn/PgUp page commitsCursor, Shift+PgDn extends commit range.
	app.commits = make([]git.CommitMeta, 12)
	for i := range app.commits {
		app.commits[i] = git.CommitMeta{
			Hash:    fmt.Sprintf("%040d", i),
			Short:   fmt.Sprintf("%07d", i),
			Day:     "Dec 23, 2026",
			Subject: fmt.Sprintf("commit %d", i),
		}
	}
	app.showCommitsSidebar = true
	app.commitFilterDirty = true
	app.commitsCursor = 0
	app.focusSidebar = true
	commitStep := max(1, app.commitsCardViewportH()/commitCardHeight)

	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.commitsCursor != commitStep {
		t.Fatalf("commits PgDn expected commitsCursor=%d, got %d", commitStep, app.commitsCursor)
	}
	if app.diffTargetY() != 0 {
		t.Fatalf("commits PgDn must not scroll diff pane, got diffTargetY=%d", app.diffTargetY())
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.commitsCursor != 0 {
		t.Fatalf("commits PgUp expected commitsCursor=0, got %d", app.commitsCursor)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModShift))
	if app.commitsRangeAnchor != 0 || app.commitsCursor != commitStep {
		t.Fatalf("commits Shift+PgDn expected anchor=0 cursor=%d, got anchor=%d cursor=%d", commitStep, app.commitsRangeAnchor, app.commitsCursor)
	}

	// 4. Tab in commits mode returns focus to diff pane: PgDn leaves commitsCursor put.
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.focusSidebar {
		t.Fatal("expected Tab to unfocus commits sidebar")
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.commitsCursor != commitStep {
		t.Fatalf("diff PgDn in commits mode must not move commitsCursor, got %d", app.commitsCursor)
	}
	if app.diffTargetY() <= 0 {
		t.Fatalf("diff PgDn in commits mode expected diffTargetY > 0, got %d", app.diffTargetY())
	}
}

func TestFocusRespectingVerticalAndPageKeys(t *testing.T) {
	ctx := t.Context()
	app := New(changeset.Options{
		Theme:       "github-dark-default",
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
	})
	app.width, app.height = 120, 28

	// Build enough lines so code view can scroll freely.
	lines := make([]changeset.DiffLine, 80)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineContext, OldNum: i + 1, NewNum: i + 1, Text: "line"}
	}
	entries := make([]changeset.FileEntry, 40)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "dir/file" + string(rune('a'+(i%26))) + ".go", Status: changeset.StatusModified, Added: 1}
	}
	app.applyEntries(entries)
	app.onPatchLoaded(0, changeset.FileDiff{
		Entry:  entries[0],
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,80 +1,80 @@", OldStart: 1, OldCount: 80, NewStart: 1, NewCount: 80, Lines: lines}},
	})
	app.layout.rebuild(app.slots, false, true)

	// 1. File sidebar focused: PgDn/PgUp/d/u page sidebarCursor without scrolling code view.
	app.focusSidebar = true
	app.sidebarCursor = 0
	app.scrollY = 0
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.sidebarCursor == 0 || app.scrollY != 0 {
		t.Fatalf("file sidebar PgDn should move sidebarCursor (not scrollY): cursor=%d scrollY=%d", app.sidebarCursor, app.scrollY)
	}
	afterPgDn := app.sidebarCursor
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'u', tcell.ModNone))
	if app.sidebarCursor >= afterPgDn || app.scrollY != 0 {
		t.Fatalf("file sidebar 'u' should move sidebarCursor up (not scrollY): before=%d after=%d scrollY=%d", afterPgDn, app.sidebarCursor, app.scrollY)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, 'd', tcell.ModNone))
	if app.sidebarCursor <= 0 || app.scrollY != 0 {
		t.Fatalf("file sidebar 'd' should move sidebarCursor down (not scrollY): cursor=%d scrollY=%d", app.sidebarCursor, app.scrollY)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.sidebarCursor != 0 || app.scrollY != 0 {
		t.Fatalf("file sidebar PgUp should return cursor toward 0 (not scrollY): cursor=%d scrollY=%d", app.sidebarCursor, app.scrollY)
	}

	// 2. Commit mode with code view focused: Up/Down scroll code view and cancel momentum without changing commitsCursor.
	app.showCommitsSidebar = true
	app.commits = make([]git.CommitMeta, 12)
	for i := range app.commits {
		app.commits[i] = git.CommitMeta{Hash: "h" + string(rune('a'+i)), Short: "h" + string(rune('a'+i)), Subject: "commit"}
	}
	app.commitsCursor = 0
	app.focusSidebar = false
	app.scrollY = 5
	app.scrollCur = 5
	app.scrollTarget = 25
	app.scrollVel = 40
	app.scrollDuration = 0.5
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitsCursor != 0 || app.scrollY != 6 || app.hasPendingScroll() || app.scrollVel != 0 {
		t.Fatalf("commit mode code-view Down: cursor=%d scrollY=%d pending=%v vel=%v (want 0, 6, false, 0)", app.commitsCursor, app.scrollY, app.hasPendingScroll(), app.scrollVel)
	}
	app.scrollTarget = 0
	app.scrollVel = -40
	app.scrollDuration = 0.5
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.commitsCursor != 0 || app.scrollY != 5 || app.hasPendingScroll() || app.scrollVel != 0 {
		t.Fatalf("commit mode code-view Up: cursor=%d scrollY=%d pending=%v vel=%v (want 0, 5, false, 0)", app.commitsCursor, app.scrollY, app.hasPendingScroll(), app.scrollVel)
	}

	// 3. Commit sidebar focused: PgDn/PgUp/d/u page commitsCursor without scrolling code view.
	app.focusSidebar = true
	app.scrollY = 5
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone))
	if app.commitsCursor == 0 || app.scrollY != 5 {
		t.Fatalf("commit sidebar PgDn should move commitsCursor (not scrollY): cursor=%d scrollY=%d", app.commitsCursor, app.scrollY)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyPgUp, 0, tcell.ModNone))
	if app.commitsCursor != 0 || app.scrollY != 5 {
		t.Fatalf("commit sidebar PgUp should return commitsCursor to 0 (not scrollY): cursor=%d scrollY=%d", app.commitsCursor, app.scrollY)
	}
}

func TestMouseClicksTransferFocusBetweenSidebarAndCodePane(t *testing.T) {
	ctx := t.Context()
	app := New(changeset.Options{
		Theme:       "github-dark-default",
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
	})
	app.width, app.height = 120, 28

	lines := make([]changeset.DiffLine, 40)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineContext, OldNum: i + 1, NewNum: i + 1, Text: "line"}
	}
	entries := []changeset.FileEntry{
		{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1},
		{Index: 1, Path: "b.go", Status: changeset.StatusModified, Added: 1},
		{Index: 2, Path: "c.go", Status: changeset.StatusModified, Added: 1},
	}
	app.applyEntries(entries)
	for i, e := range entries {
		app.onPatchLoaded(i, changeset.FileDiff{
			Entry:  e,
			Loaded: true,
			Hunks:  []changeset.Hunk{{Header: "@@ -1,40 +1,40 @@", OldStart: 1, OldCount: 40, NewStart: 1, NewCount: 40, Lines: lines}},
		})
	}
	app.layout.rebuild(app.slots, false, true)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 28)
	app.screen = sim
	app.render()

	// 1. Clicking filename "c.go" (row 2 of sidebar) focuses file sidebar; Up moves sidebarCursor without moving scrollY.
	app.focusSidebar = false
	app.handleMouse(tcell.NewEventMouse(4, topBodyY+2, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(4, topBodyY+2, tcell.ButtonNone, tcell.ModNone))
	if !app.focusSidebar {
		t.Fatal("clicking file in sidebar should set focusSidebar=true")
	}
	clickedScroll := app.scrollY
	clickedCursor := app.sidebarCursor
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.sidebarCursor != clickedCursor-1 || app.scrollY != clickedScroll {
		t.Fatalf("after clicking file, Up should move sidebarCursor (%d -> %d) without scrolling code (%d -> %d)",
			clickedCursor, app.sidebarCursor, clickedScroll, app.scrollY)
	}

	// 2. Clicking inside code pane transfers focus back to code pane; Up scrolls code.
	codeX := app.sidebarWidth() + 10
	app.handleMouse(tcell.NewEventMouse(codeX, topBodyY+4, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(codeX, topBodyY+4, tcell.ButtonNone, tcell.ModNone))
	if app.focusSidebar {
		t.Fatal("clicking inside code pane should set focusSidebar=false")
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.scrollY != clickedScroll-1 {
		t.Fatalf("after clicking code pane, Up should scroll code (%d -> %d)", clickedScroll, app.scrollY)
	}

	// 3. In Commit Mode, clicking a commit card sets focusSidebar=true; clicking code pane clears it.
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "aaa", Short: "aaa", Subject: "first"},
		{Hash: "bbb", Short: "bbb", Subject: "second"},
	}
	app.commitsCursor = 0
	app.focusSidebar = false
	app.render()
	if len(app.commitHits) > 0 {
		ch := app.commitHits[0]
		app.handleMouse(tcell.NewEventMouse(4, ch.startY+1, tcell.Button1, tcell.ModNone))
		app.handleMouse(tcell.NewEventMouse(4, ch.startY+1, tcell.ButtonNone, tcell.ModNone))
		if !app.focusSidebar {
			t.Fatal("clicking commit card should set focusSidebar=true")
		}
	}
	app.handleMouse(tcell.NewEventMouse(codeX, topBodyY+4, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(codeX, topBodyY+4, tcell.ButtonNone, tcell.ModNone))
	if app.focusSidebar {
		t.Fatal("clicking code pane in commit mode should set focusSidebar=false")
	}
	beforeScroll := app.scrollY
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitsCursor != 0 || app.scrollY != beforeScroll+1 {
		t.Fatalf("after clicking code pane in commit mode, Down should scroll code: cursor=%d scrollY=%d->%d",
			app.commitsCursor, beforeScroll, app.scrollY)
	}

	// 4. Wheel-scrolling over the code pane clears focusSidebar and keeps the sidebar synced to the active file.
	app.showCommitsSidebar = false
	app.stopMomentum()
	app.scrollY = app.streamCommitHeaderHeight() + app.layout.offsets[1] - 1
	app.sidebarCursor = app.sidebarFileToRow[0]
	app.focusSidebar = true
	app.handleMouse(tcell.NewEventMouse(codeX, topBodyY+4, tcell.WheelDown, tcell.ModNone))
	if app.focusSidebar {
		t.Fatal("wheel-scrolling over code pane should set focusSidebar=false so active file tracks scroll")
	}
	wantRow := app.sidebarFileToRow[1]
	if app.activeFileIdx() != 1 || app.sidebarCursor != wantRow {
		t.Fatalf("after wheel-scrolling into b.go, expected activeFileIdx=1 and sidebarCursor=%d, got active=%d cursor=%d (scrollY=%d offset1=%d)",
			wantRow, app.activeFileIdx(), app.sidebarCursor, app.scrollY, app.layout.offsets[1])
	}

	// 5. Clicking the vertical scrollbar transfers focus back to the code pane.
	app.focusSidebar = true
	app.render()
	sbX := app.width - 1
	app.handleMouse(tcell.NewEventMouse(sbX, topBodyY+4, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(sbX, topBodyY+4, tcell.ButtonNone, tcell.ModNone))
	if app.focusSidebar {
		t.Fatal("clicking vertical scrollbar should set focusSidebar=false")
	}

	// 6. Wheel-scrolling on the menu bar or footer does not steal sidebar focus.
	app.focusSidebar = true
	app.handleMouse(tcell.NewEventMouse(codeX, 0, tcell.WheelDown, tcell.ModNone))
	if !app.focusSidebar {
		t.Fatal("wheel-scrolling on menu bar should not clear focusSidebar")
	}
	app.handleMouse(tcell.NewEventMouse(codeX, app.height-1, tcell.WheelDown, tcell.ModNone))
	if !app.focusSidebar {
		t.Fatal("wheel-scrolling on footer should not clear focusSidebar")
	}

	// 7. Clicking the agent prompt bar clears focusSidebar.
	if promptH := app.commitPromptBarHeight(); promptH > 0 {
		app.focusSidebar = true
		app.handleMouse(tcell.NewEventMouse(codeX, app.height-1-promptH, tcell.Button1, tcell.ModNone))
		app.handleMouse(tcell.NewEventMouse(codeX, app.height-1-promptH, tcell.ButtonNone, tcell.ModNone))
		if app.focusSidebar || !app.commitPromptFocused {
			t.Fatalf("clicking agent prompt bar should set focusSidebar=false and commitPromptFocused=true, got sidebar=%v prompt=%v",
				app.focusSidebar, app.commitPromptFocused)
		}
	}

	// 8. Clicking inside the pinned commit header card clears focusSidebar.
	app.showCommitsSidebar = true
	app.commitPromptFocused = false
	app.focusSidebar = true
	app.commitMeta = &git.CommitMeta{Hash: "aaa", Short: "aaa", Subject: "first", Body: "details"}
	app.render()
	if diffTop := app.diffTopY(); diffTop > topBodyY {
		app.handleMouse(tcell.NewEventMouse(codeX, topBodyY, tcell.Button1, tcell.ModNone))
		app.handleMouse(tcell.NewEventMouse(codeX, topBodyY, tcell.ButtonNone, tcell.ModNone))
		if app.focusSidebar {
			t.Fatal("clicking pinned commit header card should set focusSidebar=false")
		}
	}
}
