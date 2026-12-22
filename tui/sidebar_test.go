package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestBuildFlatGroupedSidebarRows(t *testing.T) {
	slots := []fileSlot{
		{entry: changeset.FileEntry{Path: "src/a.go"}},
		{entry: changeset.FileEntry{Path: "README.md"}},
		{entry: changeset.FileEntry{Path: "go.mod"}},
		{entry: changeset.FileEntry{Path: "test/b.go"}},
		{entry: changeset.FileEntry{Path: "LICENSE"}},
	}
	filtered := []int{0, 1, 2, 3, 4}
	rows := buildSidebarRows(slots, filtered, resolveSidebarTreeMode(32), nil)
	var got []string
	for _, r := range rows {
		got = append(got, r.label)
	}
	want := []string{"src/", "a.go", "./", "README.md", "go.mod", "test/", "b.go", "./", "LICENSE"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("flat grouped labels = %v, want %v", got, want)
	}
}

func TestBuildTreeSidebarRowsAndCollapse(t *testing.T) {
	slots := []fileSlot{
		{entry: changeset.FileEntry{Path: "src/ui/a.go"}},
		{entry: changeset.FileEntry{Path: "src/ui/b.go"}},
		{entry: changeset.FileEntry{Path: "README.md"}},
		{entry: changeset.FileEntry{Path: "src/core/c.go"}},
		{entry: changeset.FileEntry{Path: "src/e.go"}},
	}
	filtered := []int{0, 1, 2, 3, 4}
	if !resolveSidebarTreeMode(33) {
		t.Fatal("expected width 33 (32 text cols) to select tree mode")
	}
	rows := buildSidebarRows(slots, filtered, true, nil)
	var got []string
	for _, r := range rows {
		got = append(got, strings.Repeat("  ", r.depth)+r.label)
	}
	want := []string{
		"src/",
		"  ui/",
		"    a.go",
		"    b.go",
		"README.md",
		"src/",
		"  core/",
		"    c.go",
		"  e.go",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tree labels = %v, want %v", got, want)
	}

	// Collapsing src/ui hides a.go and b.go and keeps fileCount == 2.
	colRows := buildSidebarRows(slots, filtered, true, map[string]bool{"src/ui": true})
	var colGot []string
	for _, r := range colRows {
		colGot = append(colGot, r.label)
		if r.dirPath == "src/ui" && (r.fileCount != 2 || !r.collapsed) {
			t.Fatalf("expected src/ui collapsed with fileCount=2, got %+v", r)
		}
	}
	for _, lbl := range colGot {
		if lbl == "a.go" || lbl == "b.go" {
			t.Fatalf("expected collapsed src/ui to hide %q, got %v", lbl, colGot)
		}
	}
}

func TestSidebarRenderClickCollapseAutoExpandAndNoteCount(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeSplit,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
		Label:       "demo",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(160, 24)
	app.screen = sim
	app.width, app.height = 160, 24

	entries := []changeset.FileEntry{
		{Index: 0, Path: "src/ui/alpha.go", Status: changeset.StatusModified, Added: 2, Deleted: 1},
		{Index: 1, Path: "src/ui/beta.go", Status: changeset.StatusModified, Added: 1, Deleted: 0},
		{Index: 2, Path: "README.md", Status: changeset.StatusModified, Added: 1, Deleted: 0},
	}
	app.applyEntries(entries)
	app.notes = []changeset.Note{
		{FilePath: "src/ui/alpha.go", Summary: "note 1"},
		{FilePath: "src/ui/alpha.go", Summary: "note 2"},
	}

	app.render()
	text := readSimScreen(sim, 160, 24)
	if !strings.Contains(text, "⌄ src/") || !strings.Contains(text, "⌄ ui/") || !strings.Contains(text, "2 +2 -1") {
		t.Fatalf("expected tree headers and note count '2 +2 -1', got:\n%s", text)
	}

	// Click "⌄ src/" row (row y=topBodyY in screen coords).
	app.handleMouse(tcell.NewEventMouse(4, topBodyY, tcell.Button1, tcell.ModNone))
	app.render()
	collapsedText := readSimScreen(sim, 160, 24)
	if !strings.Contains(collapsedText, "› src/") || !strings.Contains(collapsedText, "2 files") {
		t.Fatalf("expected collapsed src/ with '2 files', got:\n%s", collapsedText)
	}

	// Navigating to README.md then back to src/ui/alpha.go auto-expands src/.
	app.jumpFile(2)
	app.jumpFile(-2)
	app.render()
	reopened := readSimScreen(sim, 160, 24)
	if !strings.Contains(reopened, "⌄ src/") || !strings.Contains(reopened, "alpha.go") {
		t.Fatalf("expected jumpFile to auto-expand src/, got:\n%s", reopened)
	}
}

