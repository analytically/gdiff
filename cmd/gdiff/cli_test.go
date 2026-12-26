package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/analytically/gdiff/agent/session"
	"github.com/analytically/gdiff/core/version"
	"github.com/gorilla/websocket"
)

func gdiffBin(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gdiff")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build gdiff: %v\n%s", err, out)
	}
	return bin
}

func runCmd(t *testing.T, cwd string, env []string, stdin string, name string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = append(os.Environ(), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec %s %v: %v", name, args, err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func createGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	env := []string{
		"GIT_AUTHOR_NAME=Ada Lovelace",
		"GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Ada Lovelace",
		"GIT_COMMITTER_EMAIL=ada@example.com",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
	}
	if code, _, stderr := runCmd(t, dir, env, "", "git", "init", "-qb", "main"); code != 0 {
		t.Fatalf("git init: %s", stderr)
	}
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCmd(t, dir, env, "", "git", "add", "file.txt")
	if code, _, stderr := runCmd(t, dir, env, "", "git", "commit", "-qm", "First commit"); code != 0 {
		t.Fatalf("git commit 1: %s", stderr)
	}
	env2 := []string{
		"GIT_AUTHOR_NAME=Ada Lovelace",
		"GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Ada Lovelace",
		"GIT_COMMITTER_EMAIL=ada@example.com",
		"GIT_AUTHOR_DATE=2026-01-02T00:00:00Z",
		"GIT_COMMITTER_DATE=2026-01-02T00:00:00Z",
	}
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCmd(t, dir, env2, "", "git", "commit", "-qa", "-m", "Second commit", "-m", "A detailed body.")
	runCmd(t, dir, env2, "", "git", "tag", "v1.0.0")
	runCmd(t, dir, env2, "", "git", "tag", "-a", "v1.0.0-annotated", "-m", "release")
	return dir
}

func TestEntrypointContracts(t *testing.T) {
	bin := gdiffBin(t)

	// Bare gdiff prints standard help without terminal takeover.
	code, stdout, stderr := runCmd(t, "", nil, "", bin)
	if code != 0 || stderr != "" {
		t.Fatalf("bare gdiff: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{
		"Usage:", "gdiff diff", "gdiff show", "gdiff <target|range>", "Global options:", "Common review options:",
		"Git diff options:", "Notes:",
		"gdiff pager", "gdiff session <subcommand>", "gdiff skill path", "gdiff daemon serve",
		"gdiff update [version]",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("bare help missing %q", want)
		}
	}
	for _, forbid := range []string{"hunk mcp serve", "hunk git", "--watch", "--no-watch", "\x1b[?1049h"} {
		if strings.Contains(stdout, forbid) {
			t.Errorf("bare help unexpectedly contains %q", forbid)
		}
	}

	// Version is 1.0.0.
	code, stdout, _ = runCmd(t, "", nil, "", bin, "--version")
	if code != 0 || strings.TrimSpace(stdout) != version.Version {
		t.Fatalf("version: code=%d out=%q want=%q", code, stdout, version.Version)
	}

	// Subcommand helps emit no terminal takeover sequences.
	for _, args := range [][]string{
		{"daemon", "--help"},
		{"daemon", "status", "--help"},
		{"daemon", "restart", "--help"},
		{"session", "--help"},
		{"update", "--help"},
		{"feedback", "--help"},
		{"status", "--help"},
		{"log", "--help"},
		{"open", "--help"},
		{"diff", "--help"},
		{"show", "--help"},
		{"patch", "--help"},
		{"pager", "--help"},
		{"gh", "--help"},
		{"stash", "--help"},
		{"markup", "--help"},
		{"skill", "--help"},
		{"extension", "--help"},
		{"completion", "--help"},
	} {
		code, out, errOut := runCmd(t, "", nil, "", bin, args...)
		if code != 0 || errOut != "" || strings.Contains(out, "\x1b[?1049h") {
			t.Errorf("help %v: code=%d err=%q", args, code, errOut)
		}
	}
}

func TestUpdateContract(t *testing.T) {
	bin := gdiffBin(t)
	cases := []struct {
		args    []string
		source  string
		code    int
		wantOut string
		wantErr string
	}{
		{[]string{}, "nix", 1, "Update it through your Nix configuration", ""},
		{[]string{}, "mise", 1, "Run `mise up gdiff` to update it.", ""},
		{[]string{}, "dev", 1, "Run `go install github.com/analytically/gdiff/cmd/gdiff@latest` to update it.", ""},
		{[]string{"--check"}, "dev", 0, "(installed with a local source build)", ""},
		{[]string{"--method", "apt"}, "dev", 1, "", "Unknown update method: apt"},
		{[]string{"--method", "curl", "not-a-version"}, "dev", 1, "", "Invalid version: not-a-version"},
		{[]string{"--not-a-real-flag"}, "dev", 1, "", "--not-a-real-flag"},
	}
	for _, tc := range cases {
		env := []string{"GDIFF_INSTALL_SOURCE=" + tc.source}
		code, out, errOut := runCmd(t, "", env, "", bin, append([]string{"update"}, tc.args...)...)
		if code != tc.code {
			t.Errorf("update %v (%s): code=%d want=%d out=%q err=%q", tc.args, tc.source, code, tc.code, out, errOut)
		}
		if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
			t.Errorf("update %v: stdout=%q missing %q", tc.args, out, tc.wantOut)
		}
		if tc.wantErr != "" && !strings.Contains(errOut, tc.wantErr) {
			t.Errorf("update %v: stderr=%q missing %q", tc.args, errOut, tc.wantErr)
		}
	}
}

