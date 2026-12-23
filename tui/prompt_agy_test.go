package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/gdamore/tcell/v2"
)

func typeString(app *App, s string) {
	ctx := app.runCtx
	for _, r := range s {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

func TestPromptSlashCommandsAndStickyOptions(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 26)
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default", ShowSidebar: true})
	app.screen = sim
	app.runCtx = t.Context()
	app.width, app.height = 120, 26
	ctx := t.Context()

	// /effort high
	app.commitPromptFocused = true
	if !app.executePromptSlashCommand(ctx, "/effort high") {
		t.Fatal("expected /effort high handled locally")
	}
	if app.promptAGYOpts.Effort != "high" || app.commitPromptBuf != "" {
		t.Fatalf("expected effort=high and cleared buf, got opts=%+v buf=%q", app.promptAGYOpts, app.commitPromptBuf)
	}

	// invalid effort rejected without overwriting previous valid setting
	app.executePromptSlashCommand(ctx, "/effort turbo")
	if app.promptAGYOpts.Effort != "high" || !strings.Contains(app.statusMsg, "unknown effort") {
		t.Fatalf("expected invalid effort rejected, got opts=%+v status=%q", app.promptAGYOpts, app.statusMsg)
	}

	// /mode plan, /model Gemini Test, /agent reviewer, /sandbox on, /new
	app.executePromptSlashCommand(ctx, "/mode plan")
	app.executePromptSlashCommand(ctx, "/model Gemini Test")
	app.executePromptSlashCommand(ctx, "/agent reviewer")
	app.executePromptSlashCommand(ctx, "/sandbox on")
	app.executePromptSlashCommand(ctx, "/new")
	want := agents.SendOptions{Model: "Gemini Test", Effort: "high", Mode: "plan", Agent: "reviewer", Sandbox: true}
	if app.promptAGYOpts != want || !app.promptAGYFresh {
		t.Fatalf("got opts=%+v fresh=%v, want %+v fresh=true", app.promptAGYOpts, app.promptAGYFresh, want)
	}

	// Hint bar surfaces sticky overrides cleanly.
	chips := app.promptAGYHintSuffix()
	for _, tok := range []string{"high", "plan", "@reviewer", "sandbox", "new"} {
		if !strings.Contains(chips, tok) {
			t.Fatalf("expected %q in promptAGYHintSuffix %q", tok, chips)
		}
	}
	app.render()
	promptRow := readSimScreen(sim, 120, 26)
	if !strings.Contains(promptRow, "high") || !strings.Contains(promptRow, "plan") || !strings.Contains(promptRow, "sandbox") {
		t.Fatalf("expected active AGY chips rendered in prompt bar:\n%s", promptRow)
	}

	// /sandbox toggle and reset via "default"
	app.executePromptSlashCommand(ctx, "/sandbox")
	if app.promptAGYOpts.Sandbox {
		t.Fatal("expected bare /sandbox to toggle off")
	}
	app.executePromptSlashCommand(ctx, "/effort default")
	app.executePromptSlashCommand(ctx, "/mode default")
	app.executePromptSlashCommand(ctx, "/model default")
	app.executePromptSlashCommand(ctx, "/agent default")
	if app.promptAGYOpts != (agents.SendOptions{}) {
		t.Fatalf("expected all overrides cleared, got %+v", app.promptAGYOpts)
	}

	// /clear clears buffer
	app.setPromptBuffer("draft text")
	app.executePromptSlashCommand(ctx, "/clear")
	if app.commitPromptBuf != "" || app.promptCursor != 0 {
		t.Fatalf("expected /clear to reset buf and cursor, got buf=%q cursor=%d", app.commitPromptBuf, app.promptCursor)
	}

	// Unknown /command passes through untouched (e.g. AGY skill expansion).
	if app.executePromptSlashCommand(ctx, "/my-custom-skill arg") {
		t.Fatal("expected unknown /command to pass through to agy --prompt")
	}
}

func TestPromptSlashAutocompletePopupAndKeys(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 26)
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default", ShowSidebar: true})
	app.screen = sim
	app.runCtx = t.Context()
	app.width, app.height = 120, 26
	app.commitPromptFocused = true
	app.promptModelsLoaded = true
	app.promptModelsCache = []string{"Gemini Test", "Claude Sonnet"}
	ctx := t.Context()

	// Type "/ef" -> autocomplete shows "/effort <level>"; Tab completes to "/effort ".
	typeString(app, "/ef")
	items := app.promptSlashItems()
	if len(items) != 1 || !strings.HasPrefix(items[0].label, "/effort") {
		t.Fatalf("expected /effort autocomplete item, got %+v", items)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if app.commitPromptBuf != "/effort " {
		t.Fatalf("expected Tab to complete '/effort ', got %q", app.commitPromptBuf)
	}

	// Popup renders above prompt bar; Down selects "low", Enter executes "/effort low".
	app.render()
	frame := readSimScreen(sim, 120, 26)
	if !strings.Contains(frame, "medium") || !strings.Contains(frame, "high") {
		t.Fatalf("expected effort popup rendered above prompt bar:\n%s", frame)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)) // none -> low
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if app.promptAGYOpts.Effort != "low" || app.commitPromptBuf != "" {
		t.Fatalf("expected Enter to apply effort=low and clear buf, got opts=%+v buf=%q", app.promptAGYOpts, app.commitPromptBuf)
	}

	// First Esc dismisses popup while keeping focus; second Esc blurs prompt box.
	typeString(app, "/m")
	if len(app.promptSlashItems()) == 0 {
		t.Fatal("expected /m slash popup items")
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if !app.commitPromptFocused || !app.promptSlashDismissed {
		t.Fatalf("expected first Esc to dismiss popup keeping focus, focused=%v dismissed=%v", app.commitPromptFocused, app.promptSlashDismissed)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if app.commitPromptFocused {
		t.Fatal("expected second Esc to blur prompt box")
	}

	// Mouse click on popup item applies selection.
	app.commitPromptFocused = true
	app.setPromptBuffer("/model Gem")
	app.render()
	box := app.promptSlashBox
	if box[2] == 0 || box[3] == 0 {
		t.Fatal("expected promptSlashBox populated")
	}
	// Click first item row (by+1 -> "Gemini Test" since "default" doesn't match "Gem").
	app.handlePromptSlashMouse(ctx, box[0]+2, box[1]+1, tcell.Button1)
	if app.promptAGYOpts.Model != "Gemini Test" {
		t.Fatalf("expected clicking popup row to select 'Gemini Test', got %q", app.promptAGYOpts.Model)
	}
}

func TestPromptCursorEditingAndHistory(t *testing.T) {
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.runCtx = t.Context()
	app.commitPromptFocused = true
	ctx := t.Context()

	typeString(app, "hello world")
	// Home, Right x6, insert "big " -> "hello big world"
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyHome, 0, tcell.ModNone))
	for range 6 {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	}
	typeString(app, "big ")
	if app.commitPromptBuf != "hello big world" {
		t.Fatalf("expected mid-string insert 'hello big world', got %q", app.commitPromptBuf)
	}
	// Ctrl-W deletes "big "
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlW, 0, tcell.ModNone))
	if app.commitPromptBuf != "hello world" {
		t.Fatalf("expected Ctrl-W to yield 'hello world', got %q", app.commitPromptBuf)
	}
	// Ctrl-A, Delete removes 'h'
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlA, 0, tcell.ModNone))
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDelete, 0, tcell.ModNone))
	if app.commitPromptBuf != "ello world" {
		t.Fatalf("expected Delete at start to yield 'ello world', got %q", app.commitPromptBuf)
	}
	// End, Left x5, Ctrl-K kills "world"
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	for range 5 {
		app.handleKey(ctx, tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyCtrlK, 0, tcell.ModNone))
	if app.commitPromptBuf != "ello " {
		t.Fatalf("expected Ctrl-K to yield 'ello ', got %q", app.commitPromptBuf)
	}

	// History navigation with draft preservation.
	app.recordPromptHistory("first prompt")
	app.recordPromptHistory("second prompt")
	app.setPromptBuffer("my draft")
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.commitPromptBuf != "second prompt" {
		t.Fatalf("expected Up to recall 'second prompt', got %q", app.commitPromptBuf)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if app.commitPromptBuf != "first prompt" {
		t.Fatalf("expected second Up to recall 'first prompt', got %q", app.commitPromptBuf)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitPromptBuf != "second prompt" {
		t.Fatalf("expected Down to recall 'second prompt', got %q", app.commitPromptBuf)
	}
	app.handleKey(ctx, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if app.commitPromptBuf != "my draft" {
		t.Fatalf("expected Down past newest to restore 'my draft', got %q", app.commitPromptBuf)
	}
}

func TestParseAGYListOutputAndUsageEvent(t *testing.T) {
	raw := "Available models:\n  - Gemini Helium (High)\n\x1b[32mGemini Neon\x1b[0m\n---\n- Gemini Helium (High)\n\n"
	got := parseAGYListOutput(raw)
	if len(got) != 2 || got[0] != "Gemini Helium (High)" || got[1] != "Gemini Neon" {
		t.Fatalf("unexpected parsed AGY list: %#v", got)
	}

	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.handleAGYSubcmdEvent(&agySubcmdEvent{when: time.Now(), kind: "usage", out: "Quota: 80% remaining"})
	if !app.agentRespOpen || app.agentRespAnchored || app.agentRespTitle != "agy usage" || !strings.Contains(app.agentRespBody, "80%") {
		t.Fatalf("unexpected usage overlay state: open=%v anchored=%v title=%q body=%q",
			app.agentRespOpen, app.agentRespAnchored, app.agentRespTitle, app.agentRespBody)
	}

	// Prompt status renders "auto · Gemini Helium · high" with amber mode.
	m, ef := splitModelAndEffort("Gemini Helium (High)")
	if m != "Gemini Helium" || ef != "high" {
		t.Fatalf("unexpected splitModelAndEffort: model=%q effort=%q", m, ef)
	}
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 20)
	app.screen = sim
	app.width, app.height = 100, 20
	app.promptAGYOpts = agents.SendOptions{Model: "Gemini Helium (High)", Mode: "auto"}
	app.drawCommitPromptBar(100, 16)
	row := readSimRow(sim, 17, 100)
	if !strings.Contains(row, "auto · Gemini Helium · high") || strings.Contains(row, "Enter: agy") {
		t.Fatalf("expected 'auto · Gemini Helium · high' without 'Enter: agy', got %q", row)
	}
	autoX := strings.Index(row, "auto")
	if autoX >= 0 {
		_, _, st, _ := sim.GetContent(autoX, 17)
		if fg, _, _ := st.Decompose(); fg != app.theme.WarnFG {
			t.Fatalf("expected mode 'auto' colored WarnFG (%v), got %v", app.theme.WarnFG, fg)
		}
	}
}
