package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

type wordPair struct {
	oldSpans []changeset.Span
	newSpans []changeset.Span
}

const expandChunkLines = 20

type gapAction byte

const (
	gapActAll gapAction = iota
	gapActDown
	gapActUp
	gapActCollapse
)

type gapState struct {
	topLines    []string // revealed downward from start of gap
	bottomLines []string // revealed upward from end of gap
}

func (g gapState) revealed() int { return len(g.topLines) + len(g.bottomLines) }

type fileSlot struct {
	entry               changeset.FileEntry
	rawDiff             *changeset.FileDiff
	diff                *changeset.FileDiff
	loading             bool
	watchReload         bool
	collapsed           bool
	autoCollapsed       bool
	userToggledCollapse bool
	importsHidden       int
	resolvedHLPath      string
	resolvedHLDiff      *changeset.FileDiff
	resolvedHLOverride  string
	wordDiffs           map[uint64]wordPair
	unifiedWordDiffs    map[int]map[int][]changeset.Span
	mdHunks             map[int]*renderedMDHunk
	mdHunksTheme        string
	mdHunksPal          highlight.Palette
	mdHunkTableWidths   [][][]int
	mdGapTopWidths      map[int][]int
	mdGapBotWidths      map[int][]int
	mdTableDiff         *changeset.FileDiff
	mdTableGaps         int
	rowCount            int
	wrapOffsets         [][]int // cumulative visual row starts per wrapped hunk, including its end
	// Cached hunk start offsets relative to the file's start row.
	hunkOffsets []int
	// Expanded collapsed-context gaps keyed by hunk index:
	// 0 = top gap above hunk 0, 1..len-1 = middle gap before hunk hi, len = bottom gap after last hunk.
	expandedGaps map[int]gapState
	// Known total line count of the new file (used to render the bottom expand-down bar).
	totalLines int
	// Lazily loaded per-line git blame info (only populated when opts.Blame is enabled).
	blame        map[int]changeset.BlameLine
	oldBlame     map[int]changeset.BlameLine
	blameLoading bool
	// Lazily loaded pure-Go AST structural diff (.go, .json).
	structuralDiff    *changeset.FileDiff
	structuralReady   bool
	structuralLoading bool
	// Inline agent explanation blocks embedded directly in the diff stream.
	inlineBlock  inlineAgentBlock
	inlineBlocks []inlineAgentBlock
	// Cached max display widths (del/add/context) and max line numbers for O(1) horizontal scroll bounds.
	widthCacheDiff  *changeset.FileDiff
	widthCacheHunks int
	widthCacheGaps  int
	widthCacheTabW  int
	maxDelCols      int
	maxAddCols      int
	maxCtxCols      int
	maxOldLineNum   int
	maxNewLineNum   int
	// Cached O(1) multiline LexState per hunk and expanded context gap.
	lexCacheDiff *changeset.FileDiff
	lexCacheGaps int
	lexCachePath string
	lexHunks     []hunkLexCache
	lexGapTop    map[int][][2]highlight.LexState
	lexGapBot    map[int][][2]highlight.LexState
}

type hunkLexCache struct {
	entryOld highlight.LexState
	entryNew highlight.LexState
	unified  []highlight.LexState
	split    [][2]highlight.LexState
	endOld   highlight.LexState
	endNew   highlight.LexState
}

func stepPairLexState(hl *highlight.Highlighter, hlPath, text string, oldSt, newSt highlight.LexState) (highlight.LexState, highlight.LexState) {
	if oldSt == newSt {
		next := hl.NextLexState(hlPath, text, oldSt)
		return next, next
	}
	return hl.NextLexState(hlPath, text, oldSt), hl.NextLexState(hlPath, text, newSt)
}

func (s *fileSlot) ensureLexStates(hl *highlight.Highlighter, hlPath string) bool {
	if s == nil || s.diff == nil || hl == nil || !highlight.SupportsMultilineState(hlPath) {
		return false
	}
	gapCount := 0
	for _, g := range s.expandedGaps {
		gapCount += g.revealed()
	}
	if s.lexCacheDiff == s.diff && s.lexCacheGaps == gapCount && s.lexCachePath == hlPath && len(s.lexHunks) == len(s.diff.Hunks) {
		return true
	}
	fd := s.diff
	nh := len(fd.Hunks)
	hunks := make([]hunkLexCache, nh)
	var gapTop, gapBot map[int][][2]highlight.LexState
	if gapCount > 0 {
		gapTop = make(map[int][][2]highlight.LexState)
		gapBot = make(map[int][][2]highlight.LexState)
	}

	curOld, curNew := highlight.StateNormal, highlight.StateNormal
	if nh > 0 && fd.Hunks[0].NewStart > 1 {
		if st0 := s.expandedGaps[0]; len(st0.bottomLines) > 0 {
			bot := make([][2]highlight.LexState, len(st0.bottomLines))
			st := highlight.StateNormal
			for k, txt := range st0.bottomLines {
				bot[k] = [2]highlight.LexState{st, st}
				st = hl.NextLexState(hlPath, txt, st)
			}
			gapBot[0] = bot
			curOld, curNew = st, st
		}
	}

	for hi := 0; hi < nh; hi++ {
		hk := &fd.Hunks[hi]
		hc := hunkLexCache{
			entryOld: curOld,
			entryNew: curNew,
			unified:  make([]highlight.LexState, len(hk.Lines)),
		}
		oSt, nSt := curOld, curNew
		for i, ln := range hk.Lines {
			switch ln.Kind {
			case changeset.LineDelete:
				hc.unified[i] = oSt
				oSt = hl.NextLexState(hlPath, ln.Text, oSt)
			case changeset.LineAdd:
				hc.unified[i] = nSt
				nSt = hl.NextLexState(hlPath, ln.Text, nSt)
			default:
				hc.unified[i] = oSt
				oSt, nSt = stepPairLexState(hl, hlPath, ln.Text, oSt, nSt)
			}
		}
		hc.endOld, hc.endNew = oSt, nSt
		hunks[hi] = hc

		g := hi + 1
		gst := s.expandedGaps[g]
		if g < nh {
			gapStart := hk.NewStart + hk.NewCount
			gap := fd.Hunks[g].NewStart - gapStart
			gOld, gNew := oSt, nSt
			if len(gst.topLines) > 0 {
				top := make([][2]highlight.LexState, len(gst.topLines))
				for k, txt := range gst.topLines {
					top[k] = [2]highlight.LexState{gOld, gNew}
					gOld, gNew = stepPairLexState(hl, hlPath, txt, gOld, gNew)
				}
				gapTop[g] = top
			}
			connected := gap <= gst.revealed()
			if !connected {
				gOld, gNew = highlight.StateNormal, highlight.StateNormal
			}
			if len(gst.bottomLines) > 0 {
				bot := make([][2]highlight.LexState, len(gst.bottomLines))
				for k, txt := range gst.bottomLines {
					bot[k] = [2]highlight.LexState{gOld, gNew}
					gOld, gNew = stepPairLexState(hl, hlPath, txt, gOld, gNew)
				}
				gapBot[g] = bot
			}
			if connected || len(gst.bottomLines) > 0 {
				curOld, curNew = gOld, gNew
			} else {
				curOld, curNew = highlight.StateNormal, highlight.StateNormal
			}
		} else if len(gst.topLines) > 0 {
			gOld, gNew := oSt, nSt
			top := make([][2]highlight.LexState, len(gst.topLines))
			for k, txt := range gst.topLines {
				top[k] = [2]highlight.LexState{gOld, gNew}
				gOld, gNew = stepPairLexState(hl, hlPath, txt, gOld, gNew)
			}
			gapTop[g] = top
		}
	}

	s.lexCacheDiff = s.diff
	s.lexCacheGaps = gapCount
	s.lexCachePath = hlPath
	s.lexHunks = hunks
	s.lexGapTop = gapTop
	s.lexGapBot = gapBot
	return true
}

