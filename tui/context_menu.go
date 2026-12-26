package tui

import (
	"fmt"
	"strings"

	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/vcs/reviewlog"
	"github.com/gdamore/tcell/v2"
)

func (a *App) closeContextMenu() {
	a.ctxMenuOpen = false
	a.ctxMenuItems = nil
	a.ctxMenuBox = [4]int{}
}

func (a *App) openContextMenu(mx, my int) {
	items := a.buildContextMenuItems(mx, my)
	if len(items) == 0 {
		return
	}
	a.activeMenu = menuNone
	a.ctxMenuOpen = true
	a.ctxMenuItems = items
	a.ctxMenuX = mx
	a.ctxMenuY = my
	a.ctxMenuCursor = 0
	for i, it := range items {
		if !it.separator {
			a.ctxMenuCursor = i
			break
		}
	}
}

func (a *App) buildContextMenuItems(mx, my int) []menuItem {
	// 0. Search modal match row
	if a.showSearchModal {
		if len(a.searchMatches) == 0 || a.searchCursor < 0 || a.searchCursor >= len(a.searchMatches) {
			return nil
		}
		m := a.searchMatches[a.searchCursor]
		if m.CommitHash != "" {
			short := m.CommitHash
			if len(short) > 10 {
				short = short[:10]
			}
			return []menuItem{
				{label: "Open commit " + short, hint: "↵", action: func(a *App) bool {
					a.jumpToSearchMatch()
					return false
				}},
				{separator: true},
				{label: "Copy commit SHA", action: func(a *App) bool {
					_ = copyToClipboard(m.CommitHash)
					a.statusMsg = "copied " + short
					return false
				}},
				{label: "Copy subject", action: func(a *App) bool {
					_ = copyToClipboard(strings.TrimSpace(m.Text))
					a.statusMsg = "copied commit subject"
					return false
				}},
			}
		}
		ptr := fmt.Sprintf("%s:%d", m.File, m.Line)
		disp := ellipsizeLeft(ptr, 30)
		_, inDiff := a.pathIndex[m.File]
		primaryLbl := "Jump to match"
		if !inDiff {
			primaryLbl = "Peek file"
		}
		items := []menuItem{
			{label: primaryLbl, hint: "↵", action: func(a *App) bool {
				a.jumpToSearchMatch()
				return false
			}},
		}
		if inDiff && a.opts.RepoDir != "" {
			items = append(items, menuItem{label: "Peek file (read-only)", action: func(a *App) bool {
				a.closeSearchModal()
				a.openFilePeek(m.File, m.Line)
				return false
			}})
		}
		items = append(items,
			menuItem{separator: true},
			menuItem{label: fmt.Sprintf("Copy link to %s", disp), action: func(a *App) bool {
				_ = copyToClipboard(ptr)
				a.statusMsg = "copied " + ptr
				return false
			}},
			menuItem{label: "Copy line text", action: func(a *App) bool {
				_ = copyToClipboard(strings.TrimSpace(m.Text))
				a.statusMsg = "copied line text"
				return false
			}},
			menuItem{label: "Copy path", action: func(a *App) bool {
				_ = copyToClipboard(m.File)
				a.statusMsg = "copied " + m.File
				return false
			}},
			menuItem{separator: true},
			func() menuItem {
				explainPreset := config.ReviewPreset{
					ID:     "explain",
					Label:  "Explain code",
					Effort: "low",
					Inline: true,
					Prompt: "Start with a single line: `Title: <4-7 word summary of what this code does>`. Then explain concisely what this code does, why it matters, and any subtle risks.",
				}
				for _, p := range config.Load(a.opts.RepoDir).EffectiveReviewPresets() {
					if strings.EqualFold(p.ID, "explain") {
						explainPreset = p
						break
					}
				}
				if ov, ok := a.presetEffortOverrides[explainPreset.ID]; ok && ov != "" {
					explainPreset.Effort = ov
				}
				extra := fmt.Sprintf("Location: %s\n```\n%s\n```", ptr, strings.TrimSpace(m.Text))
				return menuItem{
					label: explainPreset.Label,
					hint:  explainPreset.Effort,
					action: func(a *App) bool {
						if ov, ok := a.presetEffortOverrides[explainPreset.ID]; ok && ov != "" {
							explainPreset.Effort = ov
						}
						if inDiff {
							a.jumpToSearchMatch()
							a.pendingAgentAnchor = inlineAgentAnchor{
								filePath:   m.File,
								side:       "new",
								lineNum:    m.Line,
								commitHash: a.commitHash,
							}
						} else {
							a.closeSearchModal()
							a.pendingAgentAnchor = inlineAgentAnchor{}
						}
						a.sendPresetWithContext(a.runCtx, explainPreset, "selection", extra)
						return false
					},
					onRightClick: func(a *App) string {
						if a.presetEffortOverrides == nil {
							a.presetEffortOverrides = make(map[string]string)
						}
						cur := explainPreset.Effort
						if ov, ok := a.presetEffortOverrides[explainPreset.ID]; ok && ov != "" {
							cur = ov
						}
						next := nextPresetEffort(cur)
						a.presetEffortOverrides[explainPreset.ID] = next
						explainPreset.Effort = next
						return next
					},
				}
			}(),
			menuItem{label: "Send pointer to agent…", hint: "p", action: func(a *App) bool {
				_ = copyToClipboard(ptr)
				a.closeSearchModal()
				a.agentMessage = fmt.Sprintf("`%s`", ptr)
				a.openAgentPicker(a.runCtx, sendKindPointer)
				return false
			}},
		)
		return items
	}

	sw := a.sidebarWidth()
	inSidebar := sw > 0 && mx < sw

	// 1. Commit sidebar card
	if inSidebar && a.showCommitsSidebar {
		for _, ch := range a.commitHits {
			if my >= ch.startY && my < ch.endY && ch.idx >= 0 && ch.idx < len(a.commits) {
				selLo, selHi := a.selectedCommitRange()
				if selHi > selLo && ch.idx >= selLo && ch.idx <= selHi {
					count := selHi - selLo + 1
					rangeSpec := a.commitRangeSpec(selLo, selHi)
					var shas []string
					for i := selLo; i <= selHi; i++ {
						shas = append(shas, a.commits[i].Short)
					}
					var items []menuItem
					var rangeDesc strings.Builder
					fmt.Fprintf(&rangeDesc, "Commit range: %s (%d commits)\n", rangeSpec, count)
					for i := selHi; i >= selLo; i-- {
						fmt.Fprintf(&rangeDesc, "- %s %s\n", a.commits[i].Short, a.commits[i].Subject)
					}
					items = a.appendPresetMenuItemsWithContext(items, "range", rangeDesc.String())
					if a.commitRangeAllLocal(selLo, selHi) {
						if len(items) > 0 && !items[len(items)-1].separator {
							items = append(items, menuItem{separator: true})
						}
						items = append(items,
							menuItem{label: fmt.Sprintf("Rebase %d commits with Agent", count), action: func(a *App) bool {
								a.rebaseRangeWithAgent(selLo, selHi)
								return false
							}},
							menuItem{label: fmt.Sprintf("Squash %d commits", count), action: func(a *App) bool {
								a.squashOrFixupCommitRange(selLo, selHi, false)
								return false
							}},
							menuItem{label: fmt.Sprintf("Fixup %d commits", count), action: func(a *App) bool {
								a.squashOrFixupCommitRange(selLo, selHi, true)
								return false
							}},
						)
					}
					if len(items) > 0 && !items[len(items)-1].separator {
						items = append(items, menuItem{separator: true})
					}
					items = append(items,
						menuItem{label: fmt.Sprintf("Copy range (%s)", rangeSpec), action: func(a *App) bool {
							_ = copyToClipboard(rangeSpec)
							a.statusMsg = "copied " + rangeSpec
							return false
						}},
						menuItem{label: fmt.Sprintf("Copy %d SHAs", count), action: func(a *App) bool {
							_ = copyToClipboard(strings.Join(shas, " "))
							a.statusMsg = fmt.Sprintf("copied %d SHAs", count)
							return false
						}},
					)
					return items
				}
				if ch.idx != a.commitsCursor {
					a.clearCommitRange()
					a.selectCommit(ch.idx)
				}
				c := a.commits[ch.idx]
				items := a.appendPresetMenuItems(nil, "commit", true)
				items = append(items,
					menuItem{separator: true},
					menuItem{label: "Send commit to agent…", hint: "o", action: func(a *App) bool {
						a.openAgentPicker(a.runCtx, sendKindCommit)
						return false
					}},
					menuItem{label: "Approve commit", hint: "A", action: func(a *App) bool {
						if a.commitMeta != nil && a.reviews != nil {
							branch := reviewlog.CurrentBranch(a.runCtx, a.opts.RepoDir)
							a.reviews.Approve(a.commitMeta.Hash, a.commitMeta.Short, a.commitMeta.Subject, a.commitMeta.Body, branch)
							a.statusMsg = "approved " + a.commitMeta.Short
						}
						return false
					}},
					menuItem{separator: true},
					menuItem{label: "Copy SHA (" + c.Short + ")", action: func(a *App) bool {
						_ = copyToClipboard(c.Hash)
						a.statusMsg = "copied " + c.Short
						return false
					}},
					menuItem{label: "Copy subject", action: func(a *App) bool {
						_ = copyToClipboard(c.Subject)
						a.statusMsg = "copied subject"
						return false
					}},
					menuItem{label: "Copy review pack", hint: "Y", action: func(a *App) bool {
						a.copyCommitForAgent(a.runCtx)
						return false
					}},
					menuItem{label: "Copy rebase cmd", hint: "R", action: func(a *App) bool {
						if a.commitMeta != nil {
							_ = copyToClipboard(a.commitMeta.RebaseCommand())
							a.statusMsg = "copied rebase cmd"
						}
						return false
					}},
				)
				return items
			}
		}
	}

	// 2. File header bar
	for _, fbh := range a.fileBarHits {
		if fbh.y == my && mx >= fbh.startX && mx < fbh.endX && fbh.fileIdx >= 0 && fbh.fileIdx < len(a.slots) {
			idx := fbh.fileIdx
			p := a.slots[idx].entry.Path
			collapseLabel := "Collapse file"
			if a.slots[idx].collapsed {
				collapseLabel = "Expand file"
			}
			items := []menuItem{
				{label: "Copy path", action: func(a *App) bool {
					_ = copyToClipboard(p)
					a.statusMsg = "copied " + p
					return false
				}},
				{label: collapseLabel, action: func(a *App) bool {
					a.toggleSlotCollapsed(idx)
					return false
				}},
				{label: "Expand/collapse context", action: func(a *App) bool {
					a.toggleAllContextInFile(a.runCtx, idx)
					return false
				}},
			}
			items = a.appendPresetMenuItemsWithContextAndAnchorAndCov(items, "file", "File: "+p, inlineAgentAnchor{
				filePath:     p,
				isFileHeader: true,
				commitHash:   a.commitHash,
			}, p, a.fileAddedLines(&a.slots[idx]))
			if a.proofs != nil {
				sum := a.proofs.FileSummary(p, a.fileAddedLines(&a.slots[idx]), a.commitHash)
				if pItems := a.proofMenuItems(sum.Items, "file"); len(pItems) > 0 {
					items = append(items, menuItem{separator: true})
					items = append(items, pItems...)
				}
			}
			return items
		}
	}

	// 3. Pinned commit header card
	if a.commitMeta != nil && a.commitHdrBox[2] > 0 && a.commitHdrBox[3] > 0 {
		bx, by, bw, bh := a.commitHdrBox[0], a.commitHdrBox[1], a.commitHdrBox[2], a.commitHdrBox[3]
		if mx >= bx && mx < bx+bw && my >= by && my < by+bh {
			m := *a.commitMeta
			fullMsg := m.Subject
			if strings.TrimSpace(m.Body) != "" {
				fullMsg += "\n\n" + strings.TrimSpace(m.Body)
			}
			items := make([]menuItem, 0, 5)
			if a.sel.active {
				items = append(items, menuItem{label: "Copy", hint: "y", action: func(a *App) bool {
					a.copySelection()
					return false
				}})
			}
			items = append(items,
				menuItem{label: "Copy message", action: func(a *App) bool {
					_ = copyToClipboard(fullMsg)
					a.statusMsg = "copied commit message"
					return false
				}},
				menuItem{label: "Copy SHA (" + m.Short + ")", action: func(a *App) bool {
					_ = copyToClipboard(m.Hash)
					a.statusMsg = "copied " + m.Short
					return false
				}},
			)
			items = a.appendPresetMenuItems(items, "commit", true)
			items = append(items,
				menuItem{separator: true},
				menuItem{label: "Send commit to agent…", hint: "o", action: func(a *App) bool {
					a.openAgentPicker(a.runCtx, sendKindCommit)
					return false
				}},
			)
			return items
		}
	}

	// 4. Diff pane / selection
	var items []menuItem
	if a.sel.active {
		items = append(items, menuItem{label: "Copy", hint: "y", action: func(a *App) bool {
			a.copySelection()
			return false
		}})
	}
	if loc := a.selectedLocationLabel(); loc != "" {
		disp := ellipsizeLeft(loc, 30)
		items = append(items, menuItem{label: fmt.Sprintf("Copy link to %s", disp), action: func(a *App) bool {
			_ = copyToClipboard(loc)
			a.statusMsg = "copied " + loc
			return false
		}})
	}
	if len(items) > 0 {
		items = append(items, menuItem{separator: true})
	}
	var selFile string
	var selLines []int
	var selOK bool
	if fp, fromLn, toLn, ok := a.selectedFileLineSpan(); ok {
		selFile = fp
		selOK = true
		for ln := fromLn; ln <= toLn && ln-fromLn < 500; ln++ {
			selLines = append(selLines, ln)
		}
	}
	if !a.sel.active {
		if anc := a.codeAnchorAtPos(mx, my); anc.filePath != "" {
			var lines []int
			if anc.lineNum > 0 {
				lines = []int{anc.lineNum}
			}
			items = a.appendPresetMenuItemsWithContextAndAnchorAndCov(items, "selection", "", anc, anc.filePath, lines)
		} else {
			items = a.appendPresetMenuItemsWithContextAndAnchorAndCov(items, "selection", "", inlineAgentAnchor{}, selFile, selLines)
		}
	} else {
		items = a.appendPresetMenuItemsWithContextAndAnchorAndCov(items, "selection", "", inlineAgentAnchor{}, selFile, selLines)
	}
	if selOK && len(selLines) > 0 {
		if a.proofs != nil {
			var added []int
			for i := range a.slots {
				if a.slots[i].entry.Path == selFile {
					added = a.fileAddedLines(&a.slots[i])
					break
				}
			}
			if pItems := a.proofMenuItems(a.proofs.ItemsForLineRange(selFile, selLines[0], selLines[len(selLines)-1], added, a.commitHash), "selection"); len(pItems) > 0 {
				items = append(items, menuItem{separator: true})
				items = append(items, pItems...)
			}
		}
	}
	items = append(items,
		menuItem{separator: true},
		menuItem{label: "Send pointer to agent…", hint: "p", action: func(a *App) bool {
			a.openAgentPicker(a.runCtx, sendKindPointer)
			return false
		}},
		menuItem{label: "Add inline note…", hint: "c", action: func(a *App) bool {
			a.inputMode = inputNote
			a.inputBuf = ""
			return false
		}},
		menuItem{separator: true},
		menuItem{label: "Toggle blame", hint: "B", checked: &a.opts.Blame, action: func(a *App) bool {
			a.toggleBlame()
			return false
		}},
	)
	return items
}

