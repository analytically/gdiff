package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/coverage"
	"github.com/analytically/gdiff/diff/proofs"
	"github.com/gdamore/tcell/v2"
)

func TestCoverageStaleProofBadgesAndDynamicContextMenuActions(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "queue.go")
	if err := os.WriteFile(srcPath, []byte("package q\nfunc Enqueue() {}\nfunc Dequeue() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(dir, "cover.out")
	coverData := `mode: set
queue.go:1.1,1.10 1 1
queue.go:2.1,2.20 1 0
queue.go:3.1,3.20 1 0
`
	if err := os.WriteFile(coverPath, []byte(coverData), 0o644); err != nil {
		t.Fatal(err)
	}
	// Backdate cover.out so queue.go is newer (stale).
	past := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(coverPath, past, past); err != nil {
		t.Fatal(err)
	}
	prof, err := coverage.LoadFile(coverPath, dir)
	if err != nil {
		t.Fatal(err)
	}

	proofPath := filepath.Join(dir, "proofs.json")
	proofJSON := `{
  "version": 1,
  "items": [
    {
      "tool": "quint",
      "spec": "specs/inbox.qnt",
      "property": "noLostMessages",
      "file": "queue.go",
      "lines": [1, 3],
      "status": "proven",
      "commit": "abcdef123456"
    }
  ]
}`
	if err := os.WriteFile(proofPath, []byte(proofJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, err := proofs.LoadFile(proofPath)
	if err != nil {
		t.Fatal(err)
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)

	app := New(changeset.Options{
		RepoDir:     dir,
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		HunkHeaders: true,
	})
	app.screen = sim
	app.width, app.height = 120, 24
	app.cov = prof
	app.showCoverage = true
	app.proofs = mf
	app.commitHash = "999999999999"

	patch := []byte(`diff --git a/queue.go b/queue.go
--- a/queue.go
+++ b/queue.go
@@ -0,0 +1,3 @@
+package q
+func Enqueue() {}
+func Dequeue() {}
`)
	e := changeset.FileEntry{Index: 0, Path: "queue.go", Status: changeset.StatusAdded, Added: 3}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	// Both proof badge (stale) and coverage badge (stale) appear on the file header bar.
	frame := readSimScreen(sim, 120, 24)
	if !strings.Contains(frame, "◇ 1 stale") {
		t.Fatalf("expected stale proof badge '◇ 1 stale' on header, got:\n%s", frame)
	}
	if !strings.Contains(frame, "cov 1/3 (33%) stale") {
		t.Fatalf("expected stale coverage badge on header, got:\n%s", frame)
	}

	// File context menu shows dynamic coverage label (33% stale) and Re-verify stale proof, with NO duplicate "Add missing tests".
	fb := app.fileBarHits[0]
	fileItems := app.buildContextMenuItems(fb.startX+2, fb.y)
	var fileLabels []string
	for _, it := range fileItems {
		fileLabels = append(fileLabels, it.label)
	}
	fileJoined := strings.Join(fileLabels, " | ")
	if !strings.Contains(fileJoined, "Increase test coverage, only 33% (stale)") || !strings.Contains(fileJoined, "Re-verify stale proof") {
		t.Fatalf("expected dynamic coverage & proof actions in file menu, got: %s", fileJoined)
	}
	if strings.Contains(fileJoined, "Add missing tests") || strings.Contains(fileJoined, "Check coverage & add tests") {
		t.Fatalf("did not expect duplicate generic test item in file menu when coverage is loaded, got: %s", fileJoined)
	}

	// Commit context menu also shows "Increase test coverage, only 33% (stale)".
	commitItems := app.appendPresetMenuItems(nil, "commit", true)
	var commitLabels []string
	for _, it := range commitItems {
		commitLabels = append(commitLabels, it.label)
	}
	commitJoined := strings.Join(commitLabels, " | ")
	if !strings.Contains(commitJoined, "Increase test coverage, only 33% (stale)") {
		t.Fatalf("expected commit coverage action, got: %s", commitJoined)
	}

	// Selection context menu covering uncovered line 2 shows "Cover this code with tests (stale)".
	app.sel.active = true
	app.sel.blockFile = "queue.go"
	app.sel.blockMinNum = 2
	app.sel.blockMaxNum = 2
	selItems := app.buildContextMenuItems(20, 10)
	var selLabels []string
	for _, it := range selItems {
		selLabels = append(selLabels, it.label)
	}
	selJoined := strings.Join(selLabels, " | ")
	if !strings.Contains(selJoined, "Cover this code with tests (stale)") || !strings.Contains(selJoined, "Re-verify stale proof") {
		t.Fatalf("expected dynamic coverage & proof actions in selection menu, got: %s", selJoined)
	}

	// Selection covering only 100%-covered line 1 hides the test item completely.
	app.sel.blockMinNum = 1
	app.sel.blockMaxNum = 1
	covSelItems := app.buildContextMenuItems(20, 10)
	var covSelLabels []string
	for _, it := range covSelItems {
		covSelLabels = append(covSelLabels, it.label)
	}
	covSelJoined := strings.Join(covSelLabels, " | ")
	if strings.Contains(covSelJoined, "Cover this code") || strings.Contains(covSelJoined, "Increase test coverage") || strings.Contains(covSelJoined, "Check coverage") {
		t.Fatalf("expected coverage/test item hidden for 100%% covered selection, got: %s", covSelJoined)
	}

	// Matching proof commit turns the badge back to ◆ 1 proven.
	app.commitHash = "abcdef123456"
	badge, fg := app.formatFileProofBadge(&app.slots[0])
	if badge != "◆ 1 proven" || fg != app.theme.AddFG {
		t.Fatalf("expected '◆ 1 proven' in AddFG, got %q %v", badge, fg)
	}
}
