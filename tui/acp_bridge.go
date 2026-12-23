package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/analytically/gdiff/agent/acp"
	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/diag"
	"github.com/gdamore/tcell/v2"
)

type agyToolCall struct {
	ID       string
	Title    string
	Status   string
	Count    int
	Statuses map[string]string
}

type agySpinnerTickEvent struct {
	when time.Time
	gen  uint64
}

func (e *agySpinnerTickEvent) When() time.Time { return e.when }

var agySpinnerFrames = []rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'}

func (a *App) agySpinnerGlyph() string {
	return string(agySpinnerFrames[a.agentRespSpinnerFrame%len(agySpinnerFrames)])
}

func (a *App) agyElapsedLabel() string {
	if a.agentRespStartedAt.IsZero() {
		return ""
	}
	d := time.Since(a.agentRespStartedAt)
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second)
	return fmt.Sprintf("%dm%02ds", mins, secs)
}

func (a *App) startAGYSpinner(reqCtx context.Context, gen uint64) {
	screen := a.screen
	if screen == nil {
		return
	}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		tk := time.NewTicker(120 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-reqCtx.Done():
				return
			case now := <-tk.C:
				_ = screen.PostEvent(&agySpinnerTickEvent{when: now, gen: gen})
			}
		}
	}()
}

func isInternalAGYToolCall(title string) bool {
	norm := strings.ReplaceAll(strings.ToLower(title), "\\", "/")
	if strings.Contains(norm, ".gemini/antigravity-cli/mcp/") {
		return true
	}
	if strings.Contains(norm, ".gemini/antigravity-cli/brain/") && strings.Contains(norm, "/.system_generated/") {
		return true
	}
	return false
}

func aggregateToolStatus(statuses map[string]string) string {
	hasFail := false
	for _, st := range statuses {
		low := strings.ToLower(st)
		if low == "" || low == "in_progress" || low == "pending" {
			return "in_progress"
		}
		if low == "failed" || low == "error" || low == "cancelled" {
			hasFail = true
		}
	}
	if hasFail {
		return "failed"
	}
	return "completed"
}

func (a *App) upsertToolCall(id, title, status string) {
	title = strings.TrimSpace(title)
	if isInternalAGYToolCall(title) {
		return
	}
	if id == "" {
		id = title
	}
	if id == "" {
		return
	}
	// 1) Update existing row that already tracks this exact toolCallId (never double-counts).
	for i := range a.agentRespToolCalls {
		tc := &a.agentRespToolCalls[i]
		if _, ok := tc.Statuses[id]; ok {
			if title != "" {
				tc.Title = title
			}
			tc.Statuses[id] = status
			tc.Status = aggregateToolStatus(tc.Statuses)
			tc.Count = len(tc.Statuses)
			return
		}
	}
	if title == "" {
		title = id
	}
	// 2) Deduplicate distinct calls sharing the same title (e.g. multiple range reads of one file).
	for i := range a.agentRespToolCalls {
		tc := &a.agentRespToolCalls[i]
		if tc.Title == title {
			tc.ID = id
			tc.Statuses[id] = status
			tc.Status = aggregateToolStatus(tc.Statuses)
			tc.Count = len(tc.Statuses)
			return
		}
	}
	a.agentRespToolCalls = append(a.agentRespToolCalls, agyToolCall{
		ID:       id,
		Title:    title,
		Status:   status,
		Count:    1,
		Statuses: map[string]string{id: status},
	})
}

type acpStreamEvent struct {
	when time.Time
	gen  uint64
	ev   acp.UpdateEvent
}

func (e *acpStreamEvent) When() time.Time { return e.when }

type acpPermEvent struct {
	when  time.Time
	req   acp.PermissionRequestParams
	reply chan acp.PermissionOutcome
}

func (e *acpPermEvent) When() time.Time { return e.when }

func (a *App) closeACP() {
	a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "cancelled"})
	a.acpMu.Lock()
	c := a.acpClient
	a.acpClient = nil
	a.acpSessionID = ""
	a.acpMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

type commitAgentState struct {
	acpSessionID   string
	open           bool
	collapsed      bool
	scroll         int
	autoFollow     bool
	title          string
	extractedTitle string
	body           string
	respCtx        agentRespContext
}

func (a *App) switchCommitAgentScope(oldHash, newHash string) {
	if oldHash == newHash {
		return
	}
	if oldHash != "" {
		a.saveCommitAgentState(oldHash)
	}
	a.cancelAgentResponse()
	a.restoreCommitAgentState(newHash)
}