func (s *fileSlot) unifiedLexState(hl *highlight.Highlighter, hlPath string, hunkIdx, lineIdx int) highlight.LexState {
	if !s.ensureLexStates(hl, hlPath) || hunkIdx < 0 || hunkIdx >= len(s.lexHunks) {
		return highlight.StateNormal
	}
	u := s.lexHunks[hunkIdx].unified
	if lineIdx < 0 || lineIdx >= len(u) {
		return highlight.StateNormal
	}
	return u[lineIdx]
}

func (s *fileSlot) splitLexState(hl *highlight.Highlighter, hlPath string, hunkIdx, rowIdx int) (highlight.LexState, highlight.LexState) {
	if !s.ensureLexStates(hl, hlPath) || hunkIdx < 0 || hunkIdx >= len(s.lexHunks) {
		return highlight.StateNormal, highlight.StateNormal
	}
	hc := &s.lexHunks[hunkIdx]
	hk := &s.diff.Hunks[hunkIdx]
	if len(hc.split) != len(hk.SplitRows) && len(hk.SplitRows) > 0 {
		sp := make([][2]highlight.LexState, len(hk.SplitRows))
		oSt, nSt := hc.entryOld, hc.entryNew
		for i, row := range hk.SplitRows {
			sp[i] = [2]highlight.LexState{oSt, nSt}
			if row.HasOld && row.HasNew && row.OldText == row.NewText && oSt == nSt {
				next := hl.NextLexState(hlPath, row.NewText, nSt)
				oSt, nSt = next, next
			} else {
				if row.HasOld {
					oSt = hl.NextLexState(hlPath, row.OldText, oSt)
				}
				if row.HasNew {
					nSt = hl.NextLexState(hlPath, row.NewText, nSt)
				}
			}
		}
		hc.split = sp
	}
	if rowIdx < 0 || rowIdx >= len(hc.split) {
		return highlight.StateNormal, highlight.StateNormal
	}
	pair := hc.split[rowIdx]
	return pair[0], pair[1]
}

func (s *fileSlot) gapLexState(hl *highlight.Highlighter, hlPath string, gapKey, newLineNum int) (highlight.LexState, highlight.LexState) {
	if !s.ensureLexStates(hl, hlPath) || s.diff == nil {
		return highlight.StateNormal, highlight.StateNormal
	}
	nh := len(s.diff.Hunks)
	if gapKey == 0 && nh > 0 {
		bot := s.lexGapBot[0]
		idx := newLineNum - (s.diff.Hunks[0].NewStart - len(bot))
		if idx >= 0 && idx < len(bot) {
			return bot[idx][0], bot[idx][1]
		}
		return highlight.StateNormal, highlight.StateNormal
	}
	if gapKey >= 1 && gapKey < nh {
		prev := s.diff.Hunks[gapKey-1]
		gapStart := prev.NewStart + prev.NewCount
		if top := s.lexGapTop[gapKey]; newLineNum >= gapStart && newLineNum-gapStart < len(top) {
			p := top[newLineNum-gapStart]
			return p[0], p[1]
		}
		if bot := s.lexGapBot[gapKey]; len(bot) > 0 {
			botStart := s.diff.Hunks[gapKey].NewStart - len(bot)
			if newLineNum >= botStart && newLineNum-botStart < len(bot) {
				p := bot[newLineNum-botStart]
				return p[0], p[1]
			}
		}
		return highlight.StateNormal, highlight.StateNormal
	}
	if gapKey == nh && nh > 0 {
		last := s.diff.Hunks[nh-1]
		lastEnd := last.NewStart + last.NewCount
		if top := s.lexGapTop[nh]; newLineNum >= lastEnd && newLineNum-lastEnd < len(top) {
			p := top[newLineNum-lastEnd]
			return p[0], p[1]
		}
	}
	return highlight.StateNormal, highlight.StateNormal
}

func (s *fileSlot) lineWidths(tabW int) (delW, addW, ctxW, maxOldNum, maxNewNum int) {
	if s == nil || s.diff == nil || !s.diff.Loaded {
		return 0, 0, 0, 0, 0
	}
	if tabW <= 0 {
		tabW = 4
	}
	gapCount := 0
	for _, g := range s.expandedGaps {
		gapCount += g.revealed()
	}
	if s.widthCacheDiff == s.diff &&
		s.widthCacheHunks == len(s.diff.Hunks) &&
		s.widthCacheGaps == gapCount &&
		s.widthCacheTabW == tabW {
		return s.maxDelCols, s.maxAddCols, s.maxCtxCols, s.maxOldLineNum, s.maxNewLineNum
	}
	for hi := range s.diff.Hunks {
		for _, ln := range s.diff.Hunks[hi].Lines {
			if ln.OldNum > maxOldNum {
				maxOldNum = ln.OldNum
			}
			if ln.NewNum > maxNewNum {
				maxNewNum = ln.NewNum
			}
			lw := codeDisplayWidth(lineWithEOF(ln.Text, ln.NoNewline), tabW)
			switch ln.Kind {
			case changeset.LineDelete:
				if lw > delW {
					delW = lw
				}
			case changeset.LineAdd:
				if lw > addW {
					addW = lw
				}
			default:
				if lw > ctxW {
					ctxW = lw
				}
			}
		}
	}
	for _, g := range s.expandedGaps {
		for _, txt := range g.topLines {
			if lw := codeDisplayWidth(txt, tabW); lw > ctxW {
				ctxW = lw
			}
		}
		for _, txt := range g.bottomLines {
			if lw := codeDisplayWidth(txt, tabW); lw > ctxW {
				ctxW = lw
			}
		}
	}
	if s.totalLines > maxNewNum {
		maxNewNum = s.totalLines
	}
	s.widthCacheDiff = s.diff
	s.widthCacheHunks = len(s.diff.Hunks)
	s.widthCacheGaps = gapCount
	s.widthCacheTabW = tabW
	s.maxDelCols = delW
	s.maxAddCols = addW
	s.maxCtxCols = ctxW
	s.maxOldLineNum = maxOldNum
	s.maxNewLineNum = maxNewNum
	return delW, addW, ctxW, maxOldNum, maxNewNum
}

