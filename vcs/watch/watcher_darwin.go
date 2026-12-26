//go:build darwin && cgo

package watch

/*
#cgo LDFLAGS: -framework CoreServices
#include <CoreServices/CoreServices.h>
#include <dispatch/dispatch.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#ifndef PIPE_BUF
#define PIPE_BUF 512
#endif

enum {
	gdiffEvtPath     = 1,
	gdiffEvtDirMoved = 2,
	gdiffEvtFull     = 3,
};

typedef struct {
	int wfd;
	uint32_t overflow;
} gdiffStreamCtx;

static const FSEventStreamEventFlags gdiffRescanMask =
	kFSEventStreamEventFlagMustScanSubDirs |
	kFSEventStreamEventFlagRootChanged |
	kFSEventStreamEventFlagKernelDropped |
	kFSEventStreamEventFlagUserDropped;

static const FSEventStreamEventFlags gdiffActionMask =
	kFSEventStreamEventFlagItemCreated |
	kFSEventStreamEventFlagItemRemoved |
	kFSEventStreamEventFlagItemInodeMetaMod |
	kFSEventStreamEventFlagItemRenamed |
	kFSEventStreamEventFlagItemModified |
	kFSEventStreamEventFlagItemFinderInfoMod |
	kFSEventStreamEventFlagItemChangeOwner |
	kFSEventStreamEventFlagItemXattrMod;

static const FSEventStreamEventFlags gdiffNoiseMask =
	kFSEventStreamEventFlagItemFinderInfoMod |
	kFSEventStreamEventFlagItemXattrMod;

static int gdiffWriteFrame(gdiffStreamCtx *st, uint8_t kind, const char *path, size_t len) {
	uint8_t frame[PIPE_BUF];
	if (3 + len > PIPE_BUF) {
		// Keep every write <= PIPE_BUF so O_NONBLOCK pipe writes are POSIX-atomic.
		kind = (uint8_t)gdiffEvtFull;
		len = 0;
	}
	frame[0] = kind;
	frame[1] = (uint8_t)(len & 0xff);
	frame[2] = (uint8_t)((len >> 8) & 0xff);
	if (len > 0) {
		memcpy(frame + 3, path, len);
	}
	size_t total = 3 + len;
	ssize_t n;
	do {
		n = write(st->wfd, frame, total);
	} while (n < 0 && errno == EINTR);
	if (n == (ssize_t)total) {
		return 1;
	}

	__atomic_store_n(&st->overflow, 1u, __ATOMIC_SEQ_CST);
	uint8_t fullFrame[3] = { (uint8_t)gdiffEvtFull, 0, 0 };
	do {
		n = write(st->wfd, fullFrame, 3);
	} while (n < 0 && errno == EINTR);
	return 0;
}

// fseventsBridge runs purely in C on the serial GCD queue and writes compact frames
// to a non-blocking pipe without entering the Go runtime (avoiding cgo needm/dropm
// overhead and Darwin pthread_workqueue async-preemption signal loss before execve).
static void fseventsBridge(
	ConstFSEventStreamRef streamRef,
	void *clientCallBackInfo,
	size_t numEvents,
	void *eventPaths,
	const FSEventStreamEventFlags eventFlags[],
	const FSEventStreamEventId eventIds[]
) {
	(void)streamRef;
	(void)eventIds;
	gdiffStreamCtx *st = (gdiffStreamCtx *)clientCallBackInfo;
	if (st == NULL || numEvents == 0 || eventPaths == NULL || eventFlags == NULL) {
		return;
	}
	char **paths = (char **)eventPaths;
	for (size_t i = 0; i < numEvents; i++) {
		FSEventStreamEventFlags fl = eventFlags[i];
		if ((fl & gdiffRescanMask) != 0) {
			(void)gdiffWriteFrame(st, (uint8_t)gdiffEvtFull, NULL, 0);
			return;
		}
		// Drop pure xattr / FinderInfo touches (Spotlight, quarantine, Finder tags).
		FSEventStreamEventFlags actions = fl & gdiffActionMask;
		if (actions != 0 && (actions & ~gdiffNoiseMask) == 0) {
			continue;
		}
		// FileEvents delivers child file events directly; ignore directory mtime bumps
		// unless the directory itself was removed or renamed (which requires a full rescan).
		int isDir = (fl & kFSEventStreamEventFlagItemIsDir) != 0;
		if (isDir && (fl & (kFSEventStreamEventFlagItemRemoved | kFSEventStreamEventFlagItemRenamed)) == 0) {
			continue;
		}
		const char *p = paths[i];
		if (p == NULL) {
			continue;
		}
		size_t len = strlen(p);
		if (len == 0) {
			continue;
		}
		uint8_t kind = isDir ? (uint8_t)gdiffEvtDirMoved : (uint8_t)gdiffEvtPath;
		if (!gdiffWriteFrame(st, kind, p, len)) {
			return;
		}
	}
}

static gdiffStreamCtx *gdiffAllocStreamCtx(int wfd) {
	int flags = fcntl(wfd, F_GETFL);
	if (flags >= 0 && (flags & O_NONBLOCK) == 0) {
		(void)fcntl(wfd, F_SETFL, flags | O_NONBLOCK);
	}
	gdiffStreamCtx *st = (gdiffStreamCtx *)calloc(1, sizeof(gdiffStreamCtx));
	if (st != NULL) {
		st->wfd = wfd;
	}
	return st;
}

static uint32_t gdiffTakeOverflow(gdiffStreamCtx *st) {
	if (st == NULL) {
		return 0;
	}
	return __atomic_exchange_n(&st->overflow, 0u, __ATOMIC_SEQ_CST);
}

static CFArrayRef gdiffCreateCFStringArray(const char **cStrings, size_t count) {
	if (cStrings == NULL || count == 0) {
		return NULL;
	}
	CFStringRef *cfStrings = (CFStringRef *)calloc(count, sizeof(CFStringRef));
	if (cfStrings == NULL) {
		return NULL;
	}
	size_t added = 0;
	for (size_t i = 0; i < count; i++) {
		if (cStrings[i] == NULL) {
			continue;
		}
		CFStringRef s = CFStringCreateWithCString(NULL, cStrings[i], kCFStringEncodingUTF8);
		if (s != NULL) {
			cfStrings[added++] = s;
		}
	}
	CFArrayRef arr = NULL;
	if (added > 0) {
		arr = CFArrayCreate(NULL, (const void **)cfStrings, (CFIndex)added, &kCFTypeArrayCallBacks);
	}
	for (size_t i = 0; i < added; i++) {
		CFRelease(cfStrings[i]);
	}
	free(cfStrings);
	return arr;
}

static FSEventStreamRef gdiffCreateFSEventStream(
	gdiffStreamCtx *streamCtx,
	const char **dirPaths,
	size_t dirCount,
	const char **excludePaths,
	size_t excludeCount,
	CFTimeInterval latency
) {
	CFArrayRef pathsToWatch = gdiffCreateCFStringArray(dirPaths, dirCount);
	if (pathsToWatch == NULL) {
		return NULL;
	}

	FSEventStreamContext ctx;
	memset(&ctx, 0, sizeof(ctx));
	ctx.version = 0;
	ctx.info = (void *)streamCtx;

	FSEventStreamCreateFlags flags = kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagNoDefer;
	FSEventStreamRef stream = FSEventStreamCreate(
		NULL,
		&fseventsBridge,
		&ctx,
		pathsToWatch,
		kFSEventStreamEventIdSinceNow,
		latency,
		flags
	);
	CFRelease(pathsToWatch);
	if (stream == NULL) {
		return NULL;
	}

	if (excludePaths != NULL && excludeCount > 0) {
		CFArrayRef exclusions = gdiffCreateCFStringArray(excludePaths, excludeCount);
		if (exclusions != NULL) {
			FSEventStreamSetExclusionPaths(stream, exclusions);
			CFRelease(exclusions);
		}
	}
	return stream;
}

static Boolean gdiffStartStreamOnQueue(FSEventStreamRef stream, dispatch_queue_t *outQueue) {
	dispatch_queue_t q = dispatch_queue_create("com.analytically.gdiff.fsevents", DISPATCH_QUEUE_SERIAL);
	if (q == NULL) {
		return 0;
	}
	FSEventStreamSetDispatchQueue(stream, q);
	Boolean ok = FSEventStreamStart(stream);
	if (!ok) {
		FSEventStreamInvalidate(stream);
		dispatch_release(q);
		return 0;
	}
	*outQueue = q;
	return 1;
}

static void gdiffNoopOnQueue(void *ctx) {
	(void)ctx;
}

static void gdiffStopAndReleaseStream(FSEventStreamRef stream, dispatch_queue_t queue) {
	if (stream != NULL) {
		FSEventStreamStop(stream);
		FSEventStreamInvalidate(stream);
	}
	if (queue != NULL) {
		// Barrier on the serial queue guarantees any in-flight callback has returned.
		dispatch_sync_f(queue, NULL, &gdiffNoopOnQueue);
		dispatch_release(queue);
	}
	if (stream != NULL) {
		FSEventStreamRelease(stream);
	}
}
*/
import "C"

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const (
	// Apple FSEvents supports at most 8 exclusion paths per stream.
	darwinMaxExclusionPaths = 8
	darwinDefaultMaxWait    = 500 * time.Millisecond
)

