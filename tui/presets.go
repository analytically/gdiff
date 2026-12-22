package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/config"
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

func (a *App) sendPresetWithContext(ctx context.Context, p config.ReviewPreset, scope, extraCtx string) {
	msg := a.buildPresetPromptWithContext(p, scope, extraCtx)
	kind := sendKindMessage
	if scope == "commit" {
		kind = sendKindCommit
	}
	sendOpts := agents.SendOptions{
		Model:  p.Model,
		Effort: p.Effort,
	}
	// Run inline review presets directly via agy when available so they render
	// inline below the code instead of forking a new terminal window via omarchy.
	if a.screen != nil && a.runCtx != nil {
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
