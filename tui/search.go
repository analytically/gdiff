package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/search"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

type searchResultsEvent struct {
	when    time.Time
	seq     uint64
	backend string
	matches []search.Match
}

func (e *searchResultsEvent) When() time.Time { return e.when }

type searchTabHit struct {
	y      int
	startX int
	endX   int
	scope  search.Scope
}

type searchRowHit struct {
	y        int
	matchIdx int
}

func (a *App) handleSearchMouse(mx, my int, btns tcell.ButtonMask) bool {
	if !a.showSearchModal {
		return false
	}
	if btns&tcell.WheelUp != 0 {
		if a.searchCursor > 0 {
			a.searchCursor--
		}
		return true
	}
	if btns&tcell.WheelDown != 0 {
		if a.searchCursor+1 < len(a.searchMatches) {
			a.searchCursor++
		}
		return true
	}
	if btns&tcell.Button2 != 0 || btns&tcell.Button3 != 0 {
		for _, rh := range a.searchRowHits {
			if rh.y == my && rh.matchIdx >= 0 && rh.matchIdx < len(a.searchMatches) {
				a.searchCursor = rh.matchIdx
				break
			}
		}
		a.openContextMenu(mx, my)
		return true
	}
	if btns&tcell.Button1 == 0 {
		return true
	}
	for _, th := range a.searchTabHits {
		if th.y == my && mx >= th.startX && mx < th.endX {
			if a.searchScope != th.scope {
				a.searchScope = th.scope
				a.triggerSearch(a.runCtx)
			}
			return true
		}
	}
	for _, rh := range a.searchRowHits {
		if rh.y == my && rh.matchIdx >= 0 && rh.matchIdx < len(a.searchMatches) {
			a.searchCursor = rh.matchIdx
			a.jumpToSearchMatch()
			a.closeSearchModal()
			return true
		}
	}
	bx, by, bw, bh := a.searchBox[0], a.searchBox[1], a.searchBox[2], a.searchBox[3]
	if bw > 0 && (mx < bx || mx >= bx+bw || my < by || my >= by+bh) {
		a.closeSearchModal()
	}
	return true
}

func (a *App) openSearchModal(ctx context.Context, scope search.Scope) {
	a.showSearchModal = true
	a.searchScope = scope
	a.searchBuf = a.searchQuery
	a.searchCursor = 0
	a.searchScroll = 0
	if strings.TrimSpace(a.searchBuf) != "" {
		a.triggerSearch(ctx)
	} else {
		a.searchMatches = nil
		a.searchBackend = ""
	}
}

func (a *App) closeSearchModal() {
	if a.searchCancel != nil {
		a.searchCancel()
		a.searchCancel = nil
	}
	a.closeContextMenu()
	a.showSearchModal = false
}

func commitMetaMatchesQuery(m git.CommitMeta, query string) bool {
	if query == "" {
		return false
	}
	return search.IndexSmartCase(m.Subject, query) >= 0 ||
		search.IndexSmartCase(m.Body, query) >= 0 ||
		search.IndexSmartCase(m.Author, query) >= 0 ||
		search.IndexSmartCase(m.Hash, query) >= 0 ||
		search.IndexSmartCase(m.Short, query) >= 0
}

func collectCommitHeaderMatches(m git.CommitMeta, query string) []search.Match {
	return collectCommitHeaderMatchesWithIndex(m, query, search.IndexSmartCase)
}

func collectCommitHeaderMatchesWithIndex(m git.CommitMeta, query string, indexFn func(string, string) int) []search.Match {
	var out []search.Match
	label := "commit"
	if m.Short != "" {
		label = "commit " + m.Short
	} else if len(m.Hash) >= 7 {
		label = "commit " + m.Hash[:7]
	}
	if idx := indexFn(m.Subject, query); idx >= 0 {
		out = append(out, search.Match{
			File:       label,
			Line:       1,
			Col:        idx + 1,
			Text:       m.Subject,
			Modified:   true,
			CommitMeta: true,
		})
	}
	if m.Author != "" {
		if idx := indexFn(m.Author, query); idx >= 0 {
			out = append(out, search.Match{
				File:       label,
				Line:       1,
				Col:        idx + 1,
				Text:       "Author: " + m.Author,
				Modified:   true,
				CommitMeta: true,
			})
		}
	}
	if m.Hash != "" && len(query) >= 4 && indexFn(m.Subject, query) < 0 {
		if idx := indexFn(m.Hash, query); idx >= 0 {
			out = append(out, search.Match{
				File:       label,
				Line:       1,
				Col:        idx + 1,
				Text:       "SHA: " + m.Hash,
				Modified:   true,
				CommitMeta: true,
			})
		}
	}
	if m.Body != "" {
		for li, bl := range strings.Split(m.Body, "\n") {
			if idx := indexFn(bl, query); idx >= 0 {
				out = append(out, search.Match{
					File:       label,
					Line:       li + 2,
					Col:        idx + 1,
					Text:       bl,
					Modified:   true,
					CommitMeta: true,
				})
			}
		}
	}
	return out
}

