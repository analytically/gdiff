package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxLineBytes   = 16 * 1024 * 1024
	maxStderrBytes = 4096
)

// PermissionHandler decides how to respond to an agent `session/request_permission` request.
// It must return quickly or honor ctx cancellation.
type PermissionHandler func(ctx context.Context, req PermissionRequestParams) PermissionOutcome

// UpdateHandler receives normalized streaming events from `session/update`.
type UpdateHandler func(ev UpdateEvent)

// Options configures how Client spawns and communicates with the ACP server.
type Options struct {
	Command      string   // Defaults to "agy".
	Args         []string // Defaults to []string{"acp", "--stdio"}.
	CWD          string
	ClientName   string
	ClientVer    string
	OnUpdate     UpdateHandler
	OnPermission PermissionHandler
}

type pendingCall struct {
	ch chan rpcEnvelope
}

type cappedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len()+len(p) > maxStderrBytes {
		keep := maxStderrBytes - len(p)
		if keep <= 0 {
			b.buf.Reset()
			p = p[len(p)-maxStderrBytes:]
		} else {
			tail := append([]byte(nil), b.buf.Bytes()[b.buf.Len()-keep:]...)
			b.buf.Reset()
			b.buf.Write(tail)
		}
	}
	return b.buf.Write(p)
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

// Client manages a persistent ACP JSON-RPC 2.0 subprocess connection.
type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr cappedBuffer

	writeMu sync.Mutex
	nextID  atomic.Int64

	pendMu  sync.Mutex
	pending map[int64]*pendingCall

	stateMu   sync.RWMutex
	caps      AgentCapabilities
	agentInfo *AgentInfo
	sessionID string
	modes     *ModeState
	configs   []SessionConfigOption
	commands  []CommandInfo
	closed    bool

	onUpdate     UpdateHandler
	onPermission PermissionHandler

	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	closeOnce sync.Once
}

// Start spawns the ACP server subprocess and completes the `initialize` handshake.
func Start(parentCtx context.Context, opts Options) (*Client, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	cmdName := strings.TrimSpace(opts.Command)
	if cmdName == "" {
		cmdName = "agy"
	}
	bin, err := exec.LookPath(cmdName)
	if err != nil {
		return nil, fmt.Errorf("acp: %s not found on PATH", cmdName)
	}
	args := opts.Args
	if len(args) == 0 {
		args = []string{"acp", "--stdio"}
	}
	ctx, cancel := context.WithCancel(parentCtx)
	cmd := exec.CommandContext(ctx, bin, args...)
	if opts.CWD != "" {
		cmd.Dir = opts.CWD
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("acp: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("acp: stdout pipe: %w", err)
	}
	c := &Client{
		cmd:          cmd,
		stdin:        stdin,
		pending:      make(map[int64]*pendingCall),
		onUpdate:     opts.OnUpdate,
		onPermission: opts.OnPermission,
		ctx:          ctx,
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	cmd.Stderr = &c.stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("acp: start %s: %w", cmdName, err)
	}
	go c.readLoop(stdout)

	initCtx, initCancel := context.WithTimeout(ctx, 15*time.Second)
	defer initCancel()
	clientName := opts.ClientName
	if clientName == "" {
		clientName = "gdiff"
	}
	var res InitializeResult
	if err := c.call(initCtx, "initialize", InitializeParams{
		ProtocolVersion: ProtocolVersion,
		ClientInfo: &ClientInfo{
			Name:    clientName,
			Title:   "gdiff",
			Version: opts.ClientVer,
		},
	}, &res); err != nil {
		_ = c.Close()
		return nil, c.wrapErr("initialize", err)
	}
	c.stateMu.Lock()
	c.caps = res.AgentCapabilities
	c.agentInfo = res.AgentInfo
	c.stateMu.Unlock()
	return c, nil
}

func (c *Client) wrapErr(op string, err error) error {
	if s := c.stderr.String(); s != "" {
		return fmt.Errorf("acp %s: %w (%s)", op, err, s)
	}
	return fmt.Errorf("acp %s: %w", op, err)
}

func (c *Client) readLoop(r io.Reader) {
	defer func() {
		_ = c.cmd.Wait()
		c.failAllPending(c.closedErr())
		c.stateMu.Lock()
		c.closed = true
		c.stateMu.Unlock()
		close(c.done)
	}()
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := readLineBounded(br, maxLineBytes)
		if len(line) > 0 {
			c.dispatchLine(line)
		}
		if err != nil {
			return
		}
	}
}

