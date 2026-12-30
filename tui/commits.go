package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/linguist"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/watch"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

const (
	commitSelectDebounce = 35 * time.Millisecond
	commitPreloadFiles   = 12
	commitCacheMax       = 16
	commitCardHeight     = 5
	commitListLimit      = 500
)

type diffScrollAnchor struct {
	active      bool
	gen         uint64
	filePath    string
	localOffset int
}

type commitViewAnchor struct {
	active        bool
	hash          string
	subject       string
	prevCursor    int
	prevListScrl  int
	prevManual    bool
	filePath      string
	localOffset   int
	scrollY       int
	scrollX       int
	hdrScroll     int
	sidebarCursor int
	sidebarScroll int
}

type cachedCommitCard struct {
	wrapped     []string
	authorLabel string
	age         string
	shortHash   string
}

type commitStatsLoadedEvent struct {
	when  time.Time
	seq   uint64
	stats map[string][2]int
}

func (e *commitStatsLoadedEvent) When() time.Time { return e.when }

func (a *App) handleCommitStatsLoaded(e *commitStatsLoadedEvent) {
	if e.seq != 0 && e.seq != a.commitsListSeq {
		return
	}
	if len(e.stats) == 0 {
		return
	}
	updated := false
	a.mu.Lock()
	for i := range a.commits {
		if st, ok := e.stats[a.commits[i].Hash]; ok {
			if a.commits[i].Added != st[0] || a.commits[i].Deleted != st[1] {
				a.commits[i].Added = st[0]
				a.commits[i].Deleted = st[1]
				updated = true
			}
		}
	}
	a.mu.Unlock()
	if updated {
		a.commitCardCache = nil
	}
}

const (
	commitStatsFirstChunk = 30
	commitStatsMinShard   = 25
	commitStatsMaxWorkers = 4
)

func splitCommitStatsShards(hashes []string, maxWorkers int) [][]string {
	if len(hashes) == 0 {
		return nil
	}
	if maxWorkers <= 1 || len(hashes) < commitStatsMinShard*2 {
		return [][]string{hashes}
	}
	workers := min(maxWorkers, len(hashes)/commitStatsMinShard)
	if workers <= 1 {
		return [][]string{hashes}
	}
	out := make([][]string, 0, workers)
	base := len(hashes) / workers
	rem := len(hashes) % workers
	off := 0
	for i := 0; i < workers; i++ {
		sz := base
		if i < rem {
			sz++
		}
		out = append(out, hashes[off:off+sz])
		off += sz
	}
	return out
}

func (a *App) streamMissingCommitStats(ctx context.Context, screen tcell.Screen, repo string, seq uint64, missing []string) {
	if len(missing) == 0 || ctx.Err() != nil {
		return
	}
	cache := git.LoadCommitStatsCache(repo)
	if cache == nil {
		cache = make(map[string][2]int, len(missing))
	}
	dirtyCache := false
	var mu sync.Mutex
	loadChunk := func(hashes []string) {
		if len(hashes) == 0 || ctx.Err() != nil {
			return
		}
		batch, err := git.LoadCommitStatsBatch(ctx, repo, hashes)
		if ctx.Err() != nil || err != nil || len(batch) == 0 {
			return
		}
		mu.Lock()
		for h, st := range batch {
			cache[h] = st
			dirtyCache = true
		}
		mu.Unlock()
		_ = screen.PostEvent(&commitStatsLoadedEvent{
			when:  time.Now(),
			seq:   seq,
			stats: batch,
		})
	}

	// Populate the visible screen's +/- bars immediately before sharding the rest.
	firstEnd := min(commitStatsFirstChunk, len(missing))
	loadChunk(missing[:firstEnd])

	if rest := missing[firstEnd:]; len(rest) > 0 && ctx.Err() == nil {
		shards := splitCommitStatsShards(rest, min(commitStatsMaxWorkers, max(1, runtime.GOMAXPROCS(0))))
		if len(shards) == 1 {
			loadChunk(shards[0])
		} else {
			var wg sync.WaitGroup
			for _, shard := range shards {
				wg.Add(1)
				go func(s []string) {
					defer wg.Done()
					loadChunk(s)
				}(shard)
			}
			wg.Wait()
		}
	}
	if dirtyCache {
		_ = git.SaveCommitStatsCache(repo, cache)
	}
}

type commitsLoadedEvent struct {
	when       time.Time
	seq        uint64
	anchorHash string
	keepScroll bool
	commits    []git.CommitMeta
	err        error
}

func (e *commitsLoadedEvent) When() time.Time { return e.when }

func (a *App) handleCommitsLoaded(e *commitsLoadedEvent) {
	if e.seq != 0 && e.seq != a.commitsListSeq {
		return
	}
	a.commitsLoading = false
	a.commitResolving = false
	if e.err != nil {
		a.mu.Lock()
		a.commitPrefetchSeq = 0
		a.mu.Unlock()
		a.statusMsg = "commits error: " + e.err.Error()
		return
	}
	// Purge card cache so relative ages (%cr), refs (%D), and subjects (%s) refresh for all commits.
	a.commitCardCache = nil
	var prevHashes map[string]struct{}
	if len(a.commits) > 0 {
		prevHashes = make(map[string]struct{}, len(a.commits))
		for _, c := range a.commits {
			prevHashes[c.Hash] = struct{}{}
		}
	}
	// Track previous filtered vis position so sidebar scroll shifts by the filtered delta.
	prevVisPos := -1
	if a.commitsScroll > 0 && a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) {
		if oldVis := a.filteredCommitIndices(); len(oldVis) > 0 {
			prevVisPos = slices.Index(oldVis, a.commitsCursor)
		}
	}
	a.mu.Lock()
	a.commits = e.commits
	a.mu.Unlock()
	a.commitFilterDirty = true
	if len(a.commits) == 0 {
		a.commitsCursor = 0
		a.commitsScroll = 0
		a.commitsManualScroll = false
		return
	}
	newUnread := 0
	if len(prevHashes) > 0 && !e.keepScroll {
		for _, c := range a.commits {
			if _, seen := prevHashes[c.Hash]; seen {
				break
			}
			if a.unreadCommits == nil {
				a.unreadCommits = make(map[string]bool)
			}
			if !a.unreadCommits[c.Hash] {
				a.unreadCommits[c.Hash] = true
				newUnread++
			}
		}
	}
	if e.keepScroll {
		if a.commitRestore.active {
			rest := a.commitRestore
			found := -1
			if rest.hash != "" {
				for i := range a.commits {
					if a.commits[i].Hash == rest.hash {
						found = i
						break
					}
				}
			}
			if found < 0 && rest.subject != "" {
				for i := range a.commits {
					if a.commits[i].Subject == rest.subject {
						found = i
						break
					}
				}
			}
			if found < 0 {
				found = min(max(0, rest.prevCursor), len(a.commits)-1)
			}
			delta := found - rest.prevCursor
			a.commitsCursor = found
			a.commitsManualScroll = rest.prevManual
			if rest.prevListScrl > 0 || rest.prevManual {
				a.commitsScroll = max(0, rest.prevListScrl+delta)
			} else {
				a.commitsScroll = 0
			}
		} else if e.anchorHash != "" {
			for i := range a.commits {
				if a.commits[i].Hash == e.anchorHash {
					a.commitsCursor = i
					break
				}
			}
		}
		if a.commitsCursor < 0 || a.commitsCursor >= len(a.commits) {
			a.commitsCursor = 0
		}
		return
	}
	if a.commitRestore.active {
		rest := a.commitRestore
		found := -1
		if rest.hash != "" {
			for i := range a.commits {
				if a.commits[i].Hash == rest.hash {
					found = i
					break
				}
			}
		}
		if found < 0 && rest.subject != "" {
			for i := range a.commits {
				if a.commits[i].Subject == rest.subject {
					found = i
					break
				}
			}
		}
		if found < 0 {
			found = min(max(0, rest.prevCursor), len(a.commits)-1)
		}
		delta := found - rest.prevCursor
		a.commitsCursor = found
		a.commitsManualScroll = rest.prevManual
		if rest.prevListScrl > 0 || rest.prevManual {
			a.commitsScroll = max(0, rest.prevListScrl+delta)
		} else {
			a.commitsScroll = 0
		}
	} else if e.anchorHash != "" {
		found := -1
		for i := range a.commits {
			if a.commits[i].Hash == e.anchorHash {
				found = i
				break
			}
		}
		if found >= 0 {
			prevCur := a.commitsCursor
			a.commitsCursor = found
			if a.commitsScroll > 0 {
				delta := found - prevCur
				if prevVisPos >= 0 {
					if newVis := a.filteredCommitIndices(); len(newVis) > 0 {
						if newVisPos := slices.Index(newVis, found); newVisPos >= 0 {
							delta = newVisPos - prevVisPos
						}
					}
				}
				if delta > 0 {
					a.commitsScroll += delta
				}
			}
		} else {
			a.commitsCursor = 0
			a.commitsScroll = 0
			a.commitsManualScroll = false
		}
	} else if a.commitHash != "" {
		// Keep the currently viewed commit selected (and its diff/scroll/inline cards untouched)
		// when background refreshes prepend new commits.
		found := -1
		for i := range a.commits {
			if a.commits[i].Hash == a.commitHash {
				found = i
				break
			}
		}
		if found >= 0 {
			prevCur := a.commitsCursor
			a.commitsCursor = found
			if a.commitsScroll > 0 {
				delta := 0
				if prevVisPos >= 0 {
					if newVis := a.filteredCommitIndices(); len(newVis) > 0 {
						if newVisPos := slices.Index(newVis, found); newVisPos >= 0 {
							delta = newVisPos - prevVisPos
						}
					}
				} else {
					delta = found - prevCur
				}
				if delta > 0 {
					a.commitsScroll += delta
				}
			}
		} else if a.commitsCursor < 0 || a.commitsCursor >= len(a.commits) {
			a.commitsCursor = 0
		}
	} else {
		if a.commitsCursor < 0 || a.commitsCursor >= len(a.commits) {
			a.commitsCursor = 0
		}
		if a.commitsCursor == 0 && !a.commitsManualScroll {
			a.commitsScroll = 0
			a.commitsManualScroll = false
		}
	}
	if newUnread > 0 && a.showCommitsSidebar && a.commitsScroll == 0 {
		shouldScroll := true
		if strings.TrimSpace(a.sidebarFilter) != "" {
			shouldScroll = false
			for _, idx := range a.filteredCommitIndices() {
				if a.unreadCommits[a.commits[idx].Hash] {
					shouldScroll = true
					break
				}
			}
		}
		if shouldScroll {
			a.commitsScroll = 0
			a.commitsManualScroll = true
		}
	}
	if a.showCommitsSidebar {
		if q := strings.TrimSpace(a.sidebarFilter); q != "" {
			vis := a.filteredCommitIndices()
			if len(vis) > 0 {
				if !slices.Contains(vis, a.commitsCursor) {
					a.commitsCursor = vis[0]
					a.commitsScroll = 0
				}
				if !a.commitForceReload && a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) &&
					a.commits[a.commitsCursor].Hash == a.commitHash &&
					len(a.slots) > 0 {
					a.commitRestore = commitViewAnchor{}
					return
				}
				a.commitForceReload = false
				preserveManual := a.commitsManualScroll && a.commitsScroll > 0
				a.selectCommit(a.commitsCursor)
				if preserveManual {
					a.commitsManualScroll = true
				}
				return
			}
			if isHexCommitQuery(q) && len(q) >= 7 {
				a.resolveOutOfWindowCommit(a.runCtx, q, 0)
				return
			}
		}
		forceReload := a.commitForceReload
		a.commitForceReload = false
		if !forceReload && a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) &&
			a.commits[a.commitsCursor].Hash == a.commitHash &&
			len(a.slots) > 0 {
			// Active immutable commit is already loaded on screen; clear restore anchor without reloading or blipping statusMsg.
			a.commitRestore = commitViewAnchor{}
			return
		}
		if a.commitsCursor == 0 && a.commitPrefetchSeq != 0 && a.commitPrefetchSeq == a.commitLoadSeq &&
			a.commitHash == "" && !a.commitRestore.active {
			// HEAD diff prefetch started in parallel with LoadRecentCommitsFast is already in flight.
			return
		}
		preserveManual := a.commitsManualScroll && a.commitsScroll > 0
		a.selectCommit(a.commitsCursor)
		if preserveManual {
			a.commitsManualScroll = true
		}
	}
}

func isHexCommitQuery(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 4 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b < '0' || b > '9') && (b < 'a' || b > 'f') && (b < 'A' || b > 'F') {
			return false
		}
	}
	return true
}

func matchesCommitFilter(c git.CommitMeta, qLower string) bool {
	if qLower == "" {
		return true
	}
	return strings.Contains(strings.ToLower(c.Hash), qLower) ||
		strings.Contains(strings.ToLower(c.Short), qLower) ||
		strings.Contains(strings.ToLower(c.Subject), qLower) ||
		strings.Contains(strings.ToLower(c.Author), qLower) ||
		strings.Contains(strings.ToLower(c.Refs), qLower) ||
		strings.Contains(strings.ToLower(c.Body), qLower)
}

func (a *App) filteredCommitIndices() []int {
	if !a.commitFilterDirty && a.commitFilterCache != nil {
		return a.commitFilterCache
	}
	a.commitFilterDirty = false
	q := strings.ToLower(strings.TrimSpace(a.sidebarFilter))
	dayCounts := make(map[string]int, 8)
	remoteCount := 0
	var out []int
	if q == "" {
		out = make([]int, len(a.commits))
		for i := range a.commits {
			out[i] = i
			if d := a.commits[i].Day; d != "" {
				dayCounts[d]++
			}
			if !a.commits[i].LocalOnly {
				remoteCount++
			}
		}
	} else {
		out = make([]int, 0, 16)
		for i, c := range a.commits {
			if matchesCommitFilter(c, q) {
				out = append(out, i)
				if d := c.Day; d != "" {
					dayCounts[d]++
				}
				if !c.LocalOnly {
					remoteCount++
				}
			}
		}
	}
	a.commitFilterCache = out
	a.commitDayCounts = dayCounts
	a.commitRemoteCount = remoteCount
	return out
}

