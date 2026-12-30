package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/diag"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

func (a *App) render() {
	if a.screen == nil {
		return
	}
	renderStart := time.Now()
	defer func() { diag.RecordRender(time.Since(renderStart)) }()
	w, h := a.screen.Size()
	if w <= 0 || h <= 0 {
		return
	}
	a.width = w
	a.height = h
	a.syncTerminalChrome()

	if h < 4 {
		baseStyle := tcell.StyleDefault.Background(a.surface(a.theme.BG)).Foreground(a.theme.FG)
		a.screen.Fill(' ', baseStyle)
		a.drawFooter(w, h-1)
		a.screen.Show()
		return
	}

	sidebarW := a.sidebarWidth()
	if sidebarW == 0 && a.focusSidebar && !a.showCommitsSidebar {
		a.focusSidebar = false
	}
	sidebarX, borderX, diffX, diffW := a.sidebarBounds(w)
	promptH := a.commitPromptBarHeight()
	bodyY := topBodyY
	bodyH := h - topBodyY - 1 - promptH // menu bar + divider + optional commit prompt bar + bottom footer
	pinH := a.pinnedCommitHeaderHeight()
	if pinH > 0 {
		bodyY += pinH
		bodyH -= pinH
	}
	bc := a.effectiveBreadcrumbs()
	if bc == "top" && bodyH > 2 {
		a.drawBreadcrumbs(diffX, bodyY, diffW)
		bodyY++
		bodyH--
	} else if bc == "bottom" && bodyH > 2 {
		bodyH--
		a.drawBreadcrumbs(diffX, bodyY+bodyH, diffW)
	}

	a.drawMenuBar(w)
	if sidebarW > 0 || (a.sidebarCollapsed && borderX >= 0) {
		panelH := h - topBodyY - 1
		if sidebarW > 0 {
			if a.showCommitsSidebar {
				a.drawCommitsSidebar(sidebarX, topBodyY, sidebarW, panelH)
			} else {
				a.drawSidebar(sidebarX, topBodyY, sidebarW, panelH)
			}
		}
		borderStyle := tcell.StyleDefault.Background(a.surface(a.theme.BG)).Foreground(a.theme.Border)
		// The shared vertical splitter belongs to whichever pane owns focus (sidebar or diff).
		if !a.commitPromptFocused || a.draggingSidebar {
			borderStyle = borderStyle.Foreground(a.theme.Accent)
		}
		if a.draggingSidebar {
			borderStyle = borderStyle.Bold(true)
		}
		gripY := topBodyY + (panelH-promptH)/2
		if pinH > 0 && gripY == topBodyY+pinH-1 {
			gripY++
		}
		if gripY >= h-1-promptH {
			gripY = h - 2 - promptH
		}
		for y := topBodyY; y < h-1; y++ {
			st := borderStyle
			ch := '│'
			if y == gripY && panelH >= 5 && y < h-1 {
				ch = '↔'
			}
			a.screen.SetContent(borderX, y, ch, nil, st)
		}
	}
	// Draw pinned commit header card after sidebar border so its flush '├' tee junction is preserved.
	a.codeRows = a.codeRows[:0]
	a.linkHits = a.linkHits[:0]
	a.commitHdrBox = [4]int{}
	if pinH > 0 && a.commitMeta != nil {
		a.drawCommitHeaderCardSlice(diffX, topBodyY, diffW, pinH, 0, *a.commitMeta)
	}
	// Reserve 1 column on right edge for the vertical scrollbar when stream overflows.
	paneW := diffW
	a.syncInlineAgentLayout(paneW)
	showSB := a.maxDiffScroll(bodyH) > 0 && diffW > 20
	if showSB {
		paneW = diffW - 1
		a.syncInlineAgentLayout(paneW)
	}
	var wrap wrapGeometry
	if a.opts.Wrap {
		half := (paneW - 1) / 2
		wrap = wrapGeometry{unified: paneW - a.unifiedGutterWidth(paneW) - 2, left: a.splitSideCodeWidth(half, 0, true), right: a.splitSideCodeWidth(paneW-half-1, 0, false), tab: a.tabWidthForFile("")}
	}
	if a.layout.wrap != wrap {
		a.layout.wrap = wrap
		a.layout.rebuild(a.slots, a.useSplit(paneW), a.opts.HunkHeaders)
	}
	a.drawDiffPane(diffX, bodyY, paneW, bodyH)
	if showSB {
		a.drawScrollbar(diffX+paneW, bodyY, bodyH)
	}
	if a.agentRespOpen && !a.agentRespAnchored {
		a.drawAgentResponseOverlay(w, h)
	}
	if promptH > 0 {
		a.drawCommitPromptBar(w, h-1-promptH)
		anchorY := h - 1 - promptH
		if a.agentRespOpen && !a.agentRespAnchored && a.agentRespBox[1] > 0 {
			anchorY = a.agentRespBox[1]
		}
		if a.acpPermReq != nil {
			a.drawACPPermissionBar(w, anchorY)
		} else if a.commitPromptFocused {
			a.drawPromptSlashPopup(w, anchorY)
		}
	}
	a.drawFooter(w, h-1)

	if a.activeMenu != menuNone {
		a.drawMenuDropdown(w, h)
	}
	if a.showSearchModal {
		a.drawSearchModal(w, h)
	}
	if a.peekOpen {
		a.drawFilePeekOverlay(w, h)
	}
	if a.ctxMenuOpen {
		a.drawContextMenu(w, h)
	}
	if a.showAgentPicker {
		a.drawAgentPicker(w, h)
	}
	if a.showPalette {
		a.drawPalette(w, h)
	}
	if a.showHelp {
		a.drawHelpOverlay(w, h)
	}
	if a.inputMode != inputNone {
		a.drawInputBar(w, h-1)
	}
	a.lastAgesSig = a.computeVisibleAgesSig(a.currentNow())
	a.screen.Show()
	a.refreshHoverCursor()
}

func (a *App) sidebarWidth() int {
	if !a.showSidebar || a.width < 60 || a.sidebarCollapsed {
		return 0
	}
	if a.sidebarCustomW > 0 {
		minW := 20
		if a.showCommitsSidebar {
			minW = 24
		}
		maxW := max(minW, a.width-30)
		sw := a.sidebarCustomW
		if sw < minW {
			sw = minW
		}
		if sw > maxW {
			sw = maxW
		}
		if sw > a.width-30 {
			return 0
		}
		return sw
	}
	sw := a.width / 4
	if a.showCommitsSidebar {
		if sw < 32 {
			sw = 32
		}
		if sw > 48 {
			sw = 48
		}
	} else {
		if sw < 24 {
			sw = 24
		}
		if a.sidebarFilter != "" && len(a.filteredIndices()) == 0 && sw < 36 && a.width >= 72 {
			sw = 36
		}
		if sw > 42 {
			sw = 42
		}
	}
	if sw > a.width-30 {
		return 0
	}
	return sw
}

// sidebarBounds returns horizontal coordinates for the sidebar, divider, and diff pane.
func (a *App) sidebarBounds(w int) (sidebarX, borderX, diffX, diffW int) {
	if a.showSidebar && w >= 60 && a.sidebarCollapsed {
		return 0, 0, 1, w - 1
	}
	sw := a.sidebarWidth()
	if sw <= 0 {
		return 0, -1, 0, w
	}
	return 0, sw, sw + 1, w - sw - 1
}

func (a *App) useSplit(diffW int) bool {
	switch a.opts.Mode {
	case changeset.ModeSplit:
		return diffW >= 50
	case changeset.ModeUnified:
		return false
	default:
		// Both ModeSmart and legacy ModeAuto share the comfortable split width threshold.
		minW := a.opts.AutoSplitMinWidth
		if minW <= 0 {
			minW = 116
		}
		return diffW >= minW
	}
}

func (a *App) drawDiffPane(x, y, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	baseBG := a.codeSurface(a.theme.BG)
	baseSt := tcell.StyleDefault.Background(baseBG).Foreground(a.theme.FG)
	if len(a.slots) == 0 {
		for r := 0; r < h; r++ {
			fillRow(a.screen, x, y+r, w, baseSt)
		}
		msg := "No changes to review."
		if a.showCommitsSidebar && (a.commitsLoading || a.commitResolving || a.commitLoadCancel != nil) {
			msg = "Loading commit…"
		}
		drawText(a.screen, x+(w-len(msg))/2, y+h/2, x+w, msg, baseSt.Foreground(a.theme.Muted))
		a.lastVisMaxScrollX = 0
		a.lastVisPaneW = w
		a.lastVisSplit = false
		a.lastVisScrollY = a.scrollY
		a.lastVisLayoutSeq = a.layout.seq
		a.lastVisGutterSig = a.visGutterSig(w)
		a.lastVisRendered = true
		return
	}

	split := a.useSplit(w)
	a.hasRenderedDiff = true
	a.clampScroll(h)

	drawn := 0
	hdrH := a.streamCommitHeaderHeight()
	// Show rich commit header panel at top of stream (`gdiff show`), scrolling smoothly row by row.
	if hdrH > 0 && a.commitMeta != nil && a.scrollY < hdrH {
		drawn += a.drawCommitHeaderCardSlice(x, y+drawn, w, h-drawn, a.scrollY, *a.commitMeta)
	}
	streamRowIdx := a.scrollY - hdrH
	if streamRowIdx < 0 {
		streamRowIdx = 0
	}
	cursorMode := a.opts.CursorLine
	cursorMarked := cursorMode == "" || cursorMode == "off"
	a.renderingCursor = false
	a.gapHits = a.gapHits[:0]
	a.fileActionHits = a.fileActionHits[:0]
	a.fileBarHits = a.fileBarHits[:0]
	a.blameHits = a.blameHits[:0]
	if a.agentRespAnchored || !a.agentRespOpen {
		a.agentRespBtns = a.agentRespBtns[:0]
	}
	pngPreviewShown := false
	for drawn < h && streamRowIdx < a.layout.totalRows {
		fileIdx, localRow := a.layout.locate(streamRowIdx)
		slot := &a.slots[fileIdx]
		fileSplit := splitForFile(slot, split, a.layout.smart)
		sr := resolveStreamRow(slot, fileIdx, localRow, fileSplit, a.opts.HunkHeaders, a.layout.fileGap, a.layout.hunkGap)
		if sr.visualRows > 1 {
			streamRowIdx += sr.visualRows - 1
		}
		a.renderingCursor = false
		if !cursorMarked && (sr.kind == rowUnifiedLine || sr.kind == rowSplitLine || sr.kind == rowExpandedContext) {
			a.renderingCursor = true
			cursorMarked = true
		}

		switch sr.kind {
		case rowFileHeader:
			a.drawFileBar(x, y+drawn, w, slot)
			drawn++
			if sr.continuation == 0 && (a.opts.AgentNotes || len(a.notes) > 0) {
				for _, n := range a.notesForFile(slot.entry.Path) {
					if drawn >= h {
						break
					}
					drawn += a.drawNoteCard(x, y+drawn, w, h-drawn, n)
				}
			}

		case rowHunkHeader:
			hk := &slot.diff.Hunks[sr.hunkIdx]
			if sr.continuation == 0 && (a.opts.AgentNotes || len(a.notes) > 0) {
				for _, n := range a.notesForHunk(slot.entry.Path, sr.hunkIdx+1) {
					if drawn >= h {
						break
					}
					drawn += a.drawNoteCard(x, y+drawn, w, h-drawn, n)
				}
			}
			if drawn < h {
				a.drawHunkBarForFile(x, y+drawn, w, slotHLPath(slot), hk.Header)
				drawn++
			}

		case rowPlaceholder:
			st := tcell.StyleDefault.Background(baseBG).Foreground(a.theme.Muted)
			fillRow(a.screen, x, y+drawn, w, st)
			if sr.message != "" {
				drawText(a.screen, x+2, y+drawn, x+w, sr.message, st)
			}
			drawn++

		case rowMessage:
			st := tcell.StyleDefault.Background(baseBG).Foreground(a.theme.Muted)
			fillRow(a.screen, x, y+drawn, w, st)
			if strings.HasPrefix(sr.message, "◈ ") {
				cx := drawText(a.screen, x+2, y+drawn, x+w, "◈ ", st.Foreground(a.theme.Accent).Bold(true))
				drawText(a.screen, cx, y+drawn, x+w, strings.TrimPrefix(sr.message, "◈ "), st)
			} else {
				drawText(a.screen, x+2, y+drawn, x+w, sr.message, st)
			}
			if slot.diff != nil && slot.diff.Binary && (isPDFPath(slot.entry.Path) || isPDFPath(slot.entry.OldPath)) {
				a.fileBarHits = append(a.fileBarHits, fileBarHit{
					y:       y + drawn,
					startX:  x,
					endX:    x + w,
					fileIdx: fileIdx,
				})
			}
			drawn++
			if !pngPreviewShown && a.termCaps.KittyGraphics && slot.diff != nil && slot.diff.Binary && strings.HasSuffix(strings.ToLower(slot.entry.Path), ".png") {
				if fs, ok := a.screen.(*fastScreen); ok && fs.useRaw && h-drawn >= 4 && w > 12 {
					if pngData := a.loadSafePNG(slot.entry.Path); len(pngData) > 0 {
						cols := w - 4
						if cols > 60 {
							cols = 60
						}
						rows := h - drawn - 1
						if rows > 14 {
							rows = 14
						}
						if rows >= 2 {
							fs.placeKittyPNG(x+2, y+drawn, cols, rows, uint32(fileIdx+1), pngData)
							pngPreviewShown = true
						}
					}
				}
			}

		case rowCollapsedGap:
			if sr.hunkHeader != "" && sr.hunkIdx >= 0 {
				for _, n := range a.notesForHunk(slot.entry.Path, sr.hunkIdx+1) {
					if drawn >= h {
						break
					}
					drawn += a.drawNoteCard(x, y+drawn, w, h-drawn, n)
				}
			}
			if drawn < h {
				a.gapHits = append(a.gapHits, gapHit{y: y + drawn, fileIdx: sr.fileIdx, hunkIdx: sr.hunkIdx, action: sr.gapAct})
				a.drawCollapsedGapBar(x, y+drawn, w, fileSplit, slotHLPath(slot), sr)
				drawn++
			}

		case rowExpandedContext:
			oldNum := sr.oldLineIdx
			if oldNum == 0 && slot.entry.Status != changeset.StatusAdded && slot.entry.Status != changeset.StatusUntracked {
				oldNum = sr.lineIdx
			}
			isMD := a.opts.RenderMarkdown && isMarkdownFile(slot.entry.Path)
			if isMD {
				a.activeMDSlot = slot
				a.activeMDHunkIdx = sr.hunkIdx
				a.activeMDLineIdx = sr.lineIdx
				a.activeMDIsGap = true
			}
			hlPath := slotHLPath(slot)
			a.activeOldLexState, a.activeNewLexState = slot.gapLexState(a.hl, hlPath, sr.hunkIdx, sr.lineIdx)
			a.activeLexState = a.activeNewLexState
			if fileSplit {
				half := (w - 1) / 2
				rightX := x + half + 1
				rightW := w - half - 1
				divSt := tcell.StyleDefault.Background(baseBG).Foreground(a.theme.Border)
				a.screen.SetContent(x+half, y+drawn, '│', nil, divSt)
				a.drawSplitSide(x, y+drawn, half, hlPath, changeset.LineContext, oldNum, sr.message, nil, true, false)
				a.drawSplitSide(rightX, y+drawn, rightW, hlPath, changeset.LineContext, sr.lineIdx, sr.message, nil, false, false)
			} else {
				a.activeBlameSlot = slot
				a.drawUnifiedLine(x, y+drawn, w, hlPath, changeset.DiffLine{
					Kind: changeset.LineContext, OldNum: oldNum, NewNum: sr.lineIdx, Text: sr.message,
				}, nil)
				a.activeBlameSlot = nil
			}
			a.activeLexState = highlight.StateNormal
			a.activeOldLexState = highlight.StateNormal
			a.activeNewLexState = highlight.StateNormal
			a.activeMDSlot = nil
			a.activeMDIsGap = false
			drawn++

		case rowFileGap:
			fillRow(a.screen, x, y+drawn, w, baseSt)
			drawn++

		case rowInlineAgent:
			a.drawInlineAgentRow(x, y+drawn, w, sr.cardID, sr.lineIdx)
			drawn++

		case rowUnifiedLine:
			hk := &slot.diff.Hunks[sr.hunkIdx]
			ln := hk.Lines[sr.lineIdx]
			if sr.continuation == 0 && (a.opts.AgentNotes || len(a.notes) > 0) {
				side, num := "new", ln.NewNum
				if ln.Kind == changeset.LineDelete {
					side, num = "old", ln.OldNum
				}
				for _, n := range a.notesForLine(slot.entry.Path, side, num) {
					if drawn >= h {
						break
					}
					drawn += a.drawNoteCard(x, y+drawn, w, h-drawn, n)
				}
			}
			if drawn < h {
				isMD := a.opts.RenderMarkdown && isMarkdownFile(slot.entry.Path)
				if isMD {
					a.activeMDSlot = slot
					a.activeMDHunkIdx = sr.hunkIdx
					a.activeMDLineIdx = sr.lineIdx
					a.activeMDSplit = false
				}
				wordSpans := slot.getUnifiedWordDiff(sr.hunkIdx, sr.lineIdx, hk.Lines, isMD, paletteFromTheme(a.theme))
				hlPath := slotHLPath(slot)
				a.activeLexState = slot.unifiedLexState(a.hl, hlPath, sr.hunkIdx, sr.lineIdx)
				a.activeBlameSlot = slot
				if a.opts.Wrap {
					drawn += a.drawUnifiedLineWrapped(x, y+drawn, w, min(h-drawn, sr.visualRows), sr.continuation, hlPath, ln, wordSpans)
				} else {
					a.drawUnifiedLine(x, y+drawn, w, hlPath, ln, wordSpans)
					drawn++
				}
				a.activeLexState = highlight.StateNormal
				a.activeBlameSlot = nil
				a.activeMDSlot = nil
			}

		case rowSplitLine:
			hk := &slot.diff.Hunks[sr.hunkIdx]
			row := hk.SplitRows[sr.lineIdx]
			if sr.continuation == 0 && (a.opts.AgentNotes || len(a.notes) > 0) {
				seen := map[string]bool{}
				if row.HasNew {
					for _, n := range a.notesForLine(slot.entry.Path, "new", row.NewNum) {
						if drawn >= h {
							break
						}
						seen[n.ID+n.Summary] = true
						drawn += a.drawNoteCard(x, y+drawn, w, h-drawn, n)
					}
				}
				if row.HasOld {
					for _, n := range a.notesForLine(slot.entry.Path, "old", row.OldNum) {
						if drawn >= h || seen[n.ID+n.Summary] {
							continue
						}
						drawn += a.drawNoteCard(x, y+drawn, w, h-drawn, n)
					}
				}
			}
			if drawn < h {
				isMD := a.opts.RenderMarkdown && isMarkdownFile(slot.entry.Path)
				if isMD {
					a.activeMDSlot = slot
					a.activeMDHunkIdx = sr.hunkIdx
					a.activeMDSplit = true
				}
				var oldSpans, newSpans []changeset.Span
				if row.Paired {
					wp := slot.getWordDiff(sr.hunkIdx, sr.lineIdx, row, hk.Lines, isMD, paletteFromTheme(a.theme))
					oldSpans = wp.oldSpans
					newSpans = wp.newSpans
				}
				hlPath := slotHLPath(slot)
				a.activeOldLexState, a.activeNewLexState = slot.splitLexState(a.hl, hlPath, sr.hunkIdx, sr.lineIdx)
				if a.opts.Wrap {
					drawn += a.drawSplitLineWrapped(x, y+drawn, w, min(h-drawn, sr.visualRows), sr.continuation, hlPath, row, oldSpans, newSpans)
				} else {
					a.drawSplitLine(x, y+drawn, w, hlPath, row, oldSpans, newSpans)
					drawn++
				}
				a.activeLexState = highlight.StateNormal
				a.activeOldLexState = highlight.StateNormal
				a.activeNewLexState = highlight.StateNormal
				a.activeMDSlot = nil
			}
		}
		streamRowIdx++
	}
	for drawn < h {
		fillRow(a.screen, x, y+drawn, w, baseSt)
		drawn++
	}
	if !pngPreviewShown {
		if fs, ok := a.screen.(*fastScreen); ok {
			fs.clearKittyImage()
		}
	}
	a.applySelectionHighlight()
	a.renderingCursor = false
	visMax := 0
	for _, r := range a.codeRows {
		if !r.scrollable {
			continue
		}
		if ov := codeDisplayWidth(r.text, a.tabWidthForFile(r.filePath)) - (r.endX - r.startX); ov > visMax {
			visMax = ov
		}
	}
	a.lastVisMaxScrollX = visMax
	a.lastVisPaneW = w
	a.lastVisSplit = split
	a.lastVisScrollY = a.scrollY
	a.lastVisLayoutSeq = a.layout.seq
	a.lastVisGutterSig = a.visGutterSig(w)
	a.lastVisRendered = true
}