func readLineBounded(br *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		frag, isPrefix, err := br.ReadLine()
		if len(frag) > 0 {
			if len(out)+len(frag) > limit {
				return nil, fmt.Errorf("acp: line exceeded %d bytes", limit)
			}
			out = append(out, frag...)
		}
		if err != nil {
			return out, err
		}
		if !isPrefix {
			return out, nil
		}
	}
}

func (c *Client) dispatchLine(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var env rpcEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return
	}
	// Response to a client request.
	if env.Method == "" && len(env.ID) > 0 {
		var id int64
		if err := json.Unmarshal(env.ID, &id); err != nil {
			return
		}
		c.pendMu.Lock()
		pc := c.pending[id]
		if pc != nil {
			delete(c.pending, id)
		}
		c.pendMu.Unlock()
		if pc != nil {
			pc.ch <- env
		}
		return
	}
	// Server-to-client notification.
	if len(env.ID) == 0 || bytes.Equal(bytes.TrimSpace(env.ID), []byte("null")) {
		if env.Method == "session/update" {
			c.handleSessionUpdate(env.Params)
		}
		return
	}
	// Server-to-client request (handle in a goroutine so readLoop never blocks).
	go c.handleServerRequest(env)
}

func (c *Client) handleSessionUpdate(raw json.RawMessage) {
	var p SessionUpdateParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return
	}
	u := p.Update
	var ev UpdateEvent
	ev.SessionID = p.SessionID
	switch u.SessionUpdate {
	case "agent_message_chunk":
		var cb ContentBlock
		if len(u.Content) == 0 || json.Unmarshal(u.Content, &cb) != nil || cb.Text == "" {
			return
		}
		ev.Kind = UpdateText
		ev.Text = cb.Text
	case "agent_thought_chunk":
		var cb ContentBlock
		if len(u.Content) == 0 || json.Unmarshal(u.Content, &cb) != nil || cb.Text == "" {
			return
		}
		ev.Kind = UpdateThought
		ev.Text = cb.Text
	case "tool_call", "tool_call_update":
		ev.Kind = UpdateToolCall
		ev.ToolCallID = u.ToolCallID
		ev.ToolTitle = u.Title
		ev.ToolStatus = u.Status
	case "available_commands_update":
		c.stateMu.Lock()
		c.commands = append([]CommandInfo(nil), u.AvailableCommands...)
		c.stateMu.Unlock()
		ev.Kind = UpdateCommands
		ev.Commands = append([]CommandInfo(nil), u.AvailableCommands...)
	case "current_mode_update":
		c.stateMu.Lock()
		if c.modes == nil {
			c.modes = &ModeState{}
		}
		c.modes.CurrentModeID = u.CurrentModeID
		c.stateMu.Unlock()
		ev.Kind = UpdateMode
		ev.CurrentModeID = u.CurrentModeID
	case "config_option_update":
		c.stateMu.Lock()
		c.configs = append([]SessionConfigOption(nil), u.ConfigOptions...)
		c.stateMu.Unlock()
		ev.Kind = UpdateConfig
		ev.ConfigOptions = append([]SessionConfigOption(nil), u.ConfigOptions...)
	default:
		return
	}
	if c.onUpdate != nil {
		c.onUpdate(ev)
	}
}

func (c *Client) handleServerRequest(env rpcEnvelope) {
	switch env.Method {
	case "session/request_permission":
		var req PermissionRequestParams
		if err := json.Unmarshal(env.Params, &req); err != nil {
			_ = c.writeJSON(rpcResponse{
				JSONRPC: "2.0",
				ID:      env.ID,
				Error:   &RPCError{Code: -32602, Message: "invalid params"},
			})
			return
		}
		outcome := PermissionOutcome{Outcome: "cancelled"}
		if c.onPermission != nil {
			outcome = c.onPermission(c.ctx, req)
		}
		if outcome.Outcome == "" {
			outcome.Outcome = "cancelled"
		}
		_ = c.writeJSON(rpcResponse{
			JSONRPC: "2.0",
			ID:      env.ID,
			Result:  PermissionResult{Outcome: outcome},
		})
	default:
		_ = c.writeJSON(rpcResponse{
			JSONRPC: "2.0",
			ID:      env.ID,
			Error:   &RPCError{Code: -32601, Message: "method not found: " + env.Method},
		})
	}
}

