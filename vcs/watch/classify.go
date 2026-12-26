package watch

import (
	"path/filepath"
	"strings"
)

const maxIncrementalPaths = 64

// isTransientEditorArtifact reports whether base is a short-lived editor swap,
// lock, or atomic-save temporary file (JetBrains, Vim, Emacs, gofmt) that should
// not trigger background git index probes.
func isTransientEditorArtifact(base string) bool {
	if base == ".DS_Store" || base == "4913" {
		return true
	}
	if strings.HasPrefix(base, ".#") || strings.HasPrefix(base, ".gofmt") {
		return true
	}
	if strings.HasSuffix(base, "___jb_tmp___") || strings.HasSuffix(base, "___jb_old___") || strings.HasSuffix(base, "___jb_bak___") {
		return true
	}
	if strings.HasSuffix(base, ".swp") || strings.HasSuffix(base, ".swo") ||
		strings.HasSuffix(base, ".swn") || strings.HasSuffix(base, ".swx") || strings.HasSuffix(base, ".swpx") {
		return true
	}
	return false
}

// classifyPath maps an absolute filesystem event path inside repoDir or gitDir
// to either a repo-relative slash-separated path, a full-refresh trigger (with
// refChange=true when HEAD/refs changed vs false for .git/index), or ignored (ok=false).
func classifyPath(repoDir, gitDir, rawPath string) (rel string, full bool, opRef bool, ok bool) {
	if rawPath == "" {
		return "", false, false, false
	}
	clean := filepath.Clean(rawPath)
	base := filepath.Base(clean)
	if isTransientEditorArtifact(base) {
		return "", false, false, false
	}
	sep := string(filepath.Separator)

	if gitDir != "" {
		cleanGit := filepath.Clean(gitDir)
		if clean == cleanGit || strings.HasPrefix(clean, cleanGit+sep) {
			if strings.HasSuffix(base, ".lock") {
				return "", false, false, false
			}
			if base == "index" {
				return "", true, false, true
			}
			switch base {
			case "HEAD", "packed-refs", "ORIG_HEAD", "MERGE_HEAD", "REBASE_HEAD", "CHERRY_PICK_HEAD":
				return "", true, true, true
			}
			if clean == filepath.Join(cleanGit, "refs") || strings.Contains(clean, sep+"refs"+sep) {
				return "", true, true, true
			}
			return "", false, false, false
		}
		if commonGit := commonGitDir(cleanGit); commonGit != "" && (clean == commonGit || strings.HasPrefix(clean, commonGit+sep)) {
			if strings.HasSuffix(base, ".lock") {
				return "", false, false, false
			}
			if base == "packed-refs" || clean == filepath.Join(commonGit, "refs") || strings.Contains(clean, sep+"refs"+sep) {
				return "", true, true, true
			}
			return "", false, false, false
		}
	}

	if repoDir == "" {
		return "", false, false, false
	}
	r, err := filepath.Rel(filepath.Clean(repoDir), clean)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+sep) {
		return "", false, false, false
	}
	r = filepath.ToSlash(r)
	if r == ".git" || strings.HasPrefix(r, ".git/") {
		return "", false, false, false
	}
	return r, false, false, true
}

func commonGitDir(gitDir string) string {
	if gitDir == "" {
		return ""
	}
	cleanGit := filepath.Clean(gitDir)
	parent := filepath.Dir(cleanGit)
	if filepath.Base(parent) == "worktrees" {
		common := filepath.Dir(parent)
		if common != "." && common != cleanGit {
			return common
		}
	}
	return ""
}

func needsSeparateGitWatch(repoDir, gitDir string) bool {
	if gitDir == "" {
		return false
	}
	cleanRepo := filepath.Clean(repoDir)
	cleanGit := filepath.Clean(gitDir)
	sep := string(filepath.Separator)
	return cleanGit != cleanRepo && !strings.HasPrefix(cleanGit, cleanRepo+sep)
}

type eventBatch struct {
	pending map[string]struct{}
	full    bool
	refFull bool
}

func (b *eventBatch) addPath(rel string) {
	if b.full || rel == "" {
		return
	}
	if b.pending == nil {
		b.pending = make(map[string]struct{}, 16)
	}
	b.pending[rel] = struct{}{}
	if len(b.pending) > maxIncrementalPaths {
		b.full = true
	}
}

func (b *eventBatch) markFull() {
	b.full = true
	b.refFull = true
}

func (b *eventBatch) markIndexFull() {
	b.full = true
}

func (b *eventBatch) empty() bool {
	return !b.full && len(b.pending) == 0
}

func (b *eventBatch) flush() Event {
	ev := Event{
		FullRefresh: b.full,
		IndexOnly:   b.full && !b.refFull,
	}
	if !b.full && len(b.pending) > 0 {
		ev.Paths = make([]string, 0, len(b.pending))
		for p := range b.pending {
			ev.Paths = append(ev.Paths, p)
		}
	}
	clear(b.pending)
	b.full = false
	b.refFull = false
	return ev
}
