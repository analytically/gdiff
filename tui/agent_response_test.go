package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestAgentResponseOverlayRendersMarkdownAndActionButtons(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(110, 28)
	app := New(changeset.Options{
		Mode:  changeset.ModeUnified,
		Theme: "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = 110, 28
	app.agentRespOpen = true
	app.agentRespTitle = "agy (low)"
	app.agentRespBody = "## Summary\n\nUses `renderMarkdownStream` for clean output."
	app.render()

	frame := readSimScreen(sim, 110, 28)
	if !strings.Contains(frame, "Summary") || strings.Contains(frame, "`renderMarkdownStream`") {
		t.Fatalf("expected markdown rendered without raw backticks:\n%s", frame)
	}
	for _, want := range []string{"d Dig deeper", "a Add comment", "y Copy", "Esc Close"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected action button %q in overlay:\n%s", want, frame)
		}
	}
	if len(app.agentRespBtns) != 4 {
		t.Fatalf("expected 4 clickable bottom action buttons, got %d", len(app.agentRespBtns))
	}

	// Clicking "Esc Close" closes the drawer.
	closeBtn := app.agentRespBtns[3]
	app.handleMouse(tcell.NewEventMouse(closeBtn.startX+1, closeBtn.y, tcell.Button1, tcell.ModNone))
	if app.agentRespOpen {
		t.Fatal("expected clicking Close button to close drawer")
	}
	if strings.Contains(frame, "Agent response") {
		t.Fatalf("did not expect redundant 'Agent response' header row in drawer:\n%s", frame)
	}
}

func TestAgentResponseWheelPassthroughAndAnchorTracking(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(110, 28)
	app := New(changeset.Options{
		Mode:  changeset.ModeUnified,
		Theme: "github-dark-default",
	})
	app.screen = sim
	app.width, app.height = 110, 28
	baseBodyH := app.bodyH()
	app.agentRespOpen = true
	app.agentRespBody = strings.Repeat("line\n", 40)
	app.render()

	bx, by, bw, bh := app.agentRespBox[0], app.agentRespBox[1], app.agentRespBox[2], app.agentRespBox[3]
	promptTop := app.height - 1 - app.commitPromptBarHeight()
	if bx != 0 || bw != 110 || by+bh != promptTop {
		t.Fatalf("expected full-width docked drawer directly above prompt bar (top=%d), got box=%v", promptTop, app.agentRespBox)
	}
	if app.bodyH() != baseBodyH-bh {
		t.Fatalf("expected diff bodyH shrunk by drawer height (%d->%d), got %d", baseBodyH, baseBodyH-bh, app.bodyH())
	}
	if !strings.Contains(readSimRow(sim, by, 110), "↕") {
		t.Fatalf("expected '↕' drag handle on docked drawer top border, got %q", readSimRow(sim, by, 110))
	}
	// Wheel inside drawer scrolls drawer body.
	if !app.handleAgentResponseMouse(tcell.NewEventMouse(bx+2, by+3, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("expected wheel inside docked drawer to be consumed")
	}
	if app.agentRespScroll == 0 {
		t.Fatal("expected agentRespScroll to advance on wheel down inside drawer")
	}
	// Wheel above drawer returns false so diff pane scrolls normally.
	if app.handleAgentResponseMouse(tcell.NewEventMouse(bx+2, 2, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("expected wheel above docked drawer to pass through")
	}
	// Dragging top border UP resizes taller, then DOWN shrinks cleanly (never swallowed by drawer!).
	app.handleMouse(tcell.NewEventMouse(bx+20, by, tcell.Button1, tcell.ModNone))
	if !app.draggingAgentDrawer {
		t.Fatal("expected mouse down on top border to start draggingAgentDrawer")
	}
	app.handleMouse(tcell.NewEventMouse(bx+20, by-3, tcell.Button1, tcell.ModNone))
	if app.agentDrawerCustomH != bh+3 {
		t.Fatalf("expected drawer dragged taller to %d, got %d", bh+3, app.agentDrawerCustomH)
	}
	// Dragging downward INTO the drawer interior must still resize (and release inside must stop dragging).
	app.render()
	newBy := app.agentRespBox[1]
	app.handleMouse(tcell.NewEventMouse(bx+20, newBy+2, tcell.Button1, tcell.ModNone))
	if app.agentDrawerCustomH != bh+1 {
		t.Fatalf("expected drawer dragged shorter to %d, got %d", bh+1, app.agentDrawerCustomH)
	}
	app.handleMouse(tcell.NewEventMouse(bx+20, newBy+2, tcell.ButtonNone, tcell.ModNone))
	if app.draggingAgentDrawer {
		t.Fatal("expected mouse release inside drawer to stop draggingAgentDrawer")
	}
	// Single-clicking the collapsed drawer header expands it back.
	app.agentDrawerCollapsed = true
	app.render()
	app.handleMouse(tcell.NewEventMouse(bx+4, app.agentRespBox[1]+1, tcell.Button1, tcell.ModNone))
	if app.agentDrawerCollapsed {
		t.Fatal("expected clicking collapsed drawer header to expand drawer")
	}
	// Streaming auto-follow keeps the bottom visible until the user scrolls up manually.
	app.agentRespLoading = true
	app.agentRespAutoFollow = true
	app.agentRespScroll = 0
	app.agentRespBody = strings.Repeat("stream line\n", 30)
	app.render()
	if want := app.maxAgentRespOverlayScroll(); want == 0 || app.agentRespScroll != want {
		t.Fatalf("expected streaming auto-follow scroll=%d, got %d", want, app.agentRespScroll)
	}
	app.handleAgentResponseMouse(tcell.NewEventMouse(bx+2, by+3, tcell.WheelUp, tcell.ModNone))
	if app.agentRespAutoFollow {
		t.Fatal("expected WheelUp to disable agentRespAutoFollow")
	}
	prevScroll := app.agentRespScroll
	app.agentRespBody += "one more line\n"
	app.render()
	if app.agentRespScroll != prevScroll {
		t.Fatalf("expected manual scroll=%d preserved after WheelUp, got %d", prevScroll, app.agentRespScroll)
	}
	app.agentRespLoading = false
	// Diff scrolling leaves the docked drawer anchored above the prompt bar.
	app.scrollY = 3
	app.render()
	if app.agentRespBox[1]+app.agentRespBox[3] != promptTop {
		t.Fatalf("expected docked drawer pinned above prompt bar after diff scroll, got %v", app.agentRespBox)
	}
}

func TestSingleCtrlCInterruptsRunningAgentResponse(t *testing.T) {
	app := New(changeset.Options{
		Mode:  changeset.ModeUnified,
		Theme: "github-dark-default",
	})
	canceled := false
	app.agentRespOpen = true
	app.agentRespLoading = true
	app.agentRespTitle = "agy (low)"
	app.agentRespGen = 3
	app.agentRespCancel = func() { canceled = true }

	if quit := app.handleKey(t.Context(), tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)); quit {
		t.Fatal("single Ctrl-C while agent response is loading should interrupt, not quit")
	}
	if !canceled || app.agentRespOpen || app.agentRespLoading {
		t.Fatalf("expected request canceled and overlay closed, canceled=%v open=%v loading=%v", canceled, app.agentRespOpen, app.agentRespLoading)
	}
	if app.statusMsg != "interrupted agy (low)" {
		t.Fatalf("expected interrupted status message, got %q", app.statusMsg)
	}
	if app.agentRespGen != 4 {
		t.Fatalf("expected generation bumped 3->4 to drop stale events, got %d", app.agentRespGen)
	}
}

func TestInlineAgentExplanationInsertsBetweenSourceLines(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(110, 32)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		Theme:       "github-dark-default",
		LineNumbers: true,
		HunkHeaders: true,
	})
	app.screen = sim
	app.width, app.height = 110, 32
	patch := []byte(`diff --git a/demo.go b/demo.go
--- a/demo.go
+++ b/demo.go
@@ -1,4 +1,5 @@
 line1 := "first"
-line2 := "old"
+line2 := "new"
+line3 := "explained"
 line4 := "after"
 line5 := "tail"
`)
	e := changeset.FileEntry{Index: 0, Path: "demo.go", Status: changeset.StatusModified, Added: 2, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	baseRows := app.layout.totalRows

	// Anchor inline right below new line 3 (line3 := "explained").
	app.agentRespOpen = true
	app.agentRespAnchored = true
	app.agentRespAnchor = inlineAgentAnchor{filePath: "demo.go", side: "new", lineNum: 3}
	app.agentRespTitle = "agy (low)"
	app.agentRespBody = "Explains why `line3` matters.\nSecond detail line."
	app.render()

	if app.layout.totalRows != baseRows+4 {
		t.Fatalf("expected layout totalRows=%d (+4 for inline card), got %d", baseRows+4, app.layout.totalRows)
	}
	frame := readSimScreen(sim, 110, 32)
	rows := strings.Split(frame, "\n")
	findRow := func(needle string) int {
		for i, r := range rows {
			if strings.Contains(r, needle) {
				return i
			}
		}
		return -1
	}
	explainedY := findRow(`line3 := "explained"`)
	cardTopY := findRow("agy (low)")
	cardBodyY := findRow("Explains why line3 matters.")
	cardCloseY := findRow("Close")
	afterY := findRow(`line4 := "after"`)
	if explainedY < 0 || cardTopY < 0 || cardBodyY < 0 || cardCloseY < 0 || afterY < 0 {
		t.Fatalf("missing expected rows (explained=%d top=%d body=%d close=%d after=%d):\n%s",
			explainedY, cardTopY, cardBodyY, cardCloseY, afterY, frame)
	}
	if explainedY >= cardTopY || cardTopY >= cardBodyY || cardBodyY >= cardCloseY || cardCloseY >= afterY {
		t.Fatalf("expected strict vertical inline order explained < top < body < close < after, got %d < %d < %d < %d < %d\n%s",
			explainedY, cardTopY, cardBodyY, cardCloseY, afterY, frame)
	}

	// Normal diff scrolling moves the card along with the source code (wheel never swallowed).
	if app.handleAgentResponseMouse(tcell.NewEventMouse(cardBodyY, cardBodyY, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("expected mouse wheel over inline explanation to pass through to diff scroll")
	}
	// Shrink viewport so stream overflows and scrollY=2 is not clamped to 0.
	sim.SetSize(110, 15)
	app.width, app.height = 110, 15
	app.scrollY = 0
	app.render()
	findRowIn := func(frame, needle string) int {
		for i, r := range strings.Split(frame, "\n") {
			if strings.Contains(r, needle) {
				return i
			}
		}
		return -1
	}
	prevY := findRowIn(readSimScreen(sim, 110, 15), "Explains why line3 matters.")
	if prevY < 0 {
		t.Fatalf("expected inline body visible at scrollY=0 before scroll check:\n%s", readSimScreen(sim, 110, 15))
	}
	app.scrollY = 2
	app.render()
	newBodyY := findRowIn(readSimScreen(sim, 110, 15), "Explains why line3 matters.")
	if newBodyY != prevY-2 {
		t.Fatalf("expected inline body row to shift %d->%d on scrollY=2, got %d", prevY, prevY-2, newBodyY)
	}
	sim.SetSize(110, 32)
	app.width, app.height = 110, 32

	// Toggling to split mode keeps the inline card anchored directly below new line 3.
	app.opts.Mode = changeset.ModeSplit
	app.scrollY = 0
	app.render()
	splitFrame := readSimScreen(sim, 110, 32)
	if !strings.Contains(splitFrame, "Explains why line3 matters.") || !strings.Contains(splitFrame, `line4 := "after"`) {
		t.Fatalf("expected inline card and subsequent source line intact in split mode:\n%s", splitFrame)
	}

	// Clicking Close collapses the inline card and restores exact base row count.
	closeFound := false
	for _, btn := range app.agentRespBtns {
		if btn.key == 'q' {
			app.handleMouse(tcell.NewEventMouse(btn.startX, btn.y, tcell.Button1, tcell.ModNone))
			closeFound = true
			break
		}
	}
	if !closeFound || app.agentRespOpen || app.agentRespAnchored {
		t.Fatalf("expected inline Close button to close card (found=%v open=%v anchored=%v)", closeFound, app.agentRespOpen, app.agentRespAnchored)
	}
	// Restore unified mode and verify exact original row count.
	app.opts.Mode = changeset.ModeUnified
	app.layout.rebuild(app.slots, app.currentSplit(), app.opts.HunkHeaders)
	if app.layout.totalRows != baseRows {
		t.Fatalf("expected layout totalRows restored to %d after close, got %d", baseRows, app.layout.totalRows)
	}
}

func TestInlineAgentFileHeaderAnchorAndCollapse(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(100, 26)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		Theme:       "github-dark-default",
		LineNumbers: true,
		HunkHeaders: true,
	})
	app.screen = sim
	app.width, app.height = 100, 26
	patch := []byte(`diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,2 +1,2 @@
-old
+new
 line2
`)
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	app.agentRespOpen = true
	app.agentRespAnchored = true
	app.agentRespAnchor = inlineAgentAnchor{filePath: "a.go", isFileHeader: true}
	app.agentRespTitle = "agy (low)"
	app.agentRespBody = "File summary line."
	app.render()

	frame := readSimScreen(sim, 100, 26)
	rows := strings.Split(frame, "\n")
	hdrY, bodyY, hunkY := -1, -1, -1
	for i, r := range rows {
		if hdrY < 0 && strings.Contains(r, "a.go") {
			hdrY = i
		}
		if bodyY < 0 && strings.Contains(r, "File summary line.") {
			bodyY = i
		}
		if hunkY < 0 && strings.Contains(r, "@@ -1,2 +1,2 @@") {
			hunkY = i
		}
	}
	if hdrY < 0 || hdrY >= bodyY || bodyY >= hunkY {
		t.Fatalf("expected file-header inline card between header (%d) and hunk (%d), got body=%d:\n%s", hdrY, hunkY, bodyY, frame)
	}

	// Collapsing the file hides the inline card along with the file body.
	app.slots[0].collapsed = true
	app.layout.updateFile(app.slots, 0, app.currentSplit(), app.opts.HunkHeaders)
	app.render()
	collapsedFrame := readSimScreen(sim, 100, 26)
	if strings.Contains(collapsedFrame, "File summary line.") {
		t.Fatalf("expected inline card hidden when file collapsed:\n%s", collapsedFrame)
	}
}