func (a *App) cancelCommitResolve() {
	a.mu.Lock()
	cancel := a.commitResolveCancel
	a.commitResolveCancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) onCommitFilterUpdated(ctx context.Context, immediate bool) {
	a.commitFilterDirty = true
	a.commitsScroll = 0
	a.commitsManualScroll = false
	vis := a.filteredCommitIndices()
	if len(vis) > 0 {
		a.cancelCommitResolve()
		a.commitResolving = false
		a.commitResolveQuery = ""
		a.commitsCursor = vis[0]
		delay := commitSelectDebounce
		if immediate {
			delay = 0
		}
		if immediate || a.commitHash != a.commits[a.commitsCursor].Hash {
			a.selectCommitWithDelay(a.commitsCursor, delay)
		}
		return
	}
	if q := strings.TrimSpace(a.sidebarFilter); isHexCommitQuery(q) && len(q) >= 7 {
		delay := commitSelectDebounce
		if immediate {
			delay = 0
			a.commitResolveQuery = ""
		}
		a.resolveOutOfWindowCommit(ctx, q, delay)
	}
}

func (a *App) resolveOutOfWindowCommit(ctx context.Context, query string, delay time.Duration) {
	q := strings.TrimSpace(query)
	if a.opts.RepoDir == "" || a.screen == nil || !isHexCommitQuery(q) || len(q) < 7 {
		return
	}
	if delay > 0 && q == a.commitResolveQuery {
		return
	}
	parentCtx := a.runCtx
	if parentCtx == nil {
		parentCtx = ctx
	}
	if parentCtx == nil {
		return
	}
	a.mu.Lock()
	if prev := a.commitResolveCancel; prev != nil {
		prev()
	}
	rctx, cancel := context.WithCancel(parentCtx)
	a.commitResolveCancel = cancel
	a.mu.Unlock()

	a.commitResolveQuery = q
	a.commitResolving = true
	a.commitsListSeq++
	seq := a.commitsListSeq
	base := slices.Clone(a.commits)
	repo := a.opts.RepoDir
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer cancel()
		if delay > 0 {
			t := time.NewTimer(delay)
			select {
			case <-rctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
		meta, err := git.LoadCommitMeta(rctx, repo, q)
		if rctx.Err() != nil {
			return
		}
		if err != nil {
			_ = screen.PostEvent(&commitsLoadedEvent{
				when:       time.Now(),
				seq:        seq,
				keepScroll: true,
				commits:    base,
			})
			return
		}
		if !slices.ContainsFunc(base, func(c git.CommitMeta) bool { return c.Hash == meta.Hash }) {
			base = append(base, meta)
		}
		_ = screen.PostEvent(&commitsLoadedEvent{
			when:       time.Now(),
			seq:        seq,
			anchorHash: meta.Hash,
			commits:    base,
		})
	}()
}

// jumpToCommitQuery switches into Commit Mode filtered to query (resolving any
// out-of-window commit SHA via git log -1 so full or short hashes always load).
func (a *App) jumpToCommitQuery(ctx context.Context, query string) {
	q := strings.TrimSpace(query)
	if q == "" || a.opts.RepoDir == "" {
		return
	}
	a.sidebarFilter = q
	a.filterDirty = true
	a.commitFilterDirty = true
	a.commitResolveQuery = ""
	a.sidebarRowsDirty = true
	if a.showCommitsSidebar {
		a.onCommitFilterUpdated(ctx, true)
		return
	}
	// Enter Commit Mode and load recent commits + resolve q atomically in one sequence.
	a.showCommitsSidebar = true
	if a.savedReview == nil {
		a.savedReview = a.captureReviewState()
	}
	a.mu.Lock()
	a.opts.Pathspecs = nil
	a.mu.Unlock()
	a.showSidebar = true
	a.focusSidebar = true
	a.commitCache = nil
	a.commitCacheOrder = nil
	a.commitCardCache = nil
	a.commitRestore = commitViewAnchor{}
	a.pendingDiffAnchor = diffScrollAnchor{}
	a.commitHash = ""
	a.commitsCursor = 0
	a.commitsScroll = 0
	a.commitsManualScroll = false
	a.commitsFetchLimit = commitListLimit

	rctx := a.runCtx
	if rctx == nil {
		rctx = ctx
	}
	if rctx == nil || a.screen == nil {
		return
	}
	a.commitsLoading = true
	a.commitResolving = true
	a.commitsListSeq++
	seq := a.commitsListSeq
	repo := a.opts.RepoDir
	screen := a.screen
	limit := a.effectiveCommitLimit()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		list, missing, err := git.LoadRecentCommitsFast(rctx, repo, limit)
		if rctx.Err() != nil {
			return
		}
		anchor := ""
		if err == nil {
			qLow := strings.ToLower(q)
			for _, c := range list {
				if matchesCommitFilter(c, qLow) {
					anchor = c.Hash
					break
				}
			}
			if anchor == "" && isHexCommitQuery(q) && len(q) >= 7 {
				if meta, merr := git.LoadCommitMeta(rctx, repo, q); merr == nil {
					if !slices.ContainsFunc(list, func(c git.CommitMeta) bool { return c.Hash == meta.Hash }) {
						list = append(list, meta)
					}
					anchor = meta.Hash
				}
			}
			_ = screen.PostEvent(&commitsLoadedEvent{
				when:       time.Now(),
				seq:        seq,
				anchorHash: anchor,
				keepScroll: false,
				commits:    list,
			})
			a.streamMissingCommitStats(rctx, screen, repo, seq, missing)
			return
		}
		_ = screen.PostEvent(&commitsLoadedEvent{
			when:       time.Now(),
			seq:        seq,
			anchorHash: anchor,
			commits:    list,
			err:        err,
		})
	}()
}

type commitDiffLoadedEvent struct {
	when       time.Time
	seq        uint64
	optSig     string
	meta       git.CommitMeta
	entries    []changeset.FileEntry
	diffs      []changeset.FileDiff
	totalLines []int
	err        error
}

func (e *commitDiffLoadedEvent) When() time.Time { return e.when }

type commitDeferredDiffsEvent struct {
	when    time.Time
	seq     uint64
	hash    string
	indices []int
	diffs   []changeset.FileDiff
}

func (e *commitDeferredDiffsEvent) When() time.Time { return e.when }

func (a *App) handleCommitDeferredDiffs(e *commitDeferredDiffsEvent) bool {
	if !a.showCommitsSidebar || e.hash == "" || e.hash != a.commitHash {
		return false
	}
	a.mu.Lock()
	stale := e.seq != 0 && e.seq != a.commitLoadSeq
	a.mu.Unlock()
	if stale {
		return false
	}
	updated := false
	for k, idx := range e.indices {
		if idx < 0 || idx >= len(a.slots) {
			continue
		}
		a.slots[idx].loading = false
		if k >= len(e.diffs) {
			continue
		}
		rawCopy := e.diffs[k]
		if !rawCopy.Loaded {
			continue
		}
		slot := &a.slots[idx]
		a.totalAdded += rawCopy.Entry.Added - slot.entry.Added
		a.totalDeleted += rawCopy.Entry.Deleted - slot.entry.Deleted
		slot.rawDiff = &rawCopy
		slot.entry = rawCopy.Entry
		if !slot.userToggledCollapse && !slot.collapsed &&
			a.shouldAutoCollapseEntries(len(a.slots)) && (slot.entry.Generated || slot.entry.Vendored) {
			slot.collapsed = true
			slot.autoCollapsed = true
		}
		slot.loading = false
		a.fuseSlotSingleLineMiddleGaps(slot)
		a.applySlotFilters(slot)
		a.loadedCount++
		updated = true
	}
	if updated {
		anchorIdx := -1
		localOff := 0
		if a.scrollY > 0 && len(a.layout.offsets) == len(a.slots) && len(a.slots) > 0 {
			anchorIdx = a.activeFileIdx()
			if anchorIdx >= 0 && anchorIdx < len(a.layout.offsets) {
				localOff = a.scrollY - (a.streamCommitHeaderHeight() + a.layout.offsets[anchorIdx])
			}
		}
		a.layout.offsets = nil
		a.layout.smart = a.opts.Mode == changeset.ModeSmart
		a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
		if anchorIdx >= 0 && anchorIdx < len(a.layout.offsets) {
			a.scrollY = max(0, a.streamCommitHeaderHeight()+a.layout.offsets[anchorIdx]+localOff)
		}
		a.clampScroll(a.bodyH())
		if strings.TrimSpace(a.searchQuery) != "" && a.runCtx != nil {
			a.triggerLiveFind(a.runCtx, a.searchQuery, false)
		}
	}
	return updated
}

type commitLineCountsLoadedEvent struct {
	when       time.Time
	seq        uint64
	hash       string
	totalLines []int
}

func (e *commitLineCountsLoadedEvent) When() time.Time { return e.when }

func (a *App) handleCommitLineCountsLoaded(e *commitLineCountsLoadedEvent) bool {
	if !a.showCommitsSidebar || e.hash == "" || e.hash != a.commitHash {
		return false
	}
	a.mu.Lock()
	stale := e.seq != 0 && e.seq != a.commitLoadSeq
	a.mu.Unlock()
	if stale {
		return false
	}
	updated := false
	for i, n := range e.totalLines {
		if n > 0 && i < len(a.slots) && a.slots[i].totalLines == 0 {
			a.slots[i].totalLines = n
			updated = true
		}
	}
	if updated {
		anchorIdx := -1
		localOff := 0
		if a.scrollY > 0 && len(a.layout.offsets) == len(a.slots) && len(a.slots) > 0 {
			anchorIdx = a.activeFileIdx()
			if anchorIdx >= 0 && anchorIdx < len(a.layout.offsets) {
				localOff = a.scrollY - (a.streamCommitHeaderHeight() + a.layout.offsets[anchorIdx])
			}
		}
		a.layout.offsets = nil
		a.layout.smart = a.opts.Mode == changeset.ModeSmart
		a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
		if anchorIdx >= 0 && anchorIdx < len(a.layout.offsets) {
			a.scrollY = max(0, a.streamCommitHeaderHeight()+a.layout.offsets[anchorIdx]+localOff)
		}
		a.clampScroll(a.bodyH())
	}
	return updated
}

type commitHit struct {
	startY int
	endY   int
	idx    int
}

type marqueeTickEvent struct {
	when time.Time
}

func (e *marqueeTickEvent) When() time.Time { return e.when }

// commitMenuSummary returns the active commit's subject line (git %s) for the
// menu bar marquee between the hash and file-count summary.
func (a *App) commitMenuSummary() string {
	if a.commitMeta == nil {
		return ""
	}
	if a.marqueeHash == a.commitMeta.Hash && a.marqueeText != "" {
		return a.marqueeText
	}
	subject := strings.TrimSpace(a.commitMeta.Subject)
	if subject == "" {
		if parts := git.SummarizeCommit(*a.commitMeta); len(parts) > 0 {
			subject = parts[0]
		}
	}
	a.marqueeHash = a.commitMeta.Hash
	a.marqueeText = subject
	a.marqueeTick = 0
	a.marqueeOffset = 0
	a.marqueeManual = false
	a.marqueePaused = false
	a.marqueeDragActive = false
	a.marqueeDragMoved = false
	return subject
}

const marqueePauseTicks = 8

func marqueeOffsetForTick(runeLen, maxW, tick int) int {
	if maxW <= 0 || runeLen <= maxW {
		return 0
	}
	travel := runeLen - maxW
	cycle := marqueePauseTicks + travel + marqueePauseTicks
	pos := tick % cycle
	if pos < 0 {
		pos = 0
	}
	switch {
	case pos < marqueePauseTicks:
		return 0
	case pos < marqueePauseTicks+travel:
		return pos - marqueePauseTicks
	default:
		return travel
	}
}

func marqueeSliceAt(s string, maxW, offset int) string {
	if maxW <= 0 || s == "" {
		return ""
	}
	totalW := textDisplayWidth(s)
	if totalW <= maxW {
		return s
	}
	maxOff := totalW - maxW
	if offset < 0 {
		offset = 0
	}
	if offset > maxOff {
		offset = maxOff
	}
	return sliceByDisplayCols(s, offset, offset+maxW)
}

// marqueeSlice returns a maxW-wide display-column window scrolling smoothly
// left-to-right with a calm pause at the start and end.
func marqueeSlice(s string, maxW, tick int) string {
	if maxW <= 0 || s == "" {
		return ""
	}
	totalW := textDisplayWidth(s)
	if totalW <= maxW {
		return s
	}
	off := marqueeOffsetForTick(totalW, maxW, tick)
	return sliceByDisplayCols(s, off, off+maxW)
}

func (a *App) currentMarqueeOffset() int {
	gapW := a.marqueeGap[1] - a.marqueeGap[0]
	if gapW <= 0 || a.marqueeText == "" {
		return 0
	}
	n := textDisplayWidth(a.marqueeText)
	if n <= gapW {
		return 0
	}
	maxOff := n - gapW
	var off int
	if a.marqueeManual || a.marqueePaused {
		off = a.marqueeOffset
	} else {
		off = marqueeOffsetForTick(n, gapW, a.marqueeTick)
	}
	if off < 0 {
		return 0
	}
	if off > maxOff {
		return maxOff
	}
	return off
}

