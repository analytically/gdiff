package tui

import (
	"fmt"
	"strings"

	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff/proofs"
	"github.com/gdamore/tcell/v2"
)

func (a *App) formatFileProofBadge(slot *fileSlot) (text string, fg tcell.Color) {
	if a.proofs == nil || slot == nil {
		return "", tcell.ColorDefault
	}
	added := a.fileAddedLines(slot)
	modified := len(added) > 0 || slot.entry.Deleted > 0
	sum := a.proofs.FileSummaryChanged(slot.entry.Path, added, modified, a.commitHash)
	if sum.Total() == 0 {
		return "", tcell.ColorDefault
	}
	switch {
	case sum.Failed > 0:
		return fmt.Sprintf("✕ %d proof fail", sum.Failed), a.theme.DelFG
	case sum.Stale > 0:
		return fmt.Sprintf("◇ %d stale", sum.Stale), a.theme.WarnFG
	case sum.Proven > 0:
		return fmt.Sprintf("◆ %d proven", sum.Proven), a.theme.AddFG
	default:
		return fmt.Sprintf("○ %d proof", sum.Unchecked), a.theme.Muted
	}
}

func (a *App) selectedFileLineSpan() (filePath string, fromLine, toLine int, ok bool) {
	if !a.sel.active {
		return "", 0, 0, false
	}
	if a.sel.blockFile != "" && a.sel.blockMinNum > 0 {
		hi := a.sel.blockMaxNum
		if hi < a.sel.blockMinNum {
			hi = a.sel.blockMinNum
		}
		return a.sel.blockFile, a.sel.blockMinNum, hi, true
	}
	y0, _, y1, _ := a.sel.normalized()
	for _, r := range a.codeRows {
		if r.side != a.sel.side || r.y < y0 || r.y > y1 || r.filePath == "" || r.lineNum <= 0 {
			continue
		}
		if filePath == "" {
			filePath = r.filePath
			fromLine = r.lineNum
			toLine = r.lineNum
			ok = true
			continue
		}
		if r.filePath != filePath {
			break
		}
		if r.lineNum < fromLine {
			fromLine = r.lineNum
		}
		if r.lineNum > toLine {
			toLine = r.lineNum
		}
	}
	return filePath, fromLine, toLine, ok
}

func (a *App) uncoveredMenuItem(filePath string, lines []int, scope string) (menuItem, bool) {
	if a.cov == nil || len(lines) == 0 {
		return menuItem{}, false
	}
	ranges := a.cov.UncoveredRanges(filePath, lines)
	if len(ranges) == 0 {
		return menuItem{}, false
	}
	summary := strings.Join(ranges, ", ")
	labelRanges := summary
	if len(ranges) > 3 {
		labelRanges = strings.Join(ranges[:3], ", ") + fmt.Sprintf(" +%d", len(ranges)-3)
	}
	preset := config.ReviewPreset{
		ID:     "increase-coverage",
		Label:  fmt.Sprintf("Increase coverage (%s)", labelRanges),
		Effort: "high",
		Prompt: fmt.Sprintf("Add focused tests (preferably in existing test files) to cover the uncovered lines (%s) in %s, run the repo's coverage command, and report the measured before/after coverage.", summary, filePath),
	}
	if ov, ok := a.presetEffortOverrides[preset.ID]; ok && ov != "" {
		preset.Effort = ov
	}
	extra := fmt.Sprintf("File: %s\nUncovered lines: %s", filePath, summary)
	return menuItem{
		label: preset.Label,
		hint:  preset.Effort,
		action: func(a *App) bool {
			a.sendPresetWithContext(a.runCtx, preset, scope, extra)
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
	}, true
}

func (a *App) proofMenuItems(items []proofs.ResolvedItem, scope string) []menuItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]menuItem, 0, len(items))
	for _, ri := range items {
		item := ri
		target := item.Spec
		if item.Property != "" {
			target += "#" + item.Property
		}
		verb := "Prove / update spec"
		switch item.Effective {
		case proofs.StatusStale:
			verb = "Re-verify stale proof"
		case proofs.StatusFailed:
			verb = "Fix failing proof"
		}
		disp := ellipsizeLeft(target, 28)
		tool := item.Tool
		if tool == "" {
			tool = "spec"
		}
		preset := config.ReviewPreset{
			ID:     "proof:" + target,
			Label:  fmt.Sprintf("%s (%s)", verb, disp),
			Effort: "high",
			Prompt: fmt.Sprintf("Verify and update the %s proof %s covering %s. Run the formal checker (%s) and report whether the property holds; if it fails, include the counterexample and root cause.", tool, target, item.File, tool),
		}
		if item.Symbol != "" {
			preset.Prompt += fmt.Sprintf(" Focus on symbol %s.", item.Symbol)
		}
		extra := fmt.Sprintf("Proof: %s (%s)\nStatus: %s\nFile: %s", target, tool, item.Effective, item.File)
		if len(item.Lines) > 0 {
			extra += fmt.Sprintf("\nLines: %v", item.Lines)
		}
		out = append(out, menuItem{
			label: preset.Label,
			hint:  tool,
			action: func(a *App) bool {
				a.sendPresetWithContext(a.runCtx, preset, scope, extra)
				return false
			},
		})
	}
	return out
}
