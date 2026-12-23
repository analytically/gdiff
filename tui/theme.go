package tui

import (
	"context"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/theme"
)

// Theme aliases internal/theme.Theme for package-local convenience.
type Theme = theme.Theme

func resolveTheme(name string) Theme {
	return theme.Resolve(name)
}

type omarchyThemeChangedEvent struct {
	when  time.Time
	gen   string
	force bool
}

func (e *omarchyThemeChangedEvent) When() time.Time { return e.when }

func tracksOmarchyTheme(id string) bool {
	id = strings.TrimSpace(strings.ToLower(id))
	return id == theme.OmarchyThemeID || id == theme.SystemThemeID
}

func (a *App) handleOmarchyThemeChanged(e *omarchyThemeChangedEvent) bool {
	if !tracksOmarchyTheme(a.opts.Theme) || a.themePreviewActive {
		return false
	}
	if !e.force && e.gen == a.omarchyGen {
		return false
	}
	a.omarchyGen = e.gen
	th := theme.Resolve(a.opts.Theme)
	a.theme = th
	if theme.HasOmarchy() {
		a.termCaps.LightBG = th.Light
	}
	a.hl.SetStyle(th.ChromaStyle)
	a.hl.SetPalette(paletteFromTheme(th))
	if name := theme.OmarchyThemeName(); name != "" {
		a.statusMsg = "theme: " + a.opts.Theme + " (" + name + ")"
	}
	return true
}

func (a *App) stopOmarchyWatch() {
	if a.omarchyCancel != nil {
		a.omarchyCancel()
		a.omarchyCancel = nil
	}
}

func (a *App) ensureOmarchyWatch() {
	if !tracksOmarchyTheme(a.opts.Theme) || !theme.HasOmarchy() || a.runCtx == nil || a.screen == nil {
		return
	}
	if a.omarchyCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.runCtx)
	a.omarchyCancel = cancel
	lastGen := a.omarchyGen
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		sigCh, stopSig := notifyThemeReloadSignal()
		defer stopSig()
		t := time.NewTicker(1200 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sigCh:
				cur := theme.OmarchyGeneration()
				if cur != "" {
					lastGen = cur
				}
				_ = screen.PostEvent(&omarchyThemeChangedEvent{when: time.Now(), gen: cur, force: true})
			case <-t.C:
				cur := theme.OmarchyGeneration()
				if cur != "" && cur != lastGen {
					lastGen = cur
					_ = screen.PostEvent(&omarchyThemeChangedEvent{when: time.Now(), gen: cur})
				}
			}
		}
	}()
}
