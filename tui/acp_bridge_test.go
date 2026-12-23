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
		case "session/set_mode":
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{}})
		case "session/set_config_option":
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{}})
		case "session/prompt":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update:    acp.SessionUpdate{SessionUpdate: "agent_thought_chunk", Content: json.RawMessage(`{"type":"text","text":"Checking diff"}`)},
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
					Update:    acp.SessionUpdate{SessionUpdate: "agent_message_chunk", Content: json.RawMessage(`{"type":"text","text":"Title: AST summary\n\n"}`)},
				},
			})
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": acp.SessionUpdateParams{
					SessionID: "tui-sess-1",
					Update:    acp.SessionUpdate{SessionUpdate: "agent_message_chunk", Content: json.RawMessage(`{"type":"text","text":"Looks clean."}`)},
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

	// Live thought (collapsible), stacked tool-call timeline (●/✓/✗), and streaming text with cursor.
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateThought, Text: "Line one\nChecking diff"}})
	lines := app.agentResponseStyledLines(80)
	if len(lines) == 0 || !strings.HasPrefix(lines[0].text, "▸ Thought · Checking diff") {
		t.Fatalf("expected collapsed thought preview during loading, got %+v", lines)
	}
	// Clicking / toggling thought expands full trace.
	app.handleAgentCardButton(agentRespBtnHit{action: "toggle_thought"})
	lines = app.agentResponseStyledLines(80)
	if len(lines) < 3 || lines[0].text != "▾ Thought" || !strings.Contains(lines[1].text, "Line one") {
		t.Fatalf("expected expanded thought block, got %+v", lines)
	}
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t1", ToolTitle: "Read main.go", ToolStatus: "in_progress"}})
	// Repeated read of the same file deduplicates to a single row with ×2, and finishing t1
	// does NOT falsely bump Count to ×3 (stays ×2, flips to ✓ only once t1b also completes).
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t1b", ToolTitle: "Read main.go", ToolStatus: "in_progress"}})
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t1", ToolTitle: "Read main.go", ToolStatus: "completed"}})
	// Internal AGY MCP schema / step output plumbing is hidden.
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t-int1", ToolTitle: "File ../../../.gemini/antigravity-cli/mcp/spannercg/spannercg_explore.json", ToolStatus: "in_progress"}})
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t-int2", ToolTitle: "File ../../../.gemini/antigravity-cli/brain/abc/.system_generated/steps/5/output.txt", ToolStatus: "in_progress"}})
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t2", ToolTitle: "Run go test", ToolStatus: "completed"}})
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t3", ToolTitle: "Lint check", ToolStatus: "failed"}})
	var sawRunning, sawDone, sawFailed, sawInternal bool
	for _, ln := range app.agentResponseStyledLines(80) {
		if strings.HasPrefix(ln.text, "● Read main.go ×2") {
			sawRunning = true
		}
		if strings.HasPrefix(ln.text, "✓ Run go test") {
			sawDone = true
		}
		if strings.HasPrefix(ln.text, "✗ Lint check") {
			sawFailed = true
		}
		if strings.Contains(ln.text, ".gemini/antigravity-cli") {
			sawInternal = true
		}
	}
	if !sawRunning || !sawDone || !sawFailed || sawInternal {
		t.Fatalf("expected filtered deduped ●/✓/✗ tool timeline (run=%v done=%v fail=%v internal=%v), got %+v",
			sawRunning, sawDone, sawFailed, sawInternal, app.agentResponseStyledLines(80))
	}
	// Once t1b also completes, the deduped row flips cleanly to ✓ Read main.go ×2.
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateToolCall, ToolCallID: "t1b", ToolTitle: "Read main.go", ToolStatus: "completed"}})
	var sawReadDone bool
	for _, ln := range app.agentResponseStyledLines(80) {
		if strings.HasPrefix(ln.text, "✓ Read main.go ×2") {
			sawReadDone = true
		}
	}
	if !sawReadDone {
		t.Fatalf("expected deduped row flipped to '✓ Read main.go ×2', got %+v", app.agentResponseStyledLines(80))
	}
	app.handleACPStreamEvent(&acpStreamEvent{when: time.Now(), gen: 1, ev: acp.UpdateEvent{Kind: acp.UpdateText, Text: "Streaming chunk"}})
	if !strings.Contains(app.agentRespBody, "Streaming chunk") {
		t.Fatalf("expected streamed chunk in agentRespBody, got %q", app.agentRespBody)
	}
	streamLines := app.agentResponseStyledLines(80)
	if !strings.HasSuffix(streamLines[len(streamLines)-1].text, "▌") {
		t.Fatalf("expected trailing streaming cursor ▌ on last line, got %q", streamLines[len(streamLines)-1].text)
	}

	// Inline permission prompt renders inside anchored card when open.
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
	app.agentRespAnchored = true
	var sawInlinePerm bool
	for _, ln := range app.agentResponseStyledLines(80) {
		if strings.Contains(ln.text, "Permission requested: Run go test") {
			sawInlinePerm = true
		}
	}
	if !sawInlinePerm {
		t.Fatalf("expected inline permission prompt in anchored card, got %+v", app.agentResponseStyledLines(80))
	}
	// Overlay permission bar renders when card is not anchored.
	app.agentRespAnchored = false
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

	// Read-only tool kinds auto-allow only in auto mode; execute/edit/empty still prompt.
	readReq := acp.PermissionRequestParams{
		ToolCall: acp.PermissionToolCall{Title: "Read file", Kind: "read"},
		Options: []acp.PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
		},
	}
	if out, ok := autoAllowReadPermission("auto", readReq); !ok || out.Outcome != "selected" || out.OptionID != "allow_once" {
		t.Fatalf("expected read tool auto-allowed in auto mode, got out=%+v ok=%v", out, ok)
	}
	if _, ok := autoAllowReadPermission("plan", readReq); ok {
		t.Fatal("did not expect read tool auto-allowed in plan mode")
	}
	for _, kind := range []string{"execute", "edit", "delete", ""} {
		req := readReq
		req.ToolCall.Kind = kind
		if _, ok := autoAllowReadPermission("auto", req); ok {
			t.Fatalf("did not expect tool kind %q auto-allowed", kind)
		}
	}
}

