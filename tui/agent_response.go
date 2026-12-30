package tui

import (
	"context"
	"fmt"
	"sort"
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
	cardID string
	action string // "" | "toggle" | "delete" | "deeper" | "add" | "copy"
}

type agentRespContext struct {
	record  func() error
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
		if a.slots[i].inlineBlock.active || len(a.slots[i].inlineBlocks) > 0 {
			a.slots[i].inlineBlock = inlineAgentBlock{}
			a.slots[i].inlineBlocks = nil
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
	sig := ""
	if a.agentRespLoading {
		var b strings.Builder
		fmt.Fprintf(&b, "L:%d:%d:%t:%t", innerW, len(a.agentRespThought), a.agentRespThoughtExpanded, a.acpPermReq != nil)
		for _, tc := range a.agentRespToolCalls {
			fmt.Fprintf(&b, "|%s:%s:%d", tc.ID, tc.Status, tc.Count)
		}
		sig = b.String()
	}
	if a.agentRespCacheW == innerW && a.agentRespCacheLoading == a.agentRespLoading && a.agentRespCacheBody == a.agentRespBody && a.agentRespCacheSig == sig && a.agentRespCacheLines != nil {
		return a.agentRespCacheLines
	}
	lines := a.agentResponseStyledLines(innerW)
	a.agentRespCacheBody = a.agentRespBody
	a.agentRespCacheLoading = a.agentRespLoading
	a.agentRespCacheW = innerW
	a.agentRespCacheSig = sig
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
	split := a.currentSplit()
	_, _, innerW := a.inlineCardBounds(0, paneW)

	// Collect persisted cards for the active commit keyed by file slot index.
	liveActive := a.agentRespOpen && a.agentRespAnchored &&
		(a.agentRespAnchor.commitHash == "" || a.agentRespAnchor.commitHash == a.commitHash)
	perSlot := make(map[int][]inlineAgentBlock)
	for i := range a.persistedAgentCards {
		c := &a.persistedAgentCards[i]
		if c.CommitHash != a.commitHash {
			continue
		}
		if liveActive && c.matchesAnchor(a.agentRespAnchor) {
			// Replace persisted card with the live-updating card at the same anchor.
			continue
		}
		idx, ok := a.pathIndex[c.FilePath]
		if !ok || idx < 0 || idx >= len(a.slots) {
			continue
		}
		slot := &a.slots[idx]
		fileSplit := splitForFile(slot, split, a.layout.smart)
		if !c.IsHeader && c.LineNum > 0 && (slot.diff == nil || !slot.diff.Loaded) {
			// Preserve existing anchor while reloading so cards never jump to the file header.
			for _, prev := range slot.inlineBlocks {
				if prev.cardID == c.ID {
					perSlot[idx] = append(perSlot[idx], prev)
					break
				}
			}
			continue
		}
		hunkIdx, lineIdx, _ := resolveInlineAnchorInSlot(slot, fileSplit, c.anchor())
		wantH := 1
		if !c.Collapsed {
			wantH = len(a.persistedCardStyledLinesCached(c, innerW)) + 2
		}
		perSlot[idx] = append(perSlot[idx], inlineAgentBlock{
			active:  true,
			hunkIdx: hunkIdx,
			lineIdx: lineIdx,
			height:  wantH,
			cardID:  c.ID,
		})
	}

	// Include the live transient request card when active and matching this commit.
	if liveActive {
		if idx, ok := a.pathIndex[a.agentRespAnchor.filePath]; ok && idx >= 0 && idx < len(a.slots) {
			slot := &a.slots[idx]
			if !a.agentRespAnchor.isFileHeader && a.agentRespAnchor.lineNum > 0 && (slot.diff == nil || !slot.diff.Loaded) {
				// Preserve existing single-slot block while reloading (existing behavior).
				if slot.inlineBlock.active {
					a.agentRespInlineSlot = idx
					return
				}
			} else {
				lines := a.agentResponseStyledLinesCached(innerW)
				wantH := len(lines) + 2
				fileSplit := splitForFile(slot, split, a.layout.smart)
				hunkIdx, lineIdx, _ := resolveInlineAnchorInSlot(slot, fileSplit, a.agentRespAnchor)
				want := inlineAgentBlock{
					active:  true,
					hunkIdx: hunkIdx,
					lineIdx: lineIdx,
					height:  wantH,
					cardID:  liveAgentCardID,
				}
				perSlot[idx] = append(perSlot[idx], want)
				a.agentRespInlineSlot = idx
			}
		}
	}

	for i := range a.slots {
		want := perSlot[i]
		if len(want) > 1 {
			sort.SliceStable(want, func(a, b int) bool {
				if want[a].hunkIdx != want[b].hunkIdx {
					return want[a].hunkIdx < want[b].hunkIdx
				}
				return want[a].lineIdx < want[b].lineIdx
			})
		}
		// If a test directly populated slot.inlineBlock without persisted/live state, preserve it.
		if len(want) == 0 && len(a.slots[i].inlineBlocks) == 0 && a.slots[i].inlineBlock.active {
			continue
		}
		if !equalInlineBlocks(a.slots[i].inlineBlocks, want) {
			a.slots[i].inlineBlocks = want
			if len(want) == 1 {
				a.slots[i].inlineBlock = want[0]
			} else if len(want) == 0 {
				a.slots[i].inlineBlock = inlineAgentBlock{}
			}
			if i < len(a.layout.offsets) {
				a.layout.updateFile(a.slots, i, split, a.opts.HunkHeaders)
			}
		}
	}
}

func (a *App) cancelAgentResponse() {
	a.agentRespCtx.record = nil
	wasLoading := a.agentRespLoading
	if a.agentRespCancel != nil {
		a.agentRespCancel()
		a.agentRespCancel = nil
	}
	if wasLoading {
		a.cancelACPTurn()
	}
	a.agentRespGen++
	a.agentRespLoading = false
	a.agentRespThought = ""
}

func (a *App) closeAgentResponse() {
	wasLoading := a.agentRespLoading
	title := a.agentRespTitle
	a.cancelAgentResponse()
	a.agentRespTitle = ""
	a.agentRespExtractedTitle = ""
	a.agentRespOpen = false
	a.agentRespAnchored = false
	a.agentDrawerCollapsed = false
	a.agentRespBox = [4]int{}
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
	if appendResp {
		a.agentRespStreamBase = a.agentRespBody
	} else {
		a.agentRespStreamBase = ""
	}
	a.agentRespStreamBuf = ""
	a.agentRespThought = ""
	a.agentRespThoughtExpanded = false
	a.agentRespToolCalls = nil
	a.agentRespStartedAt = time.Now()
	a.agentRespSpinnerFrame = 0
	a.agentRespScroll = 0
	a.agentRespAutoFollow = true
	title := a.agentRespCtx.title
	if title == "" {
		title = string(a.agentRespCtx.target.Provider)
	}
	a.agentRespTitle = title
	a.statusMsg = "asking " + string(a.agentRespCtx.target.Provider) + "…"
	ctxCopy := a.agentRespCtx
	if ctxCopy.target.Provider == agents.ProviderAGY {
		a.sendAGYAsync(reqCtx, gen, ctxCopy.target, payload, ctxCopy.opts, title, appendResp)
		return
	}
	screen := a.screen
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
	if !a.agentRespLoading {
		return a.renderAgentMarkdownLines(a.agentRespBody, innerW)
	}
	var out []styledRespLine

	// 1) Collapsible Thought trace (AGY CLI style).
	if t := strings.TrimSpace(a.agentRespThought); t != "" {
		rawLines := strings.Split(strings.ReplaceAll(t, "\r\n", "\n"), "\n")
		var nonEmpty []string
		for _, rl := range rawLines {
			if s := strings.TrimSpace(rl); s != "" {
				nonEmpty = append(nonEmpty, s)
			}
		}
		if len(nonEmpty) > 0 {
			if a.agentRespThoughtExpanded {
				hdr := "▾ Thought"
				out = append(out, styledRespLine{
					text:  hdr,
					spans: []highlight.Span{{Start: 0, End: len(hdr), FG: a.theme.Muted, Bold: true}},
				})
				start := 0
				if len(nonEmpty) > 12 {
					start = len(nonEmpty) - 12
				}
				for _, nl := range nonEmpty[start:] {
					for _, wl := range wrapStyledLine("  "+nl, []highlight.Span{{Start: 0, End: len("  " + nl), FG: a.theme.Muted}}, innerW) {
						out = append(out, wl)
					}
				}
			} else {
				snippet := nonEmpty[len(nonEmpty)-1]
				line := "▸ Thought · " + snippet
				if textDisplayWidth(line) > innerW && innerW > 14 {
					runes := []rune(snippet)
					avail := max(4, innerW-textDisplayWidth("▸ Thought · …"))
					if len(runes) > avail {
						line = "▸ Thought · " + string(runes[:avail]) + "…"
					}
				}
				out = append(out, styledRespLine{
					text:  line,
					spans: []highlight.Span{{Start: 0, End: len(line), FG: a.theme.Muted}},
				})
			}
		}
	}

	// 2) Stacked tool-call timeline (● running, ✓ completed, ✗ failed).
	if n := len(a.agentRespToolCalls); n > 0 {
		start := 0
		if n > 5 {
			start = n - 5
			earlier := fmt.Sprintf("  … +%d earlier tool calls", start)
			out = append(out, styledRespLine{
				text:  earlier,
				spans: []highlight.Span{{Start: 0, End: len(earlier), FG: a.theme.Muted}},
			})
		}
		for _, tc := range a.agentRespToolCalls[start:] {
			glyph := "●"
			glyphFG := a.theme.WarnFG
			titleFG := a.theme.FG
			switch strings.ToLower(tc.Status) {
			case "completed", "done", "success":
				glyph = "✓"
				glyphFG = a.theme.AddFG
				titleFG = a.theme.Muted
			case "failed", "error", "cancelled":
				glyph = "✗"
				glyphFG = a.theme.DelFG
				titleFG = a.theme.DelFG
			}
			line := glyph + " " + tc.Title
			spans := []highlight.Span{
				{Start: 0, End: len(glyph), FG: glyphFG, Bold: true},
				{Start: len(glyph), End: len(line), FG: titleFG},
			}
			if tc.Count > 1 {
				cntStart := len(line)
				line += fmt.Sprintf(" ×%d", tc.Count)
				spans = append(spans, highlight.Span{Start: cntStart, End: len(line), FG: a.theme.Muted})
			}
			out = append(out, styledRespLine{
				text:  line,
				spans: spans,
			})
		}
	}

	// 3) Inline permission prompt if active on this card.
	if p := a.acpPermReq; p != nil && a.agentRespOpen && a.agentRespAnchored {
		if len(out) > 0 {
			out = append(out, styledRespLine{text: ""})
		}
		hdr := "● Permission requested"
		if t := strings.TrimSpace(p.req.ToolCall.Title); t != "" {
			hdr += ": " + t
		}
		out = append(out, styledRespLine{
			text:  hdr,
			spans: []highlight.Span{{Start: 0, End: len(hdr), FG: a.theme.WarnFG, Bold: true}},
		})
		var choices []string
		for i, o := range p.req.Options {
			if i >= 9 {
				break
			}
			choices = append(choices, fmt.Sprintf("[%d] %s", i+1, o.Name))
		}
		choices = append(choices, "[Esc] Cancel")
		optLine := "  " + strings.Join(choices, "  ")
		out = append(out, styledRespLine{
			text:  optLine,
			spans: []highlight.Span{{Start: 0, End: len(optLine), FG: a.theme.HeaderFG}},
		})
	}

	// 4) Live streaming Markdown response with trailing cursor block.
	if a.agentRespBody != "" {
		if len(out) > 0 {
			out = append(out, styledRespLine{text: ""})
		}
		mdLines := a.renderAgentMarkdownLines(a.agentRespBody, innerW)
		if len(mdLines) > 0 {
			last := &mdLines[len(mdLines)-1]
			curStart := len(last.text)
			last.text += " ▌"
			last.spans = append(last.spans, highlight.Span{Start: curStart, End: len(last.text), FG: a.theme.Accent})
		}
		out = append(out, mdLines...)
	} else if len(out) == 0 {
		wait := "Waiting for response…"
		out = append(out, styledRespLine{
			text:  wait,
			spans: []highlight.Span{{Start: 0, End: len(wait), FG: a.theme.Muted}},
		})
	}
	return out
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
	// Unwrap whole-line bold (**Title: ...**) before checking Title: prefix.
	unwrapped := trimmed
	if strings.HasPrefix(unwrapped, "**") && strings.HasSuffix(unwrapped, "**") && len(unwrapped) > 4 {
		unwrapped = strings.TrimSpace(unwrapped[2 : len(unwrapped)-2])
	}
	low := strings.ToLower(unwrapped)
	var cand string
	switch {
	case strings.HasPrefix(low, "title:"):
		cand = strings.TrimSpace(unwrapped[len("title:"):])
	case strings.HasPrefix(strings.ToLower(trimmed), "**title:**"):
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
	inFence := false
	for i, rl := range rendered {
		rawTr := ""
		if i < len(rawLines) {
			rawTr = strings.TrimSpace(rawLines[i])
		}
		if strings.HasPrefix(rawTr, "```") || strings.HasPrefix(rawTr, "~~~") {
			inFence = !inFence
		}
		if rl.text == "" {
			out = append(out, styledRespLine{text: ""})
			continue
		}
		spans := rl.spans
		// Quiet GitHub styling: calm HeaderFG bold for headings & neutral labels, amber WarnFG for risk labels.
		if !inFence && rawTr != "" {
			if isMarkdownHeadingLine(rawTr) && len(spans) > 0 {
				cp := make([]highlight.Span, len(spans))
				copy(cp, spans)
				for si := range cp {
					cp[si].FG = a.theme.HeaderFG
				}
				spans = cp
			} else {
				spans = styleBulletLeadIn(rl.text, spans, a.theme.HeaderFG, a.theme.WarnFG)
			}
		}
		if textDisplayWidth(rl.text) <= innerW {
			out = append(out, styledRespLine{text: rl.text, spans: spans})
			continue
		}
		// Wrap long lines on word boundaries while preserving inline syntax/bold/code spans.
		out = append(out, wrapStyledLine(rl.text, spans, innerW)...)
	}
	return out
}

func isRiskLeadLabel(label string) bool {
	low := strings.ToLower(label)
	for _, kw := range []string{"risk", "warn", "caveat", "danger", "panic", "race", "leak", "bug", "failure", "edge case"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// styleBulletLeadIn colors short bullet labels like "• What changed:" in HeaderFG bold
// and risk/warning labels like "• Subtle risk:" in WarnFG bold while preserving all other spans.
func styleBulletLeadIn(text string, spans []highlight.Span, neutralFG, riskFG tcell.Color) []highlight.Span {
	i := 0
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	const bullet = "• "
	if !strings.HasPrefix(text[i:], bullet) {
		return spans
	}
	labelStart := i + len(bullet)
	rest := text[labelStart:]
	colonRel := strings.IndexByte(rest, ':')
	if colonRel <= 0 || colonRel > 64 {
		return spans
	}
	// Require end-of-line or space after ':' so URLs ("https://") and C++ scopes ("a::b") don't match.
	afterColon := colonRel + 1
	if afterColon < len(rest) && rest[afterColon] != ' ' && rest[afterColon] != '\t' {
		return spans
	}
	label := rest[:colonRel]
	if strings.Contains(label, ". ") || len([]rune(label)) > 48 {
		return spans
	}
	leadFG := neutralFG
	if riskFG != 0 && isRiskLeadLabel(label) {
		leadFG = riskFG
	}
	labelEnd := labelStart + afterColon
	out := make([]highlight.Span, 0, len(spans)+2)
	inserted := false
	lead := highlight.Span{Start: labelStart, End: labelEnd, FG: leadFG, Bold: true}
	for _, sp := range spans {
		if sp.End <= labelStart {
			out = append(out, sp)
			continue
		}
		if sp.Start >= labelEnd {
			if !inserted {
				out = append(out, lead)
				inserted = true
			}
			out = append(out, sp)
			continue
		}
		if sp.Start < labelStart {
			left := sp
			left.End = labelStart
			out = append(out, left)
		}
		if !inserted {
			out = append(out, lead)
			inserted = true
		}
		if sp.End > labelEnd {
			right := sp
			right.Start = labelEnd
			out = append(out, right)
		}
	}
	if !inserted {
		out = append(out, lead)
	}
	return out
}

// wrapStyledLine wraps text on whitespace boundaries to maxW display columns while
// projecting every highlight.Span onto the corresponding wrapped output lines.
func wrapStyledLine(text string, spans []highlight.Span, maxW int) []styledRespLine {
	if maxW < 4 {
		maxW = 4
	}
	sliceSpans := func(start, end int) []highlight.Span {
		if len(spans) == 0 || end <= start {
			return nil
		}
		var out []highlight.Span
		for _, sp := range spans {
			if sp.End <= start {
				continue
			}
			if sp.Start >= end {
				break
			}
			ovS := max(sp.Start, start)
			ovE := min(sp.End, end)
			if ovE > ovS {
				out = append(out, highlight.Span{
					Start:     ovS - start,
					End:       ovE - start,
					FG:        sp.FG,
					Bold:      sp.Bold,
					Italic:    sp.Italic,
					Underline: sp.Underline,
				})
			}
		}
		return out
	}

	type wordRange struct {
		start int
		end   int
		w     int
	}
	n := len(text)
	var words []wordRange
	for i := 0; i < n; {
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		s := i
		for i < n && text[i] != ' ' && text[i] != '\t' {
			i++
		}
		words = append(words, wordRange{start: s, end: i, w: textDisplayWidth(text[s:i])})
	}
	if len(words) == 0 {
		return []styledRespLine{{text: ""}}
	}

	// Hanging indent for bullet continuation lines ("• ..." -> "  ...").
	hangPrefix := ""
	leadSp := 0
	for leadSp < n && text[leadSp] == ' ' {
		leadSp++
	}
	if strings.HasPrefix(text[leadSp:], "• ") && maxW > leadSp+6 {
		hangPrefix = text[:leadSp] + "  "
	}
	hangW := textDisplayWidth(hangPrefix)

	var out []styledRespLine
	emitRange := func(s, e int) {
		if len(out) == 0 || hangPrefix == "" {
			out = append(out, styledRespLine{text: text[s:e], spans: sliceSpans(s, e)})
			return
		}
		shifted := sliceSpans(s, e)
		shiftBy := len(hangPrefix)
		for i := range shifted {
			shifted[i].Start += shiftBy
			shifted[i].End += shiftBy
		}
		out = append(out, styledRespLine{text: hangPrefix + text[s:e], spans: shifted})
	}
	lineStart := words[0].start
	lineEnd := words[0].end
	lineW := words[0].w
	curLimit := maxW
	for i := 1; i < len(words); i++ {
		wd := words[i]
		gapW := textDisplayWidth(text[lineEnd:wd.start])
		if lineW+gapW+wd.w <= curLimit {
			lineEnd = wd.end
			lineW += gapW + wd.w
			continue
		}
		emitRange(lineStart, lineEnd)
		lineStart = wd.start
		lineEnd = wd.end
		lineW = wd.w
		if hangPrefix != "" {
			curLimit = max(4, maxW-hangW)
		}
	}
	emitRange(lineStart, lineEnd)
	return out
}

func (a *App) drawInlineAgentRow(x, y, w int, cardID string, inlineRow int) {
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
	card := a.persistedCardByID(cardID)
	var lines []styledRespLine
	var meta, extractedTitle string
	loading := false
	collapsed := false
	if card != nil {
		lines = a.persistedCardStyledLinesCached(card, innerW)
		meta = card.Meta
		extractedTitle = card.Title
		collapsed = card.Collapsed
	} else {
		lines = a.agentResponseStyledLinesCached(innerW)
		meta = a.agentRespTitle
		extractedTitle = a.agentRespExtractedTitle
		loading = a.agentRespLoading
	}
	if meta == "" {
		meta = "agent"
	}

	cardBG := a.surface(a.theme.HeaderBG)
	bg := tcell.StyleDefault.Background(cardBG).Foreground(a.theme.FG)
	borderSt := bg.Foreground(a.theme.Border)
	titleSt := bg.Foreground(a.theme.HeaderFG).Bold(true)
	closeSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.Muted)
	fillRow(a.screen, cx, y, cardW, bg)

	// Collapsed persisted card: flat single-row expandable pill (no dangling box corners).
	if collapsed && card != nil {
		if inlineRow != 0 {
			return
		}
		a.screen.SetContent(cx, y, '▎', nil, bg.Foreground(a.theme.Muted))
		closeX := cx + cardW - 5
		limitX := cx + cardW - 2
		if closeX > cx+6 {
			sx := drawText(a.screen, closeX, y, cx+cardW-1, " × ", closeSt)
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y: y, startX: closeX, endX: sx, key: 'q', cardID: card.ID, action: "delete",
			})
			limitX = closeX - 1
		}
		title := meta
		if extractedTitle != "" {
			title = extractedTitle
		}
		hx := drawTextEllipRight(a.screen, cx+2, y, limitX, "▸ "+title, titleSt)
		lineWord := "lines"
		if len(lines) == 1 {
			lineWord = "line"
		}
		suffix := fmt.Sprintf(" · %d %s", len(lines), lineWord)
		if limitX-hx > textDisplayWidth(suffix)+1 {
			drawTextEllipRight(a.screen, hx, y, limitX, suffix, bg.Foreground(a.theme.Muted))
		}
		a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
			y: y, startX: cx, endX: limitX, key: 't', cardID: card.ID, action: "toggle",
		})
		return
	}

	totalH := len(lines) + 2
	if inlineRow < 0 || inlineRow >= totalH {
		return
	}

	switch {
	case inlineRow == 0:
		// Top rounded border with inline title, collapse toggle, and clickable delete/close glyph.
		a.screen.SetContent(cx, y, '╭', nil, borderSt)
		for c := 1; c < cardW-1; c++ {
			a.screen.SetContent(cx+c, y, '─', nil, borderSt)
		}
		a.screen.SetContent(cx+cardW-1, y, '╮', nil, borderSt)
		closeX := cx + cardW - 5
		limitX := cx + cardW - 2
		if closeX > cx+6 {
			sx := drawText(a.screen, closeX, y, cx+cardW-1, " × ", closeSt)
			delAction := ""
			cid := ""
			if card != nil {
				delAction = "delete"
				cid = card.ID
			}
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y:      y,
				startX: closeX,
				endX:   sx,
				key:    'q',
				cardID: cid,
				action: delAction,
			})
			limitX = closeX - 1
		}
		prefix := " ✦ "
		if card != nil {
			prefix = " ▾ "
		}
		if extractedTitle != "" {
			if loading {
				elapsed := a.agyElapsedLabel()
				suffix := " · thinking… "
				if elapsed != "" {
					suffix = " · " + elapsed + " "
				}
				suffixW := textDisplayWidth(suffix)
				titleMax := limitX
				if limitX-(cx+2) > suffixW+12 {
					titleMax = limitX - suffixW
				}
				hx := drawTextEllipRight(a.screen, cx+2, y, titleMax, " "+a.agySpinnerGlyph()+" "+extractedTitle, titleSt)
				if limitX-hx >= suffixW {
					drawText(a.screen, hx, y, limitX, suffix, bg.Foreground(a.theme.Muted))
				} else {
					drawText(a.screen, hx, y, limitX, " ", titleSt)
				}
			} else {
				drawTextEllipRight(a.screen, cx+2, y, limitX, prefix+extractedTitle+" ", titleSt)
			}
		} else {
			header := prefix + meta + " "
			if loading {
				header = " " + a.agySpinnerGlyph() + " Working… "
				if elapsed := a.agyElapsedLabel(); elapsed != "" {
					header = " " + a.agySpinnerGlyph() + " Working… · " + elapsed + " "
				}
			}
			drawTextEllipRight(a.screen, cx+2, y, limitX, header, titleSt)
		}
		if card != nil {
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y: y, startX: cx, endX: limitX, key: 't', cardID: card.ID, action: "toggle",
			})
		}

	case inlineRow == totalH-1:
		// Bottom rounded border with compact clickable actions.
		a.screen.SetContent(cx, y, '╰', nil, borderSt)
		for c := 1; c < cardW-1; c++ {
			a.screen.SetContent(cx+c, y, '─', nil, borderSt)
		}
		a.screen.SetContent(cx+cardW-1, y, '╯', nil, borderSt)
		btnSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.FooterFG)
		type btnSpec struct {
			key    rune
			action string
			label  string
		}
		var btns []btnSpec
		if loading {
			btns = []btnSpec{{'q', "", " Cancel "}}
		} else if card != nil {
			btns = []btnSpec{
				{'d', "deeper", " Dig deeper "},
				{'a', "add", " Add comment "},
				{'y', "copy", " Copy "},
				{'t', "toggle", " Collapse "},
			}
		} else {
			btns = []btnSpec{
				{'d', "", " Dig deeper "},
				{'a', "", " Add comment "},
				{'y', "", " Copy "},
				{'q', "", " Close "},
			}
		}
		totalBtnW := 0
		for i, b := range btns {
			if i > 0 {
				totalBtnW++
			}
			totalBtnW += textDisplayWidth(b.label)
		}
		bx := cx + cardW - 2 - totalBtnW
		if bx < cx+2 {
			bx = cx + 2
		}
		cid := ""
		if card != nil {
			cid = card.ID
		}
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
				cardID: cid,
				action: b.action,
			})
		}

	default:
		// Styled markdown body row.
		li := inlineRow - 1
		a.screen.SetContent(cx, y, '│', nil, borderSt)
		a.screen.SetContent(cx+cardW-1, y, '│', nil, borderSt)
		sl := lines[li]
		drawStyledLine(a.screen, cx+2, y, cx+cardW-2, sl.text, sl.spans, bg)
		if loading && (strings.HasPrefix(sl.text, "▸ Thought") || sl.text == "▾ Thought") {
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y: y, startX: cx + 2, endX: cx + cardW - 2, action: "toggle_thought",
			})
		}
	}
}