func (a *App) panMarqueeTo(offset int) {
	gapW := a.marqueeGap[1] - a.marqueeGap[0]
	if gapW <= 0 || a.marqueeText == "" {
		return
	}
	maxOff := textDisplayWidth(a.marqueeText) - gapW
	if maxOff <= 0 {
		return
	}
	if offset < 0 {
		offset = 0
	}
	if offset > maxOff {
		offset = maxOff
	}
	a.marqueePaused = true
	a.marqueeManual = true
	a.marqueeOffset = offset
	a.mu.Lock()
	a.marqueeStop = true
	a.mu.Unlock()
	a.renderMenuMarquee()
}

func (a *App) nudgeMarquee(delta int) {
	a.panMarqueeTo(a.currentMarqueeOffset() + delta)
}

func (a *App) toggleMarqueePause() {
	if a.marqueeText == "" {
		return
	}
	if a.marqueePaused {
		a.marqueePaused = false
		a.marqueeManual = false
		a.marqueeTick = marqueePauseTicks + a.marqueeOffset
		a.ensureMarqueeLoop(textDisplayWidth(a.marqueeText) > (a.marqueeGap[1] - a.marqueeGap[0]))
		a.statusMsg = "summary scrolling"
	} else {
		a.marqueeOffset = a.currentMarqueeOffset()
		a.marqueePaused = true
		a.marqueeManual = true
		a.mu.Lock()
		a.marqueeStop = true
		a.mu.Unlock()
		a.statusMsg = "summary paused (click to resume, drag/scroll to pan)"
	}
}

func (a *App) ensureMarqueeLoop(needed bool) {
	if !needed {
		a.mu.Lock()
		a.marqueeStop = true
		a.mu.Unlock()
		return
	}
	if a.runCtx == nil || a.screen == nil {
		return
	}
	a.mu.Lock()
	if a.marqueeActive {
		a.marqueeStop = false
		a.mu.Unlock()
		return
	}
	a.marqueeActive = true
	a.marqueeStop = false
	a.mu.Unlock()

	ctx := a.runCtx
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() {
			a.mu.Lock()
			a.marqueeActive = false
			a.mu.Unlock()
		}()
		t := time.NewTicker(180 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				a.mu.Lock()
				if a.marqueeStop {
					a.marqueeActive = false
					a.mu.Unlock()
					return
				}
				a.mu.Unlock()
				_ = screen.PostEvent(&marqueeTickEvent{when: now})
			}
		}
	}()
}

type savedReviewState struct {
	source          changeset.SourceKind
	from            string
	to              string
	target          string
	label           string
	pathspecs       []string
	optSig          string
	commitMeta      *git.CommitMeta
	commitHash      string
	commitShort     string
	slots           []fileSlot
	pathIndex       map[string]int
	layout          layoutIndex
	scrollY         int
	scrollX         int
	sidebarCursor   int
	sidebarScroll   int
	totalAdded      int
	totalDeleted    int
	loadedCount     int
	fileTypeSummary string
	fileTypeItems   []fileTypeCount
	fileTypeOther   int
	dirty           bool
}

func (a *App) captureReviewState() *savedReviewState {
	return &savedReviewState{
		source:          a.opts.Source,
		from:            a.opts.From,
		to:              a.opts.To,
		target:          a.opts.Target,
		label:           a.opts.Label,
		pathspecs:       slices.Clone(a.opts.Pathspecs),
		optSig:          a.commitOptionsSig(),
		commitMeta:      a.commitMeta,
		commitHash:      a.commitHash,
		commitShort:     a.commitShort,
		slots:           a.slots,
		pathIndex:       a.pathIndex,
		layout:          a.layout.clone(),
		scrollY:         a.scrollY,
		scrollX:         a.scrollX,
		sidebarCursor:   a.sidebarCursor,
		sidebarScroll:   a.sidebarScroll,
		totalAdded:      a.totalAdded,
		totalDeleted:    a.totalDeleted,
		loadedCount:     a.loadedCount,
		fileTypeSummary: a.fileTypeSummary,
		fileTypeItems:   a.fileTypeItems,
		fileTypeOther:   a.fileTypeOther,
	}
}

func (a *App) renderMenuMarquee() {
	if a.screen == nil || !a.showCommitsSidebar || a.marqueeText == "" {
		return
	}
	gapStart, gapEnd := a.marqueeGap[0], a.marqueeGap[1]
	gapW := gapEnd - gapStart
	if gapW < 12 {
		return
	}
	bg := a.surface(a.theme.HeaderBG)
	clearSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.HeaderFG)
	for x := gapStart; x < gapEnd; x++ {
		a.screen.SetContent(x, 0, ' ', nil, clearSt)
	}
	drawText(a.screen, gapStart, 0, gapEnd, marqueeSliceAt(a.marqueeText, gapW, a.currentMarqueeOffset()), clearSt.Foreground(a.theme.FooterFG))
	a.screen.Show()
}

// handleMouseWheelCommitsOnly handles wheel scrolling directly over the commits
// sidebar without triggering a full-screen render or patch enqueue scans.
func (a *App) handleMouseWheelCommitsOnly(ev *tcell.EventMouse) bool {
	if !a.showCommitsSidebar || a.showSearchModal || a.showAgentPicker || a.showPalette || a.showHelp || a.activeMenu != menuNone || a.ctxMenuOpen {
		return false
	}
	btns := ev.Buttons()
	if btns&(tcell.WheelUp|tcell.WheelDown) == 0 {
		return false
	}
	mx, my := ev.Position()
	sw := a.sidebarWidth()
	if sw <= 0 || my < topBodyY || my >= a.height-1 {
		return false
	}
	sidebarX, _, _, _ := a.sidebarBounds(a.width)
	if mx < sidebarX || mx >= sidebarX+sw {
		return false
	}
	if a.swallowWheelInertia(ev) {
		return true
	}
	if btns&tcell.WheelUp != 0 {
		a.scrollCommitsBy(-1)
	} else {
		a.scrollCommitsBy(1)
	}
	return true
}

func (a *App) renderCommitsSidebarOnly() {
	if a.screen == nil || !a.showCommitsSidebar {
		return
	}
	sw := a.sidebarWidth()
	if sw <= 0 {
		return
	}
	sidebarX, _, _, _ := a.sidebarBounds(a.width)
	panelH := a.height - topBodyY - 1
	if panelH <= 0 {
		return
	}
	a.drawCommitsSidebar(sidebarX, topBodyY, sw, panelH)
	a.lastAgesSig = a.computeVisibleAgesSig(a.currentNow())
	a.screen.Show()
}

// splitConventionalSubject splits "<type>[(<scope>)][!]: <summary>" onto two
// parts so commit cards and headers can highlight the conventional prefix.
func splitConventionalSubject(subject string) (prefix, rest string, ok bool) {
	s := strings.TrimSpace(subject)
	colon := strings.IndexByte(s, ':')
	if colon <= 0 || colon > 96 || colon+1 >= len(s) || s[colon+1] != ' ' {
		return "", "", false
	}
	head := s[:colon]
	// Strip optional breaking-change marker '!' before checking type/scope.
	bodyHead := strings.TrimSuffix(head, "!")
	if bodyHead == "" {
		return "", "", false
	}
	if lp := strings.IndexByte(bodyHead, '('); lp >= 0 {
		if lp == 0 || bodyHead[len(bodyHead)-1] != ')' || strings.IndexByte(bodyHead, ')') != len(bodyHead)-1 {
			return "", "", false
		}
		typ := bodyHead[:lp]
		scope := bodyHead[lp+1 : len(bodyHead)-1]
		if !isConvType(typ) || !isConvScope(scope) {
			return "", "", false
		}
	} else if !isConvType(bodyHead) {
		return "", "", false
	}
	rest = strings.TrimSpace(s[colon+2:])
	if rest == "" {
		return "", "", false
	}
	return head + ":", rest, true
}

func isConvType(s string) bool {
	if s == "" || len(s) > 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		isLower := b >= 'a' && b <= 'z'
		isUpper := b >= 'A' && b <= 'Z'
		isDigit := b >= '0' && b <= '9'
		if !isLower && !isUpper && !isDigit && b != '-' && b != '_' {
			return false
		}
	}
	return true
}

func isConvScope(s string) bool {
	if s == "" || len(s) > 80 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		isLower := b >= 'a' && b <= 'z'
		isUpper := b >= 'A' && b <= 'Z'
		isDigit := b >= '0' && b <= '9'
		switch {
		case isLower || isUpper || isDigit:
		case b == '-' || b == '_' || b == '/' || b == '.' || b == ',' || b == '+' || b == '*' || b == '@':
		case b == ' ' && i > 0 && s[i-1] == ',':
		default:
			return false
		}
	}
	return true
}

func (a *App) cachedCardFor(c git.CommitMeta, innerW int) cachedCommitCard {
	if a.commitCardCache == nil || a.commitCardCacheW != innerW {
		a.commitCardCache = make(map[string]cachedCommitCard, min(len(a.commits), 32))
		a.commitCardCacheW = innerW
	}
	if cc, ok := a.commitCardCache[c.Hash]; ok {
		return cc
	}
	shortHash := c.Short
	if len(shortHash) > 7 && innerW < 34 {
		shortHash = shortHash[:7]
	}
	cc := cachedCommitCard{
		wrapped:     wordWrapLines(c.Subject, innerW, 3),
		authorLabel: commitAuthorLabel(c),
		age:         formatCommitAgeAt(c, a.currentNow()),
		shortHash:   shortHash,
	}
	a.commitCardCache[c.Hash] = cc
	return cc
}

func (a *App) cancelCommitLoad() {
	a.mu.Lock()
	cancel := a.commitLoadCancel
	a.commitLoadCancel = nil
	a.commitLoadSeq++
	a.commitPrefetchSeq = 0
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) restoreReviewState(s *savedReviewState) {
	if s == nil {
		return
	}
	a.cancelCommitLoad()
	// Bump generation so any in-flight patch loads from a browsed commit are dropped.
	a.mu.Lock()
	a.generation++
	a.opts.Source = s.source
	a.opts.From = s.from
	a.opts.To = s.to
	a.opts.Target = s.target
	a.opts.Label = s.label
	a.opts.Pathspecs = slices.Clone(s.pathspecs)
	a.syncWorkerGenerationLocked()
	a.workQueue = nil
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	a.commitMeta = s.commitMeta
	a.commitHash = s.commitHash
	a.commitShort = s.commitShort
	a.slots = s.slots
	a.pathIndex = s.pathIndex
	a.layout = s.layout.clone()
	a.scrollY = s.scrollY
	a.scrollX = s.scrollX
	a.stopMomentum()
	a.sidebarCursor = s.sidebarCursor
	a.sidebarScroll = s.sidebarScroll
	a.totalAdded = s.totalAdded
	a.totalDeleted = s.totalDeleted
	a.loadedCount = s.loadedCount
	a.fileTypeSummary = s.fileTypeSummary
	a.fileTypeItems = s.fileTypeItems
	a.fileTypeOther = s.fileTypeOther
	a.filterDirty = true
	a.sidebarRowsDirty = true
	a.lastJumpKey = 0
	a.lastJumpTime = time.Time{}
	a.clearSelection()
	optChanged := s.optSig != "" && s.optSig != a.commitOptionsSig()
	if optChanged {
		for i := range a.slots {
			if a.slots[i].rawDiff != nil {
				a.applySlotFilters(&a.slots[i])
			}
		}
	}
	a.layout.offsets = nil
	a.layout.smart = a.opts.Mode == changeset.ModeSmart
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
	a.clampScroll(a.bodyH())
	a.syncSidebarToActive()
	if optChanged && a.runCtx != nil && a.opts.Source != changeset.SourcePatch {
		a.onWatchEvent(a.runCtx, watch.Event{FullRefresh: true})
	} else {
		a.enqueueVisible()
	}
}

type ageTickEvent struct {
	when time.Time
}

func (e *ageTickEvent) When() time.Time { return e.when }

func (a *App) currentNow() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
}

func formatRelativeSeconds(sec int64) string {
	if sec < 60 {
		return "Now"
	}
	min := sec / 60
	if min < 60 {
		return fmt.Sprintf("%dm", min)
	}
	hr := min / 60
	if hr < 2 {
		m := min % 60
		if m == 0 {
			return "1h"
		}
		return fmt.Sprintf("1h%dm", m)
	}
	if hr < 24 {
		return fmt.Sprintf("%dh", hr)
	}
	day := hr / 24
	if day < 14 {
		return fmt.Sprintf("%dd", day)
	}
	if day < 30 {
		return fmt.Sprintf("%dw", day/7)
	}
	mo := day / 30
	if mo < 12 {
		if mo < 1 {
			mo = 1
		}
		return fmt.Sprintf("%dmo", mo)
	}
	y := day / 365
	if y < 1 {
		y = 1
	}
	return fmt.Sprintf("%dy", y)
}

