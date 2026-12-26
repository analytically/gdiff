package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

const findPasteboardPollInterval = 90 * time.Millisecond

// findPasteboardBridge abstracts macOS's system-wide Find Pasteboard
// ("Apple CFPasteboard find" / NSPasteboardNameFind), which native macOS
// terminals (Ghostty 1.3+, iTerm2, Apple Terminal.app) populate live on Cmd+F / Cmd+E.
type findPasteboardBridge interface {
	Poll() (query string, changed bool)
	Write(query string)
	IsHostTerminalFrontmost() (frontmost bool, ok bool)
	Close()
}

type findPasteboardEvent struct {
	when          time.Time
	query         string
	hostFrontmost bool
	hostKnown     bool
}

func (e *findPasteboardEvent) When() time.Time { return e.when }

type liveFindResultsEvent struct {
	when    time.Time
	seq     uint64
	query   string
	jump    bool
	matches []search.Match
}

func (e *liveFindResultsEvent) When() time.Time { return e.when }

func (a *App) startFindPasteboardWatcher(ctx context.Context) {
	if a.screen == nil {
		return
	}
	if a.findPboard == nil {
		if _, isSim := a.screen.(tcell.SimulationScreen); isSim {
			return
		}
		a.findPboard = openNativeFindPasteboard()
	}
	pb := a.findPboard
	if pb == nil {
		return
	}
	interval := a.findPollInterval
	if interval <= 0 {
		interval = findPasteboardPollInterval
	}
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				q, changed := pb.Poll()
				if !changed {
					continue
				}
				front, known := pb.IsHostTerminalFrontmost()
				_ = screen.PostEvent(&findPasteboardEvent{
					when:          now,
					query:         q,
					hostFrontmost: front,
					hostKnown:     known,
				})
			}
		}
	}()
}

func (a *App) syncQueryToFindPasteboard(query string) {
	q := strings.TrimSpace(query)
	if q == "" || a.findPboard == nil {
		return
	}
	a.findPboard.Write(q)
}

func (a *App) handleFocusEvent(ev *tcell.EventFocus) {
	if ev.Focused {
		a.termFocused = true
		a.findFocusLatched = true
		// Focus returned from the terminal's Cmd+F overlay back to the TUI grid:
		// end the incremental origin session so subsequent manual scrolling + new Cmd+F
		// anchors at the user's new viewport location.
		a.findSessionActive = false
		return
	}
	a.termFocused = false
}

func (a *App) noteManualDiffScroll() {
	a.findUserScrolled = true
	a.findSessionActive = false
}

func (a *App) refreshActiveFindIfNeeded() {
	if strings.TrimSpace(a.searchQuery) != "" && a.runCtx != nil {
		a.triggerLiveFind(a.runCtx, a.searchQuery, false)
	}
}

func (a *App) handleFindPasteboardEvent(ctx context.Context, ev *findPasteboardEvent) bool {
	if ev.hostKnown && !ev.hostFrontmost {
		// Another macOS app (e.g. Safari/Xcode) is currently frontmost: drop its Cmd+F query
		// and require an explicit terminal focus-in before background tabs react again.
		a.findFocusLatched = false
		return false
	}
	if (!ev.hostKnown && !a.termFocused) || !a.findFocusLatched {
		return false
	}
	return a.onExternalFindQuery(ctx, ev.query)
}

