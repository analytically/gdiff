package config

import "strings"

// ReviewPreset defines a reusable, provider-neutral agent review prompt preset
// with optional routing hints (provider, model, effort, fresh session).
type ReviewPreset struct {
	ID       string `toml:"id"`
	Label    string `toml:"label"`
	Scope    string `toml:"scope"` // "commit" | "selection" | "both"
	Provider string `toml:"provider"`
	Model    string `toml:"model"`
	Effort   string `toml:"effort"` // "low" | "medium" | "high"
	Fresh    bool   `toml:"fresh"`
	Prompt   string `toml:"prompt"`
}

// DefaultReviewPresets returns the built-in low-noise code-review presets.
func DefaultReviewPresets() []ReviewPreset {
	return []ReviewPreset{
		{
			ID:     "bugs",
			Label:  "Review for bugs",
			Scope:  "both",
			Effort: "high",
			Fresh:  true,
			Prompt: "Find concrete correctness bugs, edge cases, race conditions, or regressions. Skip style nits. Label each item as issue:, suggestion:, or nitpick: with exact file:line.",
		},
		{
			ID:     "explain",
			Label:  "Explain this",
			Scope:  "both",
			Effort: "low",
			Prompt: "Explain concisely what changed, why it matters, and any subtle risks.",
		},
		{
			ID:     "tests",
			Label:  "Add missing tests",
			Scope:  "both",
			Effort: "high",
			Prompt: "Identify uncovered behavior, add focused tests (preferably in existing test files), and report the measured coverage increment before and after.",
		},
		{
			ID:     "perf",
			Label:  "Improve performance",
			Scope:  "both",
			Effort: "high",
			Prompt: "Identify measurable hot-path bottlenecks (allocations, redundant work, cache/memory pressure, blocking I/O, or unnecessary synchronization). Propose minimal changes and require before/after benchmark proof with zero correctness regression.",
		},
		{
			ID:     "security",
			Label:  "Security audit",
			Scope:  "both",
			Effort: "high",
			Fresh:  true,
			Prompt: "Audit for concrete security flaws: input validation, path/symlink traversal, command/SQL injection, auth/privilege boundaries, and secret leaks. Skip style nits. Label each item as issue:, suggestion:, or nitpick: with exact file:line.",
		},
		{
			ID:     "simplify",
			Label:  "Simplify code",
			Scope:  "both",
			Effort: "medium",
			Prompt: "Remove dead code, legacy shims, redundant branches, and unnecessary complexity without changing behavior.",
		},
		{
			ID:     "rereview",
			Label:  "Re-review changes",
			Scope:  "commit",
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