func (c *Client) closedErr() error {
	if s := c.stderr.String(); s != "" {
		return fmt.Errorf("%w (%s)", ErrClosed, s)
	}
	return ErrClosed
}

func (c *Client) failAllPending(err error) {
	c.pendMu.Lock()
	defer c.pendMu.Unlock()
	for id, pc := range c.pending {
		pc.ch <- rpcEnvelope{Error: &RPCError{Code: -32000, Message: err.Error()}}
		delete(c.pending, id)
	}
}

func (c *Client) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(data)
	return err
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	if !c.Alive() {
		return c.closedErr()
	}
	id := c.nextID.Add(1)
	pc := &pendingCall{ch: make(chan rpcEnvelope, 1)}
	c.pendMu.Lock()
	c.pending[id] = pc
	c.pendMu.Unlock()

	if err := c.writeJSON(rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		c.pendMu.Lock()
		delete(c.pending, id)
		c.pendMu.Unlock()
		return err
	}

	select {
	case env := <-pc.ch:
		if env.Error != nil {
			return env.Error
		}
		if out != nil && len(env.Result) > 0 && !bytes.Equal(bytes.TrimSpace(env.Result), []byte("null")) {
			return json.Unmarshal(env.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.pendMu.Lock()
		delete(c.pending, id)
		c.pendMu.Unlock()
		return ctx.Err()
	case <-c.done:
		return c.closedErr()
	}
}

// Alive reports whether the ACP subprocess is still running.
func (c *Client) Alive() bool {
	if c == nil {
		return false
	}
	c.stateMu.RLock()
	closed := c.closed
	c.stateMu.RUnlock()
	if closed {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

// Capabilities returns the agent capabilities announced during initialize.
func (c *Client) Capabilities() AgentCapabilities {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.caps
}

// CurrentSessionID returns the active session ID, if any.
func (c *Client) CurrentSessionID() string {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.sessionID
}

// ResetSession clears the tracked active session ID so the next turn opens a new session.
func (c *Client) ResetSession() {
	c.stateMu.Lock()
	c.sessionID = ""
	c.stateMu.Unlock()
}

// Commands returns a copy of the latest slash commands advertised by the agent.
func (c *Client) Commands() []CommandInfo {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return append([]CommandInfo(nil), c.commands...)
}

// ConfigOptions returns a copy of the latest session config options.
func (c *Client) ConfigOptions() []SessionConfigOption {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return append([]SessionConfigOption(nil), c.configs...)
}

// Modes returns a copy of the latest session ModeState, if known.
func (c *Client) Modes() *ModeState {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	if c.modes == nil {
		return nil
	}
	cp := *c.modes
	cp.AvailableModes = append([]ModeInfo(nil), c.modes.AvailableModes...)
	return &cp
}

// NewSession calls `session/new` and records the resulting session state.
func (c *Client) NewSession(ctx context.Context, cwd string) (SessionNewResult, error) {
	var res SessionNewResult
	err := c.call(ctx, "session/new", SessionNewParams{
		CWD:        cwd,
		MCPServers: []MCPServerConfig{},
	}, &res)
	if err != nil {
		return SessionNewResult{}, err
	}
	c.stateMu.Lock()
	c.sessionID = res.SessionID
	c.modes = res.Modes
	c.configs = append([]SessionConfigOption(nil), res.ConfigOptions...)
	c.stateMu.Unlock()
	return res, nil
}

// LoadSession calls `session/load` when supported by the agent.
func (c *Client) LoadSession(ctx context.Context, sessionID, cwd string) (SessionLoadResult, error) {
	if !c.Capabilities().LoadSession {
		return SessionLoadResult{}, ErrLoadUnsupported
	}
	var res SessionLoadResult
	err := c.call(ctx, "session/load", SessionLoadParams{
		SessionID:  sessionID,
		CWD:        cwd,
		MCPServers: []MCPServerConfig{},
	}, &res)
	if err != nil {
		return SessionLoadResult{}, err
	}
	if res.SessionID == "" {
		res.SessionID = sessionID
	}
	c.stateMu.Lock()
	c.sessionID = res.SessionID
	if res.Modes != nil {
		c.modes = res.Modes
	}
	if res.ConfigOptions != nil {
		c.configs = append([]SessionConfigOption(nil), res.ConfigOptions...)
	}
	c.stateMu.Unlock()
	return res, nil
}

// SetMode switches the active execution mode via `session/set_mode`.
func (c *Client) SetMode(ctx context.Context, sessionID, modeID string) error {
	if err := c.call(ctx, "session/set_mode", map[string]string{
		"sessionId": sessionID,
		"modeId":    modeID,
	}, nil); err != nil {
		return err
	}
	c.stateMu.Lock()
	if c.modes == nil {
		c.modes = &ModeState{}
	}
	c.modes.CurrentModeID = modeID
	c.stateMu.Unlock()
	return nil
}

// SetConfigOption updates a session configuration selector via `session/set_config_option`.
func (c *Client) SetConfigOption(ctx context.Context, sessionID, configID, value string) error {
	var res struct {
		ConfigOptions []SessionConfigOption `json:"configOptions"`
	}
	if err := c.call(ctx, "session/set_config_option", map[string]string{
		"sessionId": sessionID,
		"configId":  configID,
		"value":     value,
	}, &res); err != nil {
		return err
	}
	if len(res.ConfigOptions) > 0 {
		c.stateMu.Lock()
		c.configs = append([]SessionConfigOption(nil), res.ConfigOptions...)
		c.stateMu.Unlock()
	}
	return nil
}

// resolveConfigOptionValue maps a user-facing value or display name (e.g.
// "Gemini Helium (High)") to the exact option Value advertised by the server.
func resolveConfigOptionValue(opt SessionConfigOption, raw string) string {
	want := strings.TrimSpace(raw)
	if want == "" || len(opt.Options) == 0 {
		return want
	}
	wantLow := strings.ToLower(want)
	stripped := wantLow
	if lp := strings.LastIndex(stripped, "("); lp > 0 && strings.HasSuffix(stripped, ")") {
		stripped = strings.TrimSpace(stripped[:lp])
	}
	for _, o := range opt.Options {
		if strings.EqualFold(o.Value, wantLow) {
			return o.Value
		}
	}
	for _, o := range opt.Options {
		if strings.EqualFold(o.Name, wantLow) || strings.EqualFold(o.Name, stripped) {
			return o.Value
		}
	}
	return want
}

// ApplyConfigByHint matches a config option by category or ID (exact match first,
// then substring fallback so "mode" never matches "model") and sets its value.
// Returns true if a matching option was found.
func (c *Client) ApplyConfigByHint(ctx context.Context, sessionID, hint, value string) (bool, error) {
	if strings.TrimSpace(value) == "" || sessionID == "" {
		return false, nil
	}
	opts := c.ConfigOptions()
	want := strings.ToLower(strings.TrimSpace(hint))
	matchIdx := -1
	for i, opt := range opts {
		if strings.EqualFold(opt.Category, want) || strings.EqualFold(opt.ID, want) {
			matchIdx = i
			break
		}
	}
	if matchIdx < 0 {
		for i, opt := range opts {
			if strings.Contains(strings.ToLower(opt.ID), want) || strings.Contains(strings.ToLower(opt.Category), want) {
				matchIdx = i
				break
			}
		}
	}
	if matchIdx < 0 {
		return false, nil
	}
	opt := opts[matchIdx]
	val := resolveConfigOptionValue(opt, value)
	return true, c.SetConfigOption(ctx, sessionID, opt.ID, val)
}

// Prompt sends a user turn and blocks until completion while streaming `session/update` events.
func (c *Client) Prompt(ctx context.Context, sessionID, text string) (SessionPromptResult, error) {
	if strings.TrimSpace(text) == "" {
		return SessionPromptResult{}, errors.New("acp: prompt cannot be empty")
	}
	var res SessionPromptResult
	err := c.call(ctx, "session/prompt", SessionPromptParams{
		SessionID: sessionID,
		Prompt: []ContentBlock{
			{Type: "text", Text: text},
		},
	}, &res)
	return res, err
}

// Cancel sends a `session/cancel` notification for the active turn.
func (c *Client) Cancel(sessionID string) error {
	if !c.Alive() || sessionID == "" {
		return nil
	}
	return c.writeJSON(rpcNotification{
		JSONRPC: "2.0",
		Method:  "session/cancel",
		Params:  map[string]string{"sessionId": sessionID},
	})
}

// Close shuts down the ACP subprocess cleanly.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.stateMu.Lock()
		c.closed = true
		c.stateMu.Unlock()
		_ = c.stdin.Close()
		select {
		case <-c.done:
		case <-time.After(750 * time.Millisecond):
			c.cancel()
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			select {
			case <-c.done:
			case <-time.After(500 * time.Millisecond):
			}
		}
		c.cancel()
	})
	return nil
}
