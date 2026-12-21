//go:build darwin && cgo

package watch

/*
#cgo LDFLAGS: -framework CoreServices
#include <CoreServices/CoreServices.h>
#include <stdlib.h>
#include <string.h>

extern void gdiffFSEventsCallback(uintptr_t handle, char **paths, FSEventStreamEventFlags *flags, size_t count);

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
	uintptr_t handle = (uintptr_t)clientCallBackInfo;
	char **paths = (char **)eventPaths;
	gdiffFSEventsCallback(handle, paths, (FSEventStreamEventFlags *)eventFlags, numEvents);
}

static FSEventStreamRef gdiffCreateFSEventStream(
	uintptr_t handle,
	const char **dirPaths,
	size_t dirCount,
	CFTimeInterval latency
) {
	CFStringRef *cfStrings = (CFStringRef *)calloc(dirCount, sizeof(CFStringRef));
	if (cfStrings == NULL) {
		return NULL;
	}
	size_t added = 0;
	for (size_t i = 0; i < dirCount; i++) {
		CFStringRef s = CFStringCreateWithCString(NULL, dirPaths[i], kCFStringEncodingUTF8);
		if (s != NULL) {
			cfStrings[added++] = s;
		}
	}
	CFArrayRef pathsToWatch = CFArrayCreate(NULL, (const void **)cfStrings, (CFIndex)added, &kCFTypeArrayCallBacks);
	for (size_t i = 0; i < added; i++) {
		CFRelease(cfStrings[i]);
	}
	free(cfStrings);
	if (pathsToWatch == NULL || added == 0) {
		if (pathsToWatch != NULL) {
			CFRelease(pathsToWatch);
		}
		return NULL;
	}

	FSEventStreamContext ctx;
	ctx.version = 0;
	ctx.info = (void *)handle;
	ctx.retain = NULL;
	ctx.release = NULL;
	ctx.copyDescription = NULL;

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
	return stream;
}

static void gdiffStopSourceCallback(void *info) {
	CFRunLoopRef rl = (CFRunLoopRef)info;
	if (rl != NULL) {
		CFRunLoopStop(rl);
	}
}

static CFRunLoopSourceRef gdiffCreateStopSource(CFRunLoopRef rl) {
	CFRunLoopSourceContext ctx;
	memset(&ctx, 0, sizeof(ctx));
	ctx.info = (void *)rl;
	ctx.perform = &gdiffStopSourceCallback;
	return CFRunLoopSourceCreate(NULL, 0, &ctx);
}

static void gdiffSignalStop(CFRunLoopRef rl, CFRunLoopSourceRef src) {
	if (src != NULL) {
		CFRunLoopSourceSignal(src);
	}
	if (rl != NULL) {
		CFRunLoopWakeUp(rl);
		CFRunLoopStop(rl);
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"runtime/cgo"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const darwinRescanFlags = C.kFSEventStreamEventFlagMustScanSubDirs |
	C.kFSEventStreamEventFlagRootChanged |
	C.kFSEventStreamEventFlagKernelDropped |
	C.kFSEventStreamEventFlagUserDropped

type fsRawEvent struct {
	path string
	full bool
}

type darwinStreamState struct {
	events   chan fsRawEvent
	overflow atomic.Bool
}

//export gdiffFSEventsCallback
func gdiffFSEventsCallback(handle C.uintptr_t, paths **C.char, flags *C.FSEventStreamEventFlags, count C.size_t) {
	st, ok := cgo.Handle(handle).Value().(*darwinStreamState)
	if !ok || st == nil || count == 0 {
		return
	}
	pathSlice := unsafe.Slice(paths, int(count))
	flagSlice := unsafe.Slice(flags, int(count))
	for i := range int(count) {
		if flagSlice[i]&darwinRescanFlags != 0 {
			select {
			case st.events <- fsRawEvent{full: true}:
			default:
				st.overflow.Store(true)
			}
			return
		}
		if pathSlice[i] == nil {
			continue
		}
		p := C.GoString(pathSlice[i])
		select {
		case st.events <- fsRawEvent{path: p}:
		default:
			st.overflow.Store(true)
		}
	}
}

// Watcher monitors the entire repository recursively using macOS FSEvents
// (one kernel stream instead of per-directory kqueue file descriptors).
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

// Run starts a recursive FSEvents stream over repoDir (and external gitDir for
// linked worktrees), emitting debounced Events until ctx is canceled.
func (w *Watcher) Run(ctx context.Context, _ []string, out chan<- Event) error {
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
		roots = append(roots, gitRoot)
	}
	if len(roots) == 0 {
		return errors.New("fsevents: no valid directory to watch")
	}

	cRoots := make([]*C.char, len(roots))
	for i, r := range roots {
		cRoots[i] = C.CString(r)
	}
	freeRoots := func() {
		for _, cs := range cRoots {
			C.free(unsafe.Pointer(cs))
		}
	}

	state := &darwinStreamState{
		events: make(chan fsRawEvent, 256),
	}
	handle := cgo.NewHandle(state)

	stream := C.gdiffCreateFSEventStream(
		C.uintptr_t(handle),
		&cRoots[0],
		C.size_t(len(cRoots)),
		C.CFTimeInterval(0.05),
	)
	freeRoots()
	if stream == nil {
		handle.Delete()
		return errors.New("fsevents: failed to create event stream")
	}

	var (
		mu      sync.Mutex
		runLoop C.CFRunLoopRef
		stopSrc C.CFRunLoopSourceRef
		stopped bool
		started C.Boolean
	)
	ready := make(chan struct{})
	loopDone := make(chan struct{})

	go func() {
		defer close(loopDone)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		rl := C.CFRunLoopGetCurrent()
		C.CFRetain(C.CFTypeRef(rl))
		src := C.gdiffCreateStopSource(rl)
		if src != 0 {
			C.CFRunLoopAddSource(rl, src, C.kCFRunLoopDefaultMode)
		}
		C.FSEventStreamScheduleWithRunLoop(stream, rl, C.kCFRunLoopDefaultMode)
		ok := C.FSEventStreamStart(stream)

		mu.Lock()
		runLoop = rl
		stopSrc = src
		started = ok
		alreadyStopped := stopped
		mu.Unlock()
		close(ready)

		if ok != 0 && !alreadyStopped {
			C.CFRunLoopRun()
		}

		if ok != 0 {
			C.FSEventStreamStop(stream)
		}
		C.FSEventStreamInvalidate(stream)
		C.FSEventStreamRelease(stream)

		mu.Lock()
		runLoop = 0
		stopSrc = 0
		stopped = true
		mu.Unlock()
		if src != 0 {
			C.CFRunLoopSourceInvalidate(src)
			C.CFRelease(C.CFTypeRef(src))
		}
		C.CFRelease(C.CFTypeRef(rl))
	}()

	<-ready
	var stopOnce sync.Once
	stopStream := func() {
		stopOnce.Do(func() {
			// Hold mu while signaling so the run-loop goroutine cannot clear
			// runLoop/stopSrc and CFRelease them until gdiffSignalStop returns.
			mu.Lock()
			if !stopped {
				C.gdiffSignalStop(runLoop, stopSrc)
			}
			stopped = true
			mu.Unlock()
			<-loopDone
			handle.Delete()
		})
	}
	defer stopStream()

	mu.Lock()
	didStart := started != 0
	mu.Unlock()
	if !didStart {
		return errors.New("fsevents: failed to start event stream")
	}

	var batch eventBatch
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

		case raw := <-state.events:
			if state.overflow.Swap(false) || raw.full {
				batch.markFull()
				schedule()
				continue
			}
			rel, full, ok := classifyPath(repoRoot, gitRoot, raw.path)
			if !ok {
				continue
			}
			if full {
				batch.markFull()
			} else {
				batch.addPath(rel)
			}
			schedule()

		case <-timerCh:
			timerCh = nil
			if state.overflow.Swap(false) {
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