func (a *App) drawFileBar(x, y, w int, slot *fileSlot) {
	st := tcell.StyleDefault.Background(a.surface(a.theme.FileBarBG)).Foreground(a.theme.FileBarFG)
	fillRow(a.screen, x, y, w, st)
	e := slot.entry
	cx := x + 1
	chevStart := cx
	chev := "⌄ "
	if slot.collapsed {
		chev = "› "
	}
	cx = drawText(a.screen, cx, y, x+w-1, chev, st.Foreground(a.theme.Muted).Bold(false))
	a.fileActionHits = append(a.fileActionHits, fileActionHit{
		y:       y,
		startX:  chevStart - 1,
		endX:    cx,
		fileIdx: e.Index,
		action:  fileActCollapse,
	})
	switch e.Status {
	case changeset.StatusAdded:
		badgeSt := st.Background(a.theme.AddBG).Foreground(a.theme.AddFG).Bold(false)
		cx = drawText(a.screen, cx, y, x+w-1, "A", badgeSt)
		cx = drawText(a.screen, cx, y, x+w-1, " ", st)
	case changeset.StatusDeleted:
		badgeSt := st.Background(a.theme.DelBG).Foreground(a.theme.DelFG).Bold(false)
		cx = drawText(a.screen, cx, y, x+w-1, "D", badgeSt)
		cx = drawText(a.screen, cx, y, x+w-1, " ", st)
	default:
		cx = drawText(a.screen, cx, y, x+w-1, statusCodeSpace(e.Status), st.Foreground(a.statusColor(e.Status)))
	}
	path := formatEntryPath(e)
	showStatBar := !e.Binary && (e.Added > 0 || e.Deleted > 0) && w >= 64
	statsW := compactStatsWidth(e) + 1
	if showStatBar {
		statsW += 6 // " " + 5 GitHub diffstat blocks
	}
	covText, covFG := a.formatFileCovBadge(slot)
	proofText, proofFG := a.formatFileProofBadge(slot)
	genText := ""
	if e.Vendored {
		genText = "vendor"
	} else if e.Generated {
		genText = "gen"
	}
	if a.opts.Structural && !slot.entry.Binary && diff.SupportsStructuralDiff(slot.entry.Path) {
		if slot.structuralLoading {
			if proofText == "" {
				proofText, proofFG = "AST…", a.theme.Muted
			}
		} else if slot.structuralReady && slot.structuralDiff == nil {
			if proofText == "" {
				proofText, proofFG = "line", a.theme.Muted
			}
		}
	}
	badgeText := ""
	covW := 0
	if genText != "" {
		covW += len(genText) + 2
	}
	if covText != "" {
		badgeText = covText
		covW += textDisplayWidth(covText) + 2
	}
	if proofText != "" {
		covW += textDisplayWidth(proofText) + 2
	}
	// Reserve room right next to filename for clickable Copy (⧉) and Expand-all (↕ / ×) buttons.
	hasExpandable := !slot.collapsed && fileHasExpandableGaps(slot)
	btnReserve := 5 // "  ⧉  " (⧉ renders 2 cells wide in symbol fallback fonts)
	if hasExpandable {
		btnReserve = 7 // "  ⧉  ↕ "
	}
	maxPath := (x + w - 1) - cx - statsW - covW - btnReserve
	if maxPath < 4 && showStatBar {
		showStatBar = false
		statsW -= 6
		maxPath = (x + w - 1) - cx - statsW - covW - btnReserve
	}
	if maxPath < 4 {
		btnReserve = 0
		maxPath = (x + w - 1) - cx - statsW - covW
	}
	if maxPath > 4 {
		cx = drawEllipsizedLeft(a.screen, cx, y, cx+maxPath, path, maxPath, st)
	}
	barEndX := x + w - 1
	if btnReserve > 0 {
		btnSt := st.Foreground(a.theme.Muted).Bold(false)
		cx += 2
		copyStart := cx
		barEndX = copyStart - 1
		cx = drawText(a.screen, cx, y, x+w-1-statsW-covW, "⧉", btnSt)
		a.fileActionHits = append(a.fileActionHits, fileActionHit{
			y:       y,
			startX:  copyStart - 1,
			endX:    cx + 1,
			fileIdx: e.Index,
			action:  fileActCopy,
		})
		if hasExpandable {
			cx += 2
			expGlyph := "↕"
			expFG := a.theme.Muted
			if len(slot.expandedGaps) > 0 {
				expGlyph = "×"
				expFG = a.theme.Accent
			}
			expStart := cx
			cx = drawText(a.screen, cx, y, x+w-1-statsW-covW, expGlyph, btnSt.Foreground(expFG))
			a.fileActionHits = append(a.fileActionHits, fileActionHit{
				y:       y,
				startX:  expStart - 1,
				endX:    cx + 1,
				fileIdx: e.Index,
				action:  fileActExpand,
			})
		}
	}
	if barEndX > x {
		a.fileBarHits = append(a.fileBarHits, fileBarHit{
			y:       y,
			startX:  x,
			endX:    barEndX,
			fileIdx: e.Index,
		})
	}
	if (genText != "" || badgeText != "" || proofText != "") && (x+w-1-statsW-covW) > cx {
		bx := x + w - 1 - statsW - covW
		if genText != "" {
			bx = drawText(a.screen, bx, y, x+w-1-statsW, genText, st.Foreground(a.theme.Muted).Bold(false))
			if proofText != "" || badgeText != "" {
				bx += 2
			}
		}
		if proofText != "" {
			bx = drawText(a.screen, bx, y, x+w-1-statsW, proofText, st.Foreground(proofFG))
			if badgeText != "" {
				bx += 2
			}
		}
		if badgeText != "" {
			drawText(a.screen, bx, y, x+w-1-statsW, badgeText, st.Foreground(covFG))
		}
	}
	if slot.diff != nil && slot.diff.Binary && slot.diff.HasSizes {
		label, fg := formatBinaryDeltaBadge(slot.diff, a.theme)
		bw := textDisplayWidth(label)
		if x+w-1-bw > cx+1 {
			drawText(a.screen, x+w-1-bw, y, x+w-1, label, st.Bold(false).Foreground(fg))
			return
		}
	}
	drawRightStats(a.screen, x+w-1, y, e, st.Bold(false), a.theme, showStatBar)
}

func (a *App) drawHunkBar(x, y, w int, header string) {
	a.drawHunkBarForFile(x, y, w, "", header)
}

func (a *App) drawHunkBarForFile(x, y, w int, hlPath, header string) {
	fg := a.theme.HunkFG
	st := tcell.StyleDefault.Background(a.theme.HunkBG).Foreground(fg)
	fillRow(a.screen, x, y, w, st)
	expanded := expandTabs(header, a.opts.TabWidth)

	// Rich color-coded headers for difft AST hunks:
	//   ◈ OpenCL AST · kernel mha_f32_gqa_q8_0_paged_d128 · -3566,5 +3566,5
	if strings.HasPrefix(expanded, "◈ ") {
		parts := strings.Split(strings.TrimPrefix(expanded, "◈ "), " · ")
		if len(parts) >= 2 {
			langBadge := parts[0]
			rangeText := parts[len(parts)-1]
			sym := ""
			if len(parts) >= 3 {
				sym = strings.Join(parts[1:len(parts)-1], " · ")
			}
			rangeW := textDisplayWidth(rangeText)
			rightX := x + w - 1
			symMax := rightX
			if rangeText != "" && rangeW+6 < w {
				symMax = rightX - rangeW - 2
			}
			cx := drawText(a.screen, x+1, y, symMax, "◈ ", st.Foreground(a.theme.Accent).Bold(true))
			cx = drawText(a.screen, cx, y, symMax, langBadge, st.Foreground(a.theme.HunkFG).Bold(true))
			if sym != "" && cx+4 < symMax {
				cx = drawText(a.screen, cx, y, symMax, " · ", st.Foreground(a.theme.Muted))
				if kw, rest, ok := strings.Cut(sym, " "); ok && isASTSymbolKeyword(kw) {
					cx = drawText(a.screen, cx, y, symMax, kw+" ", st.Foreground(a.theme.RenFG).Bold(true))
					drawTextEllipRight(a.screen, cx, y, symMax, rest, st.Foreground(a.theme.FG).Bold(true))
				} else {
					drawTextEllipRight(a.screen, cx, y, symMax, sym, st.Foreground(a.theme.FG).Bold(true))
				}
			}
			if rangeText != "" && rangeW+6 < w {
				drawText(a.screen, rightX-rangeW, y, rightX, rangeText, st.Foreground(a.theme.Muted))
			}
			return
		}
	}

	// Rich color-coded headers for Go/JSON AST hunks:
	//   @@ -501 +501 @@ ~ modified func saveMetricsLedger
	if idx := strings.LastIndex(expanded, "@@"); idx >= 0 {
		rangePart := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(expanded[:idx]), ""), "@@"))
		label := strings.TrimSpace(expanded[idx+2:])
		var badge, rest string
		var badgeFG tcell.Color
		switch {
		case strings.HasPrefix(label, "⚡ signature "):
			badge, rest, badgeFG = "⚡ signature", strings.TrimSpace(label[len("⚡ signature"):]), a.theme.ModFG
		case strings.HasPrefix(label, "⇄ renamed "):
			badge, rest, badgeFG = "⇄ renamed", strings.TrimSpace(label[len("⇄ renamed"):]), a.theme.RenFG
		case strings.HasPrefix(label, "✦ added "):
			badge, rest, badgeFG = "✦ added", strings.TrimSpace(label[len("✦ added"):]), a.theme.AddFG
		case strings.HasPrefix(label, "✕ removed "):
			badge, rest, badgeFG = "✕ removed", strings.TrimSpace(label[len("✕ removed"):]), a.theme.DelFG
		case strings.HasPrefix(label, "~ modified "):
			badge, rest, badgeFG = "~ modified", strings.TrimSpace(label[len("~ modified"):]), a.theme.HunkFG
		case strings.HasPrefix(label, "~ "):
			badge, rest, badgeFG = "◈ "+strings.TrimSpace(label[len("~ "):]), "", a.theme.HunkFG
		}
		if badge != "" {
			rangeW := textDisplayWidth(rangePart)
			rightX := x + w - 1
			symMax := rightX
			if rangePart != "" && rangeW+8 < w {
				symMax = rightX - rangeW - 2
			}
			cx := drawText(a.screen, x+1, y, symMax, badge, st.Foreground(badgeFG).Bold(true))
			if rest != "" && cx+1 < symMax {
				cx = drawText(a.screen, cx, y, symMax, " ", st)
				if kw, name, ok := strings.Cut(rest, " "); ok && isASTSymbolKeyword(kw) {
					cx = drawText(a.screen, cx, y, symMax, kw+" ", st.Foreground(a.theme.RenFG).Bold(true))
					drawTextEllipRight(a.screen, cx, y, symMax, name, st.Foreground(a.theme.FG).Bold(true))
				} else {
					drawTextEllipRight(a.screen, cx, y, symMax, rest, st.Foreground(a.theme.FG).Bold(true))
				}
			}
			if rangePart != "" && rangeW+8 < w {
				drawText(a.screen, rightX-rangeW, y, rightX, rangePart, st.Foreground(a.theme.Muted))
			}
			return
		}
	}
	textX := x + 1
	if !a.currentSplit() {
		if gw := a.unifiedGutterWidth(w); gw > 0 && gw+10 < w {
			textX = x + gw + 2
		}
	}
	a.drawCleanHunkHeaderText(textX, y, x+w-1, hlPath, expanded, st)
}

