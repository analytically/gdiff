package diff

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
)

// FindDifft returns the path to difftastic (`difft`) if installed on PATH.
func FindDifft() (string, bool) {
	p, err := exec.LookPath("difft")
	if err != nil {
		return "", false
	}
	return p, true
}

// RunDifft runs difftastic side-by-side structural diff on two files.
func RunDifft(ctx context.Context, oldPath, newPath string, width int, color bool) (string, error) {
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
		"--",
		oldPath,
		newPath,
	}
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
