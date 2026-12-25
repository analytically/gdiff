package watch

import (
	"path/filepath"
	"strings"
)

const maxIncrementalPaths = 64

// classifyPath maps an absolute filesystem event path inside repoDir or gitDir
// to either a repo-relative slash-separated path, a full-refresh trigger (for git
// metadata updates), or ignored (ok=false).
func classifyPath(repoDir, gitDir, rawPath string) (rel string, full bool, ok bool) {
	if rawPath == "" {
		return "", false, false
	}
	clean := filepath.Clean(rawPath)
	base := filepath.Base(clean)
	if base == ".DS_Store" {
		return "", false, false
	}
	sep := string(filepath.Separator)

	if gitDir != "" {
		cleanGit := filepath.Clean(gitDir)
		if clean == cleanGit || strings.HasPrefix(clean, cleanGit+sep) {
			if strings.HasSuffix(base, ".lock") {
				return "", false, false
			}
			switch base {
			case "HEAD", "index", "packed-refs", "ORIG_HEAD", "MERGE_HEAD", "REBASE_HEAD", "CHERRY_PICK_HEAD":
				return "", true, true
			}
			if strings.Contains(clean, sep+"refs"+sep) {
				return "", true, true
			}
			return "", false, false
		}
	}

	if repoDir == "" {
		return "", false, false
	}
	r, err := filepath.Rel(filepath.Clean(repoDir), clean)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+sep) {
		return "", false, false
	}
	r = filepath.ToSlash(r)
	if r == ".git" || strings.HasPrefix(r, ".git/") {
		return "", false, false
	}
	return r, false, true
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
}

func (b *eventBatch) empty() bool {
	return !b.full && len(b.pending) == 0
}

func (b *eventBatch) flush() Event {
	ev := Event{FullRefresh: b.full}
	if !b.full && len(b.pending) > 0 {
		ev.Paths = make([]string, 0, len(b.pending))
		for p := range b.pending {
			ev.Paths = append(ev.Paths, p)
		}
	}
	clear(b.pending)
	b.full = false
	return ev
}
