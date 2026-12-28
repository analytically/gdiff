package tui

import (
	"time"

	"github.com/gdamore/tcell/v2"
)

const (
	// Inertial wheel ticks spread out as they decay; a longer pause than this
	// means the next tick belongs to a new gesture.
	wheelInertiaGap = 250 * time.Millisecond
	// Upper bound on one mute. A new swipe in the same direction looks like
	// inertia, so this trades a little leaked tail for never feeling frozen.
	wheelInertiaMaxMute = 750 * time.Millisecond
)

// eventTime returns when ev was read from the terminal, so gaps between queued
// events stay accurate when key handling or rendering stalls.
func (a *App) eventTime(ev tcell.Event) time.Time {
	if a.eventTimeFn != nil {
		return a.eventTimeFn(ev)
	}
	return ev.When()
}

// isVerticalNavKey reports whether ev moves the diff or sidebar vertically.
func isVerticalNavKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyUp, tcell.KeyDown:
		return true
	case tcell.KeyRune:
		if (ev.Rune() == 'j' || ev.Rune() == 'k') && ev.Modifiers()&(tcell.ModMeta|tcell.ModAlt|tcell.ModHyper) == 0 {
			return true
		}
	}
	return isSmoothJumpKey(ev)
}

// isListNavKey reports whether ev moves the selection in overlays, where plain
// runes may be text input.
func isListNavKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn:
		return true
	}
	return false
}

// overlaySet identifies which overlays are open and would receive wheel ticks.
type overlaySet struct {
	help, agentPicker, contextMenu, peek, search, palette, agentResp bool
	menu                                                             menuID
}

func (a *App) openOverlays() overlaySet {
	return overlaySet{
		help:        a.showHelp,
		agentPicker: a.showAgentPicker,
		contextMenu: a.ctxMenuOpen,
		peek:        a.peekOpen,
		search:      a.showSearchModal,
		palette:     a.showPalette,
		agentResp:   a.agentRespOpen,
		menu:        a.activeMenu,
	}
}

// cancelWheelInertia mutes the rest of an in-progress wheel gesture. macOS
// terminals forward trackpad inertia as ordinary wheel ticks after the fingers
// lift, which would otherwise undo keyboard navigation. A mute that is already
// running is not extended.
func (a *App) cancelWheelInertia(now time.Time) {
	if !a.isDarwinWheel() || a.wheelTailAt.IsZero() || now.Sub(a.wheelTailAt) > wheelInertiaGap || now.Before(a.wheelMutedUntil) {
		return
	}
	a.wheelMutedUntil = now.Add(wheelInertiaMaxMute)
}

// swallowWheelInertia records a vertical wheel tick and reports whether it is
// the tail of a gesture muted by cancelWheelInertia. A direction reversal or a
// pause starts a new gesture and unmutes.
func (a *App) swallowWheelInertia(ev *tcell.EventMouse) bool {
	dir := 1
	if ev.Buttons()&tcell.WheelUp != 0 {
		dir = -1
	}
	now := a.eventTime(ev)
	if dir != a.wheelTailDir || now.Sub(a.wheelTailAt) > wheelInertiaGap || !now.Before(a.wheelMutedUntil) {
		a.wheelMutedUntil = time.Time{}
	}
	a.wheelTailDir = dir
	a.wheelTailAt = now
	return !a.wheelMutedUntil.IsZero()
}
