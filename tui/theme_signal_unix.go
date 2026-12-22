//go:build unix

package tui

import (
	"os"
	"os/signal"
	"syscall"
)

func notifyThemeReloadSignal() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGUSR2)
	return ch, func() { signal.Stop(ch) }
}