type fsRawEvent struct {
	path     string
	full     bool
	dirMoved bool
}

// Watcher monitors the entire repository recursively using macOS FSEvents
// scheduled on a serial Grand Central Dispatch queue with a pure-C non-blocking
// pipe bridge into Go's kqueue poller (zero pinned OS threads, zero cgo callbacks).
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
		maxDebounce: darwinDefaultMaxWait,
	}
}

func resolveWatchRoot(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	// macOS FSEvents delivers canonical paths (e.g. /private/var instead of /var).
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(eval)
	}
	return filepath.Clean(abs)
}

// buildDarwinExclusions selects up to 8 high-churn non-source directories to drop
// inside fseventsd before events ever cross into Go, while never excluding any
// top-level directory that already has dirty paths in initialPaths.
func buildDarwinExclusions(repoRoot, gitRoot string, initialPaths []string) []string {
	dirtyTop := make(map[string]bool, 4)
	for _, rel := range initialPaths {
		sl := filepath.ToSlash(rel)
		if top, _, ok := strings.Cut(sl, "/"); ok && top != "" {
			dirtyTop[top] = true
		}
	}

	out := make([]string, 0, darwinMaxExclusionPaths)
	seen := make(map[string]bool, darwinMaxExclusionPaths)
	add := func(p string) {
		if p == "" || len(out) >= darwinMaxExclusionPaths || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}

	if gitRoot != "" {
		add(filepath.Join(gitRoot, "objects"))
		add(filepath.Join(gitRoot, "logs"))
		add(filepath.Join(gitRoot, "gdiff"))
	}
	if repoRoot != "" {
		candidates := []string{"node_modules", ".next", ".build", ".cache", ".venv", ".idea"}
		if _, err := os.Stat(filepath.Join(repoRoot, "Cargo.toml")); err == nil {
			candidates = append([]string{"target"}, candidates...)
		} else if _, err := os.Stat(filepath.Join(repoRoot, "pom.xml")); err == nil {
			candidates = append([]string{"target"}, candidates...)
		}
		// Prefer heavy directories that already exist on disk, then fill remaining slots.
		for _, name := range candidates {
			if dirtyTop[name] {
				continue
			}
			full := filepath.Join(repoRoot, name)
			if info, err := os.Stat(full); err == nil && info.IsDir() {
				add(full)
			}
		}
		for _, name := range candidates {
			if dirtyTop[name] {
				continue
			}
			add(filepath.Join(repoRoot, name))
		}
	}
	return out
}

