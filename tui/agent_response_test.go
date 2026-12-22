package tui

import (
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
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
	for _, want := range []string{"d Deeper", "a Add to source", "y Copy", "Esc Close"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected action button %q in overlay:\n%s", want, frame)
		}
	}
	if len(app.agentRespBtns) != 4 {
		t.Fatalf("expected 4 clickable action buttons, got %d", len(app.agentRespBtns))
	}

	// Clicking "Esc Close" closes the overlay.
	closeBtn := app.agentRespBtns[3]
	app.handleMouse(tcell.NewEventMouse(closeBtn.startX+1, closeBtn.y, tcell.Button1, tcell.ModNone))
	if app.agentRespOpen {
		t.Fatal("expected clicking Close button to close overlay")
	}
}