func (a *App) onExternalFindQuery(ctx context.Context, rawQuery string) bool {
	// If the user completely cleared the terminal's Cmd+F field, clear gdiff's find highlight
	// and snap back to the pre-search scroll position when the user hasn't manually scrolled away.
	if rawQuery == "" {
		a.cancelLiveFind()
		hadQuery := a.searchQuery != "" || len(a.findMatches) > 0
		if a.findSessionActive && !a.findUserScrolled {
			a.scrollY = a.findOriginScrollY
			a.stopMomentum()
		}
		a.searchQuery = ""
		a.findQuery = ""
		a.findMatches = nil
		a.findCursor = 0
		a.findLoading = false
		a.statusMsg = ""
		if a.showSearchModal {
			a.searchBuf = ""
			a.triggerSearch(ctx)
			return true
		}
		return hadQuery
	}

	q := strings.TrimSpace(rawQuery)
	if q == "" {
		// Whitespace-only intermediate input: don't jump or wipe existing anchor.
		return false
	}

	if a.showSearchModal {
		if a.searchBuf == q && a.searchQuery == q {
			return false
		}
		a.searchBuf = q
		a.searchQuery = q
		a.searchCursor = 0
		a.searchScroll = 0
		a.triggerSearch(ctx)
		return true
	}

	if !a.findSessionActive {
		a.findSessionActive = true
		a.findUserScrolled = false
		a.findOriginScrollY = a.scrollY
	} else if a.searchQuery == q && a.findQuery == q && !a.findLoading {
		// Duplicate pasteboard notification for the already-active incremental query.
		return false
	}
	a.searchQuery = q
	a.triggerLiveFind(ctx, q, true)
	return true
}

func (a *App) clearActiveSearch() {
	a.cancelLiveFind()
	a.searchQuery = ""
	a.findQuery = ""
	a.findMatches = nil
	a.findCursor = 0
	a.findLoading = false
	a.findSessionActive = false
	a.findUserScrolled = false
	a.hasLastFindJump = false
	a.statusMsg = ""
}

func (a *App) cancelLiveFind() {
	if a.liveFindCancel != nil {
		a.liveFindCancel()
		a.liveFindCancel = nil
	}
}

// collectOrderedCommitFindMatches builds commit-wide search matches in strict top-to-bottom
// visual reading order: commit message header -> file 0 (path + hunks) -> ... -> file N.
func collectOrderedCommitFindMatches(
	ctx context.Context,
	activeMeta *git.CommitMeta,
	entries []changeset.FileEntry,
	loadedMap map[string]changeset.FileDiff,
	query string,
	maxResults int,
) []search.Match {
	if query == "" || maxResults <= 0 {
		return nil
	}
	var out []search.Match
	if activeMeta != nil {
		out = append(out, collectCommitHeaderMatchesWithIndex(*activeMeta, query, search.IndexCaseFold)...)
		if len(out) >= maxResults {
			return out[:maxResults]
		}
	}
	modSet := make(map[string]bool, len(entries))
	for _, e := range entries {
		modSet[filepath.ToSlash(e.Path)] = true
	}
	for _, e := range entries {
		if ctx != nil && ctx.Err() != nil {
			return out
		}
		pathDisp := formatEntryPath(e)
		if idx := search.IndexCaseFold(pathDisp, query); idx >= 0 {
			out = append(out, search.Match{
				File:     e.Path,
				Line:     0,
				Col:      idx + 1,
				Text:     "[file] " + pathDisp,
				Modified: true,
			})
			if len(out) >= maxResults {
				return out
			}
		}
		fd, ok := loadedMap[e.Path]
		if !ok || !fd.Loaded || fd.Binary || fd.Skipped {
			continue
		}
		rem := maxResults - len(out)
		hits := search.SearchDiffsCaseFold(query, modSet, []changeset.FileDiff{fd}, rem)
		for i := range hits {
			hits[i].Modified = true
		}
		out = append(out, hits...)
		if len(out) >= maxResults {
			return out[:maxResults]
		}
	}
	return out
}

func filterDiffForSearchOpts(fd changeset.FileDiff, opts changeset.Options) changeset.FileDiff {
	cur := &fd
	if opts.HideMermaid {
		cur, _ = hideMermaidInFileDiff(cur)
	}
	if opts.HideGoImports || opts.IgnoreMode.Effective(opts.IgnoreWhitespace) == changeset.IgnoreImportsFormat {
		cur, _ = hideGoImportsInFileDiff(cur)
	}
	if opts.RenderMarkdown && isMarkdownFile(fd.Entry.Path) {
		cur = filterRenderedMarkdownDiff(cur)
	}
	if cur == nil {
		return changeset.FileDiff{Entry: fd.Entry, Loaded: fd.Loaded}
	}
	return *cur
}