func (a *App) appendPresetMenuItems(items []menuItem, scope string, _ bool) []menuItem {
	return a.appendPresetMenuItemsWithContext(items, scope, "")
}

func (a *App) appendPresetMenuItemsWithContext(items []menuItem, scope, extraCtx string) []menuItem {
	return a.appendPresetMenuItemsWithContextAndAnchor(items, scope, extraCtx, inlineAgentAnchor{})
}

func (a *App) appendPresetMenuItemsWithContextAndAnchor(items []menuItem, scope, extraCtx string, anchor inlineAgentAnchor) []menuItem {
	return a.appendPresetMenuItemsWithContextAndAnchorAndCov(items, scope, extraCtx, anchor, "", nil)
}

func (a *App) appendPresetMenuItemsWithContextAndAnchorAndCov(items []menuItem, scope, extraCtx string, anchor inlineAgentAnchor, covFile string, covLines []int) []menuItem {
	presets := a.reviewPresetsForScope(scope)
	if len(presets) == 0 {
		return items
	}
	var pending []menuItem
	for _, p := range presets {
		preset := p
		itemExtra := extraCtx
		if strings.EqualFold(preset.ID, "tests") {
			dyn, dynExtra, show := a.dynamicTestsPreset(preset, scope, covFile, covLines)
			if !show {
				continue
			}
			preset = dyn
			if dynExtra != "" {
				if itemExtra != "" {
					itemExtra += "\n\n" + dynExtra
				} else {
					itemExtra = dynExtra
				}
			}
		}
		pending = append(pending, menuItem{
			label: preset.Label,
			hint:  preset.Effort,
			action: func(a *App) bool {
				if ov, ok := a.presetEffortOverrides[preset.ID]; ok && ov != "" {
					preset.Effort = ov
				}
				if anchor.filePath != "" {
					a.pendingAgentAnchor = anchor
				}
				a.sendPresetWithContext(a.runCtx, preset, scope, itemExtra)
				return false
			},
			onRightClick: func(a *App) string {
				if a.presetEffortOverrides == nil {
					a.presetEffortOverrides = make(map[string]string)
				}
				cur := preset.Effort
				if ov, ok := a.presetEffortOverrides[preset.ID]; ok && ov != "" {
					cur = ov
				}
				next := nextPresetEffort(cur)
				a.presetEffortOverrides[preset.ID] = next
				preset.Effort = next
				return next
			},
		})
	}
	if len(pending) == 0 {
		return items
	}
	if len(items) > 0 && !items[len(items)-1].separator {
		items = append(items, menuItem{separator: true})
	}
	return append(items, pending...)
}