func (a *App) saveCommitAgentState(hash string) {
	if hash == "" {
		return
	}
	if a.commitAgentStates == nil {
		a.commitAgentStates = make(map[string]commitAgentState)
	}
	a.acpMu.Lock()
	sid := a.acpSessionID
	a.acpMu.Unlock()
	st := commitAgentState{acpSessionID: sid}
	if a.agentRespOpen && !a.agentRespAnchored {
		st.open = true
		st.collapsed = a.agentDrawerCollapsed
		st.scroll = a.agentRespScroll
		st.autoFollow = a.agentRespAutoFollow
		st.title = a.agentRespTitle
		st.extractedTitle = a.agentRespExtractedTitle
		st.body = a.agentRespBody
		st.respCtx = a.agentRespCtx
	}
	a.commitAgentStates[hash] = st
}

func (a *App) restoreCommitAgentState(hash string) {
	st, ok := a.commitAgentStates[hash]
	a.acpMu.Lock()
	if ok {
		a.acpSessionID = st.acpSessionID
	} else {
		a.acpSessionID = ""
	}
	c := a.acpClient
	a.acpMu.Unlock()
	if !ok && c != nil {
		c.ResetSession()
	}
	if a.agentRespAnchored {
		return
	}
	if ok && st.open {
		a.agentRespOpen = true
		a.agentDrawerCollapsed = st.collapsed
		a.agentRespScroll = st.scroll
		a.agentRespAutoFollow = st.autoFollow
		a.agentRespTitle = st.title
		a.agentRespExtractedTitle = st.extractedTitle
		a.agentRespBody = st.body
		a.agentRespCtx = st.respCtx
		a.agentRespCacheLines = nil
	} else {
		a.agentRespOpen = false
		a.agentDrawerCollapsed = false
		a.agentRespScroll = 0
		a.agentRespAutoFollow = true
		a.agentRespTitle = ""
		a.agentRespExtractedTitle = ""
		a.agentRespBody = ""
		a.agentRespCtx = agentRespContext{}
		a.agentRespBox = [4]int{}
		a.agentRespCacheLines = nil
	}
}

func (a *App) resetACPSession() {
	a.acpMu.Lock()
	c := a.acpClient
	a.acpSessionID = ""
	a.acpMu.Unlock()
	if c != nil {
		c.ResetSession()
	}
	if a.showCommitsSidebar && a.commitHash != "" && a.commitAgentStates != nil {
		if st, ok := a.commitAgentStates[a.commitHash]; ok {
			st.acpSessionID = ""
			a.commitAgentStates[a.commitHash] = st
		}
	}
}

func (a *App) cancelACPTurn() {
	a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "cancelled"})
	a.acpMu.Lock()
	c := a.acpClient
	sid := a.acpSessionID
	a.acpTurnText = nil
	a.acpTurnGen = 0
	a.acpMu.Unlock()
	if c != nil && sid != "" {
		go func() { _ = c.Cancel(sid) }()
	}
}

func (a *App) resolvePendingACPPerm(outcome acp.PermissionOutcome) {
	p := a.acpPermReq
	if p == nil {
		return
	}
	a.acpPermReq = nil
	select {
	case p.reply <- outcome:
	default:
	}
}

