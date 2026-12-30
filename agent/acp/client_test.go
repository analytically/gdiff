package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHelperACPServer acts as a real stdio JSON-RPC 2.0 ACP server subprocess for unit tests.
func TestHelperACPServer(t *testing.T) {
	if os.Getenv("GDIFF_TEST_ACP_SERVER") != "1" {
		return
	}
	br := bufio.NewScanner(os.Stdin)
	br.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	var writeMu sync.Mutex
	send := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = enc.Encode(v)
	}
	cancelled := make(chan struct{}, 1)
	for br.Scan() {
		line := strings.TrimSpace(br.Text())
		if line == "" {
			continue
		}
		var env rpcEnvelope
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}
		switch env.Method {
		case "initialize":
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result": InitializeResult{
					ProtocolVersion:   1,
					AgentCapabilities: AgentCapabilities{LoadSession: os.Getenv("GDIFF_TEST_ACP_NO_LOAD") != "1"},
					AgentInfo:         &AgentInfo{Name: "mock-agy", Version: "1.0"},
				},
			})
		case "session/new":
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result": SessionNewResult{
					SessionID: "sess-1",
					Modes: &ModeState{
						CurrentModeID:  "auto",
						AvailableModes: []ModeInfo{{ID: "auto", Name: "Auto"}, {ID: "plan", Name: "Plan"}},
					},
					ConfigOptions: []SessionConfigOption{
						{ID: "effort", Category: "thought_level", CurrentValue: "medium", Options: []ConfigSelectOption{{Value: "low", Name: "Low"}, {Value: "high", Name: "High"}}},
						{ID: "model", Category: "model", CurrentValue: "Gemini Test"},
					},
				},
			})
			send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": SessionUpdateParams{
					SessionID: "sess-1",
					Update: SessionUpdate{
						SessionUpdate: "available_commands_update",
						AvailableCommands: []CommandInfo{
							{Name: "review", Description: "Review diff"},
							{Name: "tests", Description: "Write tests"},
						},
					},
				},
			})
		case "session/load":
			var p SessionLoadParams
			_ = json.Unmarshal(env.Params, &p)
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result":  SessionLoadResult{SessionID: p.SessionID},
			})
		case "session/set_mode":
			send(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{}})
		case "session/set_config_option":
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			_ = json.Unmarshal(env.Params, &p)
			send(map[string]any{
				"jsonrpc": "2.0",
				"id":      env.ID,
				"result": map[string]any{
					"configOptions": []SessionConfigOption{
						{ID: p.ConfigID, CurrentValue: p.Value},
					},
				},
			})
		case "session/cancel":
			select {
			case cancelled <- struct{}{}:
			default:
			}
		case "session/prompt":
			var p SessionPromptParams
			_ = json.Unmarshal(env.Params, &p)
			promptText := ""
			if len(p.Prompt) > 0 {
				promptText = p.Prompt[0].Text
			}
			if promptText == "slow" {
				go func(id json.RawMessage) {
					select {
					case <-cancelled:
						send(map[string]any{"jsonrpc": "2.0", "id": id, "result": SessionPromptResult{StopReason: "cancelled"}})
					case <-time.After(5 * time.Second):
						send(map[string]any{"jsonrpc": "2.0", "id": id, "result": SessionPromptResult{StopReason: "end_turn"}})
					}
				}(env.ID)
				continue
			}
			if promptText == "perm" {
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      999,
					"method":  "session/request_permission",
					"params": PermissionRequestParams{
						SessionID: p.SessionID,
						ToolCall:  PermissionToolCall{ToolCallID: "tc-1", Title: "Run go test", Kind: "execute"},
						Options: []PermissionOption{
							{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
							{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
						},
					},
				})
				// Wait for response to id 999 inside the main loop.
				go func(promptID json.RawMessage, sid string) {
					// Small yield not needed; keep simple by echoing text in main loop on response.
					_ = promptID
					_ = sid
				}(env.ID, p.SessionID)
				// Read next line directly to get permission outcome.
				if br.Scan() {
					var pr rpcEnvelope
					_ = json.Unmarshal([]byte(br.Text()), &pr)
					var res PermissionResult
					_ = json.Unmarshal(pr.Result, &res)
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": SessionUpdateParams{
							SessionID: p.SessionID,
							Update:    SessionUpdate{SessionUpdate: "agent_message_chunk", Content: json.RawMessage(`{"type":"text","text":"` + "perm=" + res.Outcome.Outcome + ":" + res.Outcome.OptionID + `"}`)},
						},
					})
				}
				send(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": SessionPromptResult{StopReason: "end_turn"}})
				continue
			}
			send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": SessionUpdateParams{
					SessionID: p.SessionID,
					Update:    SessionUpdate{SessionUpdate: "agent_thought_chunk", Content: json.RawMessage(`{"type":"text","text":"thinking..."}`)},
				},
			})
			send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": SessionUpdateParams{
					SessionID: p.SessionID,
					Update:    SessionUpdate{SessionUpdate: "tool_call", ToolCallID: "tc-1", Title: "Read foo.go", Status: "in_progress"},
				},
			})
			// Real agy acp sends content as an array on tool_call_update; verify it parses cleanly.
			send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": p.SessionID,
					"update": map[string]any{
						"sessionUpdate": "tool_call_update",
						"toolCallId":    "tc-1",
						"title":         "Read foo.go",
						"status":        "completed",
						"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "ok"}}},
					},
				},
			})
			send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": SessionUpdateParams{
					SessionID: p.SessionID,
					Update:    SessionUpdate{SessionUpdate: "agent_message_chunk", Content: json.RawMessage(`{"type":"text","text":"Hello "}`)},
				},
			})
			send(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": SessionUpdateParams{
					SessionID: p.SessionID,
					Update:    SessionUpdate{SessionUpdate: "agent_message_chunk", Content: json.RawMessage(`{"type":"text","text":` + `"` + promptText + `"` + `}`)},
				},
			})
			send(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": SessionPromptResult{StopReason: "end_turn"}})
		}
	}
	os.Exit(0)
}

