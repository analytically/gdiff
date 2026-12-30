package tui

import (
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
)

type structuralLoadedEvent struct {
	when           time.Time
	gen            uint64
	ignoreComments bool
	idx            int
	diff           changeset.FileDiff
	ok             bool
}

func (e *structuralLoadedEvent) When() time.Time { return e.when }

func (a *App) toggleStructural() {
	a.opts.Structural = !a.opts.Structural
	a.savePref(func(p *config.Preferences) { p.Structural = ptrBool(a.opts.Structural) })
	a.stopMomentum()
	a.clearSelection()
	activeBefore := a.activeFileIdx()
	for i := range a.slots {
		a.applySlotFilters(&a.slots[i])
	}
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
	if activeBefore >= 0 && activeBefore < len(a.slots) {
		a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[activeBefore]
		a.clampScroll(a.bodyH())
		a.syncSidebarToFile(activeBefore)
	}
	if a.opts.Structural {
		suffix := ""
		if a.opts.IgnoreComments {
			suffix = ", comments ignored"
		}
		if diff.HasDifft() {
			a.statusMsg = "structural AST diff: on (.go, .json, +17 langs via difft" + suffix + ")"
		} else {
			a.statusMsg = "structural AST diff: on (.go, .json" + suffix + ")"
		}
		a.enqueueStructuralVisible()
	} else {
		a.statusMsg = "structural AST diff: off"
	}
	a.refreshActiveFindIfNeeded()
}

func (a *App) toggleIgnoreComments() {
	a.opts.IgnoreComments = !a.opts.IgnoreComments
	a.savePref(func(p *config.Preferences) { p.IgnoreComments = ptrBool(a.opts.IgnoreComments) })
	a.stopMomentum()
	a.clearSelection()
	a.commitCache = nil
	a.commitCacheOrder = nil
	activeBefore := a.activeFileIdx()
	for i := range a.slots {
		a.slots[i].structuralLoading = false
		a.slots[i].structuralReady = false
		a.slots[i].structuralDiff = nil
		a.applySlotFilters(&a.slots[i])
	}
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
	if activeBefore >= 0 && activeBefore < len(a.slots) {
		a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[activeBefore]
		a.clampScroll(a.bodyH())
		a.syncSidebarToFile(activeBefore)
	}
	if a.showMoved {
		var loaded []changeset.FileDiff
		for i := range a.slots {
			if a.slots[i].diff != nil && a.slots[i].diff.Loaded {
				loaded = append(loaded, *a.slots[i].diff)
			}
		}
		a.movedBlocks = diff.DetectMovedBlocksOpts(loaded, 3, a.opts.IgnoreComments)
		a.movedLines = diff.IndexMovedLines(a.movedBlocks)
	}
	if a.opts.IgnoreComments {
		if a.opts.Structural {
			a.statusMsg = "AST ignore comments: on"
		} else {
			a.statusMsg = "AST ignore comments: on (press 'a' to enable AST diff)"
		}
	} else {
		a.statusMsg = "AST ignore comments: off"
	}
	if a.opts.Structural {
		a.enqueueStructuralVisible()
	}
	a.refreshActiveFindIfNeeded()
}

func (a *App) enqueueStructuralVisible() {
	if !a.opts.Structural || (a.opts.RepoDir == "" && a.opts.Source != changeset.SourceFiles) || a.runCtx == nil || a.screen == nil || len(a.slots) == 0 {
		return
	}
	rng := a.visibleFileRange(1)
	for i := rng.start; i <= rng.end && i < len(a.slots); i++ {
		slot := &a.slots[i]
		if slot.structuralReady || slot.structuralLoading || slot.entry.Binary || !diff.SupportsStructuralDiff(slot.entry.Path) {
			continue
		}
		slot.structuralLoading = true
		gen := a.generation
		entry := slot.entry
		idx := i
		opts := a.opts
		ctx := a.runCtx
		screen := a.screen
		sem := a.bgSem
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			if sem != nil {
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
			}
			fd, ok := git.LoadFileStructuralDiff(ctx, opts, entry)
			if ctx.Err() != nil {
				return
			}
			_ = screen.PostEvent(&structuralLoadedEvent{
				when:           time.Now(),
				gen:            gen,
				ignoreComments: opts.IgnoreComments,
				idx:            idx,
				diff:           fd,
				ok:             ok,
			})
		}()
	}
}

func (a *App) onStructuralLoaded(idx int, fd changeset.FileDiff, ok bool) {
	if idx < 0 || idx >= len(a.slots) {
		return
	}
	slot := &a.slots[idx]
	slot.structuralLoading = false
	slot.structuralReady = true
	if !ok {
		slot.structuralDiff = nil
		return
	}
	cp := fd
	slot.structuralDiff = &cp
	if !a.opts.Structural {
		return
	}
	activeBefore := a.activeFileIdx()
	a.applySlotFilters(slot)
	delta := a.layout.updateFile(a.slots, idx, a.currentSplit(), a.opts.HunkHeaders)
	if a.applyPendingDiffAnchor(a.streamCommitHeaderHeight()) {
		return
	}
	if delta != 0 && idx < activeBefore {
		a.scrollY += delta
		a.clampScroll(a.bodyH())
	}
	a.refreshActiveFindIfNeeded()
}
