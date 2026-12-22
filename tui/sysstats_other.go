//go:build !unix

package tui

func readDiskPercent(string) (int, bool) {
	return 0, false
}
