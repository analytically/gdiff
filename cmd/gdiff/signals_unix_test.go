//go:build unix

package main

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestNotifyShutdownContextHandlesAllRebootAndExitSignals(t *testing.T) {
	signals := []struct {
		name string
		sig  os.Signal
	}{
		{"SIGINT", os.Interrupt},
		{"SIGTERM", syscall.SIGTERM},
		{"SIGHUP", syscall.SIGHUP},
		{"SIGQUIT", syscall.SIGQUIT},
	}
	for _, tc := range signals {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := notifyShutdownContext(context.Background())
			defer stop()

			p, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Signal(tc.sig); err != nil {
				t.Fatalf("signal %s failed: %v", tc.name, err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for %s to cancel shutdown context", tc.name)
			}
		})
	}
}
