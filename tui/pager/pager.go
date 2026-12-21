// Package pager detects diff input and routes stdin for the `gdiff pager` command.
package pager

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"

	"golang.org/x/term"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\([0-9A-Za-z]|\x1b[@-Z\\-_]`)

// IsCapturedPagerHost returns true when running under LazyGit, git pager, or lv.
func IsCapturedPagerHost() bool {
	if os.Getenv("LV") != "" || os.Getenv("GIT_PAGER") != "" {
		return true
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && v != "" && strings.HasPrefix(k, "LAZYGIT") {
			return true
		}
	}
	return false
}

// StripANSI removes ANSI CSI escape sequences from data.
func StripANSI(data []byte) []byte {
	return ansiEscapeRe.ReplaceAll(data, nil)
}

// ShouldPassthrough reports whether stdout/TERM indicate non-interactive streaming output.
func ShouldPassthrough(stdout *os.File) bool {
	if !term.IsTerminal(int(stdout.Fd())) {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return true
	}
	return false
}

// LooksLikePatch returns true if data (after stripping optional ANSI CSI colors)
// contains unified diff markers.
func LooksLikePatch(data []byte) bool {
	if bytes.IndexByte(data, 0x1b) >= 0 {
		data = StripANSI(data)
	}
	if bytes.Contains(data, []byte("\ndiff --git ")) || bytes.HasPrefix(data, []byte("diff --git ")) {
		return true
	}
	hasMinus := bytes.HasPrefix(data, []byte("--- ")) || bytes.Contains(data, []byte("\n--- "))
	hasPlus := bytes.Contains(data, []byte("\n+++ "))
	hasHunk := bytes.Contains(data, []byte("\n@@ -"))
	return hasMinus && hasPlus && hasHunk
}

// CopyAll copies stdin to stdout completely without truncation (blocking on backpressure).
func CopyAll(stdin io.Reader, stdout io.Writer) error {
	_, err := io.Copy(stdout, stdin)
	return err
}
