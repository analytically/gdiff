package tui

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/theme"
	"github.com/gdamore/tcell/v2"
)

const (
	mouseCursorDefault  = "default"
	mouseCursorPointer  = "pointer"
	mouseCursorText     = "text"
	mouseCursorGrab     = "grab"
	mouseCursorGrabbing = "grabbing"
	mouseCursorNSResize = "ns-resize"
	mouseCursorEWResize = "ew-resize"
)

// termCaps records modern terminal protocol support detected from environment
// variables (with explicit env opt-outs for troubleshooting).
type termCaps struct {
	OSC8          bool // clickable hyperlinks (\x1b]8;;url\x07)
	Undercurl     bool // curly & colored underlines (\x1b[4:3m, \x1b[58;2;r;g;bm)
	ProgressBar   bool // native tab/window progress bar (\x1b]9;4;1;pct\x07)
	WindowTitle   bool // dynamic window/tab title (\x1b]2;title\x07)
	KittyGraphics bool // inline PNG graphics (\x1b_G...)
	MouseCursor   bool // dynamic mouse pointer shapes (\x1b]22;<css-shape>\x07)
	LightBG       bool // best-effort terminal background polarity (COLORFGBG / Omarchy)
}

func detectTermCaps() termCaps {
	tp := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	term := strings.ToLower(os.Getenv("TERM"))
	isGhostty := os.Getenv("GHOSTTY_RESOURCES_DIR") != "" || tp == "ghostty" || strings.Contains(term, "ghostty")
	isKitty := os.Getenv("KITTY_WINDOW_ID") != "" || tp == "kitty" || strings.Contains(term, "kitty")
	isWezTerm := os.Getenv("WEZTERM_EXECUTABLE") != "" || tp == "wezterm"
	isFoot := strings.Contains(term, "foot")
	isITerm := tp == "iterm.app"
	isWT := os.Getenv("WT_SESSION") != ""
	isAlacritty := tp == "alacritty" || strings.Contains(term, "alacritty")
	isXterm := strings.HasPrefix(term, "xterm") && term != "dumb"

	rich := isGhostty || isKitty || isWezTerm || isFoot || isITerm || isWT || isAlacritty
	return termCaps{
		OSC8:          rich && os.Getenv("GDIFF_NO_OSC8") != "1",
		Undercurl:     (isGhostty || isKitty || isWezTerm || isFoot || isITerm || isAlacritty) && os.Getenv("GDIFF_NO_UNDERCURL") != "1",
		ProgressBar:   (isGhostty || isWT || isWezTerm) && os.Getenv("GDIFF_NO_PROGRESS") != "1",
		WindowTitle:   term != "dumb" && os.Getenv("GDIFF_NO_TITLE") != "1",
		KittyGraphics: (isGhostty || isKitty || isWezTerm) && os.Getenv("GDIFF_NO_KITTY_GRAPHICS") != "1",
		MouseCursor:   (isGhostty || isKitty || isFoot || isWezTerm || isXterm) && os.Getenv("GDIFF_NO_MOUSE_CURSOR") != "1",
		LightBG:       detectTermLightBG(),
	}
}

func detectTermLightBG() bool {
	if th, ok := theme.LoadOmarchy(); ok {
		return th.Light
	}
	if fgbg := strings.TrimSpace(os.Getenv("COLORFGBG")); fgbg != "" {
		parts := strings.Split(fgbg, ";")
		if len(parts) >= 2 {
			last := strings.TrimSpace(parts[len(parts)-1])
			if last == "7" || last == "15" {
				return true
			}
			if last == "0" || last == "8" {
				return false
			}
		}
	}
	return false
}