func TestClickingBottomFilesInDiffModeSidebarSelectsAndScrollsToThem(t *testing.T) {
	app := New(changeset.Options{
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
	sim.SetSize(140, 42)
	app.screen = sim
	app.width, app.height = 140, 42

	// Reproduce layout: a large file followed by short wrapper.c and wrapper.h
	// whose combined height is smaller than the diff viewport height.
	entries := []changeset.FileEntry{
		{Index: 0, Path: "packages/core/compute/backend/kv_cache_linux_test.go", Status: changeset.StatusModified, Added: 60},
		{Index: 1, Path: "packages/core/compute/backend/wrapper.c", Status: changeset.StatusModified, Added: 8},
		{Index: 2, Path: "packages/core/compute/backend/wrapper.h", Status: changeset.StatusModified, Added: 4},
	}
	app.applyEntries(entries)

	buildAddedPatch := func(path string, n int) []byte {
		var b strings.Builder
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n context\n", path, path, path, path, n+1)
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "+line_%d\n", i)
		}
		return []byte(b.String())
	}
	app.onPatchLoaded(0, diff.ParseSingleFile(buildAddedPatch(entries[0].Path, 60), entries[0]))
	app.onPatchLoaded(1, diff.ParseSingleFile(buildAddedPatch(entries[1].Path, 8), entries[1]))
	app.onPatchLoaded(2, diff.ParseSingleFile(buildAddedPatch(entries[2].Path, 4), entries[2]))
	app.render()

	findSidebarRowY := func(label string) int {
		rows := app.sidebarRows(app.sidebarWidth())
		for i, r := range rows {
			if r.label == label {
				return topBodyY + (i - app.sidebarScroll)
			}
		}
		t.Fatalf("sidebar row %q not found in %+v", label, rows)
		return -1
	}

	// 1) Click wrapper.c in the left file bar (Button1 press + ButtonNone release).
	wcY := findSidebarRowY("wrapper.c")
	app.handleMouse(tcell.NewEventMouse(12, wcY, tcell.Button1, tcell.ModNone))
	app.render()
	app.handleMouse(tcell.NewEventMouse(12, wcY, tcell.ButtonNone, tcell.ModNone))
	app.render()

	if got := app.activeFileIdx(); got != 1 {
		t.Fatalf("expected clicking wrapper.c in file bar to make wrapper.c active (idx=1), got idx=%d (scrollY=%d offset=%d)",
			got, app.scrollY, app.layout.offsets[1])
	}
	_, _, diffX, diffW := app.sidebarBounds(140)
	topDiffRow := readSimRow(sim, app.diffTopY(), 140)[diffX : diffX+diffW]
	if !strings.Contains(topDiffRow, "wrapper.c") {
		t.Fatalf("expected wrapper.c header at top of diff pane after clicking wrapper.c, got %q", topDiffRow)
	}
	if ch, _, _, _ := sim.GetContent(0, wcY); ch != '▎' {
		t.Fatalf("expected active '▎' indicator on wrapper.c row in file bar after mouse release, got %q", string(ch))
	}

	// 2) Click wrapper.h in the left file bar (Button1 press + ButtonNone release).
	whY := findSidebarRowY("wrapper.h")
	app.handleMouse(tcell.NewEventMouse(12, whY, tcell.Button1, tcell.ModNone))
	app.render()
	app.handleMouse(tcell.NewEventMouse(12, whY, tcell.ButtonNone, tcell.ModNone))
	app.render()

	if got := app.activeFileIdx(); got != 2 {
		t.Fatalf("expected clicking wrapper.h in file bar to make wrapper.h active (idx=2), got idx=%d (scrollY=%d offset=%d)",
			got, app.scrollY, app.layout.offsets[2])
	}
	topDiffRowH := readSimRow(sim, app.diffTopY(), 140)[diffX : diffX+diffW]
	if !strings.Contains(topDiffRowH, "wrapper.h") {
		t.Fatalf("expected wrapper.h header at top of diff pane after clicking wrapper.h, got %q", topDiffRowH)
	}
	if ch, _, _, _ := sim.GetContent(0, whY); ch != '▎' {
		t.Fatalf("expected active '▎' indicator on wrapper.h row in file bar after mouse release, got %q", string(ch))
	}
}

