package tui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/gdamore/tcell/v2"
)

type agySubcmdEvent struct {
	when time.Time
	kind string // "models" | "agents" | "usage"
	out  string
	err  error
}

func (e *agySubcmdEvent) When() time.Time { return e.when }

type promptSlashCmd struct {
	name     string
	argHint  string
	desc     string
	needsArg bool
}

var promptSlashCommands = []promptSlashCmd{
	{name: "/effort", argHint: "<level>", desc: "Reasoning effort (none..max)", needsArg: true},
	{name: "/model", argHint: "<name>", desc: "Override AGY model", needsArg: true},
	{name: "/mode", argHint: "<mode>", desc: "Execution mode (accept-edits/auto/plan)", needsArg: true},
	{name: "/agent", argHint: "<name>", desc: "Select AGY agent", needsArg: true},
	{name: "/sandbox", argHint: "[on|off]", desc: "Toggle --sandbox", needsArg: false},
	{name: "/new", desc: "Start a fresh conversation", needsArg: false},
	{name: "/resume", desc: "Pick an existing session", needsArg: false},
	{name: "/usage", desc: "Show AGY quota usage", needsArg: false},
	{name: "/clear", desc: "Clear input box", needsArg: false},
}

type promptSlashItem struct {
	label      string // text drawn in left column
	desc       string // muted description on right
	insertText string // value placed into buffer on Tab
	active     bool   // marks currently selected option
	isCmd      bool   // true when completing command name itself
	needsArg   bool   // true when Tab/Enter should stay in buffer to pick arg
	disabled   bool   // informational row (e.g. "loading…")
}

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func parseAGYListOutput(raw string) []string {
	cleaned := ansiEscapeRe.ReplaceAllString(raw, "")
	var out []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(cleaned, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasSuffix(s, ":") {
			continue
		}
		// Skip table separator lines (----, ====, etc.).
		isSep := true
		for _, r := range s {
			if r != '-' && r != '=' && r != '─' && r != ' ' {
				isSep = false
				break
			}
		}
		if isSep {
			continue
		}
		// Strip bullet prefixes like "- " or "* ".
		if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* ") {
			s = strings.TrimSpace(s[2:])
		}
		// Drop duplicate whitespace / trailing "(default)" notes? Keep display concise:
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func (a *App) ensurePromptCursorClamped() int {
	n := len([]rune(a.commitPromptBuf))
	if a.promptCursor < 0 {
		a.promptCursor = 0
	} else if a.promptCursor > n {
		a.promptCursor = n
	}
	return n
}

func (a *App) setPromptBuffer(s string) {
	a.commitPromptBuf = s
	a.promptCursor = len([]rune(s))
	a.promptSlashDismissed = false
	a.promptSlashIdx = 0
}

func (a *App) recordPromptHistory(entry string) {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return
	}
	if n := len(a.promptHistory); n > 0 && a.promptHistory[n-1] == entry {
		a.promptHistIdx = -1
		a.promptHistDraft = ""
		return
	}
	a.promptHistory = append(a.promptHistory, entry)
	if len(a.promptHistory) > 100 {
		a.promptHistory = a.promptHistory[len(a.promptHistory)-100:]
	}
	a.promptHistIdx = -1
	a.promptHistDraft = ""
}

func (a *App) stepPromptHistory(delta int) {
	n := len(a.promptHistory)
	if n == 0 {
		return
	}
	if delta < 0 {
		// Up: older entry.
		if a.promptHistIdx < 0 {
			a.promptHistDraft = a.commitPromptBuf
			a.promptHistIdx = n - 1
		} else if a.promptHistIdx > 0 {
			a.promptHistIdx--
		}
		a.commitPromptBuf = a.promptHistory[a.promptHistIdx]
		a.promptCursor = len([]rune(a.commitPromptBuf))
		a.promptSlashDismissed = true
		return
	}
	// Down: newer entry or restore draft.
	if a.promptHistIdx < 0 {
		return
	}
	if a.promptHistIdx < n-1 {
		a.promptHistIdx++
		a.commitPromptBuf = a.promptHistory[a.promptHistIdx]
	} else {
		a.promptHistIdx = -1
		a.commitPromptBuf = a.promptHistDraft
		a.promptHistDraft = ""
	}
	a.promptCursor = len([]rune(a.commitPromptBuf))
	a.promptSlashDismissed = true
}