func parseCommitDateString(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05Z",
		time.RFC3339,
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func formatCommitAgeAt(c git.CommitMeta, now time.Time) string {
	if c.Timestamp > 0 {
		return formatRelativeSeconds(now.Unix() - c.Timestamp)
	}
	if t, ok := parseCommitDateString(c.Date); ok {
		return formatRelativeSeconds(now.Unix() - t.Unix())
	}
	return compactRelativeDate(c.Date)
}

func (a *App) computeVisibleAgesSig(now time.Time) string {
	var b strings.Builder
	if a.commitMeta != nil {
		b.WriteString("h:")
		b.WriteString(formatCommitAgeAt(*a.commitMeta, now))
	}
	if a.showCommitsSidebar && len(a.commits) > 0 {
		remH := max(5, a.height-topBodyY-2)
		maxCards := max(2, remH/commitCardHeight+2)
		end := min(len(a.commits), a.commitsScroll+maxCards)
		for i := max(0, a.commitsScroll); i < end; i++ {
			b.WriteByte('|')
			b.WriteString(formatCommitAgeAt(a.commits[i], now))
		}
	}
	if a.opts.Blame && len(a.slots) > 0 {
		vr := a.visibleFileRange(0)
		for fi := vr.start; fi <= vr.end && fi < len(a.slots); fi++ {
			if fi < 0 {
				continue
			}
			slot := &a.slots[fi]
			seenTS := make(map[int64]struct{}, 8)
			for _, bm := range []map[int]changeset.BlameLine{slot.blame, slot.oldBlame} {
				for _, bl := range bm {
					if bl.Time <= 0 {
						continue
					}
					if _, dup := seenTS[bl.Time]; dup {
						continue
					}
					seenTS[bl.Time] = struct{}{}
					b.WriteByte(',')
					b.WriteString(git.CompactAge(now.Unix() - bl.Time))
				}
			}
		}
	}
	return b.String()
}

func (a *App) visibleAgesChanged(now time.Time) bool {
	return a.computeVisibleAgesSig(now) != a.lastAgesSig
}

func compactRelativeDate(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "now") || strings.EqualFold(s, "just now") || strings.EqualFold(s, "in the future") {
		return "Now"
	}
	s = strings.TrimSuffix(s, " ago")
	parts := strings.Fields(s)
	if len(parts) != 2 {
		return s
	}
	numStr, unit := parts[0], strings.ToLower(parts[1])
	num := 0
	for i := 0; i < len(numStr); i++ {
		if numStr[i] < '0' || numStr[i] > '9' {
			num = -1
			break
		}
		num = num*10 + int(numStr[i]-'0')
	}
	switch {
	case strings.HasPrefix(unit, "sec"):
		return "Now"
	case strings.HasPrefix(unit, "min"):
		if num == 0 {
			return "Now"
		}
		if num >= 60 {
			h, m := num/60, num%60
			if m == 0 {
				return fmt.Sprintf("%dh", h)
			}
			return fmt.Sprintf("%dh%dm", h, m)
		}
		return numStr + "m"
	case strings.HasPrefix(unit, "hour"):
		if num >= 24 {
			d, h := num/24, num%24
			if h == 0 {
				return fmt.Sprintf("%dd", d)
			}
			return fmt.Sprintf("%dd%dh", d, h)
		}
		return numStr + "h"
	case strings.HasPrefix(unit, "day"):
		return numStr + "d"
	case strings.HasPrefix(unit, "week"):
		return numStr + "w"
	case strings.HasPrefix(unit, "mon"):
		return numStr + "mo"
	case strings.HasPrefix(unit, "year"):
		return numStr + "y"
	default:
		return s
	}
}

// commitAuthorLabel returns the primary author, appending a co-author name when
// the commit body includes a Co-authored-by trailer (e.g. "Alice & Claude").
func commitAuthorLabel(c git.CommitMeta) string {
	author := strings.TrimSpace(c.Author)
	if c.Body == "" {
		return author
	}
	for _, raw := range strings.Split(c.Body, "\n") {
		ln := strings.TrimSpace(raw)
		low := strings.ToLower(ln)
		if !strings.HasPrefix(low, "co-authored-by:") {
			continue
		}
		rest := strings.TrimSpace(ln[len("co-authored-by:"):])
		if lt := strings.IndexByte(rest, '<'); lt >= 0 {
			rest = strings.TrimSpace(rest[:lt])
		}
		if rest == "" || strings.EqualFold(rest, author) {
			continue
		}
		if sp := strings.IndexByte(rest, ' '); sp > 0 {
			rest = rest[:sp]
		}
		if author == "" {
			return rest
		}
		return author + " & " + rest
	}
	return author
}

type cachedCommitReview struct {
	optSig            string
	slots             []fileSlot
	pathIndex         map[string]int
	layout            layoutIndex
	layoutSplit       bool
	layoutSmart       bool
	layoutHunkHeaders bool
	scrollY           int
	scrollX           int
	totalAdded        int
	totalDeleted      int
	loadedCount       int
	fileTypeSummary   string
	fileTypeItems     []fileTypeCount
	fileTypeOther     int
}

func (a *App) commitOptionsSig() string {
	return fmt.Sprintf("%s|%t|%t|%t|%t|%t|%t|%t|%t|%d",
		a.opts.IgnoreMode.Effective(a.opts.IgnoreWhitespace),
		a.opts.IgnoreWhitespace,
		a.opts.HideMermaid,
		a.opts.HideGoImports,
		a.opts.CollapseGenerated,
		a.opts.Structural,
		a.opts.IgnoreComments,
		a.opts.RenderMarkdown,
		a.opts.HunkHeaders,
		a.opts.Mode,
	)
}

func (a *App) touchCommitCacheOrder(hash string) {
	if idx := slices.Index(a.commitCacheOrder, hash); idx >= 0 {
		a.commitCacheOrder = slices.Delete(a.commitCacheOrder, idx, idx+1)
	}
	a.commitCacheOrder = append(a.commitCacheOrder, hash)
}

func (a *App) cacheCurrentCommit(hash string) {
	if hash == "" || len(a.slots) == 0 || a.opts.Source != changeset.SourceShow {
		return
	}
	for i := range a.slots {
		if a.slots[i].loading {
			// Avoid caching partial stats/counts while deferred oversized files are still loading.
			return
		}
	}
	if a.commitCache == nil {
		a.commitCache = make(map[string]*cachedCommitReview)
	}
	if _, exists := a.commitCache[hash]; !exists && len(a.commitCache) >= commitCacheMax && len(a.commitCacheOrder) > 0 {
		oldest := a.commitCacheOrder[0]
		a.commitCacheOrder = a.commitCacheOrder[1:]
		delete(a.commitCache, oldest)
	}
	a.touchCommitCacheOrder(hash)
	a.commitCache[hash] = &cachedCommitReview{
		optSig:            a.commitOptionsSig(),
		slots:             a.slots,
		pathIndex:         a.pathIndex,
		layout:            a.layout.clone(),
		layoutSplit:       a.currentSplit(),
		layoutSmart:       a.layout.smart,
		layoutHunkHeaders: a.opts.HunkHeaders,
		scrollY:           a.scrollY,
		scrollX:           a.scrollX,
		totalAdded:        a.totalAdded,
		totalDeleted:      a.totalDeleted,
		loadedCount:       a.loadedCount,
		fileTypeSummary:   a.fileTypeSummary,
		fileTypeItems:     a.fileTypeItems,
		fileTypeOther:     a.fileTypeOther,
	}
}

func (a *App) applyCachedCommit(meta git.CommitMeta, c *cachedCommitReview) {
	a.cancelCommitLoad()
	a.touchCommitCacheOrder(meta.Hash)
	a.mu.Lock()
	a.generation++
	a.opts.Source = changeset.SourceShow
	a.opts.Target = meta.Hash
	a.opts.Label = meta.Short + " " + meta.Subject
	a.opts.Pathspecs = nil
	a.syncWorkerGenerationLocked()
	a.workQueue = nil
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	prevHash := a.commitHash
	m := meta
	a.commitMeta = &m
	a.commitHash = meta.Hash
	a.commitShort = meta.Short
	a.switchCommitAgentScope(prevHash, meta.Hash)
	a.slots = c.slots
	a.pathIndex = c.pathIndex
	a.layout = c.layout.clone()
	a.totalAdded = c.totalAdded
	a.totalDeleted = c.totalDeleted
	a.loadedCount = c.loadedCount
	a.fileTypeSummary = c.fileTypeSummary
	a.fileTypeItems = c.fileTypeItems
	a.fileTypeOther = c.fileTypeOther
	a.scrollY = c.scrollY
	a.scrollX = c.scrollX
	a.commitHdrScroll = 0
	a.selectedHunk = 0
	a.activeBlameSlot = nil
	a.stopMomentum()
	a.filterDirty = true
	a.sidebarRowsDirty = true
	a.lastJumpKey = 0
	a.lastJumpTime = time.Time{}
	a.clearSelection()
	split := a.currentSplit()
	smart := a.opts.Mode == changeset.ModeSmart
	if c.layoutSplit != split || c.layoutSmart != smart || c.layoutHunkHeaders != a.opts.HunkHeaders {
		a.layout.smart = smart
		a.layout.rebuild(a.slots, split, a.opts.HunkHeaders)
		c.layout = a.layout
		c.layoutSplit = split
		c.layoutSmart = smart
		c.layoutHunkHeaders = a.opts.HunkHeaders
	}
	a.clampScroll(a.bodyH())
	if strings.TrimSpace(a.searchQuery) != "" && a.runCtx != nil {
		a.triggerLiveFind(a.runCtx, a.searchQuery, false)
	}
	a.statusMsg = "S-Tab diff mode"
}

func (a *App) captureCommitRestoreAnchor() string {
	anchorHash := a.commitHash
	anchorSubj := ""
	if a.commitMeta != nil {
		if anchorHash == "" {
			anchorHash = a.commitMeta.Hash
		}
		anchorSubj = a.commitMeta.Subject
	}
	if a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) {
		if anchorHash == "" {
			anchorHash = a.commits[a.commitsCursor].Hash
		}
		if anchorSubj == "" {
			anchorSubj = a.commits[a.commitsCursor].Subject
		}
	}
	filePath := ""
	localOffset := a.scrollY
	if len(a.slots) > 0 {
		cur := a.activeFileIdx()
		if cur >= 0 && cur < len(a.slots) && cur < len(a.layout.offsets) {
			filePath = a.slots[cur].entry.Path
			localOffset = a.scrollY - (a.streamCommitHeaderHeight() + a.layout.offsets[cur])
		}
	}
	a.commitRestore = commitViewAnchor{
		active:        anchorHash != "" || len(a.commits) > 0,
		hash:          anchorHash,
		subject:       anchorSubj,
		prevCursor:    a.commitsCursor,
		prevListScrl:  a.commitsScroll,
		prevManual:    a.commitsManualScroll,
		filePath:      filePath,
		localOffset:   localOffset,
		scrollY:       a.scrollY,
		scrollX:       a.scrollX,
		hdrScroll:     a.commitHdrScroll,
		sidebarCursor: a.sidebarCursor,
		sidebarScroll: a.sidebarScroll,
	}
	return anchorHash
}

// watchRefreshCommits silently refreshes the commit list when HEAD/refs change
// without wiping cached commits or reloading the active commit if its SHA is unchanged.
func (a *App) watchRefreshCommits() {
	if a.commitsLoading {
		return
	}
	anchorHash := a.captureCommitRestoreAnchor()
	a.loadRecentCommitsOpts(anchorHash, false, a.effectiveCommitLimit())
}

func (a *App) refreshCommitsPreservingView() {
	anchorHash := a.captureCommitRestoreAnchor()
	a.commitForceReload = true
	a.cancelCommitLoad()
	a.commitCache = nil
	a.commitCacheOrder = nil
	a.commitCardCache = nil
	a.commitHdrCacheHash = ""
	a.commitHdrCacheLines = nil
	a.marqueeHash = ""
	a.loadRecentCommitsOpts(anchorHash, false, a.effectiveCommitLimit())
}

// applyLoadedCommit swaps a freshly loaded commit and its preloaded visible
// file diffs into the viewer atomically in a single layout pass (no blank flash).
func (a *App) applyLoadedCommit(meta git.CommitMeta, entries []changeset.FileEntry, diffs []changeset.FileDiff, totalLines ...int) {
	a.ensureEntriesClassified(entries)
	a.mu.Lock()
	a.opts.Source = changeset.SourceShow
	a.opts.Target = meta.Hash
	a.opts.Label = meta.Short + " " + meta.Subject
	a.opts.Pathspecs = nil
	a.generation++
	a.syncWorkerGenerationLocked()
	a.workQueue = nil
	autoCol := a.shouldAutoCollapseEntries(len(entries))
	a.slots = make([]fileSlot, len(entries))
	a.pathIndex = make(map[string]int, len(entries))
	a.totalAdded = 0
	a.totalDeleted = 0
	a.loadedCount = 0
	a.currentLine = 0
	a.pngCache = nil
	a.fileTypeSummary, a.fileTypeItems, a.fileTypeOther = buildFileTypeSummary(entries)
	a.commitHdrScroll = 0
	for i, e := range entries {
		e.Index = i
		col := autoCol && (e.Generated || e.Vendored)
		a.slots[i] = fileSlot{entry: e, collapsed: col, autoCollapsed: col}
		a.pathIndex[e.Path] = i
		a.totalAdded += e.Added
		a.totalDeleted += e.Deleted
	}
	for i := range diffs {
		if i < len(a.slots) {
			if !diffs[i].Loaded {
				// Keep loading=true even on auto-collapsed deferred >1 MiB files so cacheCurrentCommit
				// waits for commitDeferredDiffsEvent to populate exact +Added/-Deleted line stats.
				a.slots[i].loading = true
				continue
			}
			rawCopy := diffs[i]
			linguist.ClassifyDiffContent(&rawCopy)
			slot := &a.slots[i]
			a.totalAdded += rawCopy.Entry.Added - slot.entry.Added
			a.totalDeleted += rawCopy.Entry.Deleted - slot.entry.Deleted
			slot.rawDiff = &rawCopy
			slot.entry = rawCopy.Entry
			if autoCol && (slot.entry.Generated || slot.entry.Vendored) && !slot.collapsed {
				slot.collapsed = true
				slot.autoCollapsed = true
			}
			if i < len(totalLines) && totalLines[i] > 0 {
				slot.totalLines = totalLines[i]
			}
			slot.loading = false
			a.applySlotFilters(slot)
			a.loadedCount++
		}
	}
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	for i := range a.slots {
		if a.slots[i].rawDiff != nil && hasSingleLineMiddleGap(a.slots[i].rawDiff) {
			a.fuseSlotSingleLineMiddleGaps(&a.slots[i])
			a.applySlotFilters(&a.slots[i])
		}
	}
	prevHash := a.commitHash
	m := meta
	a.commitMeta = &m
	a.commitHash = meta.Hash
	a.commitShort = meta.Short
	a.switchCommitAgentScope(prevHash, meta.Hash)
	a.scrollY = 0
	a.scrollX = 0
	a.selectedHunk = 0
	a.activeBlameSlot = nil
	a.filterDirty = true
	a.sidebarRowsDirty = true
	a.lastJumpKey = 0
	a.lastJumpTime = time.Time{}
	a.clearSelection()
	a.stopMomentum()
	a.layout.offsets = nil
	a.layout.smart = a.opts.Mode == changeset.ModeSmart
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
	if a.commitRestore.active {
		rest := a.commitRestore
		a.commitRestore = commitViewAnchor{}
		a.commitHdrScroll = rest.hdrScroll
		a.scrollX = rest.scrollX
		a.sidebarCursor = rest.sidebarCursor
		a.sidebarScroll = rest.sidebarScroll
		if rest.filePath != "" {
			if idx, ok := a.pathIndex[rest.filePath]; ok {
				a.scrollY = max(0, a.streamCommitHeaderHeight()+a.layout.offsets[idx]+rest.localOffset)
				if a.slots[idx].diff == nil || !a.slots[idx].diff.Loaded {
					a.pendingDiffAnchor = diffScrollAnchor{
						active:      true,
						gen:         a.generation,
						filePath:    rest.filePath,
						localOffset: rest.localOffset,
					}
				}
			} else {
				a.scrollY = rest.scrollY
			}
		} else {
			a.scrollY = rest.scrollY
		}
		a.clampScroll(a.bodyH())
	}
	if strings.TrimSpace(a.searchQuery) != "" && a.runCtx != nil {
		a.triggerLiveFind(a.runCtx, a.searchQuery, false)
	}
	a.statusMsg = "S-Tab diff mode"
}

