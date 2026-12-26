package tui

import (
	"context"
	"math"
	"os"
	"runtime"
	"time"
)

type scrollTickEvent struct {
	when time.Time
}

func (e *scrollTickEvent) When() time.Time { return e.when }

const (
	smoothFrameInterval = 16 * time.Millisecond // ~60 Hz display sync

	// IntelliJ IDEA Monotone Cubic Hermite Spline parameters
	// (com.intellij.ui.scroll.MouseWheelSmoothScroll / Pavel Fatin):
	// - Single 3-row wheel notch glides over 140ms so consecutive wheel notches
	//   blend continuously instead of stopping dead between ticks.
	// - Larger accumulated spins coast smoothly up to 440ms along a C¹-continuous
	//   Hermite spline [x0, v0] -> [x1, 0] with monotone tangent ratio m = 2.2
	//   (0 <= m <= 3 guarantees strict monotonicity with zero overshoot).
	wheelBaseDuration     = 0.140
	wheelMaxCoastDuration = 0.440
	wheelDurationScale    = 0.048
	jumpGlideDuration     = 0.165
	hermiteLaunchSlope    = 2.2 // v0 = 2.2 * rem / T (brisk launch + graceful coast)
	hermiteMaxSlope       = 3.0 // Fritsch–Carlson monotone upper bound

	// Kinetic wheel-flick detection:
	// - Same-millisecond OS batch drains (< 3ms) accumulate strictly 1:1.
	// - Rapid physical wheel flicks (events 3ms..36ms apart, streak >= 2) add
	//   progressive kinetic throw and coast smoothly to rest.
	// - Deliberate wheel or trackpad scrolling (>= 37ms apart) stays strictly 1:1.
	wheelBatchMinGap    = 3 * time.Millisecond
	wheelFlickMaxGap    = 36 * time.Millisecond
	wheelFlickMinStreak = 2
	wheelFlickMaxStreak = 7
	wheelFlickStepBoost = 0.15

	smoothSnapEps    = 0.005
	smoothMaxDT      = 0.05 // clamp pause/GC stalls to 50ms so animation never teleports
	jumpRepeatWindow = 140 * time.Millisecond

	wheelAxisLockWindow     = 140 * time.Millisecond
	wheelAxisBreakThreshold = 3
)

// Trackpad dominant-axis gesture lock states (separate iota block so wheelAxisNone == 0).
const (
	wheelAxisNone uint8 = iota
	wheelAxisVertical
	wheelAxisHorizontal
)

func (a *App) isDarwinWheel() bool {
	if a.darwinWheelOverride != nil {
		return *a.darwinWheelOverride
	}
	return runtime.GOOS == "darwin"
}

// useDirectWheel reports whether terminal wheel ticks come from macOS precise
// scrolling (where the terminal already quantizes pixel deltas + native AppKit
// momentum into 1-cell ticks, so IntelliJ bypasses synthetic spline/flick boost).
func (a *App) useDirectWheel() bool {
	return a.isDarwinWheel() && a.opts.WheelScrollLines <= 0
}

func (a *App) wheelStepLines() int {
	if a.opts.WheelScrollLines > 0 {
		return a.opts.WheelScrollLines
	}
	if a.isDarwinWheel() {
		return 1
	}
	return 3
}

func (a *App) horizWheelStepCols() int {
	if a.useDirectWheel() {
		return 1
	}
	return 4
}

func (a *App) resetWheelAxisLock() {
	a.wheelAxis = wheelAxisNone
	a.wheelAxisLastAt = time.Time{}
	a.wheelCrossStreak = 0
}

func (a *App) allowWheelAxis(axis uint8, canScrollAxis bool) bool {
	now := a.currentNow()
	if a.wheelAxisLastAt.IsZero() || now.Sub(a.wheelAxisLastAt) > wheelAxisLockWindow {
		if canScrollAxis {
			a.wheelAxis = axis
			a.wheelAxisLastAt = now
		} else {
			a.wheelAxis = wheelAxisNone
		}
		a.wheelCrossStreak = 0
		return canScrollAxis
	}
	if a.wheelAxis == wheelAxisNone || a.wheelAxis == axis {
		if canScrollAxis || a.wheelAxis == axis {
			a.wheelAxis = axis
			a.wheelAxisLastAt = now
		}
		a.wheelCrossStreak = 0
		return canScrollAxis
	}
	if !canScrollAxis {
		return false
	}
	a.wheelCrossStreak++
	if a.wheelCrossStreak < wheelAxisBreakThreshold {
		return false
	}
	a.wheelAxis = axis
	a.wheelAxisLastAt = now
	a.wheelCrossStreak = 0
	return true
}

