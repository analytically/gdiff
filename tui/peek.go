package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/analytically/gdiff/core/linguist"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

const (
	maxPeekFileBytes = 4 << 20
	maxPeekCache     = 8
)

func (a *App) loadRepoFileLines(relPath string) ([]string, error) {
	if a.opts.RepoDir == "" || relPath == "" {
		return nil, os.ErrNotExist
	}
	cleanRel := filepath.ToSlash(filepath.Clean(relPath))
	if strings.HasPrefix(cleanRel, "../") || cleanRel == ".." || filepath.IsAbs(relPath) {
		return nil, os.ErrPermission
	}
	treeRef := a.activeGitTreeRef()
	cacheKey := cleanRel
	if treeRef != "" {
		cacheKey = treeRef + "\x00" + cleanRel
	}
	if a.peekCache != nil {
		if cached, ok := a.peekCache[cacheKey]; ok {
			return cached, nil
		}
	}
	var data []byte
	loadedFromRef := false
	if treeRef != "" {
		ctx := a.runCtx
		if ctx == nil {
			ctx = context.Background()
		}
		if blob, err := git.ReadBlobAtRef(ctx, a.opts.RepoDir, treeRef, cleanRel, maxPeekFileBytes); err == nil {
			if bytes.IndexByte(blob, 0) >= 0 {
				return nil, os.ErrInvalid
			}
			data = blob
			loadedFromRef = true
		}
	}
	if !loadedFromRef {
		root, err := os.OpenRoot(a.opts.RepoDir)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		localRel := filepath.FromSlash(cleanRel)
		info, err := root.Lstat(localRel)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxPeekFileBytes {
			return nil, os.ErrInvalid
		}
		f, err := root.Open(localRel)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		var rerr error
		data, rerr = io.ReadAll(io.LimitReader(f, maxPeekFileBytes+1))
		if rerr != nil {
			return nil, rerr
		}
		if len(data) > maxPeekFileBytes || bytes.IndexByte(data, 0) >= 0 {
			return nil, os.ErrInvalid
		}
	}
	raw := strings.ReplaceAll(string(data), "\r\n", "\n")
	raw = strings.TrimSuffix(raw, "\n")
	var lines []string
	if raw != "" {
		lines = strings.Split(raw, "\n")
	}
	if a.peekCache == nil {
		a.peekCache = make(map[string][]string, maxPeekCache)
	}
	if len(a.peekCache) >= maxPeekCache {
		for k := range a.peekCache {
			delete(a.peekCache, k)
			break
		}
	}
	a.peekCache[cacheKey] = lines
	return lines, nil
}

func (a *App) openFilePeek(relPath string, targetLine int) bool {
	lines, err := a.loadRepoFileLines(relPath)
	if err != nil {
		return false
	}
	if targetLine < 1 {
		targetLine = 1
	}
	if len(lines) > 0 && targetLine > len(lines) {
		targetLine = len(lines)
	}
	a.peekOpen = true
	a.peekFile = relPath
	a.peekLine = targetLine
	a.peekLines = lines
	a.peekScrollX = 0
	vis := max(5, a.height-8)
	a.peekScroll = max(0, targetLine-1-vis/2)
	maxScr := max(0, len(lines)-vis)
	if a.peekScroll > maxScr {
		a.peekScroll = maxScr
	}
	a.statusMsg = fmt.Sprintf("peek %s:%d (not in diff)", relPath, targetLine)
	return true
}

func (a *App) closeFilePeek() {
	a.peekOpen = false
	a.peekLines = nil
	a.peekBox = [4]int{}
}

func (a *App) resolvePeekEditorPath() (string, error) {
	if a.opts.RepoDir == "" || a.peekFile == "" {
		return "", os.ErrNotExist
	}
	absRepo, err := filepath.Abs(a.opts.RepoDir)
	if err != nil {
		return "", err
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return "", err
	}
	absPath := filepath.Join(absRepo, filepath.FromSlash(filepath.Clean(a.peekFile)))
	realPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRepo, realPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", os.ErrPermission
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", os.ErrInvalid
	}
	return realPath, nil
}

