package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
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
		a.statusMsg = "commits error: " + e.err.Error()
		return
	}
	// Purge card cache so relative ages (%cr), refs (%D), and subjects (%s) refresh for all commits.
	a.commitCardCache = nil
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
			delta := found - a.commitsCursor
			a.commitsCursor = found
			if a.commitsScroll > 0 && delta > 0 {
				a.commitsScroll += delta
			}
		} else {
			a.commitsCursor = 0
			a.commitsScroll = 0
			a.commitsManualScroll = false
		}
	} else {
		if a.commitsCursor < 0 || a.commitsCursor >= len(a.commits) {
			a.commitsCursor = 0
		}
		if a.commitsCursor == 0 {
			a.commitsScroll = 0
			a.commitsManualScroll = false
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
				a.selectCommit(a.commitsCursor)
				return
			}
			if isHexCommitQuery(q) && len(q) >= 7 {
				a.resolveOutOfWindowCommit(a.runCtx, q, 0)
				return
			}
		}
		a.selectCommit(a.commitsCursor)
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
	if q == "" {
		out := make([]int, len(a.commits))
		for i := range a.commits {
			out[i] = i
		}
		a.commitFilterCache = out
		return out
	}
	out := make([]int, 0, 16)
	for i, c := range a.commits {
		if matchesCommitFilter(c, q) {
			out = append(out, i)
		}
	}
	a.commitFilterCache = out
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
		list, err := git.LoadRecentCommits(rctx, repo, limit)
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
	if !a.showCommitsSidebar || a.showSearchModal || a.showAgentPicker || a.showPalette || a.showHelp || a.activeMenu != menuNone {
		return false
	}
	btns := ev.Buttons()
	if btns&(tcell.WheelUp|tcell.WheelDown) == 0 {
		return false
	}
	mx, my := ev.Position()
	sw := a.sidebarWidth()
	if sw <= 0 || my < topBodyY || my >= a.height-1-a.commitPromptBarHeight() {
		return false
	}
	sidebarX, _, _, _ := a.sidebarBounds(a.width)
	if mx < sidebarX || mx >= sidebarX+sw {
		return false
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
	panelH := a.height - topBodyY - 1 - a.commitPromptBarHeight()
	if panelH <= 0 {
		return
	}
	a.drawCommitsSidebar(sidebarX, topBodyY, sw, panelH)
	a.lastAgesSig = a.computeVisibleAgesSig(a.currentNow())
	a.screen.Show()
}

