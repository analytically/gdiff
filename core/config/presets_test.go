package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultAndMergeReviewPresets(t *testing.T) {
	defs := DefaultReviewPresets()
	if len(defs) < 4 {
		t.Fatalf("expected >= 4 default presets, got %d", len(defs))
	}
	hasBugs, hasExplain, hasTests, hasReReview := false, false, false, false
	for _, p := range defs {
		switch p.ID {
		case "bugs":
			hasBugs = true
			if p.Effort != "high" || !p.Fresh {
				t.Fatalf("expected bugs preset effort=high fresh=true, got %+v", p)
			}
		case "explain":
			hasExplain = true
			if p.Effort != "low" {
				t.Fatalf("expected explain preset effort=low, got %+v", p)
			}
		case "tests":
			hasTests = true
			if p.Effort != "medium" {
				t.Fatalf("expected tests preset effort=medium, got %+v", p)
			}
		case "rereview":
			hasReReview = true
			if p.Scope != "commit" || !p.Fresh {
				t.Fatalf("expected rereview scope=commit fresh=true, got %+v", p)
			}
		}
	}
	if !hasBugs || !hasExplain || !hasTests || !hasReReview {
		t.Fatalf("missing default presets: %+v", defs)
	}

	// Override existing preset (keeping unspecified fields) and append a custom one.
	merged := MergeReviewPresets(defs, []ReviewPreset{
		{ID: "bugs", Model: "opus", Prompt: "Custom bug prompt."},
		{ID: "perf", Label: "Perf check", Scope: "selection", Effort: "high", Prompt: "Find allocations."},
	})
	if len(merged) != len(defs)+1 {
		t.Fatalf("expected %d merged presets, got %d", len(defs)+1, len(merged))
	}
	var bugs, perf ReviewPreset
	for _, p := range merged {
		if p.ID == "bugs" {
			bugs = p
		}
		if p.ID == "perf" {
			perf = p
		}
	}
	if bugs.Model != "opus" || bugs.Prompt != "Custom bug prompt." || bugs.Label != "Review for bugs" || bugs.Effort != "high" {
		t.Fatalf("unexpected overridden bugs preset: %+v", bugs)
	}
	if perf.Label != "Perf check" || perf.Scope != "selection" {
		t.Fatalf("unexpected appended perf preset: %+v", perf)
	}
}

func TestConfigLoadsReviewPresetsFromTOML(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	dir := filepath.Join(cfgHome, "gdiff")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tomlData := `
[[review_presets]]
id = "bugs"
model = "claude-opus"
effort = "high"
fresh = true
prompt = "Strict bug review."

[[review_presets]]
id = "security"
label = "Security audit"
scope = "both"
provider = "codex"
prompt = "Check injection and auth flaws."
`
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(tomlData), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load("")
	if len(cfg.Notices) > 0 {
		t.Fatalf("unexpected config notices: %v", cfg.Notices)
	}
	eff := cfg.EffectiveReviewPresets()
	foundBugs, foundSec := false, false
	for _, p := range eff {
		if p.ID == "bugs" && p.Model == "claude-opus" && p.Prompt == "Strict bug review." {
			foundBugs = true
		}
		if p.ID == "security" && p.Provider == "codex" && p.Label == "Security audit" {
			foundSec = true
		}
	}
	if !foundBugs || !foundSec {
		t.Fatalf("expected overridden bugs and custom security presets in %+v", eff)
	}
}