// scrollDirectByWheel applies an immediate 1:1 scroll step without synthetic
// Hermite delay or flick amplification (matching IntelliJ on macOS trackpads).
func (a *App) scrollDirectByWheel(delta int, sidebar bool) {
	if delta == 0 {
		return
	}
	if a.hasPendingScroll() {
		a.stopMomentum()
	}
	if sidebar {
		a.scrollSidebarBy(delta, a.sidebarWidth())
		return
	}
	a.pendingDiffAnchor = diffScrollAnchor{}
	a.noteManualDiffScroll()
	a.scrollY += delta
	a.clampScroll(a.bodyH())
	if !a.focusSidebar {
		a.syncSidebarToActive()
	}
}

func smoothScrollEnabled() bool {
	return os.Getenv("GDIFF_NO_SMOOTH_SCROLL") != "1"
}

func wheelCoastDuration(absRem float64) float64 {
	if absRem <= 3.0 {
		return wheelBaseDuration
	}
	d := wheelBaseDuration + wheelDurationScale*math.Sqrt(absRem-3.0)
	if d > wheelMaxCoastDuration {
		return wheelMaxCoastDuration
	}
	return d
}

// evalHermiteAt evaluates the Monotone Cubic Hermite Spline segment
// (x0, v0) -> (x1, 0) over duration dur at normalized progress u = elapsed / dur.
func evalHermiteAt(x0, v0, x1, elapsed, dur float64) (pos, vel float64) {
	if dur <= 0 || elapsed >= dur {
		return x1, 0
	}
	if elapsed <= 0 {
		return x0, v0
	}
	u := elapsed / dur
	dx := x1 - x0
	u2 := u * u
	u3 := u2 * u
	h01 := -2.0*u3 + 3.0*u2
	h10 := u3 - 2.0*u2 + u
	tv0 := dur * v0
	pos = x0 + h01*dx + h10*tv0
	vel = ((6.0*u-6.0*u2)*dx + (3.0*u2-4.0*u+1.0)*tv0) / dur
	return pos, vel
}

// resetHermiteSegmentLocked configures a new C¹-continuous monotone Hermite segment
// from the current scrollCur/scrollVel to target over dur. Caller must hold a.mu.
func (a *App) resetHermiteSegmentLocked(target, dur float64, now time.Time) {
	a.scrollTarget = target
	rem := target - a.scrollCur
	if math.Abs(rem) < smoothSnapEps || dur <= 0 {
		a.scrollCur = target
		a.scrollVel = 0
		a.scrollOrigin = target
		a.scrollStartVel = 0
		a.scrollElapsed = 0
		a.scrollDuration = 0
		a.scrollLastTime = time.Time{}
		return
	}
	vLaunch := hermiteLaunchSlope * rem / dur
	vMax := hermiteMaxSlope * rem / dur
	v0 := vLaunch
	// Preserve C¹ velocity continuity when already moving in the same direction.
	if a.scrollVel*rem > 0 {
		if math.Abs(a.scrollVel) > math.Abs(v0) {
			v0 = a.scrollVel
		}
		if math.Abs(v0) > math.Abs(vMax) {
			v0 = vMax
		}
	}
	a.scrollOrigin = a.scrollCur
	a.scrollStartVel = v0
	a.scrollVel = v0
	a.scrollElapsed = 0
	a.scrollDuration = dur
	a.scrollLastTime = now
}