func (a *App) activeGitTreeRef() string {
	switch a.opts.Source {
	case changeset.SourceShow:
		if a.commitHash != "" {
			return a.commitHash
		}
		if a.opts.Target != "" {
			return a.opts.Target
		}
		return "HEAD"
	case changeset.SourceRange:
		if a.opts.To != "" {
			return a.opts.To
		}
	}
	return ""
}

func (a *App) triggerSearch(ctx context.Context) {
	if a.searchCancel != nil {
		a.searchCancel()
		a.searchCancel = nil
	}
	q := strings.TrimSpace(a.searchBuf)
	a.searchSeq++
	seq := a.searchSeq
	if q == "" {
		a.searchMatches = nil
		a.searchCursor = 0
		a.searchScroll = 0
		a.searchBackend = ""
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sCtx, cancel := context.WithCancel(ctx)
	a.searchCancel = cancel

	scope := a.searchScope
	opts := a.opts
	repoDir := opts.RepoDir
	gitTreeRef := a.activeGitTreeRef()
	isHistoricalDiff := opts.Source == changeset.SourceShow || opts.Source == changeset.SourceRange ||
		opts.Source == changeset.SourceStaged || opts.Source == changeset.SourceStash || opts.Staged

	if opts.Source == changeset.SourcePatch || opts.Source == changeset.SourceFiles {
		repoDir = ""
	} else if scope == search.ScopeModified && isHistoricalDiff {
		// Historical/staged diffs do not match today's working tree on disk;
		// search all changed files' diff hunks (loading any unloaded/collapsed slots once).
		repoDir = ""
	}

	var activeMeta *git.CommitMeta
	if a.commitMeta != nil {
		cp := *a.commitMeta
		activeMeta = &cp
	}
	var cachedCommits []git.CommitMeta
	if scope == search.ScopeCommits && len(a.commits) > 0 {
		cachedCommits = append([]git.CommitMeta(nil), a.commits...)
	}

	cacheKey := fmt.Sprintf("%d|%d|%s|%s|%s|%t", a.generation, opts.Source, opts.Target, opts.From, opts.To, opts.Staged)
	modPaths := make([]string, len(a.slots))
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
		modPaths[i] = e.Path
		if a.slots[i].diff != nil && a.slots[i].diff.Loaded {
			loadedMap[e.Path] = *a.slots[i].diff
		} else if a.slots[i].rawDiff != nil && a.slots[i].rawDiff.Loaded {
			loadedMap[e.Path] = filterDiffForSearchOpts(*a.slots[i].rawDiff, opts)
		} else if cachedFD, ok := a.searchDiffCache[e.Path]; ok && cachedFD.Loaded {
			loadedMap[e.Path] = filterDiffForSearchOpts(cachedFD, opts)
		} else if scope == search.ScopeModified && (isHistoricalDiff || opts.Source == changeset.SourcePatch || opts.Source == changeset.SourceFiles) && !e.Binary {
			unloadedEntries = append(unloadedEntries, e)
		}
	}
	a.mu.Unlock()

	screen := a.screen

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()

		if scope == search.ScopeCommits {
			var matches []search.Match
			backend := "git"
			if opts.RepoDir != "" {
				hits, err := git.SearchCommits(sCtx, opts.RepoDir, q, 80)
				if sCtx.Err() != nil {
					return
				}
				if err == nil {
					a.mu.Lock()
					if a.searchCommitMetaCache == nil {
						a.searchCommitMetaCache = make(map[string]git.CommitMeta, len(hits))
					}
					for _, h := range hits {
						a.searchCommitMetaCache[h.Meta.Hash] = h.Meta
					}
					a.mu.Unlock()
					for _, h := range hits {
						hdr := h.Meta.Short
						if h.Meta.Author != "" {
							hdr += " · " + h.Meta.Author
						}
						if h.Meta.Day != "" {
							hdr += " · " + h.Meta.Day
						}
						matches = append(matches, search.Match{
							File:       hdr,
							Line:       1,
							Col:        1,
							Text:       h.Snippet,
							Modified:   h.MatchKind == "diff",
							CommitHash: h.Meta.Hash,
						})
					}
				}
			}
			// Fallback to in-memory loaded commits when RepoDir is unavailable.
			if len(matches) == 0 && len(cachedCommits) > 0 && opts.RepoDir == "" {
				backend = "mem"
				for _, cm := range cachedCommits {
					if commitMetaMatchesQuery(cm, q) {
						hdr := cm.Short + " · " + cm.Author
						matches = append(matches, search.Match{
							File:       hdr,
							Line:       1,
							Col:        1,
							Text:       cm.Subject,
							CommitHash: cm.Hash,
						})
					}
				}
			}
			if sCtx.Err() != nil || screen == nil {
				return
			}
			_ = screen.PostEvent(&searchResultsEvent{
				when:    time.Now(),
				seq:     seq,
				backend: backend,
				matches: matches,
			})
			return
		}

		// Fetch any unloaded/auto-collapsed commit file diffs once and cache them for subsequent keystrokes.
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

		diffs := make([]changeset.FileDiff, 0, len(loadedMap))
		for _, e := range entriesSnap {
			if fd, ok := loadedMap[e.Path]; ok {
				diffs = append(diffs, fd)
			}
		}

		var prefixMatches []search.Match
		if scope == search.ScopeModified {
			if activeMeta != nil {
				prefixMatches = append(prefixMatches, collectCommitHeaderMatches(*activeMeta, q)...)
			}
			for _, e := range entriesSnap {
				pathDisp := formatEntryPath(e)
				if idx := search.IndexSmartCase(pathDisp, q); idx >= 0 {
					prefixMatches = append(prefixMatches, search.Match{
						File:     e.Path,
						Line:     0,
						Col:      idx + 1,
						Text:     "[file] " + pathDisp,
						Modified: true,
					})
				}
			}
		}

		budget := max(20, 100-len(prefixMatches))
		codeMatches, backend := search.RunAtRef(sCtx, repoDir, gitTreeRef, q, scope, modPaths, diffs, budget)
		if sCtx.Err() != nil || screen == nil {
			return
		}
		if backend == "mem" && isHistoricalDiff {
			backend = "commit"
		}
		matches := append(prefixMatches, codeMatches...)
		_ = screen.PostEvent(&searchResultsEvent{
			when:    time.Now(),
			seq:     seq,
			backend: backend,
			matches: matches,
		})
	}()
}