func (a *App) deletePrevWord() {
	r := []rune(a.commitPromptBuf)
	a.ensurePromptCursorClamped()
	if a.promptCursor == 0 {
		return
	}
	i := a.promptCursor
	for i > 0 && unicode.IsSpace(r[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(r[i-1]) {
		i--
	}
	a.commitPromptBuf = string(append(r[:i], r[a.promptCursor:]...))
	a.promptCursor = i
	a.promptSlashDismissed = false
	a.promptSlashIdx = 0
}

func (a *App) triggerAGYSubcommand(kind string, args ...string) {
	if a.runCtx == nil || a.screen == nil {
		return
	}
	switch kind {
	case "models":
		if a.promptModelsLoading || a.promptModelsLoaded {
			return
		}
		a.promptModelsLoading = true
	case "agents":
		if a.promptAgentsLoading || a.promptAgentsLoaded {
			return
		}
		a.promptAgentsLoading = true
	case "usage":
		a.statusMsg = "fetching agy usage…"
	}
	screen := a.screen
	cwd := a.opts.RepoDir
	runCtx := a.runCtx
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ctx, cancel := context.WithTimeout(runCtx, 15*time.Second)
		defer cancel()
		out, err := agents.RunAGYSubcommand(ctx, cwd, args...)
		if runCtx.Err() != nil {
			return
		}
		_ = screen.PostEvent(&agySubcmdEvent{
			when: time.Now(),
			kind: kind,
			out:  out,
			err:  err,
		})
	}()
}

func (a *App) handleAGYSubcmdEvent(e *agySubcmdEvent) {
	switch e.kind {
	case "models":
		a.promptModelsLoading = false
		a.promptModelsLoaded = true
		if e.err == nil {
			a.promptModelsCache = parseAGYListOutput(e.out)
		} else {
			a.statusMsg = "agy models: " + e.err.Error()
		}
	case "agents":
		a.promptAgentsLoading = false
		a.promptAgentsLoaded = true
		if e.err == nil {
			a.promptAgentsCache = parseAGYListOutput(e.out)
		} else {
			a.statusMsg = "agy agents: " + e.err.Error()
		}
	case "usage":
		a.clearInlineAgentBlocks()
		a.agentRespOpen = true
		a.agentRespAnchored = false
		a.agentRespLoading = false
		a.agentRespTitle = "agy usage"
		a.agentRespExtractedTitle = ""
		a.agentRespScroll = 0
		a.agentRespAnchorY = a.diffTopY() + 1
		a.agentRespLastScrollY = a.scrollY
		if e.err != nil {
			if e.out != "" {
				a.agentRespBody = e.out + "\n\n(error: " + e.err.Error() + ")"
			} else {
				a.agentRespBody = "Error: " + e.err.Error()
			}
			a.statusMsg = "agy usage error: " + e.err.Error()
		} else if strings.TrimSpace(e.out) == "" {
			a.agentRespBody = "(no usage output)"
			a.statusMsg = "agy usage: empty"
		} else {
			a.agentRespBody = e.out
			a.statusMsg = "agy usage"
		}
	}
}

func (a *App) promptSlashItems() []promptSlashItem {
	if !a.commitPromptFocused || a.promptSlashDismissed || !strings.HasPrefix(a.commitPromptBuf, "/") {
		return nil
	}
	buf := a.commitPromptBuf
	sp := strings.IndexByte(buf, ' ')
	if sp < 0 {
		prefix := strings.ToLower(buf)
		var items []promptSlashItem
		seen := make(map[string]bool)
		for _, c := range promptSlashCommands {
			seen[c.name] = true
			if strings.HasPrefix(c.name, prefix) {
				label := c.name
				if c.argHint != "" {
					label += " " + c.argHint
				}
				ins := c.name
				if c.needsArg {
					ins += " "
				}
				items = append(items, promptSlashItem{
					label:      label,
					desc:       c.desc,
					insertText: ins,
					isCmd:      true,
					needsArg:   c.needsArg,
				})
			}
		}
		for _, ac := range a.acpCommands {
			name := "/" + strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ac.Name)), "/")
			if name == "/" || seen[name] || !strings.HasPrefix(name, prefix) {
				continue
			}
			seen[name] = true
			label := name
			needsArg := ac.Input != nil && ac.Input.Hint != ""
			if needsArg {
				label += " " + ac.Input.Hint
			}
			ins := name
			if needsArg {
				ins += " "
			}
			items = append(items, promptSlashItem{
				label:      label,
				desc:       ac.Description,
				insertText: ins,
				isCmd:      true,
				needsArg:   needsArg,
			})
		}
		return items
	}
	cmd := strings.ToLower(buf[:sp])
	argPrefix := strings.ToLower(strings.TrimLeft(buf[sp+1:], " "))
	var items []promptSlashItem
	switch cmd {
	case "/effort":
		cur := strings.ToLower(a.promptAGYOpts.Effort)
		for _, lv := range agents.ValidAGYEfforts {
			if strings.HasPrefix(lv, argPrefix) {
				items = append(items, promptSlashItem{
					label:      lv,
					insertText: "/effort " + lv,
					active:     cur == lv,
				})
			}
		}
		if strings.HasPrefix("default", argPrefix) {
			items = append(items, promptSlashItem{
				label:      "default",
				desc:       "Clear effort override",
				insertText: "/effort default",
				active:     cur == "",
			})
		}
	case "/mode":
		cur := strings.ToLower(a.promptAGYOpts.Mode)
		for _, md := range agents.ValidAGYModes {
			if strings.HasPrefix(md, argPrefix) {
				items = append(items, promptSlashItem{
					label:      md,
					insertText: "/mode " + md,
					active:     cur == md,
				})
			}
		}
		if strings.HasPrefix("default", argPrefix) {
			items = append(items, promptSlashItem{
				label:      "default",
				desc:       "Clear mode override",
				insertText: "/mode default",
				active:     cur == "",
			})
		}
	case "/sandbox":
		cur := "off"
		if a.promptAGYOpts.Sandbox {
			cur = "on"
		}
		for _, opt := range []struct{ val, desc string }{
			{"on", "Enable --sandbox"},
			{"off", "Disable --sandbox"},
			{"toggle", "Flip sandbox flag"},
		} {
			if strings.HasPrefix(opt.val, argPrefix) {
				items = append(items, promptSlashItem{
					label:      opt.val,
					desc:       opt.desc,
					insertText: "/sandbox " + opt.val,
					active:     opt.val == cur,
				})
			}
		}
	case "/model":
		if !a.promptModelsLoaded && !a.promptModelsLoading {
			a.triggerAGYSubcommand("models", "models")
		}
		cur := strings.ToLower(a.promptAGYOpts.Model)
		if strings.HasPrefix("default", argPrefix) {
			items = append(items, promptSlashItem{
				label:      "default",
				desc:       "Use AGY settings default",
				insertText: "/model default",
				active:     cur == "",
			})
		}
		for _, m := range a.promptModelsCache {
			if strings.Contains(strings.ToLower(m), argPrefix) {
				items = append(items, promptSlashItem{
					label:      m,
					insertText: "/model " + m,
					active:     strings.ToLower(m) == cur,
				})
			}
		}
		if a.promptModelsLoading {
			items = append(items, promptSlashItem{label: "loading models…", disabled: true})
		}
	case "/agent":
		if !a.promptAgentsLoaded && !a.promptAgentsLoading {
			a.triggerAGYSubcommand("agents", "agents")
		}
		cur := strings.ToLower(a.promptAGYOpts.Agent)
		if strings.HasPrefix("default", argPrefix) {
			items = append(items, promptSlashItem{
				label:      "default",
				desc:       "Use default agent",
				insertText: "/agent default",
				active:     cur == "",
			})
		}
		for _, ag := range a.promptAgentsCache {
			if strings.Contains(strings.ToLower(ag), argPrefix) {
				items = append(items, promptSlashItem{
					label:      ag,
					insertText: "/agent " + ag,
					active:     strings.ToLower(ag) == cur,
				})
			}
		}
		if a.promptAgentsLoading {
			items = append(items, promptSlashItem{label: "loading agents…", disabled: true})
		}
	}
	return items
}

