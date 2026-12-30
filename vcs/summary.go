package vcs

import (
	"fmt"
	"strings"
)

// FormatStatusSummary formats a compact single-line repository status summary
// suitable for status bars (Omarchy shell bar, SketchyBar, SwiftBar, or tmux).
func FormatStatusSummary(snap *StatusSnapshot) string {
	if snap == nil {
		return ""
	}
	ref := snap.Branch
	if ref == "" {
		ref = snap.Head
	}
	if ref == "" {
		ref = "repo"
	}

	parts := []string{ref}
	if snap.Ahead > 0 {
		parts = append(parts, fmt.Sprintf("↑%d", snap.Ahead))
	}
	if snap.Behind > 0 {
		parts = append(parts, fmt.Sprintf("↓%d", snap.Behind))
	}

	staged, unstaged, untracked := 0, 0, 0
	for _, p := range snap.Paths {
		if p.Index == "?" || p.Worktree == "?" || p.Index == "untracked" || p.Worktree == "untracked" {
			untracked++
			continue
		}
		if p.Index != "" && p.Index != " " && p.Index != "unchanged" {
			staged++
		}
		if p.Worktree != "" && p.Worktree != " " && p.Worktree != "unchanged" {
			unstaged++
		}
	}
	if len(snap.Paths) == 0 && snap.ChangedPathCount > 0 {
		unstaged = snap.ChangedPathCount
	}

	if staged == 0 && unstaged == 0 && untracked == 0 {
		if snap.Ahead == 0 && snap.Behind == 0 {
			parts = append(parts, "clean")
		}
	} else {
		if staged > 0 {
			parts = append(parts, fmt.Sprintf("+%d", staged))
		}
		if unstaged > 0 {
			parts = append(parts, fmt.Sprintf("~%d", unstaged))
		}
		if untracked > 0 {
			parts = append(parts, fmt.Sprintf("?%d", untracked))
		}
	}
	return strings.Join(parts, " ") + "\n"
}