func nextSearchScope(cur search.Scope, dir int) search.Scope {
	scopes := [...]search.Scope{search.ScopeModified, search.ScopeRepo, search.ScopeCommits}
	idx := 0
	for i, sc := range scopes {
		if sc == cur {
			idx = i
			break
		}
	}
	next := (idx + dir + len(scopes)) % len(scopes)
	return scopes[next]
}

func (a *App) stepSearchModalCursor(delta int) {
	n := len(a.searchMatches)
	if n == 0 {
		return
	}
	a.searchCursor = (a.searchCursor + delta + n) % n
}

func (a *App) handleSearchModalKey(ctx context.Context, ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.closeSearchModal()
	case tcell.KeyCtrlU:
		a.searchBuf = ""
		a.triggerSearch(ctx)
	case tcell.KeyTab, tcell.KeyCtrlF:
		a.searchScope = nextSearchScope(a.searchScope, 1)
		a.searchCursor = 0
		a.searchScroll = 0
		a.triggerSearch(ctx)
	case tcell.KeyBacktab:
		a.searchScope = nextSearchScope(a.searchScope, -1)
		a.searchCursor = 0
		a.searchScroll = 0
		a.triggerSearch(ctx)
	case tcell.KeyLeft:
		if a.searchScope == search.ScopeCommits {
			a.searchScope = search.ScopeRepo
			a.searchCursor = 0
			a.searchScroll = 0
			a.triggerSearch(ctx)
		} else if a.searchScope == search.ScopeRepo {
			a.searchScope = search.ScopeModified
			a.searchCursor = 0
			a.searchScroll = 0
			a.triggerSearch(ctx)
		}
	case tcell.KeyRight:
		if a.searchScope == search.ScopeModified {
			a.searchScope = search.ScopeRepo
			a.searchCursor = 0
			a.searchScroll = 0
			a.triggerSearch(ctx)
		} else if a.searchScope == search.ScopeRepo {
			a.searchScope = search.ScopeCommits
			a.searchCursor = 0
			a.searchScroll = 0
			a.triggerSearch(ctx)
		}
	case tcell.KeyUp, tcell.KeyCtrlP:
		if a.searchCursor > 0 {
			a.searchCursor--
		}
	case tcell.KeyDown, tcell.KeyCtrlN:
		if a.searchCursor < len(a.searchMatches)-1 {
			a.searchCursor++
		}
	case tcell.KeyCtrlG:
		a.stepSearchModalCursor(1)
	case tcell.KeyPgUp:
		if len(a.searchMatches) > 0 {
			a.searchCursor = max(0, a.searchCursor-10)
		}
	case tcell.KeyPgDn:
		if len(a.searchMatches) > 0 {
			a.searchCursor = min(len(a.searchMatches)-1, a.searchCursor+10)
		}
	case tcell.KeyHome:
		a.searchCursor = 0
	case tcell.KeyEnd:
		if len(a.searchMatches) > 0 {
			a.searchCursor = len(a.searchMatches) - 1
		}
	case tcell.KeyEnter:
		a.jumpToSearchMatch()
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(a.searchBuf) > 0 {
			r := []rune(a.searchBuf)
			a.searchBuf = string(r[:len(r)-1])
			a.searchCursor = 0
			a.searchScroll = 0
			a.triggerSearch(ctx)
		}
	case tcell.KeyRune:
		if ev.Modifiers()&(tcell.ModMeta|tcell.ModAlt|tcell.ModHyper|tcell.ModCtrl) != 0 {
			switch ev.Rune() {
			case 'f', 'F':
				a.searchScope = nextSearchScope(a.searchScope, 1)
				a.searchCursor = 0
				a.searchScroll = 0
				a.triggerSearch(ctx)
			case 'g':
				if ev.Modifiers()&tcell.ModShift != 0 {
					a.stepSearchModalCursor(-1)
				} else {
					a.stepSearchModalCursor(1)
				}
			case 'G':
				a.stepSearchModalCursor(-1)
			}
			return false
		}
		a.searchBuf += string(ev.Rune())
		a.searchCursor = 0
		a.searchScroll = 0
		a.triggerSearch(ctx)
	}
	return false
}

