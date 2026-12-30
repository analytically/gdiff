package agents

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestDiscoverWithConfigAndRepoRanking(t *testing.T) {
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "")
	t.Setenv("ANTIGRAVITY_CSRF_TOKEN", "")
	home := t.TempDir()
	repo := "/work/myrepo"

	// Claude session matching repo.
	cDir := filepath.Join(home, ".claude", "projects", "p1")
	_ = os.MkdirAll(cDir, 0o700)
	_ = os.WriteFile(filepath.Join(cDir, "c-111.jsonl"), []byte(
		`{"type":"mode","sessionId":"c-111"}`+"\n"+
			`{"type":"user","sessionId":"c-111","cwd":"/work/myrepo","gitBranch":"feat/a","message":{"content":"Fix auth bug"}}`+"\n",
	), 0o600)

	// Codex session in another repo.
	xDir := filepath.Join(home, ".codex", "sessions", "2026")
	_ = os.MkdirAll(xDir, 0o700)
	_ = os.WriteFile(filepath.Join(xDir, "rollout-x.jsonl"), []byte(
		`{"type":"session_meta","payload":{"id":"x-222","cwd":"/work/other"}}`+"\n"+
			`{"type":"response_item","payload":{"role":"user","content":[{"text":"Refactor parser"}]}}`+"\n",
	), 0o600)

	// Pi session matching repo.
	pDir := filepath.Join(home, ".pi", "agent", "sessions", "s1")
	_ = os.MkdirAll(pDir, 0o700)
	_ = os.WriteFile(filepath.Join(pDir, "pi-333.jsonl"), []byte(
		`{"type":"session","id":"pi-333","cwd":"/work/myrepo"}`+"\n"+
			`{"type":"message","message":{"role":"user","content":[{"text":"Write unit tests"}]}}`+"\n",
	), 0o600)

	// AGY brain session directory (UUID length 36).
	aID := "12345678-1234-1234-1234-1234567890ab"
	_ = os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli", "brain", aID), 0o700)

	list := DiscoverWithConfig(context.Background(), repo, Config{HomeDir: home, MaxPerSource: 5, MaxTotal: 20})
	// Skip optional Omarchy entry (depends on host PATH).
	var got []Session
	for _, s := range list {
		if s.Provider != ProviderOmarchy {
			got = append(got, s)
		}
	}
	if len(got) != 4 {
		t.Fatalf("expected 4 sessions across claude/codex/pi/agy, got %d: %+v", len(got), got)
	}
	// First two should be SameRepo (claude + pi).
	if !got[0].SameRepo || !got[1].SameRepo {
		t.Fatalf("expected SameRepo sessions ranked first, got %+v", got)
	}
	seen := map[Provider]string{}
	for _, s := range got {
		seen[s.Provider] = s.Title
	}
	if seen[ProviderClaude] != "Fix auth bug" || seen[ProviderCodex] != "Refactor parser" || seen[ProviderPi] != "Write unit tests" || seen[ProviderAGY] == "" {
		t.Fatalf("unexpected parsed titles: %+v", seen)
	}
}

func TestBuildSendCommand(t *testing.T) {
	cases := []struct {
		target Session
		want   []string
		wait   bool
	}{
		{Session{Provider: ProviderOmarchy}, []string{"omarchy", "agent", "prompt", "hi"}, false},
		{Session{Provider: ProviderCodex, ID: "t-1"}, []string{"codex", "queue", "--thread", "t-1", "--message", "hi"}, true},
		{Session{Provider: ProviderClaude, ID: "c-1"}, []string{"claude", "--bg", "--resume", "c-1", "-p", "hi"}, false},
		{Session{Provider: ProviderAGY, ID: "a-1"}, []string{"agy", "--conversation", "a-1", "--prompt", "hi"}, false},
		{Session{Provider: ProviderPi, ID: "p-1"}, []string{"pi", "--session", "p-1", "-p", "hi"}, false},
	}
	for _, tc := range cases {
		argv, wait, err := BuildSendCommand(tc.target, "hi")
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.target.Provider, err)
		}
		if wait != tc.wait || !reflect.DeepEqual(argv, tc.want) {
			t.Fatalf("%s: got (%v, %v), want (%v, %v)", tc.target.Provider, argv, wait, tc.want, tc.wait)
		}
	}
	if _, _, err := BuildSendCommand(Session{Provider: ProviderCodex}, "hi"); err == nil {
		t.Fatal("expected error when codex id missing")
	}
	if argv, _, err := BuildSendCommand(Session{Provider: ProviderOmarchy}, "--inline"); err != nil || argv[3] != " --inline" {
		t.Fatalf("expected leading-dash Omarchy payload neutralized with leading space, got %v err=%v", argv, err)
	}
	if _, _, err := BuildSendCommand(Session{Provider: ProviderClaude, ID: "--evil-flag"}, "hi"); err == nil {
		t.Fatal("expected error on leading-dash session ID")
	}
	if _, _, err := BuildSendCommand(Session{Provider: ProviderOmarchy}, "   "); err == nil {
		t.Fatal("expected error on empty payload")
	}
}