type inlineAgentBlock struct {
	active  bool
	hunkIdx int // -1 = directly after file header; >= 0 = after lineIdx inside hunkIdx
	lineIdx int
	height  int
	cardID  string
}

func (s *fileSlot) effectiveInlineBlocks() []inlineAgentBlock {
	if len(s.inlineBlocks) > 0 {
		return s.inlineBlocks
	}
	if s.inlineBlock.active && s.inlineBlock.height > 0 {
		return []inlineAgentBlock{s.inlineBlock}
	}
	return nil
}

func (s *fileSlot) inlineHeaderHeight() int {
	h := 0
	for _, b := range s.effectiveInlineBlocks() {
		if b.active && b.hunkIdx == -1 && b.height > 0 {
			h += b.height
		}
	}
	return h
}

func (s *fileSlot) inlineHunkHeight(hi int) int {
	h := 0
	for _, b := range s.effectiveInlineBlocks() {
		if b.active && b.hunkIdx == hi && b.height > 0 {
			h += b.height
		}
	}
	return h
}

func (s *fileSlot) getWordDiff(hunkIdx, rowIdx int, row changeset.SplitRow, hunkLines []changeset.DiffLine, mdRendered bool, pal highlight.Palette) wordPair {
	if !mdRendered && (len(row.OldASTSpans) > 0 || len(row.NewASTSpans) > 0 || row.OldASTSuppressed || row.NewASTSuppressed) {
		return wordPair{oldSpans: row.OldASTSpans, newSpans: row.NewASTSpans}
	}
	key := uint64(hunkIdx)<<32 | uint64(rowIdx)
	if s.wordDiffs != nil {
		if wp, ok := s.wordDiffs[key]; ok {
			return wp
		}
	} else {
		s.wordDiffs = make(map[uint64]wordPair)
	}
	if mdRendered && isTableLine(row.OldText) && isTableLine(row.NewText) {
		oldIdx, newIdx := -1, -1
		for li, l := range hunkLines {
			if oldIdx < 0 && l.Kind != changeset.LineAdd && l.OldNum == row.OldNum {
				oldIdx = li
			}
			if newIdx < 0 && l.Kind != changeset.LineDelete && l.NewNum == row.NewNum {
				newIdx = li
			}
		}
		os, ns := computeMarkdownTableWordDiffWithWidths(hunkLines, s.hunkMDTableWidths(hunkIdx, hunkLines), oldIdx, newIdx, row.OldText, row.NewText, pal)
		wp := wordPair{oldSpans: os, newSpans: ns}
		s.wordDiffs[key] = wp
		return wp
	}
	oldText, newText := row.OldText, row.NewText
	if mdRendered {
		rh := buildRenderedMDHunkWithWidths(changeset.Hunk{Lines: hunkLines}, s.hunkMDTableWidths(hunkIdx, hunkLines), pal, nil)
		if m, ok := rh.oldByLine[row.OldNum]; ok && row.OldNum > 0 {
			oldText = m.text
		} else {
			oldText, _, _ = renderMarkdownLine(oldText, pal)
		}
		if m, ok := rh.newByLine[row.NewNum]; ok && row.NewNum > 0 {
			newText = m.text
		} else {
			newText, _, _ = renderMarkdownLine(newText, pal)
		}
	}
	var os, ns []changeset.Span
	if mdRendered || isMarkdownFile(s.entry.Path) {
		os, ns = diff.ComputeWordDiffProse(oldText, newText)
	} else {
		os, ns = diff.ComputeWordDiff(oldText, newText)
	}
	wp := wordPair{oldSpans: os, newSpans: ns}
	s.wordDiffs[key] = wp
	return wp
}