func (a *App) triggerLiveFind(ctx context.Context, query string, jump bool) {
	a.cancelLiveFind()
	q := strings.TrimSpace(query)
	a.liveFindSeq++
	seq := a.liveFindSeq
	if q == "" {
		a.findQuery = ""
		a.findMatches = nil
		a.findCursor = 0
		a.findLoading = false
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sCtx, cancel := context.WithCancel(ctx)
	a.liveFindCancel = cancel
	a.findLoading = true

	opts := a.opts
	var activeMeta *git.CommitMeta
	if a.commitMeta != nil {
		cp := *a.commitMeta
		activeMeta = &cp
	}

	cacheKey := fmt.Sprintf("%d|%d|%s|%s|%s|%t", a.generation, opts.Source, opts.Target, opts.From, opts.To, opts.Staged)
	entriesSnap := make([]changeset.FileEntry, len(a.slots))
	loadedMap := make(map[string]changeset.FileDiff, len(a.slots))
	var unloadedEntries []changeset.FileEntry

	a.mu.Lock()
	if a.searchDiffCacheKey != cacheKey {
		a.searchDiffCacheKey = cacheKey
		a.searchDiffCache = make(map[string]changeset.FileDiff)
	}
	for i := range a.slots {
		e := a.slots[i].entry
		entriesSnap[i] = e
		if a.slots[i].diff != nil && a.slots[i].diff.Loaded {
			loadedMap[e.Path] = *a.slots[i].diff
		} else if a.slots[i].rawDiff != nil && a.slots[i].rawDiff.Loaded {
			loadedMap[e.Path] = filterDiffForSearchOpts(*a.slots[i].rawDiff, opts)
		} else if cachedFD, ok := a.searchDiffCache[e.Path]; ok && cachedFD.Loaded {
			loadedMap[e.Path] = filterDiffForSearchOpts(cachedFD, opts)
		} else if opts.RepoDir != "" && opts.Source != changeset.SourcePatch && opts.Source != changeset.SourceFiles && !e.Binary {
			unloadedEntries = append(unloadedEntries, e)
		}
	}
	a.mu.Unlock()

	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		if len(unloadedEntries) > 0 {
			fetched := git.LoadFileDiffBatchOpts(sCtx, opts, unloadedEntries, false)
			if sCtx.Err() != nil {
				return
			}
			a.mu.Lock()
			if a.searchDiffCacheKey == cacheKey && a.searchDiffCache != nil {
				for _, fd := range fetched {
					if fd.Loaded {
						a.searchDiffCache[fd.Entry.Path] = fd
						loadedMap[fd.Entry.Path] = filterDiffForSearchOpts(fd, opts)
					}
				}
			} else {
				for _, fd := range fetched {
					if fd.Loaded {
						loadedMap[fd.Entry.Path] = filterDiffForSearchOpts(fd, opts)
					}
				}
			}
			a.mu.Unlock()
		}
		matches := collectOrderedCommitFindMatches(sCtx, activeMeta, entriesSnap, loadedMap, q, 500)
		if sCtx.Err() != nil || screen == nil {
			return
		}
		_ = screen.PostEvent(&liveFindResultsEvent{
			when:    time.Now(),
			seq:     seq,
			query:   q,
			jump:    jump,
			matches: matches,
		})
	}()
}

