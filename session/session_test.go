package session

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestBrokerLoopbackAndHostGuard(t *testing.T) {
	t.Setenv("GDIFF_MCP_HOST", "0.0.0.0")
	t.Setenv("GDIFF_MCP_UNSAFE_ALLOW_REMOTE", "")
	if _, err := ResolveConfig(); err == nil {
		t.Fatal("expected non-loopback host to be refused")
	}
	t.Setenv("GDIFF_MCP_HOST", "127.0.0.1")
	t.Setenv("GDIFF_MCP_PORT", "49999")
	cfg, err := ResolveConfig()
	if err != nil || cfg.Port != 49999 {
		t.Fatalf("unexpected config: %+v err=%v", cfg, err)
	}
	if !IsLoopbackHost("::1") || !IsLoopbackHost("localhost") || !IsLoopbackHost("[::1]") || IsLoopbackHost("10.0.0.1") {
		t.Fatal("IsLoopbackHost mismatch")
	}

	d := NewDaemon(cfg, "secret-token")
	srv := httptest.NewServer(d.Handler())
	defer srv.Close()

	// Reject forged Host header (DNS rebinding guard).
	req, _ := http.NewRequest(http.MethodGet, srv.URL+CapabilitiesPath, nil)
	req.Host = "evil.example:80"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host, got %d", resp.StatusCode)
	}

	// Reject missing bearer token.
	apiReq, _ := http.NewRequest(http.MethodPost, srv.URL+APIPath, bytes.NewBufferString(`{"action":"list"}`))
	apiResp, err := http.DefaultClient.Do(apiReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = apiResp.Body.Close() }()
	if apiResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", apiResp.StatusCode)
	}
	var body Response
	_ = json.NewDecoder(apiResp.Body).Decode(&body)
	if body.Error != "authentication-required" {
		t.Fatalf("unexpected 401 body: %+v", body)
	}
}

func TestDaemonTokenPermissionsAndDispatch(t *testing.T) {
	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	tok, err := LoadOrCreateToken()
	if err != nil || len(tok) < 16 {
		t.Fatalf("token failed: %q err=%v", tok, err)
	}
	st, err := os.Stat(TokenPath())
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 token perms, got %o", st.Mode().Perm())
	}

	d := NewDaemon(BrokerConfig{Host: "127.0.0.1", Port: 47657, HTTPOrigin: "http://127.0.0.1:47657"}, tok)
	repo := filepath.Join(t.TempDir(), "repo")
	d.RegisterStatic(&SessionInfo{
		SessionID: "s1",
		Path:      repo,
		Repo:      repo,
		Files: []FileSummary{{
			Path:   "a.go",
			Status: "M",
			Hunks:  []HunkSummary{{Number: 1, Header: "@@ -1,3 +1,4 @@", OldStart: 1, OldCount: 3, NewStart: 1, NewCount: 4, FirstChangedSide: "new", FirstChangedLine: 2}},
		}},
	})

	// Escape outside session root rejected.
	res := d.dispatch(Request{Action: "reload", Selector: Selector{SessionID: "s1"}, ReloadArgs: []string{"diff", "--files", "/etc/passwd", "/etc/hosts"}})
	if res.OK || !strings.Contains(res.Error, "outside the initial gdiff root") {
		t.Fatalf("expected confinement error, got %+v", res)
	}

	// Comment add + reply + highlight add/clear.
	add := d.dispatch(Request{Action: "comment-add", Selector: Selector{SessionID: "s1"}, FilePath: "a.go", Side: "new", Line: 2, Summary: "Root"})
	if !add.OK {
		t.Fatalf("comment-add failed: %+v", add)
	}
	badHL := d.dispatch(Request{Action: "highlight-add", Selector: Selector{SessionID: "s1"}, FilePath: "a.go", Side: "new", Line: 2, Start: 5, End: 2})
	if badHL.OK {
		t.Fatal("expected invalid highlight range to fail")
	}
	okHL := d.dispatch(Request{Action: "highlight-add", Selector: Selector{SessionID: "s1"}, FilePath: "a.go", Side: "new", Line: 2, Start: 0, End: 3, Tone: "info"})
	if !okHL.OK {
		t.Fatalf("highlight-add failed: %+v", okHL)
	}
	if !d.dispatch(Request{Action: "highlight-clear", Selector: Selector{SessionID: "s1"}}).OK {
		t.Fatal("highlight-clear failed")
	}
}

func TestValidateReloadPathsBlocksFlagOrderBypassesAndOpenBrowserValidatesURLs(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o600)
	_ = os.Symlink(outsideFile, filepath.Join(root, "escape.txt"))

	bypasses := [][]string{
		{"diff", "/etc/passwd", "/etc/hosts", "--files"},
		{"diff", "--files", "--wrap", "/etc/passwd", "/etc/hosts"},
		{"diff", "--files", "../outside.go", "a.go"},
		{"diff", "--files", "escape.txt", "a.go"},
	}
	for _, args := range bypasses {
		if err := validateReloadPaths(root, "", args); err == nil {
			t.Fatalf("validateReloadPaths(%v) returned nil, want confinement error", args)
		}
	}

	badURLs := []string{"-aCalculator", "file:///etc/passwd", "javascript:alert(1)", "http://", ""}
	for _, u := range badURLs {
		if err := OpenBrowser(u); err == nil {
			t.Fatalf("OpenBrowser(%q) succeeded unexpectedly, want scheme/host error", u)
		}
	}
}

