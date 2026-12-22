package tui

import (
	"testing"
)

func TestNotifyThemeReloadSignal(t *testing.T) {
	ch, stop := notifyThemeReloadSignal()
	if ch == nil || stop == nil {
		t.Fatal("expected non-nil channel and stop func from notifyThemeReloadSignal")
	}
	stop()
}