func TestFeedbackContract(t *testing.T) {
	bin := gdiffBin(t)
	cfgHome := t.TempDir()
	stateHome := t.TempDir()
	env := []string{"XDG_CONFIG_HOME=" + cfgHome, "XDG_STATE_HOME=" + stateHome}

	// --dry-run --json
	code, out, _ := runCmd(t, "", env, "", bin, "feedback", "--dry-run", "--json", "Resize", "loses", "my", "place")
	if code != 0 {
		t.Fatalf("dry-run json failed: %d %s", code, out)
	}
	var res struct {
		Sent    bool   `json:"sent"`
		Reason  string `json:"reason"`
		Payload struct {
			Message string            `json:"message"`
			Source  string            `json:"source"`
			Tags    map[string]string `json:"tags"`
		} `json:"payload"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Sent || res.Reason != "dry-run" || res.Payload.Message != "Resize loses my place" || res.Payload.Source != "tui" || res.Payload.Tags["surface"] != "cli" {
		t.Fatalf("unexpected feedback json: %+v", res)
	}

	// --dry-run text disclosure
	code, out, _ = runCmd(t, "", env, "", bin, "feedback", "--dry-run", "hello")
	if code != 0 || !strings.Contains(out, "github.com/analytically/gdiff/issues") || !strings.Contains(out, "a random ID to avoid duplicate retries") || !strings.Contains(out, "Dry run: nothing was sent.") {
		t.Fatalf("dry-run text unexpected: code=%d out=%q", code, out)
	}

	// --dry-run without message -> 2
	code, _, errOut := runCmd(t, "", env, "", bin, "feedback", "--dry-run")
	if code != 2 || !strings.Contains(errOut, "--dry-run needs a message") {
		t.Fatalf("dry-run empty: code=%d err=%q", code, errOut)
	}

	// Refuses non-TTY piped confirm
	code, out, errOut = runCmd(t, "", env, "y\nPiped message\n", bin, "feedback", "--file", "-")
	if code != 2 || !strings.Contains(errOut, "gdiff feedback needs confirmation") || strings.Contains(out, "Sent.") {
		t.Fatalf("piped feedback: code=%d out=%q err=%q", code, out, errOut)
	}

	// No message and no terminal -> 2
	code, _, errOut = runCmd(t, "", env, "", bin, "feedback")
	if code != 2 || !strings.Contains(errOut, "needs a message without a terminal") {
		t.Fatalf("empty feedback: code=%d err=%q", code, errOut)
	}

	// Duplicate message source -> 1
	code, _, errOut = runCmd(t, "", env, "", bin, "feedback", "hi", "--message", "there")
	if code != 1 || !strings.Contains(errOut, "Pass the feedback message one way") {
		t.Fatalf("dup feedback: code=%d err=%q", code, errOut)
	}

	// Disabled by config -> 2
	_ = os.MkdirAll(filepath.Join(cfgHome, "gdiff"), 0o755)
	_ = os.WriteFile(filepath.Join(cfgHome, "gdiff", "config.toml"), []byte("[feedback]\nenabled = false\n"), 0o644)
	code, out, errOut = runCmd(t, "", env, "", bin, "feedback", "--dry-run", "hello")
	if code != 2 || !strings.Contains(errOut, "Feedback is disabled by configuration") || out != "" {
		t.Fatalf("disabled feedback: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestStatusContract(t *testing.T) {
	bin := gdiffBin(t)
	repo := createGitRepo(t)
	env := []string{"XDG_CONFIG_HOME=" + t.TempDir()}

	_ = os.WriteFile(filepath.Join(repo, "file.txt"), []byte("modified\n"), 0o644)
	idxBefore, _ := os.Stat(filepath.Join(repo, ".git", "index"))

	code, out, errOut := runCmd(t, repo, env, "", bin, "status", "--json", "--no-extensions", "--color", "always")
	if code != 0 || errOut != "" || strings.Contains(out, "\x1b") {
		t.Fatalf("status --json: code=%d err=%q out=%q", code, errOut, out)
	}
	var snap struct {
		SchemaVersion    int `json:"schemaVersion"`
		ChangedPathCount int `json:"changedPathCount"`
		Paths            []struct {
			Path     string `json:"path"`
			Index    string `json:"index"`
			Worktree string `json:"worktree"`
		} `json:"paths"`
		Siblings struct {
			State string `json:"state"`
		} `json:"siblings"`
	}
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.SchemaVersion != 1 || snap.ChangedPathCount != 1 || len(snap.Paths) != 1 ||
		snap.Paths[0].Path != "file.txt" || snap.Paths[0].Index != "unchanged" ||
		snap.Paths[0].Worktree != "modified" || snap.Siblings.State != "ready" {
		t.Fatalf("unexpected status json: %+v", snap)
	}
	idxAfter, _ := os.Stat(filepath.Join(repo, ".git", "index"))
	if !idxAfter.ModTime().Equal(idxBefore.ModTime()) {
		t.Fatalf("status touched .git/index mtime")
	}

	code, out, _ = runCmd(t, repo, env, "", bin, "status", "--no-extensions")
	if code != 0 || !strings.Contains(out, "1 changed path") || !strings.Contains(out, "Other worktrees") || strings.Contains(out, "\x1b") {
		t.Fatalf("status text: code=%d out=%q", code, out)
	}

	// Outside repo error
	outside := t.TempDir()
	code, out, errOut = runCmd(t, outside, env, "", bin, "status", "--json")
	if code != 1 || !strings.Contains(errOut, "not a git repository") || out != "" {
		t.Fatalf("outside status: code=%d out=%q err=%q", code, out, errOut)
	}

	// Bare repo error
	runCmd(t, outside, env, "", "git", "init", "--bare", "-q")
	code, _, errOut = runCmd(t, outside, env, "", bin, "status")
	if code != 1 || !strings.Contains(errOut, "bare") {
		t.Fatalf("bare status: code=%d err=%q", code, errOut)
	}

	// Unsupported provider error
	code, _, errOut = runCmd(t, repo, env, "", bin, "status", "--vcs", "jj")
	if code != 1 || !strings.Contains(errOut, "does not support workspace status") {
		t.Fatalf("jj status: code=%d err=%q", code, errOut)
	}

	// Sanity check diff/show/log --static exit 0
	for _, args := range [][]string{{"diff", "--no-extensions"}, {"show", "--no-extensions"}, {"log", "--static", "--no-extensions"}} {
		code, _, errOut = runCmd(t, repo, env, "", bin, args...)
		if code != 0 {
			t.Errorf("%v failed: code=%d err=%q", args, code, errOut)
		}
	}
}

func TestLogContract(t *testing.T) {
	bin := gdiffBin(t)
	repo := createGitRepo(t)
	env := []string{"XDG_CONFIG_HOME=" + t.TempDir()}

	code, out, errOut := runCmd(t, repo, env, "", bin, "log", "--color", "never")
	if code != 0 || errOut != "" || strings.Contains(out, "\x1b") {
		t.Fatalf("log: code=%d err=%q", code, errOut)
	}
	for _, want := range []string{
		"Second commit", "First commit", "A detailed body.",
		"Author: Ada Lovelace <ada@example.com>", "Date:   2026-01-02 00:00:00Z",
		"tag: v1.0.0", "tag: v1.0.0-annotated",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q in:\n%s", want, out)
		}
	}
	if !regexp.MustCompile(`commit [0-9a-f]{40} \(HEAD -> `).MatchString(out) {
		t.Errorf("log missing commit header in:\n%s", out)
	}

	code, out, _ = runCmd(t, repo, env, "", bin, "log", "--oneline", "--theme", "catppuccin-mocha", "--color", "always", "-n", "1")
	if code != 0 || !strings.Contains(out, "Second commit") || strings.Contains(out, "Author:") || !strings.Contains(out, "\x1b[38;2;") {
		t.Fatalf("log --oneline failed: code=%d out=%q", code, out)
	}
}

func TestPagerPipeFullDelivery(t *testing.T) {
	bin := gdiffBin(t)
	var b strings.Builder
	for i := 0; i < 6000; i++ {
		fmt.Fprintf(&b, "commit %08d some subject line for padding\n", i)
	}
	doc := b.String()
	if len(doc) <= 65536*3 {
		t.Fatal("document too small")
	}

	for _, termVal := range []string{"dumb", "xterm-256color"} {
		env := []string{
			"TERM=" + termVal,
			"GIT_PAGER=gdiff pager",
			"GDIFF_MCP_DISABLE=1",
			"XDG_CONFIG_HOME=" + t.TempDir(),
		}
		code, out, errOut := runCmd(t, "", env, doc, bin, "--", "pager")
		if code != 0 || errOut != "" || out != doc {
			t.Fatalf("pager (%s): code=%d len=%d want=%d err=%q", termVal, code, len(out), len(doc), errOut)
		}
	}
}

func TestShellCompletionsSyntax(t *testing.T) {
	bin := gdiffBin(t)
	for _, shell := range []string{"bash", "zsh"} {
		code, script, errOut := runCmd(t, "", nil, "", bin, "completion", shell)
		if code != 0 || errOut != "" || len(script) < 200 {
			t.Fatalf("completion %s: code=%d err=%q len=%d", shell, code, errOut, len(script))
		}
		if _, err := exec.LookPath(shell); err == nil {
			f := filepath.Join(t.TempDir(), "comp."+shell)
			_ = os.WriteFile(f, []byte(script), 0o644)
			cc, _, cerr := runCmd(t, "", nil, "", shell, "-n", f)
			if cc != 0 {
				t.Fatalf("%s -n rejected completion script: %s", shell, cerr)
			}
		}
	}
}

func TestMarkupAndSkillsAndExtensions(t *testing.T) {
	bin := gdiffBin(t)
	cfgHome := t.TempDir()
	stateHome := t.TempDir()
	env := []string{"XDG_CONFIG_HOME=" + cfgHome, "XDG_STATE_HOME=" + stateHome}

	// STML markup render --json
	code, out, _ := runCmd(t, "", env, `<box title="Check"><badge tone="ok">PASS</badge><unknown>hi</unknown></box>`, bin, "markup", "render", "-", "--width", "40", "--color", "never", "--json")
	if code != 0 {
		t.Fatalf("markup render failed: %s", out)
	}
	var mres struct {
		Width int      `json:"width"`
		Lines []string `json:"lines"`
		Notes []string `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &mres); err != nil {
		t.Fatal(err)
	}
	if mres.Width != 40 || len(mres.Lines) < 3 || len(mres.Notes) == 0 {
		t.Fatalf("unexpected markup result: %+v", mres)
	}

	// Skills show & path
	code, out, _ = runCmd(t, "", env, "", bin, "skill", "show", "review")
	if code != 0 || !strings.Contains(out, "gdiff Review") {
		t.Fatalf("skill show review failed: code=%d", code)
	}
	code, p, _ := runCmd(t, "", env, "", bin, "skill", "path", "review")
	if code != 0 {
		t.Fatalf("skill path review failed")
	}
	if _, err := os.Stat(strings.TrimSpace(p)); err != nil {
		t.Fatalf("skill path does not exist: %q: %v", p, err)
	}

	// Local extension install / list / remove
	extDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(extDir, "package.json"), []byte(`{"name":"demo","version":"1.2.3"}`), 0o644)
	code, _, errOut := runCmd(t, "", env, "", bin, "extension", "install", extDir)
	if code != 0 {
		t.Fatalf("extension install failed: %s", errOut)
	}
	code, out, _ = runCmd(t, "", env, "", bin, "ext", "list")
	if code != 0 || !strings.Contains(out, "1.2.3") {
		t.Fatalf("ext list failed: code=%d out=%q", code, out)
	}
	code, _, errOut = runCmd(t, "", env, "", bin, "extension", "remove", filepath.Base(extDir))
	if code != 0 {
		t.Fatalf("extension remove failed: %s", errOut)
	}
}