func (s *fileSlot) ensureMDTableWidths() {
	if s == nil || s.diff == nil {
		return
	}
	gapCount := 0
	for _, g := range s.expandedGaps {
		gapCount += g.revealed()
	}
	if s.mdTableDiff == s.diff && s.mdTableGaps == gapCount && s.mdHunkTableWidths != nil {
		return
	}
	if s.mdTableDiff == s.diff && s.mdTableGaps != gapCount {
		s.mdHunks = nil
		s.wordDiffs = nil
		s.unifiedWordDiffs = nil
	}
	nh := len(s.diff.Hunks)
	perHunk := make([][][]int, nh)
	for hi := range nh {
		perHunk[hi] = tableWidthsForLines(s.diff.Hunks[hi].Lines)
	}
	topMap := make(map[int][]int)
	botMap := make(map[int][]int)

	firstBlockW := func(hw [][]int) []int {
		if len(hw) == 0 {
			return nil
		}
		return hw[0]
	}
	lastBlockW := func(hw [][]int) []int {
		if len(hw) == 0 {
			return nil
		}
		return hw[len(hw)-1]
	}
	setLeadingBlockW := func(hw [][]int, w []int) {
		for i := 0; i < len(hw) && len(hw[i]) > 0; i++ {
			hw[i] = w
		}
	}
	setTrailingBlockW := func(hw [][]int, w []int) {
		for i := len(hw) - 1; i >= 0 && len(hw[i]) > 0; i-- {
			hw[i] = w
		}
	}

	if nh > 0 {
		if w := firstBlockW(perHunk[0]); len(w) > 0 {
			if st, ok := s.expandedGaps[0]; ok && len(st.bottomLines) > 0 {
				k := len(st.bottomLines)
				for k > 0 && isTableLine(st.bottomLines[k-1]) {
					k--
				}
				if k < len(st.bottomLines) {
					w = mergeTableWidths(w, computeTableBlockWidths(st.bottomLines[k:]))
					setLeadingBlockW(perHunk[0], w)
				}
			}
			botMap[0] = w
		}
		for g := 1; g < nh; g++ {
			st := s.expandedGaps[g]
			if prevW := lastBlockW(perHunk[g-1]); len(prevW) > 0 {
				topN := 0
				for topN < len(st.topLines) && isTableLine(st.topLines[topN]) {
					topN++
				}
				if topN > 0 {
					prevW = mergeTableWidths(prevW, computeTableBlockWidths(st.topLines[:topN]))
					setTrailingBlockW(perHunk[g-1], prevW)
				}
				topMap[g] = prevW
			}
			if nextW := firstBlockW(perHunk[g]); len(nextW) > 0 {
				botStart := len(st.bottomLines)
				for botStart > 0 && isTableLine(st.bottomLines[botStart-1]) {
					botStart--
				}
				if botStart < len(st.bottomLines) {
					nextW = mergeTableWidths(nextW, computeTableBlockWidths(st.bottomLines[botStart:]))
					setLeadingBlockW(perHunk[g], nextW)
				}
				botMap[g] = nextW
			}
		}
		isConnectedGap := func(g int) bool {
			prevW := lastBlockW(perHunk[g-1])
			nextW := firstBlockW(perHunk[g])
			if len(prevW) == 0 || len(prevW) != len(nextW) {
				return false
			}
			st := s.expandedGaps[g]
			for _, ln := range st.topLines {
				if !isTableLine(ln) {
					return false
				}
			}
			for _, ln := range st.bottomLines {
				if !isTableLine(ln) {
					return false
				}
			}
			return true
		}
		for g := 1; g < nh; g++ {
			if isConnectedGap(g) {
				m := mergeTableWidths(lastBlockW(perHunk[g-1]), firstBlockW(perHunk[g]))
				setTrailingBlockW(perHunk[g-1], m)
				setLeadingBlockW(perHunk[g], m)
				topMap[g] = m
				botMap[g] = m
			}
		}
		for g := nh - 1; g >= 1; g-- {
			if isConnectedGap(g) {
				m := mergeTableWidths(lastBlockW(perHunk[g-1]), firstBlockW(perHunk[g]))
				setTrailingBlockW(perHunk[g-1], m)
				setLeadingBlockW(perHunk[g], m)
				topMap[g] = m
				botMap[g] = m
			}
		}
		if w := lastBlockW(perHunk[nh-1]); len(w) > 0 {
			if st, ok := s.expandedGaps[nh]; ok && len(st.topLines) > 0 {
				k := 0
				for k < len(st.topLines) && isTableLine(st.topLines[k]) {
					k++
				}
				if k > 0 {
					w = mergeTableWidths(w, computeTableBlockWidths(st.topLines[:k]))
					setTrailingBlockW(perHunk[nh-1], w)
				}
			}
			topMap[nh] = w
		}
	}

	s.mdHunkTableWidths = perHunk
	s.mdGapTopWidths = topMap
	s.mdGapBotWidths = botMap
	s.mdTableDiff = s.diff
	s.mdTableGaps = gapCount
}

func (s *fileSlot) hunkMDTableWidths(hunkIdx int, fallbackLines []changeset.DiffLine) [][]int {
	if s != nil && s.diff != nil && hunkIdx >= 0 && hunkIdx < len(s.diff.Hunks) {
		s.ensureMDTableWidths()
		if hunkIdx < len(s.mdHunkTableWidths) && len(s.mdHunkTableWidths[hunkIdx]) == len(fallbackLines) {
			return s.mdHunkTableWidths[hunkIdx]
		}
	}
	return tableWidthsForLines(fallbackLines)
}

func (s *fileSlot) gapMDTableWidths(gapKey, newLineNum int) []int {
	if s == nil || s.diff == nil {
		return nil
	}
	s.ensureMDTableWidths()
	if gapKey == 0 {
		return s.mdGapBotWidths[0]
	}
	if gapKey >= len(s.diff.Hunks) {
		return s.mdGapTopWidths[len(s.diff.Hunks)]
	}
	st := s.expandedGaps[gapKey]
	if len(st.bottomLines) > 0 && newLineNum >= s.diff.Hunks[gapKey].NewStart-len(st.bottomLines) {
		return s.mdGapBotWidths[gapKey]
	}
	return s.mdGapTopWidths[gapKey]
}

func (s *fileSlot) getRenderedMDHunk(hunkIdx int, hk changeset.Hunk, themeName string, pal highlight.Palette, hl *highlight.Highlighter) *renderedMDHunk {
	s.ensureMDTableWidths()
	if s.mdHunksTheme != themeName || s.mdHunksPal != pal {
		s.mdHunks = nil
		s.mdHunksTheme = themeName
		s.mdHunksPal = pal
	}
	if s.mdHunks != nil {
		if rh, ok := s.mdHunks[hunkIdx]; ok {
			return rh
		}
	} else {
		s.mdHunks = make(map[int]*renderedMDHunk)
	}
	rh := buildRenderedMDHunkWithWidths(hk, s.hunkMDTableWidths(hunkIdx, hk.Lines), pal, hl)
	s.mdHunks[hunkIdx] = rh
	return rh
}

// getUnifiedWordDiff lazily pairs consecutive delete/add runs inside a hunk
// and caches per-line inline word-diff spans for unified rendering. When a line
// carries ASTSpans from a structural backend (e.g. difft), those exact AST token
// spans take precedence so even reshaped expressions get crisp word emphasis.
func (s *fileSlot) getUnifiedWordDiff(hunkIdx, lineIdx int, lines []changeset.DiffLine, mdRendered bool, pal highlight.Palette) []changeset.Span {
	if !mdRendered && lineIdx >= 0 && lineIdx < len(lines) {
		if lines[lineIdx].ASTSuppressed {
			return nil
		}
		if len(lines[lineIdx].ASTSpans) > 0 {
			return lines[lineIdx].ASTSpans
		}
	}
	if s.unifiedWordDiffs == nil {
		s.unifiedWordDiffs = make(map[int]map[int][]changeset.Span)
	}
	hm, ok := s.unifiedWordDiffs[hunkIdx]
	if !ok {
		lineWidths := s.hunkMDTableWidths(hunkIdx, lines)
		var mdHunk *renderedMDHunk
		if mdRendered {
			mdHunk = buildRenderedMDHunkWithWidths(changeset.Hunk{Lines: lines}, lineWidths, pal, nil)
		}
		hm = make(map[int][]changeset.Span)
		i := 0
		for i < len(lines) {
			if lines[i].Kind != changeset.LineDelete {
				i++
				continue
			}
			delStart := i
			for i < len(lines) && lines[i].Kind == changeset.LineDelete {
				i++
			}
			delEnd := i
			addStart := i
			for i < len(lines) && lines[i].Kind == changeset.LineAdd {
				i++
			}
			addEnd := i
			var pairIdxs [][2]int
			if mdRendered || isMarkdownFile(s.entry.Path) {
				pairIdxs = pairMarkdownTableDiffIndices(lines, delStart, delEnd, addStart, addEnd)
			} else {
				n := min(delEnd-delStart, addEnd-addStart)
				pairIdxs = make([][2]int, n)
				for p := range n {
					pairIdxs[p] = [2]int{delStart + p, addStart + p}
				}
			}
			for _, pr := range pairIdxs {
				di, ai := pr[0], pr[1]
				oldT := lines[di].Text
				newT := lines[ai].Text
				var os, ns []changeset.Span
				if mdRendered && isTableLine(oldT) && isTableLine(newT) {
					os, ns = computeMarkdownTableWordDiffWithWidths(lines, lineWidths, di, ai, oldT, newT, pal)
				} else {
					if mdRendered {
						if mdHunk != nil && di < len(mdHunk.byIdx) && ai < len(mdHunk.byIdx) {
							oldT = mdHunk.byIdx[di].text
							newT = mdHunk.byIdx[ai].text
						} else {
							oldT, _, _ = renderMarkdownLine(oldT, pal)
							newT, _, _ = renderMarkdownLine(newT, pal)
						}
					}
					if mdRendered || isMarkdownFile(s.entry.Path) {
						os, ns = diff.ComputeWordDiffProse(oldT, newT)
					} else {
						os, ns = diff.ComputeWordDiff(oldT, newT)
					}
				}
				if len(os) > 0 {
					hm[di] = os
				}
				if len(ns) > 0 {
					hm[ai] = ns
				}
			}
		}
		s.unifiedWordDiffs[hunkIdx] = hm
	}
	return hm[lineIdx]
}

