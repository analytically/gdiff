package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/analytically/gdiff/core/version"
	"github.com/gorilla/websocket"
)

// Client talks to the local gdiff session daemon over loopback HTTP.
type Client struct {
	cfg   BrokerConfig
	token string
	http  *http.Client
}

// NewClient creates a daemon HTTP client from environment config.
func NewClient() (*Client, error) {
	cfg, err := ResolveConfig()
	if err != nil {
		return nil, err
	}
	tok, err := LoadOrCreateToken()
	if err != nil {
		return nil, err
	}
	return &Client{
		cfg:   cfg,
		token: tok,
		http:  &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// Capabilities queries GET /session-api/capabilities.
func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	var caps Capabilities
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.HTTPOrigin+CapabilitiesPath, nil)
	if err != nil {
		return caps, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return caps, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return caps, fmt.Errorf("daemon capabilities returned HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(resp.Body).Decode(&caps)
	return caps, err
}

// Call sends a SessionDaemonRequest to POST /session-api.
func (c *Client) Call(ctx context.Context, r Request) (Response, error) {
	var out Response
	body, err := json.Marshal(r)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.HTTPOrigin+APIPath, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return out, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("invalid daemon response (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return out, nil
}

// EnsureDaemonRunning starts `gdiff daemon serve` detached if not already reachable.
func EnsureDaemonRunning(ctx context.Context) (*Client, error) {
	c, err := NewClient()
	if err != nil {
		return nil, err
	}
	if _, err := c.Capabilities(ctx); err == nil {
		return c, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "daemon", "serve")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = cmd.Wait() }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if _, err := c.Capabilities(ctx); err == nil {
			return c, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, fmt.Errorf("timed out waiting for session daemon on %s", c.cfg.HTTPOrigin)
}

// StopDaemonByPID stops the active session daemon verified via /capabilities
// (falling back to daemon.pid only if unreachable) and waits until it releases its port.
func StopDaemonByPID() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()

	var pid int
	c, clientErr := NewClient()
	if clientErr == nil {
		if caps, err := c.Capabilities(ctx); err == nil && caps.PID > 0 {
			pid = caps.PID
		}
	}
	if pid <= 0 {
		data, err := os.ReadFile(PIDPath())
		if err != nil {
			return nil
		}
		// If daemon.pid exists without a live /capabilities listener on the broker port,
		// do not blindly signal a potentially recycled OS PID; remove stale pidfile instead.
		_ = data
		_ = os.Remove(PIDPath())
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	_ = proc.Signal(syscall.SIGTERM)
	if c != nil {
		deadline := time.Now().Add(3200 * time.Millisecond)
		for time.Now().Before(deadline) {
			pCtx, pCancel := context.WithTimeout(ctx, 120*time.Millisecond)
			_, err := c.Capabilities(pCtx)
			pCancel()
			if err != nil {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	return nil
}

// CheckMismatch returns a descriptive error if daemonVersion disagrees with this build.
func CheckMismatch(caps Capabilities) error {
	if caps.DaemonVersion == version.SessionDaemonVersion {
		return nil
	}
	action := "restart-daemon"
	if caps.DaemonVersion > version.SessionDaemonVersion {
		action = "use-newer-gdiff"
	}
	return fmt.Errorf("The session daemon is build %d (CLI is %d, %d attached session(s), recommended: %s).",
		caps.DaemonVersion, version.SessionDaemonVersion, caps.AttachedSessions, action)
}

// LiveClient connects a running TUI window to the local daemon over WebSocket.
type LiveClient struct {
	SessionID string
	conn      *websocket.Conn
	wmu       sync.Mutex
	Commands  chan Request
	done      chan struct{}
}

// ConnectLive registers a live TUI window with the daemon (auto-starting it if needed).
func ConnectLive(ctx context.Context, info SessionInfo) (*LiveClient, error) {
	if Disabled() {
		return nil, nil
	}
	c, err := EnsureDaemonRunning(ctx)
	if err != nil {
		return nil, err
	}
	dialer := websocket.Dialer{HandshakeTimeout: 2 * time.Second}
	hdr := http.Header{}
	if c.token != "" {
		hdr.Set("Authorization", "Bearer "+c.token)
	}
	conn, _, err := dialer.DialContext(ctx, c.cfg.WSOrigin+SocketPath, hdr)
	if err != nil {
		return nil, err
	}
	lc := &LiveClient{
		SessionID: info.SessionID,
		conn:      conn,
		Commands:  make(chan Request, 64),
		done:      make(chan struct{}),
	}
	if err := lc.SendState(info); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go func() {
		defer close(lc.done)
		defer close(lc.Commands)
		for {
			var msg WSMessage
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			if msg.Type == "command" && msg.Request != nil {
				select {
				case lc.Commands <- *msg.Request:
				case <-time.After(2 * time.Second):
					return
				}
			}
		}
	}()
	return lc, nil
}

// SendState pushes updated session metadata to the daemon.
func (l *LiveClient) SendState(info SessionInfo) error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	return l.conn.WriteJSON(WSMessage{
		Type:      "state",
		SessionID: l.SessionID,
		Session:   &info,
	})
}

// Close disconnects cleanly from the daemon.
func (l *LiveClient) Close() {
	if l == nil {
		return
	}
	_ = l.conn.Close()
}
