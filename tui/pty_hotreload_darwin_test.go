//go:build darwin

package tui

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const (
	darwinTIOCPTYGRANT = 0x20007454
	darwinTIOCPTYUNLK  = 0x20007452
	darwinTIOCPTYGNAME = 0x40807453
)

func openDarwinPTY(rows, cols uint16) (master *os.File, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), darwinTIOCPTYGRANT, 0); e != 0 {
		_ = master.Close()
		return nil, nil, fmt.Errorf("TIOCPTYGRANT: %v", e)
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), darwinTIOCPTYUNLK, 0); e != 0 {
		_ = master.Close()
		return nil, nil, fmt.Errorf("TIOCPTYUNLK: %v", e)
	}
	var nameBuf [128]byte
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), darwinTIOCPTYGNAME, uintptr(unsafe.Pointer(&nameBuf[0]))); e != 0 {
		_ = master.Close()
		return nil, nil, fmt.Errorf("TIOCPTYGNAME: %v", e)
	}
	n := bytes.IndexByte(nameBuf[:], 0)
	if n < 0 {
		n = len(nameBuf)
	}
	slave, err = os.OpenFile(string(nameBuf[:n]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	ws := struct {
		rows, cols, xpixel, ypixel uint16
	}{rows: rows, cols: cols}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, slave.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
	return master, slave, nil
}

// TestLivePTYHotReloadUnderWatchChurnDarwin guards against two macOS regressions:
//  1. Go runtimeBeforeExec spinning forever on pendingPreemptSignals after cgo callbacks on GCD threads.
//  2. Persistent git cat-file workers leaking <defunct> zombies across syscall.Exec hot-reloads.
func TestLivePTYHotReloadUnderWatchChurnDarwin(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live-PTY hot-reload test in -short mode")
	}

	tmp := t.TempDir()
	bin := filepath.Join(tmp, "gdiff")
	build := exec.Command("go", "build", "-o", bin, "../cmd/gdiff")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build gdiff binary: %v\n%s", err, out)
	}
	rawBin, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}

	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = repo
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	demoPath := filepath.Join(repo, "demo.go")
	if err := os.WriteFile(demoPath, []byte("package demo\nfunc V() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "demo.go")
	runGit("commit", "-m", "initial")
	if err := os.WriteFile(demoPath, []byte("package demo\nfunc V() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	master, slave, err := openDarwinPTY(32, 120)
	if err != nil {
		t.Skipf("PTY unavailable: %v", err)
	}
	defer func() { _ = master.Close() }()

	var ptyBuf bytes.Buffer
	var ptyMu sync.Mutex
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := master.Read(buf)
			if n > 0 {
				ptyMu.Lock()
				ptyBuf.Write(buf[:n])
				ptyMu.Unlock()
			}
			if rerr != nil {
				return
			}
		}
	}()

	cmd := exec.Command(bin, "diff")
	cmd.Dir = repo
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"GDIFF_NO_SESSION=1",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		t.Fatalf("start gdiff: %v", err)
	}
	_ = slave.Close()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	// Wait for first paint, then enter Commits mode so git cat-file workers spawn.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		ptyMu.Lock()
		n := ptyBuf.Len()
		ptyMu.Unlock()
		if n > 200 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	_, _ = master.Write([]byte("c"))
	time.Sleep(300 * time.Millisecond)

	var stopChurn atomic.Bool
	defer stopChurn.Store(true)
	go func() {
		for i := 0; !stopChurn.Load(); i++ {
			_ = os.WriteFile(demoPath, []byte(fmt.Sprintf("package demo\nfunc V() int { return %d }\n", i)), 0o644)
			time.Sleep(3 * time.Millisecond)
		}
	}()

	for round := 1; round <= 4; round++ {
		ptyMu.Lock()
		before := ptyBuf.Len()
		ptyMu.Unlock()

		if round < 4 {
			if err := cmd.Process.Signal(syscall.SIGUSR1); err != nil {
				t.Fatalf("round %d SIGUSR1: %v", round, err)
			}
		} else {
			// Exercise atomic install replacement polling on the final round.
			nextBin := bin + ".new"
			if err := os.WriteFile(nextBin, rawBin, 0o755); err != nil {
				t.Fatal(err)
			}
			fut := time.Now().Add(5 * time.Second)
			_ = os.Chtimes(nextBin, fut, fut)
			if err := os.Rename(nextBin, bin); err != nil {
				t.Fatal(err)
			}
		}
		for range 16 {
			_, _ = master.Write([]byte("\x1b[<65;40;15M"))
		}

		reloaded := false
		rDeadline := time.Now().Add(3500 * time.Millisecond)
		for time.Now().Before(rDeadline) {
			ptyMu.Lock()
			s := ptyBuf.String()
			ptyMu.Unlock()
			if strings.Contains(s[before:], "reloaded") {
				reloaded = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !reloaded {
			t.Fatalf("round %d: timed out waiting for hot-reload under FSEvents churn", round)
		}
		time.Sleep(60 * time.Millisecond)
	}

	stopChurn.Store(true)
	if psOut, err := exec.Command("ps", "-o", "pid,ppid,stat,command", "-g", fmt.Sprint(cmd.Process.Pid)).CombinedOutput(); err == nil {
		for _, line := range strings.Split(string(psOut), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[1] == fmt.Sprint(cmd.Process.Pid) && strings.HasPrefix(fields[2], "Z") {
				t.Fatalf("leaked zombie child process across hot-reload:\n%s", psOut)
			}
		}
	}

	_, _ = master.Write([]byte("q"))
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case err := <-waitCh:
		if err != nil {
			t.Fatalf("gdiff exited with error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for clean exit after hot-reloads")
	}
}