func (a *App) openPeekInEditor() {
	absPath, err := a.resolvePeekEditorPath()
	if err != nil {
		if err == os.ErrPermission {
			a.statusMsg = "refusing to open path outside repo"
		} else {
			a.statusMsg = "cannot resolve file path"
		}
		return
	}
	editor := strings.TrimSpace(os.Getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	if len(parts) == 0 {
		return
	}
	args := append(parts[1:], "+"+strconv.Itoa(max(1, a.peekLine)), absPath)
	if a.screen == nil {
		return
	}
	if err := a.screen.Suspend(); err != nil {
		a.statusMsg = "editor suspend failed: " + err.Error()
		return
	}
	cmd := exec.Command(parts[0], args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	runErr := cmd.Run()
	_ = a.screen.Resume()
	a.screen.Sync()
	if runErr != nil {
		a.statusMsg = "editor exited: " + runErr.Error()
	} else {
		a.statusMsg = fmt.Sprintf("closed %s:%d", a.peekFile, a.peekLine)
	}
}

func (a *App) peekCodeWidth() int {
	w := a.width
	if w <= 0 {
		return 0
	}
	boxW := min(w-6, 140)
	if boxW < 40 {
		boxW = max(20, w-2)
	}
	innerW := boxW - 2
	gutterW := 1 + max(5, uintWidth(len(a.peekLines))) + 1
	return innerW - gutterW
}

func (a *App) maxPeekScrollX() int {
	tabW := a.tabWidthForFile(a.peekFile)
	longest := 0
	for _, ln := range a.peekLines {
		if lw := codeDisplayWidth(ln, tabW); lw > longest {
			longest = lw
		}
	}
	codeW := a.peekCodeWidth()
	if codeW <= 0 {
		if longest <= 4 {
			return 0
		}
		return longest - 4
	}
	if longest <= codeW {
		return 0
	}
	return longest - codeW
}

func (a *App) handlePeekKey(ev *tcell.EventKey) bool {
	vis := max(5, a.height-8)
	maxScr := max(0, len(a.peekLines)-vis)
	maxScrX := a.maxPeekScrollX()
	switch ev.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		a.closeFilePeek()
	case tcell.KeyUp:
		a.peekScroll--
	case tcell.KeyDown:
		a.peekScroll++
	case tcell.KeyLeft:
		a.peekScrollX = max(0, a.peekScrollX-4)
	case tcell.KeyRight:
		a.peekScrollX += 4
	case tcell.KeyPgUp:
		a.peekScroll -= max(1, vis-2)
	case tcell.KeyPgDn:
		a.peekScroll += max(1, vis-2)
	case tcell.KeyHome:
		a.peekScroll = 0
	case tcell.KeyEnd:
		a.peekScroll = maxScr
	case tcell.KeyRune:
		switch ev.Rune() {
		case 'q':
			a.closeFilePeek()
		case 'k':
			a.peekScroll--
		case 'j':
			a.peekScroll++
		case 'h':
			a.peekScrollX = max(0, a.peekScrollX-4)
		case 'l':
			a.peekScrollX += 4
		case 'g':
			a.peekScroll = 0
		case 'G':
			a.peekScroll = maxScr
		case 'y':
			ptr := fmt.Sprintf("%s:%d", a.peekFile, a.peekLine)
			_ = copyToClipboard(ptr)
			a.statusMsg = "copied " + ptr
		case 'e':
			a.openPeekInEditor()
		}
	}
	if a.peekScroll < 0 {
		a.peekScroll = 0
	}
	if a.peekScroll > maxScr {
		a.peekScroll = maxScr
	}
	if a.peekScrollX < 0 {
		a.peekScrollX = 0
	}
	if a.peekScrollX > maxScrX {
		a.peekScrollX = maxScrX
	}
	return false
}

func (a *App) handlePeekMouse(mx, my int, btns tcell.ButtonMask) bool {
	if !a.peekOpen {
		return false
	}
	bx, by, bw, bh := a.peekBox[0], a.peekBox[1], a.peekBox[2], a.peekBox[3]
	inside := bw > 0 && mx >= bx && mx < bx+bw && my >= by && my < by+bh
	vStep := a.wheelStepLines()
	hStep := a.horizWheelStepCols()
	if btns&tcell.WheelUp != 0 {
		if a.allowWheelAxis(wheelAxisVertical, true) {
			a.peekScroll = max(0, a.peekScroll-vStep)
		}
		return true
	}
	if btns&tcell.WheelDown != 0 {
		if a.allowWheelAxis(wheelAxisVertical, true) {
			vis := max(5, a.height-8)
			maxScr := max(0, len(a.peekLines)-vis)
			a.peekScroll = min(maxScr, a.peekScroll+vStep)
		}
		return true
	}
	if btns&tcell.WheelLeft != 0 {
		if a.allowWheelAxis(wheelAxisHorizontal, a.peekScrollX > 0) {
			a.peekScrollX = max(0, a.peekScrollX-hStep)
		}
		return true
	}
	if btns&tcell.WheelRight != 0 {
		maxScrX := a.maxPeekScrollX()
		if a.allowWheelAxis(wheelAxisHorizontal, a.peekScrollX < maxScrX) {
			a.peekScrollX = min(maxScrX, a.peekScrollX+hStep)
		}
		return true
	}
	if btns&tcell.Button1 != 0 && !inside {
		a.closeFilePeek()
	}
	return true
}

func (a *App) drawPeekCodeSlice(x, y, w, h int, filePath string, lines []string, targetLine, startIdx, scrollX int, bg tcell.Style) {
	if h <= 0 || w <= 6 {
		return
	}
	tabW := a.tabWidthForFile(filePath)
	selBG := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG)
	numW := 5
	hlPath := resolveSliceHLPathWithAttrs(filePath, a.opts.RepoDir, a.repoGitAttrs(), lines)
	lexState := highlight.StateNormal
	for li := 0; li < startIdx && li < len(lines); li++ {
		lexState = a.hl.NextLexState(hlPath, lines[li], lexState)
	}
	for r := 0; r < h; r++ {
		li := startIdx + r
		ry := y + r
		if li < 0 || li >= len(lines) {
			fillRow(a.screen, x, ry, w, bg)
			continue
		}
		lineNo := li + 1
		isTarget := lineNo == targetLine
		rowSt := bg
		numSt := bg.Foreground(a.theme.LineNumFG)
		if isTarget {
			rowSt = selBG
			numSt = selBG.Foreground(a.theme.Accent).Bold(true)
		}
		fillRow(a.screen, x, ry, w, rowSt)
		if isTarget {
			a.screen.SetContent(x, ry, '▎', nil, rowSt.Foreground(a.theme.Accent).Bold(true))
		}
		cx := drawText(a.screen, x+1, ry, x+w, fmt.Sprintf("%*d ", numW, lineNo), numSt)
		codeW := x + w - cx
		if codeW > 0 {
			var spans []highlight.Span
			spans, lexState = a.hl.LineState(hlPath, lines[li], lexState)
			drawHighlightedPlain(a.screen, cx, ry, codeW, lines[li], scrollX, tabW, rowSt, spans)
		}
	}
}