func (a *App) toggleCommitsSidebar() {
	a.setCommitsSidebar(!a.showCommitsSidebar, true)
}

func (a *App) setCommitsSidebar(enable, persist bool) {
	a.setCommitsSidebarWithAnchor(enable, persist, "")
}

func (a *App) setCommitsSidebarWithAnchor(enable, persist bool, anchorHash string) {
	if a.showCommitsSidebar == enable {
		return
	}
	a.showCommitsSidebar = enable
	if persist {
		a.opts.CommitsMode = enable
		a.savePref(func(p *config.Preferences) { p.CommitsMode = ptrBool(enable) })
	}
	if a.showCommitsSidebar {
		if a.savedReview == nil {
			a.savedReview = a.captureReviewState()
		}
		a.mu.Lock()
		a.opts.Pathspecs = nil
		a.mu.Unlock()
		a.showSidebar = true
		a.focusSidebar = true
		a.commitCache = nil
		a.commitCacheOrder = nil
		a.commitRestore = commitViewAnchor{}
		a.pendingDiffAnchor = diffScrollAnchor{}
		if anchorHash == "" {
			a.unreadCommits = nil
		}
		a.commitHash = ""
		a.commitsCursor = 0
		a.commitsScroll = 0
		a.commitsManualScroll = false
		a.cancelCommitResolve()
		a.commitFilterDirty = true
		a.commitResolving = false
		a.commitResolveQuery = ""
		a.commitsFetchLimit = commitListLimit
		a.statusMsg = "commits mode (↑/↓ browse, S-Tab for diff mode)"
		if anchorHash != "" {
			a.loadRecentCommitsOpts(anchorHash, false, a.effectiveCommitLimit())
		} else if len(a.commits) > 0 {
			a.selectCommit(0)
			a.loadRecentCommits()
		} else if strings.TrimSpace(a.sidebarFilter) == "" {
			a.loadRecentCommitsWithHeadPrefetch()
		} else {
			a.loadRecentCommits()
		}
	} else {
		a.commitPromptFocused = false
		a.mu.Lock()
		a.marqueeStop = true
		a.mu.Unlock()
		if a.commitHash != "" && (a.savedReview == nil || a.commitHash != a.savedReview.commitHash) {
			a.cacheCurrentCommit(a.commitHash)
		}
		a.focusSidebar = false
		if a.savedReview != nil {
			wasDirty := a.savedReview.dirty || (a.savedReview.loadedCount == 0 && len(a.savedReview.slots) == 0 && a.savedReview.source == changeset.SourceWorkingTree)
			a.restoreReviewState(a.savedReview)
			a.savedReview = nil
			a.statusMsg = "diff mode · " + a.opts.Label
			if wasDirty && a.runCtx != nil {
				a.onWatchEvent(a.runCtx, watch.Event{FullRefresh: true})
			}
		} else {
			a.statusMsg = "diff mode"
		}
	}
}

func (a *App) effectiveCommitLimit() int {
	lim := a.commitsFetchLimit
	if lim < commitListLimit {
		lim = commitListLimit
	}
	if n := len(a.commits); n > lim {
		lim = n
	}
	return lim
}

func (a *App) loadRecentCommits() {
	a.loadRecentCommitsOpts("", false, a.effectiveCommitLimit())
}

// loadRecentCommitsWithHeadPrefetch runs git log and HEAD's single-pass diff
// load concurrently so switching Diff -> Commits overlaps both git calls.
func (a *App) loadRecentCommitsWithHeadPrefetch() {
	if a.opts.RepoDir == "" || a.runCtx == nil || a.screen == nil {
		return
	}
	limit := a.effectiveCommitLimit()
	a.commitsFetchLimit = limit
	a.commitsLoading = true
	a.commitsListSeq++
	listSeq := a.commitsListSeq

	a.mu.Lock()
	if prev := a.commitLoadCancel; prev != nil {
		prev()
	}
	diffCtx, diffCancel := context.WithCancel(a.runCtx)
	a.commitLoadCancel = diffCancel
	a.commitLoadSeq++
	diffSeq := a.commitLoadSeq
	a.commitPrefetchSeq = diffSeq
	headOpts := a.opts
	optSig := a.commitOptionsSig()
	a.mu.Unlock()

	headOpts.Source = changeset.SourceShow
	headOpts.Target = "HEAD"
	headOpts.Pathspecs = nil
	repo := a.opts.RepoDir
	ctx := a.runCtx
	screen := a.screen

	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer diffCancel()

		type listRes struct {
			list    []git.CommitMeta
			missing []string
			err     error
		}
		listCh := make(chan listRes, 1)
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			list, missing, err := git.LoadRecentCommitsFast(ctx, repo, limit)
			listCh <- listRes{list: list, missing: missing, err: err}
			if ctx.Err() != nil {
				return
			}
			_ = screen.PostEvent(&commitsLoadedEvent{
				when:    time.Now(),
				seq:     listSeq,
				commits: list,
				err:     err,
			})
			if err == nil && len(missing) > 0 {
				a.streamMissingCommitStats(ctx, screen, repo, listSeq, missing)
			}
		}()

		entries, diffs, deferred, diffErr := git.LoadCommitFastFirst(diffCtx, headOpts, commitPreloadFiles)
		lr := <-listCh
		if diffCtx.Err() != nil || ctx.Err() != nil || lr.err != nil || len(lr.list) == 0 {
			return
		}
		meta := lr.list[0]
		headOpts.Target = meta.Hash
		headOpts.Label = meta.Short + " " + meta.Subject
		_ = screen.PostEvent(&commitDiffLoadedEvent{
			when:    time.Now(),
			seq:     diffSeq,
			optSig:  optSig,
			meta:    meta,
			entries: entries,
			diffs:   diffs,
			err:     diffErr,
		})
		if diffErr == nil && deferred != nil && len(deferred.Indices) > 0 && diffCtx.Err() == nil {
			defDiffs := git.LoadDeferredCommitDiffs(diffCtx, headOpts, entries, deferred, false)
			if diffCtx.Err() == nil {
				_ = screen.PostEvent(&commitDeferredDiffsEvent{
					when:    time.Now(),
					seq:     diffSeq,
					hash:    meta.Hash,
					indices: deferred.Indices,
					diffs:   defDiffs,
				})
			}
		}
		if diffErr == nil && len(diffs) > 0 && diffCtx.Err() == nil {
			postCommitLineCounts(diffCtx, headOpts, screen, diffSeq, meta.Hash, diffs)
		}
	}()
}

func (a *App) loadRecentCommitsOpts(anchorHash string, keepScroll bool, limit int) {
	if a.opts.RepoDir == "" || a.runCtx == nil || a.screen == nil {
		return
	}
	if limit < commitListLimit {
		limit = commitListLimit
	}
	a.commitsFetchLimit = limit
	a.commitsLoading = true
	a.commitsListSeq++
	seq := a.commitsListSeq
	repo := a.opts.RepoDir
	ctx := a.runCtx
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		list, missing, err := git.LoadRecentCommitsFast(ctx, repo, limit)
		if ctx.Err() != nil {
			return
		}
		_ = screen.PostEvent(&commitsLoadedEvent{
			when:       time.Now(),
			seq:        seq,
			anchorHash: anchorHash,
			keepScroll: keepScroll,
			commits:    list,
			err:        err,
		})
		if err == nil && len(missing) > 0 {
			a.streamMissingCommitStats(ctx, screen, repo, seq, missing)
		}
	}()
}

func (a *App) maybeLoadMoreCommits() {
	if a.commitsLoading || len(a.commits) == 0 {
		return
	}
	lim := a.effectiveCommitLimit()
	if len(a.commits) < lim || lim >= 50000 {
		return
	}
	anchor := ""
	if a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) {
		anchor = a.commits[a.commitsCursor].Hash
	}
	a.loadRecentCommitsOpts(anchor, true, lim+commitListLimit)
}

func (a *App) selectCommit(idx int) {
	a.selectCommitWithDelay(idx, 0)
}

func (a *App) selectCommitWithDelay(idx int, delay time.Duration) {
	if idx < 0 || idx >= len(a.commits) {
		return
	}
	meta := a.commits[idx]
	// Cache the commit we're leaving so switching back is instant (skipped during reload restore).
	if !a.commitRestore.active && a.commitHash != "" && a.commitHash != meta.Hash && a.showCommitsSidebar {
		a.cacheCurrentCommit(a.commitHash)
	}
	a.commitsCursor = idx
	if !a.commitRestore.active {
		a.commitsManualScroll = false
		if len(a.unreadCommits) > 0 {
			delete(a.unreadCommits, meta.Hash)
		}
	}
	if a.commitCache != nil {
		if cached, ok := a.commitCache[meta.Hash]; ok && cached.optSig == a.commitOptionsSig() {
			a.applyCachedCommit(meta, cached)
			return
		}
	}
	if a.opts.RepoDir == "" || a.runCtx == nil || a.screen == nil {
		return
	}
	a.statusMsg = "loading commit " + meta.Short + "…"
	a.mu.Lock()
	if prev := a.commitLoadCancel; prev != nil {
		prev()
	}
	ctx, cancel := context.WithCancel(a.runCtx)
	a.commitLoadCancel = cancel
	a.commitLoadSeq++
	seq := a.commitLoadSeq
	a.commitPrefetchSeq = 0
	opts := a.opts
	optSig := a.commitOptionsSig()
	a.mu.Unlock()

	opts.Source = changeset.SourceShow
	opts.Target = meta.Hash
	opts.Label = meta.Short + " " + meta.Subject
	opts.Pathspecs = nil
	screen := a.screen
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer cancel()
		if delay > 0 {
			t := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
		entries, diffs, deferred, err := git.LoadCommitFastFirst(ctx, opts, commitPreloadFiles)
		if ctx.Err() != nil {
			return
		}
		// Post the diff immediately so the UI renders without blocking on oversized blobs or line counts.
		_ = screen.PostEvent(&commitDiffLoadedEvent{
			when:    time.Now(),
			seq:     seq,
			optSig:  optSig,
			meta:    meta,
			entries: entries,
			diffs:   diffs,
			err:     err,
		})
		if err == nil && deferred != nil && len(deferred.Indices) > 0 && ctx.Err() == nil {
			defDiffs := git.LoadDeferredCommitDiffs(ctx, opts, entries, deferred, false)
			if ctx.Err() == nil {
				_ = screen.PostEvent(&commitDeferredDiffsEvent{
					when:    time.Now(),
					seq:     seq,
					hash:    meta.Hash,
					indices: deferred.Indices,
					diffs:   defDiffs,
				})
			}
		}
		if err != nil || len(diffs) == 0 || ctx.Err() != nil {
			return
		}
		postCommitLineCounts(ctx, opts, screen, seq, meta.Hash, diffs)
	}()
}