func (a *App) unifiedGutterWidth(paneW int) int {
	gw := a.blameWidth(paneW)
	if a.opts.LineNumbers {
		gw += 10
	}
	if a.showCoverage && a.cov != nil {
		gw++
	}
	return gw
}

func numColWidth(num int) int {
	return max(4, uintWidth(num)) + 1
}

func (a *App) unifiedCodeWidth(paneW, oldNum, newNum int) int {
	gw := a.blameWidth(paneW)
	if a.opts.LineNumbers {
		gw += numColWidth(oldNum) + numColWidth(newNum)
	}
	if a.showCoverage && a.cov != nil {
		gw++
	}
	return paneW - gw - 2
}

func (a *App) splitSideCodeWidth(sideW, num int, isOld bool) int {
	gw := 0
	if a.opts.LineNumbers {
		gw += numColWidth(num)
	}
	if !isOld && a.showCoverage && a.cov != nil {
		gw++
	}
	return sideW - gw - 2
}

// drawCleanHunkHeaderText renders "@@ -a,b +c,d @@" in a calm muted tone and
// syntax-highlights any trailing enclosing-declaration context for hlPath.
func (a *App) drawCleanHunkHeaderText(x, y, maxX int, hlPath, hdr string, baseSt tcell.Style) int {
	if x >= maxX || hdr == "" {
		return x
	}
	if strings.HasPrefix(hdr, "@@") {
		if rel := strings.Index(hdr[2:], "@@"); rel >= 0 {
			splitAt := 2 + rel + 2
			if splitAt < len(hdr) && hdr[splitAt] == ' ' {
				splitAt++
			}
			cx := drawText(a.screen, x, y, maxX, hdr[:splitAt], baseSt.Foreground(a.theme.Muted))
			ctx := hdr[splitAt:]
			if ctx == "" || cx >= maxX {
				return cx
			}
			if hlPath != "" && !isMarkdownFile(hlPath) && !isASTHunkContextLabel(ctx) {
				return a.drawSyntaxContext(cx, y, maxX, hlPath, ctx, baseSt, mixRGB(a.theme.FG, a.theme.Muted, 25))
			}
			return drawText(a.screen, cx, y, maxX, ctx, baseSt.Foreground(a.theme.Muted))
		}
	}
	return drawText(a.screen, x, y, maxX, hdr, baseSt.Foreground(a.theme.Muted))
}

func isASTHunkContextLabel(ctx string) bool {
	t := strings.TrimLeft(ctx, " \t")
	return strings.HasPrefix(t, "~ ") ||
		strings.HasPrefix(t, "⚡ ") ||
		strings.HasPrefix(t, "⇄ ") ||
		strings.HasPrefix(t, "✦ ") ||
		strings.HasPrefix(t, "✕ ")
}

func isAssemblyFile(filePath string) bool {
	switch fileExtLower(filePath) {
	case ".s", ".asm", ".nasm", ".ptx", ".sass":
		return true
	}
	return false
}

func (a *App) tabWidthForFile(filePath string) int {
	tabW := a.opts.TabWidth
	if tabW < 1 {
		tabW = 4
	}
	if tabW == 4 && isAssemblyFile(filePath) {
		return 8
	}
	return tabW
}

func (a *App) effectiveTabWidth() int {
	if a.activeTabW > 0 {
		return a.activeTabW
	}
	if a.opts.TabWidth >= 1 {
		return a.opts.TabWidth
	}
	return 4
}

func isASTSymbolKeyword(kw string) bool {
	switch kw {
	case "kernel", "fn", "func", "type", "var", "const", "struct", "class", "enum", "def", "impl":
		return true
	}
	return false
}

func (a *App) drawCollapsedGapBar(x, y, w int, split bool, hlPath string, sr streamRow) {
	barSt := tcell.StyleDefault.Background(a.surface(a.theme.HunkBG)).Foreground(a.theme.Muted)
	fillRow(a.screen, x, y, w, barSt)

	btnBG := a.theme.HunkBtnBG
	if btnBG == 0 {
		btnBG = a.theme.SidebarSel
	}
	btnFG := a.theme.FG
	if a.theme.Name == "github-dark-default" {
		btnFG = a.theme.Muted
	}
	btnSt := tcell.StyleDefault.Background(btnBG).Foreground(btnFG).Bold(true)

	glyph := "↕"
	switch sr.gapAct {
	case gapActUp:
		glyph = "⇡"
	case gapActDown:
		glyph = "⇣"
	case gapActCollapse:
		glyph = "×"
	default:
		switch sr.gap {
		case gapTop:
			glyph = "⇡"
		case gapBottom:
			glyph = "⇣"
		}
		if sr.gapExpanded {
			glyph = "×"
		}
	}

	if split {
		half := (w - 1) / 2
		gutterW := 5
		if !a.opts.LineNumbers {
			gutterW = 3
		}
		if gutterW > half/2 {
			gutterW = 3
		}
		fillRow(a.screen, x, y, gutterW, btnSt)
		gx := x + (gutterW-1)/2
		for _, r := range glyph {
			a.screen.SetContent(gx, y, r, nil, btnSt)
			break
		}
		splitMsg := sr.message
		codeX := x + gutterW + 2
		if !a.opts.LineNumbers {
			codeX = x + gutterW + 1
		}
		if codeX < x+w {
			nx := codeX
			if splitMsg != "" {
				nx = drawText(a.screen, nx, y, x+w, splitMsg, barSt)
			}
			if sr.hunkHeader != "" && nx+5 < x+w {
				if splitMsg != "" {
					nx = drawText(a.screen, nx, y, x+w, "  ·  ", barSt.Foreground(a.theme.Border))
				}
				a.drawCleanHunkHeaderText(nx, y, x+w, hlPath, expandTabs(sr.hunkHeader, a.opts.TabWidth), barSt)
			}
		}
		return
	}

	gw := a.unifiedGutterWidth(w)
	gutterW := gw
	labelX := x + gw + 2
	if gw == 0 {
		gutterW = 4
		labelX = x + 6
	}
	if gutterW > w/3 {
		gutterW = 3
		labelX = x + 5
	}
	fillRow(a.screen, x, y, gutterW, btnSt)
	gx := x + (gutterW-1)/2
	for _, r := range glyph {
		a.screen.SetContent(gx, y, r, nil, btnSt)
		break
	}
	if labelX < x+w-1 {
		nx := labelX
		if sr.message != "" {
			nx = drawText(a.screen, nx, y, x+w-1, sr.message, barSt)
		}
		if sr.hunkHeader != "" && nx+5 < x+w-1 {
			if sr.message != "" {
				nx = drawText(a.screen, nx, y, x+w-1, "  ·  ", barSt.Foreground(a.theme.Border))
			}
			a.drawCleanHunkHeaderText(nx, y, x+w-1, hlPath, expandTabs(sr.hunkHeader, a.opts.TabWidth), barSt)
		}
	}
}

func (a *App) drawUnifiedLine(x, y, w int, filePath string, ln changeset.DiffLine, wordSpans []changeset.Span) {
	a.activeTabW = a.tabWidthForFile(filePath)
	defer func() { a.activeTabW = 0 }()
	fg, bg, sign := a.lineColors(ln.Kind)
	gutterBG, gutterFG := a.lineGutterColors(ln.Kind)
	numSt := tcell.StyleDefault.Background(gutterBG).Foreground(gutterFG)
	signBg := gutterBG
	if a.renderingCursor {
		if a.opts.CursorLine == "row" && ln.Kind == changeset.LineContext {
			bg = a.theme.SidebarAct
			signBg = bg
			numSt = numSt.Background(bg)
		}
		numSt = numSt.Foreground(a.theme.Accent).Bold(true)
	}
	rowSt := tcell.StyleDefault.Background(bg).Foreground(fg)
	fillRow(a.screen, x, y, w, rowSt)

	cx := x
	if bw := a.blameWidth(w); bw > 0 {
		cx = a.drawBlameCell(cx, y, x+w, a.activeBlameSlot, ln, numSt)
	}
	if a.opts.LineNumbers {
		cx = drawPairGutter(a.screen, cx, y, x+w, ln.OldNum, ln.NewNum, numSt)
	}
	signSt := tcell.StyleDefault.Background(signBg).Foreground(a.theme.Muted)
	if a.showCoverage && a.cov != nil {
		a.screen.SetContent(cx, y, ' ', nil, signSt)
		if r, cfg, ok := a.coverageGutterRune(filePath, ln.Kind, ln.NewNum); ok {
			a.screen.SetContent(cx, y, r, nil, signSt.Foreground(cfg))
		}
		cx++
	}
	signFg := a.theme.Muted
	switch ln.Kind {
	case changeset.LineAdd:
		signFg = a.theme.AddGutterFG
	case changeset.LineDelete:
		signFg = a.theme.DelGutterFG
	}
	side := sideForLine(ln.Kind)
	num := lineNumForKind(ln)
	if a.showMoved && a.movedLines[diff.MovedLineKey{File: filePath, Side: side, Line: num}] && (ln.Kind == changeset.LineAdd || ln.Kind == changeset.LineDelete) {
		sign = "↪ "
		signFg = a.theme.Accent
	}
	cx = drawText(a.screen, cx, y, x+w, sign, signSt.Foreground(signFg))

	codeW := x + w - cx
	if codeW <= 0 {
		return
	}
	renderText, synSpans, mdRendered, mdLinks := a.prepareCodeLine(filePath, ln.Text)
	displayText, synSpans := appendEOFMarker(renderText, synSpans, ln.NoNewline, a.theme.Muted)
	var wdBuf [3]wordOverlay
	wd := wdBuf[:0]
	if len(wordSpans) > 0 {
		strongBG := a.theme.AddStrongBG
		if ln.Kind == changeset.LineDelete {
			strongBG = a.theme.DelStrongBG
		}
		wd = append(wd, wordOverlay{spans: wordSpans, bg: strongBG, fg: a.wordDiffFG(), isWordDiff: true})
	}
	if !mdRendered && len(a.highlights) > 0 {
		wd = append(wd, a.highlightOverlaysForLine(filePath, side, num, ln.Text)...)
	}
	if a.sel.selectedWord != "" {
		if occ := findWholeWordOccurrences(renderText, a.sel.selectedWord); len(occ) > 0 {
			wd = append(wd, wordOverlay{spans: occ, bg: a.theme.InfoBG, fg: tcell.ColorDefault})
		}
	}
	if mdRendered && len(mdLinks) > 0 {
		a.recordPrecomputedLinksRange(cx, y, codeW, a.scrollX, renderText, 0, len(renderText), mdLinks)
		a.activeMDLinks = mdLinks
	} else {
		a.activeMDLinks = nil
	}
	if a.termCaps.Undercurl && len(a.notes) > 0 {
		if ulc := a.noteUndercurlColor(filePath, side, num); ulc != tcell.ColorDefault {
			rowSt = rowSt.Underline(tcell.UnderlineStyleCurly, ulc)
		}
	}
	a.activeMDRendered = mdRendered
	a.drawCodeSlice(cx, y, codeW, displayText, a.scrollX, rowSt, bg, synSpans, wd)
	a.recordCodeRowMeta(y, cx, codeW, selSideUnified, filePath, num, renderText, a.scrollX)
	if n := len(a.codeRows); n > 0 && a.codeRows[n-1].y == y && a.codeRows[n-1].startX == cx {
		a.codeRows[n-1].kind = ln.Kind
		a.codeRows[n-1].scrollable = true
	}
	a.activeMDLinks = nil
	a.activeMDRendered = false
}

func (a *App) drawUnifiedLineWrapped(x, y, w, maxH, skip int, filePath string, ln changeset.DiffLine, wordSpans []changeset.Span) int {
	a.activeTabW = a.tabWidthForFile(filePath)
	defer func() { a.activeTabW = 0 }()
	fg, bg, sign := a.lineColors(ln.Kind)
	gutterBG, gutterFG := a.lineGutterColors(ln.Kind)
	rowSt := tcell.StyleDefault.Background(bg).Foreground(fg)
	gutterSt := tcell.StyleDefault.Background(gutterBG).Foreground(gutterFG)
	blameW := a.blameWidth(w)
	gutterW := 0
	if a.opts.LineNumbers {
		gutterW = 10
	}
	covW := 0
	if a.showCoverage && a.cov != nil {
		covW = 1
	}
	codeX := x + blameW + gutterW + covW + 2
	codeW := w - blameW - gutterW - covW - 2
	if codeW < 8 {
		a.drawUnifiedLine(x, y, w, filePath, ln, wordSpans)
		return 1
	}
	renderText, synSpans, mdRendered, mdLinks := a.prepareCodeLine(filePath, ln.Text)
	displayText, synSpans := appendEOFMarker(renderText, synSpans, ln.NoNewline, a.theme.Muted)
	var wd []wordOverlay
	if len(wordSpans) > 0 {
		strongBG := a.theme.AddStrongBG
		if ln.Kind == changeset.LineDelete {
			strongBG = a.theme.DelStrongBG
		}
		wd = append(wd, wordOverlay{spans: wordSpans, bg: strongBG, fg: a.wordDiffFG(), isWordDiff: true})
	}
	if a.sel.selectedWord != "" {
		if occ := findWholeWordOccurrences(renderText, a.sel.selectedWord); len(occ) > 0 {
			wd = append(wd, wordOverlay{spans: occ, bg: a.theme.InfoBG, fg: tcell.ColorDefault})
		}
	}
	chunks := wrapLineOffsets(displayText, codeW, a.effectiveTabWidth())
	rows := len(chunks)
	rows = max(0, min(maxH, rows-skip))
	for i := skip; i < skip+rows; i++ {
		ry := y + i - skip
		fillRow(a.screen, x, ry, w, rowSt)
		if gutterW+covW+2+blameW > 0 {
			fillRow(a.screen, x, ry, blameW+gutterW+covW+2, gutterSt)
		}
		if i == 0 {
			cx := x
			if blameW > 0 {
				cx = a.drawBlameCell(cx, ry, x+w, a.activeBlameSlot, ln, gutterSt)
			}
			if a.opts.LineNumbers {
				cx = drawPairGutter(a.screen, cx, ry, x+w, ln.OldNum, ln.NewNum, gutterSt)
			}
			if covW > 0 {
				if r, cfg, ok := a.coverageGutterRune(filePath, ln.Kind, ln.NewNum); ok {
					a.screen.SetContent(cx, ry, r, nil, gutterSt.Foreground(cfg))
				}
				cx++
			}
			signFg := a.theme.Muted
			switch ln.Kind {
			case changeset.LineAdd:
				signFg = a.theme.AddFG
			case changeset.LineDelete:
				signFg = a.theme.DelFG
			}
			drawText(a.screen, cx, ry, x+w, sign, gutterSt.Foreground(signFg))
		} else {
			drawText(a.screen, x+blameW+gutterW+covW, ry, x+w, "↳ ", gutterSt.Foreground(a.theme.Muted))
		}
		if mdRendered && len(mdLinks) > 0 && chunks[i].Start < len(renderText) {
			a.recordPrecomputedLinksRange(codeX, ry, codeW, 0, renderText, chunks[i].Start, min(chunks[i].End, len(renderText)), mdLinks)
		}
		a.activeMDRendered = mdRendered
		a.drawCodeByteRange(codeX, ry, codeW, displayText, chunks[i].Start, chunks[i].End, rowSt, bg, synSpans, wd)
		a.activeMDRendered = false
		copyStart := min(chunks[i].Start, len(renderText))
		copyEnd := min(chunks[i].End, len(renderText))
		a.recordCodeRowMeta(ry, codeX, codeW, selSideUnified, filePath, lineNumForKind(ln), renderText[copyStart:copyEnd], 0)
		a.codeRows[len(a.codeRows)-1].kind = ln.Kind
	}
	return rows
}

