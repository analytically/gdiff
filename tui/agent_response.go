package tui

import (
	"context"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

type agentResponseEvent struct {
	when   time.Time
	gen    uint64
	title  string
	body   string
	append bool
	err    error
}

func (e *agentResponseEvent) When() time.Time { return e.when }

type agentRespBtnHit struct {
	y      int
	startX int
	endX   int
	key    rune
}

type agentRespContext struct {
	target  agents.Session
	payload string
	opts    agents.SendOptions
	title   string
}

type inlineAgentAnchor struct {
	filePath     string
	side         string // "old" or "new"
	lineNum      int
	isFileHeader bool
	commitHash   string
}

func (a *App) diffPaneWidth() int {
	_, _, _, diffW := a.sidebarBounds(a.width)
	if diffW <= 0 {
		diffW = a.width
	}
	return diffW
}

func (a *App) codeAnchorAtPos(mx, my int) inlineAgentAnchor {
	if r, ok := a.findCodeRowAt(mx, my); ok && r.filePath != "" && r.lineNum > 0 {
		side := "new"
		if r.kind == changeset.LineDelete || r.side == selSideLeft {
			side = "old"
		}
		return inlineAgentAnchor{
			filePath:   r.filePath,
			side:       side,
			lineNum:    r.lineNum,
			commitHash: a.commitHash,
		}
	}
	for _, r := range a.codeRows {
		if r.y == my && r.filePath != "" && r.lineNum > 0 {
			side := "new"
			if r.kind == changeset.LineDelete || r.side == selSideLeft {
				side = "old"
			}
			return inlineAgentAnchor{
				filePath:   r.filePath,
				side:       side,
				lineNum:    r.lineNum,
				commitHash: a.commitHash,
			}
		}
	}
	return inlineAgentAnchor{}
}

func (a *App) captureAgentRespAnchor() inlineAgentAnchor {
	if a.pendingAgentAnchor.filePath != "" {
		anc := a.pendingAgentAnchor
		a.pendingAgentAnchor = inlineAgentAnchor{}
		if anc.commitHash == "" {
			anc.commitHash = a.commitHash
		}
		return anc
	}
	if !a.sel.active {
		return inlineAgentAnchor{}
	}
	if a.sel.blockFile != "" && a.sel.blockMinNum > 0 {
		ln := a.sel.blockMaxNum
		if ln < a.sel.blockMinNum {
			ln = a.sel.blockMinNum
		}
		side := "new"
		if a.sel.blockKind == changeset.LineDelete || a.sel.side == selSideLeft {
			side = "old"
		}
		return inlineAgentAnchor{
			filePath:   a.sel.blockFile,
			side:       side,
			lineNum:    ln,
			commitHash: a.commitHash,
		}
	}
	y0, _, y1, _ := a.sel.normalized()
	var best renderedCodeRow
	found := false
	for _, r := range a.codeRows {
		if r.side != a.sel.side || r.y < y0 || r.y > y1 || r.filePath == "" || r.lineNum <= 0 {
			continue
		}
		if !found || r.y >= best.y {
			best = r
			found = true
		}
	}
	if !found {
		return inlineAgentAnchor{}
	}
	side := "new"
	if best.kind == changeset.LineDelete || best.side == selSideLeft {
		side = "old"
	}
	return inlineAgentAnchor{
		filePath:   best.filePath,
		side:       side,
		lineNum:    best.lineNum,
		commitHash: a.commitHash,
	}
}

func resolveInlineAnchorInSlot(slot *fileSlot, split bool, anchor inlineAgentAnchor) (hunkIdx, lineIdx int, ok bool) {
	if slot == nil || slot.diff == nil || !slot.diff.Loaded || len(slot.diff.Hunks) == 0 {
		return -1, 0, true
	}
	if anchor.isFileHeader || anchor.lineNum <= 0 {
		return -1, 0, true
	}
	// First pass: match both side and line number.
	for hi := range slot.diff.Hunks {
		hk := &slot.diff.Hunks[hi]
		if split {
			for ri, r := range hk.SplitRows {
				if anchor.side == "old" {
					if r.HasOld && r.OldNum == anchor.lineNum {
						return hi, ri, true
					}
				} else if r.HasNew && r.NewNum == anchor.lineNum {
					return hi, ri, true
				}
			}
		} else {
			for li, ln := range hk.Lines {
				if anchor.side == "old" {
					if ln.Kind != changeset.LineAdd && ln.OldNum == anchor.lineNum {
						return hi, li, true
					}
				} else if ln.Kind != changeset.LineDelete && ln.NewNum == anchor.lineNum {
					return hi, li, true
				}
			}
		}
	}
	// Second pass: fall back to matching either side (e.g. search hit on a changed/deleted line).
	for hi := range slot.diff.Hunks {
		hk := &slot.diff.Hunks[hi]
		if split {
			for ri, r := range hk.SplitRows {
				if (r.HasNew && r.NewNum == anchor.lineNum) || (r.HasOld && r.OldNum == anchor.lineNum) {
					return hi, ri, true
				}
			}
		} else {
			for li, ln := range hk.Lines {
				if ln.NewNum == anchor.lineNum || ln.OldNum == anchor.lineNum {
					return hi, li, true
				}
			}
		}
	}
	return -1, 0, true
}

func (a *App) clearInlineAgentBlocks() {
	split := a.currentSplit()
	cleared := false
	for i := range a.slots {
		if a.slots[i].inlineBlock.active {
			a.slots[i].inlineBlock = inlineAgentBlock{}
			if i < len(a.layout.offsets) {
				a.layout.updateFile(a.slots, i, split, a.opts.HunkHeaders)
			}
			cleared = true
		}
	}
	a.agentRespInlineSlot = -1
	if cleared && a.height > 0 {
		a.clampScroll(a.bodyH())
	}
}

func (a *App) agentResponseStyledLinesCached(innerW int) []styledRespLine {
	if innerW < 10 {
		innerW = 10
	}
	if a.agentRespCacheW == innerW && a.agentRespCacheLoading == a.agentRespLoading && a.agentRespCacheBody == a.agentRespBody && a.agentRespCacheLines != nil {
		return a.agentRespCacheLines
	}
	lines := a.agentResponseStyledLines(innerW)
	a.agentRespCacheBody = a.agentRespBody
	a.agentRespCacheLoading = a.agentRespLoading
	a.agentRespCacheW = innerW
	a.agentRespCacheLines = lines
	return lines
}

func (a *App) inlineCardBounds(x, w int) (cx, cardW, innerW int) {
	if w < 20 {
		cx = x
		cardW = w
	} else {
		cx = x + 2
		cardW = w - 4
	}
	innerW = cardW - 4
	if innerW < 10 {
		innerW = 10
	}
	return cx, cardW, innerW
}

func (a *App) syncInlineAgentLayout(paneW int) {
	if !a.agentRespOpen || !a.agentRespAnchored {
		a.clearInlineAgentBlocks()
		return
	}
	if a.agentRespAnchor.commitHash != "" && a.agentRespAnchor.commitHash != a.commitHash {
		a.clearInlineAgentBlocks()
		return
	}
	idx, ok := a.pathIndex[a.agentRespAnchor.filePath]
	if !ok || idx < 0 || idx >= len(a.slots) {
		a.clearInlineAgentBlocks()
		return
	}
	slot := &a.slots[idx]
	// Don't jump a line-anchored card up to the file header while its patch is still loading.
	if !a.agentRespAnchor.isFileHeader && a.agentRespAnchor.lineNum > 0 && (slot.diff == nil || !slot.diff.Loaded) {
		return
	}
	_, _, innerW := a.inlineCardBounds(0, paneW)
	lines := a.agentResponseStyledLinesCached(innerW)
	wantH := len(lines) + 2 // compact: 1 header border + body lines + 1 bottom action border
	split := a.currentSplit()
	fileSplit := splitForFile(slot, split, a.layout.smart)
	hunkIdx, lineIdx, _ := resolveInlineAnchorInSlot(slot, fileSplit, a.agentRespAnchor)
	want := inlineAgentBlock{
		active:  true,
		hunkIdx: hunkIdx,
		lineIdx: lineIdx,
		height:  wantH,
	}
	if a.agentRespInlineSlot >= 0 && a.agentRespInlineSlot != idx && a.agentRespInlineSlot < len(a.slots) {
		if a.slots[a.agentRespInlineSlot].inlineBlock.active {
			a.slots[a.agentRespInlineSlot].inlineBlock = inlineAgentBlock{}
			if a.agentRespInlineSlot < len(a.layout.offsets) {
				a.layout.updateFile(a.slots, a.agentRespInlineSlot, split, a.opts.HunkHeaders)
			}
		}
	}
	a.agentRespInlineSlot = idx
	if a.slots[idx].inlineBlock != want {
		a.slots[idx].inlineBlock = want
		if idx < len(a.layout.offsets) {
			a.layout.updateFile(a.slots, idx, split, a.opts.HunkHeaders)
		}
	}
}

func (a *App) cancelAgentResponse() {
	if a.agentRespCancel != nil {
		a.agentRespCancel()
		a.agentRespCancel = nil
	}
	a.agentRespGen++
	a.agentRespLoading = false
}

func (a *App) closeAgentResponse() {
	wasLoading := a.agentRespLoading
	title := a.agentRespTitle
	a.cancelAgentResponse()
	a.agentRespTitle = ""
	a.agentRespExtractedTitle = ""
	a.agentRespOpen = false
	a.agentRespAnchored = false
	a.agentRespAnchor = inlineAgentAnchor{}
	a.agentRespScroll = 0
	a.agentRespBtns = nil
	a.agentRespCacheLines = nil
	a.clearInlineAgentBlocks()
	if wasLoading {
		if title != "" {
			a.statusMsg = "interrupted " + title
		} else {
			a.statusMsg = "interrupted agent request"
		}
	}
}

func (a *App) triggerAgentFollowUp(followUpPrompt string, appendResp bool) {
	if a.agentRespLoading || a.agentRespCtx.target.Provider == "" || a.runCtx == nil || a.screen == nil {
		return
	}
	payload := followUpPrompt
	if a.agentRespBody != "" {
		payload += "\n\nPrevious response:\n" + a.agentRespBody
	}
	if a.agentRespCtx.payload != "" {
		payload += "\n\nOriginal context:\n" + a.agentRespCtx.payload
	}
	a.cancelAgentResponse()
	reqCtx, cancel := context.WithCancel(a.runCtx)
	a.agentRespCancel = cancel
	gen := a.agentRespGen
	a.agentRespLoading = true
	a.agentRespScroll = 0
	title := a.agentRespCtx.title
	if title == "" {
		title = string(a.agentRespCtx.target.Provider)
	}
	a.agentRespTitle = title
	a.statusMsg = "asking " + string(a.agentRespCtx.target.Provider) + "…"
	screen := a.screen
	ctxCopy := a.agentRespCtx
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer cancel()
		out, sendErr := agents.SendCapturing(reqCtx, ctxCopy.target, payload, ctxCopy.opts)
		if reqCtx.Err() != nil {
			return
		}
		_ = screen.PostEvent(&agentResponseEvent{
			when:   time.Now(),
			gen:    gen,
			title:  title,
			body:   out,
			append: appendResp,
			err:    sendErr,
		})
	}()
}

