package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/gdamore/tcell/v2"
)

func makeScrollTestApp(t *testing.T, nLines int) *App {
	t.Helper()
	t.Setenv("GDIFF_NO_SMOOTH_SCROLL", "")
	t.Setenv("GDIFF_NO_SMOOTH_SCROLL", "")
	sim := newTestSimScreen(t, 100, 24)
	app := New(changeset.Options{
		Mode:             changeset.ModeUnified,
		WheelScrollLines: 3,
	})
	app.screen = sim
	app.width, app.height = 100, 24
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		app.wg.Wait()
	})
	app.runCtx = ctx

	entry := changeset.FileEntry{Path: "scroll.go", Status: changeset.StatusModified, Added: nLines}
	app.applyEntries([]changeset.FileEntry{entry})
	lines := make([]changeset.DiffLine, nLines)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "line"}
	}
	app.onPatchLoaded(0, changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,0 +1,200 @@", OldStart: 1, OldCount: 0, NewStart: 1, NewCount: nLines, Lines: lines}},
	})
	return app
}

func TestIntelliJWheelScrollHermiteGlideAndFlickCoasting(t *testing.T) {
	t.Run("single_notch_steps_immediately_and_glides_140ms_to_bridge_ticks", func(t *testing.T) {
		app := makeScrollTestApp(t, 160)
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		app.nowFn = func() time.Time { return now }

		app.scrollByWheel(3, false)
		// Immediate first-row response at t=0ms (zero input lag).
		if app.scrollY != 1 {
			t.Fatalf("expected immediate first-row step at t=0, got scrollY=%d", app.scrollY)
		}
		// Must NOT cut off dead in 32-48ms (which caused choppy jump-stop-jump between wheel ticks):
		// IntelliJ keeps single-notch spline alive across ~140ms (~8-9 frames).
		for range 3 {
			now = now.Add(16 * time.Millisecond)
			app.onScrollTick(now)
		}
		if !app.hasPendingScroll() {
			t.Fatalf("single wheel notch stopped dead within 48ms; expected ~140ms IntelliJ Hermite glide")
		}
		// By 160ms (10 frames total), settles cleanly at exact row 3.
		for range 7 {
			now = now.Add(16 * time.Millisecond)
			app.onScrollTick(now)
		}
		if app.scrollY != 3 {
			t.Fatalf("single notch settled at scrollY=%d, want exact 3", app.scrollY)
		}
		if app.hasPendingScroll() {
			t.Fatalf("expected single notch settled by 160ms")
		}
	})

	t.Run("slow_continuous_trackpad_scroll_stays_exact_one_to_one", func(t *testing.T) {
		app := makeScrollTestApp(t, 200)
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		app.nowFn = func() time.Time { return now }

		// 5 gentle wheel/trackpad events 48ms apart (5 * 3 = 15 rows).
		for step := range 5 {
			if step > 0 {
				for range 3 {
					now = now.Add(16 * time.Millisecond)
					app.onScrollTick(now)
				}
			}
			app.scrollByWheel(3, false)
		}
		// Let spline finish after fingers stop (~160-190ms).
		for range 14 {
			now = now.Add(16 * time.Millisecond)
			app.onScrollTick(now)
		}
		if app.scrollY != 15 {
			t.Fatalf("5 gentle 48ms-spaced ticks (5*3=15) landed on scrollY=%d, want exact 15 (no slow-scroll flick jump)", app.scrollY)
		}
		if app.hasPendingScroll() {
			t.Fatalf("expected slow scroll settled after 224ms")
		}
	})

	t.Run("fast_wheel_flick_coasts_smoothly_with_cubic_deceleration_and_instant_reverse_brake", func(t *testing.T) {
		app := makeScrollTestApp(t, 300)
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		app.nowFn = func() time.Time { return now }

		// Simulate a crisp 6-notch mouse wheel flick (events 16ms apart).
		for step := range 6 {
			if step > 0 {
				now = now.Add(16 * time.Millisecond)
				app.onScrollTick(now)
			}
			app.scrollByWheel(3, false)
		}
		releaseRow := app.scrollY

		// Track coasting after finger leaves the wheel in three 96ms (6-frame) windows.
		var windows [3]int
		prevRow := releaseRow
		coastFrames := 0
		for w := range 3 {
			for range 6 {
				now = now.Add(16 * time.Millisecond)
				if app.hasPendingScroll() {
					coastFrames++
				}
				app.onScrollTick(now)
			}
			windows[w] = app.scrollY - prevRow
			prevRow = app.scrollY
		}
		for range 12 {
			now = now.Add(16 * time.Millisecond)
			if app.hasPendingScroll() {
				coastFrames++
			}
			app.onScrollTick(now)
		}
		totalScrolled := app.scrollY
		// Fast 6-notch flick (18 base rows) must carry kinetic throw (> 20 rows) and coast >= 16 frames (>= 250ms).
		if totalScrolled <= 20 {
			t.Fatalf("expected fast 6-notch flick to coast past raw 18 rows with kinetic throw, got %d", totalScrolled)
		}
		if coastFrames < 16 {
			t.Fatalf("expected IntelliJ-like >=250ms (>=16 frames) coasting tail after flick release, got %d frames", coastFrames)
		}
		// Genuine ease-out deceleration: distance in window 0 > window 1 > window 2 >= 1.
		if windows[0] <= windows[1] || windows[1] < windows[2] || windows[2] < 1 {
			t.Fatalf("expected progressive ease-out coasting deceleration (w0 > w1 >= w2 >= 1), got windows=%v", windows)
		}

		// Opposite-direction wheel notch mid-coast must immediately cancel downward coasting and step up.
		app2 := makeScrollTestApp(t, 300)
		now2 := time.Date(2026, 12, 21, 12, 1, 0, 0, time.UTC)
		app2.nowFn = func() time.Time { return now2 }
		for step := range 6 {
			if step > 0 {
				now2 = now2.Add(16 * time.Millisecond)
				app2.onScrollTick(now2)
			}
			app2.scrollByWheel(3, false)
		}
		now2 = now2.Add(32 * time.Millisecond)
		app2.onScrollTick(now2)
		midCoastY := app2.scrollY
		// Reverse 1 notch upward (-3).
		app2.scrollByWheel(-3, false)
		if app2.scrollY >= midCoastY {
			t.Fatalf("expected opposite wheel notch mid-coast to brake and step up immediately from %d, got %d", midCoastY, app2.scrollY)
		}
		for range 12 {
			now2 = now2.Add(16 * time.Millisecond)
			app2.onScrollTick(now2)
		}
		if app2.scrollY != midCoastY-3 {
			t.Fatalf("expected reverse notch to settle at midCoastY-3 (%d), got %d", midCoastY-3, app2.scrollY)
		}
	})
}