// advanceHermiteLocked steps the active spline forward to timestamp now. Caller must hold a.mu.
func (a *App) advanceHermiteLocked(now time.Time) {
	rem := a.scrollTarget - a.scrollCur
	if math.Abs(rem) < smoothSnapEps {
		a.scrollCur = a.scrollTarget
		a.scrollVel = 0
		return
	}
	if a.scrollDuration <= 0 {
		// Auto-initialize spline when callers/tests set scrollCur & scrollTarget directly.
		a.resetHermiteSegmentLocked(a.scrollTarget, wheelCoastDuration(math.Abs(rem)), a.scrollLastTime)
	}
	if a.scrollLastTime.IsZero() {
		a.scrollLastTime = now
		return
	}
	dt := now.Sub(a.scrollLastTime).Seconds()
	if dt <= 0 {
		return
	}
	if dt > smoothMaxDT {
		dt = smoothMaxDT
	}
	a.scrollLastTime = now
	a.scrollElapsed += dt
	pos, vel := evalHermiteAt(a.scrollOrigin, a.scrollStartVel, a.scrollTarget, a.scrollElapsed, a.scrollDuration)
	if a.scrollElapsed >= a.scrollDuration || math.Abs(a.scrollTarget-pos) < smoothSnapEps {
		a.scrollCur = a.scrollTarget
		a.scrollVel = 0
		a.scrollDuration = 0
		a.scrollElapsed = 0
		a.scrollLastTime = time.Time{}
		return
	}
	a.scrollCur = pos
	a.scrollVel = vel
}

// diffTargetY returns the logical destination row of the diff pane so repeated
// navigation keys ([ / ] / , / . / d / u / PgDn / PgUp) advance from the pending
// smooth-scroll target instead of the stale mid-glide scrollY.
func (a *App) diffTargetY() int {
	a.mu.Lock()
	active := !a.momentumSidebar && (a.momentumActive || !a.scrollLastTime.IsZero()) && math.Abs(a.scrollTarget-a.scrollCur) >= smoothSnapEps
	target := int(math.Round(a.scrollTarget))
	a.mu.Unlock()
	if active {
		maxScroll := a.maxDiffScroll(a.bodyH())
		if target < 0 {
			return 0
		}
		if target > maxScroll {
			return maxScroll
		}
		return target
	}
	return a.scrollY
}

// scrollToDiff sets (or eases toward) an absolute diff-pane target row.
func (a *App) scrollToDiff(target int) {
	a.noteManualDiffScroll()
	a.pendingDiffAnchor = diffScrollAnchor{}
	maxScroll := a.maxDiffScroll(a.bodyH())
	if target < 0 {
		target = 0
	}
	if target > maxScroll {
		target = maxScroll
	}
	if !smoothScrollEnabled() || a.runCtx == nil || a.screen == nil {
		a.scrollY = target
		if !a.focusSidebar {
			a.syncSidebarToActive()
		}
		return
	}
	now := a.currentNow()
	a.mu.Lock()
	if a.momentumSidebar {
		a.scrollCur = float64(a.scrollY)
		a.scrollTarget = float64(a.scrollY)
		a.scrollVel = 0
		a.scrollDuration = 0
		a.momentumSidebar = false
	} else if !a.momentumActive && a.scrollLastTime.IsZero() {
		a.scrollCur = float64(a.scrollY)
		a.scrollTarget = float64(a.scrollY)
		a.scrollVel = 0
	} else {
		a.advanceHermiteLocked(now)
	}
	a.scrollWheelStreak = 0
	a.resetHermiteSegmentLocked(float64(target), jumpGlideDuration, now)
	needLoop := math.Abs(a.scrollTarget-a.scrollCur) >= smoothSnapEps
	a.mu.Unlock()
	if needLoop {
		a.startMomentumLoop(a.runCtx)
	}
}

// jumpToDiff smoothly glides on a distinct single tap, and snaps steadily on
// held key auto-repeat (same key within jumpRepeatWindow) so holding [/] or ,/.
// never surges faster and slower across unequally spaced hunks.
func (a *App) jumpToDiff(key rune, target int) {
	now := a.currentNow()
	held := key != 0 && key == a.lastJumpKey && !a.lastJumpTime.IsZero() && now.Sub(a.lastJumpTime) <= jumpRepeatWindow
	a.lastJumpKey = key
	a.lastJumpTime = now
	if held {
		a.snapToDiff(target)
		return
	}
	a.scrollToDiff(target)
}