func (a *App) applyLiveFindResults(ev *liveFindResultsEvent) {
	if ev.seq != a.liveFindSeq {
		return
	}
	a.findLoading = false
	if strings.TrimSpace(a.searchQuery) != ev.query {
		return
	}
	a.findQuery = ev.query
	a.findMatches = ev.matches
	if len(ev.matches) == 0 {
		a.findCursor = 0
		return
	}
	if !ev.jump {
		a.findCursor = a.nearestFindMatchIdx(a.scrollY)
		return
	}
	anchor := a.scrollY
	if a.findSessionActive && !a.findUserScrolled {
		anchor = a.findOriginScrollY
	}
	a.findCursor = a.firstFindMatchAtOrAfter(anchor)
	a.jumpToFindMatch(a.findCursor, true)
}

func (a *App) approxMatchStreamRow(m search.Match) int {
	if m.CommitMeta {
		return 0
	}
	hdrH := a.streamCommitHeaderHeight()
	idx, ok := a.pathIndex[m.File]
	if !ok || idx < 0 || idx >= len(a.layout.offsets) {
		return hdrH
	}
	base := hdrH + a.layout.offsets[idx]
	slot := &a.slots[idx]
	if m.Line <= 0 || slot.collapsed || slot.diff == nil || !slot.diff.Loaded {
		return base
	}
	if localRow, found := a.resolveExactMatchLocalRow(slot, m, a.searchQuery); found {
		return base + localRow
	}
	return base
}

func (a *App) firstFindMatchAtOrAfter(anchorRow int) int {
	for i, m := range a.findMatches {
		if a.approxMatchStreamRow(m) >= anchorRow {
			return i
		}
	}
	return 0
}

func (a *App) nearestFindMatchIdx(anchorRow int) int {
	if len(a.findMatches) == 0 {
		return 0
	}
	for i, m := range a.findMatches {
		if a.approxMatchStreamRow(m) >= anchorRow {
			return i
		}
	}
	return 0
}

// resolveExactMatchLocalRow locates the exact stream row within slot matching m.Line,
// m.OldSide (deleted vs added/context side), and query text.
func (a *App) resolveExactMatchLocalRow(slot *fileSlot, m search.Match, query string) (int, bool) {
	if slot == nil || slot.diff == nil || m.Line <= 0 {
		return 0, false
	}
	split := splitForFile(slot, a.currentSplit(), a.layout.smart)
	q := strings.TrimSpace(query)
	if q != "" {
		for hi, h := range slot.diff.Hunks {
			if hi >= len(slot.hunkOffsets) {
				break
			}
			if split {
				for ri, sr := range h.SplitRows {
					var sideHit bool
					if m.OldSide {
						sideHit = sr.HasOld && sr.OldNum == m.Line && search.IndexCaseFold(sr.OldText, q) >= 0
					} else {
						sideHit = sr.HasNew && sr.NewNum == m.Line && search.IndexCaseFold(sr.NewText, q) >= 0
						if !sideHit && !sr.HasNew && sr.HasOld && sr.OldNum == m.Line && search.IndexCaseFold(sr.OldText, q) >= 0 {
							sideHit = true
						}
					}
					if sideHit {
						base := slot.hunkOffsets[hi] + ri
						if a.opts.HunkHeaders && !hunkHasInlineGap(slot, hi) {
							base++
						}
						for _, b := range slot.effectiveInlineBlocks() {
							if b.active && b.hunkIdx == hi && b.height > 0 && b.lineIdx < ri {
								base += b.height
							}
						}
						return base, true
					}
				}
			} else {
				for li, ln := range h.Lines {
					var numMatch bool
					if m.OldSide {
						numMatch = ln.Kind == changeset.LineDelete && ln.OldNum == m.Line
					} else {
						numMatch = ln.Kind != changeset.LineDelete && ln.NewNum == m.Line
					}
					if numMatch && search.IndexCaseFold(ln.Text, q) >= 0 {
						base := slot.hunkOffsets[hi] + li
						if a.opts.HunkHeaders && !hunkHasInlineGap(slot, hi) {
							base++
						}
						for _, b := range slot.effectiveInlineBlocks() {
							if b.active && b.hunkIdx == hi && b.height > 0 && b.lineIdx < li {
								base += b.height
							}
						}
						return base, true
					}
				}
			}
		}
	}
	side := ""
	if m.OldSide {
		side = "old"
	}
	if _, localRow, found := a.resolveHunkAndOffsetForLine(slot, side, m.Line); found {
		return localRow, true
	}
	return 0, false
}

