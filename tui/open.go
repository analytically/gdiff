package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/linguist"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

const maxOpenFileBytes = 1 << 20

// RunOpen launches the standalone file viewer / directory browser (`gdiff open [path]`).
func RunOpen(ctx context.Context, path string, opts changeset.Options) error {
	if path == "" {
		path = "."
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}

	rootDir := abs
	initialFile := ""
	if !info.IsDir() {
		rootDir = filepath.Dir(abs)
		initialFile = abs
	}

	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := screen.Init(); err != nil {
		return err
	}
	screen.EnableMouse()
	defer screen.Fini()
	return runOpenWithScreen(ctx, rootDir, initialFile, opts, screen)
}

func runOpenWithScreen(ctx context.Context, rootDir, initialFile string, opts changeset.Options, screen tcell.Screen) error {
	th := theme.Resolve(opts.Theme)
	hl := newThemeHighlighter(th, opts)

	entries := scanDir(rootDir, 256)
	cursor := 0
	if initialFile != "" {
		for i, e := range entries {
			if e.abs == initialFile {
				cursor = i
				break
			}
		}
	}

	openAttrs := linguist.LoadGitAttributes(opts.RepoDir)
	var curPath string
	var curHLPath string
	var lines []string
	var loadMsg string
	var visual []openRow
	var visualWidth int
	loadFile := func(p string, explicit bool) {
		visual = nil
		visualWidth = 0
		curPath = p
		curHLPath = p
		loadMsg = ""
		var root *os.Root
		var st os.FileInfo
		var err error
		name := filepath.Base(p)
		if explicit {
			st, err = os.Stat(p)
		} else {
			root, err = os.OpenRoot(rootDir)
			if err == nil {
				defer func() { _ = root.Close() }()
				st, err = root.Stat(name)
			}
		}
		if err != nil {
			lines = nil
			loadMsg = err.Error()
			return
		}
		if st.IsDir() {
			lines = nil
			loadMsg = "(directory — press Enter to open)"
			return
		}
		if !st.Mode().IsRegular() {
			lines = nil
			loadMsg = "not a regular file"
			return
		}
		if linguist.IsBinaryPath(p) {
			lines = nil
			if isPDFPath(p) {
				loadMsg = fmt.Sprintf("PDF document (%s)", formatByteSize(st.Size()))
			} else {
				loadMsg = fmt.Sprintf("binary file (%s)", formatByteSize(st.Size()))
			}
			return
		}
		if st.Size() > maxOpenFileBytes {
			lines = nil
			loadMsg = fmt.Sprintf("skipped: file exceeds 1 MiB (%d KiB)", st.Size()/1024)
			return
		}
		var f *os.File
		if explicit {
			f, err = os.Open(p)
		} else {
			f, err = root.Open(name)
		}
		if err != nil {
			lines = nil
			loadMsg = err.Error()
			return
		}
		raw, err := io.ReadAll(io.LimitReader(f, maxOpenFileBytes+1))
		_ = f.Close()
		if len(raw) > maxOpenFileBytes {
			lines = nil
			loadMsg = "skipped: file exceeds 1 MiB"
			return
		}
		if err != nil {
			lines = nil
			loadMsg = err.Error()
			return
		}
		if linguist.IsBinaryContent(p, raw) {
			lines = nil
			loadMsg = "binary file"
			return
		}
		lines = strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		curHLPath = resolveSliceHLPathWithAttrs(p, opts.RepoDir, openAttrs, lines)
	}

	if initialFile != "" {
		loadFile(initialFile, true)
	} else if len(entries) > 0 && !entries[0].isDir {
		loadFile(entries[0].abs, false)
	}

	showSidebar := opts.ShowSidebar
	focusSidebar := initialFile == ""
	lineNumbers := opts.LineNumbers
	wrap := opts.Wrap
	tabW := opts.TabWidth
	if tabW < 1 {
		tabW = 4
	}
	scrollY, scrollX, sideScroll := 0, 0, 0
	rowCount := len(lines)
	lastMaxScrollX := 0
	lastSideW := 0
	var openWheelAxis uint8
	var openWheelAt time.Time
	openCrossStreak := 0
	allowOpenAxis := func(axis uint8, canScroll bool) bool {
		now := time.Now()
		if openWheelAt.IsZero() || now.Sub(openWheelAt) > wheelAxisLockWindow {
			if canScroll {
				openWheelAxis = axis
				openWheelAt = now
			} else {
				openWheelAxis = wheelAxisNone
			}
			openCrossStreak = 0
			return canScroll
		}
		if openWheelAxis == wheelAxisNone || openWheelAxis == axis {
			if canScroll || openWheelAxis == axis {
				openWheelAxis = axis
				openWheelAt = now
			}
			openCrossStreak = 0
			return canScroll
		}
		if !canScroll {
			return false
		}
		openCrossStreak++
		if openCrossStreak < wheelAxisBreakThreshold {
			return false
		}
		openWheelAxis = axis
		openWheelAt = now
		openCrossStreak = 0
		return true
	}

	render := func() {
		w, h := screen.Size()
		bg := tcell.StyleDefault.Background(th.BG).Foreground(th.FG)
		screen.Fill(' ', bg)
		// Header
		hdr := tcell.StyleDefault.Background(th.HeaderBG).Foreground(th.HeaderFG)
		fillRow(screen, 0, 0, w, hdr)
		cx := drawText(screen, 1, 0, w, " gdiff open ", tcell.StyleDefault.Background(th.Accent).Foreground(th.HeaderBG).Bold(true))
		label := curPath
		if label == "" {
			label = rootDir
		}
		drawText(screen, cx+1, 0, w-1, ellipsizeLeft(label, w-cx-2), hdr.Bold(true))

		bodyY := 1
		bodyH := h - 2
		sideW := 0
		if showSidebar && w >= 60 {
			sideW = w / 4
			if sideW < 22 {
				sideW = 22
			}
			if sideW > 38 {
				sideW = 38
			}
		}
		lastSideW = sideW
		if sideW > 0 {
			sbg := tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.FG)
			for r := 0; r < bodyH; r++ {
				fillRow(screen, 0, bodyY+r, sideW, sbg)
			}
			if cursor < sideScroll {
				sideScroll = cursor
			}
			if cursor >= sideScroll+bodyH {
				sideScroll = cursor - bodyH + 1
			}
			for r := 0; r < bodyH; r++ {
				idx := sideScroll + r
				if idx >= len(entries) {
					break
				}
				e := entries[idx]
				st := sbg
				if idx == cursor && focusSidebar {
					st = tcell.StyleDefault.Background(th.SidebarSel).Foreground(th.FG).Bold(true)
					fillRow(screen, 0, bodyY+r, sideW, st)
				} else if e.abs == curPath {
					st = tcell.StyleDefault.Background(th.SidebarAct).Foreground(th.FG)
					fillRow(screen, 0, bodyY+r, sideW, st)
				}
				name := e.name
				if e.isDir {
					name += "/"
					st = st.Foreground(th.Accent)
				}
				drawText(screen, 1, bodyY+r, sideW-1, name, st)
			}
			borderSt := bg.Foreground(th.Border)
			if focusSidebar {
				borderSt = bg.Foreground(th.Accent)
			}
			for r := 0; r < bodyH; r++ {
				screen.SetContent(sideW, bodyY+r, '│', nil, borderSt)
			}
		}

		contentX := 0
		if sideW > 0 {
			contentX = sideW + 1
		}
		contentW := w - contentX
		if loadMsg != "" {
			drawText(screen, contentX+2, bodyY+1, w-1, loadMsg, bg.Foreground(th.Muted))
		} else {
			gutterW := 0
			if lineNumbers {
				gutterW = max(5, uintWidth(len(lines))) + 2
			}
			codeW := contentW - gutterW
			rowCount = len(lines)
			if wrap {
				if visualWidth != codeW || visual == nil {
					visualWidth = codeW
					visual = visual[:0]
					for i, line := range lines {
						for _, part := range wrapLineOffsets(line, codeW, tabW) {
							visual = append(visual, openRow{i, part})
						}
					}
				}
				rowCount = len(visual)
			}
			scrollY = min(scrollY, max(0, rowCount-1))
			visMax := 0
			if !wrap && codeW > 0 {
				for r := 0; r < bodyH && scrollY+r < len(lines); r++ {
					if ov := codeDisplayWidth(lines[scrollY+r], tabW) - codeW; ov > visMax {
						visMax = ov
					}
				}
				fileMax := visMax
				for _, ln := range lines {
					if ov := codeDisplayWidth(ln, tabW) - codeW; ov > fileMax {
						fileMax = ov
					}
				}
				if scrollX > fileMax {
					scrollX = fileMax
				}
			} else if wrap {
				scrollX = 0
			}
			lastMaxScrollX = visMax
			hlPath := curHLPath
			if hlPath == "" {
				hlPath = curPath
			}
			first := scrollY
			if wrap && first < len(visual) {
				first = visual[first].line
			}
			lexState := highlight.StateNormal
			for li := 0; li < first && li < len(lines); li++ {
				lexState = hl.NextLexState(hlPath, lines[li], lexState)
			}
			last := -1
			var spans []highlight.Span
			for r := 0; r < bodyH && scrollY+r < rowCount; r++ {
				li, start, end := scrollY+r, 0, 0
				if wrap {
					v := visual[li]
					li, start, end = v.line, v.Start, v.End
				} else {
					end = len(lines[li])
				}
				if last != li {
					spans, lexState = hl.LineState(hlPath, lines[li], lexState)
					last = li
				}
				ry, cx := bodyY+r, contentX
				if lineNumbers {
					label := "↳"
					if start == 0 {
						label = itoa(li + 1)
					}
					cx = drawText(screen, cx, ry, w, fmt.Sprintf("%*s  ", gutterW-2, label), bg.Foreground(th.LineNumFG))
				}
				skipCols := scrollX
				if wrap {
					skipCols = 0
				}
				drawHighlightedRange(screen, cx, ry, w-cx, lines[li][start:end], start, skipCols, tabW, bg, spans)
			}
		}

		// Footer
		fst := tcell.StyleDefault.Background(th.FooterBG).Foreground(th.FooterFG)
		fillRow(screen, 0, h-1, w, fst)
		drawText(screen, 1, h-1, w-1, fmt.Sprintf("%d lines  j/k scroll  Tab focus  Enter open  s sidebar  q quit", len(lines)), fst)
		screen.Show()
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
		case <-done:
		}
	}()

	render()
	for {
		if ctx.Err() != nil {
			return nil
		}
		ev := screen.PollEvent()
		if ev == nil {
			return nil
		}
		switch e := ev.(type) {
		case *tcell.EventInterrupt:
			return nil
		case *tcell.EventResize:
			screen.Sync()
		case *tcell.EventMouse:
			mx, _ := e.Position()
			btns := e.Buttons()
			inSide := lastSideW > 0 && mx < lastSideW
			vStep := opts.WheelScrollLines
			if vStep <= 0 {
				if runtime.GOOS == "darwin" {
					vStep = 1
				} else {
					vStep = 3
				}
			}
			hStep := 4
			if runtime.GOOS == "darwin" && opts.WheelScrollLines <= 0 {
				hStep = 1
			}
			switch {
			case btns&tcell.WheelUp != 0:
				if inSide {
					cursor = max(0, cursor-1)
				} else if allowOpenAxis(wheelAxisVertical, true) {
					scrollY = max(0, scrollY-vStep)
				}
			case btns&tcell.WheelDown != 0:
				if inSide {
					if len(entries) > 0 {
						cursor = min(len(entries)-1, cursor+1)
					}
				} else if allowOpenAxis(wheelAxisVertical, true) {
					scrollY = min(max(0, rowCount-1), scrollY+vStep)
				}
			case btns&tcell.WheelLeft != 0:
				if !inSide && allowOpenAxis(wheelAxisHorizontal, !wrap && scrollX > 0) {
					scrollX = max(0, scrollX-hStep)
				}
			case btns&tcell.WheelRight != 0:
				if !inSide && allowOpenAxis(wheelAxisHorizontal, !wrap && scrollX < lastMaxScrollX) {
					scrollX = min(lastMaxScrollX, scrollX+hStep)
				}
			default:
				continue
			}
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyCtrlC:
				return nil
			case tcell.KeyTab:
				if showSidebar {
					focusSidebar = !focusSidebar
				}
			case tcell.KeyUp:
				if focusSidebar {
					if cursor > 0 {
						cursor--
					}
				} else if scrollY > 0 {
					scrollY--
				}
			case tcell.KeyDown:
				if focusSidebar {
					if cursor < len(entries)-1 {
						cursor++
					}
				} else {
					scrollY++
				}
			case tcell.KeyLeft:
				if !wrap {
					scrollX = max(0, scrollX-4)
				}
			case tcell.KeyRight:
				if !wrap && scrollX < lastMaxScrollX {
					scrollX = min(lastMaxScrollX, scrollX+4)
				}
			case tcell.KeyPgUp:
				if focusSidebar {
					cursor = max(0, cursor-10)
				} else {
					scrollY = max(0, scrollY-15)
				}
			case tcell.KeyPgDn:
				if focusSidebar {
					if len(entries) > 0 {
						cursor = min(len(entries)-1, cursor+10)
					}
				} else {
					scrollY += 15
				}
			case tcell.KeyHome:
				if focusSidebar {
					cursor = 0
				} else {
					scrollY = 0
				}
			case tcell.KeyEnd:
				if focusSidebar {
					cursor = max(0, len(entries)-1)
				} else {
					scrollY = max(0, rowCount-1)
				}
			case tcell.KeyEnter:
				if cursor >= 0 && cursor < len(entries) {
					if entries[cursor].isDir {
						rootDir = entries[cursor].abs
						entries = scanDir(rootDir, 256)
						cursor, sideScroll = 0, 0
					} else {
						loadFile(entries[cursor].abs, false)
						scrollY, scrollX = 0, 0
						focusSidebar = false
					}
				}
			case tcell.KeyRune:
				switch e.Rune() {
				case 'q':
					return nil
				case 's':
					showSidebar = !showSidebar
					if !showSidebar {
						focusSidebar = false
					}
				case 'w':
					wrap = !wrap
					if wrap {
						scrollX = 0
					}
				case 'j':
					if focusSidebar {
						if cursor < len(entries)-1 {
							cursor++
						}
					} else {
						scrollY++
					}
				case 'k':
					if focusSidebar {
						if cursor > 0 {
							cursor--
						}
					} else if scrollY > 0 {
						scrollY--
					}
				case 'h':
					if !wrap {
						scrollX = max(0, scrollX-4)
					}
				case 'l':
					if !wrap && scrollX < lastMaxScrollX {
						scrollX = min(lastMaxScrollX, scrollX+4)
					}
				case 'g':
					if focusSidebar {
						cursor = 0
					} else {
						scrollY = 0
					}
				case 'G':
					if focusSidebar {
						cursor = max(0, len(entries)-1)
					} else {
						scrollY = max(0, rowCount-1)
					}
				case 'd':
					scrollY += 15
				case 'u':
					scrollY = max(0, scrollY-15)
				case 'p', '-':
					parent := filepath.Dir(rootDir)
					if parent != rootDir {
						rootDir = parent
						entries = scanDir(rootDir, 256)
						cursor, sideScroll = 0, 0
					}
				}
			}
		}
		render()
	}
}

