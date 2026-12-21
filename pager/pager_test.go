package pager

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestLooksLikePatchAndStripANSI(t *testing.T) {
	if !LooksLikePatch([]byte("diff --git a/a.go b/a.go\n@@ -1 +1 @@\n-a\n+b\n")) {
		t.Fatal("expected git diff to be detected as patch")
	}
	if !LooksLikePatch([]byte("--- a.go\n+++ b.go\n@@ -1 +1 @@\n-a\n+b\n")) {
		t.Fatal("expected plain unified diff to be detected as patch")
	}
	if LooksLikePatch([]byte("commit 123456\nhello world\n")) {
		t.Fatal("log text falsely classified as patch")
	}
	got := string(StripANSI([]byte("\x1b[33m*\x1b[m \x1b[32mabc\x1b[m msg\n")))
	if got != "* abc msg\n" {
		t.Fatalf("unexpected stripped output: %q", got)
	}
	var dst bytes.Buffer
	if err := CopyAll(strings.NewReader("payload"), &dst); err != nil || dst.String() != "payload" {
		t.Fatalf("CopyAll failed: %q err=%v", dst.String(), err)
	}
	coloredPatch := []byte("\x1b[1mdiff --git a/foo.go b/foo.go\x1b[m\n\x1b[36m@@ -1 +1 @@\x1b[m\n\x1b[31m-a\x1b[m\n\x1b[32m+b\x1b[m\n")
	if !LooksLikePatch(coloredPatch) {
		t.Fatal("expected ANSI-colored git diff stream to be detected by LooksLikePatch")
	}
	oscPatch := []byte("\x1b]8;;file:///repo/foo.go\x07diff --git a/foo.go b/foo.go\x1b]8;;\x07\x1b(B\x1b[m\n")
	if got := string(StripANSI(oscPatch)); got != "diff --git a/foo.go b/foo.go\n" {
		t.Fatalf("StripANSI failed to strip OSC-8 and charset escapes: %q", got)
	}
}

func TestIsCapturedPagerHostAndShouldPassthrough(t *testing.T) {
	t.Setenv("LV", "")
	t.Setenv("GIT_PAGER", "")
	t.Setenv("LAZYGIT_VERSION", "")
	// Ensure no inherited LAZYGIT* variables interfere.
	for _, kv := range os.Environ() {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "LAZYGIT") {
			t.Setenv(k, "")
		}
	}
	if IsCapturedPagerHost() {
		t.Fatal("expected false when no pager host env vars are set")
	}
	t.Setenv("LV", "-c")
	if !IsCapturedPagerHost() {
		t.Fatal("expected true when LV is set")
	}
	t.Setenv("LV", "")
	t.Setenv("GIT_PAGER", "cat")
	if !IsCapturedPagerHost() {
		t.Fatal("expected true when GIT_PAGER is set")
	}
	t.Setenv("GIT_PAGER", "")
	t.Setenv("LAZYGIT_CUSTOM", "1")
	if !IsCapturedPagerHost() {
		t.Fatal("expected true when LAZYGIT* env var is set")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()
	if !ShouldPassthrough(w) {
		t.Fatal("expected pipe stdout to pass through")
	}
}
