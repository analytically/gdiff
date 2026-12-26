//go:build !darwin || !cgo

package tui

const findPasteboardSupported = false

func openNativeFindPasteboard() findPasteboardBridge {
	return nil
}