func TestCommitScopedACPSessionAndDrawerState(t *testing.T) {
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	app.showCommitsSidebar = true
	app.commitHash = "commitAAA"
	app.acpSessionID = "sess-A"
	app.agentRespOpen = true
	app.agentRespAnchored = false
	app.agentRespExtractedTitle = "Review A"
	app.agentRespBody = "Analysis for commit A"
	app.agentRespScroll = 4
	app.agentDrawerCollapsed = false

	// Switch to commit B -> A saved, drawer closed, ACP session cleared so B gets its own session.
	app.switchCommitAgentScope("commitAAA", "commitBBB")
	app.commitHash = "commitBBB"
	if app.acpSessionID != "" || app.agentRespOpen || app.agentRespBody != "" {
		t.Fatalf("expected clean agent state on commit B, got sid=%q open=%v body=%q",
			app.acpSessionID, app.agentRespOpen, app.agentRespBody)
	}
	app.acpSessionID = "sess-B"
	app.agentRespOpen = true
	app.agentRespBody = "Analysis for commit B"
	app.agentDrawerCollapsed = true

	// Switch back to commit A -> restores A's exact session ID, drawer content, and scroll state.
	app.switchCommitAgentScope("commitBBB", "commitAAA")
	app.commitHash = "commitAAA"
	if app.acpSessionID != "sess-A" || !app.agentRespOpen || app.agentRespExtractedTitle != "Review A" || app.agentRespBody != "Analysis for commit A" || app.agentRespScroll != 4 || app.agentDrawerCollapsed {
		t.Fatalf("expected commit A state restored, got sid=%q open=%v title=%q body=%q scroll=%d collapsed=%v",
			app.acpSessionID, app.agentRespOpen, app.agentRespExtractedTitle, app.agentRespBody, app.agentRespScroll, app.agentDrawerCollapsed)
	}

	// Switch back to commit B -> B's state and collapsed flag are preserved independently.
	app.switchCommitAgentScope("commitAAA", "commitBBB")
	app.commitHash = "commitBBB"
	if app.acpSessionID != "sess-B" || !app.agentRespOpen || app.agentRespBody != "Analysis for commit B" || !app.agentDrawerCollapsed {
		t.Fatalf("expected commit B state restored, got sid=%q open=%v body=%q collapsed=%v",
			app.acpSessionID, app.agentRespOpen, app.agentRespBody, app.agentDrawerCollapsed)
	}

	// /new (resetACPSession) clears only commit B's session ID, leaving commit A intact.
	app.resetACPSession()
	app.switchCommitAgentScope("commitBBB", "commitAAA")
	if app.acpSessionID != "sess-A" {
		t.Fatalf("expected commit A session preserved after reset on B, got %q", app.acpSessionID)
	}
	app.switchCommitAgentScope("commitAAA", "commitBBB")
	if app.acpSessionID != "" {
		t.Fatalf("expected commit B session cleared after reset, got %q", app.acpSessionID)
	}
}
