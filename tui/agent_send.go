package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/analytically/gdiff/vcs/reviewlog"
	"github.com/gdamore/tcell/v2"
)

type sendPayloadKind byte

const (
	sendKindCommit sendPayloadKind = iota
	sendKindPointer
	sendKindMessage
)

func (k sendPayloadKind) String() string {
	switch k {
	case sendKindPointer:
		return "pointer"
	case sendKindMessage:
		return "message"
	default:
		return "commit"
	}
}

func (a *App) openAgentPicker(ctx context.Context, kind sendPayloadKind) {
	a.openAgentPickerWithMessage(ctx, kind, "")
}

func (a *App) openAgentPickerWithMessage(ctx context.Context, kind sendPayloadKind, msg string) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.agentSessions = agents.Discover(ctx, a.opts.RepoDir)
	a.agentFilter = ""
	a.agentCursor = 0
	a.agentKind = kind
	a.agentMessage = msg
	a.agentEditMsg = kind == sendKindMessage && msg == "" && !a.sel.active
	a.showAgentPicker = true
}

func (a *App) filteredAgentSessions() []agents.Session {
	q := strings.ToLower(strings.TrimSpace(a.agentFilter))
	if q == "" {
		return a.agentSessions
	}
	var out []agents.Session
	for _, s := range a.agentSessions {
		hay := strings.ToLower(string(s.Provider) + " " + s.Title + " " + s.ID + " " + s.Branch + " " + s.CWD)
		if strings.Contains(hay, q) {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) handleAgentPickerKey(ctx context.Context, ev *tcell.EventKey) bool {
	if a.agentEditMsg {
		switch ev.Key() {
		case tcell.KeyEscape, tcell.KeyCtrlC:
			a.agentEditMsg = false
		case tcell.KeyCtrlU:
			a.agentMessage = ""
		case tcell.KeyEnter:
			a.agentEditMsg = false
			a.dispatchToSelectedAgent(ctx)
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			if len(a.agentMessage) > 0 {
				r := []rune(a.agentMessage)
				a.agentMessage = string(r[:len(r)-1])
			}
		case tcell.KeyRune:
			a.agentMessage += string(ev.Rune())
		}
		return false
	}

	sessions := a.filteredAgentSessions()
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.showAgentPicker = false
		a.pendingAgentDocked = false
	case tcell.KeyTab, tcell.KeyRight:
		a.agentKind = (a.agentKind + 1) % 3
	case tcell.KeyBacktab, tcell.KeyLeft:
		a.agentKind = (a.agentKind + 2) % 3
	case tcell.KeyCtrlU:
		a.agentFilter = ""
		a.agentCursor = 0
	case tcell.KeyCtrlE:
		a.agentEditMsg = true
	case tcell.KeyUp:
		if a.agentCursor > 0 {
			a.agentCursor--
		}
	case tcell.KeyDown:
		if a.agentCursor < len(sessions)-1 {
			a.agentCursor++
		}
	case tcell.KeyPgUp:
		if len(sessions) > 0 {
			a.agentCursor = max(0, a.agentCursor-10)
		}
	case tcell.KeyPgDn:
		if len(sessions) > 0 {
			a.agentCursor = min(len(sessions)-1, a.agentCursor+10)
		}
	case tcell.KeyHome:
		a.agentCursor = 0
	case tcell.KeyEnd:
		if len(sessions) > 0 {
			a.agentCursor = len(sessions) - 1
		}
	case tcell.KeyEnter:
		a.dispatchToSelectedAgent(ctx)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(a.agentFilter) > 0 {
			r := []rune(a.agentFilter)
			a.agentFilter = string(r[:len(r)-1])
			a.agentCursor = 0
		}
	case tcell.KeyRune:
		a.agentFilter += string(ev.Rune())
		a.agentCursor = 0
	}
	return false
}

type agentRowHit struct {
	y   int
	idx int
}

func (a *App) handleAgentPickerMouse(ctx context.Context, mx, my int, btns tcell.ButtonMask) bool {
	if !a.showAgentPicker {
		return false
	}
	sessions := a.filteredAgentSessions()
	if btns&tcell.WheelUp != 0 {
		if a.agentCursor > 0 {
			a.agentCursor--
		}
		return true
	}
	if btns&tcell.WheelDown != 0 {
		if a.agentCursor < len(sessions)-1 {
			a.agentCursor++
		}
		return true
	}
	if btns&tcell.Button1 == 0 {
		return true
	}
	bx, by, bw, bh := a.agentBox[0], a.agentBox[1], a.agentBox[2], a.agentBox[3]
	if bw <= 0 || mx < bx || mx >= bx+bw || my < by || my >= by+bh {
		a.showAgentPicker = false
		a.pendingAgentDocked = false
		return true
	}
	// Click mode tabs on header row.
	if my == by+1 {
		for _, th := range a.agentTabHits {
			if th[1] > th[0] && mx >= th[0] && mx < th[1] {
				a.agentKind = sendPayloadKind(th[2])
				return true
			}
		}
	}
	// Click session row to select and send.
	for _, rh := range a.agentRowHits {
		if rh.y == my && rh.idx >= 0 && rh.idx < len(sessions) {
			a.agentCursor = rh.idx
			a.dispatchToSelectedAgent(ctx)
			return true
		}
	}
	return true
}

func cleanAgentSessionTitle(raw string) string {
	s := strings.ReplaceAll(raw, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	// Strip leading markdown heading markers ("# ", "## ") from pasted prompt titles.
	for strings.HasPrefix(s, "#") {
		rest := strings.TrimLeft(s, "#")
		if len(rest) < len(s) && strings.HasPrefix(rest, " ") {
			s = strings.TrimSpace(rest)
			continue
		}
		break
	}
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

func (a *App) sendDirectOrPick(ctx context.Context, kind sendPayloadKind, msg string) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessions := agents.Discover(ctx, a.opts.RepoDir)
	if len(sessions) == 0 {
		a.openAgentPickerWithMessage(ctx, kind, msg)
		return
	}
	defName, _ := defaultOmarchyAgentAndModel()
	defLow := strings.ToLower(strings.TrimSpace(defName))
	pick := -1
	if defLow != "" {
		for i, s := range sessions {
			if s.SameRepo && strings.EqualFold(string(s.Provider), defLow) {
				pick = i
				break
			}
		}
		// Never fall through to `omarchy agent prompt <argv>` when AGY is the default agent;
		// route straight to a fresh warm `agy acp --stdio` session (no argv size limit).
		if pick < 0 && defLow == string(agents.ProviderAGY) {
			sessions = append([]agents.Session{{
				Provider: agents.ProviderAGY,
				Title:    "AGY (ACP session)",
				CWD:      a.opts.RepoDir,
				SameRepo: true,
			}}, sessions...)
			pick = 0
		}
	}
	if pick < 0 {
		for i, s := range sessions {
			if s.SameRepo {
				pick = i
				break
			}
		}
	}
	if pick < 0 {
		a.openAgentPickerWithMessage(ctx, kind, msg)
		return
	}
	a.agentSessions = sessions
	a.agentFilter = ""
	a.agentCursor = pick
	a.agentKind = kind
	a.agentMessage = msg
	a.agentEditMsg = false
	a.dispatchToSelectedAgent(ctx)
}

func (a *App) dispatchToSelectedAgent(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessions := a.filteredAgentSessions()
	if a.agentCursor < 0 || a.agentCursor >= len(sessions) {
		a.statusMsg = "no agent session selected"
		a.showAgentPicker = false
		a.pendingAgentDocked = false
		return
	}
	target := sessions[a.agentCursor]
	payload, record, err := a.buildAgentPayload(ctx, a.agentKind, a.agentMessage)
	if err != nil {
		a.pendingAgentDocked = false
		a.statusMsg = "agent payload error: " + err.Error()
		a.showAgentPicker = false
		a.pendingAgentDocked = false
		return
	}
	a.showAgentPicker = false
	sendOpts := a.agentSendOpts
	a.agentSendOpts = agents.SendOptions{}
	if sendOpts == (agents.SendOptions{}) {
		sendOpts = a.promptAGYOpts
	}
	if target.Provider == agents.ProviderOmarchy {
		if defName, _ := defaultOmarchyAgentAndModel(); strings.EqualFold(strings.TrimSpace(defName), string(agents.ProviderAGY)) {
			target = agents.Session{
				Provider: agents.ProviderAGY,
				Title:    "AGY (ACP session)",
				CWD:      a.opts.RepoDir,
				SameRepo: true,
			}
		}
	}
	if target.Provider == agents.ProviderAGY && a.promptAGYFresh {
		target.ID = ""
		a.promptAGYFresh = false
	}
	if target.Provider == agents.ProviderAGY && a.screen != nil && a.runCtx != nil {
		title := string(target.Provider)
		var metaParts []string
		if sendOpts.Effort != "" {
			metaParts = append(metaParts, sendOpts.Effort)
		}
		if sendOpts.Mode != "" {
			metaParts = append(metaParts, sendOpts.Mode)
		}
		if len(metaParts) > 0 {
			title += " (" + strings.Join(metaParts, ", ") + ")"
		}
		anchor := a.captureAgentRespAnchor()
		anchored := anchor.filePath != "" && !a.pendingAgentDocked
		a.pendingAgentDocked = false
		if anchored {
			if _, ok := a.pathIndex[anchor.filePath]; !ok {
				anchored = false
			}
		}
		a.cancelAgentResponse()
		a.clearInlineAgentBlocks()
		a.agentRespOpen = true
		a.agentRespLoading = true
		a.agentRespAnchored = anchored
		a.agentRespAnchor = anchor
		a.agentRespTitle = title
		a.agentRespExtractedTitle = ""
		a.agentRespBody = ""
		a.agentRespStreamBase = ""
		a.agentRespStreamBuf = ""
		a.agentRespThought = ""
		a.agentRespThoughtExpanded = false
		a.agentRespToolCalls = nil
		a.agentRespStartedAt = time.Now()
		a.agentRespSpinnerFrame = 0
		a.agentRespScroll = 0
		a.agentRespAutoFollow = true
		a.agentRespLastScrollY = a.scrollY
		if a.sel.active {
			_, _, y1, _ := a.sel.normalized()
			a.agentRespAnchorY = y1 + 1
		} else {
			a.agentRespAnchorY = a.diffTopY() + 1
		}
		a.agentRespCtx = agentRespContext{
			record:  record,
			target:  target,
			payload: payload,
			opts:    sendOpts,
			title:   title,
		}
		if anchored {
			a.syncInlineAgentLayout(a.diffPaneWidth())
		}
		a.commitPromptBuf = ""
		a.promptCursor = 0
		a.commitPromptFocused = false
		a.clearSelection()
		a.statusMsg = "asking " + string(target.Provider) + "…"
		reqCtx, cancel := context.WithCancel(a.runCtx)
		a.agentRespCancel = cancel
		gen := a.agentRespGen
		a.agentRespLoading = true
		a.sendAGYAsync(reqCtx, gen, target, payload, sendOpts, title, false)
		return
	}
	a.pendingAgentDocked = false
	msg, done, err := agents.StartSend(ctx, target, payload)
	if err != nil {
		// Copy to clipboard so the user never loses the payload if a CLI isn't ready.
		_ = copyToClipboard(payload)
		a.statusMsg = fmt.Sprintf("send failed (%v) — copied", err)
		return
	}
	a.commitPromptBuf = ""
	a.promptCursor = 0
	a.commitPromptFocused = false
	a.clearSelection()
	a.statusMsg = formatAgentSendStatus(target, msg)
	if done == nil {
		a.finishHandoff(&agentHandoffEvent{record: record})
		return
	}
	screen := a.screen
	if screen == nil {
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		select {
		case <-ctx.Done():
		case err := <-done:
			_ = screen.PostEvent(&agentHandoffEvent{when: time.Now(), provider: target.Provider, record: record, err: err})
		}
	}()
}

type agentHandoffEvent struct {
	when     time.Time
	provider agents.Provider
	record   func() error
	err      error
}

func (e *agentHandoffEvent) When() time.Time { return e.when }

func (a *App) finishHandoff(e *agentHandoffEvent) {
	if e.err != nil {
		a.statusMsg = fmt.Sprintf("%s handoff failed: %v", e.provider, e.err)
		return
	}
	if e.provider != "" {
		a.statusMsg = fmt.Sprintf("%s handoff completed", e.provider)
	}
	if e.record != nil {
		if err := e.record(); err != nil {
			a.statusMsg += " (review log: " + err.Error() + ")"
		}
	}
}

func formatAgentSendStatus(target agents.Session, msg string) string {
	if target.Provider == agents.ProviderOmarchy {
		if defName, _ := defaultOmarchyAgentAndModel(); defName != "" {
			return strings.Replace(msg, "omarchy", defName, 1)
		}
	}
	return msg
}

func (a *App) buildAgentPayload(ctx context.Context, kind sendPayloadKind, extraMsg string) (string, func() error, error) {
	var record func() error
	extraMsg = strings.TrimSpace(extraMsg)
	selCtx := a.selectedCodeContext()
	switch kind {
	case sendKindCommit:
		ref := a.opts.Target
		if a.opts.Source != changeset.SourceShow {
			if a.commitHash != "" {
				ref = a.commitHash
			} else {
				ref = "HEAD"
			}
		}
		pack, meta, err := git.BuildAgentReviewPack(ctx, a.opts.RepoDir, ref, a.notes, a.opts.Pathspecs, a.cov)
		if err != nil {
			return "", nil, err
		}
		if a.reviews != nil {
			var noteSummaries []string
			for _, n := range a.notes {
				noteSummaries = append(noteSummaries, n.Summary)
			}
			branch := reviewlog.CurrentBranch(ctx, a.opts.RepoDir)
			prev := a.reviews.EntryFor(meta.Subject, meta.Body, meta.Hash)
			store, uncovered := a.reviews, a.uncoveredAddedCount()
			record = func() error {
				store.RecordSent(meta.Hash, meta.Short, meta.Subject, meta.Body, branch, noteSummaries, uncovered)
				return store.Save()
			}
			if prev != nil && len(prev.Rounds) > 0 {
				pack = fmtPreviousRounds(prev.Rounds) + "\n" + pack
			}
		}
		var parts []string
		if extraMsg != "" {
			parts = append(parts, extraMsg)
		}
		if selCtx != "" && !strings.Contains(extraMsg, selCtx) && !strings.Contains(extraMsg, "Selected ") {
			parts = append(parts, selCtx)
		}
		parts = append(parts, pack)
		return strings.Join(parts, "\n\n"), record, nil

	case sendKindPointer:
		if strings.Contains(extraMsg, "Selected ") {
			return extraMsg, nil, nil
		}
		if selCtx != "" {
			if extraMsg != "" {
				return extraMsg + "\n\n" + selCtx, nil, nil
			}
			return selCtx, nil, nil
		}
		ptr := a.activeCodePointer()
		if extraMsg != "" {
			return ptr + "\n" + extraMsg, nil, nil
		}
		return ptr, nil, nil

	case sendKindMessage:
		if strings.Contains(extraMsg, "Selected ") {
			return extraMsg, nil, nil
		}
		if selCtx != "" {
			if extraMsg == "" {
				return selCtx, nil, nil
			}
			return extraMsg + "\n\n" + selCtx, nil, nil
		}
		ptr := a.activeCodePointer()
		if extraMsg == "" {
			return ptr, nil, nil
		}
		return extraMsg + "\n\nContext:\n" + ptr, nil, nil
	}
	return "", nil, fmt.Errorf("unknown payload kind")
}

// activeCodePointer returns the selected code range (if active) or a concise `path:line`
// pointer + code line for the top visible diff line.
func (a *App) activeCodePointer() string {
	if selCtx := a.selectedCodeContext(); selCtx != "" {
		return selCtx
	}
	if len(a.slots) == 0 {
		return "(no active file)"
	}
	fi := a.activeFileIdx()
	slot := &a.slots[fi]
	if slot.diff == nil || !slot.diff.Loaded || len(slot.diff.Hunks) == 0 {
		return fmt.Sprintf("File: `%s`", slot.entry.Path)
	}
	hdrH := a.streamCommitHeaderHeight()
	streamRow := a.scrollY - hdrH
	if streamRow < 0 {
		streamRow = 0
	}
	split := a.currentSplit()
	for step := 0; step < 8 && streamRow+step < a.layout.totalRows; step++ {
		idx, local := a.layout.locate(streamRow + step)
		if idx != fi {
			break
		}
		sr := resolveStreamRow(slot, idx, local, splitForFile(slot, split, a.layout.smart), a.opts.HunkHeaders, a.layout.fileGap, a.layout.hunkGap)
		switch sr.kind {
		case rowUnifiedLine:
			ln := slot.diff.Hunks[sr.hunkIdx].Lines[sr.lineIdx]
			lineNum := ln.NewNum
			if ln.Kind == changeset.LineDelete {
				lineNum = ln.OldNum
			}
			return fmt.Sprintf("`%s:%d`\n```\n%s\n```", slot.entry.Path, lineNum, ln.Text)
		case rowSplitLine:
			r := slot.diff.Hunks[sr.hunkIdx].SplitRows[sr.lineIdx]
			if r.HasNew {
				return fmt.Sprintf("`%s:%d`\n```\n%s\n```", slot.entry.Path, r.NewNum, r.NewText)
			}
			return fmt.Sprintf("`%s:%d`\n```\n%s\n```", slot.entry.Path, r.OldNum, r.OldText)
		}
	}
	return fmt.Sprintf("File: `%s`", slot.entry.Path)
}

func (a *App) drawAgentPicker(w, h int) {
	sessions := a.filteredAgentSessions()
	if a.agentCursor >= len(sessions) && len(sessions) > 0 {
		a.agentCursor = len(sessions) - 1
	}
	if a.agentCursor < 0 {
		a.agentCursor = 0
	}

	boxW := 78
	if boxW > w-4 {
		boxW = w - 4
	}
	if boxW < 34 || h < 8 {
		return
	}
	maxItems := 12
	if maxItems > h-7 {
		maxItems = h - 7
	}
	if maxItems < 1 {
		maxItems = 1
	}
	shown := len(sessions)
	if shown > maxItems {
		shown = maxItems
	}
	listRows := shown
	if listRows == 0 {
		listRows = 1
	}
	// Keep cursor inside visible scroll window.
	start := 0
	if len(sessions) > maxItems {
		if a.agentCursor >= maxItems {
			start = a.agentCursor - maxItems + 1
		}
		if start+maxItems > len(sessions) {
			start = len(sessions) - maxItems
		}
		if start < 0 {
			start = 0
		}
	}

	boxH := listRows + 5 // top border + tabs + input + divider + rows + bottom border
	bx := (w - boxW) / 2
	by := max(1, (h-boxH)/4)
	a.agentBox = [4]int{bx, by, boxW, boxH}
	a.agentTabHits = [3][3]int{}
	a.agentRowHits = a.agentRowHits[:0]

	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	border := bg.Foreground(a.theme.Accent)
	rule := bg.Foreground(a.theme.Border)
	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, border)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, border)
	}
	for c := 1; c < boxW-1; c++ {
		a.screen.SetContent(bx+c, by, '─', nil, border)
		a.screen.SetContent(bx+c, by+3, '─', nil, rule)
		a.screen.SetContent(bx+c, by+boxH-1, '─', nil, border)
	}
	a.screen.SetContent(bx, by, '╭', nil, border)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, border)
	a.screen.SetContent(bx, by+3, '├', nil, border)
	a.screen.SetContent(bx+boxW-1, by+3, '┤', nil, border)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, border)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, border)

	// Top border title + live session count / scroll range.
	drawText(a.screen, bx+2, by, bx+boxW-2, " Send to agent ", bg.Foreground(a.theme.Accent).Bold(true))
	countLabel := fmt.Sprintf(" %d session%s ", len(sessions), map[bool]string{true: "", false: "s"}[len(sessions) == 1])
	if len(sessions) > maxItems {
		countLabel = fmt.Sprintf(" %d–%d / %d ", start+1, start+shown, len(sessions))
	} else if strings.TrimSpace(a.agentFilter) != "" {
		countLabel = fmt.Sprintf(" %d / %d ", len(sessions), len(a.agentSessions))
	}
	if cw := textDisplayWidth(countLabel); bx+boxW-2-cw > bx+20 {
		drawText(a.screen, bx+boxW-2-cw, by, bx+boxW-1, countLabel, bg.Foreground(a.theme.Muted))
	}

	// Row 1: payload mode pill tabs (clickable and ←/→ switchable).
	cx := bx + 2
	for i, k := range []sendPayloadKind{sendKindCommit, sendKindPointer, sendKindMessage} {
		lbl := " " + k.String() + " "
		kst := bg.Foreground(a.theme.Muted)
		if k == a.agentKind {
			kst = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.Accent).Bold(true)
		}
		tx0 := cx
		cx = drawText(a.screen, cx, by+1, bx+boxW-2, lbl, kst)
		a.agentTabHits[i] = [3]int{tx0, cx, int(k)}
		cx++
	}
	if a.agentEditMsg {
		hintRight := "Editing message"
		if hw := textDisplayWidth(hintRight); bx+boxW-2-hw > cx+2 {
			drawText(a.screen, bx+boxW-2-hw, by+1, bx+boxW-2, hintRight, bg.Foreground(a.theme.ModFG).Bold(true))
		}
	} else if modeHint := "←/→ switch"; bx+boxW-2-textDisplayWidth(modeHint) > cx+2 {
		drawText(a.screen, bx+boxW-2-textDisplayWidth(modeHint), by+1, bx+boxW-2, modeHint, bg.Foreground(a.theme.Muted))
	}

	// Row 2: filter or inline message input prompt with placeholder.
	if a.agentEditMsg {
		px := drawText(a.screen, bx+2, by+2, bx+boxW-2, "› msg: ", bg.Foreground(a.theme.ModFG).Bold(true))
		if a.agentMessage == "" {
			a.screen.SetContent(px, by+2, '█', nil, bg.Foreground(a.theme.ModFG))
			drawTextEllipRight(a.screen, px+1, by+2, bx+boxW-2, " Type note to send…", bg.Foreground(a.theme.Muted))
		} else {
			px = drawText(a.screen, px, by+2, bx+boxW-3, a.agentMessage, bg.Foreground(a.theme.FG).Bold(true))
			a.screen.SetContent(px, by+2, '█', nil, bg.Foreground(a.theme.ModFG))
		}
	} else {
		px := drawText(a.screen, bx+2, by+2, bx+boxW-2, "› ", bg.Foreground(a.theme.Accent).Bold(true))
		if a.agentFilter == "" {
			a.screen.SetContent(px, by+2, '█', nil, bg.Foreground(a.theme.Accent))
			drawTextEllipRight(a.screen, px+1, by+2, bx+boxW-2, " Type to filter sessions…", bg.Foreground(a.theme.Muted))
		} else {
			px = drawText(a.screen, px, by+2, bx+boxW-3, a.agentFilter, bg.Foreground(a.theme.FG).Bold(true))
			a.screen.SetContent(px, by+2, '█', nil, bg.Foreground(a.theme.Accent))
		}
	}

	// Rows 4+: scrolling list with aligned provider column, status marker, and match highlight.
	if shown == 0 {
		drawTextEllipRight(a.screen, bx+3, by+4, bx+boxW-2, "No matching agent sessions found.", bg.Foreground(a.theme.Muted))
	} else {
		qLow := strings.ToLower(strings.TrimSpace(a.agentFilter))
		provW := 8
		for i := 0; i < shown; i++ {
			idx := start + i
			s := sessions[idx]
			ry := by + 4 + i
			a.agentRowHits = append(a.agentRowHits, agentRowHit{y: ry, idx: idx})

			isSel := idx == a.agentCursor
			st := bg
			if isSel {
				st = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
				fillRow(a.screen, bx+1, ry, boxW-2, st)
				a.screen.SetContent(bx+1, ry, '▎', nil, st.Foreground(a.theme.Accent).Bold(true))
			}

			pColor := a.providerColor(s.Provider)
			ix := drawTextEllipRight(a.screen, bx+3, ry, bx+3+provW, string(s.Provider), st.Foreground(pColor).Bold(true))
			for ix < bx+3+provW {
				a.screen.SetContent(ix, ry, ' ', nil, st)
				ix++
			}
			// Status dot: green ● for active same-repo session, muted · otherwise.
			if s.Provider == agents.ProviderOmarchy {
				ix = drawText(a.screen, ix, ry, bx+boxW-2, " ◆ ", st.Foreground(a.theme.AddFG))
			} else if s.SameRepo {
				ix = drawText(a.screen, ix, ry, bx+boxW-2, " ● ", st.Foreground(a.theme.AddFG))
			} else {
				ix = drawText(a.screen, ix, ry, bx+boxW-2, " · ", st.Foreground(a.theme.Border))
			}

			title := cleanAgentSessionTitle(s.Title)
			if title == "" {
				title = s.ID
			}
			titleSt := st
			if isSel {
				titleSt = st.Bold(true)
			}
			if qLow != "" {
				if spans := findAllCaseInsensitive(title, qLow); len(spans) > 0 {
					sp := spans[0]
					px := drawTextEllipRight(a.screen, ix, ry, bx+boxW-2, title[:sp.Start], titleSt)
					px = drawText(a.screen, px, ry, bx+boxW-2, title[sp.Start:sp.End], titleSt.Foreground(a.theme.Accent).Bold(true))
					drawTextEllipRight(a.screen, px, ry, bx+boxW-2, title[sp.End:], titleSt)
					continue
				}
			}
			drawTextEllipRight(a.screen, ix, ry, bx+boxW-2, title, titleSt)
		}
	}

	// Bottom border key legend.
	footer := " ←/→ mode · Ctrl-E msg · Enter send · Esc close "
	if a.agentEditMsg {
		footer = " Enter send · Ctrl-U clear · Esc back "
	}
	if textDisplayWidth(footer) < boxW-4 {
		drawText(a.screen, bx+2, by+boxH-1, bx+boxW-2, footer, bg.Foreground(a.theme.Muted))
	}
}

func (a *App) providerColor(p agents.Provider) tcell.Color {
	switch p {
	case agents.ProviderOmarchy:
		return a.theme.AddFG
	case agents.ProviderClaude:
		return a.theme.ModFG
	case agents.ProviderAGY:
		return a.theme.Accent
	case agents.ProviderCodex:
		return a.theme.HunkFG
	case agents.ProviderPi:
		return a.theme.RenFG
	default:
		return a.theme.FG
	}
}
