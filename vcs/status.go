package vcs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Provider identifies a VCS backend.
type Provider string

const (
	ProviderGit     Provider = "git"
	ProviderJJ      Provider = "jj"
	ProviderSapling Provider = "sapling"
)

// Detect returns the VCS provider enclosing dir.
func Detect(dir string) Provider {
	cur, err := filepath.Abs(dir)
	if err != nil {
		return ProviderGit
	}
	for {
		if _, err := os.Stat(filepath.Join(cur, ".jj")); err == nil {
			if _, err2 := os.Stat(filepath.Join(cur, ".git")); err2 != nil {
				return ProviderJJ
			}
		}
		if _, err := os.Stat(filepath.Join(cur, ".sl")); err == nil {
			return ProviderSapling
		}
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return ProviderGit
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ProviderGit
		}
		cur = parent
	}
}

// StatusSnapshot represents the `status --json` schemaVersion 1 output.
type StatusSnapshot struct {
	SchemaVersion    int              `json:"schemaVersion"`
	Provider         string           `json:"provider"`
	RepoRoot         string           `json:"repoRoot"`
	Branch           string           `json:"branch,omitempty"`
	Head             string           `json:"head,omitempty"`
	Upstream         string           `json:"upstream,omitempty"`
	Ahead            int              `json:"ahead,omitempty"`
	Behind           int              `json:"behind,omitempty"`
	ChangedPathCount int              `json:"changedPathCount"`
	Paths            []StatusPath     `json:"paths"`
	Siblings         SiblingWorktrees `json:"siblings"`
}

// StatusPath represents a single changed path in workspace status.
type StatusPath struct {
	Path     string `json:"path"`
	OldPath  string `json:"oldPath,omitempty"`
	Index    string `json:"index"`
	Worktree string `json:"worktree"`
}

// SiblingWorktrees lists other worktrees belonging to the same repository.
type SiblingWorktrees struct {
	State     string     `json:"state"`
	Worktrees []Worktree `json:"worktrees"`
}

