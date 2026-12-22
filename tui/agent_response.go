package tui

import (
	"context"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/agents"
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
	a.agentRespOpen = false
	a.agentRespScroll = 0
	a.agentRespBtns = nil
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

func (a *App) renderAgentMarkdownLines(body string, innerW int) []styledRespLine {
	if innerW < 10 {
		innerW = 10
	}
	raw := strings.ReplaceAll(body, "\r\n", "\n")
	rawLines := strings.Split(raw, "\n")
	pal := paletteFromTheme(a.theme)
	rendered := renderMarkdownStream(rawLines, pal, a.hl)
	out := make([]styledRespLine, 0, len(rendered))
	for _, rl := range rendered {
		if rl.text == "" {
			out = append(out, styledRespLine{text: ""})
			continue
		}
		if textDisplayWidth(rl.text) <= innerW {
			out = append(out, styledRespLine{text: rl.text, spans: rl.spans})
			continue
		}
		// Wrap long lines cleanly while keeping short styled lines intact.
		for _, wline := range wordWrapLines(rl.text, innerW, 200) {
			out = append(out, styledRespLine{text: wline})
		}
	}
	return out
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
		a.triggerAgentFollowUp("Add a concise, high-signal comment or doc explanation directly to the relevant source code based on this explanation. Keep the edit minimal and follow repository conventions.", false)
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
