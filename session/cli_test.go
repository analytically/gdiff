package session

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReviewPageAndSessionCLIHelpers(t *testing.T) {
	d := NewDaemon(BrokerConfig{Host: "127.0.0.1", Port: 47657, HTTPOrigin: "http://127.0.0.1:47657"}, "")
	d.RegisterStatic(&SessionInfo{
		SessionID: "web-1",
		Path:      "/tmp/repo",
		Repo:      "/tmp/repo",
		Source:    "origin/main",
		Title:     "origin/main",
		Files: []FileSummary{
			{Path: "main.go", Status: "M", Added: 1, Deleted: 1, Patch: "@@ -1 +1 @@\n-old\n+new\n"},
		},
		Comments: []Comment{
			{ID: "c1", FilePath: "main.go", Side: "new", Line: 1, Summary: "Check this", Author: "Pi", Kind: "agent"},
		},
	})

	srv := httptest.NewServer(d.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/review/web-1")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(buf.String(), "main.go") || !strings.Contains(buf.String(), "Check this") {
		t.Fatalf("unexpected review page: status=%d", resp.StatusCode)
	}

	// Test /review/ fallback redirects cleanly & unknown session renders empty state.
	resp2, err := http.Get(srv.URL + "/review/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != 200 {
		t.Fatalf("expected 200 empty state, got %d", resp2.StatusCode)
	}

	// Test Capabilities JSON.
	cResp, err := http.Get(srv.URL + CapabilitiesPath)
	if err != nil {
		t.Fatal(err)
	}
	var caps Capabilities
	_ = json.NewDecoder(cResp.Body).Decode(&caps)
	_ = cResp.Body.Close()
	if caps.Version != APIVersion || caps.AttachedSessions != 1 {
		t.Fatalf("unexpected caps: %+v", caps)
	}

	// CLI help & error validation paths.
	var out, errBuf bytes.Buffer
	if code := RunDaemonCLI(context.Background(), []string{"--help"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "GDIFF_MCP_PORT") {
		t.Fatalf("daemon --help: %d %q", code, out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := RunDaemonCLI(context.Background(), []string{"restart"}, &out, &errBuf); code != 2 {
		t.Fatalf("daemon restart without --yes: %d", code)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunSessionCLI(context.Background(), []string{"--help"}, strings.NewReader(""), &out, &errBuf); code != 0 || !strings.Contains(out.String(), "gdiff session review") {
		t.Fatalf("session --help: %d %q", code, out.String())
	}
	if code := RunSessionCLI(context.Background(), []string{"navigate", "--next-comment", "--prev-comment"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("conflicting navigate flags: %d", code)
	}
	if code := RunSessionCLI(context.Background(), []string{"comment", "apply"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("comment apply without --stdin: %d", code)
	}
	if code := RunSessionCLI(context.Background(), []string{"highlight", "add", "--file", "a.go", "--new-line", "1", "--start", "5", "--end", "2"}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("highlight invalid range: %d", code)
	}
}
