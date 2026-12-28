package tui

import (
	"time"

	"github.com/gdamore/tcell/v2"
)

const (
	// Inertial wheel ticks spread out as they decay; a longer pause than this
	// means the next tick belongs to a new gesture.
	wheelInertiaGap = 250 * time.Millisecond
	// Upper bound on muting after a key press, so continuous deliberate
	// scrolling always takes effect again.
	wheelInertiaMaxMute = 2 * time.Second
)

// cancelWheelInertia mutes the rest of an in-progress wheel gesture. Terminals
// forward OS trackpad inertia as ordinary wheel ticks for a second or more after
// the fingers lift, which would otherwise undo keyboard navigation.
func (a *App) cancelWheelInertia() {
	now := a.currentNow()
	if a.wheelTailAt.IsZero() || now.Sub(a.wheelTailAt) > wheelInertiaGap {
		return
	}
	a.wheelMutedUntil = now.Add(wheelInertiaMaxMute)
}

// swallowWheelInertia records a vertical wheel tick and reports whether it is
// the tail of a gesture muted by cancelWheelInertia. A direction reversal or a
// pause starts a new gesture and unmutes.
func (a *App) swallowWheelInertia(btns tcell.ButtonMask) bool {
	dir := 1
	if btns&tcell.WheelUp != 0 {
		dir = -1
	}
	now := a.currentNow()
	if dir != a.wheelTailDir || now.Sub(a.wheelTailAt) > wheelInertiaGap || !now.Before(a.wheelMutedUntil) {
		a.wheelMutedUntil = time.Time{}
	}
	a.wheelTailDir = dir
	a.wheelTailAt = now
	return !a.wheelMutedUntil.IsZero()
}