func (a *App) ensureACPClient(ctx context.Context, opts agents.SendOptions) (*acp.Client, error) {
	a.acpMu.Lock()
	c := a.acpClient
	sameCfg := a.acpSpawnAgent == opts.Agent && a.acpSpawnSandbox == opts.Sandbox
	if c != nil && c.Alive() && sameCfg {
		a.acpMu.Unlock()
		return c, nil
	}
	if c != nil {
		a.acpClient = nil
		a.acpSessionID = ""
		a.acpMu.Unlock()
		_ = c.Close()
	} else {
		a.acpMu.Unlock()
	}

	args := a.acpArgs
	if len(args) == 0 {
		args = []string{"acp", "--stdio"}
		if ag := strings.TrimSpace(opts.Agent); ag != "" && !strings.HasPrefix(ag, "-") {
			args = append(args, "--agent", ag)
		}
		if opts.Sandbox {
			args = append(args, "--sandbox")
		}
	}
	screen := a.screen
	runCtx := a.runCtx
	if runCtx == nil {
		runCtx = ctx
	}
	client, err := acp.Start(runCtx, acp.Options{
		Command:    a.acpCommand,
		Args:       args,
		CWD:        a.opts.RepoDir,
		ClientName: "gdiff",
		OnUpdate: func(ev acp.UpdateEvent) {
			a.acpMu.Lock()
			gen := a.acpActiveGen
			if ev.Kind == acp.UpdateText && a.acpTurnText != nil && a.acpTurnGen == gen {
				a.acpTurnText.WriteString(ev.Text)
			}
			a.acpMu.Unlock()
			if screen == nil {
				return
			}
			_ = screen.PostEvent(&acpStreamEvent{
				when: time.Now(),
				gen:  gen,
				ev:   ev,
			})
		},
		OnPermission: func(pctx context.Context, req acp.PermissionRequestParams) acp.PermissionOutcome {
			a.acpMu.Lock()
			mode := a.acpEffectiveMode
			turnDone := a.acpTurnDone
			a.acpMu.Unlock()
			if mode == "" {
				mode = "auto"
			}
			if out, ok := autoAllowReadPermission(mode, req); ok {
				diag.Log("acp_perm_auto_allow", map[string]any{"kind": req.ToolCall.Kind, "title": req.ToolCall.Title})
				return out
			}
			diag.RecordACPPermPrompt()
			diag.Log("acp_perm_prompt", map[string]any{"kind": req.ToolCall.Kind, "title": req.ToolCall.Title})
			if screen == nil {
				return acp.PermissionOutcome{Outcome: "cancelled"}
			}
			reply := make(chan acp.PermissionOutcome, 1)
			_ = screen.PostEvent(&acpPermEvent{
				when:  time.Now(),
				req:   req,
				reply: reply,
			})
			select {
			case out := <-reply:
				return out
			case <-turnDone:
				return acp.PermissionOutcome{Outcome: "cancelled"}
			case <-pctx.Done():
				return acp.PermissionOutcome{Outcome: "cancelled"}
			}
		},
	})
	if err != nil {
		return nil, err
	}
	a.acpMu.Lock()
	a.acpClient = client
	a.acpSpawnAgent = opts.Agent
	a.acpSpawnSandbox = opts.Sandbox
	a.acpSessionID = ""
	a.acpMu.Unlock()
	return client, nil
}

// applyACPOptionsLive syncs effort, model, and mode to the warm ACP session asynchronously.
func (a *App) applyACPOptionsLive(opts agents.SendOptions) {
	a.acpMu.Lock()
	c := a.acpClient
	sid := a.acpSessionID
	if opts.Mode != "" {
		a.acpEffectiveMode = opts.Mode
	}
	a.acpMu.Unlock()
	if c == nil || !c.Alive() || sid == "" || a.runCtx == nil {
		return
	}
	runCtx := a.runCtx
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ctx, cancel := context.WithTimeout(runCtx, 5*time.Second)
		defer cancel()
		applySessionOpts(ctx, c, sid, opts)
	}()
}

func isReadOnlyToolKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "read", "search", "think", "fetch":
		return true
	}
	return false
}

func autoAllowReadPermission(mode string, req acp.PermissionRequestParams) (acp.PermissionOutcome, bool) {
	if !strings.EqualFold(strings.TrimSpace(mode), "auto") || !isReadOnlyToolKind(req.ToolCall.Kind) {
		return acp.PermissionOutcome{}, false
	}
	for _, o := range req.Options {
		if o.Kind == "allow_once" {
			return acp.PermissionOutcome{Outcome: "selected", OptionID: o.OptionID}, true
		}
	}
	for _, o := range req.Options {
		if strings.HasPrefix(o.Kind, "allow") {
			return acp.PermissionOutcome{Outcome: "selected", OptionID: o.OptionID}, true
		}
	}
	return acp.PermissionOutcome{}, false
}

func applySessionOpts(ctx context.Context, c *acp.Client, sid string, opts agents.SendOptions) {
	mode := opts.Mode
	if mode == "" {
		// Match the amber "auto" status bar default so agy acp doesn't stay in "default" mode
		// and prompt for permission on safe read-only inspection.
		mode = "auto"
	}
	if applied, _ := c.ApplyConfigByHint(ctx, sid, "mode", mode); !applied {
		_ = c.SetMode(ctx, sid, mode)
	}
	if opts.Effort != "" {
		if applied, _ := c.ApplyConfigByHint(ctx, sid, "effort", opts.Effort); !applied {
			_, _ = c.ApplyConfigByHint(ctx, sid, "thought", opts.Effort)
		}
	}
	if opts.Model != "" {
		_, _ = c.ApplyConfigByHint(ctx, sid, "model", opts.Model)
	}
}