func (a *App) hasSelectableSlashItems(items []promptSlashItem) bool {
	for _, it := range items {
		if !it.disabled {
			return true
		}
	}
	return false
}

func (a *App) clampSlashIdx(items []promptSlashItem) {
	if len(items) == 0 {
		a.promptSlashIdx = 0
		return
	}
	if a.promptSlashIdx < 0 {
		a.promptSlashIdx = 0
	} else if a.promptSlashIdx >= len(items) {
		a.promptSlashIdx = len(items) - 1
	}
	if items[a.promptSlashIdx].disabled {
		for i, it := range items {
			if !it.disabled {
				a.promptSlashIdx = i
				return
			}
		}
	}
}

func (a *App) stepSlashIdx(items []promptSlashItem, delta int) {
	if !a.hasSelectableSlashItems(items) {
		return
	}
	a.clampSlashIdx(items)
	idx := a.promptSlashIdx
	for range len(items) {
		idx = (idx + delta + len(items)) % len(items)
		if !items[idx].disabled {
			a.promptSlashIdx = idx
			return
		}
	}
}

// executePromptSlashCommand handles built-in AGY slash commands typed in the prompt box.
// Returns true if the input was handled locally (and should not be forwarded as a prompt).
func (a *App) executePromptSlashCommand(ctx context.Context, raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "/") {
		return false
	}
	cmd := trimmed
	arg := ""
	if sp := strings.IndexAny(trimmed, " \t"); sp >= 0 {
		cmd = trimmed[:sp]
		arg = strings.TrimSpace(trimmed[sp+1:])
	}
	cmd = strings.ToLower(cmd)
	switch cmd {
	case "/effort":
		if arg == "" {
			cur := a.promptAGYOpts.Effort
			if cur == "" {
				cur = "default"
			}
			a.setPromptBuffer("/effort ")
			a.statusMsg = "effort: " + cur + " (" + strings.Join(agents.ValidAGYEfforts, "|") + ")"
			return true
		}
		low := strings.ToLower(arg)
		if low == "default" || low == "reset" {
			a.promptAGYOpts.Effort = ""
			a.recordPromptHistory(trimmed)
			a.setPromptBuffer("")
			a.statusMsg = "agy effort: default"
			return true
		}
		for _, lv := range agents.ValidAGYEfforts {
			if lv == low {
				a.promptAGYOpts.Effort = lv
				a.applyACPOptionsLive(agents.SendOptions{Effort: lv})
				a.recordPromptHistory(trimmed)
				a.setPromptBuffer("")
				a.statusMsg = "agy effort: " + lv
				return true
			}
		}
		a.statusMsg = fmt.Sprintf("unknown effort %q (use %s|default)", arg, strings.Join(agents.ValidAGYEfforts, "|"))
		return true

	case "/model":
		if arg == "" {
			cur := a.promptAGYOpts.Model
			if cur == "" {
				cur = "default"
			}
			a.setPromptBuffer("/model ")
			a.triggerAGYSubcommand("models", "models")
			a.statusMsg = "model: " + cur
			return true
		}
		if strings.EqualFold(arg, "default") || strings.EqualFold(arg, "reset") {
			a.promptAGYOpts.Model = ""
			a.recordPromptHistory(trimmed)
			a.setPromptBuffer("")
			a.statusMsg = "agy model: default"
			return true
		}
		a.promptAGYOpts.Model = arg
		a.applyACPOptionsLive(agents.SendOptions{Model: arg})
		a.recordPromptHistory(trimmed)
		a.setPromptBuffer("")
		a.statusMsg = "agy model: " + arg
		return true

	case "/mode":
		if arg == "" {
			cur := a.promptAGYOpts.Mode
			if cur == "" {
				cur = "default"
			}
			a.setPromptBuffer("/mode ")
			a.statusMsg = "mode: " + cur + " (" + strings.Join(agents.ValidAGYModes, "|") + ")"
			return true
		}
		low := strings.ToLower(arg)
		if low == "default" || low == "reset" {
			a.promptAGYOpts.Mode = ""
			a.recordPromptHistory(trimmed)
			a.setPromptBuffer("")
			a.statusMsg = "agy mode: default"
			return true
		}
		for _, md := range agents.ValidAGYModes {
			if md == low {
				a.promptAGYOpts.Mode = md
				a.applyACPOptionsLive(agents.SendOptions{Mode: md})
				a.recordPromptHistory(trimmed)
				a.setPromptBuffer("")
				a.statusMsg = "agy mode: " + md
				return true
			}
		}
		a.statusMsg = fmt.Sprintf("unknown mode %q (use %s|default)", arg, strings.Join(agents.ValidAGYModes, "|"))
		return true

	case "/agent":
		if arg == "" {
			cur := a.promptAGYOpts.Agent
			if cur == "" {
				cur = "default"
			}
			a.setPromptBuffer("/agent ")
			a.triggerAGYSubcommand("agents", "agents")
			a.statusMsg = "agent: " + cur
			return true
		}
		if strings.EqualFold(arg, "default") || strings.EqualFold(arg, "reset") {
			a.promptAGYOpts.Agent = ""
			a.recordPromptHistory(trimmed)
			a.setPromptBuffer("")
			a.statusMsg = "agy agent: default"
			return true
		}
		a.promptAGYOpts.Agent = arg
		a.recordPromptHistory(trimmed)
		a.setPromptBuffer("")
		a.statusMsg = "agy agent: " + arg
		return true

	case "/sandbox":
		switch strings.ToLower(arg) {
		case "", "toggle":
			a.promptAGYOpts.Sandbox = !a.promptAGYOpts.Sandbox
		case "on", "true", "1":
			a.promptAGYOpts.Sandbox = true
		case "off", "false", "0":
			a.promptAGYOpts.Sandbox = false
		default:
			a.statusMsg = "usage: /sandbox [on|off|toggle]"
			return true
		}
		state := "off"
		if a.promptAGYOpts.Sandbox {
			state = "on"
		}
		a.recordPromptHistory(trimmed)
		a.setPromptBuffer("")
		a.statusMsg = "agy sandbox: " + state
		return true

	case "/new":
		a.promptAGYFresh = true
		a.resetACPSession()
		a.recordPromptHistory(trimmed)
		a.setPromptBuffer("")
		a.statusMsg = "agy: next prompt starts a fresh conversation"
		return true

	case "/resume":
		a.promptAGYFresh = false
		a.recordPromptHistory(trimmed)
		a.setPromptBuffer("")
		a.commitPromptFocused = false
		kind := sendKindMessage
		if a.showCommitsSidebar || a.opts.Source == changeset.SourceShow {
			kind = sendKindCommit
		}
		a.openAgentPickerWithMessage(ctx, kind, "")
		return true

	case "/usage":
		a.recordPromptHistory(trimmed)
		a.setPromptBuffer("")
		a.commitPromptFocused = false
		a.triggerAGYSubcommand("usage", "usage")
		return true

	case "/clear":
		a.setPromptBuffer("")
		a.statusMsg = ""
		return true
	}
	// Unknown /command passes through to `agy --prompt` (skills expansion).
	return false
}