func TestDaemonAndSessionE2E(t *testing.T) {
	bin := gdiffBin(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	rtDir := t.TempDir()
	env := []string{
		fmt.Sprintf("GDIFF_MCP_PORT=%d", port),
		"XDG_RUNTIME_DIR=" + rtDir,
		"XDG_CONFIG_HOME=" + t.TempDir(),
	}
	t.Setenv("GDIFF_MCP_PORT", fmt.Sprintf("%d", port))
	t.Setenv("XDG_RUNTIME_DIR", rtDir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg, err := session.ResolveConfig()
	if err != nil {
		t.Fatal(err)
	}
	tok, err := session.LoadOrCreateToken()
	if err != nil {
		t.Fatal(err)
	}
	d := session.NewDaemon(cfg, tok)
	go func() { _ = d.Serve(ctx) }()

	// Wait for capabilities endpoint.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(cfg.HTTPOrigin + session.CapabilitiesPath)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Register a live WebSocket session with the daemon bearer token.
	wsHdr := http.Header{"Authorization": []string{"Bearer " + tok}}
	conn, _, err := websocket.DefaultDialer.Dial(cfg.WSOrigin+session.SocketPath, wsHdr)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	repo := filepath.Join(t.TempDir(), "myrepo")
	info := &session.SessionInfo{
		SessionID: "test-1",
		Path:      repo,
		Repo:      repo,
		Source:    "diff",
		Files: []session.FileSummary{
			{Path: "README.md", Status: "M", Added: 2, Deleted: 1, Patch: "@@ -1 +1 @@\n-old\n+new\n"},
		},
	}
	if err := conn.WriteJSON(session.WSMessage{Type: "register", SessionID: "test-1", Session: info}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)

	// session list --json
	code, out, errOut := runCmd(t, "", env, "", bin, "session", "list", "--json")
	if code != 0 || !strings.Contains(out, "test-1") {
		t.Fatalf("session list: code=%d out=%q err=%q", code, out, errOut)
	}

	// session review --include-patch --json
	code, out, errOut = runCmd(t, "", env, "", bin, "session", "review", "--repo", repo, "--include-patch", "--json")
	if code != 0 || !strings.Contains(out, "README.md") || !strings.Contains(out, "+new") {
		t.Fatalf("session review: code=%d out=%q err=%q", code, out, errOut)
	}

	// session comment add / list / apply / rm / clear
	code, out, errOut = runCmd(t, "", env, "", bin, "session", "comment", "add", "--repo", repo, "--file", "README.md", "--new-line", "1", "--summary", "Tighten wording", "--json")
	if code != 0 || !strings.Contains(out, "Tighten wording") {
		t.Fatalf("comment add: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCmd(t, "", env, `{"comments":[{"filePath":"README.md","newLine":1,"summary":"Batch note"}]}`, bin, "session", "comment", "apply", "--repo", repo, "--stdin", "--json")
	if code != 0 || !strings.Contains(out, "Batch note") {
		t.Fatalf("comment apply: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCmd(t, "", env, "", bin, "session", "comment", "list", "--repo", repo, "--json")
	if code != 0 || !strings.Contains(out, "Batch note") {
		t.Fatalf("comment list: code=%d out=%q err=%q", code, out, errOut)
	}

	// session highlight add (invalid range rejected, valid succeeds)
	code, _, errOut = runCmd(t, "", env, "", bin, "session", "highlight", "add", "--repo", repo, "--file", "README.md", "--new-line", "1", "--start", "5", "--end", "2")
	if code != 2 || !strings.Contains(errOut, "greater than --start") {
		t.Fatalf("invalid highlight: code=%d err=%q", code, errOut)
	}
	code, out, errOut = runCmd(t, "", env, "", bin, "session", "highlight", "add", "--repo", repo, "--file", "README.md", "--new-line", "1", "--start", "0", "--end", "3", "--tone", "warning", "--json")
	if code != 0 || !strings.Contains(out, "warning") {
		t.Fatalf("highlight add: code=%d out=%q err=%q", code, out, errOut)
	}

	// session open --no-open & verify HTML review page requires auth and serves via capability URL
	code, out, errOut = runCmd(t, "", env, "", bin, "session", "open", "--repo", repo, "--no-open", "--json")
	if code != 0 || !strings.Contains(out, "/review/test-1") {
		t.Fatalf("session open: code=%d out=%q err=%q", code, out, errOut)
	}
	unauthResp, err := http.Get(cfg.HTTPOrigin + "/review/test-1")
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /review/test-1, got %d", unauthResp.StatusCode)
	}
	var openPayload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(out), &openPayload); err != nil || openPayload.URL == "" {
		t.Fatalf("parse session open JSON %q: %v", out, err)
	}
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	pageResp, err := browser.Get(openPayload.URL)
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(pageResp.Body)
	_ = pageResp.Body.Close()
	if pageResp.StatusCode != 200 || !strings.Contains(string(pageBody), "README.md") {
		t.Fatalf("review page invalid: status=%d", pageResp.StatusCode)
	}

	// daemon status --json
	code, out, errOut = runCmd(t, "", env, "", bin, "daemon", "status", "--json")
	if code != 0 || !strings.Contains(out, `"running": true`) {
		t.Fatalf("daemon status: code=%d out=%q err=%q", code, out, errOut)
	}

	// Clear comments requires --yes
	code, _, _ = runCmd(t, "", env, "", bin, "session", "comment", "clear", "--repo", repo)
	if code != 2 {
		t.Fatalf("comment clear without --yes should fail with 2, got %d", code)
	}
	code, _, errOut = runCmd(t, "", env, "", bin, "session", "comment", "clear", "--repo", repo, "--all", "--yes")
	if code != 0 {
		t.Fatalf("comment clear --yes failed: %s", errOut)
	}
}

func TestNonInteractiveAndPatchContracts(t *testing.T) {
	bin := gdiffBin(t)
	dir := t.TempDir()
	before := filepath.Join(dir, "before.ts")
	after := filepath.Join(dir, "after.ts")
	shared := strings.Repeat("x", 130)
	_ = os.WriteFile(before, []byte(`export const value = "`+shared+"OLDTAIL\";\n"), 0o644)
	_ = os.WriteFile(after, []byte(`export const value = "`+shared+"NEWTAIL\";\n"), 0o644)

	cfgHome := t.TempDir()
	env := []string{"XDG_CONFIG_HOME=" + cfgHome, "GDIFF_MCP_DISABLE=1"}

	// Static non-TTY diff does not truncate long lines in split mode and emits no ANSI.
	code, out, errOut := runCmd(t, "", env, "", bin, "diff", "--files", before, after, "--mode", "split")
	if code != 0 || errOut != "" || strings.Contains(out, "\x1b") {
		t.Fatalf("non-tty diff: code=%d err=%q", code, errOut)
	}
	if !strings.Contains(out, "after.ts modified +1 -1") || !strings.Contains(out, "OLDTAIL") || !strings.Contains(out, "NEWTAIL") {
		t.Fatalf("unexpected static diff output:\n%s", out)
	}

	// --watch / --no-watch flags are removed (watching is always enabled).
	for _, flag := range []string{"--watch", "--no-watch"} {
		code, _, errOut = runCmd(t, "", env, "", bin, "diff", "--files", before, after, flag)
		if code != 1 || !strings.Contains(errOut, "unknown option") {
			t.Fatalf("expected %s rejected as unknown option: code=%d err=%q", flag, code, errOut)
		}
	}

	// Branch, remote ref, tag, and range work directly as first argument (e.g. `gdiff origin/main`).
	refRepo := createGitRepo(t)
	runCmd(t, refRepo, nil, "", "git", "checkout", "-qb", "feature")
	_ = os.WriteFile(filepath.Join(refRepo, "file.txt"), []byte("three\n"), 0o644)
	envFeat := []string{
		"GIT_AUTHOR_NAME=Ada Lovelace", "GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Ada Lovelace", "GIT_COMMITTER_EMAIL=ada@example.com",
		"GIT_AUTHOR_DATE=2026-01-03T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-03T00:00:00Z",
	}
	runCmd(t, refRepo, envFeat, "", "git", "commit", "-qa", "-m", "Third commit")
	runCmd(t, refRepo, nil, "", "git", "update-ref", "refs/remotes/origin/main", "main")

	for _, firstArg := range []string{"origin/main", "main", "HEAD~1", "main..HEAD"} {
		code, out, errOut = runCmd(t, refRepo, env, "", bin, firstArg)
		if code != 0 || errOut != "" || !strings.Contains(out, "file.txt modified") || !strings.Contains(out, "+three") {
			t.Fatalf("gdiff %s: code=%d err=%q out=%q", firstArg, code, errOut, out)
		}
	}
	code, _, errOut = runCmd(t, refRepo, env, "", bin, "definitely-not-a-ref")
	if code != 1 || !strings.Contains(errOut, "Unknown command: definitely-not-a-ref") {
		t.Fatalf("unknown cmd: code=%d err=%q", code, errOut)
	}

	// Built-in theme collision emits warning to stderr.
	_ = os.MkdirAll(filepath.Join(cfgHome, "gdiff"), 0o755)
	_ = os.WriteFile(filepath.Join(cfgHome, "gdiff", "config.toml"), []byte("[themes.dracula]\nbase = \"nord\"\n"), 0o644)
	code, out, errOut = runCmd(t, "", env, "", bin, "diff", "--files", before, after)
	if code != 0 || !strings.Contains(out, "after.ts modified +1 -1") || !strings.Contains(errOut, `gdiff: warning: Skipped theme "dracula" from config`) {
		t.Fatalf("theme warning: code=%d err=%q", code, errOut)
	}

	// Invalid nonempty patch stdin & file rejected without terminal takeover.
	cleanEnv := []string{"XDG_CONFIG_HOME=" + t.TempDir(), "GDIFF_MCP_DISABLE=1"}
	code, out, errOut = runCmd(t, "", cleanEnv, "not a patch\n", bin, "patch", "--no-extensions")
	if code != 1 || !strings.Contains(errOut, "No recognizable file changes in patch input (stdin patch)") || !strings.Contains(errOut, "check the command producing the patch") || strings.Contains(out, "\x1b[?1049h") {
		t.Fatalf("invalid patch stdin: code=%d err=%q", code, errOut)
	}
	badFile := filepath.Join(dir, "invalid.patch")
	_ = os.WriteFile(badFile, []byte("not a patch\n"), 0o644)
	code, _, errOut = runCmd(t, "", cleanEnv, "", bin, "patch", badFile, "--no-extensions")
	if code != 1 || !strings.Contains(errOut, "No recognizable file changes in patch input") || !strings.Contains(errOut, "invalid.patch") {
		t.Fatalf("invalid patch file: code=%d err=%q", code, errOut)
	}

	// Empty patch stdin succeeds cleanly.
	code, _, errOut = runCmd(t, "", cleanEnv, "", bin, "patch", "--no-extensions")
	if code != 0 || errOut != "" {
		t.Fatalf("empty patch stdin: code=%d err=%q", code, errOut)
	}

	// Mail-enveloped patch succeeds and prints static output.
	mail := "From 0123456789 Mon Sep 17 00:00:00 2001\nSubject: [PATCH] Update\n\ndiff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-before\n+after\n"
	code, out, errOut = runCmd(t, "", cleanEnv, mail, bin, "patch", "--no-extensions")
	if code != 0 || errOut != "" || !strings.Contains(out, "after") {
		t.Fatalf("mail patch: code=%d err=%q out=%q", code, errOut, out)
	}

	// log -n 0 is silent; non-repo exits 1 with "not a git repository".
	repo := createGitRepo(t)
	code, out, errOut = runCmd(t, repo, cleanEnv, "", bin, "log", "-n", "0")
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("log -n 0: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCmd(t, repo, cleanEnv, "", bin, "log", "-n", "1", "--ascii", "--color", "always", "--", "file.txt")
	if code != 0 || !strings.Contains(regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(out, ""), "*  commit") {
		t.Fatalf("log --ascii: code=%d out=%q err=%q", code, out, errOut)
	}
	outside := t.TempDir()
	code, out, errOut = runCmd(t, outside, cleanEnv, "", bin, "log")
	if code != 1 || !strings.Contains(errOut, "not a git repository") || strings.Contains(out, "\x1b") {
		t.Fatalf("log outside repo: code=%d err=%q", code, errOut)
	}
}

func TestCLIRangeSubdirWhitespaceAnsiLogResumeAndRejectFlags(t *testing.T) {
	bin := gdiffBin(t)
	repo := createGitRepo(t)
	stateHome := t.TempDir()
	cfgHome := t.TempDir()
	env := []string{
		"XDG_CONFIG_HOME=" + cfgHome,
		"XDG_STATE_HOME=" + stateHome,
		"GDIFF_MCP_DISABLE=1",
	}

	// 1. ANSI-colored git diff piped to `gdiff patch` must strip ANSI and parse cleanly.
	ansiPatch := "\x1b[1mdiff --git a/a.txt b/a.txt\x1b[m\n\x1b[1m--- a/a.txt\x1b[m\n\x1b[1m+++ b/a.txt\x1b[m\n\x1b[36m@@ -1 +1 @@\x1b[m\n\x1b[31m-old\x1b[m\n\x1b[32m+new\x1b[m\n"
	code, out, errOut := runCmd(t, "", env, ansiPatch, bin, "patch", "--no-extensions")
	if code != 0 || !strings.Contains(out, "a.txt modified +1 -1") || !strings.Contains(out, "+new") {
		t.Fatalf("ANSI patch failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 2. Single-arg range `HEAD~1..HEAD` and `HEAD~1...HEAD` must not include dirty untracked files.
	if err := os.WriteFile(filepath.Join(repo, "untracked_noise.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, rng := range []string{"HEAD~1..HEAD", "HEAD~1...HEAD"} {
		code, out, errOut = runCmd(t, repo, env, "", bin, "diff", rng, "--no-extensions")
		if code != 0 || strings.Contains(out, "untracked_noise.txt") || !strings.Contains(out, "file.txt modified") {
			t.Fatalf("diff %s polluted by untracked working tree: code=%d out=%q err=%q", rng, code, out, errOut)
		}
	}
	_ = os.Remove(filepath.Join(repo, "untracked_noise.txt"))

	// 3. Subdirectory relative `-- <pathspec>` must rebase to repo root.
	subDir := filepath.Join(repo, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitEnv := append(env,
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=a@b",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=a@b",
	)
	_ = os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("v1\n"), 0o644)
	runCmd(t, repo, gitEnv, "", "git", "add", "sub/nested.txt")
	runCmd(t, repo, gitEnv, "", "git", "commit", "-qm", "add nested")
	_ = os.WriteFile(filepath.Join(repo, "file.txt"), []byte("top-change\n"), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("v2\n"), 0o644)

	code, out, errOut = runCmd(t, subDir, env, "", bin, "diff", "--no-extensions", "--", "nested.txt")
	if code != 0 || !strings.Contains(out, "sub/nested.txt") || strings.Contains(out, "file.txt") {
		t.Fatalf("subdir pathspec failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. `--no-ignore-whitespace` must override persisted `ignoreMode = "whitespace"`.
	_ = os.WriteFile(filepath.Join(repo, "file.txt"), []byte("  two\n"), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("v1\n"), 0o644)
	prefsDir := filepath.Join(stateHome, "gdiff")
	_ = os.MkdirAll(prefsDir, 0o700)
	_ = os.WriteFile(filepath.Join(prefsDir, "preferences.json"), []byte(`{"ignoreMode":"whitespace"}`), 0o600)

	code, out, errOut = runCmd(t, repo, env, "", bin, "diff", "--no-ignore-whitespace", "--no-extensions", "--", "file.txt")
	if code != 0 || !strings.Contains(out, "+  two") {
		t.Fatalf("--no-ignore-whitespace failed to override persisted ignoreMode: code=%d out=%q err=%q", code, out, errOut)
	}

	// 5. Reject `-`-prefixed commit refs in `reviews approve` and `send --commit`.
	code, _, errOut = runCmd(t, repo, env, "", bin, "reviews", "approve", "--bad-ref")
	if code == 0 || !strings.Contains(strings.ToLower(errOut), "invalid") {
		t.Fatalf("expected reviews approve --bad-ref to fail, code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCmd(t, repo, env, "", bin, "send", "--commit", "-bad-ref", "hello")
	if code == 0 || !strings.Contains(strings.ToLower(errOut), "invalid") {
		t.Fatalf("expected send --commit -bad-ref to fail, code=%d err=%q", code, errOut)
	}

	// 6. `log --max-count=1 --format=compact --color=never` and invalid `-n abc`.
	code, out, errOut = runCmd(t, repo, env, "", bin, "log", "--max-count=1", "--format=compact", "--color=never")
	if code != 0 || strings.Count(strings.TrimSpace(out), "\n") != 0 || !strings.Contains(out, "add nested") {
		t.Fatalf("log --max-count=1 --format=compact failed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, errOut = runCmd(t, repo, env, "", bin, "log", "-n", "abc")
	if code == 0 {
		t.Fatalf("expected log -n abc to fail, err=%q", errOut)
	}

	// 7. `resume` rejects recursive self-resume and missing repoDir.
	resumeDir := filepath.Join(stateHome, "gdiff", "resume")
	_ = os.MkdirAll(resumeDir, 0o700)
	_ = os.WriteFile(filepath.Join(resumeDir, "selfloop.json"), []byte(`{"sessionId":"selfloop","command":"resume","args":["selfloop"]}`), 0o600)
	code, _, errOut = runCmd(t, repo, env, "", bin, "resume", "selfloop")
	if code == 0 {
		t.Fatalf("expected self-referential resume to fail, err=%q", errOut)
	}
	_ = os.WriteFile(filepath.Join(resumeDir, "badrepo.json"), []byte(`{"sessionId":"badrepo","repoDir":"/nonexistent/gdiff/repo/path","command":"diff"}`), 0o600)
	code, _, errOut = runCmd(t, repo, env, "", bin, "resume", "badrepo")
	if code == 0 {
		t.Fatalf("expected missing-repoDir resume to fail, err=%q", errOut)
	}
}

func TestRound2CLISubdirConfigResumeStagedRefAndReviewsBadge(t *testing.T) {
	bin := gdiffBin(t)
	repo := createGitRepo(t)
	stateHome := t.TempDir()
	cfgHome := t.TempDir()
	env := []string{
		"XDG_CONFIG_HOME=" + cfgHome,
		"XDG_STATE_HOME=" + stateHome,
		"GDIFF_MCP_DISABLE=1",
	}

	subDir := filepath.Join(repo, "sub")
	_ = os.MkdirAll(subDir, 0o755)
	gitEnv := append(env,
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=a@b",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=a@b",
	)
	_ = os.WriteFile(filepath.Join(subDir, "keep.txt"), []byte("k1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "skip.txt"), []byte("s1\n"), 0o644)
	runCmd(t, repo, gitEnv, "", "git", "add", "sub/keep.txt", "sub/skip.txt")
	runCmd(t, repo, gitEnv, "", "git", "commit", "-qm", "add sub files")

	// 1. Subdirectory `gdiff diff -- . ':!skip.txt'` must rebase `:!skip.txt` to `sub/skip.txt`.
	_ = os.WriteFile(filepath.Join(subDir, "keep.txt"), []byte("k2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "skip.txt"), []byte("s2\n"), 0o644)
	code, out, errOut := runCmd(t, subDir, env, "", bin, "diff", "--no-extensions", "--", ".", ":!skip.txt")
	if code != 0 || !strings.Contains(out, "sub/keep.txt") || strings.Contains(out, "skip.txt") {
		t.Fatalf("subdir :! exclude failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// 2. Subdirectory `GDIFF_SESSION_ID=sub1 gdiff diff -- keep.txt` + `gdiff resume sub1` from outside cwd.
	sEnv := append([]string{}, env...)
	sEnv = append(sEnv, "GDIFF_SESSION_ID=sub1")
	code, _, errOut = runCmd(t, subDir, sEnv, "", bin, "diff", "--no-extensions", "--", "keep.txt")
	if code != 0 {
		t.Fatalf("initial subdir session run failed: %s", errOut)
	}
	code, out, errOut = runCmd(t, t.TempDir(), env, "", bin, "resume", "sub1")
	if code != 0 || !strings.Contains(out, "sub/keep.txt") || strings.Contains(out, "skip.txt") {
		t.Fatalf("resume sub1 lost subdir pathspec context: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. `gdiff diff --staged HEAD~1` must compare index against HEAD~1 (including committed sub/keep.txt).
	_ = os.WriteFile(filepath.Join(subDir, "keep.txt"), []byte("k1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(subDir, "skip.txt"), []byte("s1\n"), 0o644)
	code, out, errOut = runCmd(t, repo, env, "", bin, "diff", "--staged", "HEAD~1", "--no-extensions")
	if code != 0 || !strings.Contains(out, "sub/keep.txt added") {
		t.Fatalf("diff --staged HEAD~1 ignored HEAD~1 ref: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. `gdiff reviews approve HEAD` without prior send round must display `rev ✓`, not `rev×0 ✓`.
	code, _, errOut = runCmd(t, repo, env, "", bin, "reviews", "approve", "HEAD")
	if code != 0 {
		t.Fatalf("reviews approve failed: %s", errOut)
	}
	code, out, _ = runCmd(t, repo, env, "", bin, "reviews")
	if code != 0 || strings.Contains(out, "rev×0") || !strings.Contains(out, "rev ✓") {
		t.Fatalf("expected 'rev ✓' instead of 'rev×0 ✓', got:\n%s", out)
	}
}

func TestCLIStructuralAndIgnoreComments(t *testing.T) {
	bin := gdiffBin(t)
	repo := createGitRepo(t)
	stateHome := t.TempDir()
	cfgHome := t.TempDir()
	fakeBinDir := t.TempDir()
	difftArgsLog := filepath.Join(fakeBinDir, "difft.args")
	fakeDifft := filepath.Join(fakeBinDir, "difft")
	difftScript := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> " + difftArgsLog + "\n" +
		"printf 'difft-ok\\n'\n"
	if err := os.WriteFile(fakeDifft, []byte(difftScript), 0o755); err != nil {
		t.Fatal(err)
	}

	env := []string{
		"XDG_CONFIG_HOME=" + cfgHome,
		"XDG_STATE_HOME=" + stateHome,
		"GDIFF_MCP_DISABLE=1",
		"PATH=" + fakeBinDir + string(os.PathListSeparator) + os.Getenv("PATH"),
	}
	gitEnv := append(env,
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=a@b",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=a@b",
	)

	// Commit a Go file, then commit a comment-only edit + moved comment block.
	goA := filepath.Join(repo, "a.go")
	goB := filepath.Join(repo, "b.go")
	_ = os.WriteFile(goA, []byte("package p\n\n// banner 1\n// banner 2\n// banner 3\n// OldDoc.\nfunc Run() int { return 1 }\n"), 0o644)
	_ = os.WriteFile(goB, []byte("package p\n\nfunc Other() int { return 2 }\n"), 0o644)
	runCmd(t, repo, gitEnv, "", "git", "add", "a.go", "b.go")
	runCmd(t, repo, gitEnv, "", "git", "commit", "-qm", "add go files")

	_ = os.WriteFile(goA, []byte("package p\n\n// NewDoc.\nfunc Run() int {\n\t// inline comment\n\treturn 1\n}\n"), 0o644)
	_ = os.WriteFile(goB, []byte("package p\n\n// banner 1\n// banner 2\n// banner 3\nfunc Other() int { return 2 }\n"), 0o644)
	runCmd(t, repo, gitEnv, "", "git", "commit", "-qa", "-m", "comment-only go commit")

	// 1. `gdiff show HEAD --structural` surfaces comment changes, while `--structural --ignore-comments` suppresses them.
	code, outWith, errOut := runCmd(t, repo, env, "", bin, "show", "HEAD", "--structural", "--no-extensions")
	if code != 0 || !strings.Contains(outWith, "NewDoc") {
		t.Fatalf("show --structural expected comment diff, code=%d out=%q err=%q", code, outWith, errOut)
	}
	code, outIgn, errOut := runCmd(t, repo, env, "", bin, "show", "HEAD", "--structural", "--ignore-comments", "--no-extensions")
	if code != 0 || strings.Contains(outIgn, "NewDoc") || strings.Contains(outIgn, "inline comment") || strings.Contains(outIgn, "banner 1") {
		t.Fatalf("show --structural --ignore-comments expected 0 comment hunks, code=%d out=%q err=%q", code, outIgn, errOut)
	}

	// 2. `--no-ignore-comments` overrides config.toml `ignore_comments = true`.
	cfgDir := filepath.Join(cfgHome, "gdiff")
	_ = os.MkdirAll(cfgDir, 0o755)
	_ = os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte("structural = true\nignore_comments = true\n"), 0o644)
	code, outCfg, errOut := runCmd(t, repo, env, "", bin, "show", "HEAD", "--no-extensions")
	if code != 0 || strings.Contains(outCfg, "NewDoc") {
		t.Fatalf("config ignore_comments=true failed: code=%d out=%q err=%q", code, outCfg, errOut)
	}
	code, outOverride, errOut := runCmd(t, repo, env, "", bin, "show", "HEAD", "--no-ignore-comments", "--no-extensions")
	if code != 0 || !strings.Contains(outOverride, "NewDoc") {
		t.Fatalf("--no-ignore-comments failed to override config: code=%d out=%q err=%q", code, outOverride, errOut)
	}

	// 3. `gdiff structural HEAD --ignore-comments` suppresses moved comment-only blocks.
	code, stWith, errOut := runCmd(t, repo, env, "", bin, "structural", "HEAD")
	if code != 0 || !strings.Contains(stWith, "banner 1") {
		t.Fatalf("structural HEAD expected moved comment banner without --ignore-comments, code=%d out=%q err=%q", code, stWith, errOut)
	}
	code, stIgn, errOut := runCmd(t, repo, env, "", bin, "structural", "HEAD", "--ignore-comments")
	if code != 0 || strings.Contains(stIgn, "banner 1") {
		t.Fatalf("structural HEAD --ignore-comments expected moved comment banner suppressed, code=%d out=%q err=%q", code, stIgn, errOut)
	}

	// 4. `gdiff structural --difft --ignore-comments <old> <new>` forwards --ignore-comments to difft.
	code, dOut, errOut := runCmd(t, repo, env, "", bin, "structural", "--difft", "--ignore-comments", goA, goB)
	if code != 0 || !strings.Contains(dOut, "difft-ok") {
		t.Fatalf("structural --difft --ignore-comments failed: code=%d out=%q err=%q", code, dOut, errOut)
	}
	loggedArgs, _ := os.ReadFile(difftArgsLog)
	if !strings.Contains(string(loggedArgs), "--ignore-comments") {
		t.Fatalf("expected --ignore-comments forwarded to difft, got %q", string(loggedArgs))
	}
}
