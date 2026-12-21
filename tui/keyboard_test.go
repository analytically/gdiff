package tui

import (
	"testing"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestCtrlCDismissesEveryModalWithoutQuitting(t *testing.T) {
	app := New(changeset.Options{Theme: "github-dark-default", Mode: changeset.ModeUnified})
	app.width, app.height = 120, 28
	ctx := t.Context()

	// 1. Input mode (filter)
	app.inputMode = inputFilter
	app.inputBuf = "foo"
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.inputMode != inputNone {
		t.Fatalf("Ctrl-C in inputFilter should exit input without quitting, quit=%v mode=%v", quit, app.inputMode)
	}

	// 2. Command Palette (also cancels live theme preview)
	app.showPalette = true
	app.paletteBuf = "theme: dracula"
	app.syncPaletteThemePreview()
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showPalette || app.themePreviewActive {
		t.Fatalf("Ctrl-C in palette should close and revert preview, quit=%v show=%v prev=%v", quit, app.showPalette, app.themePreviewActive)
	}

	// 3. Menu dropdown
	app.activeMenu = menuView
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.activeMenu != menuNone {
		t.Fatalf("Ctrl-C in menu should close without quitting, quit=%v menu=%v", quit, app.activeMenu)
	}

	// 4. Help overlay
	app.showHelp = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showHelp {
		t.Fatalf("Ctrl-C in help should close without quitting, quit=%v showHelp=%v", quit, app.showHelp)
	}

	// 5. Search modal
	app.showSearchModal = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showSearchModal {
		t.Fatalf("Ctrl-C in search modal should close without quitting, quit=%v show=%v", quit, app.showSearchModal)
	}

	// 6. Agent picker (editMsg -> filter -> closed)
	app.showAgentPicker = true
	app.agentEditMsg = true
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.agentEditMsg || !app.showAgentPicker {
		t.Fatalf("Ctrl-C in agentEditMsg should exit edit mode first, quit=%v edit=%v show=%v", quit, app.agentEditMsg, app.showAgentPicker)
	}
	if quit := app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit || app.showAgentPicker {
		t.Fatalf("Ctrl-C in agentPicker should close without quitting, quit=%v show=%v", quit, app.showAgentPicker)
	}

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

	// Search modal: Backtab, End, Home, PgDn, PgUp
	app.showSearchModal = true
	app.searchScope = search.ScopeModified
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	if app.searchScope != search.ScopeRepo {
		t.Fatalf("search Backtab expected ScopeRepo, got %v", app.searchScope)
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