func (a *App) drawSplitLine(x, y, w int, filePath string, row changeset.SplitRow, oldDiff, newDiff []changeset.Span) {
	half := (w - 1) / 2
	rightX := x + half + 1
	rightW := w - half - 1

	// Divider
	divSt := tcell.StyleDefault.Background(a.codeSurface(a.theme.BG)).Foreground(a.theme.Border)
	a.screen.SetContent(x+half, y, '│', nil, divSt)

	emptySt := tcell.StyleDefault.Background(a.codeSurface(a.theme.EmptyBG)).Foreground(a.theme.Muted)
	// Left side (old)
	if row.HasOld {
		a.drawSplitSide(x, y, half, filePath, row.OldKind, row.OldNum, row.OldText, oldDiff, true, row.OldNoNewline)
	} else {
		fillRow(a.screen, x, y, half, emptySt)
	}

	// Right side (new)
	if row.HasNew {
		a.drawSplitSide(rightX, y, rightW, filePath, row.NewKind, row.NewNum, row.NewText, newDiff, false, row.NewNoNewline)
	} else {
		fillRow(a.screen, rightX, y, rightW, emptySt)
	}
}

func (a *App) drawSplitLineWrapped(x, y, w, maxH, skip int, filePath string, row changeset.SplitRow, oldDiff, newDiff []changeset.Span) int {
	a.activeTabW = a.tabWidthForFile(filePath)
	defer func() { a.activeTabW = 0 }()
	half := (w - 1) / 2
	rightX := x + half + 1
	rightW := w - half - 1
	gutterW := 0
	if a.opts.LineNumbers {
		gutterW = 5
	}
	leftCodeW := half - gutterW - 2
	covW := 0
	if a.showCoverage && a.cov != nil {
		covW = 1
	}
	rightCodeW := rightW - gutterW - covW - 2
	if leftCodeW < 6 || rightCodeW < 6 {
		a.drawSplitLine(x, y, w, filePath, row, oldDiff, newDiff)
		return 1
	}

	var oldText, newText string
	var oldDisplay, newDisplay string
	var oldSyn, newSyn []highlight.Span
	var oldMD, newMD bool
	var oldLinks, newLinks []lineLink
	var leftChunks, rightChunks []changeset.Span
	if row.HasOld {
		a.activeMDSplitOld = true
		a.activeMDSplitNum = row.OldNum
		a.activeLexState = a.activeOldLexState
		oldText, oldSyn, oldMD, oldLinks = a.prepareCodeLine(filePath, row.OldText)
		oldDisplay, oldSyn = appendEOFMarker(oldText, oldSyn, row.OldNoNewline, a.theme.Muted)
		leftChunks = wrapLineOffsets(oldDisplay, leftCodeW, a.effectiveTabWidth())
	}
	if row.HasNew {
		a.activeMDSplitOld = false
		a.activeMDSplitNum = row.NewNum
		a.activeLexState = a.activeNewLexState
		newText, newSyn, newMD, newLinks = a.prepareCodeLine(filePath, row.NewText)
		newDisplay, newSyn = appendEOFMarker(newText, newSyn, row.NewNoNewline, a.theme.Muted)
		rightChunks = wrapLineOffsets(newDisplay, rightCodeW, a.effectiveTabWidth())
	}
	rows := len(leftChunks)
	if len(rightChunks) > rows {
		rows = len(rightChunks)
	}
	if rows == 0 {
		rows = 1
	}
	rows = max(0, min(maxH, rows-skip))
	divSt := tcell.StyleDefault.Background(a.codeSurface(a.theme.BG)).Foreground(a.theme.Border)

	for i := skip; i < skip+rows; i++ {
		ry := y + i - skip
		a.screen.SetContent(x+half, ry, '│', nil, divSt)
		if row.HasOld && i < len(leftChunks) {
			if oldMD && len(oldLinks) > 0 && leftChunks[i].Start < len(oldText) {
				a.recordPrecomputedLinksRange(x+gutterW+2, ry, leftCodeW, 0, oldText, leftChunks[i].Start, min(leftChunks[i].End, len(oldText)), oldLinks)
			}
			a.activeMDRendered = oldMD
			a.drawSplitSideChunk(x, ry, half, filePath, row.OldKind, row.OldNum, oldDisplay, oldText, leftChunks[i], oldSyn, oldDiff, i == 0, true)
			a.activeMDRendered = false
		} else {
			bg := a.codeSurface(a.theme.EmptyBG)
			if row.HasOld {
				_, bg, _ = a.lineColors(row.OldKind)
			}
			fillRow(a.screen, x, ry, half, tcell.StyleDefault.Background(bg))
		}
		if row.HasNew && i < len(rightChunks) {
			if newMD && len(newLinks) > 0 && rightChunks[i].Start < len(newText) {
				a.recordPrecomputedLinksRange(rightX+gutterW+covW+2, ry, rightCodeW, 0, newText, rightChunks[i].Start, min(rightChunks[i].End, len(newText)), newLinks)
			}
			a.activeMDRendered = newMD
			a.drawSplitSideChunk(rightX, ry, rightW, filePath, row.NewKind, row.NewNum, newDisplay, newText, rightChunks[i], newSyn, newDiff, i == 0, false)
			a.activeMDRendered = false
		} else {
			bg := a.codeSurface(a.theme.EmptyBG)
			if row.HasNew {
				_, bg, _ = a.lineColors(row.NewKind)
			}
			fillRow(a.screen, rightX, ry, rightW, tcell.StyleDefault.Background(bg))
		}
	}
	return rows
}

func (a *App) drawSplitSide(x, y, w int, filePath string, kind changeset.LineKind, num int, text string, wordSpans []changeset.Span, isOld, noNewline bool) {
	a.activeTabW = a.tabWidthForFile(filePath)
	defer func() { a.activeTabW = 0 }()
	fg, bg, sign := a.lineColors(kind)
	gutterBG, gutterFG := a.lineGutterColors(kind)
	numSt := tcell.StyleDefault.Background(gutterBG).Foreground(gutterFG)
	signBg := gutterBG
	if a.renderingCursor {
		if a.opts.CursorLine == "row" && kind == changeset.LineContext {
			bg = a.theme.SidebarAct
			signBg = bg
			numSt = numSt.Background(bg)
		}
		numSt = numSt.Foreground(a.theme.Accent).Bold(true)
	}
	rowSt := tcell.StyleDefault.Background(bg).Foreground(fg)
	fillRow(a.screen, x, y, w, rowSt)

	cx := x
	if a.opts.LineNumbers {
		cx = drawNum4Space(a.screen, cx, y, x+w, num, numSt)
	}
	signSt := tcell.StyleDefault.Background(signBg).Foreground(a.theme.Muted)
	if !isOld && a.showCoverage && a.cov != nil {
		a.screen.SetContent(cx, y, ' ', nil, signSt)
		if r, fg, ok := a.coverageGutterRune(filePath, kind, num); ok {
			a.screen.SetContent(cx, y, r, nil, signSt.Foreground(fg))
		}
		cx++
	}
	signFg := a.theme.Muted
	switch kind {
	case changeset.LineAdd:
		signFg = a.theme.AddGutterFG
	case changeset.LineDelete:
		signFg = a.theme.DelGutterFG
	}
	side := "new"
	if isOld {
		side = "old"
	}
	if a.showMoved && a.movedLines[diff.MovedLineKey{File: filePath, Side: side, Line: num}] && (kind == changeset.LineAdd || kind == changeset.LineDelete) {
		sign = "↪ "
		signFg = a.theme.Accent
	}
	cx = drawText(a.screen, cx, y, x+w, sign, signSt.Foreground(signFg))
	codeW := x + w - cx
	if codeW <= 0 {
		return
	}
	strongBG := a.theme.AddStrongBG
	if isOld {
		strongBG = a.theme.DelStrongBG
	}
	a.activeMDSplitOld = isOld
	if isOld {
		a.activeLexState = a.activeOldLexState
	} else {
		a.activeLexState = a.activeNewLexState
	}
	a.activeMDSplitNum = num
	renderText, synSpans, mdRendered, mdLinks := a.prepareCodeLine(filePath, text)
	displayText, synSpans := appendEOFMarker(renderText, synSpans, noNewline, a.theme.Muted)
	var wdBuf [3]wordOverlay
	wd := wdBuf[:0]
	if len(wordSpans) > 0 {
		wd = append(wd, wordOverlay{spans: wordSpans, bg: strongBG, fg: a.wordDiffFG(), isWordDiff: true})
	}
	if !mdRendered && len(a.highlights) > 0 {
		wd = append(wd, a.highlightOverlaysForLine(filePath, side, num, text)...)
	}
	if a.sel.selectedWord != "" {
		if occ := findWholeWordOccurrences(renderText, a.sel.selectedWord); len(occ) > 0 {
			wd = append(wd, wordOverlay{spans: occ, bg: a.theme.InfoBG, fg: tcell.ColorDefault})
		}
	}
	if mdRendered && len(mdLinks) > 0 {
		a.recordPrecomputedLinksRange(cx, y, codeW, a.scrollX, renderText, 0, len(renderText), mdLinks)
		a.activeMDLinks = mdLinks
	} else {
		a.activeMDLinks = nil
	}
	if a.termCaps.Undercurl && len(a.notes) > 0 {
		if ulc := a.noteUndercurlColor(filePath, side, num); ulc != tcell.ColorDefault {
			rowSt = rowSt.Underline(tcell.UnderlineStyleCurly, ulc)
		}
	}
	a.activeMDRendered = mdRendered
	a.drawCodeSlice(cx, y, codeW, displayText, a.scrollX, rowSt, bg, synSpans, wd)
	sideCode := selSideRight
	if isOld {
		sideCode = selSideLeft
	}
	a.recordCodeRowMeta(y, cx, codeW, sideCode, filePath, num, renderText, a.scrollX)
	if n := len(a.codeRows); n > 0 && a.codeRows[n-1].y == y && a.codeRows[n-1].startX == cx {
		a.codeRows[n-1].kind = kind
		a.codeRows[n-1].scrollable = true
	}
	a.activeMDLinks = nil
	a.activeMDRendered = false
}

func (a *App) drawSplitSideChunk(x, y, w int, filePath string, kind changeset.LineKind, num int, displayText, copyText string, chunk changeset.Span, synSpans []highlight.Span, wordSpans []changeset.Span, showGutter, isOld bool) {
	fg, bg, sign := a.lineColors(kind)
	gutterBG, gutterFG := a.lineGutterColors(kind)
	rowSt := tcell.StyleDefault.Background(bg).Foreground(fg)
	gutterSt := tcell.StyleDefault.Background(gutterBG).Foreground(gutterFG)
	fillRow(a.screen, x, y, w, rowSt)

	cx := x
	if a.opts.LineNumbers {
		if showGutter {
			cx = drawNum4Space(a.screen, cx, y, x+w, num, gutterSt)
		} else {
			cx = drawText(a.screen, cx, y, x+w, "     ", gutterSt)
		}
	}
	if !isOld && a.showCoverage && a.cov != nil {
		a.screen.SetContent(cx, y, ' ', nil, gutterSt)
		if showGutter {
			if r, cfg, ok := a.coverageGutterRune(filePath, kind, num); ok {
				a.screen.SetContent(cx, y, r, nil, gutterSt.Foreground(cfg))
			}
		}
		cx++
	}
	if showGutter {
		signFg := a.theme.Muted
		switch kind {
		case changeset.LineAdd:
			signFg = a.theme.AddFG
		case changeset.LineDelete:
			signFg = a.theme.DelFG
		}
		cx = drawText(a.screen, cx, y, x+w, sign, gutterSt.Foreground(signFg))
	} else {
		drawText(a.screen, cx, y, x+w, "↳ ", gutterSt.Foreground(a.theme.Muted))
		cx += 2
	}
	codeW := x + w - cx
	if codeW <= 0 {
		return
	}
	strongBG := a.theme.AddStrongBG
	if isOld {
		strongBG = a.theme.DelStrongBG
	}
	var wd []wordOverlay
	if len(wordSpans) > 0 {
		wd = append(wd, wordOverlay{spans: wordSpans, bg: strongBG, fg: a.wordDiffFG(), isWordDiff: true})
	}
	if a.sel.selectedWord != "" {
		if occ := findWholeWordOccurrences(copyText, a.sel.selectedWord); len(occ) > 0 {
			wd = append(wd, wordOverlay{spans: occ, bg: a.theme.InfoBG, fg: tcell.ColorDefault})
		}
	}
	a.drawCodeByteRange(cx, y, codeW, displayText, chunk.Start, chunk.End, rowSt, bg, synSpans, wd)
	sideCode := selSideRight
	if isOld {
		sideCode = selSideLeft
	}
	copyStart := min(chunk.Start, len(copyText))
	copyEnd := min(chunk.End, len(copyText))
	a.recordCodeRowMeta(y, cx, codeW, sideCode, filePath, num, copyText[copyStart:copyEnd], 0)
	a.codeRows[len(a.codeRows)-1].kind = kind
}

func appendEOFMarker(text string, syn []highlight.Span, noNewline bool, mutedFG tcell.Color) (string, []highlight.Span) {
	if !noNewline {
		return text, syn
	}
	out := lineWithEOF(text, true)
	// Clone before appending so cached syntax span slices are never mutated.
	cp := make([]highlight.Span, len(syn), len(syn)+1)
	copy(cp, syn)
	cp = append(cp, highlight.Span{
		Start:  len(text),
		End:    len(out),
		FG:     mutedFG,
		Italic: true,
	})
	return out, cp
}

type wordOverlay struct {
	spans      []changeset.Span
	bg         tcell.Color
	fg         tcell.Color
	isWordDiff bool
}