type styledRespLine struct {
	text  string
	spans []highlight.Span
}

func (a *App) agentResponseStyledLines(innerW int) []styledRespLine {
	if a.agentRespLoading {
		if a.agentRespBody != "" {
			lines := a.renderAgentMarkdownLines(a.agentRespBody, innerW)
			return append(lines, styledRespLine{text: ""}, styledRespLine{text: "Expanding explanation…"})
		}
		return []styledRespLine{{text: "Waiting for agent response…"}}
	}
	return a.renderAgentMarkdownLines(a.agentRespBody, innerW)
}

// extractAgentTitle strips an optional leading "Title: ..." (or short "# ...") line
// from an agent response so the inline card can display it in the header bar.
func extractAgentTitle(body string) (title, rest string) {
	norm := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	first := 0
	for first < len(lines) && strings.TrimSpace(lines[first]) == "" {
		first++
	}
	if first >= len(lines) {
		return "", body
	}
	trimmed := strings.TrimSpace(lines[first])
	low := strings.ToLower(trimmed)
	var cand string
	switch {
	case strings.HasPrefix(low, "title:"):
		cand = strings.TrimSpace(trimmed[len("title:"):])
	case strings.HasPrefix(low, "**title:**"):
		cand = strings.TrimSpace(trimmed[len("**title:**"):])
	case strings.HasPrefix(trimmed, "# ") && len(trimmed) <= 72:
		c := strings.TrimSpace(trimmed[2:])
		cl := strings.ToLower(c)
		if cl != "what changed" && cl != "summary" && cl != "overview" && cl != "why it matters" {
			cand = c
		}
	}
	cand = strings.Trim(cand, "`\"'*")
	if cand == "" || len([]rune(cand)) > 72 {
		return "", body
	}
	next := first + 1
	for next < len(lines) && strings.TrimSpace(lines[next]) == "" {
		next++
	}
	if next >= len(lines) {
		return "", body
	}
	return cand, strings.Join(lines[next:], "\n")
}

