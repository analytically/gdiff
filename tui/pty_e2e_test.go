//go:build linux

package tui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/analytically/gdiff/tui/pager"
)

func openLinuxPTY(rows, cols uint16) (master *os.File, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = master.Close()
		}
	}()
	var unlock int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), uintptr(syscall.TIOCSPTLCK), uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		return nil, nil, fmt.Errorf("TIOCSPTLCK: %w", errno)
	}
	var ptn uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), uintptr(syscall.TIOCGPTN), uintptr(unsafe.Pointer(&ptn))); errno != 0 {
		return nil, nil, fmt.Errorf("TIOCGPTN: %w", errno)
	}
	slavePath := fmt.Sprintf("/dev/pts/%d", ptn)
	slave, err = os.OpenFile(slavePath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	ws := struct {
		rows, cols, xpixel, ypixel uint16
	}{rows: rows, cols: cols}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, slave.Fd(), uintptr(syscall.TIOCSWINSZ), uintptr(unsafe.Pointer(&ws)))
	cleanup = false
	return master, slave, nil
}

func TestLivePTYEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live-PTY end-to-end test in -short mode")
	}

	tmp := t.TempDir()
	bin := filepath.Join(tmp, "gdiff")
	build := exec.Command("go", "build", "-o", bin, "../cmd/gdiff")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build gdiff binary: %v\n%s", err, out)
	}

	// Create a tiny git repo with a multi-hunk modified Go file.
	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v failed: %v\n%s", name, args, err, out)
		}
	}
	run("git", "init", "-b", "main")
	demoPath := filepath.Join(repo, "demo.go")
	orig := "package demo\n\nfunc Alpha() int {\n\treturn 1\n}\n" +
		strings.Repeat("\n// spacer line\n", 18) +
		"\nfunc Beta() int {\n\treturn 2\n}\n"
	if err := os.WriteFile(demoPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "demo.go")
	run("git", "commit", "-m", "initial")
	updated := strings.Replace(strings.Replace(orig, "return 1", "return 100", 1), "return 2", "return 200", 1)
	if err := os.WriteFile(demoPath, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}

	master, slave, err := openLinuxPTY(30, 120)
	if err != nil {
		t.Skipf("PTY unavailable: %v", err)
	}
	defer func() { _ = master.Close() }()

	stateDir := filepath.Join(tmp, "state")
	// Fake wl-copy captures exact copied text from drag selection so we can verify
	// gutters/line numbers are stripped end-to-end on a live PTY.
	fakeBin := filepath.Join(tmp, "bin")
	copiedFile := filepath.Join(tmp, "copied.txt")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeWl := filepath.Join(fakeBin, "wl-copy")
	if err := os.WriteFile(fakeWl, []byte("#!/bin/sh\ncat > '"+copiedFile+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "diff", "HEAD", "--theme", "github-dark-default")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(),
		"PATH="+fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TERM=xterm-256color",
		"TERM_PROGRAM=ghostty",
		"COLORTERM=truecolor",
		"XDG_STATE_HOME="+stateDir,
	)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		t.Fatalf("start gdiff on PTY: %v", err)
	}
	_ = slave.Close()

	var mu sync.Mutex
	var outBuf bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, rerr := master.Read(buf)
			if n > 0 {
				mu.Lock()
				outBuf.Write(buf[:n])
				mu.Unlock()
			}
			if rerr != nil {
				return
			}
		}
	}()

	waitFor := func(substr string, timeout time.Duration) bool {
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			mu.Lock()
			found := strings.Contains(string(pager.StripANSI(outBuf.Bytes())), substr)
			mu.Unlock()
			if found {
				return true
			}
			time.Sleep(25 * time.Millisecond)
		}
		return false
	}

	send := func(s string) {
		t.Helper()
		if _, err := master.WriteString(s); err != nil {
			t.Fatalf("write PTY input %q: %v", s, err)
		}
	}

	// Verify startup on real PTY: alt screen, DEC-2026 sync, OSC 2 title, menu bar, filename.
	if !waitFor("demo.go", 5*time.Second) {
		mu.Lock()
		snap := outBuf.String()
		mu.Unlock()
		_ = cmd.Process.Kill()
		t.Fatalf("timed out waiting for demo.go on live PTY; got %d bytes: %q", len(snap), snap[:min(400, len(snap))])
	}
	if !waitFor("View", 2*time.Second) {
		t.Fatalf("expected menu bar 'View' rendered on live PTY")
	}

	// Exercise real keyboard navigation (]/[, help overlay ?/Esc, blame B).
	send("]")
	time.Sleep(60 * time.Millisecond)
	send("[")
	time.Sleep(60 * time.Millisecond)
	send("?")
	if !waitFor("Keyboard", 2*time.Second) {
		t.Fatalf("expected help overlay after pressing '?' on live PTY")
	}
	send("\x1b")
	time.Sleep(150 * time.Millisecond)

	// Blame load from real git repo (author "Test").
	send("B")
	if !waitFor("blame", 2*time.Second) {
		t.Fatalf("expected blame footer badge after pressing 'B' on live PTY")
	}
	if !waitFor("Test", 3*time.Second) {
		t.Fatalf("expected real git blame author 'Test' loaded on live PTY")
	}
	send("B")
	time.Sleep(40 * time.Millisecond)

	// Filter + clear flow (f -> type -> Esc).
	send("fdemo")
	if !waitFor("filter:", 2*time.Second) {
		t.Fatalf("expected active filter badge after typing 'fdemo' on live PTY")
	}
	send("\x1b")
	time.Sleep(150 * time.Millisecond)

	// Commits sidebar toggle (Shift+Tab / Backtab) loads real commit 'initial'.
	send("\x1b[Z")
	if !waitFor("Commits", 3*time.Second) {
		t.Fatalf("expected commits sidebar after pressing Shift+Tab on live PTY")
	}
	if !waitFor("initial", 3*time.Second) {
		t.Fatalf("expected real commit subject 'initial' in commits sidebar")
	}
	send("\x1b[Z")
	time.Sleep(60 * time.Millisecond)

	// Real PTY resize (120x30 -> 96x24 -> 130x32).
	for _, sz := range [][2]uint16{{24, 96}, {32, 130}} {
		ws := struct{ rows, cols, xpixel, ypixel uint16 }{rows: sz[0], cols: sz[1]}
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), uintptr(syscall.TIOCSWINSZ), uintptr(unsafe.Pointer(&ws)))
		time.Sleep(80 * time.Millisecond)
	}

	// Real SGR mouse drag selection on diff code area (row 6, cols 42..62) verifies copy output.
	send("\x1b[<0;42;6M")
	time.Sleep(30 * time.Millisecond)
	send("\x1b[<32;62;6M")
	time.Sleep(30 * time.Millisecond)
	send("\x1b[<0;62;6m")
	time.Sleep(120 * time.Millisecond)

	// Quit cleanly with 'q'.
	send("q")
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("gdiff exited with error: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("gdiff did not exit cleanly after pressing 'q'")
	}
	_ = master.Close()
	<-readDone

	mu.Lock()
	transcript := outBuf.String()
	mu.Unlock()
	for _, seq := range []string{"\x1b[?1049h", "\x1b[?2026h", "\x1b[?2026l", "\x1b]2;gdiff", "\x1b]9;4;0\x07", "\x1b[?25h", "\x1b[?1049l"} {
		if !strings.Contains(transcript, seq) {
			t.Fatalf("expected PTY transcript to contain %q (len=%d)", seq, len(transcript))
		}
	}
	if data, err := os.ReadFile(copiedFile); err == nil && len(bytes.TrimSpace(data)) > 0 {
		copied := string(data)
		if strings.Contains(copied, "   1") || strings.Contains(copied, "│") {
			t.Fatalf("expected copied selection to exclude gutters, got %q", copied)
		}
	}
}