type streamRowKind byte

const (
	rowFileHeader streamRowKind = iota
	rowHunkHeader
	rowUnifiedLine
	rowSplitLine
	rowMessage
	rowPlaceholder
	rowCollapsedGap
	rowExpandedContext
	rowFileGap
	rowInlineAgent
)

type gapKind byte

const (
	gapNone gapKind = iota
	gapTop
	gapMiddle
	gapBottom
)

type streamRow struct {
	continuation int
	visualRows   int
	kind         streamRowKind
	fileIdx      int
	hunkIdx      int
	lineIdx      int
	oldLineIdx   int
	gap          gapKind
	gapAct       gapAction
	gapExpanded  bool
	message      string
	hunkHeader   string // optional inline @@ header merged into a collapsed gap bar
	cardID       string // optional persisted inline agent card ID
}

// hunkHasInlineGap reports whether hunk hi is preceded by a positive line gap
// in regular (non-AST) diff mode. When unexpanded, hunk hi's @@ header is merged
// into the collapsed gap bar; when expanded, contiguous lines merge seamlessly
// without a duplicate @@ or "Hide N unchanged lines" separator bar.
func hunkHasInlineGap(slot *fileSlot, hi int) bool {
	if slot.structuralReady && slot.structuralDiff != nil && slot.diff == slot.structuralDiff {
		return false
	}
	if slot.diff == nil || hi < 0 || hi >= len(slot.diff.Hunks) {
		return false
	}
	if hi == 0 {
		return slot.diff.Hunks[0].NewStart > 1
	}
	prev := slot.diff.Hunks[hi-1]
	return slot.diff.Hunks[hi].NewStart > prev.NewStart+prev.NewCount
}

// hunkHasCollapsedGap reports whether hunk hi has an unexpanded gap immediately above it.
func hunkHasCollapsedGap(slot *fileSlot, hi int) bool {
	return hunkHasInlineGap(slot, hi) && slot.expandedGaps[hi].revealed() == 0
}

func middleGapControlRows(gap int, st gapState) int {
	rem := gap - st.revealed()
	if rem <= 0 {
		return 0 // Fully expanded: seamless continuous lines like GitHub
	}
	if rem > expandChunkLines {
		return 2 // GitHub-style dual ⇣ (down) and ⇡ (up) rows
	}
	return 1 // single ↕ (expand remaining)
}

func effectiveMiddleHunkGap(hunkGap, gap int, st gapState) int {
	if gap > 0 && (len(st.topLines) > 0 || gap-st.revealed() <= 0) {
		return 0
	}
	return hunkGap
}

// estimateFileRows estimates rows for an unloaded file so scrollbar proportions stay steady.
func estimateFileRows(e changeset.FileEntry, hunkHeaders bool) int {
	// 1 file header + content + 1 file gap
	if e.Binary {
		return 3
	}
	n := e.Added + e.Deleted
	if n == 0 {
		return 3
	}
	if n > 2000 {
		// Cap unloaded placeholders gently until exact patch loads.
		n = 2000
	}
	if hunkHeaders {
		n++
	}
	return 1 + n + 1
}

func lineWithEOF(text string, missing bool) string {
	if missing {
		return text + "  [No newline at end of file]"
	}
	return text
}

type wrapGeometry struct{ unified, left, right, tab int }

// Store a prefix sum only for hunks with continuation lines. Offset n is the
// total visual height of the first n logical lines.
func (s *fileSlot) visualOffset(hi, n int) int {
	if hi >= 0 && hi < len(s.wrapOffsets) && n >= 0 && n < len(s.wrapOffsets[hi]) {
		return s.wrapOffsets[hi][n]
	}
	return n
}

func (s *fileSlot) indexWrap(hi int, split bool, w wrapGeometry) int {
	h := &s.diff.Hunks[hi]
	n := len(h.Lines)
	if split {
		n = len(h.SplitRows)
	}
	if w.tab == 0 || (!split && w.unified < 8) || (split && min(w.left, w.right) < 6) {
		return n
	}
	width := w.tab
	if width == 4 && isAssemblyFile(slotHLPath(s)) {
		width = 8
	}
	height := func(text string, cols int) int {
		if len(text) <= cols && !strings.Contains(text, "\t") {
			return 1
		}
		return len(wrapLineOffsets(text, cols, width))
	}
	var offsets []int
	sum := 0
	for i := range n {
		var rows int
		if split {
			r := h.SplitRows[i]
			rows = max(height(lineWithEOF(r.OldText, r.OldNoNewline), w.left), height(lineWithEOF(r.NewText, r.NewNoNewline), w.right))
		} else {
			ln := h.Lines[i]
			rows = height(lineWithEOF(ln.Text, ln.NoNewline), w.unified)
		}
		if rows > 1 && offsets == nil {
			offsets = make([]int, n+1)
			for j := 0; j < i; j++ {
				offsets[j] = j
			}
		}
		if offsets != nil {
			offsets[i] = sum
		}
		sum += rows
	}
	if offsets != nil {
		if s.wrapOffsets == nil {
			s.wrapOffsets = make([][]int, len(s.diff.Hunks))
		}
		offsets[n] = sum
		s.wrapOffsets[hi] = offsets
	}
	return sum
}