func (a *App) drawFilePeekOverlay(w, h int) {
	if !a.peekOpen {
		return
	}
	boxW := min(w-6, 140)
	if boxW < 40 {
		boxW = max(20, w-2)
	}
	boxH := min(h-4, 42)
	if boxH < 8 {
		boxH = max(6, h-2)
	}
	bx := (w - boxW) / 2
	by := max(1, (h-boxH)/2)
	a.peekBox = [4]int{bx, by, boxW, boxH}

	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	border := bg.Foreground(a.theme.Accent)
	sepSt := bg.Foreground(a.theme.Border)
	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, border)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, border)
	}
	for c := 1; c < boxW-1; c++ {
		a.screen.SetContent(bx+c, by, '─', nil, border)
		a.screen.SetContent(bx+c, by+2, '─', nil, sepSt)
		a.screen.SetContent(bx+c, by+boxH-3, '─', nil, sepSt)
		a.screen.SetContent(bx+c, by+boxH-1, '─', nil, border)
	}
	a.screen.SetContent(bx, by, '╭', nil, border)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, border)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, border)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, border)

	title := fmt.Sprintf("%s:%d", a.peekFile, a.peekLine)
	tag := "not in diff · read-only"
	maxTitle := boxW - 4 - len(tag) - 3
	if maxTitle > 8 {
		tx := drawText(a.screen, bx+2, by+1, bx+2+maxTitle, ellipsizeLeft(title, maxTitle), bg.Foreground(a.theme.Accent).Bold(true))
		drawText(a.screen, tx+2, by+1, bx+boxW-2, tag, bg.Foreground(a.theme.Muted))
	} else {
		drawText(a.screen, bx+2, by+1, bx+boxW-2, ellipsizeLeft(title, boxW-4), bg.Foreground(a.theme.Accent).Bold(true))
	}

	bodyH := boxH - 6
	a.drawPeekCodeSlice(bx+1, by+3, boxW-2, bodyH, a.peekFile, a.peekLines, a.peekLine, a.peekScroll, a.peekScrollX, bg)

	hint := "↑/↓/j/k scroll  ·  ←/→ pan  ·  y copy path:line  ·  e open in $EDITOR  ·  Esc/q close"
	drawText(a.screen, bx+2, by+boxH-2, bx+boxW-2, hint, bg.Foreground(a.theme.Muted))
	if len(a.peekLines) > 0 {
		pos := fmt.Sprintf("%d–%d / %d", a.peekScroll+1, min(len(a.peekLines), a.peekScroll+bodyH), len(a.peekLines))
		if rx := bx + boxW - 2 - len(pos); rx > bx+2+len(hint)+2 {
			drawText(a.screen, rx, by+boxH-2, bx+boxW-2, pos, bg.Foreground(a.theme.Muted))
		}
	}
}

func resolveSliceHLPathWithAttrs(filePath, repoDir string, attrs *linguist.Attributes, lines []string) string {
	langOverride := ""
	if attrs != nil {
		rel := filePath
		if repoDir != "" && filepath.IsAbs(filePath) {
			if r, err := filepath.Rel(repoDir, filePath); err == nil && !strings.HasPrefix(r, "..") {
				rel = r
			}
		}
		langOverride = attrs.Eval(rel).Language
	}
	var sample [28]string
	n := 0
	for i := 0; i < len(lines) && i < 24; i++ {
		sample[n] = lines[i]
		n++
	}
	start := max(24, len(lines)-4)
	for i := start; i < len(lines) && n < len(sample); i++ {
		sample[n] = lines[i]
		n++
	}
	return highlight.ResolvePathWithContent(filePath, langOverride, sample[:n])
}
