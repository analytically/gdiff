package tui

import (
	"context"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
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
