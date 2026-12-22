//go:build unix

package tui

import (
	"syscall"
	"testing"
	"time"
)

func TestNotifyThemeReloadSignal(t *testing.T) {
	ch, stop := notifyThemeReloadSignal()
	if ch == nil || stop == nil {
		t.Fatal("expected non-nil channel and stop func from notifyThemeReloadSignal")
	}
	defer stop()

	if err := syscall.Kill(syscall.Getpid(), syscall.SIGUSR2); err != nil {
		t.Fatalf("failed to send SIGUSR2: %v", err)
	}
	select {
	case sig := <-ch:
		if sig != syscall.SIGUSR2 {
			t.Fatalf("expected SIGUSR2, got %v", sig)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SIGUSR2 delivery")
	}
}
