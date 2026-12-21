//go:build !linux && !(darwin && cgo)

package watch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Watcher monitors working-tree directories of changed files plus .git HEAD/index.
type Watcher struct {
	repoDir  string
	gitDir   string
	debounce time.Duration
}

// New creates a Watcher for repoDir and its gitDir.
func New(repoDir, gitDir string) *Watcher {
	return &Watcher{
		repoDir:  repoDir,
		gitDir:   gitDir,
		debounce: 80 * time.Millisecond,
	}
}

// Run starts watching the provided repo-relative file paths' parent directories plus
// .git metadata, emitting debounced Events until ctx is canceled.
func (w *Watcher) Run(ctx context.Context, initialPaths []string, out chan<- Event) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer fsw.Close()

	watched := make(map[string]struct{})
	addDir := func(abs string) {
		abs = filepath.Clean(abs)
		if _, ok := watched[abs]; ok {
			return
		}
		if err := fsw.Add(abs); err == nil {
			watched[abs] = struct{}{}
		}
	}

	const maxDirs = 512
	addDir(w.repoDir)
	if w.gitDir != "" {
		addDir(w.gitDir)
		_ = filepath.WalkDir(filepath.Join(w.gitDir, "refs"), func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() && len(watched) < maxDirs {
				addDir(p)
			}
			return nil
		})
	}
	for _, rel := range initialPaths {
		if len(watched) >= maxDirs {
			break
		}
		dir := filepath.Join(w.repoDir, filepath.Dir(filepath.FromSlash(rel)))
		addDir(dir)
	}
	_ = filepath.WalkDir(w.repoDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != w.repoDir {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "target", ".next", "dist", ".cache":
				return filepath.SkipDir
			}
		}
		if len(watched) >= maxDirs {
			return filepath.SkipAll
		}
		addDir(p)
		return nil
	})

	pending := make(map[string]struct{})
	full := false
	var timer *time.Timer
	var timerCh <-chan time.Time

	schedule := func() {
		if timer == nil {
			timer = time.NewTimer(w.debounce)
			timerCh = timer.C
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(w.debounce)
			timerCh = timer.C
		}
	}

	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return nil

		case ev, ok := <-fsw.Events:
			if !ok {
				return nil
			}
			if ev.Op == fsnotify.Chmod {
				continue
			}
			clean := filepath.Clean(ev.Name)
			if w.gitDir != "" && (clean == w.gitDir || strings.HasPrefix(clean, w.gitDir+string(filepath.Separator))) {
				base := filepath.Base(clean)
				if strings.HasSuffix(base, ".lock") {
					continue
				}
				if base == "HEAD" || base == "index" || base == "packed-refs" || strings.Contains(clean, string(filepath.Separator)+"refs"+string(filepath.Separator)) {
					full = true
					schedule()
				}
				continue
			}
			rel, err := filepath.Rel(w.repoDir, clean)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, ".git/") {
				continue
			}
			pending[rel] = struct{}{}
			if len(pending) > 64 {
				full = true
			}
			schedule()

		case _, ok := <-fsw.Errors:
			if !ok {
				return nil
			}

		case <-timerCh:
			timerCh = nil
			ev := Event{FullRefresh: full}
			if !full {
				ev.Paths = make([]string, 0, len(pending))
				for p := range pending {
					ev.Paths = append(ev.Paths, p)
				}
			}
			full = false
			clear(pending)
			select {
			case out <- ev:
			case <-ctx.Done():
				return nil
			}
		}
	}
}