func isMarkdownHeadingLine(s string) bool {
	tr := strings.TrimSpace(s)
	if tr == "" {
		return false
	}
	if tr[0] == '#' {
		i := 0
		for i < len(tr) && i < 6 && tr[i] == '#' {
			i++
		}
		return i > 0 && i < len(tr) && (tr[i] == ' ' || tr[i] == '\t')
	}
	return len(tr) >= 5 && strings.HasPrefix(tr, "**") && strings.HasSuffix(tr, "**") && strings.Count(tr, "**") == 2
}

func (a *App) renderAgentMarkdownLines(body string, innerW int) []styledRespLine {
	if innerW < 10 {
		innerW = 10
	}
	raw := strings.ReplaceAll(body, "\r\n", "\n")
	rawLines := strings.Split(raw, "\n")
	pal := paletteFromTheme(a.theme)
	rendered := renderMarkdownStream(rawLines, pal, a.hl)
	out := make([]styledRespLine, 0, len(rendered))
	for i, rl := range rendered {
		if rl.text == "" {
			out = append(out, styledRespLine{text: ""})
			continue
		}
		spans := rl.spans
		// Use calm Accent blue for section headings inside the inline card instead of coral Keyword/Type.
		if i < len(rawLines) && isMarkdownHeadingLine(rawLines[i]) && len(spans) > 0 {
			cp := make([]highlight.Span, len(spans))
			copy(cp, spans)
			for si := range cp {
				cp[si].FG = a.theme.Accent
			}
			spans = cp
		}
		if textDisplayWidth(rl.text) <= innerW {
			out = append(out, styledRespLine{text: rl.text, spans: spans})
			continue
		}
		// Wrap long lines cleanly while keeping short styled lines intact.
		for _, wline := range wordWrapLines(rl.text, innerW, 200) {
			out = append(out, styledRespLine{text: wline})
		}
	}
	return out
}

