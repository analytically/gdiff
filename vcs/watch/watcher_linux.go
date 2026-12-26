//go:build linux

package watch

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Kernel mask filters out IN_ACCESS, IN_OPEN, IN_MODIFY, and IN_ATTRIB noise in-kernel
// so the process is never woken up by reads, stats, or partial temp writes until close/move/create/delete.
const linuxWatchMask = unix.IN_CLOSE_WRITE |
	unix.IN_CREATE |
	unix.IN_DELETE |
	unix.IN_MOVED_TO |
	unix.IN_MOVED_FROM |
	unix.IN_DELETE_SELF |
	unix.IN_MOVE_SELF |
	unix.IN_ONLYDIR |
	unix.IN_EXCL_UNLINK

// Watcher monitors working-tree directories of changed files plus .git metadata
// using Linux inotify + epoll + eventfd for zero-polling wakeups and minimal kernel traffic.
type Watcher struct {
	repoDir     string
	gitDir      string
	debounce    time.Duration
	maxDebounce time.Duration
}

// New creates a Watcher for repoDir and its gitDir.
func New(repoDir, gitDir string) *Watcher {
	return &Watcher{
		repoDir:     repoDir,
		gitDir:      gitDir,
		debounce:    80 * time.Millisecond,
		maxDebounce: 500 * time.Millisecond,
	}
}