func TestBuildSendCommandWithOptions(t *testing.T) {
	argv, capture, err := BuildSendCommandWithOptions(Session{Provider: ProviderAGY, ID: "a-1"}, "explain", SendOptions{
		Model:  "Gemini Helium (High)",
		Effort: "high",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !capture {
		t.Fatal("expected agy --prompt to request captured output instead of dropping stdout")
	}
	want := []string{"agy", "--conversation", "a-1", "--model", "Gemini Helium (High)", "--effort", "high", "--prompt", "explain"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("got %v, want %v", argv, want)
	}

	// Empty session ID runs a fresh inline agy --prompt session without --conversation.
	freshArgv, freshCap, err := BuildSendCommandWithOptions(Session{Provider: ProviderAGY}, "explain", SendOptions{Effort: "low"})
	if err != nil || !freshCap {
		t.Fatalf("expected fresh agy session captured without error, cap=%v err=%v", freshCap, err)
	}
	wantFresh := []string{"agy", "--effort", "low", "--prompt", "explain"}
	if !reflect.DeepEqual(freshArgv, wantFresh) {
		t.Fatalf("fresh got %v, want %v", freshArgv, wantFresh)
	}

	// Mode, agent, and sandbox flags are passed through cleanly (leading-dash values rejected).
	fullArgv, fullCap, err := BuildSendCommandWithOptions(Session{Provider: ProviderAGY, ID: "a-2"}, "review", SendOptions{
		Model:   "Gemini Helium (High)",
		Effort:  "xhigh",
		Mode:    "plan",
		Agent:   "reviewer",
		Sandbox: true,
	})
	if err != nil || !fullCap {
		t.Fatalf("unexpected error on full options: cap=%v err=%v", fullCap, err)
	}
	wantFull := []string{"agy", "--conversation", "a-2", "--model", "Gemini Helium (High)", "--effort", "xhigh", "--mode", "plan", "--agent", "reviewer", "--sandbox", "--prompt", "review"}
	if !reflect.DeepEqual(fullArgv, wantFull) {
		t.Fatalf("full got %v, want %v", fullArgv, wantFull)
	}
	dashArgv, _, err := BuildSendCommandWithOptions(Session{Provider: ProviderAGY}, "hi", SendOptions{Mode: "--bad", Agent: "-evil"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(dashArgv, []string{"agy", "--prompt", "hi"}) {
		t.Fatalf("expected leading-dash mode/agent ignored, got %v", dashArgv)
	}
}

func TestWalkJSONLDiscoversNewestPast100OldFilesAndUTF8Truncation(t *testing.T) {
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "")
	t.Setenv("ANTIGRAVITY_CSRF_TOKEN", "")
	home := t.TempDir()

	oldDir := filepath.Join(home, ".codex", "sessions", "2025", "01", "01")
	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-365 * 24 * time.Hour)
	for i := range 110 {
		p := filepath.Join(oldDir, fmt.Sprintf("rollout-%03d.jsonl", i))
		_ = os.WriteFile(p, []byte(fmt.Sprintf(`{"type":"session_meta","payload":{"id":"old-%d","cwd":"/tmp"}}`+"\n", i)), 0o600)
		_ = os.Chtimes(p, oldTime, oldTime)
	}

	newDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "21")
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		t.Fatal(err)
	}
	newest := filepath.Join(newDir, "rollout-newest.jsonl")
	_ = os.WriteFile(newest, []byte(`{"type":"session_meta","payload":{"id":"newest-id","cwd":"/work/now"}}`+"\n"), 0o600)

	got := DiscoverWithConfig(context.Background(), "/work/now", Config{HomeDir: home, MaxPerSource: 3, MaxTotal: 1})
	if len(got) != 1 {
		t.Fatalf("expected MaxTotal=1 respected, got %d: %+v", len(got), got)
	}
	codex := discoverCodex(home, 3)
	foundNewest := false
	for _, s := range codex {
		if s.ID == "newest-id" {
			foundNewest = true
		}
	}
	if !foundNewest {
		t.Fatalf("discoverCodex missed newest session behind >100 older files: %+v", codex)
	}

	// UTF-8 rune-safe truncation and zero-length safety.
	if s := truncateOneLine("日本語テスト文字列", 5); !utf8.ValidString(s) {
		t.Fatalf("truncateOneLine split multi-byte UTF-8 rune: %q", s)
	}
	if s := truncateOneLine("hello", 0); s != "" {
		t.Fatalf("truncateOneLine(maxLen=0) = %q, want empty", s)
	}
}

func TestSendDistinguishesLaunchFromDelivery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell stub")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	msg, err := Send(t.Context(), Session{Provider: ProviderClaude, ID: "fake-test"}, "test")
	if err == nil && !strings.Contains(msg, "started") {
		t.Errorf("unconfirmed launch reported as %q", msg)
	}
}

func TestDiscoverNestedRepository(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", home)
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "")
	parent := filepath.Join(home, "parent")
	child := filepath.Join(parent, "child")
	dir := filepath.Join(home, ".claude", "projects", "p1")
	for _, path := range []string{filepath.Join(parent, ".git"), filepath.Join(child, ".git"), dir} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, pair := range [][2]string{{parent, child}, {child, parent}} {
		if err := os.WriteFile(filepath.Join(dir, "one.jsonl"), fmt.Appendf(nil, "{\"cwd\":%q}\n", pair[1]), 0600); err != nil {
			t.Fatal(err)
		}
		list := DiscoverWithConfig(t.Context(), pair[0], Config{HomeDir: home})
		if len(list) != 1 || list[0].SameRepo {
			t.Errorf("different Git roots marked as matching: %v", list)
		}
	}
}