func TestDaemonNavigateCommentDirectionAndConcurrentDispatchRace(t *testing.T) {
	srv := httptest.NewServer(nil)
	defer srv.Close()
	cfg := BrokerConfig{
		Host:       "127.0.0.1",
		HTTPOrigin: srv.URL,
		WSOrigin:   "ws" + strings.TrimPrefix(srv.URL, "http"),
	}
	d := NewDaemon(cfg, "tok-1234567890123456")
	srv.Config.Handler = d.Handler()

	repo := t.TempDir()
	d.RegisterStatic(&SessionInfo{
		SessionID: "s-race",
		Path:      repo,
		Repo:      repo,
		Files: []FileSummary{
			{Path: "a.go", Status: "M", Hunks: []HunkSummary{{Number: 1, NewStart: 1, NewCount: 10}}},
			{Path: "b.go", Status: "M", Hunks: []HunkSummary{{Number: 1, NewStart: 1, NewCount: 10}}},
		},
	})

	// Unknown comment ID must fail instead of silently returning OK.
	if res := d.dispatch(Request{Action: "navigate", Selector: Selector{SessionID: "s-race"}, CommentID: "missing"}); res.OK {
		t.Fatalf("navigate to missing comment succeeded unexpectedly: %+v", res)
	}
	// Unanchored comment-apply without valid file must fail.
	if res := d.dispatch(Request{Action: "comment-apply", Selector: Selector{SessionID: "s-race"}, Comments: []CommentBatchItem{{Summary: "orphan"}}}); res.OK {
		t.Fatalf("comment-apply with empty filePath succeeded unexpectedly: %+v", res)
	}

	c1 := d.dispatch(Request{Action: "comment-add", Selector: Selector{SessionID: "s-race"}, FilePath: "a.go", Side: "new", Line: 2, Summary: "first"})
	c2 := d.dispatch(Request{Action: "comment-add", Selector: Selector{SessionID: "s-race"}, FilePath: "b.go", Side: "new", Line: 5, Summary: "second"})
	if !c1.OK || !c2.OK {
		t.Fatalf("comment-add setup failed: %+v %+v", c1, c2)
	}

	nav1 := d.dispatch(Request{Action: "navigate", Selector: Selector{SessionID: "s-race"}, CommentDirection: "next"})
	if !nav1.OK {
		t.Fatalf("navigate next comment failed: %+v", nav1)
	}
	resMap, _ := nav1.Data.(map[string]any)["result"].(map[string]any)
	if resMap["filePath"] != "a.go" || resMap["line"] != 2 {
		t.Fatalf("first next-comment landed on %+v, want a.go:2", resMap)
	}
	nav2 := d.dispatch(Request{Action: "navigate", Selector: Selector{SessionID: "s-race"}, CommentDirection: "next"})
	resMap2, _ := nav2.Data.(map[string]any)["result"].(map[string]any)
	if !nav2.OK || resMap2["filePath"] != "b.go" || resMap2["line"] != 5 {
		t.Fatalf("second next-comment landed on %+v, want b.go:5", resMap2)
	}
	navPrev := d.dispatch(Request{Action: "navigate", Selector: Selector{SessionID: "s-race"}, CommentDirection: "prev"})
	resPrev, _ := navPrev.Data.(map[string]any)["result"].(map[string]any)
	if !navPrev.OK || resPrev["filePath"] != "a.go" || resPrev["line"] != 2 {
		t.Fatalf("prev-comment landed on %+v, want a.go:2", resPrev)
	}

	// Drive concurrent WebSocket state updates + HTTP reads/mutations under -race.
	wsHdr := http.Header{"Authorization": []string{"Bearer tok-1234567890123456"}}
	wsConn, _, err := websocket.DefaultDialer.Dial(cfg.WSOrigin+SocketPath, wsHdr)
	if err != nil {
		t.Fatalf("dial WS: %v", err)
	}
	defer func() { _ = wsConn.Close() }()
	wsDone := make(chan struct{})
	go func() {
		defer close(wsDone)
		for range 30 {
			_ = wsConn.WriteJSON(WSMessage{
				Type:      "state",
				SessionID: "s-race",
				Session: &SessionInfo{
					SessionID: "s-race",
					Path:      repo,
					Repo:      repo,
					Files:     []FileSummary{{Path: "a.go", Status: "M"}},
				},
			})
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 40 {
			_, _ = json.Marshal(d.dispatch(Request{Action: "list"}))
			_, _ = json.Marshal(d.dispatch(Request{Action: "get", Selector: Selector{SessionID: "s-race"}}))
			_, _ = json.Marshal(d.dispatch(Request{Action: "review", Selector: Selector{SessionID: "s-race"}, IncludeNotes: true}))
		}
	}()
	for range 20 {
		add := d.dispatch(Request{Action: "comment-add", Selector: Selector{SessionID: "s-race"}, FilePath: "a.go", Side: "new", Line: 3, Summary: "tmp"})
		if add.OK {
			id, _ := add.Data.(map[string]any)["result"].(map[string]any)["commentId"].(string)
			_ = d.dispatch(Request{Action: "comment-rm", Selector: Selector{SessionID: "s-race"}, CommentID: id})
		}
	}
	<-wsDone
	<-done
}