func startMockClient(t *testing.T, onUpdate UpdateHandler, onPerm PermissionHandler) *Client {
	t.Helper()
	t.Setenv("GDIFF_TEST_ACP_SERVER", "1")
	c, err := Start(t.Context(), Options{
		Command:      os.Args[0],
		Args:         []string{"-test.run=^TestHelperACPServer$"},
		OnUpdate:     onUpdate,
		OnPermission: onPerm,
	})
	if err != nil {
		t.Fatalf("Start mock ACP client: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestACPClientStreamingConfigCancelAndPermission(t *testing.T) {
	var mu sync.Mutex
	var events []UpdateEvent
	c := startMockClient(t,
		func(ev UpdateEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
		func(_ context.Context, req PermissionRequestParams) PermissionOutcome {
			return PermissionOutcome{Outcome: "selected", OptionID: req.Options[0].OptionID}
		},
	)
	if !c.Alive() || !c.Capabilities().LoadSession {
		t.Fatalf("expected alive client with loadSession capability, caps=%+v", c.Capabilities())
	}

	sess, err := c.NewSession(t.Context(), t.TempDir())
	if err != nil || sess.SessionID != "sess-1" {
		t.Fatalf("NewSession got %+v err=%v", sess, err)
	}
	if err := c.SetMode(t.Context(), sess.SessionID, "plan"); err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if c.Modes().CurrentModeID != "plan" {
		t.Fatalf("expected currentModeId=plan, got %+v", c.Modes())
	}
	applied, err := c.ApplyConfigByHint(t.Context(), sess.SessionID, "effort", "high")
	if err != nil || !applied {
		t.Fatalf("ApplyConfigByHint effort got applied=%v err=%v", applied, err)
	}

	res, err := c.Prompt(t.Context(), sess.SessionID, "world")
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("Prompt got %+v err=%v", res, err)
	}
	mu.Lock()
	var textBuf, thoughtBuf, toolTitle, toolStatus string
	var gotCmds bool
	for _, ev := range events {
		switch ev.Kind {
		case UpdateText:
			textBuf += ev.Text
		case UpdateThought:
			thoughtBuf += ev.Text
		case UpdateToolCall:
			toolTitle = ev.ToolTitle
			toolStatus = ev.ToolStatus
		case UpdateCommands:
			gotCmds = len(ev.Commands) == 2
		}
	}
	mu.Unlock()
	if textBuf != "Hello world" || thoughtBuf != "thinking..." || toolTitle != "Read foo.go" || toolStatus != "completed" || !gotCmds {
		t.Fatalf("unexpected streamed events: text=%q thought=%q tool=%q status=%q cmds=%v", textBuf, thoughtBuf, toolTitle, toolStatus, gotCmds)
	}

	// Permission request callback round-trip.
	mu.Lock()
	events = nil
	mu.Unlock()
	if _, err := c.Prompt(t.Context(), sess.SessionID, "perm"); err != nil {
		t.Fatalf("perm Prompt: %v", err)
	}
	mu.Lock()
	var permOut string
	for _, ev := range events {
		if ev.Kind == UpdateText {
			permOut += ev.Text
		}
	}
	mu.Unlock()
	if permOut != "perm=selected:allow_once" {
		t.Fatalf("expected permission outcome echoed, got %q", permOut)
	}

	// Cancel stops an in-flight turn immediately.
	done := make(chan SessionPromptResult, 1)
	go func() {
		r, _ := c.Prompt(t.Context(), sess.SessionID, "slow")
		done <- r
	}()
	time.Sleep(40 * time.Millisecond)
	if err := c.Cancel(sess.SessionID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	select {
	case r := <-done:
		if r.StopReason != "cancelled" {
			t.Fatalf("expected stopReason=cancelled, got %q", r.StopReason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cancelled prompt")
	}

	// LoadSession works when advertised.
	loaded, err := c.LoadSession(t.Context(), "sess-42", t.TempDir())
	if err != nil || loaded.SessionID != "sess-42" {
		t.Fatalf("LoadSession got %+v err=%v", loaded, err)
	}
}

func TestACPLoadSessionUnsupported(t *testing.T) {
	t.Setenv("GDIFF_TEST_ACP_NO_LOAD", "1")
	c := startMockClient(t, nil, nil)
	_, err := c.LoadSession(t.Context(), "sess-x", t.TempDir())
	if !errors.Is(err, ErrLoadUnsupported) {
		t.Fatalf("expected ErrLoadUnsupported, got %v", err)
	}
}

func TestACPResolveConfigOptionValueAndExactModeMatch(t *testing.T) {
	modelOpt := SessionConfigOption{
		ID:       "model",
		Category: "model",
		Options: []ConfigSelectOption{
			{Value: "gemini-helium", Name: "Gemini Helium"},
			{Value: "gemini-4-neon", Name: "Gemini Neon"},
		},
	}
	if got := resolveConfigOptionValue(modelOpt, "Gemini Helium (High)"); got != "gemini-helium" {
		t.Fatalf("expected 'gemini-helium', got %q", got)
	}
	if got := resolveConfigOptionValue(modelOpt, "gemini-4-neon"); got != "gemini-4-neon" {
		t.Fatalf("expected 'gemini-4-neon', got %q", got)
	}

	// Ensure ApplyConfigByHint("mode", ...) picks "mode" (exact) rather than "model" (substring).
	t.Setenv("GDIFF_TEST_ACP_SERVER", "1")
	c := startMockClient(t, nil, nil)
	c.stateMu.Lock()
	c.configs = []SessionConfigOption{
		modelOpt,
		{ID: "thought_level", Category: "thought_level", CurrentValue: "high"},
		{ID: "mode", Category: "mode", CurrentValue: "default"},
	}
	c.stateMu.Unlock()
	applied, err := c.ApplyConfigByHint(t.Context(), "sess-1", "mode", "auto")
	if err != nil || !applied {
		t.Fatalf("ApplyConfigByHint mode failed: applied=%v err=%v", applied, err)
	}
	if cfgs := c.ConfigOptions(); len(cfgs) == 0 || cfgs[0].ID != "mode" || cfgs[0].CurrentValue != "auto" {
		t.Fatalf("expected configID 'mode' updated to 'auto' (not 'model'), got %+v", cfgs)
	}
}

// TestRealAGYACPIntegration exercises the real `agy acp --stdio` server end-to-end
// (including a >160 KiB prompt that would fail with E2BIG on argv).
// Run with: GDIFF_INTEGRATION_AGY=1 go test -v -run TestRealAGYACPIntegration ./agent/acp
func TestRealAGYACPIntegration(t *testing.T) {
	if os.Getenv("GDIFF_INTEGRATION_AGY") != "1" {
		t.Skip("set GDIFF_INTEGRATION_AGY=1 to run against live agy acp --stdio")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var mu sync.Mutex
	var gotText strings.Builder
	var gotCmds int
	c, err := Start(ctx, Options{
		CWD: t.TempDir(),
		OnUpdate: func(ev UpdateEvent) {
			mu.Lock()
			defer mu.Unlock()
			switch ev.Kind {
			case UpdateText:
				gotText.WriteString(ev.Text)
			case UpdateCommands:
				gotCmds = len(ev.Commands)
			}
		},
	})
	if err != nil {
		t.Fatalf("Start real agy acp: %v", err)
	}
	defer func() { _ = c.Close() }()
	sess, err := c.NewSession(ctx, t.TempDir())
	if err != nil || sess.SessionID == "" {
		t.Fatalf("NewSession: sess=%+v err=%v", sess, err)
	}
	if ok, err := c.ApplyConfigByHint(ctx, sess.SessionID, "mode", "auto"); err != nil || !ok {
		t.Fatalf("ApplyConfigByHint mode=auto: ok=%v err=%v", ok, err)
	}
	if ok, err := c.ApplyConfigByHint(ctx, sess.SessionID, "thought", "low"); err != nil || !ok {
		t.Fatalf("ApplyConfigByHint thought=low: ok=%v err=%v", ok, err)
	}
	if ok, err := c.ApplyConfigByHint(ctx, sess.SessionID, "model", "Gemini Helium (High)"); err != nil || !ok {
		t.Fatalf("ApplyConfigByHint model: ok=%v err=%v", ok, err)
	}
	big := "Reply with only the single word OK.\n\n" + strings.Repeat("diff line +hello world\n", 7500)
	if len(big) < 150000 {
		t.Fatalf("expected >150KB test prompt, got %d bytes", len(big))
	}
	res, err := c.Prompt(ctx, sess.SessionID, big)
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("Prompt 160KB: res=%+v err=%v", res, err)
	}
	mu.Lock()
	text := strings.TrimSpace(gotText.String())
	cmds := gotCmds
	mu.Unlock()
	if !strings.Contains(text, "OK") {
		t.Fatalf("expected OK response from live agy acp, got %q (cmds=%d)", text, cmds)
	}
}
