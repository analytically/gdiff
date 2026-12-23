package tui

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/acp"
	"github.com/analytically/gdiff/agent/agents"
	"github.com/analytically/gdiff/core/changeset"
	"github.com/gdamore/tcell/v2"
)

func TestHelperTUIACPServer(t *testing.T) {
	if os.Getenv("GDIFF_TEST_TUI_ACP") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var env struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}
		switch env.Method {
		case "initialize":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result":  acp.InitializeResult{ProtocolVersion: 1},
			})
		case "session/new":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result":  acp.SessionNewResult{SessionID: "tui-sess-1"},
			})
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update: acp.SessionUpdate{
						SessionUpdate:     "available_commands_update",
						AvailableCommands: []acp.CommandInfo{{Name: "explain-ast", Description: "Explain AST node"}},
					},
				},
			})
		case "session/prompt":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update:    acp.SessionUpdate{SessionUpdate: "agent_thought_chunk", Content: &acp.ContentBlock{Type: "text", Text: "Checking diff"}},
				},
			})
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update:    acp.SessionUpdate{SessionUpdate: "tool_call", ToolCallID: "t1", Title: "Read main.go", Status: "in_progress"},
				},
			})
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update:    acp.SessionUpdate{SessionUpdate: "agent_message_chunk", Content: &acp.ContentBlock{Type: "text", Text: "Title: AST summary\n\n"}},
				},
			})
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update:    acp.SessionUpdate{SessionUpdate: "agent_message_chunk", Content: &acp.ContentBlock{Type: "text", Text: "Looks clean."}},
				},
			})
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result":  acp.SessionPromptResult{StopReason: "end_turn"},
			})
		}
	}
	os.Exit(0)
}

func TestACPBridgeStreamingCommandsAndPermissionBar(t *testing.T) {
	t.Setenv("GDIFF_TEST_TUI_ACP", "1")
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
	app.acpCommand = os.Args[0]
	app.acpArgs = []string{"-test.run=^TestHelperTUIACPServer$"}
	app.acpDisableFallback = true
	defer app.closeACP()

	app.agentRespOpen = true
	app.agentRespLoading = true
	app.agentRespGen = 1
	body, err, used := app.runAGYTurnACP(t.Context(), 1, agents.Session{Provider: agents.ProviderAGY}, "review", agents.SendOptions{}, t.TempDir())
	if !used || err != nil {
		t.Fatalf("runAGYTurnACP used=%v err=%v", used, err)
	}
	if !strings.Contains(body, "Title: AST summary") || !strings.Contains(body, "Looks clean.") {
		t.Fatalf("unexpected accumulated ACP response body: %q", body)
	}

	// Dynamic slash commands from available_commands_update merge into prompt autocomplete.
	app.handleACPStreamEvent(&acpStreamEvent{
		when: time.Now(),
		gen:  1,
		ev: acp.UpdateEvent{
			Kind:     acp.UpdateCommands,
			Commands: []acp.CommandInfo{{Name: "explain-ast", Description: "Explain AST node"}},
		},
	})
	app.commitPromptFocused = true
	app.setPromptBuffer("/explain")
	items := app.promptSlashItems()
	if len(items) != 1 || items[0].label != "/explain-ast" {
		t.Fatalf("expected dynamic /explain-ast slash command in autocomplete, got %+v", items)
	}

	// Live thought, tool status, and streaming text populate loading card lines.
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateThought, Text: "Checking diff"}})
	if lines := app.agentResponseStyledLines(80); len(lines) == 0 || lines[0].text != "Checking diff" {
		t.Fatalf("expected thought line during loading, got %+v", lines)
	}
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolTitle: "Read main.go", ToolStatus: "in_progress"}})
	if lines := app.agentResponseStyledLines(80); len(lines) == 0 || !strings.Contains(lines[0].text, "Read main.go") {
		t.Fatalf("expected tool status line during loading, got %+v", lines)
	}
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateText, Text: "Streaming chunk"}})
	if !strings.Contains(app.agentRespBody, "Streaming chunk") {
		t.Fatalf("expected streamed chunk in agentRespBody, got %q", app.agentRespBody)
	}

	// Permission bar renders and key '1' resolves reply channel immediately.
	reply := make(chan acp.PermissionOutcome, 1)
	app.acpPermReq = &acpPermEvent{
		when: time.Now(),
		req: acp.PermissionRequestParams{
			ToolCall: acp.PermissionToolCall{Title: "Run go test"},
			Options: []acp.PermissionOption{
				{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
				{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
			},
		},
		reply: reply,
	}
	app.render()
	frame := readSimScreen(sim, 120, 26)
	if !strings.Contains(frame, "Run go test") || !strings.Contains(frame, "Allow once") {
		t.Fatalf("expected ACP permission bar rendered:\n%s", frame)
	}
	app.handleKey(t.Context(), tcell.NewEventKey(tcell.KeyRune, '1', tcell.ModNone))
	select {
	case out := <-reply:
		if out.Outcome != "selected" || out.OptionID != "allow_once" {
			t.Fatalf("unexpected permission outcome: %+v", out)
		}
	default:
		t.Fatal("expected permission reply delivered on key '1'")
	}
	if app.acpPermReq != nil {
		t.Fatal("expected acpPermReq cleared after selection")
	}
}