func (a *App) drawInlineAgentRow(x, y, w, inlineRow int) {
	if w <= 0 {
		return
	}
	baseBG := a.codeSurface(a.theme.BG)
	baseSt := tcell.StyleDefault.Background(baseBG).Foreground(a.theme.FG)
	fillRow(a.screen, x, y, w, baseSt)

	cx, cardW, innerW := a.inlineCardBounds(x, w)
	if cardW < 8 {
		return
	}
	lines := a.agentResponseStyledLinesCached(innerW)
	totalH := len(lines) + 2
	if inlineRow < 0 || inlineRow >= totalH {
		return
	}

	cardBG := a.surface(a.theme.InfoBG)
	bg := tcell.StyleDefault.Background(cardBG).Foreground(a.theme.FG)
	borderSt := bg.Foreground(a.theme.InfoFG)
	accentSt := bg.Foreground(a.theme.Accent).Bold(true)
	fillRow(a.screen, cx, y, cardW, bg)

	switch {
	case inlineRow == 0:
		// Top rounded border with inline title and clickable close glyph.
		a.screen.SetContent(cx, y, '╭', nil, borderSt)
		for c := 1; c < cardW-1; c++ {
			a.screen.SetContent(cx+c, y, '─', nil, borderSt)
		}
		a.screen.SetContent(cx+cardW-1, y, '╮', nil, borderSt)
		meta := a.agentRespTitle
		if meta == "" {
			meta = "agent"
		}
		closeX := cx + cardW - 5
		limitX := cx + cardW - 2
		if closeX > cx+6 {
			lbl := " ✕ "
			sx := drawText(a.screen, closeX, y, cx+cardW-1, lbl, bg.Foreground(a.theme.Muted))
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y:      y,
				startX: closeX,
				endX:   sx,
				key:    'q',
			})
			limitX = closeX - 1
		}
		if a.agentRespExtractedTitle != "" && !a.agentRespLoading {
			hx := drawTextEllipRight(a.screen, cx+2, y, limitX, " ✦ "+a.agentRespExtractedTitle, accentSt)
			if limitX-hx > textDisplayWidth(meta)+4 {
				drawTextEllipRight(a.screen, hx, y, limitX, " · "+meta+" ", bg.Foreground(a.theme.Muted))
			} else {
				drawText(a.screen, hx, y, limitX, " ", accentSt)
			}
		} else {
			header := " ✦ " + meta + " "
			if a.agentRespLoading {
				header = " ✦ " + meta + " · thinking… "
			}
			drawTextEllipRight(a.screen, cx+2, y, limitX, header, accentSt)
		}

	case inlineRow == totalH-1:
		// Bottom rounded border with compact clickable actions.
		a.screen.SetContent(cx, y, '╰', nil, borderSt)
		for c := 1; c < cardW-1; c++ {
			a.screen.SetContent(cx+c, y, '─', nil, borderSt)
		}
		a.screen.SetContent(cx+cardW-1, y, '╯', nil, borderSt)
		btnSt := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
		var btns []struct {
			key   rune
			label string
		}
		if a.agentRespLoading {
			btns = []struct {
				key   rune
				label string
			}{
				{'q', " Cancel "},
			}
		} else {
			btns = []struct {
				key   rune
				label string
			}{
				{'d', " Deeper "},
				{'a', " Add to source "},
				{'y', " Copy "},
				{'q', " Close "},
			}
		}
		bx := cx + 2
		for i, b := range btns {
			if i > 0 {
				bx++
			}
			if bx+textDisplayWidth(b.label) >= cx+cardW-1 {
				break
			}
			startX := bx
			bx = drawText(a.screen, bx, y, cx+cardW-2, b.label, btnSt)
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y:      y,
				startX: startX,
				endX:   bx,
				key:    b.key,
			})
		}

	default:
		// Styled markdown body row.
		li := inlineRow - 1
		a.screen.SetContent(cx, y, '│', nil, borderSt)
		a.screen.SetContent(cx+cardW-1, y, '│', nil, borderSt)
		sl := lines[li]
		drawStyledLine(a.screen, cx+2, y, cx+cardW-2, sl.text, sl.spans, bg)
	}
}

