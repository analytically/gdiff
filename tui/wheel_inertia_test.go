package tui

import (
	"context"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
)

func newInertiaTestApp(t *testing.T) (*App, *time.Time) {
	t.Helper()
	app := New(changeset.Options{Mode: changeset.ModeUnified, HunkHeaders: true})
	isDarwin := true
	app.darwinWheelOverride = &isDarwin
	app.screen = newTestSimScreen(t, 80, 20)
	app.width, app.height = 80, 20
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		app.wg.Wait()
	})
	app.runCtx = ctx
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	app.nowFn = func() time.Time { return now }
	app.eventTimeFn = func(tcell.Event) time.Time { return now }

	lines := make([]changeset.DiffLine, 200)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "x"}
	}
	entry := changeset.FileEntry{Path: "a.go", Status: changeset.StatusModified, Added: len(lines)}
	app.applyEntries([]changeset.FileEntry{entry})
	app.onPatchLoaded(0, changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,0 +1,200 @@", OldStart: 1, NewStart: 1, NewCount: len(lines), Lines: lines}},
	})
	app.render()
	return app, &now
}

// macOS keeps delivering inertial wheel ticks after the fingers leave the
// trackpad. Once a key is pressed, that tail must not undo keyboard scrolling.
func TestKeyPressCancelsTrackpadInertia(t *testing.T) {
	app, now := newInertiaTestApp(t)
	wheel := func(btn tcell.ButtonMask, after time.Duration) {
		*now = now.Add(after)
		app.handleMouse(tcell.NewEventMouse(40, 8, btn, tcell.ModNone))
	}
	up := func() {
		*now = now.Add(5 * time.Millisecond)
		app.handleKeyEvent(app.runCtx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	}
	for range 20 {
		wheel(tcell.WheelDown, 10*time.Millisecond)
	}
	if app.scrollY != 20 {
		t.Fatalf("setup: scrollY = %d, want 20", app.scrollY)
	}

	// Each Up moves one row even though the inertial tail keeps arriving.
	for i := 1; i <= 3; i++ {
		up()
		wheel(tcell.WheelDown, 40*time.Millisecond)
		wheel(tcell.WheelDown, 90*time.Millisecond)
		if want := 20 - i; app.scrollY != want {
			t.Fatalf("after Up #%d with inertia: scrollY = %d, want %d", i, app.scrollY, want)
		}
	}

	// Reversing direction is a new gesture and applies immediately.
	wheel(tcell.WheelUp, 20*time.Millisecond)
	if app.scrollY != 16 {
		t.Fatalf("reversed wheel: scrollY = %d, want 16", app.scrollY)
	}

	// Same direction after a pause is a new gesture too.
	up()
	wheel(tcell.WheelUp, 20*time.Millisecond)
	if app.scrollY != 15 {
		t.Fatalf("inertia after key: scrollY = %d, want 15", app.scrollY)
	}
	wheel(tcell.WheelUp, 300*time.Millisecond)
	if app.scrollY != 14 {
		t.Fatalf("new gesture after pause: scrollY = %d, want 14", app.scrollY)
	}

	// A key pressed with no recent wheel activity never mutes the wheel.
	*now = now.Add(time.Second)
	up()
	wheel(tcell.WheelDown, 5*time.Millisecond)
	if app.scrollY != 14 {
		t.Fatalf("wheel after idle key: scrollY = %d, want 14", app.scrollY)
	}
}

func TestKeyPressCancelsCommitsSidebarInertia(t *testing.T) {
	app, now := newInertiaTestApp(t)
	app.showCommitsSidebar = true
	app.showSidebar = true
	app.commits = make([]git.CommitMeta, 100)
	app.width = 160
	wheel := func() {
		*now = now.Add(10 * time.Millisecond)
		if !app.handleMouseWheelCommitsOnly(tcell.NewEventMouse(2, 8, tcell.WheelDown, tcell.ModNone)) {
			t.Fatal("wheel over commits sidebar was not handled")
		}
	}
	wheel()
	before := app.commitsScroll
	if before == 0 {
		t.Fatal("setup: commits sidebar did not scroll")
	}
	app.focusSidebar = true
	app.handleKeyEvent(app.runCtx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	before = app.commitsScroll
	wheel()
	if app.commitsScroll != before {
		t.Fatalf("inertia moved commits sidebar: %d, want %d", app.commitsScroll, before)
	}
}

func wheelAt(app *App, now *time.Time, btn tcell.ButtonMask, after time.Duration) {
	*now = now.Add(after)
	app.handleMouse(tcell.NewEventMouse(40, 8, btn, tcell.ModNone))
}

func pressKey(app *App, key tcell.Key, r rune) {
	app.handleKeyEvent(app.runCtx, tcell.NewEventKey(key, r, tcell.ModNone))
}

// A new swipe right after a key press is indistinguishable from inertia at
// first, so the mute must be short and repeated keys must not extend it.
func TestWheelInertiaMuteIsShortAndNotExtended(t *testing.T) {
	app, now := newInertiaTestApp(t)
	wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
	start := *now
	for app.scrollY <= 1 {
		if now.Sub(start) > time.Second {
			t.Fatal("wheel still muted 1s after the first key press")
		}
		if now.Sub(start) < 600*time.Millisecond {
			pressKey(app, tcell.KeyUp, 0)
			app.scrollY = 1
		}
		wheelAt(app, now, tcell.WheelDown, 20*time.Millisecond)
	}
	if got := now.Sub(start); got < 500*time.Millisecond {
		t.Fatalf("mute ended after %v, too short to cover inertia", got)
	}
}

func TestNonNavigationKeysDoNotMuteWheel(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*App)
		r     rune
	}{
		{"non-navigation key", func(*App) {}, 'V'},
		{"typing in commit prompt", func(a *App) { a.commitPromptFocused = true }, 'j'},
		{"typing in note input", func(a *App) { a.inputMode = inputNote }, 'j'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, now := newInertiaTestApp(t)
			wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
			tc.setup(app)
			pressKey(app, tcell.KeyRune, tc.r)
			before := app.scrollY
			wheelAt(app, now, tcell.WheelDown, 20*time.Millisecond)
			if app.scrollY != before+1 {
				t.Fatalf("scrollY = %d, want %d", app.scrollY, before+1)
			}
		})
	}
}