func (a *App) jumpToCommitFromSearch(hash, query string) {
	if hash == "" {
		return
	}
	a.searchQuery = query
	a.syncQueryToFindPasteboard(query)
	// If already in the loaded commits list, select it directly.
	for i := range a.commits {
		if a.commits[i].Hash == hash || strings.HasPrefix(a.commits[i].Hash, hash) {
			if !a.showCommitsSidebar {
				a.showCommitsSidebar = true
			}
			a.commitRestore = commitViewAnchor{}
			a.pendingDiffAnchor = diffScrollAnchor{}
			a.selectCommit(i)
			a.statusMsg = "commit " + a.commits[i].Short
			return
		}
	}
	if a.opts.RepoDir == "" {
		return
	}
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	meta, err := git.LoadCommitMeta(ctx, a.opts.RepoDir, hash)
	if err != nil {
		a.statusMsg = "failed to load commit: " + err.Error()
		return
	}
	showOpts := a.opts
	showOpts.Source = changeset.SourceShow
	showOpts.Target = meta.Hash
	entries, diffs, _, err := git.LoadCommitFastFirst(ctx, showOpts, commitPreloadFiles)
	if err != nil {
		a.statusMsg = "failed to load commit diff: " + err.Error()
		return
	}
	a.applyLoadedCommit(meta, entries, diffs)
	if query != "" {
		a.jumpSearch(1)
	}
}

func (a *App) matchScrollRow(target, hdrH int) int {
	pad := min(a.opts.ScrollOff, max(0, (a.bodyH()-1)/2))
	return max(min(target, hdrH), target-pad)
}

