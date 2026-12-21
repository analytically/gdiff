package session

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/core/version"
)

func TestClientConfigMismatchAndLiveHelpers(t *testing.T) {
	t.Setenv("GDIFF_MCP_DISABLE", "")
	if Disabled() {
		t.Fatal("expected Disabled() false when unset")
	}
	t.Setenv("GDIFF_MCP_DISABLE", "1")
	if !Disabled() {
		t.Fatal("expected Disabled() true when set to 1")
	}
	if lc, err := ConnectLive(context.Background(), SessionInfo{SessionID: "s1"}); lc != nil || err != nil {
		t.Fatalf("expected nil, nil when disabled, got (%v, %v)", lc, err)
	}
	t.Setenv("GDIFF_MCP_DISABLE", "")

	// CheckMismatch across equal, older, and newer daemon versions.
	if err := CheckMismatch(Capabilities{DaemonVersion: version.SessionDaemonVersion}); err != nil {
		t.Fatalf("unexpected mismatch error: %v", err)
	}
	if err := CheckMismatch(Capabilities{DaemonVersion: version.SessionDaemonVersion - 1, AttachedSessions: 2}); err == nil || !strings.Contains(err.Error(), "restart-daemon") {
		t.Fatalf("expected restart-daemon hint, got %v", err)
	}
	if err := CheckMismatch(Capabilities{DaemonVersion: version.SessionDaemonVersion + 1}); err == nil || !strings.Contains(err.Error(), "use-newer-gdiff") {
		t.Fatalf("expected use-newer-gdiff hint, got %v", err)
	}

	// Daemon helper methods.
	d := NewDaemon(BrokerConfig{Host: "127.0.0.1", Port: 47657, HTTPOrigin: "http://127.0.0.1:47657"}, "tok123")
	d.SetManagePIDFile(false)
	if !d.noPIDFile {
		t.Fatal("expected SetManagePIDFile(false) to set noPIDFile")
	}
	if got := d.ReviewURL("abc"); !strings.Contains(got, "/review/abc?token=tok123") {
		t.Fatalf("unexpected ReviewURL: %q", got)
	}
	if maxVal(3, 9) != 9 || maxVal(12, 4) != 12 {
		t.Fatal("maxVal returned wrong result")
	}

	// lookupHunk and selectLocked edge cases.
	info := &SessionInfo{
		SessionID: "s-one",
		Repo:      "/tmp/repo-one",
		Path:      "/tmp/repo-one/sub",
		Files: []FileSummary{
			{Path: "a.go", Hunks: []HunkSummary{{Header: "@@ -1 +1 @@"}}},
		},
	}
	if hk, ok := lookupHunk(info, "a.go", 0); !ok || hk.Header != "@@ -1 +1 @@" {
		t.Fatalf("lookupHunk valid failed: %+v %v", hk, ok)
	}
	if _, ok := lookupHunk(info, "a.go", 5); ok {
		t.Fatal("expected lookupHunk out-of-bounds false")
	}
	if _, ok := lookupHunk(info, "missing.go", 0); ok {
		t.Fatal("expected lookupHunk missing file false")
	}

	d.mu.Lock()
	if _, err := d.selectLocked(Selector{}); err == nil {
		t.Fatal("expected error with no active sessions")
	}
	d.sessions["s-one"] = &liveSession{info: info}
	d.sessions["s-two"] = &liveSession{info: &SessionInfo{
		SessionID: "s-two",
		Repo:      "/tmp/repo-one",
		Path:      "/tmp/repo-two",
	}}
	if ls, err := d.selectLocked(Selector{SessionID: "s-one"}); err != nil || ls.info.SessionID != "s-one" {
		t.Fatalf("selectLocked by ID failed: %v", err)
	}
	if _, err := d.selectLocked(Selector{SessionID: "missing"}); err == nil {
		t.Fatal("expected error for missing session ID")
	}
	if _, err := d.selectLocked(Selector{Repo: "/tmp/repo-one"}); err == nil || !strings.Contains(err.Error(), "Multiple") {
		t.Fatalf("expected ambiguous repo error, got %v", err)
	}
	if ls, err := d.selectLocked(Selector{SessionPath: "/tmp/repo-two"}); err != nil || ls.info.SessionID != "s-two" {
		t.Fatalf("selectLocked by path failed: %v", err)
	}
	if _, err := d.selectLocked(Selector{SessionPath: "/tmp/missing"}); err == nil {
		t.Fatal("expected error for missing session path")
	}
	d.mu.Unlock()
}

