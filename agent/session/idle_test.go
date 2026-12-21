package session

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestDaemonIdleAutoShutdown(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("GDIFF_DAEMON_IDLE_TIMEOUT", "60ms")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cfg := BrokerConfig{
		Host:       "127.0.0.1",
		Port:       port,
		HTTPOrigin: "http://127.0.0.1:0",
	}
	d := NewDaemon(cfg, "tok")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected daemon exit error: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("expected idle daemon to exit automatically within 1s")
	}
}