func (a *App) jumpToCommitHeaderMatch(m search.Match, query string) {
	a.scrollY = 0
	a.scrollX = 0
	if m.Line > 1 && a.commitHdrCollapsed {
		a.commitHdrCollapsed = false
	}
	targetBodyRow := 0
	if m.Line > 1 && a.commitMeta != nil {
		allLines := a.commitHeaderLines(*a.commitMeta)
		q := strings.TrimSpace(query)
		matchedWrapped := -1
		if q != "" {
			hint := max(0, m.Line-2)
			for i := min(hint, len(allLines)); i < len(allLines); i++ {
				if search.IndexCaseFold(allLines[i], q) >= 0 {
					matchedWrapped = i
					break
				}
			}
			if matchedWrapped < 0 {
				for i := 0; i < len(allLines); i++ {
					if search.IndexCaseFold(allLines[i], q) >= 0 {
						matchedWrapped = i
						break
					}
				}
			}
		}
		if matchedWrapped >= 0 {
			vis := a.commitHeaderVisibleRows(len(allLines))
			if vis > 0 && len(allLines) > vis {
				targetBodyRow = min(len(allLines)-vis, max(0, matchedWrapped-vis/3))
			}
		} else {
			targetBodyRow = max(0, m.Line-2)
		}
	}
	a.commitHdrScroll = targetBodyRow
	a.lastFindJumpY = 0
	a.hasLastFindJump = true
	a.stopMomentum()
}

func (a *App) ensureMatchHorizVisible(slot *fileSlot, m search.Match, query string) {
	if a.opts.Wrap || slot == nil || m.Line <= 0 {
		return
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return
	}
	bodyH := a.bodyH()
	paneW := a.effectiveDiffPaneWidth(bodyH)
	if paneW <= 8 {
		return
	}
	split := splitForFile(slot, a.useSplit(paneW), a.layout.smart)
	tabW := a.tabWidthForFile(slotHLPath(slot))

	lineText := m.Text
	oldNum, newNum := 0, m.Line
	if m.OldSide {
		oldNum, newNum = m.Line, 0
	}
	if slot.diff != nil {
		for _, hk := range slot.diff.Hunks {
			found := false
			for _, ln := range hk.Lines {
				if m.OldSide {
					if ln.Kind == changeset.LineDelete && ln.OldNum == m.Line && search.IndexCaseFold(ln.Text, q) >= 0 {
						lineText = ln.Text
						oldNum, newNum = ln.OldNum, ln.NewNum
						found = true
						break
					}
				} else {
					if ln.Kind != changeset.LineDelete && ln.NewNum == m.Line && search.IndexCaseFold(ln.Text, q) >= 0 {
						lineText = ln.Text
						oldNum, newNum = ln.OldNum, ln.NewNum
						found = true
						break
					}
				}
			}
			if found {
				break
			}
		}
	}

	spans := findAllCaseInsensitive(lineText, q)
	if len(spans) == 0 {
		return
	}
	chosen := spans[0]
	if m.Col > 0 {
		wantByte := m.Col - 1
		for _, sp := range spans {
			if sp.Start >= wantByte {
				chosen = sp
				break
			}
		}
	}
	startCol := codeDisplayWidth(lineText[:chosen.Start], tabW)
	matchW := max(1, codeDisplayWidth(lineText[chosen.Start:chosen.End], tabW))
	endCol := startCol + matchW

	var codeW int
	if split {
		half := (paneW - 1) / 2
		rightW := paneW - half - 1
		if m.OldSide {
			codeW = a.splitSideCodeWidth(half, max(1, oldNum), true)
		} else {
			codeW = a.splitSideCodeWidth(rightW, max(1, newNum), false)
		}
	} else {
		codeW = a.unifiedCodeWidth(paneW, oldNum, newNum)
	}
	if codeW <= 4 {
		return
	}
	if endCol+2 <= codeW {
		a.scrollX = 0
		return
	}
	if startCol >= a.scrollX+2 && endCol+2 <= a.scrollX+codeW {
		return
	}
	lineW := codeDisplayWidth(lineText, tabW)
	maxOff := max(0, lineW-codeW)
	desired := startCol - max(4, (codeW-matchW)/3)
	if desired < 0 {
		desired = 0
	}
	if desired > maxOff {
		desired = maxOff
	}
	a.scrollX = desired
}