// Worktree describes one Git worktree.
type Worktree struct {
	Path    string `json:"path"`
	Head    string `json:"head,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Current bool   `json:"current,omitempty"`
	Bare    bool   `json:"bare,omitempty"`
}

// CollectStatus gathers workspace status without modifying .git/index or contacting remotes.
func CollectStatus(ctx context.Context, dir, providerOverride string) (StatusSnapshot, error) {
	if providerOverride != "" && providerOverride != "git" {
		return StatusSnapshot{}, fmt.Errorf("provider %q does not support workspace status", providerOverride)
	}
	if providerOverride == "" && Detect(dir) != ProviderGit {
		p := string(Detect(dir))
		return StatusSnapshot{}, fmt.Errorf("provider %q does not support workspace status", p)
	}

	// Resolve bare-repo check and top-level root in a single rev-parse invocation.
	// On a bare repo, --is-bare-repository prints "true" before --show-toplevel exits non-zero.
	rpRaw, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--is-bare-repository", "--show-toplevel").Output()
	rpLines := strings.Split(strings.TrimSpace(string(rpRaw)), "\n")
	if len(rpLines) > 0 && strings.TrimSpace(rpLines[0]) == "true" {
		return StatusSnapshot{}, errors.New("cannot inspect status in a bare git repository")
	}
	if err != nil || len(rpLines) < 2 || strings.TrimSpace(rpLines[1]) == "" {
		return StatusSnapshot{}, errors.New("not a git repository")
	}
	root := strings.TrimSpace(rpLines[1])

	// Run status and sibling worktree enumeration concurrently (--no-optional-locks keeps .git/index mtime untouched).
	var (
		wg    sync.WaitGroup
		out   []byte
		stErr error
		wtOut []byte
		wtErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", root, "status", "--porcelain=v2", "--branch", "-z")
		out, stErr = cmd.Output()
	}()
	go func() {
		defer wg.Done()
		wtOut, wtErr = exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", root, "worktree", "list", "--porcelain").Output()
	}()
	wg.Wait()
	if stErr != nil {
		return StatusSnapshot{}, fmt.Errorf("git status failed: %w", stErr)
	}

	snap := StatusSnapshot{
		SchemaVersion: 1,
		Provider:      "git",
		RepoRoot:      root,
		Paths:         []StatusPath{},
		Siblings:      SiblingWorktrees{State: "ready", Worktrees: []Worktree{}},
	}

	tokens := bytes.Split(out, []byte{0})
	for i := 0; i < len(tokens); i++ {
		tok := string(tokens[i])
		if tok == "" {
			continue
		}
		switch {
		case strings.HasPrefix(tok, "# branch.oid "):
			oid := strings.TrimPrefix(tok, "# branch.oid ")
			if oid != "(initial)" {
				snap.Head = oid
			}
		case strings.HasPrefix(tok, "# branch.head "):
			head := strings.TrimPrefix(tok, "# branch.head ")
			if head != "(detached)" {
				snap.Branch = head
			}
		case strings.HasPrefix(tok, "# branch.upstream "):
			snap.Upstream = strings.TrimPrefix(tok, "# branch.upstream ")
		case strings.HasPrefix(tok, "# branch.ab "):
			fields := strings.Fields(strings.TrimPrefix(tok, "# branch.ab "))
			for _, f := range fields {
				if strings.HasPrefix(f, "+") {
					_, _ = fmt.Sscanf(f, "+%d", &snap.Ahead)
				} else if strings.HasPrefix(f, "-") {
					_, _ = fmt.Sscanf(f, "-%d", &snap.Behind)
				}
			}
		case strings.HasPrefix(tok, "1 "):
			// 1 XY sub mH mI mW hH hI path
			parts := strings.SplitN(tok, " ", 9)
			if len(parts) == 9 {
				xy := parts[1]
				snap.Paths = append(snap.Paths, StatusPath{
					Path:     parts[8],
					Index:    mapXYState(xy[0]),
					Worktree: mapXYState(xy[1]),
				})
			}
		case strings.HasPrefix(tok, "2 "):
			// 2 XY sub mH mI mW hH hI Xscore path\0origPath
			parts := strings.SplitN(tok, " ", 10)
			if len(parts) == 10 {
				xy := parts[1]
				oldPath := ""
				if i+1 < len(tokens) {
					oldPath = string(tokens[i+1])
					i++
				}
				snap.Paths = append(snap.Paths, StatusPath{
					Path:     parts[9],
					OldPath:  oldPath,
					Index:    mapXYState(xy[0]),
					Worktree: mapXYState(xy[1]),
				})
			}
		case strings.HasPrefix(tok, "u "):
			parts := strings.SplitN(tok, " ", 11)
			if len(parts) == 11 {
				snap.Paths = append(snap.Paths, StatusPath{
					Path:     parts[10],
					Index:    "unmerged",
					Worktree: "unmerged",
				})
			}
		case strings.HasPrefix(tok, "? "):
			snap.Paths = append(snap.Paths, StatusPath{
				Path:     strings.TrimPrefix(tok, "? "),
				Index:    "untracked",
				Worktree: "untracked",
			})
		}
	}
	snap.ChangedPathCount = len(snap.Paths)

	// Sibling worktrees (best-effort, local only).
	if wtErr == nil {
		snap.Siblings.Worktrees = parseWorktrees(string(wtOut), root)
	}
	return snap, nil
}

// FormatStatusText formats a StatusSnapshot for static terminal output.
func FormatStatusText(s StatusSnapshot) string {
	var b strings.Builder
	branch := s.Branch
	if branch == "" {
		if len(s.Head) >= 8 {
			branch = s.Head[:8]
		} else {
			branch = "detached"
		}
	}
	fmt.Fprintf(&b, "Branch: %s", branch)
	if s.Upstream != "" {
		fmt.Fprintf(&b, " -> %s (+%d -%d)", s.Upstream, s.Ahead, s.Behind)
	}
	b.WriteByte('\n')

	noun := "paths"
	if s.ChangedPathCount == 1 {
		noun = "path"
	}
	fmt.Fprintf(&b, "%d changed %s\n", s.ChangedPathCount, noun)
	for _, p := range s.Paths {
		fmt.Fprintf(&b, "  %-9s %-9s %s\n", p.Index, p.Worktree, p.Path)
	}

	b.WriteString("\nOther worktrees\n")
	others := 0
	for _, wt := range s.Siblings.Worktrees {
		if wt.Current {
			continue
		}
		others++
		br := wt.Branch
		if br == "" {
			if wt.Bare {
				br = "(bare)"
			} else if len(wt.Head) >= 8 {
				br = wt.Head[:8]
			}
		}
		fmt.Fprintf(&b, "  %s  [%s]\n", wt.Path, br)
	}
	if others == 0 {
		b.WriteString("  (none)\n")
	}
	return b.String()
}

func mapXYState(c byte) string {
	switch c {
	case 'M':
		return "modified"
	case 'A':
		return "added"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	case 'C':
		return "copied"
	case 'T':
		return "typechange"
	case 'U':
		return "unmerged"
	default:
		return "unchanged"
	}
}

func parseWorktrees(raw, currentRoot string) []Worktree {
	var out []Worktree
	var cur *Worktree
	cleanRoot := filepath.Clean(currentRoot)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "worktree ") {
			if cur != nil {
				out = append(out, *cur)
			}
			p := strings.TrimPrefix(line, "worktree ")
			cur = &Worktree{Path: p, Current: filepath.Clean(p) == cleanRoot}
		} else if cur != nil {
			switch {
			case strings.HasPrefix(line, "HEAD "):
				cur.Head = strings.TrimPrefix(line, "HEAD ")
			case strings.HasPrefix(line, "branch "):
				br := strings.TrimPrefix(line, "branch ")
				cur.Branch = strings.TrimPrefix(br, "refs/heads/")
			case line == "bare":
				cur.Bare = true
			}
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}
