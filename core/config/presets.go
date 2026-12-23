package config

import "strings"

// ReviewPreset defines a reusable, provider-neutral agent review prompt preset
// with optional routing hints (provider, model, effort, fresh session, inline).
type ReviewPreset struct {
	ID       string   `toml:"id"`
	Label    string   `toml:"label"`
	Scope    string   `toml:"scope"`  // legacy single scope: "commit" | "range" | "file" | "selection" | "both"
	Scopes   []string `toml:"scopes"` // preferred multi-scope list: ["commit", "range", "file", "selection"]
	Provider string   `toml:"provider"`
	Model    string   `toml:"model"`
	Effort   string   `toml:"effort"` // "low" | "medium" | "high"
	Fresh    bool     `toml:"fresh"`
	Inline   bool     `toml:"inline"` // true = aimed at inline card explanation/output
	Prompt   string   `toml:"prompt"`
}

// MatchesScope reports whether the preset applies to the given context menu zone
// ("commit", "range", "file", or "selection").
func (p ReviewPreset) MatchesScope(scope string) bool {
	want := strings.ToLower(strings.TrimSpace(scope))
	if want == "" {
		return true
	}
	if len(p.Scopes) > 0 {
		for _, s := range p.Scopes {
			ns := strings.ToLower(strings.TrimSpace(s))
			if ns == "both" || ns == "all" || ns == want {
				return true
			}
		}
		return false
	}
	ps := strings.ToLower(strings.TrimSpace(p.Scope))
	return ps == "" || ps == "both" || ps == "all" || ps == want
}

// DefaultReviewPresets returns the built-in low-noise code-review presets,
// scoped to the context menu zone where each action makes the most sense.
func DefaultReviewPresets() []ReviewPreset {
	return []ReviewPreset{
		{
			ID:     "explain",
			Label:  "Explain code",
			Scopes: []string{"selection", "file"},
			Effort: "low",
			Inline: true,
			Prompt: "Start with a single line: `Title: <4-7 word summary of what this code does>`. Then explain concisely what changed, why it matters, and any subtle risks. Use markdown **bold** section labels and backticks around code identifiers.",
		},
		{
			ID:     "summarize",
			Label:  "Summarize changes",
			Scopes: []string{"range", "commit"},
			Effort: "low",
			Inline: true,
			Prompt: "Start with a single line: `Title: <4-7 word summary of these changes>`. Then summarize what changed across these commits, the core intent, and any notable risks or follow-ups. Use markdown **bold** section labels and backticks around code identifiers.",
		},
		{
			ID:     "bugs",
			Label:  "Review for bugs",
			Scopes: []string{"commit", "range", "file"},
			Effort: "high",
			Fresh:  true,
			Prompt: "Find concrete correctness bugs, edge cases, race conditions, or regressions. Skip style nits. Label each item as issue:, suggestion:, or nitpick: with exact file:line.",
		},
		{
			ID:     "security",
			Label:  "Security audit",
			Scopes: []string{"commit", "range", "file"},
			Effort: "high",
			Fresh:  true,
			Prompt: "Audit for concrete security flaws: input validation, path/symlink traversal, command/SQL injection, auth/privilege boundaries, and secret leaks. Skip style nits. Label each item as issue:, suggestion:, or nitpick: with exact file:line.",
		},
		{
			ID:     "tests",
			Label:  "Add missing tests",
			Scopes: []string{"commit", "file", "selection"},
			Effort: "high",
			Prompt: "Identify uncovered behavior, add focused tests (preferably in existing test files), and report the measured coverage increment before and after.",
		},
		{
			ID:     "perf",
			Label:  "Improve performance",
			Scopes: []string{"commit", "file"},
			Effort: "high",
			Prompt: "Identify measurable hot-path bottlenecks (allocations, redundant work, cache/memory pressure, blocking I/O, or unnecessary synchronization). Propose minimal changes and require before/after benchmark proof with zero correctness regression.",
		},
		{
			ID:     "simplify",
			Label:  "Simplify code",
			Scopes: []string{"file", "selection"},
			Effort: "medium",
			Inline: false,
			Prompt: "Remove dead code, legacy shims, redundant branches, and unnecessary complexity without changing behavior.",
		},
		{
			ID:     "rereview",
			Label:  "Re-review changes",
			Scopes: []string{"commit"},
			Effort: "high",
			Fresh:  true,
			Prompt: "Re-review this commit against the previous review round and report which findings are fixed and which remain open.",
		},
	}
}

// MergeReviewPresets overlays overrides onto base by matching ID (preserving
// non-empty base fields when omitted in an override) and appends new IDs.
func MergeReviewPresets(base, overrides []ReviewPreset) []ReviewPreset {
	out := make([]ReviewPreset, len(base))
	copy(out, base)
	idxByID := make(map[string]int, len(out))
	for i, p := range out {
		if id := strings.ToLower(strings.TrimSpace(p.ID)); id != "" {
			idxByID[id] = i
		}
	}
	for _, ov := range overrides {
		id := strings.ToLower(strings.TrimSpace(ov.ID))
		if id == "" {
			out = append(out, ov)
			continue
		}
		if i, ok := idxByID[id]; ok {
			cur := out[i]
			if ov.Label != "" {
				cur.Label = ov.Label
			}
			if ov.Scope != "" {
				cur.Scope = ov.Scope
				cur.Scopes = nil
			}
			if len(ov.Scopes) > 0 {
				cur.Scopes = append([]string(nil), ov.Scopes...)
			}
			if ov.Provider != "" {
				cur.Provider = ov.Provider
			}
			if ov.Model != "" {
				cur.Model = ov.Model
			}
			if ov.Effort != "" {
				cur.Effort = ov.Effort
			}
			if ov.Fresh {
				cur.Fresh = true
			}
			if ov.Inline {
				cur.Inline = true
			}
			if ov.Prompt != "" {
				cur.Prompt = ov.Prompt
			}
			out[i] = cur
		} else {
			idxByID[id] = len(out)
			out = append(out, ov)
		}
	}
	return out
}

// EffectiveReviewPresets returns built-in presets merged with user/repo overrides.
func (c Config) EffectiveReviewPresets() []ReviewPreset {
	return MergeReviewPresets(DefaultReviewPresets(), c.ReviewPresets)
}