func (a *App) promptAGYHintSuffix() string {
	var parts []string
	if a.promptAGYOpts.Effort != "" {
		parts = append(parts, a.promptAGYOpts.Effort)
	}
	if a.promptAGYOpts.Mode != "" {
		parts = append(parts, a.promptAGYOpts.Mode)
	}
	if a.promptAGYOpts.Agent != "" {
		parts = append(parts, "@"+a.promptAGYOpts.Agent)
	}
	if a.promptAGYOpts.Sandbox {
		parts = append(parts, "sandbox")
	}
	if a.promptAGYFresh {
		parts = append(parts, "new")
	}
	return strings.Join(parts, " · ")
}

func (a *App) drawPromptSlashPopup(w, promptTopY int) {
	a.promptSlashBox = [4]int{}
	items := a.promptSlashItems()
	if len(items) == 0 || promptTopY < 4 {
		return
	}
	a.clampSlashIdx(items)
	_, _, diffX, diffW := a.sidebarBounds(w)
	startX := 0
	barW := w
	if diffX > 0 && diffW >= 20 {
		startX = diffX
		barW = diffW
	}
	maxLabelW := 16
	maxDescW := 0
	for _, it := range items {
		lw := textDisplayWidth(it.label) + 2 // leading check/space
		if lw > maxLabelW {
			maxLabelW = lw
		}
		if dw := textDisplayWidth(it.desc); dw > maxDescW {
			maxDescW = dw
		}
	}
	boxW := maxLabelW + 4
	if maxDescW > 0 {
		boxW += maxDescW + 2
	}
	if boxW < 28 {
		boxW = 28
	}
	if boxW > barW {
		boxW = barW
	}
	maxVis := min(8, promptTopY-2)
	if maxVis < 1 {
		return
	}
	vis := min(len(items), maxVis)
	boxH := vis + 2
	bx := startX
	by := promptTopY - boxH
	if by < 1 {
		by = 1
	}
	a.promptSlashBox = [4]int{bx, by, boxW, boxH}

	topIdx := 0
	if a.promptSlashIdx >= vis {
		topIdx = a.promptSlashIdx - vis + 1
	}
	if topIdx+vis > len(items) {
		topIdx = len(items) - vis
	}
	if topIdx < 0 {
		topIdx = 0
	}

	bg := tcell.StyleDefault.Background(a.surface(a.theme.HeaderBG)).Foreground(a.theme.FG)
	borderSt := bg.Foreground(a.theme.Border)
	selSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.HeaderFG).Bold(true)
	selDescSt := tcell.StyleDefault.Background(a.theme.CursorBG).Foreground(a.theme.Muted)
	descSt := bg.Foreground(a.theme.Muted)
	checkSt := bg.Foreground(a.theme.Accent)

	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, borderSt)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, borderSt)
	}
	for c := bx + 1; c < bx+boxW-1; c++ {
		a.screen.SetContent(c, by, '─', nil, borderSt)
		a.screen.SetContent(c, by+boxH-1, '─', nil, borderSt)
	}
	a.screen.SetContent(bx, by, '╭', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, borderSt)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, borderSt)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, borderSt)

	for i := 0; i < vis; i++ {
		idx := topIdx + i
		it := items[idx]
		ry := by + 1 + i
		rowSt := bg
		dSt := descSt
		lSt := bg.Foreground(a.theme.HeaderFG)
		if idx == a.promptSlashIdx && !it.disabled {
			fillRow(a.screen, bx+1, ry, boxW-2, selSt)
			rowSt = selSt
			lSt = selSt
			dSt = selDescSt
		} else if it.disabled {
			lSt = descSt
		}
		mark := "  "
		mSt := rowSt
		if it.active {
			mark = "✓ "
			if idx != a.promptSlashIdx {
				mSt = checkSt
			}
		}
		lx := drawText(a.screen, bx+2, ry, bx+boxW-2, mark, mSt)
		labelEnd := bx + boxW - 2
		if it.desc != "" && boxW >= maxLabelW+16 {
			labelEnd = min(labelEnd, bx+2+maxLabelW)
		}
		drawTextEllipRight(a.screen, lx, ry, labelEnd, it.label, lSt)
		if it.desc != "" && bx+2+maxLabelW+2 < bx+boxW-2 {
			drawTextEllipRight(a.screen, bx+2+maxLabelW+2, ry, bx+boxW-2, it.desc, dSt)
		}
	}
}