// jumpToFindMatch navigates directly to a.findMatches[matchIdx], auto-loading unloaded
// commit files and auto-expanding collapsed files. When padTop is true, code matches are
// positioned a few rows below the top edge so they are never hidden behind a terminal's
// top-right floating Cmd+F search bar.
func (a *App) jumpToFindMatch(matchIdx int, padTop bool) bool {
	if matchIdx < 0 || matchIdx >= len(a.findMatches) {
		return false
	}
	a.findCursor = matchIdx
	m := a.findMatches[matchIdx]
	if m.CommitMeta {
		a.jumpToCommitHeaderMatch(m, a.searchQuery)
		return true
	}
	idx, ok := a.pathIndex[m.File]
	if !ok || idx < 0 || idx >= len(a.slots) {
		return false
	}
	slot := &a.slots[idx]
	wasCollapsed := slot.collapsed
	if slot.collapsed {
		slot.collapsed = false
		slot.autoCollapsed = false
		slot.userToggledCollapse = true
	}
	if slot.diff == nil || !slot.diff.Loaded {
		var cachedFD changeset.FileDiff
		var hasCached bool
		a.mu.Lock()
		if a.searchDiffCache != nil {
			cachedFD, hasCached = a.searchDiffCache[slot.entry.Path]
		}
		a.mu.Unlock()
		if hasCached && cachedFD.Loaded {
			a.onPatchLoaded(idx, cachedFD)
		} else if a.opts.RepoDir != "" || a.opts.Source == changeset.SourcePatch {
			ctx := a.runCtx
			if ctx == nil {
				ctx = context.Background()
			}
			fd := git.LoadFileDiff(ctx, a.opts, slot.entry)
			if fd.Loaded {
				a.onPatchLoaded(idx, fd)
			}
		}
		slot = &a.slots[idx]
		if slot.collapsed {
			slot.collapsed = false
			a.layout.updateFile(a.slots, idx, a.currentSplit(), a.opts.HunkHeaders)
		}
	} else if wasCollapsed {
		a.layout.updateFile(a.slots, idx, a.currentSplit(), a.opts.HunkHeaders)
	}

	hdrH := a.streamCommitHeaderHeight()
	targetRow := hdrH + a.layout.offsets[idx]
	if slot.diff != nil && slot.diff.Loaded && m.Line > 0 {
		if localRow, found := a.resolveExactMatchLocalRow(slot, m, a.searchQuery); found {
			targetRow = hdrH + a.layout.offsets[idx] + localRow
		}
	}
	if padTop && m.Line > 0 && a.bodyH() >= 10 {
		pad := min(4, max(2, a.bodyH()/5))
		minRow := 0
		if targetRow >= hdrH {
			minRow = hdrH
		}
		targetRow = max(minRow, targetRow-pad)
	}
	a.scrollY = targetRow
	a.lastFindJumpY = targetRow
	a.hasLastFindJump = true
	if m.Line > 0 {
		a.ensureMatchHorizVisible(slot, m, a.searchQuery)
	} else {
		a.scrollX = 0
	}
	a.stopMomentum()
	a.syncSidebarToActive()
	return true
}