func TestClientCapabilitiesAndCallOverHTTP(t *testing.T) {
	var failCaps bool
	var rawResp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case CapabilitiesPath:
			if failCaps {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(Capabilities{DaemonVersion: version.SessionDaemonVersion, PID: 42})
		case APIPath:
			if r.Header.Get("Authorization") != "Bearer secret" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(rawResp))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{
		cfg:   BrokerConfig{HTTPOrigin: srv.URL},
		token: "secret",
		http:  srv.Client(),
	}
	caps, err := c.Capabilities(context.Background())
	if err != nil || caps.PID != 42 {
		t.Fatalf("Capabilities failed: %+v err=%v", caps, err)
	}
	failCaps = true
	if _, err := c.Capabilities(context.Background()); err == nil {
		t.Fatal("expected error on HTTP 500 capabilities")
	}

	rawResp = `{"ok":true}`
	res, err := c.Call(context.Background(), Request{Action: "list"})
	if err != nil || !res.OK {
		t.Fatalf("Call failed: %+v err=%v", res, err)
	}
	rawResp = "not-json"
	if _, err := c.Call(context.Background(), Request{Action: "list"}); err == nil {
		t.Fatal("expected error on invalid JSON response")
	}

	// Verify StopDaemonByPID cleans up stale pidfile when no live listener exists.
	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	t.Setenv("GDIFF_MCP_HOST", "127.0.0.1")
	t.Setenv("GDIFF_MCP_PORT", "49998")
	_ = os.MkdirAll(RuntimeDir(), 0o700)
	pidPath := PIDPath()
	if err := os.WriteFile(pidPath, []byte("999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := StopDaemonByPID(); err != nil {
		t.Fatalf("StopDaemonByPID stale pidfile: %v", err)
	}
	if _, err := os.Stat(filepath.Clean(pidPath)); !os.IsNotExist(err) {
		t.Fatalf("expected stale pidfile removed, err=%v", err)
	}
}

func TestConnectLiveSendStateAndRuntimeDirBranches(t *testing.T) {
	// RuntimeDir falls back to XDG_STATE_HOME when XDG_RUNTIME_DIR is unset/relative.
	stDir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", "relative/path")
	t.Setenv("XDG_STATE_HOME", stDir)
	if got := RuntimeDir(); got != filepath.Join(stDir, "gdiff", "runtime") {
		t.Fatalf("RuntimeDir(state) = %q", got)
	}

	// Start a real daemon on an ephemeral loopback port and exercise ConnectLive + SendState + Close.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	t.Setenv("GDIFF_MCP_HOST", "127.0.0.1")
	t.Setenv("GDIFF_MCP_PORT", strconv.Itoa(port))
	t.Setenv("GDIFF_MCP_DISABLE", "")

	tok, err := LoadOrCreateToken()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := ResolveConfig()
	if err != nil {
		t.Fatal(err)
	}
	d := NewDaemon(cfg, tok)
	d.SetManagePIDFile(false)
	dCtx, dCancel := context.WithCancel(context.Background())
	defer dCancel()
	done := make(chan error, 1)
	go func() { done <- d.Serve(dCtx) }()

	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := c.Capabilities(context.Background()); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	lc, err := ConnectLive(context.Background(), SessionInfo{
		SessionID: "live-1",
		Repo:      "/tmp/demo",
		Path:      "/tmp/demo",
		Files:     []FileSummary{{Path: "a.go"}},
	})
	if err != nil || lc == nil {
		t.Fatalf("ConnectLive failed: lc=%v err=%v", lc, err)
	}
	defer lc.Close()

	if err := lc.SendState(SessionInfo{SessionID: "live-1", Repo: "/tmp/demo", Path: "/tmp/demo", Title: "updated"}); err != nil {
		t.Fatalf("SendState failed: %v", err)
	}
	// Verify daemon lists the live session via CLI.
	var out, errBuf strings.Builder
	if code := RunSessionCLI(context.Background(), []string{"list", "--json"}, strings.NewReader(""), &out, &errBuf); code != 0 || !strings.Contains(out.String(), "live-1") {
		t.Fatalf("RunSessionCLI list failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := RunDaemonCLI(context.Background(), []string{"status", "--json"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), strconv.Itoa(port)) {
		t.Fatalf("RunDaemonCLI status failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	// Clean shutdown of Nil LiveClient is a no-op.
	var nilLC *LiveClient
	nilLC.Close()
	lc.Close()
	dCancel()
	if err := <-done; err != nil {
		t.Fatalf("daemon exited with error: %v", err)
	}
}
