package tui

import (
	"fmt"
	"path/filepath"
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

// dynamicTestsPreset adapts the "tests" preset to live coverage data:
//   - No coverage profile loaded: "Check coverage & add tests" (instructs agent to measure first).
//   - Coverage loaded & 100% covered (or no coverable lines): hidden.
//   - Coverage loaded & <100%:
//   - selection scope: "Cover this code with tests" (+ " (stale)" if stale)
//   - file/commit scope: "Increase test coverage, only XX%" (+ " (stale)" if stale)
func (a *App) dynamicTestsPreset(base config.ReviewPreset, scope, filePath string, lines []int) (preset config.ReviewPreset, extraCtx string, show bool) {
	preset = base
	if a.cov == nil {
		preset.Label = "Check coverage & add tests"
		preset.Prompt = "Run the repository's coverage command first to measure actual uncovered lines before writing tests. Add focused tests (preferably in existing test files) only for uncovered behavior, then re-run coverage and report the measured before/after coverage."
		return preset, "", true
	}
	isStaleFile := func(rel string) bool {
		return a.opts.RepoDir != "" && a.cov.IsFileStale(filepath.Join(a.opts.RepoDir, filepath.FromSlash(rel)))
	}
	switch scope {
	case "selection":
		if filePath == "" || len(lines) == 0 {
			// No resolved line span: fall back to instructing the agent to check coverage first.
			preset.Label = "Check coverage & add tests"
			return preset, "", true
		}
		covered, total := a.cov.FileDiffCoverage(filePath, lines)
		ranges := a.cov.UncoveredRanges(filePath, lines)
		if len(ranges) == 0 {
			return preset, "", false
		}
		stale := isStaleFile(filePath)
		preset.Label = "Cover this code with tests"
		if stale {
			preset.Label += " (stale)"
		}
		summary := strings.Join(ranges, ", ")
		pct := 0
		if total > 0 {
			pct = (covered * 100) / total
		}
		preset.Prompt = fmt.Sprintf("Add focused tests (preferably in existing test files) to cover the uncovered lines (%s) in %s (currently %d/%d covered, %d%%). Re-run the repo's coverage command and report the measured before/after coverage.", summary, filePath, covered, total, pct)
		extraCtx = fmt.Sprintf("File: %s\nUncovered lines: %s\nCoverage: %d/%d (%d%%)", filePath, summary, covered, total, pct)
		if stale {
			extraCtx += " (stale profile)"
		}
		return preset, extraCtx, true

	case "file":
		if filePath == "" {
			return preset, "", false
		}
		covered, total := a.cov.FileDiffCoverage(filePath, lines)
		ranges := a.cov.UncoveredRanges(filePath, lines)
		if total == 0 || len(ranges) == 0 {
			return preset, "", false
		}
		pct := (covered * 100) / total
		stale := isStaleFile(filePath)
		preset.Label = fmt.Sprintf("Increase test coverage, only %d%%", pct)
		if stale {
			preset.Label += " (stale)"
		}
		summary := strings.Join(ranges, ", ")
		preset.Prompt = fmt.Sprintf("Add focused tests (preferably in existing test files) to cover the uncovered lines (%s) in %s (currently %d/%d covered, %d%%). Re-run the repo's coverage command and report the measured before/after coverage.", summary, filePath, covered, total, pct)
		extraCtx = fmt.Sprintf("File: %s\nUncovered lines: %s\nCoverage: %d/%d (%d%%)", filePath, summary, covered, total, pct)
		if stale {
			extraCtx += " (stale profile)"
		}
		return preset, extraCtx, true

	case "commit":
		var covTotal, stmtTotal int
		anyStale := false
		var details []string
		for i := range a.slots {
			added := a.fileAddedLines(&a.slots[i])
			if len(added) == 0 {
				continue
			}
			fp := a.slots[i].entry.Path
			c, t := a.cov.FileDiffCoverage(fp, added)
			covTotal += c
			stmtTotal += t
			if ranges := a.cov.UncoveredRanges(fp, added); len(ranges) > 0 {
				details = append(details, fmt.Sprintf("- %s: %s (%d/%d covered)", fp, strings.Join(ranges, ", "), c, t))
				if isStaleFile(fp) {
					anyStale = true
				}
			}
		}
		if stmtTotal == 0 || len(details) == 0 {
			return preset, "", false
		}
		pct := (covTotal * 100) / stmtTotal
		preset.Label = fmt.Sprintf("Increase test coverage, only %d%%", pct)
		if anyStale {
			preset.Label += " (stale)"
		}
		preset.Prompt = fmt.Sprintf("Add focused tests (preferably in existing test files) to increase coverage for this commit (currently %d/%d covered, %d%%). Target these uncovered lines:\n%s\nRe-run the repo's coverage command and report the measured before/after coverage.", covTotal, stmtTotal, pct, strings.Join(details, "\n"))
		extraCtx = fmt.Sprintf("Coverage: %d/%d (%d%%)\nUncovered:\n%s", covTotal, stmtTotal, pct, strings.Join(details, "\n"))
		if anyStale {
			extraCtx += "\n(stale coverage profile)"
		}
		return preset, extraCtx, true

	default:
		return preset, "", true
	}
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
