package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestAgentPickerAndCodePointer(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 24)
	app.screen = sim
	app.width, app.height = 100, 24

	patch := []byte(`diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -10,2 +10,2 @@
-oldLine := 1
+newLine := 2
`)
	e := changeset.FileEntry{Index: 0, Path: "main.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	ptr := app.activeCodePointer()
	if !strings.Contains(ptr, "`main.go:10`") || !strings.Contains(ptr, "oldLine := 1") {
		t.Fatalf("unexpected code pointer:\n%s", ptr)
	}

	app.agentSessions = []agents.Session{
		{Provider: agents.ProviderOmarchy, ID: "default", Title: "Omarchy default agent"},
		{Provider: agents.ProviderClaude, ID: "c1", Title: "Fix login", SameRepo: true},
		{Provider: agents.ProviderCodex, ID: "x1", Title: "Refactor DB"},
	}
	app.showAgentPicker = true
	app.agentKind = sendKindPointer
	app.render()
	text := readSimScreen(sim, 100, 24)
	if !strings.Contains(text, "Send to agent") || !strings.Contains(text, "Fix login") || !strings.Contains(text, "codex") {
		t.Fatalf("expected agent picker modal on screen, got:\n%s", text)
	}

	// Left/Right/Tab/Backtab switch payload mode; typing filters sessions; Esc closes.
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.agentKind != sendKindMessage {
		t.Fatalf("expected Tab to cycle pointer -> message, got %v", app.agentKind)
	}
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if app.agentKind != sendKindCommit {
		t.Fatalf("expected Right to wrap message -> commit, got %v", app.agentKind)
	}
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	if app.agentKind != sendKindMessage {
		t.Fatalf("expected Left to wrap commit -> message, got %v", app.agentKind)
	}
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	if app.agentKind != sendKindPointer {
		t.Fatalf("expected Backtab to switch message -> pointer, got %v", app.agentKind)
	}
	// Click on "commit" tab switches mode directly.
	commitTab := app.agentTabHits[0]
	app.handleAgentPickerMouse(t.Context(), commitTab[0]+1, app.agentBox[1]+1, tcell.Button1)
	if app.agentKind != sendKindCommit {
		t.Fatalf("expected clicking commit tab to switch to commit, got %v", app.agentKind)
	}
	// Verify markdown heading cleanup on pasted prompt titles.
	if got := cleanAgentSessionTitle("# AGENTS.md instructions\nfor repo"); got != "AGENTS.md instructions for repo" {
		t.Fatalf("unexpected cleaned title: %q", got)
	}
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModNone))
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'l', tcell.ModNone))
	if len(app.filteredAgentSessions()) != 1 || app.filteredAgentSessions()[0].Provider != agents.ProviderClaude {
		t.Fatalf("expected filter 'cl' to narrow to claude, got %+v", app.filteredAgentSessions())
	}
	app.handleAgentPickerKey(t.Context(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.showAgentPicker {
		t.Fatal("expected Esc to close agent picker")
	}
}

func TestDiffModeAgentBarSelectTextAndSendWithComment(t *testing.T) {
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Label:       "working tree",
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 26)
	app.screen = sim
	app.width, app.height = 120, 26

	patch := []byte(`diff --git a/pkg/engine.go b/pkg/engine.go
--- a/pkg/engine.go
+++ b/pkg/engine.go
@@ -40,5 +40,6 @@ func Step() {
 	before := 1
+	buf := make([]byte, 1024)
+	n := fill(buf)
+	consume(buf[:n])
 	after := 2
 }
`)
	e := changeset.FileEntry{Index: 0, Path: "pkg/engine.go", Status: changeset.StatusModified, Added: 3}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	// 1) Agent prompt bar must be visible in Diff Mode too!
	if got := app.commitPromptBarHeight(); got != 3 {
		t.Fatalf("expected agent prompt bar height 3 in diff mode, got %d", got)
	}
	initialScreen := readSimScreen(sim, 120, 26)
	if !strings.Contains(initialScreen, "for an agent") || !strings.Contains(initialScreen, "Enter send") {
		t.Fatalf("expected agent prompt bar rendered in diff mode:\n%s", initialScreen)
	}

	// 2) Drag-select the 3 added lines (lines 41..43) in the diff pane.
	var rowStart, rowEnd renderedCodeRow
	foundStart, foundEnd := false, false
	for _, r := range app.codeRows {
		if strings.Contains(r.text, "buf := make") {
			rowStart = r
			foundStart = true
		}
		if strings.Contains(r.text, "consume(buf[:n])") {
			rowEnd = r
			foundEnd = true
		}
	}
	if !foundStart || !foundEnd {
		t.Fatalf("could not locate target code rows in diff pane: %+v", app.codeRows)
	}
	app.handleMouse(tcell.NewEventMouse(rowStart.startX, rowStart.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(rowEnd.endX-1, rowEnd.y, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(rowEnd.endX-1, rowEnd.y, tcell.ButtonNone, tcell.ModNone))
	if !app.sel.active {
		t.Fatalf("expected selection active after mouse drag")
	}
	app.render()
	withSelScreen := readSimScreen(sim, 120, 26)
	if !strings.Contains(withSelScreen, "+ sel") {
		t.Fatalf("expected '+ sel' badge in diff-mode agent bar when text is selected:\n%s", withSelScreen)
	}

	// 3) Click the agent bar in Diff Mode (and also verify Esc + 'c' re-focuses it) without losing selection!
	promptClickY := app.height - 1 - 2 // middle input row of 3-row agent bar
	app.handleMouse(tcell.NewEventMouse(10, promptClickY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(10, promptClickY, tcell.ButtonNone, tcell.ModNone))
	if !app.commitPromptFocused || !app.sel.active {
		t.Fatalf("clicking agent bar in diff mode should focus bar and preserve selection (focused=%v sel=%v)",
			app.commitPromptFocused, app.sel.active)
	}
	app.handleKey(t.Context(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.commitPromptFocused {
		t.Fatalf("expected Esc to blur agent bar")
	}
	app.handleKey(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModNone))
	if !app.commitPromptFocused || !app.sel.active {
		t.Fatalf("pressing 'c' in diff mode should focus agent bar and keep selection (focused=%v sel=%v)",
			app.commitPromptFocused, app.sel.active)
	}

	// 4) Type a comment containing 'q', 'L', 'm' (must type into bar, NOT quit or switch modes!) and press Enter.
	comment := "hoist make([]byte) out of quick Loop mode"
	for _, r := range comment {
		if quit := app.handleKey(t.Context(), tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone)); quit {
			t.Fatalf("typing %q in diff-mode agent bar unexpectedly quit viewer", string(r))
		}
	}
	if app.showCommitsSidebar {
		t.Fatalf("typing 'L' inside diff-mode agent bar switched to commits mode!")
	}
	app.handleKey(t.Context(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if !app.showAgentPicker {
		t.Fatalf("expected Enter in diff-mode agent bar to open agent picker")
	}

	// 5) Built payload must include the user's comment, exact file:startLine-endLine, and selected code snippet!
	payload, err := app.buildAgentPayload(t.Context(), app.agentKind, app.agentMessage)
	if err != nil {
		t.Fatalf("buildAgentPayload failed: %v", err)
	}
	for _, want := range []string{
		comment,
		"`pkg/engine.go:41-43`",
		"buf := make([]byte, 1024)",
		"n := fill(buf)",
		"consume(buf[:n])",
	} {
		if !strings.Contains(payload, want) {
			t.Fatalf("expected %q in diff-mode agent payload, got:\n%s", want, payload)
		}
	}
}