func (a *App) jumpToSearchMatch() {
	q := strings.TrimSpace(a.searchBuf)
	a.searchQuery = q
	if q == "" {
		a.clearActiveSearch()
	} else {
		a.syncQueryToFindPasteboard(q)
		if a.runCtx != nil {
			a.triggerLiveFind(a.runCtx, q, false)
		}
	}
	if len(a.searchMatches) == 0 || a.searchCursor < 0 || a.searchCursor >= len(a.searchMatches) {
		a.closeSearchModal()
		if q != "" {
			a.jumpSearch(1)
		}
		return
	}
	m := a.searchMatches[a.searchCursor]
	a.closeSearchModal()
	if m.CommitHash != "" {
		a.jumpToCommitFromSearch(m.CommitHash, q)
		return
	}
	if m.CommitMeta {
		a.jumpToCommitHeaderMatch(m, q)
		a.statusMsg = m.File + " message"
		return
	}
	if idx, ok := a.pathIndex[m.File]; ok {
		slot := &a.slots[idx]
		// Auto-expand collapsed files (including auto-collapsed generated/vendored files) when jumping to a match.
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
			if localRow, found := a.resolveExactMatchLocalRow(slot, m, q); found {
				targetRow = hdrH + a.layout.offsets[idx] + localRow
			} else {
				for hi, hk := range slot.diff.Hunks {
					start, count := hk.NewStart, hk.NewCount
					if count == 0 {
						count = 1
					}
					if m.Line >= start && m.Line < start+count && hi < len(slot.hunkOffsets) {
						targetRow = hdrH + a.layout.offsets[idx] + slot.hunkOffsets[hi]
						break
					}
				}
			}
		}
		if m.Line > 0 {
			targetRow = a.matchScrollRow(targetRow, hdrH)
		}
		a.scrollY = targetRow
		a.lastFindJumpY = targetRow
		a.hasLastFindJump = true
		if m.Line > 0 {
			a.ensureMatchHorizVisible(slot, m, q)
		} else {
			a.scrollX = 0
		}
		a.stopMomentum()
		a.syncSidebarToActive()
		if m.Line > 0 {
			a.statusMsg = fmt.Sprintf("%s:%d", m.File, m.Line)
		} else {
			a.statusMsg = m.File
		}
		return
	}
	ptr := fmt.Sprintf("%s:%d", m.File, m.Line)
	_ = copyToClipboard(ptr)
	if a.openFilePeek(m.File, m.Line) {
		return
	}
	a.statusMsg = fmt.Sprintf("repo match %s (not in diff — copied)", ptr)
}

type searchDisplayRow struct {
	isHeader bool
	file     string
	modified bool
	hits     int
	matchIdx int // index into a.searchMatches when !isHeader
}

func buildSearchDisplayRows(matches []search.Match) ([]searchDisplayRow, int) {
	if len(matches) == 0 {
		return nil, 0
	}
	// Preserve first-seen file order while grouping matches under each file.
	fileOrder := make([]string, 0, 16)
	byFile := make(map[string][]int, 16)
	modFile := make(map[string]bool, 16)
	for i, m := range matches {
		if _, ok := byFile[m.File]; !ok {
			fileOrder = append(fileOrder, m.File)
		}
		byFile[m.File] = append(byFile[m.File], i)
		if m.Modified {
			modFile[m.File] = true
		}
	}
	rows := make([]searchDisplayRow, 0, len(matches)+len(fileOrder))
	for _, f := range fileOrder {
		idxs := byFile[f]
		rows = append(rows, searchDisplayRow{
			isHeader: true,
			file:     f,
			modified: modFile[f],
			hits:     len(idxs),
			matchIdx: -1,
		})
		for _, mi := range idxs {
			rows = append(rows, searchDisplayRow{
				isHeader: false,
				file:     f,
				matchIdx: mi,
			})
		}
	}
	return rows, len(fileOrder)
}

// windowSnippet centers a long snippet around the first case-insensitive match of query
// so the highlighted match is always visible inside maxW columns.
func windowSnippet(snippet, query string, maxW int) string {
	if maxW <= 4 {
		return ""
	}
	runes := []rune(snippet)
	if len(runes) <= maxW {
		return snippet
	}
	if query == "" {
		return string(runes[:maxW-1]) + "…"
	}
	lowerSnippet := strings.ToLower(snippet)
	lowerQuery := strings.ToLower(query)
	byteIdx := strings.Index(lowerSnippet, lowerQuery)
	if byteIdx < 0 {
		return string(runes[:maxW-1]) + "…"
	}
	matchStart := len([]rune(lowerSnippet[:byteIdx]))
	matchLen := len([]rune(lowerQuery))
	// Keep ~1/3 context before the match and ~2/3 after it.
	start := matchStart - (maxW-matchLen)/3
	if start < 0 {
		start = 0
	}
	end := start + maxW
	if end > len(runes) {
		end = len(runes)
		start = end - maxW
		if start < 0 {
			start = 0
		}
	}
	out := runes[start:end]
	if start > 0 && len(out) > 1 {
		out[0] = '…'
	}
	if end < len(runes) && len(out) > 1 {
		out[len(out)-1] = '…'
	}
	return string(out)
}