func (a *App) snapToDiff(target int) {
	a.pendingDiffAnchor = diffScrollAnchor{}
	maxScroll := a.maxDiffScroll(a.bodyH())
	if target < 0 {
		target = 0
	}
	if target > maxScroll {
		target = maxScroll
	}
	a.scrollY = target
	a.stopMomentum()
	if !a.focusSidebar {
		a.syncSidebarToActive()
	}
}

// scrollByWheel feeds discrete wheel ticks or high-rate flick bursts into an
// IntelliJ-style Monotone Cubic Hermite Spline with immediate first-row response,
// 1:1 slow-scroll precision, and smooth velocity-continuous flick coasting.
func (a *App) scrollByWheel(delta int, sidebar bool) {
	if delta == 0 {
		return
	}
	if !sidebar {
		a.noteManualDiffScroll()
		a.pendingDiffAnchor = diffScrollAnchor{}
	}
	if !smoothScrollEnabled() || a.runCtx == nil || a.screen == nil {
		if sidebar {
			a.scrollSidebarBy(delta, a.sidebarWidth())
		} else {
			a.scrollY += delta
			a.clampScroll(a.bodyH())
			if !a.focusSidebar {
				a.syncSidebarToActive()
			}
		}
		return
	}

	var maxScroll int
	var curInt int
	if sidebar {
		rows := a.sidebarRows(a.sidebarWidth())
		maxScroll = max(0, len(rows)-a.sidebarPanelH())
		curInt = a.sidebarScroll
		a.sidebarManualScroll = true
	} else {
		maxScroll = a.maxDiffScroll(a.bodyH())
		curInt = a.scrollY
	}

	now := a.currentNow()
	dir := 0
	if delta > 0 {
		dir = 1
	} else if delta < 0 {
		dir = -1
	}

	a.mu.Lock()
	inFlight := !a.scrollLastTime.IsZero() && math.Abs(a.scrollTarget-a.scrollCur) >= smoothSnapEps
	reversed := inFlight && a.momentumSidebar == sidebar && a.scrollWheelDir != 0 && dir != 0 && dir != a.scrollWheelDir
	fromRest := a.momentumSidebar != sidebar || !inFlight
	if fromRest || reversed {
		a.momentumSidebar = sidebar
		a.scrollCur = float64(curInt)
		a.scrollTarget = float64(curInt)
		a.scrollVel = 0
		a.scrollDuration = 0
		a.scrollElapsed = 0
		a.scrollWheelStreak = 0
	} else {
		a.advanceHermiteLocked(now)
	}

	if !reversed && dir != 0 && dir == a.scrollWheelDir && !a.scrollLastWheelTime.IsZero() {
		gap := now.Sub(a.scrollLastWheelTime)
		switch {
		case gap < wheelBatchMinGap:
			// Same OS event-drain batch: keep existing streak without double-counting.
		case gap <= wheelFlickMaxGap:
			if a.scrollWheelStreak < wheelFlickMaxStreak {
				a.scrollWheelStreak++
			}
		default:
			a.scrollWheelStreak = 0
		}
	} else {
		a.scrollWheelStreak = 0
	}
	a.scrollWheelDir = dir
	a.scrollLastWheelTime = now

	boost := 1.0
	if a.scrollWheelStreak >= wheelFlickMinStreak {
		boost = 1.0 + float64(a.scrollWheelStreak-1)*wheelFlickStepBoost
	}
	nextTarget := a.scrollTarget + float64(delta)*boost
	if nextTarget < 0 {
		nextTarget = 0
	}
	if nextTarget > float64(maxScroll) {
		nextTarget = float64(maxScroll)
	}

	stepNow := false
	immediatePos := curInt
	if (fromRest || reversed) && dir != 0 && math.Abs(nextTarget-a.scrollCur) >= 1.0 {
		cand := curInt + dir
		if cand < 0 {
			cand = 0
		}
		if cand > maxScroll {
			cand = maxScroll
		}
		if cand != curInt {
			immediatePos = cand
			// Position just across the rounding midpoint (0.51) so row 1 renders at t=0ms
			// while leaving 2.49 rows for the 140ms Hermite glide on a 3-row notch.
			nudge := float64(curInt) + 0.51*float64(dir)
			if (dir > 0 && nudge > nextTarget) || (dir < 0 && nudge < nextTarget) {
				nudge = nextTarget
			}
			a.scrollCur = nudge
			stepNow = true
		}
	}

	rem := math.Abs(nextTarget - a.scrollCur)
	a.resetHermiteSegmentLocked(nextTarget, wheelCoastDuration(rem), now)
	needLoop := math.Abs(a.scrollTarget-a.scrollCur) >= smoothSnapEps
	a.mu.Unlock()

	if stepNow {
		a.applyInterpolatedScroll(immediatePos, sidebar)
	}
	if needLoop {
		a.startMomentumLoop(a.runCtx)
	}
}

