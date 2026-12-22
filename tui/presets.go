package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/vcs/git"
)

func (a *App) effectiveModelVerbosity() string {
	switch strings.ToLower(strings.TrimSpace(a.modelVerbosity)) {
	case "brief", "normal", "detailed":
		return strings.ToLower(strings.TrimSpace(a.modelVerbosity))
	}
	cfg := config.Load(a.opts.RepoDir)
	switch strings.ToLower(strings.TrimSpace(cfg.ModelVerbosity)) {
	case "brief", "normal", "detailed":
		return strings.ToLower(strings.TrimSpace(cfg.ModelVerbosity))
	}
	return "normal"
}

func (a *App) setModelVerbosity(v string) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v != "brief" && v != "normal" && v != "detailed" {
		v = "normal"
	}
	a.modelVerbosity = v
	a.savePref(func(p *config.Preferences) { p.ModelVerbosity = v })
	a.statusMsg = "model verbosity: " + v
}

func nextPresetEffort(cur string) string {
	switch strings.ToLower(strings.TrimSpace(cur)) {
	case "low":
		return "medium"
	case "medium":
		return "high"
	default:
		return "low"
	}
}

func (a *App) reviewPresetsForScope(scope string) []config.ReviewPreset {
	cfg := config.Load(a.opts.RepoDir)
	all := cfg.EffectiveReviewPresets()
	out := make([]config.ReviewPreset, 0, len(all))
	for _, p := range all {
		if ov, ok := a.presetEffortOverrides[p.ID]; ok && ov != "" {
			p.Effort = ov
		}
		if p.MatchesScope(scope) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) buildPresetPrompt(p config.ReviewPreset, isCommit bool) string {
	scope := "selection"
	if isCommit {
		scope = "commit"
	}
	return a.buildPresetPromptWithContext(p, scope, "")
}

func (a *App) buildPresetPromptWithContext(p config.ReviewPreset, scope, extraCtx string) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(p.Prompt))

	var meta []string
	if p.Model != "" {
		meta = append(meta, "model: "+p.Model)
	}
	if p.Effort != "" {
		meta = append(meta, "effort: "+p.Effort)
	}
	if v := a.effectiveModelVerbosity(); v != "" && v != "normal" {
		meta = append(meta, "verbosity: "+v)
	}
	if p.Fresh {
		meta = append(meta, "fresh session")
	}
	if p.Inline {
		meta = append(meta, "inline")
	}
	if len(meta) > 0 {
		b.WriteString("\n\n[review routing: ")
		b.WriteString(strings.Join(meta, " | "))
		b.WriteByte(']')
	}
	switch a.effectiveModelVerbosity() {
	case "brief":
		b.WriteString("\nBe very concise (max 3–5 bullet points, no filler).")
	case "detailed":
		b.WriteString("\nBe thorough: explain reasoning, invariants, edge cases, and trade-offs.")
	}

	if a.opts.RepoDir != "" {
		for _, rule := range []string{"AGENTS.md", "CLAUDE.md"} {
			if st, err := os.Stat(filepath.Join(a.opts.RepoDir, rule)); err == nil && !st.IsDir() {
				b.WriteString("\nFollow repository guidelines in `")
				b.WriteString(rule)
				b.WriteString("`.")
				break
			}
		}
	}

	if strings.TrimSpace(extraCtx) != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(extraCtx))
	} else if scope == "selection" {
		if selCtx := a.selectedCodeContext(); selCtx != "" {
			b.WriteString("\n\n")
			b.WriteString(selCtx)
		}
	}
	return b.String()
}

func (a *App) sendPresetToAgent(ctx context.Context, p config.ReviewPreset, isCommit bool) {
	scope := "selection"
	if isCommit {
		scope = "commit"
	}
	a.sendPresetWithContext(ctx, p, scope, "")
}

