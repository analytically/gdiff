package session

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestDaemonWSAuthOriginAndWebBranding(t *testing.T) {
	srv := httptest.NewServer(nil)
	defer srv.Close()

	cfg := BrokerConfig{
		Host:       "127.0.0.1",
		HTTPOrigin: srv.URL,
		WSOrigin:   "ws" + strings.TrimPrefix(srv.URL, "http"),
	}
	d := NewDaemon(cfg, "secret-token")
	srv.Config.Handler = d.Handler()

	wsURL := cfg.WSOrigin + SocketPath

	// Missing token rejected with 401.
	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated WS, got err=%v resp=%v", err, resp)
	}

	// Wrong token rejected with 401.
	badHdr := http.Header{"Authorization": []string{"Bearer wrong"}}
	_, resp, err = websocket.DefaultDialer.Dial(wsURL, badHdr)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong WS token, got err=%v resp=%v", err, resp)
	}

	// Mismatched localhost Origin rejected with 403 even with valid token.
	evilHdr := http.Header{
		"Authorization": []string{"Bearer secret-token"},
		"Origin":        []string{"http://127.0.0.1:9999"},
	}
	_, resp, err = websocket.DefaultDialer.Dial(wsURL, evilHdr)
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for mismatched Origin, got err=%v resp=%v", err, resp)
	}

	// Valid token with no Origin succeeds.
	okHdr := http.Header{"Authorization": []string{"Bearer secret-token"}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, okHdr)
	if err != nil {
		t.Fatalf("expected valid WS connection, got %v", err)
	}
	_ = conn.Close()

	// Embedded review page requires authentication when daemon has a token.
	d.RegisterStatic(&SessionInfo{
		SessionID: "s1",
		Title:     "demo",
		Files:     []FileSummary{{Path: "a.go", Status: "M<img src=x>", Patch: "+secretLine"}},
	})
	unauth := httptest.NewRecorder()
	d.Handler().ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/review/s1", nil))
	if unauth.Code != http.StatusUnauthorized || strings.Contains(unauth.Body.String(), "secretLine") {
		t.Fatalf("expected 401 and no leaked patch for unauthenticated /review/s1, got %d:\n%s", unauth.Code, unauth.Body.String())
	}
	unauthRoot := httptest.NewRecorder()
	d.Handler().ServeHTTP(unauthRoot, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/review/", nil))
	if unauthRoot.Code != http.StatusUnauthorized && unauthRoot.Code != http.StatusNotFound {
		t.Fatalf("expected 401/404 for unauthenticated /review/, got %d", unauthRoot.Code)
	}

	// Token query exchanges into an HttpOnly cookie and redirects cleanly without token in URL.
	exch := httptest.NewRecorder()
	d.Handler().ServeHTTP(exch, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/review/s1?token=secret-token", nil))
	if exch.Code != http.StatusSeeOther || exch.Header().Get("Location") != "/review/s1" {
		t.Fatalf("expected 303 redirect to /review/s1 stripping token, got %d loc=%q", exch.Code, exch.Header().Get("Location"))
	}
	cookies := exch.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly session cookie, got %+v", cookies)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/review/s1", nil)
	req.AddCookie(cookies[0])
	d.Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "<title>gdiff") || !strings.Contains(body, "esc(f.status") {
		t.Fatalf("expected authenticated 200 gdiff review page, got %d:\n%s", rec.Code, body)
	}

	// Authenticated bare /review/ must never auto-dump an arbitrary session's patch.
	bareRec := httptest.NewRecorder()
	bareReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/review/", nil)
	bareReq.AddCookie(cookies[0])
	d.Handler().ServeHTTP(bareRec, bareReq)
	if strings.Contains(bareRec.Body.String(), "secretLine") {
		t.Fatalf("bare /review/ leaked active session patch without explicit session ID")
	}
}