func (a *App) drawContextMenu(w, h int) {
	if !a.ctxMenuOpen || len(a.ctxMenuItems) == 0 {
		return
	}
	maxLabel := 0
	maxHint := 0
	for _, it := range a.ctxMenuItems {
		if it.separator {
			continue
		}
		if lw := textDisplayWidth(it.label); lw > maxLabel {
			maxLabel = lw
		}
		if hw := textDisplayWidth(it.hint); hw > maxHint {
			maxHint = hw
		}
	}
	menuW := 4 + maxLabel + 2 // "│ ✓ " + label + " │"
	if maxHint > 0 {
		menuW += 2 + maxHint
	}
	if menuW > w-2 {
		menuW = w - 2
	}
	menuH := len(a.ctxMenuItems) + 2
	if menuH > h-2 {
		menuH = h - 2
	}
	x := a.ctxMenuX
	y := a.ctxMenuY
	if x+menuW > w {
		x = w - menuW
	}
	if x < 0 {
		x = 0
	}
	if y+menuH > h-1 {
		y = h - 1 - menuH
	}
	if y < 1 {
		y = 1
	}
	a.ctxMenuBox = [4]int{x, y, menuW, menuH}

	bg := a.theme.HeaderBG
	borderSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.Accent)
	sepSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.Border)
	baseSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.FG)
	selSt := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
	hintSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.Muted)

	// Top border
	a.screen.SetContent(x, y, '╭', nil, borderSt)
	for c := 1; c < menuW-1; c++ {
		a.screen.SetContent(x+c, y, '─', nil, borderSt)
	}
	a.screen.SetContent(x+menuW-1, y, '╮', nil, borderSt)

	innerW := menuW - 2
	for i, it := range a.ctxMenuItems {
		ry := y + 1 + i
		if ry >= y+menuH-1 {
			break
		}
		if it.separator {
			a.screen.SetContent(x, ry, '├', nil, borderSt)
			for c := 1; c < menuW-1; c++ {
				a.screen.SetContent(x+c, ry, '─', nil, sepSt)
			}
			a.screen.SetContent(x+menuW-1, ry, '┤', nil, borderSt)
			continue
		}
		st := baseSt
		hSt := hintSt
		if i == a.ctxMenuCursor {
			st = selSt
			hSt = selSt.Foreground(a.theme.FooterFG)
		}
		fillRow(a.screen, x+1, ry, innerW, st)
		a.screen.SetContent(x, ry, '│', nil, borderSt)
		a.screen.SetContent(x+menuW-1, ry, '│', nil, borderSt)
		check := "  "
		if it.checked != nil && *it.checked {
			check = "✓ "
		}
		cx := drawText(a.screen, x+2, ry, x+menuW-2, check, st)
		rightLimit := x + menuW - 2
		if it.hint != "" {
			hw := textDisplayWidth(it.hint)
			drawText(a.screen, x+menuW-2-hw, ry, x+menuW-1, it.hint, hSt)
			rightLimit = x + menuW - 3 - hw
		}
		drawTextEllipRight(a.screen, cx, ry, rightLimit, it.label, st)
	}

	// Bottom border
	by := y + menuH - 1
	a.screen.SetContent(x, by, '╰', nil, borderSt)
	for c := 1; c < menuW-1; c++ {
		a.screen.SetContent(x+c, by, '─', nil, borderSt)
	}
	a.screen.SetContent(x+menuW-1, by, '╯', nil, borderSt)
}

