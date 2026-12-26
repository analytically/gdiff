//go:build darwin && cgo

package tui

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreGraphics -framework CoreFoundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <string.h>
#include <sys/sysctl.h>
#include <unistd.h>

typedef struct {
	PasteboardRef pb;
} gdiffFindPboard;

static gdiffFindPboard *gdiffFindPboardOpen(void) {
	PasteboardRef pb = NULL;
	if (PasteboardCreate(kPasteboardFind, &pb) != noErr || pb == NULL) {
		return NULL;
	}
	(void)PasteboardSynchronize(pb);
	gdiffFindPboard *h = (gdiffFindPboard *)calloc(1, sizeof(gdiffFindPboard));
	if (h == NULL) {
		CFRelease(pb);
		return NULL;
	}
	h->pb = pb;
	return h;
}

static void gdiffFindPboardClose(gdiffFindPboard *h) {
	if (h == NULL) {
		return;
	}
	if (h->pb != NULL) {
		CFRelease(h->pb);
		h->pb = NULL;
	}
	free(h);
}

static int gdiffFindPboardReadCurrent(gdiffFindPboard *h, char **outBuf, int *outLen) {
	*outBuf = NULL;
	*outLen = 0;
	if (h == NULL || h->pb == NULL) {
		return -1;
	}
	ItemCount count = 0;
	if (PasteboardGetItemCount(h->pb, &count) != noErr || count < 1) {
		return 0;
	}
	PasteboardItemID itemID = 0;
	if (PasteboardGetItemIdentifier(h->pb, 1, &itemID) != noErr) {
		return 0;
	}
	CFDataRef data = NULL;
	if (PasteboardCopyItemFlavorData(h->pb, itemID, CFSTR("public.utf8-plain-text"), &data) == noErr && data != NULL) {
		CFIndex n = CFDataGetLength(data);
		if (n < 0) {
			n = 0;
		}
		if (n > 4096) {
			n = 4096;
		}
		char *copy = NULL;
		if (n > 0) {
			copy = (char *)malloc((size_t)n);
			if (copy != NULL) {
				memcpy(copy, CFDataGetBytePtr(data), (size_t)n);
			} else {
				n = 0;
			}
		}
		CFRelease(data);
		*outBuf = copy;
		*outLen = (int)n;
		return 0;
	}
	// Fallback for legacy Carbon/Java macOS apps that only publish UTF-16 text on the Find Pasteboard.
	if (PasteboardCopyItemFlavorData(h->pb, itemID, CFSTR("public.utf16-plain-text"), &data) == noErr && data != NULL) {
		CFStringRef str = CFStringCreateFromExternalRepresentation(kCFAllocatorDefault, data, kCFStringEncodingUTF16);
		CFRelease(data);
		if (str != NULL) {
			CFIndex maxBytes = CFStringGetMaximumSizeForEncoding(CFStringGetLength(str), kCFStringEncodingUTF8) + 1;
			if (maxBytes > 4097) {
				maxBytes = 4097;
			}
			char *copy = (char *)malloc((size_t)maxBytes);
			if (copy != NULL && CFStringGetCString(str, copy, maxBytes, kCFStringEncodingUTF8)) {
				*outBuf = copy;
				*outLen = (int)strlen(copy);
			} else {
				free(copy);
			}
			CFRelease(str);
		}
		return 0;
	}
	return 0;
}

// gdiffFindPboardPoll checks whether an external macOS process modified the
// system Find Pasteboard ("Apple CFPasteboard find" / NSPasteboardNameFind).
// Returns 1 when modified externally, 0 when unchanged or owned by this client.
static int gdiffFindPboardPoll(gdiffFindPboard *h, char **outBuf, int *outLen) {
	*outBuf = NULL;
	*outLen = 0;
	if (h == NULL || h->pb == NULL) {
		return 0;
	}
	PasteboardSyncFlags flags = PasteboardSynchronize(h->pb);
	if ((flags & kPasteboardModified) == 0) {
		return 0;
	}
	if ((flags & kPasteboardClientIsOwner) != 0) {
		return 0;
	}
	(void)gdiffFindPboardReadCurrent(h, outBuf, outLen);
	return 1;
}