func (a *App) agentDrawerHeight() int {
	if !a.agentRespOpen || a.agentRespAnchored || a.width < 28 || a.height < 12 {
		return 0
	}
	if a.agentDrawerCollapsed {
		return 2
	}
	promptH := a.commitPromptBarHeight()
	avail := a.height - topBodyY - 1 - promptH - a.pinnedCommitHeaderHeight()
	maxH := max(4, avail-5)
	if avail < 6 {
		return 0
	}
	if a.agentDrawerCustomH > 0 {
		h := a.agentDrawerCustomH
		if h < 4 {
			h = 4
		}
		if h > maxH {
			h = maxH
		}
		return h
	}
	_, _, _, diffW := a.sidebarBounds(a.width)
	innerW := max(10, diffW-4)
	lines := a.agentResponseStyledLinesCached(innerW)
	want := len(lines) + 2 // top border (with inline title/spinner) + body + action row
	if want < 6 {
		want = 6
	}
	capH := min(14, maxH)
	if want > capH {
		want = capH
	}
	return want
}

func (a *App) drawAgentResponseOverlay(w, h int) {
	a.agentRespBtns = a.agentRespBtns[:0]
	boxH := a.agentDrawerHeight()
	if boxH <= 0 || !a.agentRespOpen || w < 28 || h < 12 {
		a.agentRespBox = [4]int{}
		return
	}
	_, borderX, diffX, diffW := a.sidebarBounds(w)
	bx := diffX
	boxW := diffW
	if boxW < 12 {
		bx = 0
		boxW = w
	}
	promptH := a.commitPromptBarHeight()
	by := h - 1 - promptH - boxH
	innerW := max(10, boxW-4)
	lines := a.agentResponseStyledLinesCached(innerW)

	a.agentRespBox = [4]int{bx, by, boxW, boxH}
	bodyH := max(0, boxH-2) // top border(1, with inline title/spinner) + body + action bar(1)
	if a.agentDrawerCollapsed {
		bodyH = 0
	}
	maxScroll := 0
	if bodyH > 0 {
		maxScroll = max(0, len(lines)-bodyH)
	}
	if a.agentRespAutoFollow && a.agentRespLoading && bodyH > 0 {
		a.agentRespScroll = maxScroll
	}
	if a.agentRespScroll > maxScroll {
		a.agentRespScroll = maxScroll
	}
	if a.agentRespScroll < 0 {
		a.agentRespScroll = 0
	}

	drawerBG := a.surface(a.theme.InfoBG)
	bg := tcell.StyleDefault.Background(drawerBG).Foreground(a.theme.FG)
	borderColor := a.theme.Border
	if a.draggingAgentDrawer {
		borderColor = a.theme.Accent
	}
	borderSt := tcell.StyleDefault.Background(a.surface(a.theme.BG)).Foreground(borderColor)
	sideSt := bg.Foreground(borderColor)
	mutedSt := bg.Foreground(a.theme.Muted)

	// Top border with inline title/spinner on left, centered ↕ drag handle, and scroll indicator on right.
	for c := bx; c < bx+boxW-1; c++ {
		a.screen.SetContent(c, by, '─', nil, borderSt)
	}
	a.screen.SetContent(bx+boxW-1, by, '┐', nil, borderSt)
	if bx > 0 && borderX >= 0 {
		teeFG := a.theme.Border
		if !a.commitPromptFocused || a.draggingSidebar || a.draggingAgentDrawer {
			teeFG = a.theme.Accent
		}
		a.screen.SetContent(borderX, by, '├', nil, tcell.StyleDefault.Background(a.surface(a.theme.BG)).Foreground(teeFG))
	} else {
		a.screen.SetContent(bx, by, '┌', nil, borderSt)
	}
	title := a.agentRespExtractedTitle
	if title == "" && a.agentRespTitle != "" && a.agentRespTitle != "agy" && !strings.HasPrefix(a.agentRespTitle, "agy (") {
		title = a.agentRespTitle
	}
	gripX := bx + boxW
	if boxW >= 18 {
		grip := " ↕ "
		gripSt := borderSt.Foreground(a.theme.Muted)
		if a.draggingAgentDrawer {
			gripSt = borderSt.Foreground(a.theme.Accent).Bold(true)
		}
		gripX = bx + (boxW-textDisplayWidth(grip))/2
		drawText(a.screen, gripX, by, bx+boxW-2, grip, gripSt)
	}
	if !a.agentDrawerCollapsed {
		titleMax := gripX - 1
		if titleMax > bx+6 {
			titleBorderSt := borderSt.Foreground(a.theme.HeaderFG).Bold(true)
			if a.agentRespLoading {
				elapsed := a.agyElapsedLabel()
				lbl := " " + a.agySpinnerGlyph()
				if title != "" {
					lbl += " " + title
				}
				if elapsed != "" {
					lbl += " · " + elapsed
				}
				lbl += " "
				drawTextEllipRight(a.screen, bx+1, by, titleMax, lbl, titleBorderSt)
			} else if title != "" {
				drawTextEllipRight(a.screen, bx+1, by, titleMax, " "+title+" ", titleBorderSt)
			}
		}
	}
	if bodyH > 0 && len(lines) > bodyH {
		ind := fmt.Sprintf(" %d–%d / %d ", a.agentRespScroll+1, min(len(lines), a.agentRespScroll+bodyH), len(lines))
		ix := bx + boxW - 2 - textDisplayWidth(ind)
		if ix > bx+boxW/2+4 {
			drawText(a.screen, ix, by, bx+boxW-2, ind, borderSt.Foreground(a.theme.FooterFG))
		}
	}

	// Fill background & side borders.
	for r := 1; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		if bx == 0 {
			a.screen.SetContent(bx, by+r, '│', nil, sideSt)
		}
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, sideSt)
	}

	// Collapsed single-row header bar.
	if a.agentDrawerCollapsed {
		headerY := by + 1
		closeX := bx + boxW - 5
		limitX := bx + boxW - 2
		closeSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.Muted)
		if closeX > bx+8 {
			sx := drawText(a.screen, closeX, headerY, bx+boxW-1, " × ", closeSt)
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y: headerY, startX: closeX, endX: sx, key: 'q',
			})
			limitX = closeX - 1
		}
		colTitle := title
		if colTitle == "" {
			colTitle = "Response"
		}
		hx := drawTextEllipRight(a.screen, bx+2, headerY, limitX, "▸ "+colTitle, bg.Foreground(a.theme.HeaderFG).Bold(true))
		lineWord := "lines"
		if len(lines) == 1 {
			lineWord = "line"
		}
		suffix := fmt.Sprintf(" · %d %s", len(lines), lineWord)
		if limitX-hx > textDisplayWidth(suffix)+1 {
			drawTextEllipRight(a.screen, hx, headerY, limitX, suffix, mutedSt)
		}
		a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
			y: headerY, startX: bx, endX: limitX, action: "toggle_drawer",
		})
		return
	}

	// Scrollable body rows (start immediately beneath the top border).
	for i := 0; i < bodyH; i++ {
		li := a.agentRespScroll + i
		if li >= len(lines) {
			break
		}
		sl := lines[li]
		ry := by + 1 + i
		drawStyledLine(a.screen, bx+2, ry, bx+boxW-2, sl.text, sl.spans, bg)
		if a.agentRespLoading && (strings.HasPrefix(sl.text, "▸ Thought") || sl.text == "▾ Thought") {
			a.agentRespBtns = append(a.agentRespBtns, agentRespBtnHit{
				y: ry, startX: bx + 2, endX: bx + boxW - 2, action: "toggle_thought",
			})
		}
	}

	// Bottom clickable action bar (sits flush above the prompt bar).
	barY := by + boxH - 1
	btnSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.FooterFG)
	btns := []struct {
		key   rune
		label string
	}{
		{'d', " d Dig deeper "},
		{'a', " a Add comment "},
		{'y', " y Copy "},
		{'q', " Esc Close "},
	}
	if a.agentRespLoading {
		btns = []struct {
			key   rune
			label string
		}{{'q', " Esc Cancel "}}
	}
	totalBtnW := 0
	for i, b := range btns {
		if i > 0 {
			totalBtnW++
		}
		totalBtnW += textDisplayWidth(b.label)
	}
	cx := bx + boxW - 2 - totalBtnW
	if cx < bx+2 {
		cx = bx + 2
	}
	for i, b := range btns {
		if i > 0 {
			cx++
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

func (a *App) maxAgentRespOverlayScroll() int {
	boxH := a.agentDrawerHeight()
	if boxH <= 2 || a.agentDrawerCollapsed {
		return 0
	}
	_, _, _, diffW := a.sidebarBounds(a.width)
	boxW := diffW
	if boxW < 12 {
		boxW = a.width
	}
	innerW := max(10, boxW-4)
	lines := a.agentResponseStyledLinesCached(innerW)
	bodyH := boxH - 2
	return max(0, len(lines)-bodyH)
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
	maxS := a.maxAgentRespOverlayScroll()
	if a.agentRespScroll > maxS {
		a.agentRespScroll = maxS
	}
	a.agentRespAutoFollow = a.agentRespScroll >= maxS
	return false
}

func (a *App) handleAgentCardButton(bh agentRespBtnHit) {
	if bh.action == "toggle_drawer" {
		if a.agentDrawerCollapsed {
			a.agentDrawerCollapsed = false
			a.agentDrawerCustomH = a.prevAgentDrawerH
		} else {
			a.prevAgentDrawerH = a.agentDrawerCustomH
			a.agentDrawerCollapsed = true
		}
		a.clampScroll(a.bodyH())
		return
	}
	if bh.action == "toggle_thought" {
		a.agentRespThoughtExpanded = !a.agentRespThoughtExpanded
		a.agentRespCacheLines = nil
		if a.agentRespAnchored {
			a.syncInlineAgentLayout(a.diffPaneWidth())
		}
		return
	}
	if bh.cardID == "" || bh.action == "" {
		a.handleAgentResponseAction(bh.key)
		return
	}
	switch bh.action {
	case "toggle":
		a.togglePersistedAgentCard(bh.cardID)
	case "delete":
		a.deletePersistedAgentCard(bh.cardID)
	case "copy":
		if c := a.persistedCardByID(bh.cardID); c != nil {
			_ = copyToClipboard(c.Body)
			a.statusMsg = "copied agent response"
		}
	case "deeper":
		if c := a.persistedCardByID(bh.cardID); c != nil {
			a.agentRespAnchor = c.anchor()
			a.agentRespAnchored = true
			a.agentRespTitle = c.Meta
			a.agentRespExtractedTitle = c.Title
			a.agentRespBody = c.Body
			a.agentRespOpen = true
			if a.agentRespCtx.target.Provider == "" {
				prov := agents.ProviderAGY
				effort := "low"
				metaLow := strings.ToLower(c.Meta)
				if strings.Contains(metaLow, "claude") {
					prov = agents.ProviderClaude
				} else if strings.Contains(metaLow, "codex") {
					prov = agents.ProviderCodex
				}
				if strings.Contains(metaLow, "(high)") {
					effort = "high"
				} else if strings.Contains(metaLow, "(medium)") {
					effort = "medium"
				}
				loc := c.FilePath
				if c.LineNum > 0 {
					loc = fmt.Sprintf("%s:%d", c.FilePath, c.LineNum)
				}
				a.agentRespCtx = agentRespContext{
					target:  agents.Session{Provider: prov, CWD: a.opts.RepoDir},
					payload: fmt.Sprintf("Location: %s", loc),
					opts:    agents.SendOptions{Effort: effort},
					title:   c.Meta,
				}
			}
			a.handleAgentResponseAction('d')
		}
	case "add":
		if c := a.persistedCardByID(bh.cardID); c != nil {
			a.agentRespBody = c.Body
			a.agentRespAnchor = c.anchor()
			a.handleAgentResponseAction('a')
		}
	default:
		a.handleAgentResponseAction(bh.key)
	}
}

func (a *App) handleAgentResponseMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	btns := ev.Buttons()
	if a.agentRespAnchored || !a.agentRespOpen {
		// Truly inline in the diff stream: never swallow wheel events or diff clicks.
		if btns&tcell.Button1 != 0 {
			for _, bh := range a.agentRespBtns {
				if bh.y == my && mx >= bh.startX && mx < bh.endX {
					a.handleAgentCardButton(bh)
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
		maxS := a.maxAgentRespOverlayScroll()
		step := a.wheelStepLines()
		if btns&tcell.WheelUp != 0 {
			a.agentRespScroll = max(0, a.agentRespScroll-step)
			a.agentRespAutoFollow = false
		} else {
			a.agentRespScroll = min(maxS, a.agentRespScroll+step)
			a.agentRespAutoFollow = a.agentRespScroll >= maxS
		}
		return true
	}
	if btns&tcell.Button1 != 0 && inside && my > by {
		for _, bh := range a.agentRespBtns {
			if bh.y == my && mx >= bh.startX && mx < bh.endX {
				a.handleAgentCardButton(bh)
				return true
			}
		}
		return true
	}
	return false
}
