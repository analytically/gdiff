//go:build unix

package tui

import "syscall"

func readDiskPercent(path string) (int, bool) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil || fs.Blocks == 0 {
		return 0, false
	}
	used := fs.Blocks - fs.Bfree
	// Compute percentage relative to total usable space (used + avail to non-root).
	usable := used + fs.Bavail
	if usable == 0 {
		return 0, false
	}
	pct := int((used*100 + usable/2) / usable)
	return clampPct(pct), true
}
