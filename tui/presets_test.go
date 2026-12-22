package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestBuildPresetPromptIncludesContextAndRepoRules(t *testing.T) {
	repoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repoDir, "AGENTS.md"), []byte("# rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := New(changeset.Options{
		RepoDir: repoDir,
		Mode:    changeset.ModeUnified,
	})
	preset := config.ReviewPreset{
		ID:     "bugs",
		Label:  "Review for bugs",
		Scope:  "both",
		Model:  "opus",
		Effort: "high",
		Fresh:  true,
		Prompt: "Find real bugs only.",
	}
	got := app.buildPresetPrompt(preset, false)
	for _, want := range []string{"Find real bugs only.", "AGENTS.md", "model: opus", "effort: high", "fresh session"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in preset prompt, got:\n%s", want, got)
		}
	}

	// Verbosity setting injects brief/detailed guidance.
	app.modelVerbosity = "brief"
	brief := app.buildPresetPrompt(preset, false)
	if !strings.Contains(brief, "verbosity: brief") || !strings.Contains(brief, "3–5 bullet points") {
		t.Fatalf("expected brief verbosity guidance, got:\n%s", brief)
	}
	app.modelVerbosity = "detailed"
	detailed := app.buildPresetPrompt(preset, false)
	if !strings.Contains(detailed, "verbosity: detailed") || !strings.Contains(detailed, "trade-offs") {
		t.Fatalf("expected detailed verbosity guidance, got:\n%s", detailed)
	}
}

func TestContextMenuShowsReviewPresetsByScope(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(120, 30)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		CommitsMode: true,
		ShowSidebar: true,
	})
	app.screen = sim
	app.width, app.height = 120, 30
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "abcdef123456", Short: "abcdef1", Subject: "feat: demo", Author: "A", Day: "2026-12-22"},
	}
	app.commitsCursor = 0
	app.commitMeta = &app.commits[0]
	patch := []byte(`diff --git a/demo.go b/demo.go
--- a/demo.go
+++ b/demo.go
@@ -1,1 +1,1 @@
-old
+new
`)
	e := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	// Diff pane menu shows both-scope presets ("Review for bugs", "Explain this", "Add missing tests"),
	// and hides commit-only "Re-review changes".
	diffItems := app.buildContextMenuItems(app.sidebarWidth()+10, 12)
	var diffLabels []string
	for _, it := range diffItems {
		diffLabels = append(diffLabels, it.label)
	}
	diffJoined := strings.Join(diffLabels, " | ")
	if !strings.Contains(diffJoined, "Review for bugs") || !strings.Contains(diffJoined, "Explain this") || strings.Contains(diffJoined, "Re-review changes") {
		t.Fatalf("unexpected diff context menu preset items: %s", diffJoined)
	}

	// Commit sidebar card menu includes commit-only "Re-review changes".
	if len(app.commitHits) == 0 {
		t.Fatal("expected commitHits populated")
	}
	ch := app.commitHits[0]
	commitItems := app.buildContextMenuItems(2, ch.startY)
	var commitLabels []string
	for _, it := range commitItems {
		commitLabels = append(commitLabels, it.label)
	}
	commitJoined := strings.Join(commitLabels, " | ")
	if !strings.Contains(commitJoined, "Re-review changes") || !strings.Contains(commitJoined, "Review for bugs") {
		t.Fatalf("unexpected commit context menu preset items: %s", commitJoined)
	}

	// Right-clicking a preset row inside the open context menu cycles effort in place.
	app.handleMouse(tcell.NewEventMouse(app.sidebarWidth()+10, 12, tcell.Button3, tcell.ModNone))
	app.render()
	bx, by, _, _ := app.ctxMenuBox[0], app.ctxMenuBox[1], app.ctxMenuBox[2], app.ctxMenuBox[3]
	presetRow := -1
	for i, it := range app.ctxMenuItems {
		if it.label == "Review for bugs" {
			presetRow = i
			break
		}
	}
	if presetRow < 0 {
		t.Fatal("expected 'Review for bugs' preset in open context menu")
	}
	app.handleMouse(tcell.NewEventMouse(bx+2, by+1+presetRow, tcell.Button3, tcell.ModNone))
	if !app.ctxMenuOpen || app.ctxMenuItems[presetRow].hint != "low" {
		t.Fatalf("expected effort high->low with menu still open, open=%v hint=%q", app.ctxMenuOpen, app.ctxMenuItems[presetRow].hint)
	}
	app.handleMouse(tcell.NewEventMouse(bx+2, by+1+presetRow, tcell.Button3, tcell.ModNone))
	if app.ctxMenuItems[presetRow].hint != "medium" {
		t.Fatalf("expected effort low->medium, got %q", app.ctxMenuItems[presetRow].hint)
	}
	app.handleMouse(tcell.NewEventMouse(bx+2, by+1+presetRow, tcell.Button3, tcell.ModNone))
	if app.ctxMenuItems[presetRow].hint != "high" {
		t.Fatalf("expected effort medium->high, got %q", app.ctxMenuItems[presetRow].hint)
	}
}