func (a *App) wordDiffFG() tcell.Color {
	if a.theme.Light {
		return a.theme.FG
	}
	return a.theme.HeaderFG
}

func (a *App) prepareCodeLine(filePath, text string) (renderText string, synSpans []highlight.Span, mdRendered bool, mdLinks []lineLink) {
	if a.opts.RenderMarkdown && isMarkdownFile(filePath) {
		pal := paletteFromTheme(a.theme)
		if a.activeMDSlot != nil && a.activeMDIsGap {
			if isTableLine(text) {
				if w := a.activeMDSlot.gapMDTableWidths(a.activeMDHunkIdx, a.activeMDLineIdx); len(w) > 0 {
					indent, trimmed := splitMDIndent(text)
					if isTableSeparator(trimmed) {
						out := renderMarkdownTableSep(indent, trimmed, w, pal)
						return out, []highlight.Span{{Start: len(indent), End: len(out), FG: pal.Muted}}, true, nil
					}
					renderText, synSpans, mdLinks = renderMarkdownTableRow(indent, trimmed, w, false, pal)
					return renderText, synSpans, true, mdLinks
				}
			}
		} else if a.activeMDSlot != nil && a.activeMDSlot.diff != nil &&
			a.activeMDHunkIdx >= 0 && a.activeMDHunkIdx < len(a.activeMDSlot.diff.Hunks) {
			hk := a.activeMDSlot.diff.Hunks[a.activeMDHunkIdx]
			rh := a.activeMDSlot.getRenderedMDHunk(a.activeMDHunkIdx, hk, a.theme.Name, pal, a.hl)
			if a.activeMDSplit {
				if a.activeMDSplitOld {
					if m, ok := rh.oldByLine[a.activeMDSplitNum]; ok && a.activeMDSplitNum > 0 {
						return m.text, m.spans, true, m.links
					}
				} else {
					if m, ok := rh.newByLine[a.activeMDSplitNum]; ok && a.activeMDSplitNum > 0 {
						return m.text, m.spans, true, m.links
					}
				}
			} else if a.activeMDLineIdx >= 0 && a.activeMDLineIdx < len(rh.byIdx) {
				m := rh.byIdx[a.activeMDLineIdx]
				return m.text, m.spans, true, m.links
			}
		}
		renderText, synSpans, mdLinks = renderMarkdownLine(text, pal)
		return renderText, synSpans, true, mdLinks
	}
	spans, _ := a.hl.LineState(filePath, text, a.activeLexState)
	return text, spans, false, nil
}

func slotHLPath(slot *fileSlot) string {
	p := slot.entry.Path
	override := slot.entry.LanguageOverride
	if slot.resolvedHLPath != "" && slot.resolvedHLDiff == slot.diff && slot.resolvedHLOverride == override {
		return slot.resolvedHLPath
	}
	if slot.diff == nil || len(slot.diff.Hunks) == 0 {
		res := highlight.ResolvePathWithContent(p, override, nil)
		slot.resolvedHLPath = res
		slot.resolvedHLDiff = slot.diff
		slot.resolvedHLOverride = override
		return res
	}

	var sample [28]string
	n := 0
	hk0 := &slot.diff.Hunks[0]
	nearTop := hk0.NewStart <= 10 || hk0.OldStart <= 10
	ext := strings.ToLower(filepath.Ext(p))
	needsHeuristics := ext == ".sass" || ext == ".mod" || ext == ".m" || ext == ".v" || ext == ".pl" || ext == ".pm" || ext == ".inc"
	if nearTop || needsHeuristics {
		for _, ln := range hk0.Lines {
			if ln.Kind == changeset.LineDelete && hk0.NewCount > 0 {
				continue
			}
			// If extensionless without override, line 1 must actually be line 1 for a `#!` shebang.
			if ext == "" && n == 0 && !nearTop {
				break
			}
			txt := ln.Text
			if n == 0 && strings.HasPrefix(txt, "#!") {
				lineNo := ln.NewNum
				if ln.Kind == changeset.LineDelete {
					lineNo = ln.OldNum
				}
				if lineNo > 1 {
					// Prevent a `#!` on line > 1 (e.g. inside a heredoc) from being treated as a line-1 shebang.
					txt = " " + txt
				}
			}
			sample[n] = txt
			n++
			if n == 24 {
				break
			}
		}
	}
	// Include last lines of the final hunk so bottom-of-file Vim modelines are caught too.
	if len(slot.diff.Hunks) > 0 && n < len(sample) {
		lastHk := &slot.diff.Hunks[len(slot.diff.Hunks)-1]
		start := max(0, len(lastHk.Lines)-4)
		for i := start; i < len(lastHk.Lines) && n < len(sample); i++ {
			ln := lastHk.Lines[i]
			if ln.Kind == changeset.LineDelete && lastHk.NewCount > 0 {
				continue
			}
			txt := ln.Text
			if n == 0 && strings.HasPrefix(txt, "#!") {
				lineNo := ln.NewNum
				if ln.Kind == changeset.LineDelete {
					lineNo = ln.OldNum
				}
				if lineNo > 1 {
					txt = " " + txt
				}
			}
			sample[n] = txt
			n++
		}
	}

	res := highlight.ResolvePathWithContent(p, override, sample[:n])
	slot.resolvedHLPath = res
	slot.resolvedHLDiff = slot.diff
	slot.resolvedHLOverride = override
	return res
}

func isMultilineLexFile(path string) bool {
	return highlight.SupportsMultilineState(path)
}

func (a *App) hunkUnifiedLexState(filePath string, hk *changeset.Hunk, lineIdx int) highlight.LexState {
	if !isMultilineLexFile(filePath) || hk == nil || lineIdx <= 0 {
		return highlight.StateNormal
	}
	var oldSt, newSt highlight.LexState
	if lineIdx > len(hk.Lines) {
		lineIdx = len(hk.Lines)
	}
	for i := 0; i < lineIdx; i++ {
		ln := hk.Lines[i]
		switch ln.Kind {
		case changeset.LineDelete:
			oldSt = a.hl.NextLexState(filePath, ln.Text, oldSt)
		case changeset.LineAdd:
			newSt = a.hl.NextLexState(filePath, ln.Text, newSt)
		default:
			if oldSt == newSt {
				out := a.hl.NextLexState(filePath, ln.Text, oldSt)
				oldSt, newSt = out, out
			} else {
				oldSt = a.hl.NextLexState(filePath, ln.Text, oldSt)
				newSt = a.hl.NextLexState(filePath, ln.Text, newSt)
			}
		}
	}
	if lineIdx < len(hk.Lines) && hk.Lines[lineIdx].Kind == changeset.LineAdd {
		return newSt
	}
	return oldSt
}

func (a *App) hunkSplitLexState(filePath string, hk *changeset.Hunk, rowIdx int) (oldSt, newSt highlight.LexState) {
	if !isMultilineLexFile(filePath) || hk == nil || rowIdx <= 0 {
		return highlight.StateNormal, highlight.StateNormal
	}
	if rowIdx > len(hk.SplitRows) {
		rowIdx = len(hk.SplitRows)
	}
	for i := 0; i < rowIdx; i++ {
		row := hk.SplitRows[i]
		if row.HasOld {
			oldSt = a.hl.NextLexState(filePath, row.OldText, oldSt)
		}
		if row.HasNew {
			newSt = a.hl.NextLexState(filePath, row.NewText, newSt)
		}
	}
	return oldSt, newSt
}

func (a *App) drawCodeSlice(x, y, maxW int, text string, skipCols int, baseSt tcell.Style, baseBG tcell.Color, syn []highlight.Span, wd []wordOverlay) {
	if maxW <= 0 || len(text) == 0 {
		return
	}
	showWS := a.opts.ShowWhitespaces && !a.activeMDRendered
	links := a.activeMDLinks
	if len(links) == 0 {
		links = a.recordLineLinks(x, y, maxW, skipCols, text)
	}
	var searchSpans []changeset.Span
	if a.searchQuery != "" {
		searchSpans = findAllCaseInsensitive(text, a.searchQuery)
	}
	var fs *fastScreen
	if a.termCaps.OSC8 && len(links) > 0 {
		fs, _ = a.screen.(*fastScreen)
	}
	col := 0
	synIdx := 0
	searchIdx := 0
	tabW := a.effectiveTabWidth()

	for byteIdx := 0; byteIdx < len(text); {
		st, linkURL, segEnd := a.composeStyleRun(baseSt, baseBG, text, byteIdx, len(text), syn, &synIdx, wd, searchSpans, &searchIdx, links)
		if fs != nil {
			fs.setActiveURL(linkURL)
		}
		for byteIdx < segEnd {
			b := text[byteIdx]
			if b < utf8.RuneSelf {
				if b == '\t' {
					adv := tabW - (col % tabW)
					for k := 0; k < adv; k++ {
						screenCol := col + k - skipCols
						if screenCol >= maxW {
							if fs != nil {
								fs.setActiveURL("")
							}
							return
						}
						if screenCol >= 0 {
							if showWS && k == 0 {
								a.screen.Put(x+screenCol, y, "→", st.Foreground(a.theme.Border))
							} else {
								a.screen.Put(x+screenCol, y, " ", st)
							}
						}
					}
					col += adv
					byteIdx++
					continue
				}
				screenCol := col - skipCols
				if screenCol >= maxW {
					if fs != nil {
						fs.setActiveURL("")
					}
					return
				}
				if screenCol >= 0 {
					if showWS && b == ' ' {
						a.screen.Put(x+screenCol, y, "·", st.Foreground(a.theme.Border))
						col++
						byteIdx++
						continue
					}
					runStart := byteIdx
					runCol := screenCol
					byteIdx++
					col++
					for byteIdx < segEnd && col-skipCols < maxW {
						nb := text[byteIdx]
						if nb >= utf8.RuneSelf || nb == '\t' || (showWS && nb == ' ') {
							break
						}
						byteIdx++
						col++
					}
					a.screen.PutStrStyled(x+runCol, y, text[runStart:byteIdx], st)
					continue
				}
				col++
				byteIdx++
				continue
			}

			_, size := utf8.DecodeRuneInString(text[byteIdx:])
			rw := uniseg.StringWidth(text[byteIdx : byteIdx+size])
			if rw < 1 {
				rw = 1
			}
			screenCol := col - skipCols
			if screenCol >= maxW {
				if fs != nil {
					fs.setActiveURL("")
				}
				return
			}
			if screenCol >= 0 && screenCol+rw <= maxW {
				a.screen.Put(x+screenCol, y, text[byteIdx:byteIdx+size], st)
			}
			col += rw
			byteIdx += size
		}
	}
	if fs != nil {
		fs.setActiveURL("")
	}
}

func (a *App) drawCodeByteRange(x, y, maxW int, text string, startByte, endByte int, baseSt tcell.Style, baseBG tcell.Color, syn []highlight.Span, wd []wordOverlay) {
	if startByte < 0 {
		startByte = 0
	}
	if endByte > len(text) {
		endByte = len(text)
	}
	if startByte >= endByte || maxW <= 0 {
		return
	}
	showWS := a.opts.ShowWhitespaces && !a.activeMDRendered
	links := a.activeMDLinks
	if len(links) == 0 {
		links = a.recordLineLinksRange(x, y, maxW, 0, text, startByte, endByte)
	}
	var searchSpans []changeset.Span
	if a.searchQuery != "" {
		searchSpans = findAllCaseInsensitive(text, a.searchQuery)
	}
	var fs *fastScreen
	if a.termCaps.OSC8 && len(links) > 0 {
		fs, _ = a.screen.(*fastScreen)
	}
	col := 0
	synIdx := 0
	searchIdx := 0
	tabW := a.effectiveTabWidth()
	for byteIdx := startByte; byteIdx < endByte; {
		st, linkURL, segEnd := a.composeStyleRun(baseSt, baseBG, text, byteIdx, endByte, syn, &synIdx, wd, searchSpans, &searchIdx, links)
		if fs != nil {
			fs.setActiveURL(linkURL)
		}
		for byteIdx < segEnd {
			b := text[byteIdx]
			if b < utf8.RuneSelf {
				if b == '\t' {
					adv := tabW - (col % tabW)
					for k := 0; k < adv && col+k < maxW; k++ {
						if showWS && k == 0 {
							a.screen.Put(x+col+k, y, "→", st.Foreground(a.theme.Border))
						} else {
							a.screen.Put(x+col+k, y, " ", st)
						}
					}
					col += adv
					byteIdx++
					continue
				}
				if col >= maxW {
					if fs != nil {
						fs.setActiveURL("")
					}
					return
				}
				if showWS && b == ' ' {
					a.screen.Put(x+col, y, "·", st.Foreground(a.theme.Border))
					col++
					byteIdx++
					continue
				}
				runStart := byteIdx
				runCol := col
				byteIdx++
				col++
				for byteIdx < segEnd && col < maxW {
					nb := text[byteIdx]
					if nb >= utf8.RuneSelf || nb == '\t' || (showWS && nb == ' ') {
						break
					}
					byteIdx++
					col++
				}
				a.screen.PutStrStyled(x+runCol, y, text[runStart:byteIdx], st)
				continue
			}
			_, size := utf8.DecodeRuneInString(text[byteIdx:])
			rw := uniseg.StringWidth(text[byteIdx : byteIdx+size])
			if rw < 1 {
				rw = 1
			}
			if col+rw > maxW {
				if fs != nil {
					fs.setActiveURL("")
				}
				return
			}
			a.screen.Put(x+col, y, text[byteIdx:byteIdx+size], st)
			col += rw
			byteIdx += size
		}
	}
	if fs != nil {
		fs.setActiveURL("")
	}
}