// sendAGYAsync sends a prompt to AGY via the persistent ACP client (streaming live chunks),
// falling back transparently to one-shot `agents.SendCapturing` if ACP cannot start.
func (a *App) sendAGYAsync(reqCtx context.Context, gen uint64, target agents.Session, payload string, sendOpts agents.SendOptions, title string, appendResp bool) {
	screen := a.screen
	repoDir := a.opts.RepoDir
	a.agentRespStartedAt = time.Now()
	a.agentRespSpinnerFrame = 0
	a.startAGYSpinner(reqCtx, gen)
	a.acpMu.Lock()
	a.acpActiveGen = gen
	a.acpMu.Unlock()
	a.wg.Add(1)
	diag.RecordACPTurn()
	go func() {
		defer a.wg.Done()
		body, err, usedACP := a.runAGYTurnACP(reqCtx, gen, target, payload, sendOpts, repoDir)
		if !usedACP && !a.acpDisableFallback {
			if reqCtx.Err() != nil {
				return
			}
			acpErr := err
			diag.Log("acp_fallback", map[string]any{"err": fmt.Sprint(acpErr), "payloadBytes": len(payload)})
			body, err = agents.SendCapturing(reqCtx, target, payload, sendOpts)
			if err != nil && acpErr != nil {
				err = fmt.Errorf("acp: %v; fallback: %w", acpErr, err)
			}
		}
		if err != nil {
			diag.RecordACPError(err)
		}
		if reqCtx.Err() != nil {
			return
		}
		_ = screen.PostEvent(&agentResponseEvent{
			when:   time.Now(),
			gen:    gen,
			title:  title,
			body:   body,
			append: appendResp,
			err:    err,
		})
	}()
}

func (a *App) runAGYTurnACP(ctx context.Context, gen uint64, target agents.Session, payload string, opts agents.SendOptions, repoDir string) (string, error, bool) {
	c, err := a.ensureACPClient(ctx, opts)
	if err != nil {
		return "", err, false
	}
	a.acpMu.Lock()
	sid := a.acpSessionID
	a.acpMu.Unlock()

	if target.ID == "" {
		if sid == "" {
			res, nerr := c.NewSession(ctx, repoDir)
			if nerr != nil {
				return "", nerr, false
			}
			sid = res.SessionID
		} else if c.CurrentSessionID() != sid && c.Capabilities().LoadSession {
			if res, lerr := c.LoadSession(ctx, sid, repoDir); lerr == nil {
				sid = res.SessionID
			}
		}
	} else if sid != target.ID {
		if res, lerr := c.LoadSession(ctx, target.ID, repoDir); lerr == nil {
			sid = res.SessionID
		} else {
			diag.Log("acp_load_fallback", map[string]any{"sessionId": target.ID, "err": lerr.Error()})
			res, nerr := c.NewSession(ctx, repoDir)
			if nerr != nil {
				return "", nerr, false
			}
			sid = res.SessionID
		}
	}
	a.acpMu.Lock()
	a.acpSessionID = sid
	a.acpActiveGen = gen
	a.acpEffectiveMode = opts.Mode
	if a.acpEffectiveMode == "" {
		a.acpEffectiveMode = "auto"
	}
	a.acpMu.Unlock()

	applySessionOpts(ctx, c, sid, opts)

	var streamed strings.Builder
	a.acpMu.Lock()
	a.acpTurnText = &streamed
	a.acpTurnGen = gen
	a.acpTurnDone = ctx.Done()
	a.acpMu.Unlock()
	defer func() {
		a.acpMu.Lock()
		if a.acpTurnText == &streamed {
			a.acpTurnText = nil
			a.acpTurnGen = 0
			a.acpTurnDone = nil
		}
		a.acpMu.Unlock()
	}()

	_, err = c.Prompt(ctx, sid, payload)
	return strings.TrimSpace(streamed.String()), err, true
}

func (a *App) handleACPStreamEvent(e *acpStreamEvent) {
	ev := e.ev
	switch ev.Kind {
	case acp.UpdateCommands:
		a.acpCommands = append([]acp.CommandInfo(nil), ev.Commands...)
		return
	case acp.UpdateMode:
		if ev.CurrentModeID != "" {
			a.promptAGYOpts.Mode = ev.CurrentModeID
		}
		return
	case acp.UpdateConfig:
		return
	}
	if e.gen != a.agentRespGen || !a.agentRespLoading {
		return
	}
	switch ev.Kind {
	case acp.UpdateThought:
		diag.RecordACPChunk()
		a.agentRespThought += ev.Text
		if len(a.agentRespThought) > 2000 {
			a.agentRespThought = a.agentRespThought[len(a.agentRespThought)-2000:]
		}
		a.agentRespCacheLines = nil
		if a.agentRespAnchored {
			a.syncInlineAgentLayout(a.diffPaneWidth())
		}
	case acp.UpdateToolCall:
		diag.RecordACPToolCall()
		diag.Log("acp_tool_call", map[string]any{"id": ev.ToolCallID, "title": ev.ToolTitle, "status": ev.ToolStatus})
		a.upsertToolCall(ev.ToolCallID, ev.ToolTitle, ev.ToolStatus)
		a.agentRespCacheLines = nil
		if a.agentRespAnchored {
			a.syncInlineAgentLayout(a.diffPaneWidth())
		}
	case acp.UpdateText:
		diag.RecordACPChunk()
		a.agentRespStreamBuf += ev.Text
		if strings.TrimSpace(a.agentRespStreamBase) != "" {
			a.agentRespBody = a.agentRespStreamBase + "\n\n---\n\n" + a.agentRespStreamBuf
		} else {
			a.agentRespBody = a.agentRespStreamBuf
		}
		a.agentRespCacheLines = nil
		if a.agentRespAnchored {
			a.syncInlineAgentLayout(a.diffPaneWidth())
		}
	}
}