// computeFileRows calculates the exact visual row count for a file slot.
func computeFileRows(slot *fileSlot, split bool, hunkHeaders bool, fileGap, hunkGap int, w wrapGeometry) int {
	slot.wrapOffsets = nil
	if fileGap < 0 {
		fileGap = 1
	}
	if slot.collapsed {
		slot.hunkOffsets = nil
		return 1 + fileGap
	}
	if slot.diff == nil || !slot.diff.Loaded {
		slot.hunkOffsets = nil
		return estimateFileRows(slot.entry, hunkHeaders)
	}
	fd := slot.diff
	isAST := slot.structuralReady && slot.structuralDiff != nil && fd == slot.structuralDiff
	headerBlock := slot.inlineHeaderHeight()
	if fd.LoadErr != nil || fd.Skipped || fd.Binary || len(fd.Hunks) == 0 {
		slot.hunkOffsets = nil
		return 1 + headerBlock + 1 + fileGap // header + optional inline block + message + gap
	}

	offsets := make([]int, len(fd.Hunks))
	rows := 1 + headerBlock // file header + optional file-header inline block
	for hi := range fd.Hunks {
		if !isAST {
			if hi == 0 {
				if fd.Hunks[0].NewStart > 1 {
					gap := fd.Hunks[0].NewStart - 1
					st := slot.expandedGaps[0]
					if gap-len(st.bottomLines) > 0 {
						rows++ // top ⇡ control bar while lines remain collapsed
					}
					rows += len(st.bottomLines)
				}
			} else {
				prev := fd.Hunks[hi-1]
				gap := fd.Hunks[hi].NewStart - (prev.NewStart + prev.NewCount)
				st := slot.expandedGaps[hi]
				rows += effectiveMiddleHunkGap(hunkGap, gap, st)
				if gap > 0 {
					rows += middleGapControlRows(gap, st) + st.revealed()
				}
			}
		} else if hi > 0 {
			rows += hunkGap
		}
		offsets[hi] = rows
		if hunkHeaders && !hunkHasInlineGap(slot, hi) {
			rows++
		}
		if split {
			if len(fd.Hunks[hi].SplitRows) == 0 && len(fd.Hunks[hi].Lines) > 0 {
				fd.Hunks[hi].SplitRows = diff.BuildSplitRows(fd.Hunks[hi].Lines)
			}
		}
		rows += slot.indexWrap(hi, split, w) + slot.inlineHunkHeight(hi)
	}
	slot.hunkOffsets = offsets
	if len(fd.Hunks) > 0 && slot.totalLines > 0 && !isAST {
		last := fd.Hunks[len(fd.Hunks)-1]
		lastEnd := last.NewStart + last.NewCount
		gap := slot.totalLines - lastEnd + 1
		if gap > 0 {
			st := slot.expandedGaps[len(fd.Hunks)]
			rows += len(st.topLines)
			if gap-len(st.topLines) > 0 {
				rows++ // bottom expand-down bar while lines remain collapsed
			}
		}
	}
	rows += fileGap
	return rows
}

