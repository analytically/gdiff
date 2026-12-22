package tui

import (
	"io"
	"os"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// fastCell is a compact 8-byte value matching cache-line-friendly layout:
// comparing two cells compiles to a single 64-bit integer comparison with
// zero runtime.memequal or tcell.Style string-field checks.
type fastCell struct {
	ch      rune
	width   uint8  // 1 or 2; 0 = trailing continuation cell of a wide rune
	_       uint8  // reserved
	styleID uint16 // index into fastScreen.styles
}

// fastScreen wraps a tcell.Screen (keeping its raw mode, event polling, mouse,
// and resize handling) while replacing cell-buffer drawing and Show() with a
// compact flat cell grid (8 bytes/cell) and a single-write DEC-2026 synchronized
// ANSI frame emitter.
type styleKey struct {
	fg      tcell.Color
	bg      tcell.Color
	attr    tcell.AttrMask
	ulStyle tcell.UnderlineStyle
	ulColor tcell.Color
}

type fastScreen struct {
	tcell.Screen
	out   io.Writer
	w, h  int
	front []fastCell
	back  []fastCell
	comb  map[int][]rune
	// Optional per-cell OSC 8 hyperlinks (nil unless a link is emitted on the frame).
	activeURL string
	frontURLs map[int]string
	backURLs  map[int]string
	rowHasURL []bool
	styles    []tcell.Style
	styleKeys []styleKey
	// O(1) lookup by compact value key (no string comparison from tcell.Style).
	styleIdx map[styleKey]uint16
	// 1-slot hot cache so consecutive runs with the same style skip map lookup.
	lastKey     styleKey
	lastStyleID uint16
	// Precomputed SGR byte sequences per styleID.
	styleSGR [][]byte
	buf      []byte
	synced   bool
	useRaw   bool

	// Deduplicated terminal chrome state (OSC 2 title, OSC 9;4 progress, OSC 22 cursor, Kitty image).
	lastTitle       string
	lastProgress    int
	progressInit    bool
	lastCursorShape string
	cursorTouched   bool
	activeImage     uint32
	pendingPre      []byte
	pendingPost     []byte
}

func newFastScreen(base tcell.Screen, out io.Writer) *fastScreen {
	w, h := base.Size()
	fg, bg, attr := tcell.StyleDefault.Decompose()
	defKey := styleKey{fg: fg, bg: bg, attr: attr}
	fs := &fastScreen{
		Screen:      base,
		out:         out,
		styles:      []tcell.Style{tcell.StyleDefault},
		styleKeys:   []styleKey{defKey},
		styleIdx:    map[styleKey]uint16{defKey: 0},
		styleSGR:    [][]byte{[]byte("\x1b[0m")},
		lastKey:     defKey,
		lastStyleID: 0,
		buf:         make([]byte, 0, 32*1024),
		useRaw:      out != nil && base.Colors() >= 256,
	}
	fs.resizeBuf(w, h)
	return fs
}

func shouldUseFastScreen(base tcell.Screen) bool {
	if os.Getenv("GDIFF_NO_FASTSCREEN") == "1" {
		return false
	}
	if base.Colors() < 256 {
		return false
	}
	info, err := os.Stdout.Stat()
	if err != nil || (info.Mode()&os.ModeCharDevice) == 0 {
		return false
	}
	return true
}

func (fs *fastScreen) setWindowTitle(title string) {
	if !fs.useRaw || title == fs.lastTitle {
		return
	}
	fs.lastTitle = title
	fs.pendingPre = appendOSC2Title(fs.pendingPre, title)
}

func (fs *fastScreen) setLoadProgress(pct int) {
	if !fs.useRaw {
		return
	}
	if fs.progressInit && pct == fs.lastProgress {
		return
	}
	fs.progressInit = true
	fs.lastProgress = pct
	fs.pendingPre = appendOSC94Progress(fs.pendingPre, pct)
}

func (fs *fastScreen) setMouseCursor(shape string) {
	if !fs.useRaw || fs.out == nil {
		return
	}
	if shape == "" {
		shape = mouseCursorDefault
	}
	if shape == fs.lastCursorShape {
		return
	}
	fs.lastCursorShape = shape
	fs.cursorTouched = true
	var tmp [32]byte
	_, _ = fs.out.Write(appendOSC22Cursor(tmp[:0], shape))
}

func (fs *fastScreen) setActiveURL(url string) {
	fs.activeURL = url
}

func (fs *fastScreen) highlightCellBG(x, y int, bg tcell.Color) {
	if x < 0 || y < 0 || x >= fs.w || y >= fs.h {
		return
	}
	if !fs.useRaw {
		ch, comb, st, width := fs.Screen.GetContent(x, y)
		if width == 0 {
			if x > 0 {
				lch, lcomb, lst, lw := fs.Screen.GetContent(x-1, y)
				if lw == 2 {
					fs.Screen.SetContent(x-1, y, lch, lcomb, lst.Background(bg))
				}
			}
			return
		}
		if ch == 0 {
			ch = ' '
		}
		fs.Screen.SetContent(x, y, ch, comb, st.Background(bg))
		return
	}
	idx := y*fs.w + x
	c := fs.back[idx]
	if int(c.styleID) >= len(fs.styles) {
		return
	}
	sid := fs.internStyle(fs.styles[c.styleID].Background(bg))
	c.styleID = sid
	fs.back[idx] = c
	if c.width == 2 && x+1 < fs.w && fs.back[idx+1].width == 0 {
		next := fs.back[idx+1]
		if int(next.styleID) < len(fs.styles) {
			next.styleID = fs.internStyle(fs.styles[next.styleID].Background(bg))
		} else {
			next.styleID = sid
		}
		fs.back[idx+1] = next
	} else if c.width == 0 && x > 0 && fs.back[idx-1].width == 2 {
		prev := fs.back[idx-1]
		if int(prev.styleID) < len(fs.styles) {
			prev.styleID = fs.internStyle(fs.styles[prev.styleID].Background(bg))
		} else {
			prev.styleID = sid
		}
		fs.back[idx-1] = prev
	}
}

func (fs *fastScreen) recordCellURL(idx int) {
	if fs.activeURL == "" {
		if len(fs.backURLs) > 0 {
			delete(fs.backURLs, idx)
		}
		return
	}
	if fs.backURLs == nil {
		fs.backURLs = make(map[int]string)
	}
	if fs.w > 0 {
		row := idx / fs.w
		if len(fs.rowHasURL) < fs.h {
			fs.rowHasURL = make([]bool, fs.h)
		}
		if row >= 0 && row < len(fs.rowHasURL) {
			fs.rowHasURL[row] = true
		}
	}
	fs.backURLs[idx] = fs.activeURL
}

func (fs *fastScreen) placeKittyPNG(x, y, cols, rows int, id uint32, pngData []byte) {
	if !fs.useRaw || len(pngData) == 0 || cols <= 0 || rows <= 0 {
		return
	}
	if fs.activeImage != 0 && fs.activeImage != id {
		fs.pendingPost = appendKittyClearImage(fs.pendingPost, fs.activeImage)
	}
	fs.pendingPost = appendCursorPos(fs.pendingPost, y+1, x+1)
	fs.pendingPost = encodeKittyPNG(fs.pendingPost, pngData, cols, rows, id)
	fs.activeImage = id
}

func (fs *fastScreen) clearKittyImage() {
	if !fs.useRaw || fs.activeImage == 0 {
		return
	}
	fs.pendingPost = appendKittyClearImage(fs.pendingPost, fs.activeImage)
	fs.activeImage = 0
}

func (fs *fastScreen) internStyle(st tcell.Style) uint16 {
	fg, bg, attr := st.Decompose()
	k := styleKey{
		fg:      fg,
		bg:      bg,
		attr:    attr,
		ulStyle: st.GetUnderlineStyle(),
		ulColor: st.GetUnderlineColor(),
	}
	if k == fs.lastKey {
		return fs.lastStyleID
	}
	if id, ok := fs.styleIdx[k]; ok {
		fs.lastKey = k
		fs.lastStyleID = id
		return id
	}
	if len(fs.styles) >= 65535 {
		// Safety cap: recycle table, zero cell IDs, and force full repaint on next Show.
		fs.styles = fs.styles[:1]
		fs.styleKeys = fs.styleKeys[:1]
		fs.styleSGR = fs.styleSGR[:1]
		dfg, dbg, dattr := tcell.StyleDefault.Decompose()
		dk := styleKey{fg: dfg, bg: dbg, attr: dattr}
		fs.styleKeys[0] = dk
		fs.styleIdx = map[styleKey]uint16{dk: 0}
		clear(fs.front)
		clear(fs.back)
		fs.synced = false
	}
	id := uint16(len(fs.styles))
	fs.styles = append(fs.styles, st)
	fs.styleKeys = append(fs.styleKeys, k)
	fs.styleSGR = append(fs.styleSGR, appendSGR(nil, st))
	fs.styleIdx[k] = id
	fs.lastKey = k
	fs.lastStyleID = id
	return id
}

func (fs *fastScreen) resizeBuf(w, h int) {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	if w == fs.w && h == fs.h && len(fs.back) == w*h {
		return
	}
	fs.w, fs.h = w, h
	n := w * h
	if cap(fs.front) < n {
		fs.front = make([]fastCell, n)
	} else {
		fs.front = fs.front[:n]
		clear(fs.front)
	}
	if cap(fs.back) < n {
		fs.back = make([]fastCell, n)
	} else {
		fs.back = fs.back[:n]
		clear(fs.back)
	}
	if len(fs.comb) > 0 {
		clear(fs.comb)
	}
	if len(fs.backURLs) > 0 {
		clear(fs.backURLs)
	}
	if len(fs.frontURLs) > 0 {
		clear(fs.frontURLs)
	}
	if cap(fs.rowHasURL) < h {
		fs.rowHasURL = make([]bool, h)
	} else {
		fs.rowHasURL = fs.rowHasURL[:h]
		clear(fs.rowHasURL)
	}
	fs.synced = false
}

func (fs *fastScreen) ensureSize() {
	w, h := fs.Screen.Size()
	if w != fs.w || h != fs.h {
		fs.resizeBuf(w, h)
	}
}

func (fs *fastScreen) Size() (int, int) {
	fs.ensureSize()
	return fs.w, fs.h
}

func (fs *fastScreen) Clear() {
	fs.Fill(' ', tcell.StyleDefault)
}

func sanitizeCellRune(r rune) rune {
	if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || !utf8.ValidRune(r) {
		return ' '
	}
	return r
}

func (fs *fastScreen) Fill(r rune, st tcell.Style) {
	r = sanitizeCellRune(r)
	if !fs.useRaw {
		fs.Screen.Fill(r, st)
		return
	}
	fs.ensureSize()
	sid := fs.internStyle(st)
	c := fastCell{ch: r, width: 1, styleID: sid}
	back := fs.back
	for i := range back {
		back[i] = c
	}
	if len(fs.comb) > 0 {
		clear(fs.comb)
	}
	if len(fs.backURLs) > 0 {
		clear(fs.backURLs)
	}
}

// prepareCellWrite clears any orphaned wide-glyph half cells when overwriting x (and x+1 if rw==2).
func (fs *fastScreen) prepareCellWrite(x, idx int, rw uint8) {
	c := fs.back[idx]
	if c.width == 0 && x > 0 && fs.back[idx-1].width == 2 {
		prev := fs.back[idx-1]
		fs.back[idx-1] = fastCell{ch: ' ', width: 1, styleID: prev.styleID}
	} else if c.width == 2 && rw == 1 && x+1 < fs.w {
		next := fs.back[idx+1]
		fs.back[idx+1] = fastCell{ch: ' ', width: 1, styleID: next.styleID}
	}
	if rw == 2 && x+1 < fs.w {
		next := fs.back[idx+1]
		if next.width == 2 && x+2 < fs.w {
			tail := fs.back[idx+2]
			fs.back[idx+2] = fastCell{ch: ' ', width: 1, styleID: tail.styleID}
		}
	}
}

func (fs *fastScreen) SetContent(x, y int, primary rune, combining []rune, st tcell.Style) {
	primary = sanitizeCellRune(primary)
	if !fs.useRaw {
		fs.Screen.SetContent(x, y, primary, combining, st)
		return
	}
	if x < 0 || y < 0 || x >= fs.w || y >= fs.h {
		return
	}
	sid := fs.internStyle(st)
	rw := uint8(1)
	if primary >= utf8.RuneSelf {
		var tmp [utf8.UTFMax]byte
		n := utf8.EncodeRune(tmp[:], primary)
		if uniseg.StringWidth(string(tmp[:n])) == 2 {
			if x+1 >= fs.w {
				primary = ' '
				rw = 1
			} else {
				rw = 2
			}
		}
	}
	idx := y*fs.w + x
	fs.prepareCellWrite(x, idx, rw)
	fs.back[idx] = fastCell{ch: primary, width: rw, styleID: sid}
	fs.recordCellURL(idx)
	if rw == 2 && x+1 < fs.w {
		fs.back[idx+1] = fastCell{ch: 0, width: 0, styleID: sid}
		fs.recordCellURL(idx + 1)
	}
	if len(combining) > 0 {
		var cp []rune
		for _, cr := range combining {
			if cr >= 0x20 && cr != 0x7f && (cr < 0x80 || cr > 0x9f) && utf8.ValidRune(cr) {
				if cp == nil {
					cp = make([]rune, 0, len(combining))
				}
				cp = append(cp, cr)
			}
		}
		if len(cp) > 0 {
			if fs.comb == nil {
				fs.comb = make(map[int][]rune)
			}
			fs.comb[idx] = cp
		} else if len(fs.comb) > 0 {
			delete(fs.comb, idx)
		}
	} else if len(fs.comb) > 0 {
		delete(fs.comb, idx)
	}
}

func (fs *fastScreen) Put(x, y int, str string, st tcell.Style) (string, int) {
	if !fs.useRaw {
		return fs.Screen.Put(x, y, str, st)
	}
	if len(str) == 0 || x < 0 || y < 0 || x >= fs.w || y >= fs.h {
		return "", 0
	}
	sid := fs.internStyle(st)
	b := str[0]
	if b < utf8.RuneSelf {
		idx := y*fs.w + x
		fs.prepareCellWrite(x, idx, 1)
		fs.back[idx] = fastCell{ch: sanitizeCellRune(rune(b)), width: 1, styleID: sid}
		fs.recordCellURL(idx)
		if len(fs.comb) > 0 {
			delete(fs.comb, idx)
		}
		return str[1:], 1
	}
	r, size := utf8.DecodeRuneInString(str)
	if r == utf8.RuneError && size == 1 {
		r = ' '
	} else {
		r = sanitizeCellRune(r)
	}
	rw := 1
	if r >= utf8.RuneSelf {
		rw = uniseg.StringWidth(str[:size])
	}
	if rw < 1 {
		rw = 1
	}
	if rw > 2 {
		rw = 2
	}
	if rw == 2 && x+1 >= fs.w {
		r = ' '
		rw = 1
	}
	idx := y*fs.w + x
	fs.prepareCellWrite(x, idx, uint8(rw))
	fs.back[idx] = fastCell{ch: r, width: uint8(rw), styleID: sid}
	fs.recordCellURL(idx)
	if rw == 2 && x+1 < fs.w {
		fs.back[idx+1] = fastCell{ch: 0, width: 0, styleID: sid}
		fs.recordCellURL(idx + 1)
	}
	if len(fs.comb) > 0 {
		delete(fs.comb, idx)
	}
	return str[size:], rw
}

func (fs *fastScreen) PutStr(x, y int, str string) {
	fs.PutStrStyled(x, y, str, tcell.StyleDefault)
}

func (fs *fastScreen) PutStrStyled(x, y int, str string, st tcell.Style) {
	if !fs.useRaw {
		fs.Screen.PutStrStyled(x, y, str, st)
		return
	}
	if y < 0 || y >= fs.h || len(str) == 0 {
		return
	}
	sid := fs.internStyle(st)
	back := fs.back
	hasComb := len(fs.comb) > 0
	hasURL := fs.activeURL != "" || len(fs.backURLs) > 0
	rowBase := y * fs.w
	cx := x
	// Fast path when no combining runes or hyperlinks are active (99%+ of diff frames).
	if !hasComb && !hasURL {
		for i := 0; i < len(str) && cx < fs.w; {
			b := str[i]
			if b < utf8.RuneSelf {
				if cx >= 0 {
					idx := rowBase + cx
					if back[idx].width != 1 {
						fs.prepareCellWrite(cx, idx, 1)
					}
					ch := rune(b)
					if b < 0x20 || b == 0x7f {
						ch = ' '
					}
					back[idx] = fastCell{ch: ch, width: 1, styleID: sid}
				}
				cx++
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(str[i:])
			rw := 1
			if r == utf8.RuneError && size == 1 {
				r = ' '
			} else {
				r = sanitizeCellRune(r)
				if r >= utf8.RuneSelf {
					rw = uniseg.StringWidth(str[i : i+size])
				}
			}
			if rw < 1 {
				rw = 1
			}
			if rw > 2 {
				rw = 2
			}
			if cx+rw > fs.w {
				break
			}
			if cx >= 0 {
				idx := rowBase + cx
				fs.prepareCellWrite(cx, idx, uint8(rw))
				back[idx] = fastCell{ch: r, width: uint8(rw), styleID: sid}
				if rw == 2 && cx+1 < fs.w {
					back[idx+1] = fastCell{ch: 0, width: 0, styleID: sid}
				}
			}
			cx += rw
			i += size
		}
		return
	}
	for i := 0; i < len(str) && cx < fs.w; {
		b := str[i]
		if b < utf8.RuneSelf {
			if cx >= 0 {
				idx := rowBase + cx
				fs.prepareCellWrite(cx, idx, 1)
				back[idx] = fastCell{ch: sanitizeCellRune(rune(b)), width: 1, styleID: sid}
				if hasURL {
					fs.recordCellURL(idx)
				}
				if hasComb {
					delete(fs.comb, idx)
				}
			}
			cx++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(str[i:])
		rw := 1
		if r == utf8.RuneError && size == 1 {
			r = ' '
		} else {
			r = sanitizeCellRune(r)
			if r >= utf8.RuneSelf {
				rw = uniseg.StringWidth(str[i : i+size])
			}
		}
		if rw < 1 {
			rw = 1
		}
		if rw > 2 {
			rw = 2
		}
		if cx+rw > fs.w {
			break
		}
		if cx >= 0 {
			idx := rowBase + cx
			fs.prepareCellWrite(cx, idx, uint8(rw))
			back[idx] = fastCell{ch: r, width: uint8(rw), styleID: sid}
			if hasURL {
				fs.recordCellURL(idx)
			}
			if rw == 2 && cx+1 < fs.w {
				back[idx+1] = fastCell{ch: 0, width: 0, styleID: sid}
				if hasURL {
					fs.recordCellURL(idx + 1)
				}
			}
			if hasComb {
				delete(fs.comb, idx)
			}
		}
		cx += rw
		i += size
	}
}

func (fs *fastScreen) Get(x, y int) (string, tcell.Style, int) {
	if !fs.useRaw {
		return fs.Screen.Get(x, y)
	}
	if x < 0 || y < 0 || x >= fs.w || y >= fs.h {
		return "", tcell.StyleDefault, 0
	}
	c := fs.back[y*fs.w+x]
	st := fs.styles[c.styleID]
	if c.ch == 0 {
		return "", st, int(c.width)
	}
	return string(c.ch), st, int(c.width)
}

func (fs *fastScreen) GetContent(x, y int) (rune, []rune, tcell.Style, int) {
	if !fs.useRaw {
		return fs.Screen.GetContent(x, y)
	}
	if x < 0 || y < 0 || x >= fs.w || y >= fs.h {
		return 0, nil, tcell.StyleDefault, 0
	}
	idx := y*fs.w + x
	c := fs.back[idx]
	return c.ch, fs.comb[idx], fs.styles[c.styleID], int(c.width)
}

func (fs *fastScreen) Sync() {
	if !fs.useRaw {
		fs.Screen.Sync()
		return
	}
	fs.ensureSize()
	fs.synced = false
	fs.Show()
}

func (fs *fastScreen) Show() {
	if !fs.useRaw {
		fs.Screen.Show()
		return
	}
	fs.ensureSize()
	buf := fs.buf[:0]
	if len(fs.pendingPre) > 0 {
		buf = append(buf, fs.pendingPre...)
		fs.pendingPre = fs.pendingPre[:0]
	}
	// Begin DEC synchronized update + hide cursor for tear-free frames.
	buf = append(buf, "\x1b[?2026h\x1b[?25l"...)
	full := !fs.synced
	if full {
		buf = append(buf, "\x1b[0m\x1b[2J\x1b[H"...)
	}

	var (
		hasStyle bool
		curSID   uint16
		curURL   string
		lastX    = -1
		lastY    = -1
		w, h     = fs.w, fs.h
		back     = fs.back
		front    = fs.front
		styleSGR = fs.styleSGR
		hasComb  = len(fs.comb) > 0
		hasURLs  = len(fs.backURLs) > 0 || len(fs.frontURLs) > 0
	)

	for y := 0; y < h; y++ {
		rowBase := y * w
		if !hasURLs || y >= len(fs.rowHasURL) || !fs.rowHasURL[y] {
			for x := 0; x < w; x++ {
				idx := rowBase + x
				c := back[idx]
				if !full && c == front[idx] {
					continue
				}
				front[idx] = c
				if c.width == 0 {
					continue
				}
				if lastY != y || lastX != x {
					buf = appendCursorPos(buf, y+1, x+1)
					lastY = y
					lastX = x
				}
				if curURL != "" {
					buf = appendOSC8(buf, "")
					curURL = ""
				}
				if !hasStyle || c.styleID != curSID {
					buf = fs.appendStyleTransition(buf, hasStyle, curSID, c.styleID, styleSGR)
					curSID = c.styleID
					hasStyle = true
				}
				ch := sanitizeCellRune(c.ch)
				if ch < utf8.RuneSelf {
					buf = append(buf, byte(ch))
				} else {
					buf = utf8.AppendRune(buf, ch)
				}
				if hasComb {
					for _, cr := range fs.comb[idx] {
						buf = utf8.AppendRune(buf, cr)
					}
				}
				if c.width == 2 {
					if x+1 < w {
						front[idx+1] = back[idx+1]
					}
					lastX += 2
				} else {
					lastX++
				}
			}
			continue
		}
		rowKeptURL := false
		for x := 0; x < w; x++ {
			idx := rowBase + x
			c := back[idx]
			cellURL := fs.backURLs[idx]
			prevURL := fs.frontURLs[idx]
			if cellURL != "" || prevURL != "" {
				rowKeptURL = true
			}
			if !full && c == front[idx] && cellURL == prevURL {
				continue
			}
			front[idx] = c
			if cellURL == "" {
				if fs.frontURLs != nil {
					delete(fs.frontURLs, idx)
				}
			} else {
				if fs.frontURLs == nil {
					fs.frontURLs = make(map[int]string)
				}
				fs.frontURLs[idx] = cellURL
			}
			if c.width == 0 {
				continue
			}
			if lastY != y || lastX != x {
				buf = appendCursorPos(buf, y+1, x+1)
				lastY = y
				lastX = x
			}
			if cellURL != curURL {
				buf = appendOSC8(buf, cellURL)
				curURL = cellURL
			}
			if !hasStyle || c.styleID != curSID {
				buf = fs.appendStyleTransition(buf, hasStyle, curSID, c.styleID, styleSGR)
				curSID = c.styleID
				hasStyle = true
			}
			ch := c.ch
			if ch == 0 {
				ch = ' '
			}
			if ch < utf8.RuneSelf {
				buf = append(buf, byte(ch))
			} else {
				buf = utf8.AppendRune(buf, ch)
			}
			if hasComb {
				for _, cr := range fs.comb[idx] {
					buf = utf8.AppendRune(buf, cr)
				}
			}
			if c.width == 2 {
				if x+1 < w {
					front[idx+1] = back[idx+1]
				}
				lastX += 2
			} else {
				lastX++
			}
		}
		if !rowKeptURL {
			fs.rowHasURL[y] = false
		}
	}
	if curURL != "" {
		buf = appendOSC8(buf, "")
	}
	if len(fs.pendingPost) > 0 {
		buf = append(buf, fs.pendingPost...)
		fs.pendingPost = fs.pendingPost[:0]
	}

	buf = append(buf, "\x1b[0m\x1b[?2026l"...)
	fs.buf = buf
	fs.synced = true
	_, _ = fs.out.Write(buf)
}

func (fs *fastScreen) Fini() {
	if fs.useRaw {
		var end [144]byte
		buf := end[:0]
		buf = append(buf, "\x1b]8;;\x07\x1b]9;4;0\x07"...)
		if fs.activeImage != 0 {
			buf = appendKittyClearImage(buf, fs.activeImage)
			fs.activeImage = 0
		}
		if fs.lastTitle != "" {
			buf = append(buf, "\x1b]2;\x07"...)
		}
		if fs.cursorTouched {
			buf = append(buf, "\x1b]22;\x07"...)
			fs.cursorTouched = false
			fs.lastCursorShape = ""
		}
		buf = append(buf, "\x1b[?2026l\x1b[0m\x1b[?25h"...)
		_, _ = fs.out.Write(buf)
	}
	fs.Screen.Fini()
}

func appendCursorPos(dst []byte, row, col int) []byte {
	dst = append(dst, '\x1b', '[')
	dst = appendUint(dst, row)
	dst = append(dst, ';')
	dst = appendUint(dst, col)
	dst = append(dst, 'H')
	return dst
}

func (fs *fastScreen) appendStyleTransition(dst []byte, hasPrev bool, prevSID, nextSID uint16, styleSGR [][]byte) []byte {
	if hasPrev && int(prevSID) < len(fs.styleKeys) && int(nextSID) < len(fs.styleKeys) {
		pk := fs.styleKeys[prevSID]
		nk := fs.styleKeys[nextSID]
		if pk.attr == nk.attr && pk.ulStyle == nk.ulStyle && pk.ulColor == nk.ulColor {
			if pk.bg == nk.bg {
				if nk.fg == tcell.ColorDefault {
					return append(dst, "\x1b[39m"...)
				}
				if r, g, b := nk.fg.RGB(); r >= 0 {
					dst = append(dst, "\x1b[38;2;"...)
					dst = appendUint(dst, int(r))
					dst = append(dst, ';')
					dst = appendUint(dst, int(g))
					dst = append(dst, ';')
					dst = appendUint(dst, int(b))
					return append(dst, 'm')
				}
			} else if pk.fg == nk.fg {
				if nk.bg == tcell.ColorDefault {
					return append(dst, "\x1b[49m"...)
				}
				if r, g, b := nk.bg.RGB(); r >= 0 {
					dst = append(dst, "\x1b[48;2;"...)
					dst = appendUint(dst, int(r))
					dst = append(dst, ';')
					dst = appendUint(dst, int(g))
					dst = append(dst, ';')
					dst = appendUint(dst, int(b))
					return append(dst, 'm')
				}
			}
		}
	}
	return append(dst, styleSGR[nextSID]...)
}

func appendSGR(dst []byte, st tcell.Style) []byte {
	fg, bg, attr := st.Decompose()
	dst = append(dst, "\x1b[0"...)
	if attr&tcell.AttrBold != 0 {
		dst = append(dst, ";1"...)
	}
	if attr&tcell.AttrDim != 0 {
		dst = append(dst, ";2"...)
	}
	if attr&tcell.AttrItalic != 0 {
		dst = append(dst, ";3"...)
	}
	switch st.GetUnderlineStyle() {
	case tcell.UnderlineStyleSolid:
		dst = append(dst, ";4"...)
	case tcell.UnderlineStyleDouble:
		dst = append(dst, ";4:2"...)
	case tcell.UnderlineStyleCurly:
		dst = append(dst, ";4:3"...)
	case tcell.UnderlineStyleDotted:
		dst = append(dst, ";4:4"...)
	case tcell.UnderlineStyleDashed:
		dst = append(dst, ";4:5"...)
	default:
		if attr&tcell.AttrUnderline != 0 {
			dst = append(dst, ";4"...)
		}
	}
	if ulc := st.GetUnderlineColor(); ulc != tcell.ColorDefault {
		if r, g, b := ulc.RGB(); r >= 0 {
			dst = append(dst, ";58;2;"...)
			dst = appendUint(dst, int(r))
			dst = append(dst, ';')
			dst = appendUint(dst, int(g))
			dst = append(dst, ';')
			dst = appendUint(dst, int(b))
		}
	}
	if attr&tcell.AttrReverse != 0 {
		dst = append(dst, ";7"...)
	}
	if fg != tcell.ColorDefault {
		if r, g, b := fg.RGB(); r >= 0 {
			dst = append(dst, ";38;2;"...)
			dst = appendUint(dst, int(r))
			dst = append(dst, ';')
			dst = appendUint(dst, int(g))
			dst = append(dst, ';')
			dst = appendUint(dst, int(b))
		}
	}
	if bg != tcell.ColorDefault {
		if r, g, b := bg.RGB(); r >= 0 {
			dst = append(dst, ";48;2;"...)
			dst = appendUint(dst, int(r))
			dst = append(dst, ';')
			dst = appendUint(dst, int(g))
			dst = append(dst, ';')
			dst = appendUint(dst, int(b))
		}
	}
	dst = append(dst, 'm')
	return dst
}

func appendUint(dst []byte, n int) []byte {
	if n <= 0 {
		return append(dst, '0')
	}
	if n < 10 {
		return append(dst, byte('0'+n))
	}
	if n < 100 {
		return append(dst, byte('0'+n/10), byte('0'+n%10))
	}
	var tmp [16]byte
	i := len(tmp)
	for n > 0 {
		i--
		tmp[i] = byte('0' + n%10)
		n /= 10
	}
	return append(dst, tmp[i:]...)
}
