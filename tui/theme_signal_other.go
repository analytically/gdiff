//go:build !unix

package tui

import "os"

func notifyThemeReloadSignal() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal)
	return ch, func() {}
}