// resolveStreamRow maps a local row index within a single file slot to a streamRow descriptor.
func resolveStreamRow(slot *fileSlot, fileIdx, localRow int, split, hunkHeaders bool, fileGap, hunkGap int) streamRow {
	if fileGap < 0 {
		fileGap = 1
	}
	if localRow == 0 {
		return streamRow{kind: rowFileHeader, fileIdx: fileIdx}
	}
	headerBlock := slot.inlineHeaderHeight()
	if headerBlock > 0 && localRow >= 1 && localRow <= headerBlock {
		off := localRow - 1
		for _, b := range slot.effectiveInlineBlocks() {
			if !b.active || b.hunkIdx != -1 || b.height <= 0 {
				continue
			}
			if off < b.height {
				return streamRow{kind: rowInlineAgent, fileIdx: fileIdx, hunkIdx: -1, lineIdx: off, cardID: b.cardID}
			}
			off -= b.height
		}
	}
	if localRow >= slot.rowCount-fileGap {
		return streamRow{kind: rowFileGap, fileIdx: fileIdx}
	}
	if slot.diff == nil || !slot.diff.Loaded {
		msg := ""
		if localRow == 1 {
			msg = "loading patch…"
		}
		return streamRow{kind: rowPlaceholder, fileIdx: fileIdx, message: msg}
	}
	fd := slot.diff
	if fd.LoadErr != nil {
		return streamRow{kind: rowMessage, fileIdx: fileIdx, message: "error: " + fd.LoadErr.Error()}
	}
	if fd.Skipped {
		return streamRow{kind: rowMessage, fileIdx: fileIdx, message: "skipped: " + fd.SkipReason}
	}
	if fd.Binary {
		return streamRow{kind: rowMessage, fileIdx: fileIdx, message: formatBinarySummary(fd)}
	}
	if len(fd.Hunks) == 0 {
		msg := "(no text changes — mode or empty file)"
		if slot.importsHidden > 0 {
			msg = "◈ only Go import changes (hidden — press I to show)"
		} else if slot.structuralReady && slot.structuralDiff != nil && fd == slot.structuralDiff {
			msg = "◈ no structural AST changes (formatting/order/comments only)"
		}
		return streamRow{kind: rowMessage, fileIdx: fileIdx, message: msg}
	}

	// Binary search hunk offset.
	hi := sort.Search(len(slot.hunkOffsets), func(i int) bool {
		return slot.hunkOffsets[i] > localRow
	}) - 1
	if hi < 0 {
		// Collapsed/expanded context gap immediately above hunk 0 (expands upward via bottomLines).
		if len(fd.Hunks) > 0 && fd.Hunks[0].NewStart > 1 {
			gap := fd.Hunks[0].NewStart - 1
			st := slot.expandedGaps[0]
			rem := gap - len(st.bottomLines)
			lineStartRow := 1 + headerBlock
			if rem > 0 {
				lineStartRow = 2 + headerBlock
				if localRow == 1+headerBlock {
					hdr := ""
					if hunkHeaders && len(st.bottomLines) == 0 {
						hdr = fd.Hunks[0].Header
					}
					act := gapActAll
					if rem > expandChunkLines {
						act = gapActUp
					}
					return streamRow{kind: rowCollapsedGap, fileIdx: fileIdx, hunkIdx: 0, gap: gapTop, gapAct: act, hunkHeader: hdr}
				}
			}
			idx := localRow - lineStartRow
			if idx >= 0 && idx < len(st.bottomLines) {
				lineNum := fd.Hunks[0].NewStart - len(st.bottomLines) + idx
				oldNum := 0
				if fd.Entry.Status != changeset.StatusAdded && fd.Entry.Status != changeset.StatusUntracked {
					oldNum = max(1, fd.Hunks[0].OldStart-len(st.bottomLines)+idx)
				}
				return streamRow{kind: rowExpandedContext, fileIdx: fileIdx, hunkIdx: 0, lineIdx: lineNum, oldLineIdx: oldNum, message: st.bottomLines[idx]}
			}
		}
		return streamRow{kind: rowFileGap, fileIdx: fileIdx}
	}
	// Check if localRow sits inside a hunk gap / collapsed-or-expanded context before hunk hi+1.
	if hi+1 < len(slot.hunkOffsets) {
		prev := fd.Hunks[hi]
		hunkBodyLen := len(prev.Lines)
		if split {
			hunkBodyLen = len(prev.SplitRows)
		}
		hunkBodyLen = slot.visualOffset(hi, hunkBodyLen) + slot.inlineHunkHeight(hi)
		hunkEnd := slot.hunkOffsets[hi] + hunkBodyLen
		if hunkHeaders && !hunkHasInlineGap(slot, hi) {
			hunkEnd++
		}
		if localRow >= hunkEnd && localRow < slot.hunkOffsets[hi+1] {
			rel := localRow - hunkEnd
			gapStart := prev.NewStart + prev.NewCount
			oldGapStart := prev.OldStart + prev.OldCount
			gap := fd.Hunks[hi+1].NewStart - gapStart
			st := slot.expandedGaps[hi+1]
			effGap := effectiveMiddleHunkGap(hunkGap, gap, st)
			if rel < effGap {
				return streamRow{kind: rowFileGap, fileIdx: fileIdx}
			}
			if gap > 0 {
				sub := rel - effGap
				if sub < len(st.topLines) {
					oldNum := 0
					if fd.Entry.Status != changeset.StatusAdded && fd.Entry.Status != changeset.StatusUntracked {
						oldNum = oldGapStart + sub
					}
					return streamRow{kind: rowExpandedContext, fileIdx: fileIdx, hunkIdx: hi + 1, lineIdx: gapStart + sub, oldLineIdx: oldNum, message: st.topLines[sub]}
				}
				sub -= len(st.topLines)
				ctrl := middleGapControlRows(gap, st)
				if sub < ctrl {
					if ctrl == 2 {
						if sub == 0 {
							return streamRow{kind: rowCollapsedGap, fileIdx: fileIdx, hunkIdx: hi + 1, gap: gapMiddle, gapAct: gapActDown}
						}
						hdr := ""
						if hunkHeaders && len(st.bottomLines) == 0 {
							hdr = fd.Hunks[hi+1].Header
						}
						return streamRow{kind: rowCollapsedGap, fileIdx: fileIdx, hunkIdx: hi + 1, gap: gapMiddle, gapAct: gapActUp, hunkHeader: hdr}
					}
					hdr := ""
					if hunkHeaders && len(st.bottomLines) == 0 {
						hdr = fd.Hunks[hi+1].Header
					}
					return streamRow{kind: rowCollapsedGap, fileIdx: fileIdx, hunkIdx: hi + 1, gap: gapMiddle, gapAct: gapActAll, hunkHeader: hdr}
				}
				sub -= ctrl
				if sub >= 0 && sub < len(st.bottomLines) {
					lineNum := fd.Hunks[hi+1].NewStart - len(st.bottomLines) + sub
					oldNum := 0
					if fd.Entry.Status != changeset.StatusAdded && fd.Entry.Status != changeset.StatusUntracked {
						oldNum = max(1, fd.Hunks[hi+1].OldStart-len(st.bottomLines)+sub)
					}
					return streamRow{kind: rowExpandedContext, fileIdx: fileIdx, hunkIdx: hi + 1, lineIdx: lineNum, oldLineIdx: oldNum, message: st.bottomLines[sub]}
				}
			}
			return streamRow{kind: rowFileGap, fileIdx: fileIdx}
		}
	}
	inner := localRow - slot.hunkOffsets[hi]
	if hunkHeaders && !hunkHasInlineGap(slot, hi) {
		if inner == 0 {
			return streamRow{kind: rowHunkHeader, fileIdx: fileIdx, hunkIdx: hi}
		}
		inner--
	}
	hunkLen := len(fd.Hunks[hi].Lines)
	if split {
		hunkLen = len(fd.Hunks[hi].SplitRows)
	}
	if hunkLen > 0 {
		shift := 0
		for _, b := range slot.effectiveInlineBlocks() {
			if !b.active || b.hunkIdx != hi || b.height <= 0 {
				continue
			}
			anchor := slot.visualOffset(hi, min(hunkLen, max(1, b.lineIdx+1))) - 1 + shift
			if anchor < 0 {
				anchor = 0
			}
			if anchor >= slot.visualOffset(hi, hunkLen)+shift {
				anchor = slot.visualOffset(hi, hunkLen) + shift - 1
			}
			if inner > anchor && inner <= anchor+b.height {
				return streamRow{kind: rowInlineAgent, fileIdx: fileIdx, hunkIdx: hi, lineIdx: inner - (anchor + 1), cardID: b.cardID}
			}
			if inner > anchor {
				shift += b.height
			}
		}
		inner -= shift
	}
	if inner >= 0 && inner < slot.visualOffset(hi, hunkLen) {
		line := inner
		if hi < len(slot.wrapOffsets) && len(slot.wrapOffsets[hi]) > 0 {
			offsets := slot.wrapOffsets[hi]
			line = sort.Search(len(offsets), func(i int) bool { return offsets[i] > inner }) - 1
		}
		kind := rowUnifiedLine
		if split {
			kind = rowSplitLine
		}
		return streamRow{kind: kind, fileIdx: fileIdx, hunkIdx: hi, lineIdx: line, continuation: inner - slot.visualOffset(hi, line), visualRows: slot.visualOffset(hi, line+1) - inner}
	}
	// Trailing expand-down gap after the last hunk.
	if hi == len(fd.Hunks)-1 && slot.totalLines > 0 {
		last := fd.Hunks[hi]
		lastEnd := last.NewStart + last.NewCount
		hunkBodyLen := len(last.Lines)
		if split {
			hunkBodyLen = len(last.SplitRows)
		}
		hunkBodyLen = slot.visualOffset(hi, hunkBodyLen) + slot.inlineHunkHeight(hi)
		afterHunk := slot.hunkOffsets[hi] + hunkBodyLen
		if hunkHeaders && !hunkHasInlineGap(slot, hi) {
			afterHunk++
		}
		gap := slot.totalLines - lastEnd + 1
		if gap > 0 && localRow >= afterHunk {
			rel := localRow - afterHunk
			gapKey := len(fd.Hunks)
			st := slot.expandedGaps[gapKey]
			rem := gap - len(st.topLines)
			if rel < len(st.topLines) {
				oldNum := 0
				if fd.Entry.Status != changeset.StatusAdded && fd.Entry.Status != changeset.StatusUntracked {
					oldNum = (last.OldStart + last.OldCount) + rel
				}
				return streamRow{kind: rowExpandedContext, fileIdx: fileIdx, hunkIdx: gapKey, lineIdx: lastEnd + rel, oldLineIdx: oldNum, message: st.topLines[rel]}
			}
			if rem > 0 && rel == len(st.topLines) {
				act := gapActAll
				if rem > expandChunkLines {
					act = gapActDown
				}
				return streamRow{kind: rowCollapsedGap, fileIdx: fileIdx, hunkIdx: gapKey, gap: gapBottom, gapAct: act}
			}
		}
	}
	return streamRow{kind: rowFileGap, fileIdx: fileIdx}
}

