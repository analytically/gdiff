package diff

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

func resolveDifftPath(lookPath func(string) (string, error), exePath func() (string, error)) (string, bool) {
	if p, err := lookPath("difft"); err == nil && p != "" {
		return p, true
	}
	var candidates []string
	if exe, err := exePath(); err == nil && exe != "" {
		name := "gdiff-difft"
		if runtime.GOOS == "windows" {
			name = "gdiff-difft.exe"
		}
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	if runtime.GOOS != "windows" {
		candidates = append(candidates, "/usr/lib/gdiff/difft")
	}
	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return cand, true
	}
	return "", false
}

// FindDifft returns the path to difftastic (`difft`) on PATH or bundled alongside gdiff.
func FindDifft() (string, bool) {
	return resolveDifftPath(exec.LookPath, os.Executable)
}

// RunDifft runs difftastic side-by-side structural diff on two files.
func RunDifft(ctx context.Context, oldPath, newPath string, width int, color bool) (string, error) {
	return RunDifftWithOptions(ctx, oldPath, newPath, width, color, DifftOptions{})
}

// RunDifftWithOptions runs difftastic side-by-side structural diff on two files
// with optional CLI flags (such as --ignore-comments and --tab-width).
func RunDifftWithOptions(ctx context.Context, oldPath, newPath string, width int, color bool, dopts DifftOptions) (string, error) {
	bin, ok := FindDifft()
	if !ok {
		return "", fmt.Errorf("difft (difftastic) not found on PATH")
	}
	if width < 60 {
		width = 120
	}
	colorMode := "never"
	if color {
		colorMode = "always"
	}
	args := []string{
		"--display", "side-by-side",
		"--color=" + colorMode,
		"--width=" + strconv.Itoa(width),
	}
	if dopts.IgnoreComments {
		args = append(args, "--ignore-comments")
	}
	if dopts.TabWidth > 0 {
		args = append(args, "--tab-width="+strconv.Itoa(dopts.TabWidth))
	}
	args = append(args, "--", oldPath, newPath)
	cmd := exec.CommandContext(ctx, bin, args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil && out.Len() == 0 {
		return "", fmt.Errorf("difft: %v: %s", err, errBuf.String())
	}
	return out.String(), nil
}