func TestExtractAgentTitleAndAccentHeadings(t *testing.T) {
	title, rest := extractAgentTitle("Title: CUDA port of V centroid kernel\n\n### What changed\nAdded wrapper.")
	if title != "CUDA port of V centroid kernel" || !strings.HasPrefix(rest, "### What changed") {
		t.Fatalf("unexpected Title: extraction: title=%q rest=%q", title, rest)
	}
	title2, rest2 := extractAgentTitle("# Fix retry backoff\n\nDetails here.")
	if title2 != "Fix retry backoff" || rest2 != "Details here." {
		t.Fatalf("unexpected # extraction: title=%q rest=%q", title2, rest2)
	}
	// Generic section heading is NOT consumed as a card title.
	if t3, _ := extractAgentTitle("# What changed\n\nDetails."); t3 != "" {
		t.Fatalf("did not expect generic heading consumed as title, got %q", t3)
	}

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 16)

	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.screen = sim
	app.width, app.height = 100, 16
	app.agentRespTitle = "agy (low)"
	app.agentRespExtractedTitle = title
	app.agentRespBody = rest
	app.agentRespOpen = true
	app.agentRespAnchored = true
	app.agentRespAnchor = inlineAgentAnchor{filePath: "a.go", isFileHeader: true}

	lines := app.renderAgentMarkdownLines("### What changed\n**Why it matters**\nBody text.", 80)
	if len(lines) < 3 {
		t.Fatalf("expected 3 styled lines, got %d", len(lines))
	}
	if len(lines[0].spans) == 0 || lines[0].spans[0].FG != app.theme.HeaderFG {
		t.Fatalf("expected heading 'What changed' colored HeaderFG %v, got %+v", app.theme.HeaderFG, lines[0].spans)
	}
	if len(lines[1].spans) == 0 || lines[1].spans[0].FG != app.theme.HeaderFG {
		t.Fatalf("expected standalone bold 'Why it matters' colored HeaderFG %v, got %+v", app.theme.HeaderFG, lines[1].spans)
	}

	// Long wrapped bullets preserve inline code spans, apply hanging indent, and use semantic lead-in colors.
	pal := paletteFromTheme(app.theme)
	bulletBody := "- **What changed:** Added `verifySpecBatchOpts` inside `gpu_speculate_cuda.go` to upload `d.dQSAPosSlots` asynchronously with `UploadAsync`.\n" +
		"- Subtle risk (async copy): stack frame may become invalid before transfer finishes."
	wlines := app.renderAgentMarkdownLines(bulletBody, 55)
	if len(wlines) < 4 {
		t.Fatalf("expected wrapped bullet lines (>=4), got %d: %+v", len(wlines), wlines)
	}
	if !strings.HasPrefix(wlines[1].text, "  ") {
		t.Fatalf("expected hanging 2-space indent on wrapped bullet continuation, got %q", wlines[1].text)
	}
	foundLeadNeutral := false
	foundEarlyCode := false
	foundLateCode := false
	foundRiskWarn := false
	for li, wl := range wlines {
		for _, sp := range wl.spans {
			if sp.Start < 0 || sp.End > len(wl.text) || sp.Start >= sp.End {
				t.Fatalf("wrapped span out of bounds on line %d %q: %+v", li, wl.text, sp)
			}
			tok := wl.text[sp.Start:sp.End]
			if li == 0 && strings.Contains(tok, "What changed:") && sp.FG == app.theme.HeaderFG && sp.Bold {
				foundLeadNeutral = true
			}
			if tok == "verifySpecBatchOpts" && sp.FG == pal.Type {
				foundEarlyCode = true
			}
			if li >= 1 && tok == "UploadAsync" && sp.FG == pal.Type {
				foundLateCode = true
			}
			if strings.Contains(tok, "Subtle risk (async copy):") && sp.FG == app.theme.WarnFG && sp.Bold {
				foundRiskWarn = true
			}
		}
	}
	if !foundLeadNeutral || !foundEarlyCode || !foundLateCode || !foundRiskWarn {
		t.Fatalf("expected wrapped spans preserved (lead=%v earlyCode=%v lateCode=%v riskWarn=%v), got:\n%+v",
			foundLeadNeutral, foundEarlyCode, foundLateCode, foundRiskWarn, wlines)
	}

	app.drawInlineAgentRow(0, 0, 100, "", 0)
	hdr := readSimScreen(sim, 100, 1)
	if !strings.Contains(hdr, "CUDA port of V centroid kernel") {
		t.Fatalf("expected extracted title in inline card header, got %q", hdr)
	}
	if strings.Contains(hdr, "agy (low)") {
		t.Fatalf("did not expect redundant model metadata in inline card header, got %q", hdr)
	}

	// While loading (e.g. Dig deeper), keep the extracted title visible with spinner/elapsed and drop model metadata.
	app.agentRespLoading = true
	app.agentRespStartedAt = time.Now().Add(-2400 * time.Millisecond)
	app.agentRespSpinnerFrame = 1
	app.drawInlineAgentRow(0, 0, 100, "", 0)
	loadingHdr := readSimScreen(sim, 100, 1)
	if !strings.Contains(loadingHdr, "CUDA port of V centroid kernel") || !strings.Contains(loadingHdr, "⠙") || !strings.Contains(loadingHdr, "s") {
		t.Fatalf("expected extracted title, spinner, and elapsed timer in loading header, got %q", loadingHdr)
	}
	if strings.Contains(loadingHdr, "agy (low)") {
		t.Fatalf("did not expect model metadata in loading header, got %q", loadingHdr)
	}
	// Initial loading with no title yet shows spinner + "Working…" without model metadata.
	app.agentRespExtractedTitle = ""
	app.drawInlineAgentRow(0, 0, 100, "", 0)
	noTitleLoadingHdr := readSimScreen(sim, 100, 1)
	if !strings.Contains(noTitleLoadingHdr, "Working…") || strings.Contains(noTitleLoadingHdr, "agy (low)") {
		t.Fatalf("expected 'Working…' without model metadata when loading without title, got %q", noTitleLoadingHdr)
	}
	app.agentRespLoading = false
	app.agentRespStartedAt = time.Time{}
	app.agentRespExtractedTitle = title
}