// composeStyleRun computes the active style and optional OSC 8 link URL at
// byteIdx and the furthest byte offset (<= limit) where all style layers remain
// constant, so callers can emit entire runs via PutStrStyled with one style
// lookup per token instead of one per byte.
func (a *App) composeStyleRun(base tcell.Style, baseBG tcell.Color, text string, byteIdx, limit int, syn []highlight.Span, synIdx *int, wd []wordOverlay, search []changeset.Span, searchIdx *int, links []lineLink) (tcell.Style, string, int) {
	st := base
	linkURL := ""
	segEnd := limit
	inCommentSpan := false
	var commentFG tcell.Color
	var nextSyn highlight.Span
	hasNextSyn := false

	if len(syn) > 0 {
		for *synIdx < len(syn) && syn[*synIdx].End <= byteIdx {
			*synIdx++
		}
		if *synIdx < len(syn) {
			sp := syn[*synIdx]
			if sp.Start <= byteIdx {
				if sp.FG != tcell.ColorDefault {
					st = st.Foreground(sp.FG)
					if !a.activeMDRendered && sp.FG == paletteFromTheme(a.theme).Comment {
						inCommentSpan = true
						commentFG = sp.FG
					}
				}
				if sp.Bold {
					st = st.Bold(true)
				}
				if sp.Italic {
					st = st.Italic(true)
				}
				if sp.Underline {
					st = st.Underline(true)
				}
				if sp.End < segEnd {
					segEnd = sp.End
				}
			} else {
				nextSyn = sp
				hasNextSyn = true
				if sp.Start < segEnd {
					segEnd = sp.Start
				}
			}
		}
	}
	if len(wd) > 0 {
		for _, ov := range wd {
			for _, sp := range ov.spans {
				if sp.End <= byteIdx {
					continue
				}
				if sp.Start <= byteIdx {
					useCommentPill := ov.isWordDiff && inCommentSpan
					pillCommentFG := commentFG
					if !useCommentPill && ov.isWordDiff && !a.activeMDRendered && hasNextSyn &&
						nextSyn.Start < sp.End && nextSyn.FG != tcell.ColorDefault &&
						nextSyn.FG == paletteFromTheme(a.theme).Comment {
						wsStart := min(nextSyn.Start, len(text))
						for wsStart > byteIdx && (text[wsStart-1] == ' ' || text[wsStart-1] == '\t') {
							wsStart--
						}
						if wsStart == byteIdx && wsStart < nextSyn.Start {
							useCommentPill = true
							pillCommentFG = nextSyn.FG
						} else if wsStart > byteIdx && wsStart < segEnd {
							// Split run before the pre-comment whitespace so unspanned tokens
							// (e.g. "newVar // note" or "foo(bar) // note") end their bright
							// AddStrongBG pill right before the space preceding "//".
							segEnd = wsStart
						}
					}
					if useCommentPill {
						pillBG := mixRGB(baseBG, ov.bg, 45)
						pillFG := pillCommentFG
						if ov.fg != tcell.ColorDefault {
							pillFG = ensureCommentContrast(mixRGB(pillCommentFG, ov.fg, 25), pillBG, a.theme.Light, 3.6)
						}
						st = st.Background(pillBG).Foreground(pillFG)
					} else {
						st = st.Background(ov.bg)
						if ov.fg != tcell.ColorDefault {
							st = st.Foreground(ov.fg)
						}
					}
					if sp.End < segEnd {
						segEnd = sp.End
					}
					break
				}
				if sp.Start < segEnd {
					segEnd = sp.Start
				}
				break
			}
		}
	}
	if len(search) > 0 {
		for *searchIdx < len(search) && search[*searchIdx].End <= byteIdx {
			*searchIdx++
		}
		if *searchIdx < len(search) {
			sp := search[*searchIdx]
			if sp.Start <= byteIdx {
				st = st.Background(a.theme.SearchBG).Foreground(a.theme.SearchFG).Bold(true)
				if sp.End < segEnd {
					segEnd = sp.End
				}
			} else if sp.Start < segEnd {
				segEnd = sp.Start
			}
		}
	}
	if len(links) > 0 {
		for _, ln := range links {
			if ln.endByte <= byteIdx {
				continue
			}
			if ln.startByte <= byteIdx {
				if st.GetUnderlineStyle() == tcell.UnderlineStyleNone {
					st = st.Underline(true)
				}
				linkURL = ln.url
				if ln.endByte < segEnd {
					segEnd = ln.endByte
				}
				break
			}
			if ln.startByte < segEnd {
				segEnd = ln.startByte
			}
			break
		}
	}
	if segEnd <= byteIdx {
		segEnd = byteIdx + 1
	}
	return st, linkURL, segEnd
}

func (a *App) noteUndercurlColor(filePath, side string, lineNum int) tcell.Color {
	notes := a.notesForLine(filePath, side, lineNum)
	if len(notes) == 0 {
		return tcell.ColorDefault
	}
	col := a.theme.Accent
	for _, n := range notes {
		switch strings.ToLower(n.Kind) {
		case "error", "bug", "critical":
			return a.theme.DelFG
		case "warn", "warning":
			col = a.theme.ModFG
		}
	}
	return col
}

func textDisplayWidth(s string) int {
	w := 0
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			w++
			i++
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		rw := uniseg.StringWidth(s[i : i+size])
		if rw < 1 {
			rw = 1
		}
		w += rw
		i += size
	}
	return w
}

func codeDisplayWidth(s string, tabW int) int {
	if tabW <= 0 {
		tabW = 4
	}
	col := 0
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if b == '\t' {
				col += tabW - (col % tabW)
			} else {
				col++
			}
			i++
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		rw := uniseg.StringWidth(s[i : i+size])
		if rw < 1 {
			rw = 1
		}
		col += rw
		i += size
	}
	return col
}

func fileExtLower(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return ""
	}
	ext := name[dot:]
	for i := 0; i < len(ext); i++ {
		if ext[i] >= 'A' && ext[i] <= 'Z' {
			return strings.ToLower(ext)
		}
	}
	return ext
}

func formatBreadcrumbContextParts(hdr string) (prefix, body string) {
	idx := strings.LastIndex(hdr, "@@")
	if idx < 0 {
		return "", ""
	}
	ctx := strings.TrimSpace(hdr[idx+2:])
	ctx = strings.TrimSpace(strings.TrimSuffix(ctx, "{"))
	if ctx == "" {
		return "", ""
	}
	if strings.HasPrefix(ctx, "func ") ||
		strings.HasPrefix(ctx, "func(") ||
		strings.HasPrefix(ctx, "type ") ||
		strings.HasPrefix(ctx, "def ") ||
		strings.HasPrefix(ctx, "fn ") ||
		strings.HasPrefix(ctx, "function ") ||
		strings.HasPrefix(ctx, "async ") ||
		strings.HasPrefix(ctx, "class ") ||
		strings.HasPrefix(ctx, "interface ") ||
		strings.HasPrefix(ctx, "struct ") ||
		strings.HasPrefix(ctx, "impl ") ||
		strings.HasPrefix(ctx, "§ ") {
		return "", ctx
	}
	return "§ ", ctx
}

func formatBreadcrumbContext(hdr string) string {
	prefix, body := formatBreadcrumbContextParts(hdr)
	if prefix == "" {
		return body
	}
	return prefix + body
}

func (a *App) drawBreadcrumbs(x, y, w int) {
	bg := a.codeSurface(a.theme.HeaderBG)
	st := tcell.StyleDefault.Background(bg).Foreground(a.theme.Muted)
	fillRow(a.screen, x, y, w, st)
	if len(a.slots) == 0 || w < 8 {
		return
	}
	cur := a.activeFileIdx()
	if cur < 0 || cur >= len(a.slots) {
		return
	}
	slot := &a.slots[cur]
	sep := " › "
	const sepW = 3

	// Determine active hunk index and cleaned enclosing context.
	hunkIdx := -1
	hunkCount := 0
	ctxPrefix, ctxBody := "", ""
	if slot.diff != nil && slot.diff.Loaded && len(slot.diff.Hunks) > 0 && cur < len(a.layout.offsets) {
		hunkCount = len(slot.diff.Hunks)
		row := a.scrollY - a.streamCommitHeaderHeight() - a.layout.offsets[cur]
		hi := 0
		for i := range slot.hunkOffsets {
			if hunkLandingOffset(slot, i) <= row {
				hi = i
			}
		}
		hunkIdx = hi
		hdrExpanded := expandTabs(slot.diff.Hunks[hi].Header, a.tabWidthForFile(slot.entry.Path))
		ctxPrefix, ctxBody = formatBreadcrumbContextParts(hdrExpanded)
	}

	// Reserve right-aligned hunk counter and compact +/- stats when width permits.
	rightEdge := x + w - 1
	leftMaxX := rightEdge
	statsW := compactStatsWidth(slot.entry)
	showStats := statsW > 0 && w >= 48
	hunkW := 0
	if hunkCount > 0 {
		hunkW = 5 + uintWidth(hunkIdx+1) + 1 + uintWidth(hunkCount) // "hunk " + i + "/" + N
	}
	showHunk := hunkW > 0 && w >= 32
	if showStats && showHunk {
		rightW := hunkW + 1 + statsW
		if w-rightW >= 24 {
			drawRightStats(a.screen, rightEdge, y, slot.entry, st, a.theme, false)
			hx := rightEdge - statsW - 1 - hunkW
			hx = drawText(a.screen, hx, y, rightEdge, "hunk ", st)
			hx = drawUint(a.screen, hx, y, rightEdge, hunkIdx+1, st.Foreground(a.theme.FG).Bold(true))
			hx = drawText(a.screen, hx, y, rightEdge, "/", st)
			drawUint(a.screen, hx, y, rightEdge, hunkCount, st)
			leftMaxX = rightEdge - rightW - 2
		}
	} else if showStats {
		if w-statsW >= 18 {
			drawRightStats(a.screen, rightEdge, y, slot.entry, st, a.theme, false)
			leftMaxX = rightEdge - statsW - 2
		}
	} else if showHunk {
		if w-hunkW >= 18 {
			hx := rightEdge - hunkW
			hx = drawText(a.screen, hx, y, rightEdge, "hunk ", st)
			hx = drawUint(a.screen, hx, y, rightEdge, hunkIdx+1, st.Foreground(a.theme.FG).Bold(true))
			hx = drawText(a.screen, hx, y, rightEdge, "/", st)
			drawUint(a.screen, hx, y, rightEdge, hunkCount, st)
			leftMaxX = rightEdge - hunkW - 2
		}
	}

	cx := x + 1
	avail := leftMaxX - cx
	if avail <= 0 {
		return
	}

	// Status glyph on the left matches the sidebar and file header bars.
	statusSt := st.Foreground(a.statusColor(slot.entry.Status)).Bold(true)
	cx = drawText(a.screen, cx, y, leftMaxX, statusCodeSpace(slot.entry.Status), statusSt)
	avail = leftMaxX - cx
	if avail <= 0 {
		return
	}

	// Stack-backed directory split avoids per-frame slice allocation for paths <= 16 levels.
	var dirBuf [16]string
	dirs := dirBuf[:0]
	rem := slot.entry.Path
	for {
		slash := strings.IndexByte(rem, '/')
		if slash < 0 {
			break
		}
		dirs = append(dirs, rem[:slash])
		rem = rem[slash+1:]
	}
	name := rem
	nameW := textDisplayWidth(name)
	ctxTotalW := 0
	if ctxBody != "" {
		if ctxPrefix != "" {
			ctxTotalW += textDisplayWidth(ctxPrefix)
		}
		ctxTotalW += textDisplayWidth(ctxBody)
	}
	ctxNeed := 0
	if ctxTotalW > 0 {
		ctxNeed = sepW + ctxTotalW
	}

	// Smart left-truncation: collapse leading directory segments first so the
	// filename and enclosing hunk context remain visible on deep paths.
	dirStart := 0
	truncated := false
	dirWidth := func(start int, ellip bool) int {
		tw := 0
		if ellip {
			tw += 1 + sepW // "… › "
		}
		for i := start; i < len(dirs); i++ {
			tw += textDisplayWidth(dirs[i]) + sepW
		}
		return tw
	}
	target := nameW + ctxNeed
	if dirWidth(0, false)+target > avail {
		for dirStart < len(dirs) && dirWidth(dirStart, dirStart > 0)+target > avail {
			dirStart++
			truncated = true
		}
		if truncated && dirWidth(dirStart, true)+nameW > avail && len(dirs) > 0 {
			dirStart = len(dirs)
		}
	}

	sepSt := st.Foreground(a.theme.Border)
	if truncated && cx+4 <= leftMaxX {
		cx = drawText(a.screen, cx, y, leftMaxX, "…", st)
		cx = drawText(a.screen, cx, y, leftMaxX, sep, sepSt)
	}
	for i := dirStart; i < len(dirs) && cx < leftMaxX; i++ {
		cx = drawText(a.screen, cx, y, leftMaxX, dirs[i], st)
		if cx < leftMaxX {
			cx = drawText(a.screen, cx, y, leftMaxX, sep, sepSt)
		}
	}

	nameSt := st.Foreground(a.fileTypeColor(linguistFileLabel(name))).Bold(true)
	cx = drawText(a.screen, cx, y, leftMaxX, name, nameSt)

	if ctxBody != "" && cx+sepW+2 < leftMaxX {
		cx = drawText(a.screen, cx, y, leftMaxX, sep, sepSt)
		lim := leftMaxX
		needEllip := false
		if cx+ctxTotalW > leftMaxX && leftMaxX-cx >= 4 {
			lim = leftMaxX - 1
			needEllip = true
		}
		if ctxPrefix == "" && !isMarkdownFile(name) {
			a.drawSyntaxContext(cx, y, lim, slotHLPath(slot), ctxBody, st, a.theme.Muted)
		} else {
			ctxSt := st.Foreground(a.theme.HunkFG)
			if ctxPrefix != "" {
				cx = drawText(a.screen, cx, y, lim, ctxPrefix, ctxSt)
			}
			drawText(a.screen, cx, y, lim, ctxBody, ctxSt)
		}
		if needEllip {
			drawText(a.screen, leftMaxX-1, y, leftMaxX, "…", st)
		}
	}
}

func (a *App) drawSyntaxContext(x, y, maxX int, hlPath, ctx string, base tcell.Style, defaultFG tcell.Color) int {
	spans := a.hl.Line(hlPath, ctx)
	if len(spans) == 0 {
		return drawText(a.screen, x, y, maxX, ctx, base.Foreground(defaultFG))
	}
	cx := x
	pos := 0
	for _, sp := range spans {
		if cx >= maxX {
			break
		}
		if sp.Start < pos || sp.End <= sp.Start || sp.End > len(ctx) {
			continue
		}
		if sp.Start > pos {
			cx = drawText(a.screen, cx, y, maxX, ctx[pos:sp.Start], base.Foreground(defaultFG))
		}
		st := base
		if sp.FG != tcell.ColorDefault {
			st = st.Foreground(sp.FG)
		}
		if sp.Bold {
			st = st.Bold(true)
		}
		if sp.Italic {
			st = st.Italic(true)
		}
		if sp.Underline {
			st = st.Underline(true)
		}
		cx = drawText(a.screen, cx, y, maxX, ctx[sp.Start:sp.End], st)
		pos = sp.End
	}
	if pos < len(ctx) && cx < maxX {
		cx = drawText(a.screen, cx, y, maxX, ctx[pos:], base.Foreground(defaultFG))
	}
	return cx
}