func TestSidebarBorderDragResizeAndCursor(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Source:      changeset.SourceWorkingTree,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.showCommitsSidebar = true
	app.render()

	_, borderX, _, _ := app.sidebarBounds(130)
	if borderX <= 0 {
		t.Fatalf("expected visible sidebar border, got %d", borderX)
	}

	// Hovering border reports ew-resize cursor shape.
	if got := app.cursorShapeAt(borderX, topBodyY+2, tcell.ButtonNone); got != mouseCursorEWResize {
		t.Fatalf("expected cursor %q on sidebar border, got %q", mouseCursorEWResize, got)
	}

	// Border displays a centered ↔ grip glyph.
	hasGrip := false
	for y := topBodyY; y < 28-1-app.commitPromptBarHeight(); y++ {
		if ch, _, _, _ := sim.GetContent(borderX, y); ch == '↔' {
			hasGrip = true
			break
		}
	}
	if !hasGrip {
		t.Fatalf("expected '↔' resize grip on vertical sidebar border at x=%d", borderX)
	}

	// Drag right to widen to 46 columns.
	app.handleMouse(tcell.NewEventMouse(borderX, topBodyY+4, tcell.Button1, tcell.ModNone))
	if !app.draggingSidebar {
		t.Fatalf("expected mouse down on border to start draggingSidebar")
	}
	app.handleMouse(tcell.NewEventMouse(46, topBodyY+4, tcell.Button1, tcell.ModNone))
	if got := app.cursorShapeAt(0, 0, tcell.Button1); got != mouseCursorEWResize {
		t.Fatalf("expected ew-resize cursor locked during drag, got %q", got)
	}
	app.handleMouse(tcell.NewEventMouse(46, topBodyY+4, tcell.ButtonNone, tcell.ModNone))
	if app.draggingSidebar {
		t.Fatalf("expected mouse release to stop draggingSidebar")
	}
	if app.sidebarWidth() != 46 {
		t.Fatalf("expected sidebarWidth=46 after drag, got %d", app.sidebarWidth())
	}

	// Drag far left (past minW/2) collapses cleanly to the 1-column ↔ rail at x=0.
	app.handleMouse(tcell.NewEventMouse(46, topBodyY+4, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(5, topBodyY+4, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(5, topBodyY+4, tcell.ButtonNone, tcell.ModNone))
	if !app.sidebarCollapsed || app.sidebarWidth() != 0 {
		t.Fatalf("expected sidebar collapsed when dragged to x=5, got collapsed=%v width=%d", app.sidebarCollapsed, app.sidebarWidth())
	}
	if _, bx, diffX, _ := app.sidebarBounds(130); bx != 0 || diffX != 1 {
		t.Fatalf("expected collapsed sidebar rail at x=0 and diffX=1, got bx=%d diffX=%d", bx, diffX)
	}
}
