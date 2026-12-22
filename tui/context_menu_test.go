package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestRightClickContextMenuOpenNavigateAndDismiss(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(120, 30)
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
	})
	app.screen = sim
	app.width, app.height = 120, 30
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

	// Right-click on the file header bar opens the file-bar context menu.
	if len(app.fileBarHits) == 0 {
		t.Fatal("expected fileBarHits populated")
	}
	fb := app.fileBarHits[0]
	app.handleMouse(tcell.NewEventMouse(fb.startX+2, fb.y, tcell.Button2, tcell.ModNone))
	if !app.ctxMenuOpen {
		t.Fatal("expected right-click to open context menu")
	}
	app.render()
	frame := readSimScreen(sim, 120, 30)
	if !strings.Contains(frame, "Copy path") || !strings.Contains(frame, "Collapse file") {
		t.Fatalf("expected file context menu items rendered, got:\n%s", frame)
	}

	// Down arrow moves to "Collapse file" and Enter collapses the file.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.ctxMenuOpen {
		t.Fatal("expected context menu closed after Enter")
	}
	if !app.slots[0].collapsed {
		t.Fatal("expected Enter on 'Collapse file' to collapse slot 0")
	}

	// Right-click diff pane opens diff context menu; Escape dismisses it.
	app.handleMouse(tcell.NewEventMouse(20, 12, tcell.Button3, tcell.ModNone))
	if !app.ctxMenuOpen {
		t.Fatal("expected Button3 right-click to open diff context menu")
	}
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.ctxMenuOpen {
		t.Fatal("expected Escape to close context menu")
	}
}