// splitForFile returns whether slot renders side-by-side.
// In smart mode, newly added/untracked and deleted files use full-width unified layout
// so no empty split half is wasted.
func splitForFile(slot *fileSlot, split, smart bool) bool {
	if !split {
		return false
	}
	if smart {
		switch slot.entry.Status {
		case changeset.StatusAdded, changeset.StatusUntracked, changeset.StatusDeleted:
			return false
		}
	}
	return true
}

// layoutIndex maintains prefix sums of file row counts for O(log N) lookup.
type layoutIndex struct {
	wrap      wrapGeometry
	offsets   []int
	totalRows int
	fileGap   int
	hunkGap   int
	smart     bool
	seq       uint64
}

func (l layoutIndex) clone() layoutIndex {
	if l.offsets != nil {
		cp := make([]int, len(l.offsets))
		copy(cp, l.offsets)
		l.offsets = cp
	}
	return l
}

func (l *layoutIndex) rebuild(slots []fileSlot, split, hunkHeaders bool) {
	l.seq++
	if cap(l.offsets) < len(slots) {
		l.offsets = make([]int, len(slots))
	} else {
		l.offsets = l.offsets[:len(slots)]
	}
	sum := 0
	for i := range slots {
		rc := computeFileRows(&slots[i], splitForFile(&slots[i], split, l.smart), hunkHeaders, l.fileGap, l.hunkGap, l.wrap)
		slots[i].rowCount = rc
		l.offsets[i] = sum
		sum += rc
	}
	l.totalRows = sum
}

// updateFile adjusts prefix sums after a single file's row count changes and returns the delta.
func (l *layoutIndex) updateFile(slots []fileSlot, idx int, split, hunkHeaders bool) int {
	l.seq++
	oldCount := slots[idx].rowCount
	newCount := computeFileRows(&slots[idx], splitForFile(&slots[idx], split, l.smart), hunkHeaders, l.fileGap, l.hunkGap, l.wrap)
	slots[idx].rowCount = newCount
	delta := newCount - oldCount
	if delta == 0 {
		return 0
	}
	for i := idx + 1; i < len(l.offsets); i++ {
		l.offsets[i] += delta
	}
	l.totalRows += delta
	return delta
}

// locate returns the file index and local row offset for a global stream row.
func (l *layoutIndex) locate(row int) (fileIdx, localRow int) {
	if len(l.offsets) == 0 {
		return 0, 0
	}
	if row <= 0 {
		return 0, 0
	}
	if row >= l.totalRows {
		last := len(l.offsets) - 1
		return last, l.totalRows - l.offsets[last] - 1
	}
	i := sort.Search(len(l.offsets), func(i int) bool {
		return l.offsets[i] > row
	}) - 1
	if i < 0 {
		i = 0
	}
	return i, row - l.offsets[i]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func formatByteSize(n int64) string {
	if n < 0 {
		n = -n
	}
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024.0)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.2f MiB", float64(n)/(1024.0*1024.0))
	default:
		return fmt.Sprintf("%.2f GiB", float64(n)/(1024.0*1024.0*1024.0))
	}
}

func formatBinarySummary(fd *changeset.FileDiff) string {
	if fd == nil {
		return "Binary file skipped"
	}
	pdfHint := ""
	if isPDFPath(fd.Entry.Path) || (fd.Entry.Status == changeset.StatusDeleted && isPDFPath(fd.Entry.OldPath)) {
		pdfHint = " · double-click to open PDF"
	}
	if !fd.HasSizes {
		return "Binary file skipped" + pdfHint
	}
	if fd.Entry.Status == changeset.StatusAdded || fd.Entry.Status == changeset.StatusUntracked {
		return "Binary · added " + formatByteSize(fd.NewSize) + pdfHint
	}
	if fd.Entry.Status == changeset.StatusDeleted {
		return "Binary · deleted " + formatByteSize(fd.OldSize) + pdfHint
	}
	delta := fd.NewSize - fd.OldSize
	if delta == 0 {
		return fmt.Sprintf("Binary · %s (same size; contents changed)%s", formatByteSize(fd.NewSize), pdfHint)
	}
	sign := "+"
	if delta < 0 {
		sign = "-"
	}
	pct := ""
	if fd.OldSize > 0 {
		pct = fmt.Sprintf(", %s%.2f%%", sign, float64(absInt64(delta))*100.0/float64(fd.OldSize))
	}
	return fmt.Sprintf("Binary · %s → %s (%s%s%s)%s",
		formatByteSize(fd.OldSize), formatByteSize(fd.NewSize), sign, formatByteSize(delta), pct, pdfHint)
}

func formatBinaryDeltaBadge(fd *changeset.FileDiff, th Theme) (string, tcell.Color) {
	if fd == nil || !fd.HasSizes {
		return "bin", th.Muted
	}
	if fd.Entry.Status == changeset.StatusAdded {
		return "bin +" + formatByteSize(fd.NewSize), th.AddFG
	}
	if fd.Entry.Status == changeset.StatusDeleted {
		return "bin -" + formatByteSize(fd.OldSize), th.DelFG
	}
	delta := fd.NewSize - fd.OldSize
	if delta == 0 {
		return "bin " + formatByteSize(fd.NewSize), th.Muted
	}
	if delta > 0 {
		return "bin +" + formatByteSize(delta), th.AddFG
	}
	return "bin -" + formatByteSize(delta), th.DelFG
}

func absInt64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