func (a *App) drawSearchModal(w, h int) {
	showPreview := w >= 100 && len(a.searchMatches) > 0 && a.opts.RepoDir != ""
	boxW := 116
	if showPreview {
		boxW = min(w-4, 152)
	} else if boxW > w-6 {
		boxW = w - 6
	}
	if boxW < 40 {
		boxW = w - 2
	}
	maxItems := 18
	if maxItems > h-9 {
		maxItems = h - 9
	}
	if maxItems < 5 {
		maxItems = 5
	}
	// Layout: 0=top border, 1=tabs, 2=input, 3=sep, 4..4+maxItems-1=rows, boxH-2=sep+hint?
	boxH := maxItems + 7
	if boxH > h-2 {
		boxH = h - 2
		maxItems = boxH - 7
		if maxItems < 3 {
			maxItems = 3
		}
	}
	bx := (w - boxW) / 2
	by := max(1, (h-boxH)/3)
	listW := boxW
	prevX, prevW := 0, 0
	if showPreview {
		listW = (boxW * 52) / 100
		if listW < 44 {
			listW = 44
		}
		prevX = bx + listW
		prevW = bx + boxW - 1 - prevX
		if prevW < 28 {
			showPreview = false
			listW = boxW
		}
	}

	rows, fileCount := buildSearchDisplayRows(a.searchMatches)
	// Map active match index to its display row (keeping its parent header visible).
	selRow := 0
	for i, dr := range rows {
		if !dr.isHeader && dr.matchIdx == a.searchCursor {
			selRow = i
			break
		}
	}
	scrollTarget := selRow
	if scrollTarget > 0 && rows[scrollTarget-1].isHeader {
		scrollTarget--
	}
	if scrollTarget < a.searchScroll {
		a.searchScroll = scrollTarget
	}
	if selRow >= a.searchScroll+maxItems {
		a.searchScroll = selRow - maxItems + 1
	}
	if a.searchScroll < 0 {
		a.searchScroll = 0
	}
	if maxScroll := len(rows) - maxItems; maxScroll > 0 && a.searchScroll > maxScroll {
		a.searchScroll = maxScroll
	} else if maxScroll <= 0 {
		a.searchScroll = 0
	}

	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	border := bg.Foreground(a.theme.Accent)
	sepSt := bg.Foreground(a.theme.Border)
	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, border)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, border)
	}
	for c := 1; c < boxW-1; c++ {
		a.screen.SetContent(bx+c, by, '─', nil, border)
		a.screen.SetContent(bx+c, by+3, '─', nil, sepSt)
		a.screen.SetContent(bx+c, by+boxH-3, '─', nil, sepSt)
		a.screen.SetContent(bx+c, by+boxH-1, '─', nil, border)
	}
	a.screen.SetContent(bx, by, '╭', nil, border)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, border)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, border)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, border)

	// Header + scope tabs.
	a.searchBox = [4]int{bx, by, boxW, boxH}
	a.searchRowHits = a.searchRowHits[:0]
	cx := drawText(a.screen, bx+2, by+1, bx+boxW-2, "Search  ", bg.Foreground(a.theme.Accent).Bold(true))
	for ti, sc := range []search.Scope{search.ScopeModified, search.ScopeRepo, search.ScopeCommits} {
		lbl := " " + sc.String() + " "
		kst := bg.Foreground(a.theme.Muted)
		if sc == a.searchScope {
			kst = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG).Bold(true)
		}
		tabStart := cx
		cx = drawText(a.screen, cx, by+1, bx+boxW-2, lbl, kst)
		a.searchTabHits[ti] = searchTabHit{startX: tabStart, endX: cx, y: by + 1, scope: sc}
		cx++
	}
	engine := "go"
	if a.searchBackend != "" {
		if a.searchBackend == "mem" {
			engine = "go"
		} else {
			engine = a.searchBackend
		}
	} else if a.searchScope == search.ScopeCommits {
		engine = "git"
	} else if search.HasRipgrep() {
		engine = "rg"
	}
	mWord := "matches"
	if len(a.searchMatches) == 1 {
		mWord = "match"
	}
	fWord := "files"
	if a.searchScope == search.ScopeCommits {
		fWord = "commits"
		if fileCount == 1 {
			fWord = "commit"
		}
	} else if fileCount == 1 {
		fWord = "file"
	}
	countLbl := fmt.Sprintf("%d %s · %d %s  [%s]", len(a.searchMatches), mWord, fileCount, fWord, engine)
	if len(a.searchMatches) == 0 {
		countLbl = fmt.Sprintf("0 matches  [%s]", engine)
	}
	if rx := bx + boxW - 2 - len(countLbl); rx > cx+2 {
		drawText(a.screen, rx, by+1, bx+boxW-2, countLbl, bg.Foreground(a.theme.Muted))
	}

	// Input row.
	ix := drawText(a.screen, bx+2, by+2, bx+boxW-2, "/ ", bg.Foreground(a.theme.Accent).Bold(true))
	if a.searchBuf == "" {
		ix = drawText(a.screen, ix, by+2, bx+boxW-3, "type to search code or commits (Tab: modified / repo / commits)", bg.Foreground(a.theme.Muted))
	} else {
		ix = drawText(a.screen, ix, by+2, bx+boxW-3, a.searchBuf, bg.Bold(true))
	}
	if ix < bx+boxW-2 {
		a.screen.SetContent(ix, by+2, '█', nil, bg.Foreground(a.theme.Accent))
	}

	// Grouped results (left pane when live preview is active).
	listRight := bx + listW - 1
	if showPreview {
		listRight = prevX - 1
		for r := 0; r < maxItems; r++ {
			a.screen.SetContent(prevX-1, by+4+r, '│', nil, sepSt)
		}
	}
	q := strings.TrimSpace(a.searchBuf)
	for i := 0; i < maxItems; i++ {
		ri := a.searchScroll + i
		if ri >= len(rows) {
			break
		}
		dr := rows[ri]
		ry := by + 4 + i

		if dr.isHeader {
			hSt := bg
			x := bx + 2
			if dr.modified {
				x = drawText(a.screen, x, ry, listRight, "● ", hSt.Foreground(a.theme.AddFG))
			} else {
				x = drawText(a.screen, x, ry, listRight, "  ", hSt)
			}
			var hitTag string
			if dr.hits == 1 {
				hitTag = "1 hit"
			} else {
				hitTag = fmt.Sprintf("%d hits", dr.hits)
			}
			maxPath := listRight - x - len(hitTag) - 2
			drawText(a.screen, x, ry, x+maxPath, ellipsizeLeft(dr.file, maxPath), hSt.Foreground(a.theme.Accent).Bold(true))
			drawText(a.screen, listRight-len(hitTag), ry, listRight, hitTag, hSt.Foreground(a.theme.Muted))
			continue
		}

		m := a.searchMatches[dr.matchIdx]
		a.searchRowHits = append(a.searchRowHits, searchRowHit{y: ry, matchIdx: dr.matchIdx})
		selected := dr.matchIdx == a.searchCursor
		st := bg
		if selected {
			st = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG)
			fillRow(a.screen, bx+1, ry, listRight-(bx+1), st)
			a.screen.SetContent(bx+1, ry, '▎', nil, st.Foreground(a.theme.Accent).Bold(true))
		}
		lnStr := "     "
		if m.CommitHash == "" && m.Line > 0 {
			lnStr = fmt.Sprintf("%5d", m.Line)
		} else if m.CommitHash != "" {
			lnStr = "  git"
		}
		lnSt := st.Foreground(a.theme.LineNumFG)
		if selected {
			lnSt = st.Foreground(a.theme.Accent).Bold(true)
		}
		x := drawText(a.screen, bx+3, ry, listRight, lnStr+"  ", lnSt)
		availW := listRight - x
		rawSnippet := strings.TrimSpace(m.Text)
		snippet := windowSnippet(rawSnippet, q, availW)
		if q != "" {
			matches := findAllCaseInsensitive(snippet, q)
			pos := 0
			for _, sp := range matches {
				if x >= listRight {
					break
				}
				if sp.Start > pos {
					x = drawText(a.screen, x, ry, listRight, snippet[pos:sp.Start], st)
				}
				x = drawText(a.screen, x, ry, listRight, snippet[sp.Start:sp.End], st.Background(a.theme.SearchBG).Foreground(a.theme.SearchFG).Bold(true))
				pos = sp.End
			}
			if pos < len(snippet) && x < listRight {
				drawText(a.screen, x, ry, listRight, snippet[pos:], st)
			}
		} else {
			drawText(a.screen, x, ry, listRight, snippet, st)
		}
	}
	if showPreview && a.searchCursor >= 0 && a.searchCursor < len(a.searchMatches) {
		pm := a.searchMatches[a.searchCursor]
		if pm.CommitHash != "" {
			a.mu.Lock()
			cm, hasCM := a.searchCommitMetaCache[pm.CommitHash]
			a.mu.Unlock()
			if hasCM {
				hdrLbl := fmt.Sprintf("%s · %s", cm.Short, cm.Date)
				drawText(a.screen, prevX+1, by+4, prevX+prevW, ellipsizeLeft(hdrLbl, prevW-2), bg.Foreground(a.theme.Accent).Bold(true))
				var pLines []string
				pLines = append(pLines, cm.Subject)
				if cm.Author != "" {
					pLines = append(pLines, "Author: "+cm.Author)
				}
				if cm.Refs != "" {
					pLines = append(pLines, "Refs:   "+cm.Refs)
				}
				if cm.Body != "" {
					pLines = append(pLines, "")
					pLines = append(pLines, strings.Split(cm.Body, "\n")...)
				}
				for r := 0; r < maxItems-1 && r < len(pLines); r++ {
					stLine := bg
					if r == 0 {
						stLine = bg.Bold(true)
					} else if r <= 2 && !strings.HasPrefix(pLines[r], " ") && strings.Contains(pLines[r], ":") {
						stLine = bg.Foreground(a.theme.Muted)
					}
					drawText(a.screen, prevX+1, by+5+r, prevX+prevW, ellipsizeRight(pLines[r], max(1, prevW-2)), stLine)
				}
			}
		} else if pm.CommitMeta && a.commitMeta != nil {
			cm := *a.commitMeta
			hdrLbl := pm.File + " message"
			drawText(a.screen, prevX+1, by+4, prevX+prevW, ellipsizeLeft(hdrLbl, prevW-2), bg.Foreground(a.theme.Accent).Bold(true))
			var pLines []string
			pLines = append(pLines, cm.Subject)
			if cm.Body != "" {
				pLines = append(pLines, strings.Split(cm.Body, "\n")...)
			}
			for r := 0; r < maxItems-1 && r < len(pLines); r++ {
				drawText(a.screen, prevX+1, by+5+r, prevX+prevW, ellipsizeRight(pLines[r], max(1, prevW-2)), bg)
			}
		} else {
			hdrLbl := fmt.Sprintf("%s:%d", pm.File, pm.Line)
			if pm.Line <= 0 {
				hdrLbl = pm.File
			}
			drawText(a.screen, prevX+1, by+4, prevX+prevW, ellipsizeLeft(hdrLbl, prevW-2), bg.Foreground(a.theme.Accent).Bold(true))
			if maxItems > 1 {
				if pLines, err := a.loadRepoFileLines(pm.File); err == nil {
					pH := maxItems - 1
					targetLn := max(1, pm.Line)
					pStart := max(0, targetLn-1-pH/2)
					if maxP := max(0, len(pLines)-pH); pStart > maxP {
						pStart = maxP
					}
					a.drawPeekCodeSlice(prevX, by+5, prevW, pH, pm.File, pLines, targetLn, pStart, 0, bg)
				} else {
					drawText(a.screen, prevX+1, by+5, prevX+prevW, "(preview unavailable)", bg.Foreground(a.theme.Muted))
				}
			}
		}
	}
	if len(rows) == 0 {
		msg := "Type to search across all modified files or the whole repo."
		if q != "" {
			msg = fmt.Sprintf("No matches for %q in %s.", q, a.searchScope.String())
		}
		drawText(a.screen, bx+3, by+4, bx+boxW-2, msg, bg.Foreground(a.theme.Muted))
	}

	hint := "Tab / ←→ scope  ·  ↑/↓ or ⌘G select  ·  Enter jump  ·  Ctrl-U clear  ·  Esc close"
	drawText(a.screen, bx+2, by+boxH-2, bx+boxW-2, hint, bg.Foreground(a.theme.Muted))
	if len(a.searchMatches) > 0 {
		posLbl := fmt.Sprintf("%d/%d", a.searchCursor+1, len(a.searchMatches))
		if rx := bx + boxW - 2 - len(posLbl); rx > bx+2+len(hint)+2 {
			drawText(a.screen, rx, by+boxH-2, bx+boxW-2, posLbl, bg.Foreground(a.theme.Muted))
		}
	}
}