func (a *App) handlePromptSlashMouse(ctx context.Context, mx, my int, btns tcell.ButtonMask) bool {
	box := a.promptSlashBox
	if box[2] == 0 || box[3] == 0 {
		return false
	}
	if mx < box[0] || mx >= box[0]+box[2] || my < box[1] || my >= box[1]+box[3] {
		return false
	}
	items := a.promptSlashItems()
	if len(items) == 0 {
		return false
	}
	vis := box[3] - 2
	topIdx := 0
	if a.promptSlashIdx >= vis {
		topIdx = a.promptSlashIdx - vis + 1
	}
	if topIdx+vis > len(items) {
		topIdx = len(items) - vis
	}
	if topIdx < 0 {
		topIdx = 0
	}
	if btns&tcell.WheelUp != 0 {
		a.stepSlashIdx(items, -1)
		return true
	}
	if btns&tcell.WheelDown != 0 {
		a.stepSlashIdx(items, 1)
		return true
	}
	if btns&tcell.Button1 != 0 && my > box[1] && my < box[1]+box[3]-1 {
		idx := topIdx + (my - box[1] - 1)
		if idx >= 0 && idx < len(items) && !items[idx].disabled {
			a.promptSlashIdx = idx
			it := items[idx]
			if it.needsArg {
				a.setPromptBuffer(it.insertText)
			} else {
				a.executePromptSlashCommand(ctx, it.insertText)
			}
			return true
		}
	}
	return true
}