// sanitizeTermText strips C0/C1/DEL/ESC control runes and invalid UTF-8 bytes
// while preserving all valid multi-byte UTF-8 characters (including those whose
// UTF-8 continuation bytes contain 0x80..0x9f, such as '四', 'Û', or emoji).
func sanitizeTermText(s string) string {
	clean := true
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if b < 0x20 || b == 0x7f {
				clean = false
				break
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || (r >= 0x80 && r <= 0x9f) {
			clean = false
			break
		}
		i += size
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != 0x7f {
				b.WriteByte(c)
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || (r >= 0x80 && r <= 0x9f) {
			i += size
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

func appendOSC2Title(dst []byte, title string) []byte {
	dst = append(dst, "\x1b]2;"...)
	dst = append(dst, sanitizeTermText(title)...)
	dst = append(dst, '\x07')
	return dst
}

// appendOSC94Progress emits an OSC 9;4 progress bar sequence.
// Values < 0 clear the progress bar (state 0); 0..100 display determinate progress (state 1).
func appendOSC94Progress(dst []byte, pct int) []byte {
	if pct < 0 {
		return append(dst, "\x1b]9;4;0\x07"...)
	}
	if pct > 100 {
		pct = 100
	}
	dst = append(dst, "\x1b]9;4;1;"...)
	dst = appendUint(dst, pct)
	dst = append(dst, '\x07')
	return dst
}

func appendOSC8(dst []byte, url string) []byte {
	dst = append(dst, "\x1b]8;;"...)
	if url != "" {
		dst = append(dst, sanitizeTermText(url)...)
	}
	dst = append(dst, '\x07')
	return dst
}

func isValidOSC22Shape(shape string) bool {
	switch shape {
	case "", mouseCursorDefault, mouseCursorPointer, mouseCursorText, mouseCursorGrab, mouseCursorGrabbing, "ns-resize", "ew-resize":
		return true
	}
	return false
}

// appendOSC22Cursor emits an OSC 22 mouse cursor shape sequence (supported by
// Ghostty, Kitty, Foot, WezTerm, and xterm). An empty shape resets to terminal policy.
func appendOSC22Cursor(dst []byte, shape string) []byte {
	if !isValidOSC22Shape(shape) {
		shape = mouseCursorDefault
	}
	dst = append(dst, "\x1b]22;"...)
	dst = append(dst, shape...)
	dst = append(dst, '\x07')
	return dst
}

func (a *App) syncMouseCursorShape(mx, my int, btns tcell.ButtonMask) {
	if !a.termCaps.MouseCursor {
		return
	}
	fs, ok := a.screen.(*fastScreen)
	if !ok {
		return
	}
	fs.setMouseCursor(a.cursorShapeAt(mx, my, btns))
}

func (a *App) refreshHoverCursor() {
	if !a.hasMousePos || !a.termCaps.MouseCursor {
		return
	}
	a.syncMouseCursorShape(a.lastMouseX, a.lastMouseY, a.lastMouseBtns)
}

func (a *App) cursorShapeAt(mx, my int, btns tcell.ButtonMask) string {
	if mx < 0 || my < 0 || mx >= a.width || my >= a.height {
		return mouseCursorDefault
	}

	// Active drags keep their locked cursor shape even when drifting outside the hit column.
	if a.draggingScrollbar && btns&tcell.Button1 != 0 {
		return mouseCursorGrabbing
	}
	if a.marqueeDragActive && btns&tcell.Button1 != 0 {
		return mouseCursorGrabbing
	}
	if a.draggingCommitHdr && btns&tcell.Button1 != 0 {
		return mouseCursorNSResize
	}
	if a.draggingAgentDrawer && btns&tcell.Button1 != 0 {
		return mouseCursorNSResize
	}
	if a.draggingSidebar && btns&tcell.Button1 != 0 {
		return mouseCursorEWResize
	}
	if a.sel.dragging && btns&tcell.Button1 != 0 {
		return mouseCursorText
	}

	// Modal overlays own pointer shapes while visible so background elements don't bleed through.
	if a.showHelp {
		return mouseCursorDefault
	}
	if a.showAgentPicker {
		bx, by, bw, bh := a.agentBox[0], a.agentBox[1], a.agentBox[2], a.agentBox[3]
		if bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh {
			if my == by+1 {
				for _, th := range a.agentTabHits {
					if th[1] > th[0] && mx >= th[0] && mx < th[1] {
						return mouseCursorPointer
					}
				}
			}
			if my == by+2 {
				return mouseCursorText
			}
			for _, rh := range a.agentRowHits {
				if rh.y == my {
					return mouseCursorPointer
				}
			}
		}
		return mouseCursorDefault
	}
	if a.showSearchModal {
		bx, by, bw, bh := a.searchBox[0], a.searchBox[1], a.searchBox[2], a.searchBox[3]
		if bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh {
			for _, th := range a.searchTabHits {
				if th.y == my && th.endX > th.startX && mx >= th.startX && mx < th.endX {
					return mouseCursorPointer
				}
			}
			if my == by+2 {
				return mouseCursorText
			}
			for _, rh := range a.searchRowHits {
				if rh.y == my {
					return mouseCursorPointer
				}
			}
		}
		return mouseCursorDefault
	}
	if a.showPalette {
		bx, by, bw, bh := a.paletteBox[0], a.paletteBox[1], a.paletteBox[2], a.paletteBox[3]
		if bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh {
			if my == by+1 {
				return mouseCursorText
			}
			cmds := a.paletteCommands()
			rowIdx := a.paletteStart + (my - (by + 3))
			if my >= by+3 && my < by+bh-1 && rowIdx >= 0 && rowIdx < len(cmds) {
				return mouseCursorPointer
			}
		}
		return mouseCursorDefault
	}
	if a.ctxMenuOpen {
		bx, by, bw, bh := a.ctxMenuBox[0], a.ctxMenuBox[1], a.ctxMenuBox[2], a.ctxMenuBox[3]
		if bw > 0 && mx >= bx && mx < bx+bw && my >= by+1 && my < by+bh-1 {
			idx := my - (by + 1)
			if idx >= 0 && idx < len(a.ctxMenuItems) && !a.ctxMenuItems[idx].separator && a.ctxMenuItems[idx].action != nil {
				return mouseCursorPointer
			}
		}
		return mouseCursorDefault
	}
	if a.activeMenu != menuNone {
		if my == 0 {
			for _, sp := range a.menuSpecs() {
				if mx >= sp.left && mx < sp.left+sp.width {
					return mouseCursorPointer
				}
			}
			for _, mp := range a.modePillHits {
				if mx >= mp.startX && mx < mp.endX {
					return mouseCursorPointer
				}
			}
		}
		if a.activeMenu == menuView && a.themeSubOpen {
			sx, sy, sw, sh := a.themeSubBox[0], a.themeSubBox[1], a.themeSubBox[2], a.themeSubBox[3]
			if sw > 0 && mx >= sx && mx < sx+sw && my >= sy && my < sy+sh {
				subItems := a.menuItems(menuTheme)
				idx := a.themeSubScroll + (my - (sy + 1))
				if idx >= 0 && idx < len(subItems) && !subItems[idx].separator && subItems[idx].action != nil {
					return mouseCursorPointer
				}
			}
		}
		bx, by, bw, bh := a.menuBox[0], a.menuBox[1], a.menuBox[2], a.menuBox[3]
		if bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh {
			items := a.menuItems(a.activeMenu)
			idx := a.menuScroll + (my - (by + 1))
			if idx >= 0 && idx < len(items) && !items[idx].separator && (items[idx].action != nil || items[idx].submenu != menuNone) {
				return mouseCursorPointer
			}
		}
		return mouseCursorDefault
	}

	// Top menu bar (row 0).
	if my == 0 {
		if a.width >= 60 {
			for _, sp := range a.menuSpecs() {
				if mx >= sp.left && mx < sp.left+sp.width {
					return mouseCursorPointer
				}
			}
			for _, mp := range a.modePillHits {
				if mx >= mp.startX && mx < mp.endX {
					return mouseCursorPointer
				}
			}
		} else if mx >= 1 && mx < 11 {
			return mouseCursorPointer
		}
		if a.commitHash != "" &&
			((a.commitCopyHit[1] > a.commitCopyHit[0] && mx >= a.commitCopyHit[0] && mx < a.commitCopyHit[1]) ||
				(a.commitIDHit[1] > a.commitIDHit[0] && mx >= a.commitIDHit[0] && mx < a.commitIDHit[1])) {
			return mouseCursorPointer
		}
		if a.showCommitsSidebar && a.marqueeGap[1] > a.marqueeGap[0] &&
			mx >= a.marqueeGap[0] && mx < a.marqueeGap[1] &&
			a.marqueeText != "" && textDisplayWidth(a.marqueeText) > (a.marqueeGap[1]-a.marqueeGap[0]) {
			return mouseCursorGrab
		}
		return mouseCursorDefault
	}

	// Bottom footer / active filter or note input bar.
	if my == a.height-1 {
		if a.inputMode != inputNone {
			return mouseCursorText
		}
		if (a.filterClearHit[1] > a.filterClearHit[0] && mx >= a.filterClearHit[0] && mx < a.filterClearHit[1]) ||
			(a.findPillOpenHit[1] > a.findPillOpenHit[0] && mx >= a.findPillOpenHit[0] && mx < a.findPillOpenHit[1]) ||
			(a.findPillPrevHit[1] > a.findPillPrevHit[0] && mx >= a.findPillPrevHit[0] && mx < a.findPillPrevHit[1]) ||
			(a.findPillNextHit[1] > a.findPillNextHit[0] && mx >= a.findPillNextHit[0] && mx < a.findPillNextHit[1]) ||
			(a.findPillClearHit[1] > a.findPillClearHit[0] && mx >= a.findPillClearHit[0] && mx < a.findPillClearHit[1]) ||
			(a.astBtnHit[1] > a.astBtnHit[0] && mx >= a.astBtnHit[0] && mx < a.astBtnHit[1]) ||
			(a.footerModeHit[1] > a.footerModeHit[0] && mx >= a.footerModeHit[0] && mx < a.footerModeHit[1]) ||
			(a.footerMDHit[1] > a.footerMDHit[0] && mx >= a.footerMDHit[0] && mx < a.footerMDHit[1]) ||
			(a.footerHelpHit[1] > a.footerHelpHit[0] && mx >= a.footerHelpHit[0] && mx < a.footerHelpHit[1]) {
			return mouseCursorPointer
		}
		return mouseCursorDefault
	}

	sw := a.sidebarWidth()
	sidebarX, borderX, diffX, diffW := a.sidebarBounds(a.width)
	if borderX >= 0 && mx == borderX && my >= topBodyY && my < a.height-1 {
		return mouseCursorEWResize
	}
	inSidebar := sw > 0 && mx >= sidebarX && mx < sidebarX+sw

	// Permanent 3-row agent prompt bar (aligned under right diff pane when sidebar is visible).
	promptH := a.commitPromptBarHeight()
	if promptH > 0 {
		promptTop := a.height - 1 - promptH
		promptStartX := 0
		if diffX > 0 && diffW >= 20 {
			promptStartX = diffX
		}
		if mx >= promptStartX && my >= promptTop && my < a.height-1 {
			if my == promptTop+1 {
				return mouseCursorText
			}
			return mouseCursorDefault
		}
	}

	// Left sidebar (commit cards in Commit Mode; file & directory rows in Diff Mode).
	if inSidebar && my >= topBodyY && my < a.height-1 {
		if a.showCommitsSidebar {
			for _, ch := range a.commitHits {
				if my >= ch.startY && my < ch.endY {
					return mouseCursorPointer
				}
			}
			return mouseCursorDefault
		}
		row := a.sidebarScroll + (my - topBodyY)
		if rows := a.sidebarRows(sw); row >= 0 && row < len(rows) {
			return mouseCursorPointer
		}
		return mouseCursorDefault
	}

	// Pointer cursor over inline agent card controls (toggle, delete, copy, deeper, add).
	for _, bh := range a.agentRespBtns {
		if bh.y == my && mx >= bh.startX && mx < bh.endX {
			return mouseCursorPointer
		}
	}
	// Right diff pane.
	for _, lh := range a.linkHits {
		if lh.y == my && mx >= lh.startX && mx < lh.endX {
			return mouseCursorPointer
		}
	}
	if a.agentRespOpen && !a.agentRespAnchored && a.agentRespBox[2] > 0 && a.agentRespBox[3] > 0 {
		bx, by, bw := a.agentRespBox[0], a.agentRespBox[1], a.agentRespBox[2]
		if my == by && mx >= bx && mx < bx+bw {
			return mouseCursorNSResize
		}
	}
	if a.showCommitsSidebar && a.commitMeta != nil && a.commitHdrBox[2] > 0 && a.commitHdrBox[3] > 0 {
		bx, by, bw, bh := a.commitHdrBox[0], a.commitHdrBox[1], a.commitHdrBox[2], a.commitHdrBox[3]
		if my == by+bh-1 && mx >= bx && mx < bx+bw {
			return mouseCursorNSResize
		}
	}
	bodyH := a.bodyH()
	diffTop := a.diffTopY()
	diffEnd := diffTop + bodyH
	sbX := diffX + diffW - 1
	if my >= diffTop && my < diffEnd && mx >= diffX && mx < diffX+diffW {
		hasSB := a.maxDiffScroll(bodyH) > 0 && diffW > 20
		if hasSB && mx == sbX {
			return mouseCursorGrab
		}
		for _, fh := range a.fileActionHits {
			if fh.y == my && mx >= fh.startX && mx < fh.endX {
				return mouseCursorPointer
			}
		}
		for _, fbh := range a.fileBarHits {
			if fbh.y == my && mx >= fbh.startX && mx < fbh.endX {
				if fbh.fileIdx >= 0 && fbh.fileIdx < len(a.slots) && isPDFPath(a.slots[fbh.fileIdx].entry.Path) {
					return mouseCursorPointer
				}
			}
		}
		for _, lh := range a.linkHits {
			if lh.y == my && mx >= lh.startX && mx < lh.endX {
				return mouseCursorPointer
			}
		}
		for _, gh := range a.gapHits {
			if gh.y == my {
				return mouseCursorPointer
			}
		}
		if _, ok := a.findCodeRowAt(mx, my); ok {
			return mouseCursorText
		}
	}

	return mouseCursorDefault
}

const kittyChunkSize = 4096

// encodeKittyPNG encodes PNG bytes as chunked Kitty Graphics Protocol escape
// sequences (a=T,f=100,t=d,q=2) sized to cols x rows terminal cells.
func encodeKittyPNG(dst, pngData []byte, cols, rows int, id uint32) []byte {
	if len(pngData) == 0 || cols <= 0 || rows <= 0 {
		return dst
	}
	enc := base64.StdEncoding.EncodeToString(pngData)
	for off := 0; off < len(enc); off += kittyChunkSize {
		end := off + kittyChunkSize
		more := 1
		if end >= len(enc) {
			end = len(enc)
			more = 0
		}
		dst = append(dst, "\x1b_G"...)
		if off == 0 {
			dst = append(dst, "a=T,f=100,t=d,q=2,i="...)
			dst = appendUint(dst, int(id))
			dst = append(dst, ",c="...)
			dst = appendUint(dst, cols)
			dst = append(dst, ",r="...)
			dst = appendUint(dst, rows)
			dst = append(dst, ",m="...)
			dst = appendUint(dst, more)
		} else {
			dst = append(dst, "m="...)
			dst = appendUint(dst, more)
		}
		dst = append(dst, ';')
		dst = append(dst, enc[off:end]...)
		dst = append(dst, "\x1b\\"...)
	}
	return dst
}

// appendKittyClearImage emits a quiet delete command for image id.
func appendKittyClearImage(dst []byte, id uint32) []byte {
	dst = append(dst, "\x1b_Ga=d,d=i,i="...)
	dst = appendUint(dst, int(id))
	dst = append(dst, ",q=2\x1b\\"...)
	return dst
}

// formatWindowTitle returns a concise title for the terminal window/tab.
func (a *App) formatWindowTitle() string {
	label := a.opts.Label
	if label == "" {
		label = "working tree"
	}
	label = sanitizeTermText(label)
	var b strings.Builder
	b.Grow(len(label) + 28)
	b.WriteString("gdiff · ")
	b.WriteString(label)
	if len(a.slots) > 0 {
		b.WriteString(" (")
		var tmp [16]byte
		n := appendUint(tmp[:0], len(a.slots))
		b.Write(n)
		if len(a.slots) == 1 {
			b.WriteString(" file)")
		} else {
			b.WriteString(" files)")
		}
	}
	return b.String()
}

func (a *App) hasActiveDiffLoad() bool {
	if len(a.slots) == 0 || a.loadedCount >= len(a.slots) {
		return false
	}
	a.mu.Lock()
	nonWatchBusy := false
	for idx := range a.inFlight {
		if idx >= 0 && idx < len(a.slots) && !a.slots[idx].watchReload {
			nonWatchBusy = true
			break
		}
	}
	if !nonWatchBusy {
		for _, job := range a.workQueue {
			if job.idx >= 0 && job.idx < len(a.slots) && !a.slots[job.idx].watchReload {
				nonWatchBusy = true
				break
			}
		}
	}
	a.mu.Unlock()
	if nonWatchBusy {
		return true
	}
	for i := range a.slots {
		if a.slots[i].loading && !a.slots[i].watchReload {
			return true
		}
	}
	vis := a.visibleFileRange(0)
	for i := vis.start; i <= vis.end && i < len(a.slots); i++ {
		if i < 0 {
			continue
		}
		s := &a.slots[i]
		if !s.watchReload && !s.collapsed && !s.entry.Binary && (s.diff == nil || !s.diff.Loaded) {
			return true
		}
	}
	return false
}

func (a *App) syncTerminalChrome() {
	fs, ok := a.screen.(*fastScreen)
	if !ok {
		return
	}
	if a.termCaps.WindowTitle {
		label := a.opts.Label
		if label == "" {
			label = "working tree"
		}
		if label != a.lastTitleLabel || len(a.slots) != a.lastTitleFiles {
			a.lastTitleLabel = label
			a.lastTitleFiles = len(a.slots)
			fs.setWindowTitle(a.formatWindowTitle())
		}
	}
	if a.termCaps.ProgressBar {
		if a.hasActiveDiffLoad() {
			pct := (a.loadedCount * 100) / len(a.slots)
			fs.setLoadProgress(pct)
		} else {
			fs.setLoadProgress(-1)
		}
	}
}

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// loadSafePNG reads a PNG file confined strictly inside RepoDir via os.OpenRoot
// (capped at 2 MiB with symlink-escape and magic-header checks) for inline Kitty previews.
func (a *App) loadSafePNG(relPath string) []byte {
	if a.opts.RepoDir == "" || relPath == "" {
		return nil
	}
	if a.pngCache != nil {
		if data, ok := a.pngCache[relPath]; ok {
			return data
		}
	}
	cacheResult := func(data []byte) []byte {
		if a.pngCache == nil {
			a.pngCache = make(map[string][]byte)
		}
		a.pngCache[relPath] = data
		return data
	}
	clean := filepath.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
		return cacheResult(nil)
	}
	root, err := os.OpenRoot(a.opts.RepoDir)
	if err != nil {
		return cacheResult(nil)
	}
	defer func() { _ = root.Close() }()

	info, err := root.Stat(clean)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > 2<<20 {
		return cacheResult(nil)
	}
	data, err := root.ReadFile(clean)
	if err != nil || !bytes.HasPrefix(data, pngMagic) {
		return cacheResult(nil)
	}
	return cacheResult(data)
}