func (a *App) stepContextMenuCursor(delta int) {
	n := len(a.ctxMenuItems)
	if n == 0 {
		return
	}
	cur := a.ctxMenuCursor
	for range n {
		cur = (cur + delta + n) % n
		if !a.ctxMenuItems[cur].separator {
			a.ctxMenuCursor = cur
			return
		}
	}
}

func (a *App) handleContextMenuKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.closeContextMenu()
		return false
	case tcell.KeyUp:
		a.stepContextMenuCursor(-1)
		return false
	case tcell.KeyDown:
		a.stepContextMenuCursor(1)
		return false
	case tcell.KeyEnter:
		idx := a.ctxMenuCursor
		items := a.ctxMenuItems
		a.closeContextMenu()
		if idx >= 0 && idx < len(items) && items[idx].action != nil {
			return items[idx].action(a)
		}
		return false
	case tcell.KeyRune:
		switch ev.Rune() {
		case 'k':
			a.stepContextMenuCursor(-1)
		case 'j':
			a.stepContextMenuCursor(1)
		}
		return false
	}
	return false
}

func (a *App) handleContextMenuMouse(ev *tcell.EventMouse) bool {
	mx, my := ev.Position()
	btns := ev.Buttons()
	bx, by, bw, bh := a.ctxMenuBox[0], a.ctxMenuBox[1], a.ctxMenuBox[2], a.ctxMenuBox[3]
	inside := bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh

	if btns == tcell.ButtonNone {
		if inside {
			idx := my - (by + 1)
			if idx >= 0 && idx < len(a.ctxMenuItems) && !a.ctxMenuItems[idx].separator {
				a.ctxMenuCursor = idx
			}
		}
		return false
	}
	if btns&tcell.WheelUp != 0 || btns&tcell.WheelDown != 0 {
		if inside {
			delta := 1
			if btns&tcell.WheelUp != 0 {
				delta = -1
			}
			if !a.allowMenuWheelStep(delta) {
				return false
			}
			// Clamp wheel scrolling at menu ends instead of wrapping from bottom to top.
			next := a.ctxMenuCursor + delta
			for next >= 0 && next < len(a.ctxMenuItems) && a.ctxMenuItems[next].separator {
				next += delta
			}
			if next >= 0 && next < len(a.ctxMenuItems) {
				a.ctxMenuCursor = next
			}
		}
		return false
	}
	if btns&tcell.Button2 != 0 || btns&tcell.Button3 != 0 {
		if inside {
			idx := my - (by + 1)
			if idx >= 0 && idx < len(a.ctxMenuItems) && !a.ctxMenuItems[idx].separator && a.ctxMenuItems[idx].onRightClick != nil {
				a.ctxMenuItems[idx].hint = a.ctxMenuItems[idx].onRightClick(a)
				a.ctxMenuCursor = idx
				return false
			}
			return false
		}
		if a.showSearchModal {
			for _, rh := range a.searchRowHits {
				if rh.y == my && rh.matchIdx >= 0 && rh.matchIdx < len(a.searchMatches) {
					a.searchCursor = rh.matchIdx
					break
				}
			}
		}
		a.openContextMenu(mx, my)
		return false
	}
	if !inside {
		a.closeContextMenu()
		return false
	}
	if btns&tcell.Button1 != 0 {
		idx := my - (by + 1)
		if idx >= 0 && idx < len(a.ctxMenuItems) && !a.ctxMenuItems[idx].separator {
			act := a.ctxMenuItems[idx].action
			a.closeContextMenu()
			if act != nil {
				return act(a)
			}
		}
	}
	return false
}
