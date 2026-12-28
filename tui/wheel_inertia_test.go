package tui

import (
	"context"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/analytically/gdiff/core/changeset"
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

	// Continuous scrolling is never muted for longer than the cap.
	up()
	for range 30 {
		wheel(tcell.WheelDown, 100*time.Millisecond)
	}
	if app.scrollY <= 14 {
		t.Fatalf("continuous scrolling stayed muted: scrollY = %d", app.scrollY)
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
	app.cancelWheelInertia()
	wheel()
	if app.commitsScroll != before {
		t.Fatalf("inertia moved commits sidebar: %d, want %d", app.commitsScroll, before)
	}
}