static int gdiffFindPboardWrite(gdiffFindPboard *h, const char *buf, int len) {
	if (h == NULL || h->pb == NULL) {
		return -1;
	}
	if (PasteboardClear(h->pb) != noErr) {
		return -1;
	}
	(void)PasteboardSynchronize(h->pb);
	if (buf == NULL || len <= 0) {
		return 0;
	}
	CFDataRef data = CFDataCreate(kCFAllocatorDefault, (const UInt8 *)buf, (CFIndex)len);
	if (data == NULL) {
		return -1;
	}
	OSStatus err = PasteboardPutItemFlavor(
		h->pb,
		(PasteboardItemID)1,
		CFSTR("public.utf8-plain-text"),
		data,
		kPasteboardFlavorNoFlags);
	CFRelease(data);
	(void)PasteboardSynchronize(h->pb);
	return err == noErr ? 0 : -1;
}

static int gdiffParentPID(int pid) {
	if (pid <= 1) {
		return -1;
	}
	int mib[4] = { CTL_KERN, KERN_PROC, KERN_PROC_PID, pid };
	struct kinfo_proc info;
	size_t size = sizeof(info);
	memset(&info, 0, sizeof(info));
	if (sysctl(mib, 4, &info, &size, NULL, 0) != 0 || size == 0) {
		return -1;
	}
	return (int)info.kp_eproc.e_ppid;
}

// gdiffFrontmostWindows inspects the on-screen window stack (without needing
// Screen Recording permission) and returns both the top-most floating/normal
// window owner (0 <= layer < 24, covering Ghostty Quick Terminal) and the
// top-most standard layer-0 window owner (covering active apps under IME popups).
static int gdiffFrontmostWindows(
	int *topPID, char *topName, int topCap,
	int *layer0PID, char *layer0Name, int layer0Cap
) {
	if (topPID) *topPID = -1;
	if (layer0PID) *layer0PID = -1;
	if (topName && topCap > 0) topName[0] = '\0';
	if (layer0Name && layer0Cap > 0) layer0Name[0] = '\0';

	CFArrayRef list = CGWindowListCopyWindowInfo(
		kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements,
		kCGNullWindowID);
	if (list == NULL) {
		return -1;
	}
	CFIndex count = CFArrayGetCount(list);
	int gotTop = 0;
	int gotLayer0 = 0;
	for (CFIndex i = 0; i < count && (!gotTop || !gotLayer0); i++) {
		CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(list, i);
		if (dict == NULL) {
			continue;
		}
		CFNumberRef layerRef = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowLayer);
		int layer = -1;
		if (layerRef == NULL || !CFNumberGetValue(layerRef, kCFNumberIntType, &layer)) {
			continue;
		}
		if (layer < 0 || layer >= 24) {
			continue;
		}
		CFNumberRef pidRef = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowOwnerPID);
		int ownerPID = -1;
		if (pidRef == NULL || !CFNumberGetValue(pidRef, kCFNumberIntType, &ownerPID) || ownerPID <= 0) {
			continue;
		}
		CFStringRef ownerName = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowOwnerName);
		if (!gotTop) {
			if (topPID) *topPID = ownerPID;
			if (topName && topCap > 0 && ownerName != NULL) {
				(void)CFStringGetCString(ownerName, topName, (CFIndex)topCap, kCFStringEncodingUTF8);
			}
			gotTop = 1;
		}
		if (!gotLayer0 && layer == 0) {
			if (layer0PID) *layer0PID = ownerPID;
			if (layer0Name && layer0Cap > 0 && ownerName != NULL) {
				(void)CFStringGetCString(ownerName, layer0Name, (CFIndex)layer0Cap, kCFStringEncodingUTF8);
			}
			gotLayer0 = 1;
		}
	}
	CFRelease(list);
	return (gotTop || gotLayer0) ? 0 : -1;
}
*/
import "C"

import (
	"os"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"
)

const findPasteboardSupported = true

type darwinFindPasteboard struct {
	mu          sync.Mutex
	handle      *C.gdiffFindPboard
	lastSeen    string
	lastWritten string
	ancestors   map[int]bool
}

func openNativeFindPasteboard() findPasteboardBridge {
	if os.Getenv("GDIFF_NO_FIND_PASTEBOARD") == "1" {
		return nil
	}
	h := C.gdiffFindPboardOpen()
	if h == nil {
		return nil
	}
	d := &darwinFindPasteboard{
		handle:    h,
		ancestors: collectAncestorPIDs(os.Getpid()),
	}
	// Seed baseline string so stale pre-launch Find Pasteboard contents never trigger on startup.
	var cbuf *C.char
	var clen C.int
	if C.gdiffFindPboardReadCurrent(h, &cbuf, &clen) == 0 && cbuf != nil {
		d.lastSeen = sanitizeFindNeedle(C.GoStringN(cbuf, clen))
		C.free(unsafe.Pointer(cbuf))
	}
	return d
}