func (a *App) drawAgentResponseOverlay(w, h int) {
	a.agentRespBtns = a.agentRespBtns[:0]
	if !a.agentRespOpen || w < 28 || h < 10 {
		return
	}
	_, _, diffX, diffW := a.sidebarBounds(w)
	boxW := max(40, diffW-2)
	if boxW > w-2 {
		boxW = w - 2
	}
	bx := diffX + 1
	if bx+boxW > w {
		bx = max(0, w-boxW)
	}
	innerW := boxW - 4
	lines := a.agentResponseStyledLines(innerW)

	// Anchor inline directly below the explained line/selection inside the diff pane
	// so the code stays visible right above the card. Track diff scroll so the card
	// moves smoothly with the code when scrolling outside it.
	if a.scrollY != a.agentRespLastScrollY {
		a.agentRespAnchorY -= a.scrollY - a.agentRespLastScrollY
		a.agentRespLastScrollY = a.scrollY
	}
	diffTop := a.diffTopY()
	promptH := a.commitPromptBarHeight()
	diffBot := h - 1 - promptH
	if diffBot <= diffTop+6 {
		diffBot = h - 1
	}
	anchorY := a.agentRespAnchorY
	if anchorY < diffTop {
		anchorY = diffTop
	}
	if anchorY >= diffBot {
		anchorY = diffBot - 1
	}
	availBelow := diffBot - anchorY
	availAbove := anchorY - diffTop
	wantH := min(max(8, len(lines)+6), min(20, diffBot-diffTop))
	var by, boxH int
	if availBelow >= 8 || availBelow >= availAbove {
		by = anchorY
		boxH = min(wantH, availBelow)
	} else {
		boxH = min(wantH, availAbove)
		by = anchorY - boxH
	}
	if boxH < 7 {
		boxH = min(7, h-2)
		by = max(1, diffBot-boxH)
	}
	bodyH := boxH - 6 // header(2) + sep(1) + body + footer sep(1) + action bar(1) + bottom border(1)
	if bodyH < 1 {
		bodyH = 1
	}
	a.agentRespBox = [4]int{bx, by, boxW, boxH}
	maxScroll := max(0, len(lines)-bodyH)
	if a.agentRespScroll > maxScroll {
		a.agentRespScroll = maxScroll
	}
	if a.agentRespScroll < 0 {
		a.agentRespScroll = 0
	}

	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	borderSt := bg.Foreground(a.theme.Accent)
	sepSt := bg.Foreground(a.theme.Border)
	mutedSt := bg.Foreground(a.theme.Muted)

	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, borderSt)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, borderSt)
	}
	sepBotY := by + boxH - 3
	for c := 0; c < boxW; c++ {
		a.screen.SetContent(bx+c, by, '─', nil, borderSt)
		a.screen.SetContent(bx+c, by+2, '─', nil, sepSt)
		a.screen.SetContent(bx+c, sepBotY, '─', nil, sepSt)
		a.screen.SetContent(bx+c, by+boxH-1, '─', nil, borderSt)
	}
	a.screen.SetContent(bx, by, '╭', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, borderSt)
	a.screen.SetContent(bx, by+2, '├', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by+2, '┤', nil, borderSt)
	a.screen.SetContent(bx, sepBotY, '├', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, sepBotY, '┤', nil, borderSt)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, borderSt)

	title := a.agentRespTitle
	if title == "" {
		title = "Agent response"
	}
	drawTextEllipRight(a.screen, bx+2, by+1, bx+boxW-20, title, bg.Foreground(a.theme.Accent).Bold(true))
	scrollHint := "j/k scroll"
	if hx := bx + boxW - 2 - textDisplayWidth(scrollHint); hx > bx+20 {
		drawText(a.screen, hx, by+1, bx+boxW-2, scrollHint, mutedSt)
	}

	for i := 0; i < bodyH; i++ {
		li := a.agentRespScroll + i
		if li >= len(lines) {
			break
		}
		sl := lines[li]
		drawStyledLine(a.screen, bx+2, by+3+i, bx+boxW-2, sl.text, sl.spans, bg)
	}

	// Bottom clickable action bar.
	barY := by + boxH - 2
	cx := bx + 2
	btnSt := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
	btns := []struct {
		key   rune
		label string
	}{
		{'d', " d Deeper "},
		{'a', " a Add to source "},
		{'y', " y Copy "},
		{'q', " Esc Close "},
	}
	for i, b := range btns {
		if i > 0 {
			cx += 2
		}
		if cx+textDisplayWidth(b.label) >= bx+boxW-1 {
			break
		}
		startX := cx
		cx = drawText(a.screen, cx, barY, bx+boxW-2, b.label, btnSt)
		a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
			y:      barY,
			startX: startX,
			endX:   cx,
			key:    b.key,
		})
	}
}