func postCommitLineCounts(ctx context.Context, opts changeset.Options, screen tcell.Screen, seq uint64, hash string, diffs []changeset.FileDiff) {
	totalLines := make([]int, len(diffs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	hasAny := false
	var mu sync.Mutex
	for k, fd := range diffs {
		if fd.Binary || fd.Skipped || len(fd.Hunks) == 0 || fd.Entry.Status == changeset.StatusDeleted {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(idx int, relPath string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if n := countNewFileLinesForOpts(ctx, opts, relPath); n > 0 {
				mu.Lock()
				totalLines[idx] = n
				hasAny = true
				mu.Unlock()
			}
		}(k, fd.Entry.Path)
	}
	wg.Wait()
	if hasAny && ctx.Err() == nil {
		_ = screen.PostEvent(&commitLineCountsLoadedEvent{
			when:       time.Now(),
			seq:        seq,
			hash:       hash,
			totalLines: totalLines,
		})
	}
}

func (a *App) commitsCardViewportH() int {
	remH := a.sidebarPanelH()
	remH-- // "○─ Commits" header row
	if remH >= 2 {
		remH-- // blank spacer row
	}
	return max(1, remH)
}

func (a *App) scrollCommitsBy(delta int) {
	vis := a.filteredCommitIndices()
	if len(vis) == 0 {
		return
	}
	a.commitsManualScroll = true
	a.commitsScroll += delta
	remH := a.commitsCardViewportH()
	maxCards := max(1, remH/commitCardHeight)
	maxScroll := a.commitsMaxScroll(vis, remH)
	if a.commitsScroll > maxScroll {
		a.commitsScroll = maxScroll
	}
	if a.commitsScroll < 0 {
		a.commitsScroll = 0
	}
	if strings.TrimSpace(a.sidebarFilter) == "" && a.commitsScroll+maxCards >= len(a.commits)-15 {
		a.maybeLoadMoreCommits()
	}
}

func (a *App) moveCommitsCursor(delta int) {
	vis := a.filteredCommitIndices()
	if len(vis) == 0 {
		return
	}
	a.commitRestore = commitViewAnchor{}
	a.pendingDiffAnchor = diffScrollAnchor{}
	a.commitsManualScroll = false
	pos := slices.Index(vis, a.commitsCursor)
	if pos < 0 {
		pos = 0
	} else {
		pos += delta
	}
	if pos < 0 {
		pos = 0
	}
	if pos >= len(vis) {
		pos = len(vis) - 1
	}
	a.commitsCursor = vis[pos]
	if pos < a.commitsScroll {
		a.commitsScroll = pos
	}
	if strings.TrimSpace(a.sidebarFilter) == "" && a.commitsCursor >= len(a.commits)-15 {
		a.maybeLoadMoreCommits()
	}
}

func wordWrapLines(s string, maxW, maxLines int) []string {
	s = strings.TrimSpace(s)
	if s == "" || maxW <= 2 || maxLines <= 0 {
		return nil
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	out := make([]string, 0, maxLines)
	cur := words[0]
	for i := 1; i < len(words); i++ {
		w := words[i]
		if textDisplayWidth(cur)+1+textDisplayWidth(w) <= maxW {
			cur += " " + w
			continue
		}
		if len(out)+1 >= maxLines {
			// Final line: append remaining words indicator cleanly with ellipsis.
			out = append(out, ellipsizeRight(cur, maxW))
			return out
		}
		out = append(out, ellipsizeRight(cur, maxW))
		cur = w
	}
	out = append(out, ellipsizeRight(cur, maxW))
	return out
}

func ellipsizeRight(s string, maxW int) string {
	if maxW <= 1 {
		return ""
	}
	if textDisplayWidth(s) <= maxW {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	w := 0
	for i := 0; i < len(s); {
		var sz, rw int
		if s[i] < utf8.RuneSelf {
			sz = 1
			rw = 1
		} else {
			_, sz = utf8.DecodeRuneInString(s[i:])
			rw = uniseg.StringWidth(s[i : i+sz])
			if rw < 1 {
				rw = 1
			}
		}
		if w+rw > maxW-1 {
			break
		}
		b.WriteString(s[i : i+sz])
		w += rw
		i += sz
	}
	b.WriteString("…")
	return b.String()
}

func formatCommitDayHeader(day string, count int, unread int, now time.Time) string {
	label := day
	if day != "" {
		today := now.Local().Format("Jan 2, 2006")
		yesterday := now.Local().AddDate(0, 0, -1).Format("Jan 2, 2006")
		switch day {
		case today:
			label = "today"
		case yesterday:
			label = "yesterday"
		default:
			if t, err := time.Parse("Jan 2, 2006", day); err == nil && t.Year() == now.Local().Year() {
				label = t.Format("Jan 2")
			}
		}
	}
	if unread > 0 {
		if label == "today" || label == "yesterday" {
			return fmt.Sprintf("Commits (%d) %s · %d new", count, label, unread)
		}
		return fmt.Sprintf("%d new · %s (%d)", unread, label, count)
	}
	if label == "today" || label == "yesterday" {
		return fmt.Sprintf("Commits (%d) %s", count, label)
	}
	return fmt.Sprintf("Commits (%d) on %s", count, label)
}

func formatCompactCount(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1000000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	default:
		t := (n + 50000) / 100000
		if t%10 == 0 {
			return fmt.Sprintf("%dm", t/10)
		}
		return fmt.Sprintf("%d.%dm", t/10, t%10)
	}
}

func drawCommitCardStats(screen tcell.Screen, rightX, y, added, deleted int, base tcell.Style, th Theme, showNumbers, showBar bool) int {
	addSt := base.Foreground(th.AddFG)
	delSt := base.Foreground(th.DelFG)
	mutSt := base.Foreground(th.Muted)
	x := rightX
	if showBar {
		addBlocks, delBlocks := statBlocks5(added, deleted)
		x -= 5
		bx := x
		for i := 0; i < addBlocks; i++ {
			screen.Put(bx, y, "■", addSt)
			bx++
		}
		for i := 0; i < delBlocks; i++ {
			screen.Put(bx, y, "■", delSt)
			bx++
		}
		for i := addBlocks + delBlocks; i < 5; i++ {
			screen.Put(bx, y, "□", mutSt)
			bx++
		}
	}
	if !showNumbers {
		return x
	}
	if deleted > 0 {
		s := "-" + formatCompactCount(deleted)
		if showBar {
			x -= len(s) + 1
		} else {
			x -= len(s)
		}
		drawText(screen, x, y, rightX, s, delSt)
		if !showBar && added > 0 {
			x--
		}
	}
	if added > 0 {
		s := "+" + formatCompactCount(added)
		if showBar {
			x -= len(s) + 1
		} else {
			x -= len(s)
		}
		drawText(screen, x, y, rightX, s, addSt)
	}
	return x
}

var lazygitAuthorPalette = [8]tcell.Color{
	tcell.NewRGBColor(0x58, 0xa6, 0xff), // blue
	tcell.NewRGBColor(0x3f, 0xb9, 0x50), // green
	tcell.NewRGBColor(0xd2, 0x99, 0x22), // amber
	tcell.NewRGBColor(0xbc, 0x8c, 0xff), // purple
	tcell.NewRGBColor(0x39, 0xc5, 0xcf), // cyan
	tcell.NewRGBColor(0xf7, 0x78, 0xba), // pink
	tcell.NewRGBColor(0xff, 0xa6, 0x57), // orange
	tcell.NewRGBColor(0x79, 0xc0, 0xff), // sky
}

// authorColor returns a deterministic lazygit-style color hashed from the
// commit author's email (falling back to name) so each contributor stands out.
func authorColor(c git.CommitMeta) tcell.Color {
	key := strings.ToLower(strings.TrimSpace(c.Email))
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(c.Author))
	}
	if key == "" {
		return tcell.ColorDefault
	}
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return lazygitAuthorPalette[h%uint32(len(lazygitAuthorPalette))]
}

// authorInitials compacts an author name into 1-2 uppercase initials (e.g.
// "Mathias Bogaert" -> "MB", "Alice" -> "AL", "Alice & Claude" -> "AC").
func authorInitials(name string) string {
	var parts []string
	for _, tok := range strings.Fields(name) {
		if tok == "&" || tok == "+" || tok == "and" {
			continue
		}
		parts = append(parts, tok)
	}
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 1 {
		r := []rune(parts[0])
		if len(r) == 1 {
			return strings.ToUpper(string(r[0]))
		}
		return strings.ToUpper(string(r[:2]))
	}
	first := []rune(parts[0])
	last := []rune(parts[len(parts)-1])
	return strings.ToUpper(string([]rune{first[0], last[0]}))
}

func formatCommitCardAge(age string) string {
	if age == "" || age == "Now" || strings.HasSuffix(age, " ago") {
		return age
	}
	return age + " ago"
}

func (a *App) commitsMaxScroll(vis []int, remH int) int {
	if len(vis) == 0 {
		return 0
	}
	maxScroll := len(vis) - 1
	pDay := a.commits[vis[len(vis)-1]].Day
	used := commitCardHeight
	for p := len(vis) - 2; p >= 0; p-- {
		mc := a.commits[vis[p]]
		add := commitCardHeight
		if mc.Day != "" && mc.Day != pDay {
			add += 2
		}
		if mc.LocalOnly && !a.commits[vis[p+1]].LocalOnly {
			add += 2
		}
		if used+add > remH {
			break
		}
		used += add
		maxScroll = p
		pDay = mc.Day
	}
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func (a *App) drawCommitsSidebar(x, y, w, h int) {
	bg := a.sidebarSurface(a.theme.SidebarBG)
	baseSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.FG)
	a.commitHits = a.commitHits[:0]
	if w < 12 || h < 3 {
		for r := 0; r < h; r++ {
			fillRow(a.screen, x, y+r, w, baseSt)
		}
		return
	}
	leftPad := x + 2
	rightX := x + w - 2 // clean right margin matching GitHub card padding
	innerW := rightX - leftPad
	if innerW < 8 {
		innerW = 8
	}

	ry := y
	remH := h
	sepSt := baseSt.Foreground(a.theme.Border)

	// Top panel header styled after GitHub's commits timeline header.
	vis := a.filteredCommitIndices()
	filtered := strings.TrimSpace(a.sidebarFilter) != ""
	hdrSt := baseSt.Foreground(a.theme.Muted)
	fillRow(a.screen, x, ry, w, hdrSt)
	unreadCount := 0
	if len(a.unreadCommits) > 0 {
		for _, c := range a.commits {
			if a.unreadCommits[c.Hash] {
				unreadCount++
			}
		}
	}
	dayCounts := a.commitDayCounts
	remoteCount := a.commitRemoteCount
	if dayCounts == nil {
		dayCounts = make(map[string]int, 8)
		remoteCount = 0
		for _, idx := range vis {
			if d := a.commits[idx].Day; d != "" {
				dayCounts[d]++
			}
			if !a.commits[idx].LocalOnly {
				remoteCount++
			}
		}
	}
	now := a.currentNow()
	hdrText := fmt.Sprintf("Commits (%d)", len(a.commits))
	if filtered {
		hdrText = fmt.Sprintf("Commits (%d/%d)", len(vis), len(a.commits))
		if unreadCount > 0 {
			hdrText += fmt.Sprintf(" · %d new", unreadCount)
		}
	} else if len(vis) > 0 && a.commits[vis[0]].Day != "" {
		d := a.commits[vis[0]].Day
		hdrText = formatCommitDayHeader(d, dayCounts[d], unreadCount, now)
	} else if unreadCount > 0 {
		hdrText += fmt.Sprintf(" · %d new", unreadCount)
	}
	hx := drawText(a.screen, x+1, ry, rightX, "○─ ", hdrSt.Foreground(a.theme.Muted))
	drawTextEllipRight(a.screen, hx, ry, rightX, hdrText, hdrSt.Foreground(a.theme.FG))
	ry++
	remH--
	if remH >= 2 {
		fillRow(a.screen, x, ry, w, baseSt)
		ry++
		remH--
	}

	fillRest := func() {
		for remH > 0 {
			fillRow(a.screen, x, ry, w, baseSt)
			ry++
			remH--
		}
	}

	if (a.commitsLoading && len(a.commits) == 0) || (a.commitResolving && len(vis) == 0) {
		msg := "loading commits…"
		if a.commitResolving {
			msg = "resolving commit…"
		}
		msgY := ry
		fillRest()
		drawText(a.screen, leftPad, msgY, rightX, msg, baseSt.Foreground(a.theme.Muted))
		return
	}
	if len(vis) == 0 {
		msg := "no commits"
		if filtered {
			msg = "no matching commits"
		}
		msgY := ry
		fillRest()
		drawText(a.screen, leftPad, msgY, rightX, msg, baseSt.Foreground(a.theme.Muted))
		return
	}

	// Keep cursor visible using GitHub-like 5-row commit cards:
	//   0-2: bold full subject word-wrapped
	//   3:   "<Author> · <age>" (+ right-aligned short hash)
	//   4:   subtle hairline divider
	maxScroll := a.commitsMaxScroll(vis, remH)
	maxCards := max(1, remH/commitCardHeight)
	curPos := slices.Index(vis, a.commitsCursor)
	if curPos < 0 {
		curPos = 0
	}
	if !a.commitsManualScroll {
		if curPos < a.commitsScroll {
			a.commitsScroll = curPos
		}
		// Measure actual rendered height from commitsScroll through curPos, including
		// 2-row Remote dividers and day-group headers, so keyboard navigation never
		// lets the selected card scroll off the bottom of the viewport.
		spanRows := func(start int) int {
			if start > curPos {
				return 0
			}
			pDay := a.commits[vis[start]].Day
			pLocal := a.commits[vis[start]].LocalOnly
			rows := 0
			for p := start; p <= curPos; p++ {
				mc := a.commits[vis[p]]
				if pLocal && !mc.LocalOnly {
					rows += 2
				}
				pLocal = mc.LocalOnly
				if mc.Day != "" && mc.Day != pDay {
					rows += 2
					pDay = mc.Day
				}
				rows += commitCardHeight
			}
			return rows
		}
		for a.commitsScroll < curPos && spanRows(a.commitsScroll) > remH {
			a.commitsScroll++
		}
	}
	if a.commitsScroll > maxScroll {
		a.commitsScroll = maxScroll
	}
	if a.commitsScroll < 0 {
		a.commitsScroll = 0
	}

	// Use consistent bar visibility, author format & separator style across all visible commit cards:
	//   - Hide the 5-square diffstat bar on ALL visible cards if any card would be crowded by it.
	//   - Prefer full author name with dots, then initials with dots, then initials with spaces.
	showCommitBars := true
	useFullAuthor := true
	useMetaDots := true
	cardNumW := func(c git.CommitMeta) int {
		if c.Added <= 0 && c.Deleted <= 0 {
			return 0
		}
		nw := 0
		if c.Deleted > 0 {
			nw += len(formatCompactCount(c.Deleted)) + 1
		}
		if c.Added > 0 {
			nw += len(formatCompactCount(c.Added)) + 1
		}
		if c.Added > 0 && c.Deleted > 0 {
			nw++
		}
		return nw
	}
	statRightX := x + w - 1
	const metaSepW = 3 // display width of " · "
	metaExtraW := func(c git.CommitMeta, age string) int {
		ew := 0
		if age != "" {
			ew += metaSepW + len(age)
		}
		if c.IsMerge() {
			ew += metaSepW + 5 // "merge"
		}
		if c.LocalOnly {
			ew += metaSepW + 1 // "↑" is 1 column
		}
		// Never include transient unreadCommits (" · new") here: arriving or clicking
		// a new commit must not collapse/expand author names or diffstat bars across cards.
		return ew
	}
	for pos := a.commitsScroll; pos < len(vis) && pos < a.commitsScroll+maxCards+2; pos++ {
		c := a.commits[vis[pos]]
		if c.Added <= 0 && c.Deleted <= 0 {
			continue
		}
		nw := cardNumW(c)
		age := formatCommitCardAge(formatCommitAgeAt(c, now))
		fullName := commitAuthorLabel(c)
		minMetaW := textDisplayWidth(authorInitials(fullName)) + metaExtraW(c, age)
		if statRightX-leftPad < nw+6+minMetaW+1 {
			showCommitBars = false
			break
		}
	}
	for pos := a.commitsScroll; pos < len(vis) && pos < a.commitsScroll+maxCards+2; pos++ {
		c := a.commits[vis[pos]]
		statW := 0
		if c.Added > 0 || c.Deleted > 0 {
			nw := cardNumW(c)
			fullSW := nw
			if showCommitBars {
				fullSW += 6
			}
			if statRightX-leftPad >= fullSW+10 {
				statW = fullSW
			} else if showCommitBars && statRightX-leftPad >= 12 {
				statW = 6
			} else {
				statW = nw
			}
		}
		avail := statRightX - leftPad - statW - 1
		age := formatCommitCardAge(formatCommitAgeAt(c, now))
		shortAge := strings.TrimSuffix(age, " ago")
		ew := metaExtraW(c, shortAge)
		fullName := commitAuthorLabel(c)
		if textDisplayWidth(fullName)+ew > avail {
			useFullAuthor = false
		}
		if shortAge != "" && textDisplayWidth(authorInitials(fullName))+ew > avail {
			useMetaDots = false
		}
	}

	prevDay := a.commits[vis[0]].Day
	prevLocalOnly := a.commits[vis[0]].LocalOnly
	if a.commitsScroll > 0 {
		prevDay = a.commits[vis[a.commitsScroll]].Day
		prevLocalOnly = a.commits[vis[a.commitsScroll]].LocalOnly
		if !filtered && prevDay != "" {
			// Update top header to show the day of the first visible commit.
			fillRow(a.screen, x, y, w, hdrSt)
			hx = drawText(a.screen, x+1, y, rightX, "○─ ", hdrSt.Foreground(a.theme.Muted))
			dayHdr := formatCommitDayHeader(prevDay, dayCounts[prevDay], unreadCount, now)
			drawTextEllipRight(a.screen, hx, y, rightX, dayHdr, hdrSt.Foreground(a.theme.FG))
		}
	}

	for pos := a.commitsScroll; pos < len(vis) && remH >= 2; pos++ {
		i := vis[pos]
		c := a.commits[i]
		// Header separating local-only unpushed commits above from pushed remote commits below.
		if prevLocalOnly && !c.LocalOnly && remH >= 4 {
			fillRow(a.screen, x, ry, w, hdrSt)
			gx := drawText(a.screen, x+1, ry, rightX, "○─ ", hdrSt.Foreground(a.theme.AddFG))
			drawTextEllipRight(a.screen, gx, ry, rightX, fmt.Sprintf("Remote (%d)", remoteCount), hdrSt.Foreground(a.theme.FG))
			ry++
			remH--
			fillRow(a.screen, x, ry, w, baseSt)
			ry++
			remH--
		}
		prevLocalOnly = c.LocalOnly
		// Inline date group separator when crossing midnight into an earlier day.
		if c.Day != "" && c.Day != prevDay && remH >= 4 {
			fillRow(a.screen, x, ry, w, hdrSt)
			gx := drawText(a.screen, x+1, ry, rightX, "○─ ", hdrSt.Foreground(a.theme.Muted))
			drawTextEllipRight(a.screen, gx, ry, rightX, formatCommitDayHeader(c.Day, dayCounts[c.Day], 0, now), hdrSt.Foreground(a.theme.FG))
			ry++
			remH--
			fillRow(a.screen, x, ry, w, baseSt)
			ry++
			remH--
			prevDay = c.Day
		}

		selLo, selHi := a.selectedCommitRange()
		isSel := i >= selLo && i <= selHi
		isSelFocused := isSel && a.focusSidebar && !a.commitPromptFocused
		cursorMatchesActive := a.commitMeta != nil && a.commitsCursor >= 0 && a.commitsCursor < len(a.commits) && a.commits[a.commitsCursor].Hash == a.commitMeta.Hash
		isActive := cursorMatchesActive && a.commitMeta.Hash == c.Hash
		isUnread := a.unreadCommits[c.Hash]
		st := baseSt
		subjFG := a.theme.FG
		metaFG := a.theme.Muted
		if isSelFocused {
			st = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
			subjFG = a.theme.HeaderFG
			metaFG = a.theme.FG
		} else if isSel || isActive {
			st = tcell.StyleDefault.Background(a.theme.SidebarAct).Foreground(a.theme.FG)
			metaFG = a.theme.FooterFG
		} else if isUnread {
			metaFG = a.theme.FG
		}
		startY := ry
		rowsDrawn := 0

		// Word-wrap only the commit title across up to 3 rows inside a uniform 5-line card
		// (3 title rows + 1 meta row + 1 hairline divider).
		cc := a.cachedCardFor(c, innerW)
		wrapped := cc.wrapped
		const contentRows = 3
		for li := 0; li < contentRows && remH > 0; li++ {
			fillRow(a.screen, x, ry, w, st)
			if isActive || isSel {
				barFG := a.theme.Accent
				if isSelFocused {
					barFG = a.theme.HeaderFG
				}
				a.screen.SetContent(x, ry, '▎', nil, st.Foreground(barFG).Bold(true))
			} else if isUnread && li == 0 {
				a.screen.SetContent(x, ry, '●', nil, st.Foreground(a.theme.Accent).Bold(true))
			}
			if li < len(wrapped) {
				line := wrapped[li]
				if li == 0 && !isSelFocused {
					if pfx, _, ok := splitConventionalSubject(c.Subject); ok {
						if strings.HasPrefix(line, pfx) {
							px := drawText(a.screen, leftPad, ry, rightX, pfx, st.Foreground(a.theme.Accent).Bold(true))
							drawText(a.screen, px, ry, rightX, line[len(pfx):], st.Foreground(subjFG).Bold(true))
						} else if trimmed := strings.TrimSuffix(line, "…"); trimmed != line && strings.HasPrefix(pfx, trimmed) {
							drawText(a.screen, leftPad, ry, rightX, line, st.Foreground(a.theme.Accent).Bold(true))
						} else {
							drawText(a.screen, leftPad, ry, rightX, line, st.Foreground(subjFG).Bold(true))
						}
					} else {
						drawText(a.screen, leftPad, ry, rightX, line, st.Foreground(subjFG).Bold(true))
					}
				} else {
					drawText(a.screen, leftPad, ry, rightX, line, st.Foreground(subjFG).Bold(true))
				}
			}
			ry++
			remH--
			rowsDrawn++
		}

		// Meta line: colored author dot + "<Author> committed <age>" (+ right-aligned short hash).
		if remH > 0 {
			fillRow(a.screen, x, ry, w, st)
			if isActive || isSel {
				barFG := a.theme.Accent
				if isSelFocused {
					barFG = a.theme.HeaderFG
				}
				a.screen.SetContent(x, ry, '▎', nil, st.Foreground(barFG).Bold(true))
			}
			// Meta line: "<Author> · <age>" on the left, compact diffstat bar on the right (no git ID).
			mx := leftPad
			metaLimit := rightX
			if c.Added > 0 || c.Deleted > 0 {
				nw := cardNumW(c)
				fullW := nw
				if showCommitBars {
					fullW += 6
				}
				if statRightX-mx >= fullW+10 {
					metaLimit = drawCommitCardStats(a.screen, statRightX, ry, c.Added, c.Deleted, st, a.theme, true, showCommitBars) - 1
				} else if showCommitBars && statRightX-mx >= 12 {
					metaLimit = drawCommitCardStats(a.screen, statRightX, ry, c.Added, c.Deleted, st, a.theme, false, true) - 1
				} else if statRightX-mx >= nw+4 {
					metaLimit = drawCommitCardStats(a.screen, statRightX, ry, c.Added, c.Deleted, st, a.theme, true, false) - 1
				}
			}
			age := formatCommitCardAge(formatCommitAgeAt(c, a.currentNow()))
			authorLabel := authorInitials(cc.authorLabel)
			if useFullAuthor {
				authorLabel = cc.authorLabel
			}
			authorSt := st.Foreground(metaFG)
			if !isSel {
				if ac := authorColor(c); ac != tcell.ColorDefault {
					authorSt = st.Foreground(ac)
				}
			}
			sep := " · "
			sepW := 3
			if !useMetaDots {
				sep = " "
				sepW = 1
			}
			isMerge := c.IsMerge()
			authorW := textDisplayWidth(authorLabel)
			baseTagsW := 0
			if isMerge {
				baseTagsW += sepW + 5 // "merge"
			}
			if c.LocalOnly {
				baseTagsW += sepW + 1 // "↑"
			}
			unreadW := sepW + 3 // "new"
			availW := metaLimit - mx
			fullW := authorW + baseTagsW
			if age != "" {
				fullW += sepW + len(age)
			}
			drawTags := func(ax int, showUnreadBadge bool) {
				if isMerge {
					ax = drawText(a.screen, ax, ry, metaLimit, sep, st.Foreground(metaFG))
					ax = drawText(a.screen, ax, ry, metaLimit, "merge", st.Foreground(a.theme.WarnFG))
				}
				if c.LocalOnly {
					ax = drawText(a.screen, ax, ry, metaLimit, sep, st.Foreground(metaFG))
					ax = drawText(a.screen, ax, ry, metaLimit, "↑", st.Foreground(a.theme.ModFG).Bold(true))
				}
				if showUnreadBadge {
					ax = drawText(a.screen, ax, ry, metaLimit, sep, st.Foreground(a.theme.Accent).Bold(true))
					drawText(a.screen, ax, ry, metaLimit, "new", st.Foreground(a.theme.Accent).Bold(true))
				}
			}
			shortAge := strings.TrimSuffix(age, " ago")
			shortFullW := authorW + baseTagsW
			if shortAge != "" {
				shortFullW += sepW + len(shortAge)
			}
			if age != "" && fullW <= availW {
				ax := drawText(a.screen, mx, ry, metaLimit, authorLabel, authorSt)
				ax = drawText(a.screen, ax, ry, metaLimit, sep, st.Foreground(metaFG))
				ax = drawText(a.screen, ax, ry, metaLimit, age, st.Foreground(metaFG))
				drawTags(ax, isUnread && fullW+unreadW <= availW)
			} else if shortAge != "" && shortFullW <= availW {
				ax := drawText(a.screen, mx, ry, metaLimit, authorLabel, authorSt)
				ax = drawText(a.screen, ax, ry, metaLimit, sep, st.Foreground(metaFG))
				ax = drawText(a.screen, ax, ry, metaLimit, shortAge, st.Foreground(metaFG))
				drawTags(ax, isUnread && shortFullW+unreadW <= availW)
			} else if authorW+baseTagsW <= availW {
				ax := drawText(a.screen, mx, ry, metaLimit, authorLabel, authorSt)
				drawTags(ax, isUnread && authorW+baseTagsW+unreadW <= availW)
			} else {
				var mb strings.Builder
				mb.WriteString(authorLabel)
				if isMerge {
					mb.WriteString(sep)
					mb.WriteString("merge")
				}
				if c.LocalOnly {
					mb.WriteString(sep)
					mb.WriteString("↑")
				}
				drawTextEllipRight(a.screen, mx, ry, metaLimit, mb.String(), authorSt)
			}
			ry++
			remH--
			rowsDrawn++
		}

		// Subtle horizontal hairline divider separating cards, running cleanly to the sidebar border.
		if remH > 0 {
			fillRow(a.screen, x, ry, w, baseSt)
			for dx := x; dx < x+w; dx++ {
				a.screen.SetContent(dx, ry, '─', nil, sepSt)
			}
			ry++
			remH--
			rowsDrawn++
		}
		a.commitHits = append(a.commitHits, commitHit{startY: startY, endY: startY + rowsDrawn, idx: i})
	}
	fillRest()
}

func (a *App) commitPromptBarHeight() int {
	if a.height < 12 || (a.opts.Pager && !a.commitPromptFocused) {
		return 0
	}
	return 3
}

func (a *App) cyclePaneFocus() {
	hasSidebar := a.showSidebar || a.showCommitsSidebar
	hasAgent := a.commitPromptBarHeight() > 0
	switch {
	case a.commitPromptFocused:
		a.commitPromptFocused = false
		if hasSidebar {
			if !a.showCommitsSidebar {
				a.syncSidebarToActive()
			}
			a.focusSidebar = true
			if a.showCommitsSidebar {
				a.statusMsg = "focus: commits"
			} else {
				a.statusMsg = "focus: files"
			}
		} else {
			a.focusSidebar = false
			a.statusMsg = "focus: diff"
		}
	case hasSidebar && a.focusSidebar:
		a.focusSidebar = false
		a.statusMsg = "focus: diff"
	default:
		if hasAgent {
			a.focusSidebar = false
			a.commitPromptFocused = true
			a.statusMsg = "focus: agent"
		} else if hasSidebar {
			if !a.showCommitsSidebar {
				a.syncSidebarToActive()
			}
			a.focusSidebar = true
			if a.showCommitsSidebar {
				a.statusMsg = "focus: commits"
			} else {
				a.statusMsg = "focus: files"
			}
		}
	}
}

func (a *App) handleCommitPromptKey(ctx context.Context, ev *tcell.EventKey) bool {
	items := a.promptSlashItems()
	popupOpen := a.hasSelectableSlashItems(items)
	a.ensurePromptCursorClamped()
	switch ev.Key() {
	case tcell.KeyEscape:
		if popupOpen {
			a.promptSlashDismissed = true
			return false
		}
		a.commitPromptFocused = false
		return false
	case tcell.KeyCtrlC:
		a.commitPromptFocused = false
		return false
	case tcell.KeyTab:
		if popupOpen {
			a.clampSlashIdx(items)
			it := items[a.promptSlashIdx]
			a.setPromptBuffer(it.insertText)
			return false
		}
		a.cyclePaneFocus()
		return false
	case tcell.KeyUp:
		if popupOpen {
			a.stepSlashIdx(items, -1)
			return false
		}
		a.stepPromptHistory(-1)
		return false
	case tcell.KeyDown:
		if popupOpen {
			a.stepSlashIdx(items, 1)
			return false
		}
		a.stepPromptHistory(1)
		return false
	case tcell.KeyLeft, tcell.KeyCtrlB:
		if a.promptCursor > 0 {
			a.promptCursor--
		}
		return false
	case tcell.KeyRight, tcell.KeyCtrlF:
		if n := len([]rune(a.commitPromptBuf)); a.promptCursor < n {
			a.promptCursor++
		}
		return false
	case tcell.KeyHome, tcell.KeyCtrlA:
		a.promptCursor = 0
		return false
	case tcell.KeyEnd, tcell.KeyCtrlE:
		a.promptCursor = len([]rune(a.commitPromptBuf))
		return false
	case tcell.KeyCtrlW:
		a.deletePrevWord()
		return false
	case tcell.KeyCtrlK:
		r := []rune(a.commitPromptBuf)
		a.commitPromptBuf = string(r[:a.promptCursor])
		a.promptSlashDismissed = false
		a.promptSlashIdx = 0
		return false
	case tcell.KeyCtrlU:
		r := []rune(a.commitPromptBuf)
		a.commitPromptBuf = string(r[a.promptCursor:])
		a.promptCursor = 0
		a.promptSlashDismissed = false
		a.promptSlashIdx = 0
		return false
	case tcell.KeyDelete, tcell.KeyCtrlD:
		r := []rune(a.commitPromptBuf)
		if a.promptCursor < len(r) {
			a.commitPromptBuf = string(append(r[:a.promptCursor], r[a.promptCursor+1:]...))
			a.promptSlashDismissed = false
			a.promptSlashIdx = 0
		}
		return false
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if a.promptCursor > 0 {
			r := []rune(a.commitPromptBuf)
			a.commitPromptBuf = string(append(r[:a.promptCursor-1], r[a.promptCursor:]...))
			a.promptCursor--
			a.promptSlashDismissed = false
			a.promptSlashIdx = 0
		}
		return false
	case tcell.KeyEnter:
		if popupOpen {
			a.clampSlashIdx(items)
			it := items[a.promptSlashIdx]
			if it.isCmd && it.needsArg {
				a.setPromptBuffer(it.insertText)
				return false
			}
			// Execute exact selected item directly (command or arg).
			if a.executePromptSlashCommand(ctx, it.insertText) {
				return false
			}
		}
		if a.executePromptSlashCommand(ctx, a.commitPromptBuf) {
			return false
		}
		rawMsg := strings.TrimSpace(a.commitPromptBuf)
		if rawMsg != "" {
			a.recordPromptHistory(rawMsg)
		}
		msg := rawMsg
		hasSel := false
		if selCtx := a.selectedCodeContext(); selCtx != "" {
			hasSel = true
			if msg != "" {
				msg += "\n\n" + selCtx
			} else {
				msg = selCtx
			}
		}
		a.commitPromptFocused = false
		a.promptSlashDismissed = false
		a.pendingAgentDocked = true
		kind := sendKindCommit
		if !a.showCommitsSidebar && a.opts.Source != changeset.SourceShow {
			if msg != "" || hasSel {
				kind = sendKindMessage
			} else {
				kind = sendKindPointer
			}
		}
		if ev.Modifiers()&tcell.ModShift != 0 {
			a.openAgentPickerWithMessage(ctx, kind, msg)
		} else {
			a.sendDirectOrPick(ctx, kind, msg)
		}
		return false
	case tcell.KeyRune:
		r := []rune(a.commitPromptBuf)
		ch := ev.Rune()
		out := make([]rune, 0, len(r)+1)
		out = append(out, r[:a.promptCursor]...)
		out = append(out, ch)
		out = append(out, r[a.promptCursor:]...)
		a.commitPromptBuf = string(out)
		a.promptCursor++
		a.promptHistIdx = -1
		a.promptSlashDismissed = false
		a.promptSlashIdx = 0
		return false
	}
	return false
}

var (
	agentHintCacheMu   sync.Mutex
	agentHintCacheAt   time.Time
	agentHintCacheName string
	agentHintCacheMod  string
)

func defaultOmarchyAgentAndModel() (name, model string) {
	agentHintCacheMu.Lock()
	defer agentHintCacheMu.Unlock()
	if !agentHintCacheAt.IsZero() && time.Since(agentHintCacheAt) < 5*time.Second {
		return agentHintCacheName, agentHintCacheMod
	}
	agentHintCacheAt = time.Now()
	cfgHome := os.Getenv("XDG_CONFIG_HOME")
	home, _ := os.UserHomeDir()
	if cfgHome == "" && home != "" {
		cfgHome = filepath.Join(home, ".config")
	}
	if cfgHome != "" {
		if data, err := os.ReadFile(filepath.Join(cfgHome, "omarchy", "defaults", "agent")); err == nil {
			name = strings.TrimSpace(string(data))
		}
	}
	if name == "agy" && home != "" {
		if data, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")); err == nil {
			var s struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(data, &s) == nil {
				model = strings.TrimSpace(s.Model)
			}
		}
	}
	agentHintCacheName = name
	agentHintCacheMod = model
	return name, model
}

// splitModelAndEffort splits display strings like "Gemini Helium (High)" into
// ("Gemini Helium", "high") so the prompt status renders "auto · Gemini Helium · high".
func splitModelAndEffort(raw string) (model, effort string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if lp := strings.LastIndex(s, "("); lp > 0 && strings.HasSuffix(s, ")") {
		inner := strings.ToLower(strings.TrimSpace(s[lp+1 : len(s)-1]))
		switch inner {
		case "none", "low", "medium", "high", "xhigh", "extra", "max":
			if inner == "extra" {
				inner = "xhigh"
			}
			return strings.TrimSpace(s[:lp]), inner
		}
	}
	return s, ""
}

func (a *App) drawCommitPromptBar(w, y int) {
	if w < 12 || y < 0 || y+2 >= a.height {
		return
	}
	_, borderX, diffX, diffW := a.sidebarBounds(w)
	startX := 0
	barW := w
	if diffX > 0 && diffW >= 20 {
		startX = diffX
		barW = diffW
	}
	bg := a.surface(a.theme.BG)
	barBG := a.surface(a.theme.HeaderBG)
	ruleColor := a.theme.Border
	if a.commitPromptFocused {
		ruleColor = a.theme.Accent
	}
	ruleSt := tcell.StyleDefault.Background(bg).Foreground(ruleColor)
	rightX := startX + barW - 1
	innerStartX := startX
	if startX > 0 && borderX >= 0 {
		// Always Accent here: frames the prompt box left edge when focused, and continues
		// the shared Accent vertical splitter cleanly when sidebar or diff owns focus.
		borderSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.Accent)
		topCh := '├'
		if a.commitPromptFocused {
			// Clean top-left corner so no blue stem pokes up into the unfocused gray splitter.
			topCh = '┌'
		}
		a.screen.SetContent(borderX, y, topCh, nil, borderSt)
		a.screen.SetContent(borderX, y+1, '│', nil, borderSt)
		// Clean bottom-left corner so no blue stem dangles down into the footer row.
		a.screen.SetContent(borderX, y+2, '└', nil, borderSt)
	} else {
		innerStartX = startX + 1
		a.screen.SetContent(startX, y, '┌', nil, ruleSt)
		a.screen.SetContent(startX, y+1, '│', nil, ruleSt)
		a.screen.SetContent(startX, y+2, '└', nil, ruleSt)
	}
	for cx := innerStartX; cx < rightX; cx++ {
		a.screen.Put(cx, y, "─", ruleSt)
		a.screen.Put(cx, y+2, "─", ruleSt)
	}
	a.screen.SetContent(rightX, y, '┐', nil, ruleSt)
	a.screen.SetContent(rightX, y+1, '│', nil, ruleSt)
	a.screen.SetContent(rightX, y+2, '┘', nil, ruleSt)
	rowSt := tcell.StyleDefault.Background(barBG).Foreground(a.theme.FG)
	fillRow(a.screen, innerStartX, y+1, rightX-innerStartX, rowSt)
	cx := drawText(a.screen, innerStartX+1, y+1, rightX, "> ", rowSt.Foreground(a.theme.Accent).Bold(true))

	// Right-side AGY status strip: [@ctx ·] <mode(amber)> · <Model> · <effort> [· @agent · sandbox · new]
	agentName, rawModel := defaultOmarchyAgentAndModel()
	if a.promptAGYOpts.Model != "" {
		rawModel = a.promptAGYOpts.Model
	}
	modelName, modelEffort := splitModelAndEffort(rawModel)
	effort := modelEffort
	if a.promptAGYOpts.Effort != "" {
		effort = a.promptAGYOpts.Effort
	}
	mode := a.promptAGYOpts.Mode
	if mode == "" && (agentName == "agy" || rawModel != "") {
		mode = "auto"
	}
	type statusSeg struct {
		text string
		st   tcell.Style
	}
	mutedSt := rowSt.Foreground(a.theme.Muted)
	modeSt := rowSt.Foreground(a.theme.WarnFG)
	buildSegs := func(includeModel, fullLoc bool) ([]statusSeg, int) {
		var segs []statusSeg
		add := func(s string, st tcell.Style) {
			if s == "" {
				return
			}
			if len(segs) > 0 {
				segs = append(segs, statusSeg{text: " · ", st: mutedSt})
			}
			segs = append(segs, statusSeg{text: s, st: st})
		}
		if a.sel.active {
			if loc := a.selectedLocationLabel(); fullLoc && loc != "" && len(loc) <= 28 && barW >= 72 {
				add("@"+loc, mutedSt)
			} else {
				add("@sel", mutedSt)
			}
		} else if fullLoc && a.showCommitsSidebar && a.commitMeta != nil && a.commitMeta.Short != "" && barW >= 80 {
			add("@"+a.commitMeta.Short, mutedSt)
		}
		if mode != "" {
			add(mode, modeSt)
		}
		if includeModel && modelName != "" {
			add(modelName, mutedSt)
		}
		if effort != "" {
			add(effort, mutedSt)
		}
		if a.promptAGYOpts.Agent != "" {
			add("@"+a.promptAGYOpts.Agent, mutedSt)
		}
		if a.promptAGYOpts.Sandbox {
			add("sandbox", mutedSt)
		}
		if a.promptAGYFresh {
			add("new", mutedSt)
		}
		if len(segs) == 0 || (len(segs) == 1 && strings.HasPrefix(segs[0].text, "@")) {
			add("Enter send", mutedSt)
		}
		totalW := 0
		for _, sg := range segs {
			totalW += textDisplayWidth(sg.text)
		}
		return segs, totalW
	}
	segs, hintW := buildSegs(true, true)
	textMax := rightX - 2
	if textMax-cx <= hintW+12 {
		segs, hintW = buildSegs(false, false)
	}
	if textMax-cx > hintW+12 {
		sx := rightX - 1 - hintW
		for _, sg := range segs {
			sx = drawText(a.screen, sx, y+1, rightX-1, sg.text, sg.st)
		}
		textMax = rightX - 2 - hintW
	}

	runes := []rune(a.commitPromptBuf)
	cur := a.promptCursor
	if cur < 0 {
		cur = 0
	} else if cur > len(runes) {
		cur = len(runes)
	}
	if len(runes) == 0 {
		if a.commitPromptFocused {
			a.screen.Put(cx, y+1, "█", rowSt.Foreground(a.theme.Accent).Blink(true))
		}
		return
	}
	// Keep cursor strictly visible inside the horizontal input viewport.
	avail := max(1, textMax-cx-1)
	winStart := 0
	if cur >= avail {
		winStart = cur - avail + 1
	}
	winEnd := min(len(runes), winStart+avail)
	shown := string(runes[winStart:winEnd])
	drawText(a.screen, cx, y+1, textMax, shown, rowSt)
	if a.commitPromptFocused {
		curX := cx + textDisplayWidth(string(runes[winStart:cur]))
		if curX < textMax {
			if cur < len(runes) {
				// Inverse cell over the rune under the cursor.
				curSt := tcell.StyleDefault.Background(a.theme.Accent).Foreground(barBG)
				a.screen.Put(curX, y+1, string(runes[cur]), curSt)
			} else {
				a.screen.Put(curX, y+1, "█", rowSt.Foreground(a.theme.Accent).Blink(true))
			}
		}
	}
}