func TestNewCommitArrivalKeepsActiveCommitAndInlineCardAnchored(t *testing.T) {
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.showCommitsSidebar = true
	app.commits = []git.CommitMeta{
		{Hash: "bbbb", Short: "bbbb", Subject: "Active commit B"},
		{Hash: "aaaa", Short: "aaaa", Subject: "Older commit A"},
	}
	app.commitsCursor = 0
	app.commitHash = "bbbb"
	app.scrollY = 42
	app.slots = []fileSlot{{entry: changeset.FileEntry{Index: 0, Path: "ops.go", Status: changeset.StatusModified}}}
	app.pathIndex["ops.go"] = 0
	app.agentRespOpen = true
	app.agentRespAnchored = true
	app.agentRespAnchor = inlineAgentAnchor{filePath: "ops.go", side: "new", lineNum: 2411, commitHash: "bbbb"}
	app.slots[0].inlineBlock = inlineAgentBlock{active: true, hunkIdx: 1, lineIdx: 10, height: 8}

	// Simulate a brand-new commit "cccc" arriving at index 0 with empty anchorHash.
	app.handleCommitsLoaded(&commitsLoadedEvent{
		commits: []git.CommitMeta{
			{Hash: "cccc", Short: "cccc", Subject: "New incoming commit C"},
			{Hash: "bbbb", Short: "bbbb", Subject: "Active commit B"},
			{Hash: "aaaa", Short: "aaaa", Subject: "Older commit A"},
		},
	})
	if app.commitsCursor != 1 {
		t.Fatalf("expected commitsCursor to follow active commit 'bbbb' to index 1, got %d", app.commitsCursor)
	}
	if app.commitHash != "bbbb" || app.scrollY != 42 {
		t.Fatalf("expected active commit and scrollY preserved, got hash=%q scrollY=%d", app.commitHash, app.scrollY)
	}
	// While slot diff is unloaded, syncInlineAgentLayout must not jump the card to hunkIdx=-1.
	app.syncInlineAgentLayout(90)
	if app.slots[0].inlineBlock.hunkIdx != 1 || app.slots[0].inlineBlock.lineIdx != 10 {
		t.Fatalf("expected inline card anchor preserved while unloaded, got %+v", app.slots[0].inlineBlock)
	}
}