func (a *App) handleACPPermissionKey(ev *tcell.EventKey) bool {
	p := a.acpPermReq
	if p == nil {
		return false
	}
	opts := p.req.Options
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "cancelled"})
		a.statusMsg = "permission cancelled"
		return false
	case tcell.KeyRune:
		r := ev.Rune()
		if r >= '1' && r <= '9' {
			idx := int(r - '1')
			if idx < len(opts) {
				a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "selected", OptionID: opts[idx].OptionID})
				a.statusMsg = "permission: " + opts[idx].Name
				return false
			}
		}
		switch r {
		case 'y', 'a':
			for _, o := range opts {
				if strings.HasPrefix(o.Kind, "allow") {
					a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "selected", OptionID: o.OptionID})
					a.statusMsg = "permission: " + o.Name
					return false
				}
			}
		case 'n', 'd':
			for _, o := range opts {
				if strings.HasPrefix(o.Kind, "reject") {
					a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "selected", OptionID: o.OptionID})
					a.statusMsg = "permission: " + o.Name
					return false
				}
			}
			a.resolvePendingACPPerm(acp.PermissionOutcome{Outcome: "cancelled"})
			a.statusMsg = "permission rejected"
		}
	}
	return false
}

func (a *App) drawACPPermissionBar(w, promptTopY int) {
	if p := a.acpPermReq; p != nil && a.agentRespOpen && a.agentRespAnchored {
		// Permission prompt renders directly inside the inline agent card when open.
		return
	}
	p := a.acpPermReq
	if p == nil || promptTopY < 4 || w < 30 {
		return
	}
	_, _, diffX, diffW := a.sidebarBounds(w)
	bx := 0
	bw := w
	if diffX > 0 && diffW >= 24 {
		bx = diffX
		bw = diffW
	}
	boxH := 4
	by := promptTopY - boxH
	if by < 1 {
		by = 1
	}
	bg := tcell.StyleDefault.Background(a.surface(a.theme.HeaderBG)).Foreground(a.theme.FG)
	borderSt := bg.Foreground(a.theme.WarnFG)
	titleSt := bg.Foreground(a.theme.WarnFG).Bold(true)
	optSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.HeaderFG)

	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, bw, bg)
		a.screen.SetContent(bx, by+r, '│', nil, borderSt)
		a.screen.SetContent(bx+bw-1, by+r, '│', nil, borderSt)
	}
	for c := bx + 1; c < bx+bw-1; c++ {
		a.screen.SetContent(c, by, '─', nil, borderSt)
		a.screen.SetContent(c, by+boxH-1, '─', nil, borderSt)
	}
	a.screen.SetContent(bx, by, '╭', nil, borderSt)
	a.screen.SetContent(bx+bw-1, by, '╮', nil, borderSt)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, borderSt)
	a.screen.SetContent(bx+bw-1, by+boxH-1, '╯', nil, borderSt)

	hdr := " Permission requested"
	if t := strings.TrimSpace(p.req.ToolCall.Title); t != "" {
		hdr += ": " + t
	}
	drawTextEllipRight(a.screen, bx+1, by+1, bx+bw-2, hdr, titleSt)

	cx := bx + 2
	for i, o := range p.req.Options {
		if i >= 9 {
			break
		}
		label := fmt.Sprintf(" %d %s ", i+1, o.Name)
		if cx+textDisplayWidth(label) >= bx+bw-1 {
			break
		}
		cx = drawText(a.screen, cx, by+2, bx+bw-2, label, optSt) + 1
	}
	if cx+12 < bx+bw-1 {
		drawText(a.screen, cx, by+2, bx+bw-2, " Esc Cancel ", bg.Foreground(a.theme.Muted))
	}
}
