package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// With XQuartz installed, Homebrew's xclip succeeds on macOS but writes only to
// the X11 clipboard, so pbcopy must win there even when xclip is on PATH.
func TestCopyPrefersNativeClipboardTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	dir := t.TempDir()
	for _, name := range []string{"wl-copy", "xclip", "xsel", "pbcopy"} {
		script := "#!/bin/sh\n/bin/cat > '" + filepath.Join(dir, name+".out") + "'\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)

	want := "wl-copy"
	if runtime.GOOS == "darwin" {
		want = "pbcopy"
	}
	if got := defaultCopyToClipboard("hello"); got != want {
		t.Fatalf("copied via %q, want %q", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(dir, want+".out")); err != nil || string(b) != "hello" {
		t.Fatalf("%s received %q (err %v), want %q", want, b, err, "hello")
	}
}
