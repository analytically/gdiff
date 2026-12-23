package tui

import (
	"fmt"
	"path/filepath"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff/coverage"
	"github.com/gdamore/tcell/v2"
)

func (a *App) toggleCoverage() {
	if a.cov == nil {
		a.statusMsg = "no coverage profile (pass --coverage or generate cover.out)"
		return
	}
	a.showCoverage = !a.showCoverage
	a.savePref(func(p *config.Preferences) { p.ShowCoverage = ptrBool(a.showCoverage) })
	if a.showCoverage {
		a.statusMsg = "coverage: on"
	} else {
		a.statusMsg = "coverage: off"
	}
}

func (a *App) fileAddedLines(slot *fileSlot) []int {
	if slot == nil || slot.diff == nil || !slot.diff.Loaded {
		return nil
	}
	var added []int
	for _, hk := range slot.diff.Hunks {
		for _, ln := range hk.Lines {
			if ln.Kind == changeset.LineAdd && ln.NewNum > 0 {
				added = append(added, ln.NewNum)
			}
		}
	}
	return added
}

func (a *App) totalDiffCoverage() (covered, total int) {
	if !a.showCoverage || a.cov == nil {
		return 0, 0
	}
	for i := range a.slots {
		c, t := a.cov.FileDiffCoverage(a.slots[i].entry.Path, a.fileAddedLines(&a.slots[i]))
		covered += c
		total += t
	}
	return covered, total
}

func (a *App) coverageGutterRune(filePath string, kind changeset.LineKind, newNum int) (rune, tcell.Color, bool) {
	if !a.showCoverage || a.cov == nil || kind != changeset.LineAdd || newNum <= 0 {
		return ' ', tcell.ColorDefault, false
	}
	switch a.cov.LineState(filePath, newNum) {
	case coverage.StateCovered:
		return '▎', a.theme.AddFG, true
	case coverage.StateUncovered:
		return '▎', a.theme.DelFG, true
	default:
		return ' ', tcell.ColorDefault, false
	}
}

func (a *App) formatFileCovBadge(slot *fileSlot) (text string, fg tcell.Color) {
	if !a.showCoverage || a.cov == nil {
		return "", tcell.ColorDefault
	}
	c, tot := a.cov.FileDiffCoverage(slot.entry.Path, a.fileAddedLines(slot))
	if tot == 0 {
		return "", tcell.ColorDefault
	}
	pct := (c * 100) / tot
	fg = a.theme.AddFG
	if pct == 0 {
		fg = a.theme.DelFG
	} else if pct < 100 {
		fg = a.theme.WarnFG
	}
	badge := fmt.Sprintf("cov %d/%d (%d%%)", c, tot, pct)
	if a.opts.RepoDir != "" && a.cov.IsFileStale(filepath.Join(a.opts.RepoDir, filepath.FromSlash(slot.entry.Path))) {
		badge += " stale"
		fg = a.theme.WarnFG
	}
	return badge, fg
}

func (a *App) jumpNextUncovered() {
	if !a.showCoverage || a.cov == nil || len(a.slots) == 0 {
		a.statusMsg = "no coverage profile loaded"
		return
	}
	split := a.currentSplit()
	n := a.layout.totalRows
	if n == 0 {
		return
	}
	hdrH := a.streamCommitHeaderHeight()
	curStream := max(0, a.scrollY-hdrH)
	start := curStream + 1
	for step := 0; step < n; step++ {
		row := (start + step) % n
		fi, local := a.layout.locate(row)
		slot := &a.slots[fi]
		sr := resolveStreamRow(slot, fi, local, splitForFile(slot, split, a.layout.smart), a.opts.HunkHeaders, a.layout.fileGap, a.layout.hunkGap)
		switch sr.kind {
		case rowUnifiedLine:
			ln := slot.diff.Hunks[sr.hunkIdx].Lines[sr.lineIdx]
			if ln.Kind == changeset.LineAdd && a.cov.LineState(slot.entry.Path, ln.NewNum) == coverage.StateUncovered {
				a.scrollY = hdrH + row
				a.syncSidebarToActive()
				a.statusMsg = fmt.Sprintf("uncovered: %s:%d", slot.entry.Path, ln.NewNum)
				return
			}
		case rowSplitLine:
			r := slot.diff.Hunks[sr.hunkIdx].SplitRows[sr.lineIdx]
			if r.HasNew && r.NewKind == changeset.LineAdd && a.cov.LineState(slot.entry.Path, r.NewNum) == coverage.StateUncovered {
				a.scrollY = hdrH + row
				a.syncSidebarToActive()
				a.statusMsg = fmt.Sprintf("uncovered: %s:%d", slot.entry.Path, r.NewNum)
				return
			}
		}
	}
	a.statusMsg = "no uncovered added lines in loaded files"
}