func (a *App) drawFooter(w, y int) {
	st := tcell.StyleDefault.Background(a.surface(a.theme.FooterBG)).Foreground(a.theme.FooterFG)
	fillRow(a.screen, 0, y, w, st)
	a.astBtnHit = [2]int{}
	a.footerModeHit = [2]int{}
	a.footerMDHit = [2]int{}
	a.footerHelpHit = [2]int{}
	a.filterClearHit = [2]int{}
	a.findPillOpenHit = [2]int{}
	a.findPillPrevHit = [2]int{}
	a.findPillNextHit = [2]int{}
	a.findPillClearHit = [2]int{}

	sepSt := st.Foreground(a.theme.Border)
	mutedSt := st.Foreground(a.theme.Muted)
	posSt := st.Foreground(a.theme.FG).Bold(true)
	addSt := st.Foreground(a.theme.AddFG).Bold(true)
	delSt := st.Foreground(a.theme.DelFG).Bold(true)
	sep := func(x int) int {
		return drawText(a.screen, x, y, w-1, " · ", sepSt)
	}

	cur := a.activeFileIdx()
	lx := 1
	hints := diffFooterHints[:]
	if a.showCommitsSidebar && a.focusSidebar && !a.commitPromptFocused {
		hints = commitsFooterHints[:]
	}

	// Left rail: position · [+A -D in diff] · unified/split · AST · md · optional active flags.
	if len(a.slots) > 0 {
		lx = drawUint(a.screen, lx, y, w-1, cur+1, posSt)
		lx = drawText(a.screen, lx, y, w-1, "/", mutedSt)
		lx = drawUint(a.screen, lx, y, w-1, len(a.slots), st.Foreground(a.theme.FG))
	} else {
		lx = drawText(a.screen, lx, y, w-1, "0/0", mutedSt)
	}
	if !a.showCommitsSidebar && len(a.slots) > 0 {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, "+", addSt)
		lx = drawUint(a.screen, lx, y, w-1, a.totalAdded, addSt)
		lx = drawText(a.screen, lx, y, w-1, " ", st)
		lx = drawText(a.screen, lx, y, w-1, "-", delSt)
		lx = drawUint(a.screen, lx, y, w-1, a.totalDeleted, delSt)
	}

	modeLabel := a.opts.Mode.String()
	if a.opts.Mode == changeset.ModeAuto || a.opts.Mode == changeset.ModeSmart {
		diffW := w
		if sw := a.sidebarWidth(); sw > 0 {
			diffW = w - sw - 1
		}
		if a.useSplit(diffW) {
			modeLabel += ":split"
		} else {
			modeLabel += ":unified"
		}
	}
	lx = sep(lx)
	modeStart := lx
	lx = drawText(a.screen, lx, y, w-1, modeLabel, st.Foreground(a.theme.FooterFG))
	a.footerModeHit = [2]int{modeStart, lx}

	lx = sep(lx)
	astStart := lx
	astSt := mutedSt
	if a.opts.Structural {
		astSt = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.Accent).Bold(true)
	}
	lx = drawText(a.screen, lx, y, w-1, "AST", astSt)
	a.astBtnHit = [2]int{astStart, lx}

	if a.hasMarkdownSlot() {
		lx = sep(lx)
		mdStart := lx
		mdSt := mutedSt
		if a.opts.RenderMarkdown {
			mdSt = st.Foreground(a.theme.FG)
		}
		lx = drawText(a.screen, lx, y, w-1, "md", mdSt)
		a.footerMDHit = [2]int{mdStart, lx}
	}
	if a.opts.Wrap {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, "wrap", st.Foreground(a.theme.FG))
	}
	if badge := a.effectiveIgnoreMode().Badge(); badge != "" {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, badge, st.Foreground(a.theme.ModFG))
	}
	if a.opts.ShowWhitespaces {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, "ws", st)
	}
	if a.opts.HideGoImports {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, "no-imp", st)
	}
	if a.opts.Structural && a.opts.IgnoreComments {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, "no-cmt", st)
	}
	if a.opts.Blame {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, "blame", st)
	}
	if a.cov != nil {
		if c, tot := a.totalDiffCoverage(); tot > 0 {
			lx = sep(lx)
			lx = drawText(a.screen, lx, y, w-1, "cov ", mutedSt)
			lx = drawUint(a.screen, lx, y, w-1, (c*100)/tot, st.Foreground(a.theme.FG))
			lx = drawText(a.screen, lx, y, w-1, "%", mutedSt)
		}
	}
	if a.statusMsg != "" {
		lx = sep(lx)
		lx = drawText(a.screen, lx, y, w-1, a.statusMsg, st)
	}

	if strings.TrimSpace(a.sidebarFilter) != "" {
		matched, total := len(a.filteredIndices()), len(a.slots)
		if a.showCommitsSidebar {
			matched, total = len(a.filteredCommitIndices()), len(a.commits)
		}
		disp := ellipsizeRight(strings.TrimSpace(a.sidebarFilter), 12)
		pill := fmt.Sprintf(" filter: %s (%d/%d) × ", disp, matched, total)
		pillX := lx + 2
		if pillX+textDisplayWidth(pill) < w-4 {
			pillSt := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG).Bold(true)
			endX := drawText(a.screen, pillX, y, w-4, pill, pillSt)
			a.filterClearHit = [2]int{pillX, endX}
			lx = endX
		}
	}

	if q := strings.TrimSpace(a.searchQuery); q != "" {
		disp := ellipsizeRight(q, 14)
		hasResolved := a.findQuery == q && !a.findLoading
		noHits := hasResolved && len(a.findMatches) == 0
		var countLbl string
		switch {
		case hasResolved && len(a.findMatches) > 0:
			curIdx := min(max(0, a.findCursor), len(a.findMatches)-1)
			countLbl = fmt.Sprintf(" (%d/%d)", curIdx+1, len(a.findMatches))
		case a.findLoading:
			countLbl = " (…)"
		case noHits:
			countLbl = " (0)"
		}
		openText := " find: " + disp + countLbl + " "
		navText := "▲ ▼ "
		if noHits {
			navText = ""
		}
		clearText := "× "
		pillW := textDisplayWidth(openText) + textDisplayWidth(navText) + textDisplayWidth(clearText)
		pillX := lx + 2
		if pillX+pillW < w-4 {
			pillBase := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG)
			px := pillX
			openStart := px
			px = drawText(a.screen, px, y, w-4, " find: ", pillBase.Foreground(a.theme.Accent).Bold(true))
			qSt := pillBase.Bold(true)
			if noHits {
				qSt = pillBase.Foreground(a.theme.DelFG).Bold(true)
			}
			px = drawText(a.screen, px, y, w-4, disp, qSt)
			if countLbl != "" {
				cSt := pillBase.Foreground(a.theme.Muted)
				if noHits {
					cSt = pillBase.Foreground(a.theme.DelFG)
				}
				px = drawText(a.screen, px, y, w-4, countLbl, cSt)
			}
			px = drawText(a.screen, px, y, w-4, " ", pillBase)
			a.findPillOpenHit = [2]int{openStart, px}
			if !noHits {
				prevStart := px
				px = drawText(a.screen, px, y, w-4, "▲ ", pillBase.Foreground(a.theme.Accent).Bold(true))
				a.findPillPrevHit = [2]int{prevStart, px}
				nextStart := px
				px = drawText(a.screen, px, y, w-4, "▼ ", pillBase.Foreground(a.theme.Accent).Bold(true))
				a.findPillNextHit = [2]int{nextStart, px}
			}
			clearStart := px
			px = drawText(a.screen, px, y, w-4, clearText, pillBase.Foreground(a.theme.Muted))
			a.findPillClearHit = [2]int{clearStart, px}
			lx = px
		}
	}

	// Right rail: [wide hints]  [telemetry]  [loading 14/15 ▓▓░]  [?]
	rightX := w - 2
	if rightX > lx+2 {
		qStart := rightX
		drawText(a.screen, qStart, y, w, "?", mutedSt)
		a.footerHelpHit = [2]int{max(0, qStart-1), min(w, qStart+2)}
		rightX = qStart - 2
	}

	if a.hasActiveDiffLoad() {
		const barCells = 3
		filled := (a.loadedCount * barCells) / len(a.slots)
		if filled == 0 && a.loadedCount > 0 {
			filled = 1
		}
		bar := strings.Repeat("▓", filled) + strings.Repeat("░", barCells-filled)
		progTxt := fmt.Sprintf("%d/%d ", a.loadedCount, len(a.slots))
		progW := textDisplayWidth(progTxt) + barCells
		if rightX-progW > lx+2 {
			px := rightX - progW
			px = drawText(a.screen, px, y, rightX, progTxt, mutedSt)
			drawText(a.screen, px, y, rightX, bar, st.Foreground(a.theme.Accent))
			rightX -= progW + 2
		}
	}

	if rightX-lx-2 > sysStatsRowWidth {
		statsX := rightX - sysStatsRowWidth
		a.drawSysStatsRow(statsX, y, rightX, st)
		rightX = statsX - 3
	}

	// Only show compact shortcut hints on wide terminals (never crowd small mode).
	if w >= 115 && rightX-lx > 8 {
		availHints := rightX - lx - 2
		keySt := st.Foreground(a.theme.FG).Bold(true)
		lblSt := mutedSt
		fitCount := 0
		usedW := 0
		for i, h := range hints {
			hw := len(h.key) + len(h.label)
			if i > 0 {
				hw += 3 // " · "
			}
			if usedW+hw > availHints {
				break
			}
			usedW += hw
			fitCount++
		}
		if fitCount > 0 {
			hx := rightX - usedW
			for i := 0; i < fitCount; i++ {
				h := hints[i]
				if i > 0 {
					hx = drawText(a.screen, hx, y, rightX, " · ", sepSt)
				}
				hx = drawText(a.screen, hx, y, rightX, h.key, keySt)
				hx = drawText(a.screen, hx, y, rightX, h.label, lblSt)
			}
		}
	}
}

type footerHint struct {
	key   string
	label string
}

var diffFooterHints = [5]footerHint{
	{"j k", " scroll"},
	{"[ ]", " hunk"},
	{"/", " search"},
	{"?", " help"},
	{"q", " quit"},
}

var commitsFooterHints = [5]footerHint{
	{"j k", " commit"},
	{"Enter", " diff"},
	{"/", " search"},
	{"?", " help"},
	{"q", " quit"},
}

func (a *App) drawInputBar(w, y int) {
	st := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.HeaderFG)
	fillRow(a.screen, 0, y, w, st)
	prefix := " / "
	switch a.inputMode {
	case inputFilter:
		prefix = " filter: "
	case inputNote:
		prefix = " note: "
	}
	cx := drawText(a.screen, 0, y, w, prefix, st.Foreground(a.theme.Accent).Bold(true))
	if a.inputMode == inputFilter && a.inputBuf == "" {
		placeholder := "type to filter files (or commit SHA)"
		if a.showCommitsSidebar {
			placeholder = "type commit SHA, message, author, or ref"
		}
		cx = drawText(a.screen, cx, y, w-1, placeholder, st.Foreground(a.theme.Muted))
	} else {
		cx = drawText(a.screen, cx, y, w-1, a.inputBuf, st)
	}
	if cx < w-1 {
		a.screen.SetContent(cx, y, '█', nil, st.Foreground(a.theme.Accent))
	}
	if a.inputMode == inputFilter {
		var countStr, hintStr string
		countFG := a.theme.AddFG
		if a.showCommitsSidebar {
			matched := len(a.filteredCommitIndices())
			total := len(a.commits)
			countStr = fmt.Sprintf("%d/%d commits", matched, total)
			hintStr = "  Ctrl-U clear · Enter apply · Esc clear+close "
			if matched == 0 && total > 0 {
				if isHexCommitQuery(strings.TrimSpace(a.inputBuf)) && len(strings.TrimSpace(a.inputBuf)) >= 7 {
					countStr = "lookup SHA"
					countFG = a.theme.Accent
				} else {
					countFG = a.theme.DelFG
				}
			}
		} else {
			matched := len(a.filteredIndices())
			total := len(a.slots)
			qTrim := strings.TrimSpace(a.inputBuf)
			if matched == 0 && isHexCommitQuery(qTrim) && len(qTrim) >= 7 && a.opts.RepoDir != "" {
				countStr = "commit SHA"
				hintStr = "  Enter jump to commit · Esc close "
				countFG = a.theme.Accent
			} else {
				countStr = fmt.Sprintf("%d/%d files", matched, total)
				hintStr = "  Ctrl-U clear · Enter apply · Esc clear+close "
				if matched == 0 && total > 0 {
					countFG = a.theme.DelFG
				}
			}
		}
		totalRightW := len(countStr) + len(hintStr)
		rx := w - totalRightW
		if rx > cx+2 {
			rx = drawText(a.screen, rx, y, w, countStr, st.Foreground(countFG).Bold(true))
			drawText(a.screen, rx, y, w, hintStr, st.Foreground(a.theme.Muted))
		}
	}
}

type helpEntry struct {
	key  string
	desc string
}

type helpSection struct {
	title   string
	entries []helpEntry
}

func (a *App) drawHelpOverlay(w, h int) {
	nav := helpSection{
		title: "Navigation",
		entries: []helpEntry{
			{"j k / ↑ ↓", "Scroll line"},
			{"d u / Space", "Half / full page"},
			{"g / G", "Top / bottom"},
			{"[  ]", "Prev / next hunk"},
			{",  .", "Prev / next file"},
			{"{  }", "Prev / next note"},
			{"h l / ← →", "Horizontal scroll"},
			{"Tab / Enter", "Sidebar focus / open"},
		},
	}
	searchSec := helpSection{
		title: "Search & Filter",
		entries: []helpEntry{
			{"/  Ctrl-F", "Search code"},
			{"Tab  ← →", "Modified / repo scope"},
			{"n  N", "Next / prev match"},
			{"f", "Live filter sidebar"},
			{"Ctrl-U / Esc", "Clear / close bar"},
		},
	}
	views := helpSection{
		title: "Views & Toggles",
		entries: []helpEntry{
			{"m", "Flip split / unified"},
			{"1  2  3", "Unified / split / smart"},
			{"w", "Toggle line wrap"},
			{"s  S-Tab", "Files / commits sidebar"},
			{"P", "Render markdown diffs"},
			{"M  I  V", "Hide mermaid / imports / gen"},
			{"W  B", "Ignore space / blame"},
			{"a", "Structural AST diff"},
			{"S  z", "Moved blocks / context"},
			{"C  U", "Coverage / next uncovered"},
			{"t  T", "Cycle theme next / prev"},
		},
	}
	actions := helpSection{
		title: "Actions & Agent",
		entries: []helpEntry{
			{"y  Y", "Copy path / review pack"},
			{"o  p", "Send commit / pointer"},
			{"c  i", "Agent bar / inline note"},
			{"↵ / S-↵", "Send / pick agent (bar)"},
			{"A  R", "Approve / copy rebase"},
			{"Alt+V/N/A/T", "Open top menus"},
			{":  F10", "Command palette / menu"},
			{"r", "Refresh diff"},
			{"?  Esc", "Close help"},
			{"q  Ctrl-C", "Quit"},
		},
	}

	twoCol := w >= 92
	var boxW, boxH int
	if twoCol {
		boxW = 90
		if boxW > w-4 {
			boxW = w - 4
		}
		leftH := 1 + len(nav.entries) + 1 + 1 + len(searchSec.entries)
		rightH := 1 + len(views.entries) + 1 + 1 + len(actions.entries)
		bodyH := leftH
		if rightH > bodyH {
			bodyH = rightH
		}
		boxH = bodyH + 6 // header + top sep + body + bottom sep + mouse bar + borders
	} else {
		boxW = 54
		if boxW > w-4 {
			boxW = w - 4
		}
		boxH = 4 + (1 + len(nav.entries)) + 1 + (1 + len(views.entries)) + 1 + (1 + len(actions.entries)) + 2
	}
	if boxH > h-2 {
		boxH = h - 2
	}
	if boxW < 24 || boxH < 8 {
		return
	}
	bx := (w - boxW) / 2
	by := (h - boxH) / 2
	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	border := bg.Foreground(a.theme.Accent)
	divSt := bg.Foreground(a.theme.Border)
	keySt := bg.Foreground(a.theme.Accent).Bold(true)
	secSt := bg.Foreground(a.theme.ModFG).Bold(true)
	mutedSt := bg.Foreground(a.theme.Muted)

	for row := 0; row < boxH; row++ {
		fillRow(a.screen, bx, by+row, boxW, bg)
		a.screen.SetContent(bx, by+row, '│', nil, border)
		a.screen.SetContent(bx+boxW-1, by+row, '│', nil, border)
	}
	for col := 0; col < boxW; col++ {
		a.screen.SetContent(bx+col, by, '─', nil, border)
		a.screen.SetContent(bx+col, by+boxH-1, '─', nil, border)
		a.screen.SetContent(bx+col, by+2, '─', nil, divSt)
		if boxH > 6 {
			a.screen.SetContent(bx+col, by+boxH-3, '─', nil, divSt)
		}
	}
	a.screen.SetContent(bx, by, '╭', nil, border)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, border)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, border)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, border)
	a.screen.SetContent(bx, by+2, '├', nil, border)
	a.screen.SetContent(bx+boxW-1, by+2, '┤', nil, border)
	if boxH > 6 {
		a.screen.SetContent(bx, by+boxH-3, '├', nil, border)
		a.screen.SetContent(bx+boxW-1, by+boxH-3, '┤', nil, border)
	}

	// Title bar
	drawText(a.screen, bx+2, by+1, bx+boxW-2, "gdiff — Keyboard & Mouse Shortcuts", bg.Foreground(a.theme.Accent).Bold(true))
	closeHint := "Esc / ? close"
	if rx := bx + boxW - 2 - len(closeHint); rx > bx+38 {
		drawText(a.screen, rx, by+1, bx+boxW-2, closeHint, mutedSt)
	}

	drawSection := func(sx, sy, maxX, keyColW int, sec helpSection, limitY int) int {
		if sy >= limitY {
			return sy
		}
		drawText(a.screen, sx, sy, maxX, sec.title, secSt)
		sy++
		for _, e := range sec.entries {
			if sy >= limitY {
				break
			}
			drawText(a.screen, sx+1, sy, sx+1+keyColW, e.key, keySt)
			drawText(a.screen, sx+2+keyColW, sy, maxX, e.desc, bg)
			sy++
		}
		return sy
	}

	limitY := by + boxH - 3
	if boxH <= 6 {
		limitY = by + boxH - 1
	}

	if twoCol {
		midX := bx + boxW/2
		for ry := by + 3; ry < limitY; ry++ {
			a.screen.SetContent(midX, ry, '│', nil, divSt)
		}
		ly := drawSection(bx+2, by+3, midX-1, 13, nav, limitY)
		ly++
		drawSection(bx+2, ly, midX-1, 13, searchSec, limitY)

		ry := drawSection(midX+2, by+3, bx+boxW-2, 11, views, limitY)
		ry++
		drawSection(midX+2, ry, bx+boxW-2, 11, actions, limitY)
	} else {
		cy := drawSection(bx+2, by+3, bx+boxW-2, 13, nav, limitY)
		cy++
		cy = drawSection(bx+2, cy, bx+boxW-2, 13, searchSec, limitY)
		cy++
		cy = drawSection(bx+2, cy, bx+boxW-2, 13, views, limitY)
		cy++
		drawSection(bx+2, cy, bx+boxW-2, 13, actions, limitY)
	}

	if boxH > 6 {
		mouseBar := "Mouse: right-click · ⌄ fold · dbl-click blame/↔/↕ · scrollbar (Ctrl+drag fine)"
		if utf8.RuneCountInString(mouseBar) > boxW-4 {
			mouseBar = "Mouse: right-click · ⌄ fold · dbl-click blame · scrollbar (Ctrl+drag fine)"
		}
		drawText(a.screen, bx+2, by+boxH-2, bx+boxW-2, mouseBar, mutedSt)
	}
}

