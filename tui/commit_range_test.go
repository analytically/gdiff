package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestCommitRangeShiftClickAndContextMenuSafety(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(120, 34)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		CommitsMode: true,
	})
	app.screen = sim
	app.width, app.height = 120, 34
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "aaaaaaa1", Short: "aaaaaaa", Subject: "c1", Author: "A", Day: "2026-12-22", LocalOnly: true},
		{Hash: "bbbbbbb2", Short: "bbbbbbb", Subject: "c2", Author: "A", Day: "2026-12-22", LocalOnly: true},
		{Hash: "ccccccc3", Short: "ccccccc", Subject: "c3", Author: "A", Day: "2026-12-22", LocalOnly: true},
		{Hash: "ddddddd4", Short: "ddddddd", Subject: "c4", Author: "A", Day: "2026-12-22", LocalOnly: false},
	}
	app.commitsCursor = 0
	app.commitsRangeAnchor = -1
	app.render()

	if len(app.commitHits) < 4 {
		t.Fatalf("expected 4 commitHits, got %d", len(app.commitHits))
	}
	// Shift+Click card 2 selects range [0, 2] (3 local-only commits).
	app.handleMouse(tcell.NewEventMouse(2, app.commitHits[2].startY, tcell.Button1, tcell.ModShift))
	lo, hi := app.selectedCommitRange()
	if lo != 0 || hi != 2 {
		t.Fatalf("expected selected range [0, 2], got [%d, %d]", lo, hi)
	}
	// Right-click inside range shows Squash/Fixup/Copy range/Copy SHAs.
	items := app.buildContextMenuItems(2, app.commitHits[1].startY)
	var labels []string
	for _, it := range items {
		labels = append(labels, it.label)
	}
	joined := strings.Join(labels, " | ")
	for _, want := range []string{"Rebase 3 commits with Agent", "Squash 3 commits", "Fixup 3 commits", "Copy range", "Copy 3 SHAs"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in multi-commit menu, got: %s", want, joined)
		}
	}

	// Ctrl+Click also extends selection (for terminals that intercept Shift+Click).
	app.clearCommitRange()
	app.commitsCursor = 0
	app.handleMouse(tcell.NewEventMouse(2, app.commitHits[2].startY, tcell.Button1, tcell.ModCtrl))
	if lo, hi := app.selectedCommitRange(); lo != 0 || hi != 2 {
		t.Fatalf("expected Ctrl+Click range [0, 2], got [%d, %d]", lo, hi)
	}

	// Shift+Click card 3 includes pushed commit -> Squash/Fixup/Rebase with Agent must be suppressed!
	app.handleMouse(tcell.NewEventMouse(2, app.commitHits[3].startY, tcell.Button1, tcell.ModShift))
	itemsPushed := app.buildContextMenuItems(2, app.commitHits[1].startY)
	var labelsPushed []string
	for _, it := range itemsPushed {
		labelsPushed = append(labelsPushed, it.label)
	}
	joinedPushed := strings.Join(labelsPushed, " | ")
	if strings.Contains(joinedPushed, "Squash") || strings.Contains(joinedPushed, "Fixup") || strings.Contains(joinedPushed, "Rebase") {
		t.Fatalf("expected Squash/Fixup/Rebase hidden when pushed commit is in range, got: %s", joinedPushed)
	}
}

func TestSquashCommitRangeInTempRepo(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	run("init")
	run("config", "user.email", "t@example.com")
	run("config", "user.name", "Test")
	commitFile := func(name, content, msg string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", name)
		run("commit", "-m", msg)
		return run("rev-parse", "HEAD")
	}
	base := commitFile("a.txt", "base\n", "base")
	run("branch", "upstream", base)
	run("branch", "--set-upstream-to=upstream")
	h1 := commitFile("b.txt", "1\n", "feat: one")
	h2 := commitFile("c.txt", "2\n", "feat: two")
	h3 := commitFile("d.txt", "3\n", "feat: three")

	app := New(changeset.Options{RepoDir: dir, CommitsMode: true})
	app.commits = []git.CommitMeta{
		{Hash: h3, Short: h3[:7], Subject: "feat: three", LocalOnly: true},
		{Hash: h2, Short: h2[:7], Subject: "feat: two", LocalOnly: true},
		{Hash: h1, Short: h1[:7], Subject: "feat: one", LocalOnly: true},
		{Hash: base, Short: base[:7], Subject: "base", LocalOnly: false},
	}
	hook := filepath.Join(dir, ".git", "hooks", "commit-msg")
	run("config", "core.hooksPath", filepath.Dir(hook))
	if err := os.MkdirAll(filepath.Dir(hook), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	app.squashOrFixupCommitRange(0, 2, false)
	if head := run("rev-parse", "HEAD"); head != h3 || app.lastRewriteHead != "" {
		t.Fatalf("bypassed commit-msg hook, HEAD=%s", head)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	app.squashOrFixupCommitRange(0, 2, false)
	if app.lastRewriteHead != h3 {
		t.Fatalf("expected lastRewriteHead=%s, got %s", h3, app.lastRewriteHead)
	}
	if count := run("rev-list", "--count", "HEAD"); count != "2" {
		t.Fatalf("expected 2 commits after squashing 3 into 1, got %s", count)
	}
	msg := run("log", "-1", "--format=%B")
	for _, want := range []string{"feat: one", "feat: two", "feat: three"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected %q in squashed message, got:\n%s", want, msg)
		}
	}
}