// Run starts a recursive FSEvents stream over repoDir (and external gitDir for
// linked worktrees), emitting debounced Events until ctx is canceled.
func (w *Watcher) Run(ctx context.Context, initialPaths []string, out chan<- Event) error {
	if ctx.Err() != nil {
		return nil
	}

	repoRoot := resolveWatchRoot(w.repoDir)
	gitRoot := resolveWatchRoot(w.gitDir)
	var roots []string
	if repoRoot != "" {
		roots = append(roots, repoRoot)
	}
	if needsSeparateGitWatch(repoRoot, gitRoot) {
		if commonRoot := commonGitDir(gitRoot); commonRoot != "" && needsSeparateGitWatch(repoRoot, commonRoot) {
			roots = append(roots, commonRoot)
		} else {
			roots = append(roots, gitRoot)
		}
	}
	if len(roots) == 0 {
		return errors.New("fsevents: no valid directory to watch")
	}

	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		return err
	}
	rawConn, err := wPipe.SyscallConn()
	if err != nil {
		_ = rPipe.Close()
		_ = wPipe.Close()
		return err
	}
	wfd := C.int(-1)
	if cerr := rawConn.Control(func(fd uintptr) {
		wfd = C.int(fd)
	}); cerr != nil || wfd < 0 {
		_ = rPipe.Close()
		_ = wPipe.Close()
		return errors.New("fsevents: failed to inspect pipe descriptor")
	}

	streamCtx := C.gdiffAllocStreamCtx(wfd)
	if streamCtx == nil {
		_ = rPipe.Close()
		_ = wPipe.Close()
		return errors.New("fsevents: failed to allocate stream context")
	}

	exclusions := buildDarwinExclusions(repoRoot, gitRoot, initialPaths)

	cRoots := make([]*C.char, len(roots))
	for i, r := range roots {
		cRoots[i] = C.CString(r)
	}
	var cExcl []*C.char
	var cExclPtr **C.char
	if len(exclusions) > 0 {
		cExcl = make([]*C.char, len(exclusions))
		for i, p := range exclusions {
			cExcl[i] = C.CString(p)
		}
		cExclPtr = &cExcl[0]
	}
	freeCStrings := func() {
		for _, cs := range cRoots {
			C.free(unsafe.Pointer(cs))
		}
		for _, cs := range cExcl {
			C.free(unsafe.Pointer(cs))
		}
	}

	stream := C.gdiffCreateFSEventStream(
		streamCtx,
		&cRoots[0],
		C.size_t(len(cRoots)),
		cExclPtr,
		C.size_t(len(cExcl)),
		C.CFTimeInterval(0.02),
	)
	freeCStrings()
	if stream == nil {
		_ = rPipe.Close()
		_ = wPipe.Close()
		C.free(unsafe.Pointer(streamCtx))
		return errors.New("fsevents: failed to create event stream")
	}

	var queue C.dispatch_queue_t
	if C.gdiffStartStreamOnQueue(stream, &queue) == 0 {
		C.FSEventStreamRelease(stream)
		_ = rPipe.Close()
		_ = wPipe.Close()
		C.free(unsafe.Pointer(streamCtx))
		return errors.New("fsevents: failed to start event stream")
	}

	rawCh := make(chan fsRawEvent, 512)
	stopReader := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		br := bufio.NewReaderSize(rPipe, 8192)
		var hdr [3]byte
		for {
			if _, rerr := io.ReadFull(br, hdr[:]); rerr != nil {
				return
			}
			kind := hdr[0]
			n := int(hdr[1]) | (int(hdr[2]) << 8)
			var path string
			if n > 0 {
				buf := make([]byte, n)
				if _, rerr := io.ReadFull(br, buf); rerr != nil {
					return
				}
				path = string(buf)
			}
			ev := fsRawEvent{
				path:     path,
				full:     kind == C.gdiffEvtFull,
				dirMoved: kind == C.gdiffEvtDirMoved,
			}
			if C.gdiffTakeOverflow(streamCtx) != 0 {
				ev.full = true
			}
			select {
			case rawCh <- ev:
			case <-stopReader:
				return
			}
		}
	}()

	defer func() {
		close(stopReader)
		C.gdiffStopAndReleaseStream(stream, queue)
		_ = wPipe.Close()
		<-readerDone
		_ = rPipe.Close()
		C.free(unsafe.Pointer(streamCtx))
	}()

	maxDeb := w.maxDebounce
	if maxDeb <= 0 {
		maxDeb = darwinDefaultMaxWait
	}

	var (
		batch      eventBatch
		timer      *time.Timer
		timerCh    <-chan time.Time
		maxWaitEnd time.Time
	)

	schedule := func() {
		now := time.Now()
		if maxWaitEnd.IsZero() {
			maxWaitEnd = now.Add(maxDeb)
		}
		wait := w.debounce
		if rem := time.Until(maxWaitEnd); rem < wait {
			if rem < 0 {
				rem = 0
			}
			wait = rem
		}
		if timer == nil {
			timer = time.NewTimer(wait)
			timerCh = timer.C
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(wait)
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

		case raw := <-rawCh:
			if C.gdiffTakeOverflow(streamCtx) != 0 || raw.full {
				batch.markFull()
				schedule()
				continue
			}
			rel, full, refChange, ok := classifyPath(repoRoot, gitRoot, raw.path)
			if !ok {
				continue
			}
			if full {
				if refChange {
					batch.markFull()
				} else {
					batch.markIndexFull()
				}
			} else if raw.dirMoved {
				batch.markIndexFull()
			} else {
				batch.addPath(rel)
			}
			schedule()

		case <-timerCh:
			timerCh = nil
			maxWaitEnd = time.Time{}
			if C.gdiffTakeOverflow(streamCtx) != 0 {
				batch.markFull()
			}
			if batch.empty() {
				continue
			}
			ev := batch.flush()
			select {
			case out <- ev:
			case <-ctx.Done():
				return nil
			}
		}
	}
}
