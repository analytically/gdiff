package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
)

// WorkingTreeStatus reports whether the repository working tree has no staged,
// unstaged, or untracked changes, along with the current HEAD commit SHA.
func WorkingTreeStatus(ctx context.Context, repoDir string) (clean bool, headHash string, err error) {
	if repoDir == "" {
		return false, "", nil
	}
	env := append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")

	headCmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	headCmd.Dir = repoDir
	headCmd.Env = env
	var headOut bytes.Buffer
	headCmd.Stdout = &headOut
	if err := headCmd.Run(); err != nil {
		return false, "", err
	}
	headHash = strings.TrimSpace(headOut.String())

	stCmd := exec.CommandContext(ctx, "git", "status", "--porcelain", "--untracked-files=normal")
	stCmd.Dir = repoDir
	stCmd.Env = env
	var stOut bytes.Buffer
	stCmd.Stdout = &stOut
	if err := stCmd.Run(); err != nil {
		return false, headHash, err
	}
	clean = strings.TrimSpace(stOut.String()) == ""
	return clean, headHash, nil
}