func TestWheelInertiaMuteOnlyOnDarwin(t *testing.T) {
	app, now := newInertiaTestApp(t)
	isDarwin := false
	app.darwinWheelOverride = &isDarwin
	app.runCtx = nil // apply wheel steps immediately instead of gliding
	wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
	pressKey(app, tcell.KeyDown, 0)
	before := app.scrollY
	wheelAt(app, now, tcell.WheelDown, 20*time.Millisecond)
	if app.scrollY <= before {
		t.Fatalf("wheel muted off macOS: scrollY = %d, want > %d", app.scrollY, before)
	}
}

// Ticks queued behind a slow render arrive together; the stall is not a pause.
func TestWheelInertiaUsesEventArrivalTime(t *testing.T) {
	app, now := newInertiaTestApp(t)
	app.eventTimeFn = nil
	for range 5 {
		wheelAt(app, now, tcell.WheelDown, 0)
	}
	tail := tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone)
	pressKey(app, tcell.KeyUp, 0)
	*now = now.Add(300 * time.Millisecond) // slow render
	app.handleMouse(tail)
	if app.scrollY != 4 {
		t.Fatalf("queued inertia applied after a stall: scrollY = %d, want 4", app.scrollY)
	}
}

func TestMutedWheelKeepsVerticalAxisLock(t *testing.T) {
	app, now := newInertiaTestApp(t)
	wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
	pressKey(app, tcell.KeyUp, 0)
	for range 4 {
		wheelAt(app, now, tcell.WheelDown, 50*time.Millisecond)
	}
	*now = now.Add(10 * time.Millisecond)
	if app.allowWheelAxis(wheelAxisHorizontal, true) {
		t.Fatal("stray horizontal tick took over during a muted vertical gesture")
	}
}

func TestClosingOverlayCancelsInertia(t *testing.T) {
	app, now := newInertiaTestApp(t)
	app.peekOpen = true
	app.peekLines = make([]string, 200)
	wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
	if app.peekScroll == 0 {
		t.Fatal("setup: peek did not scroll")
	}
	pressKey(app, tcell.KeyEscape, 0)
	if app.peekOpen {
		t.Fatal("setup: Esc did not close peek")
	}
	wheelAt(app, now, tcell.WheelDown, 20*time.Millisecond)
	if app.scrollY != 0 {
		t.Fatalf("peek inertia scrolled the diff behind it: scrollY = %d", app.scrollY)
	}
}

func TestOpeningOverlayCancelsInertia(t *testing.T) {
	app, now := newInertiaTestApp(t)
	wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
	pressKey(app, tcell.KeyCtrlP, 0)
	if !app.showPalette {
		t.Fatal("setup: Ctrl-P did not open the palette")
	}
	wheelAt(app, now, tcell.WheelDown, 20*time.Millisecond)
	if app.paletteIdx != 0 {
		t.Fatalf("inertia moved the palette selection to %d", app.paletteIdx)
	}
	wheelAt(app, now, tcell.WheelDown, 300*time.Millisecond)
	if app.paletteIdx != 1 {
		t.Fatalf("new gesture in palette: selection = %d, want 1", app.paletteIdx)
	}
}

func TestArrowKeyInOverlayCancelsInertia(t *testing.T) {
	app, now := newInertiaTestApp(t)
	app.showSearchModal = true
	app.searchMatches = make([]search.Match, 50)
	for range 10 {
		wheelAt(app, now, tcell.WheelDown, 10*time.Millisecond)
	}
	pressKey(app, tcell.KeyUp, 0)
	want := app.searchCursor
	wheelAt(app, now, tcell.WheelDown, 20*time.Millisecond)
	if app.searchCursor != want {
		t.Fatalf("inertia undid Up in search: cursor = %d, want %d", app.searchCursor, want)
	}
}