func collectAncestorPIDs(self int) map[int]bool {
	out := make(map[int]bool, 8)
	pid := self
	for hops := 0; hops < 16 && pid > 1; hops++ {
		out[pid] = true
		ppid := int(C.gdiffParentPID(C.int(pid)))
		if ppid <= 1 || out[ppid] {
			break
		}
		pid = ppid
	}
	return out
}

func sanitizeFindNeedle(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	// Strip CR/LF so multi-line accidental selections stay single-line search queries.
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		s = s[:idx]
	}
	return sanitizeTermText(s)
}

func (d *darwinFindPasteboard) Poll() (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle == nil {
		return "", false
	}
	var cbuf *C.char
	var clen C.int
	changed := C.gdiffFindPboardPoll(d.handle, &cbuf, &clen)
	if changed == 0 {
		return "", false
	}
	var val string
	if cbuf != nil {
		val = sanitizeFindNeedle(C.GoStringN(cbuf, clen))
		C.free(unsafe.Pointer(cbuf))
	}
	if d.lastWritten != "" && val == d.lastWritten {
		d.lastSeen = val
		return "", false
	}
	d.lastSeen = val
	d.lastWritten = ""
	return val, true
}

func (d *darwinFindPasteboard) Write(query string) {
	q := strings.TrimSpace(sanitizeFindNeedle(query))
	if q == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle == nil || (d.lastWritten != "" && q == d.lastWritten) {
		return
	}
	cs := C.CString(q)
	defer C.free(unsafe.Pointer(cs))
	if C.gdiffFindPboardWrite(d.handle, cs, C.int(len(q))) == 0 {
		d.lastSeen = q
		d.lastWritten = q
	}
}

func (d *darwinFindPasteboard) IsHostTerminalFrontmost() (frontmost bool, ok bool) {
	var topPID, layer0PID C.int
	var topName [128]C.char
	var layer0Name [128]C.char
	if C.gdiffFrontmostWindows(&topPID, &topName[0], 128, &layer0PID, &layer0Name[0], 128) != 0 {
		return false, false
	}
	tPID := int(topPID)
	l0PID := int(layer0PID)
	if d.ancestors[tPID] || d.ancestors[l0PID] {
		return true, true
	}
	tOwner := C.GoString(&topName[0])
	l0Owner := C.GoString(&layer0Name[0])
	if matchesHostTerminalOwner(tOwner) || matchesHostTerminalOwner(l0Owner) {
		return true, true
	}
	return false, true
}

func matchesHostTerminalOwner(ownerName string) bool {
	owner := strings.ToLower(strings.TrimSpace(ownerName))
	if owner == "" {
		return false
	}
	tp := strings.ToLower(strings.TrimSpace(os.Getenv("TERM_PROGRAM")))
	tpBase := strings.TrimSuffix(tp, ".app")
	if tpBase != "" {
		switch {
		case strings.Contains(owner, tpBase):
			return true
		case tpBase == "apple_terminal" && owner == "terminal":
			return true
		case tpBase == "vscode" && (strings.Contains(owner, "code") || strings.Contains(owner, "cursor") || strings.Contains(owner, "windsurf")):
			return true
		}
	}
	term := strings.ToLower(os.Getenv("TERM"))
	if (strings.Contains(term, "ghostty") || os.Getenv("GHOSTTY_RESOURCES_DIR") != "") && strings.Contains(owner, "ghostty") {
		return true
	}
	if (strings.Contains(term, "kitty") || os.Getenv("KITTY_WINDOW_ID") != "") && strings.Contains(owner, "kitty") {
		return true
	}
	if os.Getenv("WEZTERM_EXECUTABLE") != "" && strings.Contains(owner, "wezterm") {
		return true
	}
	if bundle := strings.ToLower(os.Getenv("__CFBundleIdentifier")); bundle != "" {
		parts := strings.Split(bundle, ".")
		if last := parts[len(parts)-1]; len(last) >= 3 && strings.Contains(owner, last) {
			return true
		}
	}
	// Inside tmux/screen the process tree is detached from the GUI terminal and TERM_PROGRAM may be unset.
	if os.Getenv("TMUX") != "" || strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen") {
		switch owner {
		case "ghostty", "iterm2", "iterm", "terminal", "kitty", "wezterm", "wezterm-gui", "alacritty", "warp", "rio", "hyper", "tabby":
			return true
		}
	}
	return false
}

func (d *darwinFindPasteboard) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle != nil {
		C.gdiffFindPboardClose(d.handle)
		d.handle = nil
	}
}