func TestMacOSDirectTrackpadScrollAndAxisLock(t *testing.T) {
	sim := newTestSimScreen(t, 80, 20)
	app := New(changeset.Options{
		Mode:             changeset.ModeUnified,
		ShowSidebar:      false,
		LineNumbers:      true,
		HunkHeaders:      true,
		WheelScrollLines: 0, // "auto" -> 1-line/1-col direct 1:1 on darwin
	})
	isDarwin := true
	app.darwinWheelOverride = &isDarwin
	app.screen = sim
	app.width, app.height = 80, 20
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		app.wg.Wait()
	})
	app.runCtx = ctx

	now := time.Date(2026, 12, 25, 21, 35, 0, 0, time.UTC)
	app.nowFn = func() time.Time { return now }

	wideText := strings.Repeat("W", 100) // overflows 67-col code viewport by 33 cols
	lines := make([]changeset.DiffLine, 120)
	for i := range lines {
		lines[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: wideText}
	}
	entry := changeset.FileEntry{Path: "mac.go", Status: changeset.StatusModified, Added: len(lines)}
	app.applyEntries([]changeset.FileEntry{entry})
	app.onPatchLoaded(0, changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,0 +1,120 @@", OldStart: 1, NewStart: 1, NewCount: len(lines), Lines: lines}},
	})
	app.render()

	// 1. 120 Hz ProMotion trackpad swipe (10 ticks, 8ms apart): exact 1:1 10 rows, zero flick boost, zero synthetic post-release inertia.
	for i := 0; i < 10; i++ {
		if i > 0 {
			now = now.Add(8 * time.Millisecond)
		}
		app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone))
	}
	if app.scrollY != 10 {
		t.Fatalf("expected 10 ProMotion trackpad ticks to move exact 10 rows (1:1), got %d", app.scrollY)
	}
	if app.hasPendingScroll() {
		t.Fatal("expected zero synthetic post-release Hermite inertia on macOS trackpad")
	}

	// 2. Dominant-axis lock: 1–2 stray WheelRight drift ticks during an active vertical scroll are suppressed.
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone))
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone))
	if app.scrollX != 0 {
		t.Fatalf("expected 2 stray horizontal drift ticks during vertical swipe to be suppressed, got scrollX=%d", app.scrollX)
	}

	// Continuing vertical swipe resets cross-axis drift streak; another stray horizontal tick stays suppressed.
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone))
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone))
	if app.scrollY != 11 || app.scrollX != 0 {
		t.Fatalf("expected vertical continuation to keep axis locked (Y=11, X=0), got Y=%d X=%d", app.scrollY, app.scrollX)
	}

	// 3. Deliberate mid-gesture turn (3 consecutive WheelRight ticks) unlocks horizontal scrolling at 1-col precision.
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone)) // streak 2 (suppressed)
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone)) // streak 3 -> unlocks (+1)
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone)) // +1 -> 2
	if app.scrollX != 2 {
		t.Fatalf("expected intentional horizontal turn to unlock at 1-col steps (scrollX=2), got %d", app.scrollX)
	}

	// While locked horizontally, a stray vertical tick does not jerk scrollY.
	now = now.Add(8 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone))
	if app.scrollY != 11 {
		t.Fatalf("expected stray vertical tick during horizontal pan to be suppressed (Y=11), got %d", app.scrollY)
	}

	// 4. After gesture pause (> 140ms), fresh horizontal or vertical gesture claims axis on tick 1.
	now = now.Add(200 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone))
	if app.scrollY != 12 {
		t.Fatalf("expected fresh vertical gesture after pause to scroll on tick 1 (Y=12), got %d", app.scrollY)
	}

	// 5. Touching/scrolling trackpad mid-jump immediately halts keyboard PgDn Hermite glide.
	app.scrollToDiff(60)
	if !app.hasPendingScroll() {
		t.Fatal("expected keyboard scrollToDiff to start Hermite jump glide")
	}
	now = now.Add(16 * time.Millisecond)
	app.onScrollTick(now)
	midY := app.scrollY
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelUp, tcell.ModNone))
	if app.hasPendingScroll() {
		t.Fatal("expected trackpad wheel tick to immediately halt in-flight jump glide")
	}
	if app.scrollY != midY-1 {
		t.Fatalf("expected trackpad WheelUp to step 1 row from halted glide (%d -> %d), got %d", midY, midY-1, app.scrollY)
	}

	// 6. When all code fits in window, a leading stray WheelRight never locks horizontal axis or blocks WheelDown.
	shortLines := make([]changeset.DiffLine, 40)
	for i := range shortLines {
		shortLines[i] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: i + 1, Text: "short"}
	}
	app.onPatchLoaded(0, changeset.FileDiff{
		Entry:  entry,
		Loaded: true,
		Hunks:  []changeset.Hunk{{Header: "@@ -1,0 +1,40 @@", OldStart: 1, NewStart: 1, NewCount: len(shortLines), Lines: shortLines}},
	})
	app.scrollY = 0
	app.scrollX = 0
	app.render()
	now = now.Add(300 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelRight, tcell.ModNone))
	now = now.Add(2 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone))
	if app.scrollX != 0 || app.scrollY != 1 {
		t.Fatalf("expected no-op WheelRight on narrow code not to block WheelDown (want X=0 Y=1), got X=%d Y=%d", app.scrollX, app.scrollY)
	}

	// 7. Non-darwin ("auto") keeps 3-line Hermite smooth wheel glide.
	notDarwin := false
	app.darwinWheelOverride = &notDarwin
	app.scrollY = 0
	now = now.Add(300 * time.Millisecond)
	app.handleMouse(tcell.NewEventMouse(40, 8, tcell.WheelDown, tcell.ModNone))
	if !app.hasPendingScroll() {
		t.Fatal("expected non-darwin wheel tick to start 3-row Hermite glide")
	}
}