func drawStyledLine(screen tcell.Screen, x, y, maxX int, text string, spans []highlight.Span, base tcell.Style) {
	if len(spans) == 0 {
		drawTextEllipRight(screen, x, y, maxX, text, base)
		return
	}
	cx := x
	pos := 0
	for _, sp := range spans {
		if sp.Start < pos || sp.End > len(text) || sp.End <= sp.Start {
			continue
		}
		if sp.Start > pos && cx < maxX {
			cx = drawText(screen, cx, y, maxX, text[pos:sp.Start], base)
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
		if cx < maxX {
			cx = drawText(screen, cx, y, maxX, text[sp.Start:sp.End], st)
		}
		pos = sp.End
	}
	if pos < len(text) && cx < maxX {
		drawText(screen, cx, y, maxX, text[pos:], base)
	}
}

func (a *App) handleAgentResponseAction(key rune) {
	switch key {
	case 'q':
		a.closeAgentResponse()
	case 'y':
		if a.agentRespBody != "" {
			_ = copyToClipboard(a.agentRespBody)
			a.statusMsg = "copied agent response"
		}
	case 'd':
		a.triggerAgentFollowUp("Go deeper on this explanation: cover non-obvious control flow, invariants, edge cases, and failure modes.", true)
	case 'a':
		payload := "Add a concise, high-signal comment or doc explanation directly to the relevant source code based on this explanation. Keep the edit minimal and follow repository conventions."
		if a.agentRespBody != "" {
			payload += "\n\nPrevious response:\n" + a.agentRespBody
		}
		if a.agentRespCtx.payload != "" {
			payload += "\n\nOriginal context:\n" + a.agentRespCtx.payload
		}
		if policy := a.commitEditPolicyInstruction(a.runCtx); policy != "" {
			payload += policy
		}
		a.agentSendOpts = a.agentRespCtx.opts
		a.sendDirectOrPick(a.runCtx, sendKindMessage, payload)
	}
}

func (a *App) handleAgentResponseKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.closeAgentResponse()
	case tcell.KeyUp:
		a.agentRespScroll--
	case tcell.KeyDown:
		a.agentRespScroll++
	case tcell.KeyPgUp:
		a.agentRespScroll -= 10
	case tcell.KeyPgDn:
		a.agentRespScroll += 10
	case tcell.KeyRune:
		switch ev.Rune() {
		case 'k':
			a.agentRespScroll--
		case 'j':
			a.agentRespScroll++
		case 'q', 'y', 'd', 'a':
			a.handleAgentResponseAction(ev.Rune())
		}
	}
	if a.agentRespScroll < 0 {
		a.agentRespScroll = 0
	}
	return false
}

func (a *App) handleAgentResponseMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	btns := ev.Buttons()
	if a.agentRespAnchored {
		// Truly inline in the diff stream: never swallow wheel events or diff clicks.
		if btns&tcell.Button1 != 0 {
			for _, bh := range a.agentRespBtns {
				if bh.y == my && mx >= bh.startX && mx < bh.endX {
					a.handleAgentResponseAction(bh.key)
					return true
				}
			}
		}
		return false
	}
	bx, by, bw, bh := a.agentRespBox[0], a.agentRespBox[1], a.agentRespBox[2], a.agentRespBox[3]
	inside := bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh
	if btns&tcell.WheelUp != 0 || btns&tcell.WheelDown != 0 {
		if !inside {
			// Let wheel events outside the card scroll the underlying diff pane.
			return false
		}
		if btns&tcell.WheelUp != 0 {
			a.agentRespScroll = max(0, a.agentRespScroll-3)
		} else {
			a.agentRespScroll += 3
		}
		return true
	}
	if btns&tcell.Button1 != 0 && inside {
		for _, bh := range a.agentRespBtns {
			if bh.y == my && mx >= bh.startX && mx < bh.endX {
				a.handleAgentResponseAction(bh.key)
				return true
			}
		}
		return true
	}
	return false
}