type openRow struct {
	line int
	changeset.Span
}

type dirEntry struct {
	name  string
	abs   string
	isDir bool
}

func scanDir(dir string, limit int) []dirEntry {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []dirEntry
	for _, de := range des {
		if de.Name() == ".git" {
			continue
		}
		out = append(out, dirEntry{
			name:  de.Name(),
			abs:   filepath.Join(dir, de.Name()),
			isDir: de.IsDir(),
		})
		if len(out) >= limit {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].isDir != out[j].isDir {
			return out[i].isDir
		}
		return out[i].name < out[j].name
	})
	return out
}

func drawHighlightedPlain(screen tcell.Screen, x, y, maxW int, text string, skipCols, tabW int, base tcell.Style, syn []highlight.Span) {
	drawHighlightedRange(screen, x, y, maxW, text, 0, skipCols, tabW, base, syn)
}
func drawHighlightedRange(screen tcell.Screen, x, y, maxW int, text string, start, skipCols, tabW int, base tcell.Style, syn []highlight.Span) {
	col := 0
	si := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r == utf8.RuneError && size == 1 {
			r = ' '
		}
		for si < len(syn) && syn[si].End <= start+i {
			si++
		}
		st := base
		if si < len(syn) && syn[si].Start <= start+i && start+i < syn[si].End {
			st = st.Foreground(syn[si].FG)
			if syn[si].Bold {
				st = st.Bold(true)
			}
		}
		if r == '\t' {
			adv := tabW - (col % tabW)
			for k := 0; k < adv; k++ {
				sc := col + k - skipCols
				if sc >= maxW {
					return
				}
				if sc >= 0 {
					screen.SetContent(x+sc, y, ' ', nil, st)
				}
			}
			col += adv
		} else {
			rw := 1
			if r >= utf8.RuneSelf {
				rw = uniseg.StringWidth(text[i : i+size])
				if rw < 1 {
					rw = 1
				}
			}
			sc := col - skipCols
			if sc >= maxW {
				return
			}
			if sc >= 0 && sc+rw <= maxW {
				screen.SetContent(x+sc, y, r, nil, st)
			}
			col += rw
		}
		i += size
	}
}
