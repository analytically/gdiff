package tui

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
)

type agentResponseEvent struct {
	when  time.Time
	title string
	body  string
	err   error
}

func (e *agentResponseEvent) When() time.Time { return e.when }

func (a *App) closeAgentResponse() {
	a.agentRespOpen = false
	a.agentRespLoading = false
	a.agentRespScroll = 0
}

func (a *App) agentResponseLines(innerW int) []string {
	if a.agentRespLoading {
		return []string{"Waiting for agent response…"}
	}
	if innerW < 10 {
		innerW = 10
	}
	raw := strings.ReplaceAll(a.agentRespBody, "\r\n", "\n")
	rawLines := strings.Split(raw, "\n")
	var out []string
	for _, line := range rawLines {
		if line == "" {
			out = append(out, "")
			continue
		}
		wrapped := wordWrapLines(line, innerW, 200)
		if len(wrapped) == 0 {
			out = append(out, "")
			continue
		}
		out = append(out, wrapped...)
	}
	return out
}

func (a *App) drawAgentResponseOverlay(w, h int) {
	if !a.agentRespOpen || w < 24 || h < 8 {
		return
	}
	boxW := min(max(44, w-8), 110)
	boxH := min(max(10, h-6), 34)
	bx := (w - boxW) / 2
	by := (h - boxH) / 2
	innerW := boxW - 4
	bodyH := boxH - 4

	lines := a.agentResponseLines(innerW)
	maxScroll := max(0, len(lines)-bodyH)
	if a.agentRespScroll > maxScroll {
		a.agentRespScroll = maxScroll
	}
	if a.agentRespScroll < 0 {
		a.agentRespScroll = 0
	}

	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	borderSt := bg.Foreground(a.theme.Accent)
	mutedSt := bg.Foreground(a.theme.Muted)

	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, borderSt)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, borderSt)
	}
	for c := 0; c < boxW; c++ {
		a.screen.SetContent(bx+c, by, '─', nil, borderSt)
		a.screen.SetContent(bx+c, by+2, '─', nil, bg.Foreground(a.theme.Border))
		a.screen.SetContent(bx+c, by+boxH-1, '─', nil, borderSt)
	}
	a.screen.SetContent(bx, by, '╭', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, borderSt)
	a.screen.SetContent(bx, by+2, '├', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by+2, '┤', nil, borderSt)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, borderSt)

	title := a.agentRespTitle
	if title == "" {
		title = "Agent response"
	}
	drawTextEllipRight(a.screen, bx+2, by+1, bx+boxW-24, title, bg.Foreground(a.theme.Accent).Bold(true))
	hint := "j/k scroll · y copy · Esc close"
	if hx := bx + boxW - 2 - textDisplayWidth(hint); hx > bx+20 {
		drawText(a.screen, hx, by+1, bx+boxW-2, hint, mutedSt)
	}

	for i := 0; i < bodyH; i++ {
		li := a.agentRespScroll + i
		if li >= len(lines) {
			break
		}
		drawTextEllipRight(a.screen, bx+2, by+3+i, bx+boxW-2, lines[li], bg)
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
		case 'q':
			a.closeAgentResponse()
		case 'k':
			a.agentRespScroll--
		case 'j':
			a.agentRespScroll++
		case 'y':
			if a.agentRespBody != "" {
				_ = copyToClipboard(a.agentRespBody)
				a.statusMsg = "copied agent response"
			}
		}
	}
	if a.agentRespScroll < 0 {
		a.agentRespScroll = 0
	}
	return false
}
