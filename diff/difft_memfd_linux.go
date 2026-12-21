//go:build linux

package diff

import (
	"bytes"
	"context"
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

// runDifftMemfd executes difft directly over anonymous Linux kernel RAM descriptors
// (/proc/self/fd/3 and /proc/self/fd/4), completely eliminating MkdirTemp,
// WriteFile VFS dentries, and RemoveAll directory teardown.
func runDifftMemfd(ctx context.Context, bin, langName string, baseArgs []string, oldBytes, newBytes []byte) ([]byte, bool) {
	if langName == "" {
		return nil, false
	}
	fdOld, err := unix.MemfdCreate("gdiff-old", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, false
	}
	fOld := os.NewFile(uintptr(fdOld), "gdiff-old")
	defer func() { _ = fOld.Close() }()

	fdNew, err := unix.MemfdCreate("gdiff-new", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, false
	}
	fNew := os.NewFile(uintptr(fdNew), "gdiff-new")
	defer func() { _ = fNew.Close() }()

	if _, err := fOld.Write(oldBytes); err != nil {
		return nil, false
	}
	if _, err := fOld.Seek(0, 0); err != nil {
		return nil, false
	}
	if _, err := fNew.Write(newBytes); err != nil {
		return nil, false
	}
	if _, err := fNew.Seek(0, 0); err != nil {
		return nil, false
	}

	args := make([]string, 0, len(baseArgs)+4)
	args = append(args, baseArgs...)
	args = append(args, "--override=*:"+langName, "--", "/proc/self/fd/3", "/proc/self/fd/4")

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "DFT_UNSTABLE=yes", "DFT_PARSE_ERROR_LIMIT=5000")
	cmd.ExtraFiles = []*os.File{fOld, fNew}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, false
	}
	return stdout.Bytes(), true
}