func TestPersistedAgentCardsAlwaysShowAndCollapse(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	repo := t.TempDir()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(110, 26)

	app := New(changeset.Options{RepoDir: repo, Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.screen = sim
	app.width, app.height = 110, 26
	app.commitHash = "abc123"
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 2}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,4 @@\n line1\n+line2\n+line3\n line4\n"), e))

	id1 := app.upsertPersistedAgentCard(inlineAgentAnchor{filePath: "a.go", side: "new", lineNum: 2, commitHash: "abc123"}, "agy (low)", "First card", "Body one.")
	id2 := app.upsertPersistedAgentCard(inlineAgentAnchor{filePath: "a.go", side: "new", lineNum: 3, commitHash: "abc123"}, "agy (low)", "Second card", "Body two.")

	// Fresh App instance loads both persisted cards automatically and displays both.
	app2 := New(changeset.Options{RepoDir: repo, Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app2.screen = sim
	app2.width, app2.height = 110, 26
	app2.commitHash = "abc123"
	app2.applyEntries([]changeset.FileEntry{e})
	app2.onPatchLoaded(0, diff.ParseSingleFile([]byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,4 @@\n line1\n+line2\n+line3\n line4\n"), e))
	app2.loadPersistedAgentCards()
	app2.render()

	frame := readSimScreen(sim, 110, 26)
	for _, want := range []string{"First card", "Body one.", "Second card", "Body two."} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected %q in rendered persisted cards:\n%s", want, frame)
		}
	}

	// Collapse first card -> body hides, 1-row pill remains, state persisted to disk.
	app2.togglePersistedAgentCard(id1)
	app2.render()
	collapsed := readSimScreen(sim, 110, 26)
	if strings.Contains(collapsed, "Body one.") || !strings.Contains(collapsed, "▎ ▸ First card") || strings.Contains(collapsed, "▸ ✦") || !strings.Contains(collapsed, "Body two.") {
		t.Fatalf("expected first card collapsed to clean flat pill and second expanded:\n%s", collapsed)
	}
	for _, row := range strings.Split(collapsed, "\n") {
		if strings.Contains(row, "First card") && (strings.Contains(row, "╭") || strings.Contains(row, "╮") || strings.Contains(row, "agy (low)")) {
			t.Fatalf("expected collapsed card row without dangling top box corners or redundant model metadata, got %q", row)
		}
	}
	if !app2.persistedCardByID(id1).Collapsed {
		t.Fatal("expected first card Collapsed=true")
	}

	// Switching commits hides commit abc123's cards; switching back shows them again.
	app2.commitHash = "other"
	app2.render()
	otherFrame := readSimScreen(sim, 110, 26)
	if strings.Contains(otherFrame, "Second card") {
		t.Fatalf("did not expect abc123 card on different commit:\n%s", otherFrame)
	}
	app2.commitHash = "abc123"
	app2.render()
	if !strings.Contains(readSimScreen(sim, 110, 26), "Second card") {
		t.Fatal("expected persisted card restored when switching back to abc123")
	}

	// Deleting second card removes it permanently from memory and disk.
	app2.deletePersistedAgentCard(id2)
	app2.render()
	if strings.Contains(readSimScreen(sim, 110, 26), "Second card") {
		t.Fatal("expected deleted card gone from view")
	}
	app3 := New(changeset.Options{RepoDir: repo})
	app3.loadPersistedAgentCards()
	if len(app3.persistedAgentCards) != 1 || app3.persistedAgentCards[0].ID != id1 || !app3.persistedAgentCards[0].Collapsed {
		t.Fatalf("expected only collapsed card %s persisted on disk, got %+v", id1, app3.persistedAgentCards)
	}
}

func TestInlineCardReviewBugFixes(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	repo := t.TempDir()

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(110, 32)

	app := New(changeset.Options{RepoDir: repo, Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.screen = sim
	app.width, app.height = 110, 32
	app.commitHash = "deadbeef"
	e := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified, Added: 4}
	app.applyEntries([]changeset.FileEntry{e})
	patch := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,5 @@\n line1\n+line2\n+line3\n+line4\n+line5\n"
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patch), e))

	// Bug 1: Insert card for line 4 BEFORE card for line 2.
	app.upsertPersistedAgentCard(inlineAgentAnchor{filePath: "a.go", side: "new", lineNum: 4, commitHash: "deadbeef"}, "agy (low)", "Later card", "Later body.")
	idEarly := app.upsertPersistedAgentCard(inlineAgentAnchor{filePath: "a.go", side: "new", lineNum: 2, commitHash: "deadbeef"}, "agy (low)", "Early card", "Early body.")
	app.render()

	blocks := app.slots[0].inlineBlocks
	if len(blocks) != 2 {
		t.Fatalf("expected 2 inline blocks, got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].lineIdx >= blocks[1].lineIdx {
		t.Fatalf("expected inlineBlocks sorted ascending by lineIdx, got %+v", blocks)
	}
	frame := readSimScreen(sim, 110, 32)
	posOf := func(s string) int {
		idx := strings.Index(frame, s)
		if idx < 0 {
			t.Fatalf("missing %q in frame:\n%s", s, frame)
		}
		return idx
	}
	pL2, pEarly, pL3, pL4, pLater, pL5 := posOf("line2"), posOf("Early body."), posOf("line3"), posOf("line4"), posOf("Later body."), posOf("line5")
	if pL2 >= pEarly || pEarly >= pL3 || pL3 >= pL4 || pL4 >= pLater || pLater >= pL5 {
		t.Fatalf("out-of-order cards misaligned diff stream: %d %d %d %d %d %d\n%s", pL2, pEarly, pL3, pL4, pLater, pL5, frame)
	}

	// Bug 2: Live-updating a persisted card's anchor (Deeper) must not duplicate the card.
	earlyCard := app.persistedCardByID(idEarly)
	app.agentRespOpen = true
	app.agentRespAnchored = true
	app.agentRespLoading = true
	app.agentRespAnchor = earlyCard.anchor()
	app.agentRespTitle = earlyCard.Meta
	app.agentRespBody = earlyCard.Body
	app.syncInlineAgentLayout(100)
	if len(app.slots[0].inlineBlocks) != 2 {
		t.Fatalf("expected 2 blocks (1 live replacing early + 1 later), got %d: %+v", len(app.slots[0].inlineBlocks), app.slots[0].inlineBlocks)
	}
	if app.slots[0].inlineBlocks[0].cardID != liveAgentCardID {
		t.Fatalf("expected live card to replace persisted card at same anchor, got %+v", app.slots[0].inlineBlocks)
	}
	app.agentRespOpen = false
	app.agentRespLoading = false

	// Bug 3: Deeper on a persisted card after restart initializes agentRespCtx instead of no-oping.
	app.agentRespCtx = agentRespContext{}
	app.handleAgentCardButton(agentRespBtnHit{cardID: idEarly, action: "deeper", key: 'd'})
	if app.agentRespCtx.target.Provider == "" || !strings.Contains(app.agentRespCtx.payload, "a.go:2") {
		t.Fatalf("expected deeper on restarted persisted card to populate context, got %+v", app.agentRespCtx)
	}

	// Bug 4: Bold-wrapped **Title: ...** extracts cleanly.
	if title, rest := extractAgentTitle("**Title: Fix retry loop**\n\nBody text."); title != "Fix retry loop" || rest != "Body text." {
		t.Fatalf("expected bold-wrapped Title extracted, got title=%q rest=%q", title, rest)
	}

	// Bug 4b: Heading recolor stays aligned even after a fenced code block containing '# comment'.
	mdLines := app.renderAgentMarkdownLines("```bash\n# shell comment\n```\n### Real heading\n", 80)
	var foundHeading bool
	for _, ml := range mdLines {
		if strings.Contains(ml.text, "Real heading") {
			foundHeading = true
			if len(ml.spans) == 0 || ml.spans[0].FG != app.theme.HeaderFG {
				t.Fatalf("expected 'Real heading' styled HeaderFG after fenced block, got %+v", ml.spans)
			}
		}
		if strings.Contains(ml.text, "# shell comment") && len(ml.spans) > 0 && ml.spans[0].FG == app.theme.HeaderFG {
			t.Fatalf("did not expect fenced '# shell comment' recolored as heading HeaderFG: %+v", ml.spans)
		}
	}
	if !foundHeading {
		t.Fatalf("missing 'Real heading' in rendered lines: %+v", mdLines)
	}
}