func (a *App) lineColors(kind changeset.LineKind) (fg, bg tcell.Color, sign string) {
	switch kind {
	case changeset.LineAdd:
		return a.theme.FG, a.theme.AddBG, "+ "
	case changeset.LineDelete:
		return a.theme.FG, a.theme.DelBG, "- "
	default:
		return a.theme.FG, a.codeSurface(a.theme.BG), "  "
	}
}

func (a *App) lineGutterColors(kind changeset.LineKind) (bg, fg tcell.Color) {
	switch kind {
	case changeset.LineAdd:
		return a.theme.AddGutterBG, a.theme.AddGutterFG
	case changeset.LineDelete:
		return a.theme.DelGutterBG, a.theme.DelGutterFG
	default:
		return a.codeSurface(a.theme.BG), a.theme.LineNumFG
	}
}

func statusCodeSpace(s changeset.ChangeStatus) string {
	switch s {
	case changeset.StatusAdded:
		return "A "
	case changeset.StatusDeleted:
		return "D "
	case changeset.StatusRenamed:
		return "R "
	case changeset.StatusCopied:
		return "C "
	case changeset.StatusUntracked:
		return "? "
	case changeset.StatusTypeChanged:
		return "T "
	case changeset.StatusUnmerged:
		return "U "
	default:
		return "M "
	}
}

func (a *App) statusColor(s changeset.ChangeStatus) tcell.Color {
	switch s {
	case changeset.StatusAdded, changeset.StatusUntracked:
		return a.theme.AddFG
	case changeset.StatusDeleted:
		return a.theme.DelFG
	case changeset.StatusRenamed, changeset.StatusCopied:
		return a.theme.RenFG
	default:
		return a.theme.ModFG
	}
}

func formatEntryPath(e changeset.FileEntry) string {
	if e.OldPath != "" && e.OldPath != e.Path && (e.Status == changeset.StatusRenamed || e.Status == changeset.StatusCopied) {
		return e.OldPath + " → " + e.Path
	}
	return e.Path
}

func drawUint(screen tcell.Screen, x, y, maxX, n int, st tcell.Style) int {
	if x >= maxX {
		return x
	}
	if n <= 0 {
		screen.Put(x, y, "0", st)
		return x + 1
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return drawDigitsSlice(screen, x, y, maxX, digits[i:], st)
}

var digitStrs = [10]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9"}

func drawDigitsSlice(screen tcell.Screen, x, y, maxX int, digits []byte, st tcell.Style) int {
	for _, d := range digits {
		if x >= maxX {
			break
		}
		screen.Put(x, y, digitStrs[d-'0'], st)
		x++
	}
	return x
}

func drawNum4Space(screen tcell.Screen, x, y, maxX, num int, st tcell.Style) int {
	if x >= maxX {
		return x
	}
	if num <= 0 {
		return drawText(screen, x, y, maxX, "     ", st)
	}
	var digits [12]byte
	i := len(digits)
	n := num
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	pad := 4 - (len(digits) - i)
	if pad > 0 {
		x = drawText(screen, x, y, maxX, spacesBuf[:pad], st)
	}
	x = drawDigitsSlice(screen, x, y, maxX, digits[i:], st)
	if x < maxX {
		screen.Put(x, y, " ", st)
		x++
	}
	return x
}

func drawPairGutter(screen tcell.Screen, x, y, maxX, oldNum, newNum int, st tcell.Style) int {
	x = drawNum4Space(screen, x, y, maxX, oldNum, st)
	return drawNum4Space(screen, x, y, maxX, newNum, st)
}

func uintWidth(n int) int {
	if n < 10 {
		return 1
	}
	if n < 100 {
		return 2
	}
	if n < 1000 {
		return 3
	}
	if n < 10000 {
		return 4
	}
	w := 0
	for n > 0 {
		w++
		n /= 10
	}
	return w
}

func compactStatsWidth(e changeset.FileEntry) int {
	if e.Binary {
		return 4
	}
	w := 0
	if e.Added > 0 {
		w += uintWidth(e.Added) + 2
	}
	if e.Deleted > 0 {
		w += uintWidth(e.Deleted) + 2
	}
	return w
}

func drawRightStats(screen tcell.Screen, rightX, y int, e changeset.FileEntry, base tcell.Style, th Theme, showBar bool) {
	if e.Binary {
		drawText(screen, rightX-3, y, rightX, "bin", base.Foreground(th.Muted))
		return
	}
	x := rightX
	if showBar && (e.Added > 0 || e.Deleted > 0) {
		addBlocks, delBlocks := statBlocks5(e.Added, e.Deleted)
		x -= 5
		bx := x
		addSt := base.Foreground(th.AddFG)
		delSt := base.Foreground(th.DelFG)
		mutSt := base.Foreground(th.Muted)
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
		x--
	}
	if e.Deleted > 0 {
		dw := uintWidth(e.Deleted) + 1
		x -= dw
		delSt := base.Foreground(th.DelFG)
		screen.Put(x, y, "-", delSt)
		drawUint(screen, x+1, y, rightX, e.Deleted, delSt)
		x--
	}
	if e.Added > 0 {
		aw := uintWidth(e.Added) + 1
		x -= aw
		addSt := base.Foreground(th.AddFG)
		screen.Put(x, y, "+", addSt)
		drawUint(screen, x+1, y, rightX, e.Added, addSt)
	}
}

func statBlocks5(added, deleted int) (addB, delB int) {
	total := added + deleted
	if total <= 0 {
		return 0, 0
	}
	if added > 0 && deleted == 0 {
		if added >= 5 {
			return 5, 0
		}
		return added, 0
	}
	if deleted > 0 && added == 0 {
		if deleted >= 5 {
			return 0, 5
		}
		return 0, deleted
	}
	if total <= 5 {
		return added, deleted
	}
	// Match GitHub's 5-square diffstat floor math so equal splits (e.g. +3 -3)
	// render symmetrically as 2 green, 2 red, 1 gray instead of favoring green.
	addB = (added * 5) / total
	delB = (deleted * 5) / total
	if added > 0 && addB == 0 {
		addB = 1
	}
	if deleted > 0 && delB == 0 {
		delB = 1
	}
	if addB+delB > 5 {
		if addB >= delB {
			addB = 5 - delB
		} else {
			delB = 5 - addB
		}
	}
	return addB, delB
}

func ellipsizeLeft(s string, maxW int) string {
	if maxW <= 1 {
		return ""
	}
	if len(s) <= maxW {
		return s
	}
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			isASCII = false
			break
		}
	}
	if isASCII {
		return "…" + s[len(s)-(maxW-1):]
	}
	if textDisplayWidth(s) <= maxW {
		return s
	}
	g := uniseg.NewGraphemes(s)
	type seg struct {
		from int
		w    int
	}
	var segs []seg
	for g.Next() {
		from, _ := g.Positions()
		w := g.Width()
		if w < 1 {
			w = 1
		}
		segs = append(segs, seg{from: from, w: w})
	}
	budget := maxW - 1
	used := 0
	startByte := len(s)
	for i := len(segs) - 1; i >= 0; i-- {
		if used+segs[i].w > budget {
			break
		}
		used += segs[i].w
		startByte = segs[i].from
	}
	return "…" + s[startByte:]
}

// drawEllipsizedLeft renders s left-truncated with "…" without allocating a new string
// in the common ASCII case.
func drawEllipsizedLeft(screen tcell.Screen, x, y, maxX int, s string, maxW int, st tcell.Style) int {
	if maxW <= 1 || x >= maxX {
		return x
	}
	if len(s) <= maxW {
		return drawText(screen, x, y, maxX, s, st)
	}
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			isASCII = false
			break
		}
	}
	if isASCII {
		x = drawText(screen, x, y, maxX, "…", st)
		return drawText(screen, x, y, maxX, s[len(s)-(maxW-1):], st)
	}
	return drawText(screen, x, y, maxX, ellipsizeLeft(s, maxW), st)
}

func expandTabs(s string, tabW int) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	if tabW < 1 {
		tabW = 4
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	col := 0
	for i := 0; i < len(s); {
		if s[i] == '\t' {
			adv := tabW - (col % tabW)
			for range adv {
				b.WriteByte(' ')
			}
			col += adv
			i++
			continue
		}
		if s[i] < utf8.RuneSelf {
			b.WriteByte(s[i])
			col++
			i++
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		seg := s[i : i+size]
		b.WriteString(seg)
		rw := uniseg.StringWidth(seg)
		if rw < 1 {
			rw = 1
		}
		col += rw
		i += size
	}
	return b.String()
}

func wrapLineOffsets(text string, maxW, tabW int) []changeset.Span {
	if len(text) == 0 || maxW <= 0 {
		return []changeset.Span{{Start: 0, End: len(text)}}
	}
	if tabW < 1 {
		tabW = 4
	}
	var spans []changeset.Span
	start := 0
	col := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		adv := 1
		if r == '\t' {
			adv = tabW - (col % tabW)
		} else if rw := uniseg.StringWidth(text[i : i+size]); rw > 1 {
			adv = rw
		}
		if col > 0 && col+adv > maxW {
			spans = append(spans, changeset.Span{Start: start, End: i})
			start = i
			col = 0
			if r == '\t' {
				adv = tabW
			}
		}
		col += adv
		i += size
	}
	spans = append(spans, changeset.Span{Start: start, End: len(text)})
	return spans
}

func findAllCaseInsensitive(text, query string) []changeset.Span {
	if query == "" || len(text) == 0 {
		return nil
	}
	// Fast ASCII path when both text and query contain only ASCII bytes.
	asciiOnly := true
	for i := 0; i < len(text); i++ {
		if text[i] >= utf8.RuneSelf {
			asciiOnly = false
			break
		}
	}
	if asciiOnly {
		for i := 0; i < len(query); i++ {
			if query[i] >= utf8.RuneSelf {
				asciiOnly = false
				break
			}
		}
	}
	if asciiOnly {
		lowerText := strings.ToLower(text)
		lowerQ := strings.ToLower(query)
		var spans []changeset.Span
		off := 0
		for {
			idx := strings.Index(lowerText[off:], lowerQ)
			if idx < 0 {
				break
			}
			s := off + idx
			spans = append(spans, changeset.Span{Start: s, End: s + len(lowerQ)})
			off = s + len(lowerQ)
			if off >= len(lowerText) {
				break
			}
		}
		return spans
	}

	// Unicode rune-boundary-preserving case-fold search: never uses strings.ToLower
	// byte offsets (which drift or slice mid-rune on characters like 'Ⱥ' -> 'ⱥ' or 'İ').
	qRunes := make([]rune, 0, len(query))
	for _, qr := range query {
		qRunes = append(qRunes, unicode.ToLower(qr))
	}
	if len(qRunes) == 0 {
		return nil
	}
	type runeOff struct {
		low   rune
		start int
		end   int
	}
	tRunes := make([]runeOff, 0, len(text))
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		tRunes = append(tRunes, runeOff{low: unicode.ToLower(r), start: i, end: i + size})
		i += size
	}
	var spans []changeset.Span
	qn := len(qRunes)
	for i := 0; i+qn <= len(tRunes); {
		match := true
		for j := 0; j < qn; j++ {
			if tRunes[i+j].low != qRunes[j] {
				match = false
				break
			}
		}
		if match {
			spans = append(spans, changeset.Span{
				Start: tRunes[i].start,
				End:   tRunes[i+qn-1].end,
			})
			i += qn
		} else {
			i++
		}
	}
	return spans
}

var spacesBuf = strings.Repeat(" ", 512)

func fillRow(screen tcell.Screen, x, y, w int, st tcell.Style) {
	for w > 0 {
		n := w
		if n > len(spacesBuf) {
			n = len(spacesBuf)
		}
		screen.PutStrStyled(x, y, spacesBuf[:n], st)
		x += n
		w -= n
	}
}

// drawTextEllipRight renders s clipped cleanly at maxX with a trailing "…" when truncated.
func drawTextEllipRight(screen tcell.Screen, x, y, maxX int, s string, st tcell.Style) int {
	maxW := maxX - x
	if maxW <= 0 || len(s) == 0 {
		return x
	}
	if textDisplayWidth(s) <= maxW {
		return drawText(screen, x, y, maxX, s, st)
	}
	if maxW == 1 {
		return drawText(screen, x, y, maxX, "…", st)
	}
	cx := drawText(screen, x, y, maxX-1, s, st)
	return drawText(screen, cx, y, maxX, "…", st)
}

func drawText(screen tcell.Screen, x, y, maxX int, s string, st tcell.Style) int {
	cx := x
	for i := 0; i < len(s) && cx < maxX; {
		if s[i] < utf8.RuneSelf {
			start := i
			runX := cx
			for i < len(s) && cx < maxX && s[i] < utf8.RuneSelf {
				i++
				cx++
			}
			screen.PutStrStyled(runX, y, s[start:i], st)
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		rw := uniseg.StringWidth(s[i : i+size])
		if rw < 1 {
			rw = 1
		}
		if cx+rw > maxX {
			break
		}
		screen.Put(cx, y, s[i:i+size], st)
		cx += rw
		i += size
	}
	return cx
}