func (a *App) cachedCardFor(c git.CommitMeta, innerW int) cachedCommitCard {
	if a.commitCardCache == nil || a.commitCardCacheW != innerW {
		a.commitCardCache = make(map[string]cachedCommitCard, len(a.commits))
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
		remH := max(5, a.height-topBodyY-2-a.commitPromptBarHeight())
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
	return fmt.Sprintf("%s|%t|%t|%t|%t|%t|%t|%d",
		a.opts.IgnoreMode.Effective(a.opts.IgnoreWhitespace),
		a.opts.IgnoreWhitespace,
		a.opts.HideMermaid,
		a.opts.HideGoImports,
		a.opts.Structural,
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
	clear(a.inFlight)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	m := meta
	a.commitMeta = &m
	a.commitHash = meta.Hash
	a.commitShort = meta.Short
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
	a.statusMsg = "L diff mode"
}

func (a *App) refreshCommitsPreservingView() {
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
		if cur >= 0 && cur < len(a.slots) {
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
	a.mu.Lock()
	a.opts.Source = changeset.SourceShow
	a.opts.Target = meta.Hash
	a.opts.Label = meta.Short + " " + meta.Subject
	a.opts.Pathspecs = nil
	a.generation++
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
		a.slots[i] = fileSlot{entry: e}
		a.pathIndex[e.Path] = i
		a.totalAdded += e.Added
		a.totalDeleted += e.Deleted
	}
	for i := range diffs {
		if i < len(a.slots) {
			rawCopy := diffs[i]
			slot := &a.slots[i]
			a.totalAdded += rawCopy.Entry.Added - slot.entry.Added
			a.totalDeleted += rawCopy.Entry.Deleted - slot.entry.Deleted
			slot.rawDiff = &rawCopy
			slot.entry = rawCopy.Entry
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
	m := meta
	a.commitMeta = &m
	a.commitHash = meta.Hash
	a.commitShort = meta.Short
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
	a.statusMsg = "L diff mode"
}

func (a *App) toggleCommitsSidebar() {
	a.setCommitsSidebar(!a.showCommitsSidebar, true)
}

func (a *App) setCommitsSidebar(enable, persist bool) {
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
		a.commitCardCache = nil
		a.commitRestore = commitViewAnchor{}
		a.pendingDiffAnchor = diffScrollAnchor{}
		a.commitHash = ""
		a.commitsCursor = 0
		a.commitsScroll = 0
		a.commitsManualScroll = false
		a.cancelCommitResolve()
		a.commitFilterDirty = true
		a.commitResolving = false
		a.commitResolveQuery = ""
		a.commitsFetchLimit = commitListLimit
		a.statusMsg = "commits mode (↑/↓ browse, L for diff mode)"
		a.loadRecentCommits()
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
		list, err := git.LoadRecentCommits(ctx, repo, limit)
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
		entries, err := git.LoadIndex(ctx, opts)
		if ctx.Err() != nil {
			return
		}
		var diffs []changeset.FileDiff
		var totalLines []int
		if err == nil && len(entries) > 0 {
			n := len(entries)
			if n > commitPreloadFiles {
				n = commitPreloadFiles
			}
			diffs = git.LoadFileDiffBatch(ctx, opts, entries[:n])
			if ctx.Err() != nil {
				return
			}
			totalLines = make([]int, len(diffs))
			for k, fd := range diffs {
				if !fd.Binary && !fd.Skipped && len(fd.Hunks) > 0 && fd.Entry.Status != changeset.StatusDeleted {
					totalLines[k] = countNewFileLinesForOpts(ctx, opts, fd.Entry.Path)
				}
			}
		}
		_ = screen.PostEvent(&commitDiffLoadedEvent{
			when:       time.Now(),
			seq:        seq,
			optSig:     optSig,
			meta:       meta,
			entries:    entries,
			diffs:      diffs,
			totalLines: totalLines,
			err:        err,
		})
	}()
}

func (a *App) scrollCommitsBy(delta int) {
	vis := a.filteredCommitIndices()
	if len(vis) == 0 {
		return
	}
	a.commitsManualScroll = true
	a.commitsScroll += delta
	remH := a.height - topBodyY - 2 - a.commitPromptBarHeight()
	maxCards := remH / commitCardHeight
	if maxCards < 1 {
		maxCards = 1
	}
	maxScroll := len(vis) - maxCards
	if maxScroll < 0 {
		maxScroll = 0
	}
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

func (a *App) drawCommitsSidebar(x, y, w, h int) {
	bg := a.sidebarSurface(a.theme.SidebarBG)
	baseSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.FG)
	a.commitHits = a.commitHits[:0]
	for r := 0; r < h; r++ {
		fillRow(a.screen, x, y+r, w, baseSt)
	}
	if w < 12 || h < 3 {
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
	hdrSt := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.Muted)
	fillRow(a.screen, x, ry, w, hdrSt)
	hdrText := fmt.Sprintf("Commits (%d)", len(a.commits))
	if filtered {
		hdrText = fmt.Sprintf("Commits (%d/%d)", len(vis), len(a.commits))
	} else if len(vis) > 0 && a.commits[vis[0]].Day != "" {
		hdrText = fmt.Sprintf("Commits on %s", a.commits[vis[0]].Day)
	}
	hx := drawText(a.screen, x+1, ry, rightX, "○─ ", hdrSt.Foreground(a.theme.Muted))
	drawTextEllipRight(a.screen, hx, ry, rightX, hdrText, hdrSt.Foreground(a.theme.FG))
	ry++
	remH--

	if (a.commitsLoading && len(a.commits) == 0) || (a.commitResolving && len(vis) == 0) {
		msg := "loading commits…"
		if a.commitResolving {
			msg = "resolving commit…"
		}
		drawText(a.screen, leftPad, ry, rightX, msg, baseSt.Foreground(a.theme.Muted))
		return
	}
	if len(vis) == 0 {
		msg := "no commits"
		if filtered {
			msg = "no matching commits"
		}
		drawText(a.screen, leftPad, ry, rightX, msg, baseSt.Foreground(a.theme.Muted))
		return
	}

	// Keep cursor visible using GitHub-like 5-row commit cards:
	//   0-2: bold full subject word-wrapped
	//   3:   "<Author> · <age>" (+ right-aligned short hash)
	//   4:   subtle hairline divider
	maxCards := remH / commitCardHeight
	if maxCards < 1 {
		maxCards = 1
	}
	maxScroll := len(vis) - maxCards
	if maxScroll < 0 {
		maxScroll = 0
	}
	curPos := slices.Index(vis, a.commitsCursor)
	if curPos < 0 {
		curPos = 0
	}
	if !a.commitsManualScroll {
		if curPos >= a.commitsScroll+maxCards {
			a.commitsScroll = curPos - maxCards + 1
		}
		if curPos < a.commitsScroll {
			a.commitsScroll = curPos
		}
	}
	if a.commitsScroll > maxScroll {
		a.commitsScroll = maxScroll
	}
	if a.commitsScroll < 0 {
		a.commitsScroll = 0
	}

	prevDay := a.commits[vis[0]].Day
	if a.commitsScroll > 0 {
		prevDay = a.commits[vis[a.commitsScroll]].Day
		if !filtered && prevDay != "" {
			// Update top header to show the day of the first visible commit.
			fillRow(a.screen, x, y, w, hdrSt)
			hx = drawText(a.screen, x+1, y, rightX, "○─ ", hdrSt.Foreground(a.theme.Muted))
			drawTextEllipRight(a.screen, hx, y, rightX, "Commits on "+prevDay, hdrSt.Foreground(a.theme.FG))
		}
	}

	for pos := a.commitsScroll; pos < len(vis) && remH >= 2; pos++ {
		i := vis[pos]
		c := a.commits[i]
		// Inline date group separator when crossing midnight into an earlier day.
		if c.Day != "" && c.Day != prevDay && remH >= 3 {
			fillRow(a.screen, x, ry, w, hdrSt)
			gx := drawText(a.screen, x+1, ry, rightX, "○─ ", hdrSt.Foreground(a.theme.Muted))
			drawTextEllipRight(a.screen, gx, ry, rightX, "Commits on "+c.Day, hdrSt.Foreground(a.theme.FG))
			ry++
			remH--
			prevDay = c.Day
		}

		isSel := i == a.commitsCursor
		isActive := a.commitMeta != nil && a.commitMeta.Hash == c.Hash
		st := baseSt
		subjFG := a.theme.FG
		metaFG := a.theme.Muted
		hashFG := a.theme.LineNumFG
		if isSel {
			st = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
			subjFG = a.theme.HeaderFG
			metaFG = a.theme.FG
			hashFG = a.theme.FooterFG
		} else if isActive {
			st = tcell.StyleDefault.Background(a.theme.SidebarAct).Foreground(a.theme.FG)
			metaFG = a.theme.FooterFG
			hashFG = a.theme.FooterFG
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
				if isSel {
					barFG = a.theme.HeaderFG
				}
				a.screen.SetContent(x, ry, '▎', nil, st.Foreground(barFG).Bold(true))
			}
			if li < len(wrapped) {
				drawText(a.screen, leftPad, ry, rightX, wrapped[li], st.Foreground(subjFG).Bold(true))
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
				if isSel {
					barFG = a.theme.HeaderFG
				}
				a.screen.SetContent(x, ry, '▎', nil, st.Foreground(barFG).Bold(true))
			}
			// Meta line: always preserve relative age and short hash; truncate only the author name.
			mx := leftPad
			hashStr := cc.shortHash
			hashLimit := rightX
			if hashStr != "" && innerW >= 22 {
				hw := textDisplayWidth(hashStr)
				if rightX-hw-1 > mx+8 {
					hashLimit = rightX - hw - 1
					drawText(a.screen, rightX-hw, ry, rightX, hashStr, st.Foreground(hashFG))
				}
			}
			age := formatCommitAgeAt(c, a.currentNow())
			authorLabel := cc.authorLabel
			if age != "" {
				suffix := " · " + age
				sw := textDisplayWidth(suffix)
				availAuthor := hashLimit - mx - sw
				if availAuthor >= 4 {
					author := ellipsizeRight(authorLabel, availAuthor)
					ax := drawText(a.screen, mx, ry, hashLimit, author, st.Foreground(metaFG))
					drawText(a.screen, ax, ry, hashLimit, suffix, st.Foreground(metaFG))
				} else {
					drawTextEllipRight(a.screen, mx, ry, hashLimit, age, st.Foreground(metaFG))
				}
			} else {
				drawTextEllipRight(a.screen, mx, ry, hashLimit, authorLabel, st.Foreground(metaFG))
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
}

func (a *App) commitPromptBarHeight() int {
	if a.height < 12 {
		return 0
	}
	return 3
}

func (a *App) handleCommitPromptKey(ctx context.Context, ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.commitPromptFocused = false
		return false
	case tcell.KeyCtrlU:
		a.commitPromptBuf = ""
		return false
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(a.commitPromptBuf) > 0 {
			r := []rune(a.commitPromptBuf)
			a.commitPromptBuf = string(r[:len(r)-1])
		}
		return false
	case tcell.KeyEnter:
		msg := strings.TrimSpace(a.commitPromptBuf)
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
		kind := sendKindCommit
		if !a.showCommitsSidebar && a.opts.Source != changeset.SourceShow {
			if msg != "" || hasSel {
				kind = sendKindMessage
			} else {
				kind = sendKindPointer
			}
		}
		a.openAgentPickerWithMessage(ctx, kind, msg)
		return false
	case tcell.KeyRune:
		a.commitPromptBuf += string(ev.Rune())
		return false
	}
	return false
}

func (a *App) drawCommitPromptBar(w, y int) {
	if w < 12 || y < 0 || y+2 >= a.height {
		return
	}
	bg := a.surface(a.theme.BG)
	barBG := a.surface(a.theme.HeaderBG)
	ruleColor := a.theme.Border
	if a.commitPromptFocused {
		ruleColor = a.theme.Accent
	}
	ruleSt := tcell.StyleDefault.Background(bg).Foreground(ruleColor)
	for cx := 0; cx < w; cx++ {
		a.screen.Put(cx, y, "─", ruleSt)
		a.screen.Put(cx, y+2, "─", ruleSt)
	}
	rowSt := tcell.StyleDefault.Background(barBG).Foreground(a.theme.FG)
	fillRow(a.screen, 0, y+1, w, rowSt)
	cx := drawText(a.screen, 1, y+1, w-1, "> ", rowSt.Foreground(a.theme.Accent).Bold(true))

	// Right-side hint / selection pill.
	hint := "Enter send · c focus"
	if a.commitPromptFocused {
		hint = "Enter send · Esc unfocus"
	}
	if a.sel.active {
		if loc := a.selectedLocationLabel(); loc != "" && len(loc) <= 28 && w >= 96 {
			hint = "+ sel (" + loc + ") · " + hint
		} else {
			hint = "+ sel · " + hint
		}
	}
	hintW := textDisplayWidth(hint)
	textMax := w - 2
	if textMax-cx > hintW+12 {
		drawText(a.screen, w-1-hintW, y+1, w-1, hint, rowSt.Foreground(a.theme.Muted))
		textMax = w - 2 - hintW
	}

	if a.commitPromptBuf == "" {
		if a.commitPromptFocused {
			a.screen.Put(cx, y+1, "█", rowSt.Foreground(a.theme.Accent))
		} else {
			placeholder := "Comment on this diff for an agent…"
			if a.showCommitsSidebar || a.opts.Source == changeset.SourceShow {
				if a.sel.active {
					placeholder = "Comment on selected code in this commit for an agent…"
				} else {
					placeholder = "Comment on this commit for an agent…"
				}
			} else if a.sel.active {
				placeholder = "Comment on selected diff lines for an agent…"
			}
			drawTextEllipRight(a.screen, cx, y+1, textMax, placeholder, rowSt.Foreground(a.theme.Muted))
		}
		return
	}
	// Show the trailing visible slice when the comment overflows the bar width.
	avail := textMax - cx - 1
	shown := a.commitPromptBuf
	if avail > 1 {
		runes := []rune(shown)
		if len(runes) > avail {
			shown = string(runes[len(runes)-avail:])
		}
	}
	endX := drawText(a.screen, cx, y+1, textMax, shown, rowSt)
	if a.commitPromptFocused && endX < textMax {
		a.screen.Put(endX, y+1, "█", rowSt.Foreground(a.theme.Accent))
	}
}
