package tui

import (
	"os"
	"os/exec"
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
	inlinePreset := preset
	inlinePreset.Inline = true
	withCtx := app.buildPresetPromptWithContext(inlinePreset, "range", "Commit range: a..b (2 commits)")
	if !strings.Contains(withCtx, "inline") || !strings.Contains(withCtx, "Commit range: a..b (2 commits)") {
		t.Fatalf("expected inline routing tag and range context, got:\n%s", withCtx)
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
		{Hash: "123456abcdef", Short: "123456a", Subject: "fix: edge", Author: "A", Day: "2026-12-22"},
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

	joinLabels := func(items []menuItem) string {
		var out []string
		for _, it := range items {
			out = append(out, it.label)
		}
		return strings.Join(out, " | ")
	}

	// 1. Diff / selection menu focuses on inline understanding and targeted edits.
	diffJoined := joinLabels(app.buildContextMenuItems(app.sidebarWidth()+10, 12))
	for _, want := range []string{"Explain code", "Check coverage & add tests", "Simplify code"} {
		if !strings.Contains(diffJoined, want) {
			t.Fatalf("expected %q in diff menu, got: %s", want, diffJoined)
		}
	}
	for _, forbid := range []string{"Review for bugs", "Security audit", "Summarize changes", "Re-review changes"} {
		if strings.Contains(diffJoined, forbid) {
			t.Fatalf("did not expect %q in diff menu, got: %s", forbid, diffJoined)
		}
	}

	// 2. File header menu includes file-scoped audits and explain.
	if len(app.fileBarHits) == 0 {
		t.Fatal("expected fileBarHits populated")
	}
	fb := app.fileBarHits[0]
	fileJoined := joinLabels(app.buildContextMenuItems(fb.startX+2, fb.y))
	for _, want := range []string{"Explain code", "Review for bugs", "Security audit", "Check coverage & add tests", "Improve performance", "Simplify code"} {
		if !strings.Contains(fileJoined, want) {
			t.Fatalf("expected %q in file menu, got: %s", want, fileJoined)
		}
	}
	if strings.Contains(fileJoined, "Re-review changes") {
		t.Fatalf("did not expect commit-only 'Re-review changes' in file menu, got: %s", fileJoined)
	}

	// 3. Single commit sidebar card menu includes full commit reviews + re-review, not line-level explain.
	if len(app.commitHits) < 2 {
		t.Fatalf("expected >= 2 commitHits populated, got %d", len(app.commitHits))
	}
	ch := app.commitHits[0]
	commitJoined := joinLabels(app.buildContextMenuItems(2, ch.startY))
	for _, want := range []string{"Summarize changes", "Review for bugs", "Security audit", "Check coverage & add tests", "Improve performance", "Re-review changes"} {
		if !strings.Contains(commitJoined, want) {
			t.Fatalf("expected %q in commit menu, got: %s", want, commitJoined)
		}
	}
	if strings.Contains(commitJoined, "Explain code") {
		t.Fatalf("did not expect 'Explain code' in commit menu, got: %s", commitJoined)
	}

	// 4. Multi-commit range menu includes range-level reviews and summary.
	app.commitsRangeAnchor = 0
	app.commitsCursor = 1
	rangeJoined := joinLabels(app.buildContextMenuItems(2, app.commitHits[1].startY))
	for _, want := range []string{"Summarize changes", "Review for bugs", "Security audit"} {
		if !strings.Contains(rangeJoined, want) {
			t.Fatalf("expected %q in range menu, got: %s", want, rangeJoined)
		}
	}
	for _, forbid := range []string{"Explain code", "Re-review changes"} {
		if strings.Contains(rangeJoined, forbid) {
			t.Fatalf("did not expect %q in range menu, got: %s", forbid, rangeJoined)
		}
	}
	app.clearCommitRange()

	// Right-clicking a preset row inside the open context menu cycles effort in place.
	app.handleMouse(tcell.NewEventMouse(app.sidebarWidth()+10, 12, tcell.Button3, tcell.ModNone))
	app.render()
	bx, by, _, _ := app.ctxMenuBox[0], app.ctxMenuBox[1], app.ctxMenuBox[2], app.ctxMenuBox[3]
	presetRow := -1
	for i, it := range app.ctxMenuItems {
		if it.label == "Check coverage & add tests" {
			presetRow = i
			break
		}
	}
	if presetRow < 0 {
		t.Fatal("expected 'Check coverage & add tests' preset in open context menu")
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

func TestCommitEditPolicyInstruction(t *testing.T) {
	dir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.go")
	runGit("commit", "-m", "root commit")
	rootSHA := runGit("rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "b.go")
	runGit("commit", "-m", "second commit")
	secondSHA := runGit("rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(dir, "c.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "c.go")
	runGit("commit", "-m", "head commit")
	headSHA := runGit("rev-parse", "HEAD")

	app := New(changeset.Options{
		RepoDir: dir,
		Source:  changeset.SourceShow,
	})

	// 1. Pushed (not LocalOnly) -> never amend.
	pushed := git.CommitMeta{Hash: headSHA, Short: headSHA[:7], LocalOnly: false}
	app.commitMeta = &pushed
	got := app.commitEditPolicyInstruction(t.Context())
	if !strings.Contains(got, "not local-only") || !strings.Contains(got, "Do NOT amend") {
		t.Fatalf("expected no-amend policy for pushed commit, got: %q", got)
	}

	// 2. Local-only HEAD + clean tree -> amend.
	head := git.CommitMeta{Hash: headSHA, Short: headSHA[:7], Parents: secondSHA, LocalOnly: true}
	app.commitMeta = &head
	got = app.commitEditPolicyInstruction(t.Context())
	if !strings.Contains(got, "git commit --amend --no-edit") {
		t.Fatalf("expected amend policy for local-only clean HEAD, got: %q", got)
	}

	// 3. Local-only older commit + clean tree -> fixup + autosquash.
	older := git.CommitMeta{Hash: secondSHA, Short: secondSHA[:7], Parents: rootSHA, LocalOnly: true}
	app.commitMeta = &older
	got = app.commitEditPolicyInstruction(t.Context())
	if !strings.Contains(got, "git commit --fixup "+secondSHA) || !strings.Contains(got, "git rebase -i --autosquash "+secondSHA+"~1") {
		t.Fatalf("expected fixup+autosquash policy for older local-only commit, got: %q", got)
	}

	// 4. Local-only root commit + clean tree -> --root.
	root := git.CommitMeta{Hash: rootSHA, Short: rootSHA[:7], Parents: "", LocalOnly: true}
	app.commitMeta = &root
	got = app.commitEditPolicyInstruction(t.Context())
	if !strings.Contains(got, "git rebase -i --autosquash --root") {
		t.Fatalf("expected --root rebase policy for root commit, got: %q", got)
	}

	// 5. Dirty working tree -> refuse auto-amend.
	if err := os.WriteFile(filepath.Join(dir, "dirty.tmp"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.commitMeta = &head
	got = app.commitEditPolicyInstruction(t.Context())
	if !strings.Contains(got, "already has uncommitted changes") || !strings.Contains(got, "Do NOT amend") {
		t.Fatalf("expected dirty-tree fallback policy, got: %q", got)
	}
}