func (a *App) stopMomentum() {
	a.mu.Lock()
	if a.momentumSidebar {
		a.scrollCur = float64(a.sidebarScroll)
		a.momentumSidebar = false
	} else {
		a.scrollCur = float64(a.scrollY)
	}
	a.scrollTarget = a.scrollCur
	a.scrollOrigin = a.scrollCur
	a.scrollVel = 0
	a.scrollStartVel = 0
	a.scrollElapsed = 0
	a.scrollDuration = 0
	a.scrollLastTime = time.Time{}
	a.scrollWheelStreak = 0
	a.mu.Unlock()
}

func (a *App) hasPendingScroll() bool {
	a.mu.Lock()
	diff := math.Abs(a.scrollTarget - a.scrollCur)
	a.mu.Unlock()
	return diff >= smoothSnapEps
}

func (a *App) startMomentumLoop(ctx context.Context) {
	a.mu.Lock()
	if a.momentumActive {
		a.mu.Unlock()
		return
	}
	a.momentumActive = true
	if a.scrollLastTime.IsZero() {
		a.scrollLastTime = a.currentNow()
	}
	a.mu.Unlock()

	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() {
			a.mu.Lock()
			a.momentumActive = false
			a.mu.Unlock()
		}()
		t := time.NewTicker(smoothFrameInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				a.mu.Lock()
				pending := math.Abs(a.scrollTarget-a.scrollCur) >= smoothSnapEps
				if !pending {
					a.momentumActive = false
					a.mu.Unlock()
					return
				}
				a.mu.Unlock()
				_ = screen.PostEvent(&scrollTickEvent{when: now})
			}
		}
	}()
}

// onScrollTick advances the Monotone Cubic Hermite Spline by elapsed wall-clock time
// and returns true if the visible row offset changed.
func (a *App) onScrollTick(now time.Time) bool {
	a.mu.Lock()
	rem := a.scrollTarget - a.scrollCur
	if math.Abs(rem) < smoothSnapEps {
		a.scrollCur = a.scrollTarget
		a.scrollVel = 0
		a.scrollDuration = 0
		a.scrollElapsed = 0
		sidebar := a.momentumSidebar
		finalPos := int(math.Round(a.scrollTarget))
		a.scrollLastTime = time.Time{}
		a.mu.Unlock()
		return a.applyInterpolatedScroll(finalPos, sidebar)
	}
	if !a.scrollLastTime.IsZero() && !now.After(a.scrollLastTime) {
		now = a.scrollLastTime.Add(smoothFrameInterval)
	}
	a.advanceHermiteLocked(now)
	sidebar := a.momentumSidebar
	pos := int(math.Round(a.scrollCur))
	a.mu.Unlock()
	return a.applyInterpolatedScroll(pos, sidebar)
}

func (a *App) applyInterpolatedScroll(pos int, sidebar bool) bool {
	if sidebar {
		before := a.sidebarScroll
		a.sidebarManualScroll = true
		rows := a.sidebarRows(a.sidebarWidth())
		maxScroll := max(0, len(rows)-a.sidebarPanelH())
		if pos < 0 {
			pos = 0
		}
		if pos > maxScroll {
			pos = maxScroll
		}
		a.sidebarScroll = pos
		return a.sidebarScroll != before
	}
	before := a.scrollY
	a.scrollY = pos
	a.clampScroll(a.bodyH())
	if a.scrollY == before {
		return false
	}
	if !a.focusSidebar {
		a.syncSidebarToActive()
	}
	return true
}
