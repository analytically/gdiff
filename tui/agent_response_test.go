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
	app.agentRespOpen = true
	app.agentRespBody = strings.Repeat("line\n", 40)
	app.agentRespAnchorY = 10
	app.agentRespLastScrollY = 0
	app.render()

	bx, by, _, _ := app.agentRespBox[0], app.agentRespBox[1], app.agentRespBox[2], app.agentRespBox[3]
	// Wheel inside card scrolls card body.
	if !app.handleAgentResponseMouse(tcell.NewEventMouse(bx+2, by+4, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("expected wheel inside inline card to be consumed")
	}
	if app.agentRespScroll == 0 {
		t.Fatal("expected agentRespScroll to advance on wheel down inside card")
	}
	// Wheel outside card returns false so diff pane scrolls normally.
	if app.handleAgentResponseMouse(tcell.NewEventMouse(0, 0, tcell.WheelDown, tcell.ModNone)) {
		t.Fatal("expected wheel outside inline card to pass through")
	}
	// Anchor shifts smoothly with diff scroll.
	app.scrollY = 3
	app.render()
	if app.agentRespAnchorY != 7 {
		t.Fatalf("expected agentRespAnchorY shifted 10->7 after scrollY=+3, got %d", app.agentRespAnchorY)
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