// Run watches the parent directories of initialPaths plus .git metadata until ctx is canceled.
func (w *Watcher) Run(ctx context.Context, initialPaths []string, out chan<- Event) error {
	ifd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(ifd) }()

	efd, err := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(efd) }()

	// eventfd gives instant, zero-polling shutdown when ctx is canceled.
	wakefd, err := unix.Eventfd(0, unix.EFD_NONBLOCK|unix.EFD_CLOEXEC)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(wakefd) }()

	if err := unix.EpollCtl(efd, unix.EPOLL_CTL_ADD, ifd, &unix.EpollEvent{Events: unix.EPOLLIN, Fd: int32(ifd)}); err != nil {
		return err
	}
	if err := unix.EpollCtl(efd, unix.EPOLL_CTL_ADD, wakefd, &unix.EpollEvent{Events: unix.EPOLLIN, Fd: int32(wakefd)}); err != nil {
		return err
	}

	// Cancel goroutine writes 1 to wakefd so epoll_wait wakes immediately.
	// Wait for it to exit before defer unix.Close(wakefd) runs (LIFO order).
	done := make(chan struct{})
	exited := make(chan struct{})
	defer func() {
		close(done)
		<-exited
	}()
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			var one [8]byte
			binary.LittleEndian.PutUint64(one[:], 1)
			_, _ = unix.Write(wakefd, one[:])
		case <-done:
		}
	}()

	wdToDir := make(map[int]string, 64)
	dirToWD := make(map[string]int, 64)

	maxWatches := readMaxInotifyWatches()
	addDir := func(abs string) bool {
		abs = filepath.Clean(abs)
		if _, ok := dirToWD[abs]; ok {
			return true
		}
		if len(dirToWD) >= maxWatches {
			return false
		}
		wd, err := unix.InotifyAddWatch(ifd, abs, linuxWatchMask)
		if err != nil {
			return false
		}
		if old, ok := wdToDir[wd]; ok && old != abs {
			delete(dirToWD, old)
		}
		wdToDir[wd] = abs
		dirToWD[abs] = wd
		return true
	}

	evictDirTree := func(abs string) {
		abs = filepath.Clean(abs)
		prefix := abs + string(filepath.Separator)
		for d, wd := range dirToWD {
			if d == abs || strings.HasPrefix(d, prefix) {
				delete(dirToWD, d)
				delete(wdToDir, wd)
				_, _ = unix.InotifyRmWatch(ifd, uint32(wd))
			}
		}
	}

	skipDirName := func(name string) bool {
		switch name {
		case ".git", "node_modules", "vendor", "target", ".next", "dist", ".cache":
			return true
		}
		return false
	}

	walkAndWatch := func(root string, allowGit bool) {
		if root == "" {
			return
		}
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if p != root && !allowGit && skipDirName(d.Name()) {
				return filepath.SkipDir
			}
			if len(dirToWD) >= maxWatches {
				return filepath.SkipAll
			}
			addDir(p)
			return nil
		})
	}

	addDir(w.repoDir)
	if w.gitDir != "" {
		addDir(w.gitDir)
		walkAndWatch(filepath.Join(w.gitDir, "refs"), true)
	}
	for _, rel := range initialPaths {
		dir := filepath.Join(w.repoDir, filepath.Dir(filepath.FromSlash(rel)))
		addDir(dir)
	}
	walkAndWatch(w.repoDir, false)

	var (
		alignedBuf [4096]uint64
		buf        = unsafe.Slice((*byte)(unsafe.Pointer(&alignedBuf[0])), len(alignedBuf)*8)
		events     [4]unix.EpollEvent
		pending    = make(map[string]struct{}, 16)
		full       bool
		deadline   time.Time
		maxWaitEnd time.Time
	)
	maxDeb := w.maxDebounce
	if maxDeb <= 0 {
		maxDeb = 500 * time.Millisecond
	}
	schedule := func() {
		now := time.Now()
		if maxWaitEnd.IsZero() {
			maxWaitEnd = now.Add(maxDeb)
		}
		d := now.Add(w.debounce)
		if d.After(maxWaitEnd) {
			d = maxWaitEnd
		}
		deadline = d
	}

	gitPrefix := ""
	if w.gitDir != "" {
		gitPrefix = filepath.Clean(w.gitDir) + string(filepath.Separator)
	}

	refFull := false
	flush := func() {
		ev := Event{FullRefresh: full, IndexOnly: full && !refFull}
		if !full {
			ev.Paths = make([]string, 0, len(pending))
			for p := range pending {
				ev.Paths = append(ev.Paths, p)
			}
		}
		full = false
		refFull = false
		clear(pending)
		deadline = time.Time{}
		maxWaitEnd = time.Time{}
		select {
		case out <- ev:
		case <-ctx.Done():
		}
	}

	for {
		timeoutMs := -1
		if !deadline.IsZero() {
			rem := time.Until(deadline)
			if rem <= 0 {
				flush()
				continue
			}
			timeoutMs = int(rem.Milliseconds())
			if timeoutMs < 1 {
				timeoutMs = 1
			}
		}

		nEv, err := unix.EpollWait(efd, events[:], timeoutMs)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if nEv == 0 {
			if !deadline.IsZero() {
				flush()
			}
			continue
		}

		for i := 0; i < nEv; i++ {
			fd := int(events[i].Fd)
			if fd == wakefd {
				return nil
			}
			if fd != ifd {
				continue
			}
			for {
				n, err := unix.Read(ifd, buf[:])
				if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
					break
				}
				if err == unix.EINTR {
					continue
				}
				if err != nil || n <= 0 {
					break
				}

				offset := 0
				for offset+unix.SizeofInotifyEvent <= n {
					raw := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
					nameLen := int(raw.Len)
					offset += unix.SizeofInotifyEvent
					if offset+nameLen > n {
						break
					}

					// Handle overflow cleanly with a single full refresh.
					if raw.Mask&unix.IN_Q_OVERFLOW != 0 {
						full = true
						refFull = true
						schedule()
						offset += nameLen
						continue
					}

					name := ""
					if nameLen > 0 {
						nameBytes := buf[offset : offset+nameLen]
						if z := indexZero(nameBytes); z >= 0 {
							nameBytes = nameBytes[:z]
						}
						name = string(nameBytes)
					}
					offset += nameLen

					dir, ok := wdToDir[int(raw.Wd)]
					if !ok {
						continue
					}
					if raw.Mask&unix.IN_IGNORED != 0 {
						delete(wdToDir, int(raw.Wd))
						delete(dirToWD, dir)
						continue
					}

					fullPath := dir
					if name != "" {
						fullPath = filepath.Join(dir, name)
					}

					// Dynamically track newly created or moved directories and enqueue any
					// files written inside them before InotifyAddWatch attached.
					if raw.Mask&unix.IN_ISDIR != 0 {
						if raw.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
							inGit := gitPrefix != "" && (fullPath == w.gitDir || strings.HasPrefix(fullPath, gitPrefix))
							if inGit || !skipDirName(name) {
								_ = filepath.WalkDir(fullPath, func(p string, d os.DirEntry, err error) error {
									if err != nil {
										return nil
									}
									if d.IsDir() {
										if p != fullPath && !inGit && skipDirName(d.Name()) {
											return filepath.SkipDir
										}
										addDir(p)
										return nil
									}
									if inGit {
										full = true
										schedule()
										return nil
									}
									if rel, rerr := filepath.Rel(w.repoDir, p); rerr == nil && !strings.HasPrefix(rel, "..") {
										pending[filepath.ToSlash(rel)] = struct{}{}
										if len(pending) > 64 {
											full = true
										}
										schedule()
									}
									return nil
								})
							}
							continue
						}
						if raw.Mask&(unix.IN_MOVED_FROM|unix.IN_MOVE_SELF|unix.IN_DELETE_SELF) != 0 {
							if raw.Mask&(unix.IN_MOVED_FROM|unix.IN_DELETE_SELF) != 0 {
								evictDirTree(fullPath)
							}
							full = true
							schedule()
							continue
						}
					}

					// .git metadata updates (ignore lockfiles and object churn).
					if gitPrefix != "" && (fullPath == w.gitDir || strings.HasPrefix(fullPath, gitPrefix)) {
						base := filepath.Base(fullPath)
						if strings.HasSuffix(base, ".lock") {
							continue
						}
						if base == "index" {
							full = true
							schedule()
						} else if base == "HEAD" || base == "packed-refs" || strings.Contains(fullPath, string(filepath.Separator)+"refs"+string(filepath.Separator)) {
							full = true
							refFull = true
							schedule()
						}
						continue
					}

					if isTransientEditorArtifact(filepath.Base(fullPath)) {
						continue
					}

					rel, err := filepath.Rel(w.repoDir, fullPath)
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
				}
			}
		}
	}
}

func indexZero(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return -1
}

// readMaxInotifyWatches budgets up to half of max_user_watches (capped at 4096).
func readMaxInotifyWatches() int {
	const fallback = 1024
	data, err := os.ReadFile("/proc/sys/fs/inotify/max_user_watches")
	if err != nil {
		return fallback
	}
	n := 0
	for _, c := range data {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		} else {
			break
		}
	}
	if n <= 0 {
		return fallback
	}
	budget := n / 2
	if budget > 4096 {
		budget = 4096
	}
	if budget < 64 {
		budget = 64
	}
	return budget
}