func isEditPreset(p config.ReviewPreset) bool {
	switch strings.ToLower(strings.TrimSpace(p.ID)) {
	case "tests", "increase-coverage", "simplify", "add-to-source":
		return true
	default:
		return false
	}
}

// commitEditPolicyInstruction returns explicit git commit/amend/fixup instructions
// for edit-capable presets when viewing a commit in gdiff.
func (a *App) commitEditPolicyInstruction(ctx context.Context) string {
	if a.commitMeta == nil || a.opts.RepoDir == "" {
		return ""
	}
	if !a.showCommitsSidebar && a.opts.Source != changeset.SourceShow {
		return ""
	}
	meta := a.commitMeta
	if !meta.LocalOnly {
		return fmt.Sprintf("\n\nGit policy: Commit %s is not local-only (may already be pushed). Do NOT amend or rewrite history; leave all edits uncommitted in the working tree.", meta.Short)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	clean, headHash, err := git.WorkingTreeStatus(ctx, a.opts.RepoDir)
	if err != nil {
		return "\n\nGit policy: Could not verify working-tree cleanliness. Do NOT amend or rewrite history; leave all edits uncommitted in the working tree."
	}
	if !clean {
		return fmt.Sprintf("\n\nGit policy: Commit %s is local-only, but the working tree already has uncommitted changes. Do NOT amend or rewrite history (to avoid mixing unrelated edits); leave your edits uncommitted in the working tree and explain why.", meta.Short)
	}
	isHead := headHash != "" && (headHash == meta.Hash || strings.HasPrefix(headHash, meta.Hash))
	if isHead {
		return fmt.Sprintf("\n\nGit policy: Commit %s is local-only HEAD and the working tree is clean. After making edits and verifying tests pass, amend it with `git add -A && git commit --amend --no-edit` (gdiff will auto-refresh the commit view). If tests fail, leave edits uncommitted and report the failure.", meta.Short)
	}
	rebaseBase := meta.Hash + "~1"
	if strings.TrimSpace(meta.Parents) == "" {
		rebaseBase = "--root"
	}
	return fmt.Sprintf("\n\nGit policy: Commit %s is local-only (older than HEAD) and the working tree is clean. After making edits and verifying tests pass, fold them into it with `git add -A && git commit --fixup %s && GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash %s` (gdiff will auto-refresh the commit view). If rebase fails or HEAD moved unexpectedly, run `git rebase --abort` and leave edits uncommitted.", meta.Short, meta.Hash, rebaseBase)
}

func (a *App) sendPresetWithContext(ctx context.Context, p config.ReviewPreset, scope, extraCtx string) {
	msg := a.buildPresetPromptWithContext(p, scope, extraCtx)
	if isEditPreset(p) {
		msg += a.commitEditPolicyInstruction(ctx)
	}
	kind := sendKindMessage
	if scope == "commit" {
		kind = sendKindCommit
	}
	sendOpts := agents.SendOptions{
		Model:  p.Model,
		Effort: p.Effort,
	}
	// Restrict headless inline capture strictly to read/explain presets (p.Inline == true).
	// Edit and heavy audit presets route to the configured/picked interactive agent session.
	if p.Inline && a.screen != nil && a.runCtx != nil {
		if _, err := exec.LookPath("agy"); err == nil && (p.Provider == "" || strings.EqualFold(p.Provider, "agy")) {
			a.agentSessions = []agents.Session{{
				Provider: agents.ProviderAGY,
				Title:    "agy",
				CWD:      a.opts.RepoDir,
				SameRepo: true,
			}}
			a.agentFilter = ""
			a.agentCursor = 0
			a.agentKind = kind
			a.agentMessage = msg
			a.agentEditMsg = false
			a.agentSendOpts = sendOpts
			a.dispatchToSelectedAgent(ctx)
			return
		}
	}
	a.agentSendOpts = sendOpts
	a.sendDirectOrPick(ctx, kind, msg)
}
