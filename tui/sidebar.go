package tui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/linguist"
	"github.com/gdamore/tcell/v2"
)

const sidebarTreeMinTextWidth = 32

type sidebarRowKind byte

const (
	sidebarRowFile sidebarRowKind = iota
	sidebarRowDir
)

type sidebarRow struct {
	kind      sidebarRowKind
	fileIdx   int    // index into a.slots (sidebarRowFile)
	dirPath   string // logical dir path without trailing slash (e.g. "src", "src/ui", ".")
	label     string // "src/", "ui/", "./", or file basename
	depth     int
	collapsed bool
	fileCount int
}

// resolveSidebarTreeMode selects tree mode at >= 32 text cols, flat grouped below.
func resolveSidebarTreeMode(width int) bool {
	return (width - 1) >= sidebarTreeMinTextWidth
}

// buildSidebarRows builds flat-grouped or nested collapsible-tree rows while strictly
// preserving review stream order.
func buildSidebarRows(slots []fileSlot, filtered []int, treeMode bool, collapsed map[string]bool) []sidebarRow {
	if len(filtered) == 0 {
		return nil
	}
	if !treeMode {
		return buildFlatGroupedRows(slots, filtered)
	}
	return buildTreeRows(slots, filtered, collapsed)
}

func buildFlatGroupedRows(slots []fileSlot, filtered []int) []sidebarRow {
	var rows []sidebarRow
	lastDir := "\x00"
	for _, idx := range filtered {
		p := filepath.ToSlash(slots[idx].entry.Path)
		dir := dirOfPath(p)
		if dir != lastDir {
			lastDir = dir
			label := dir + "/"
			if dir == "." {
				label = "./"
			}
			rows = append(rows, sidebarRow{
				kind:    sidebarRowDir,
				dirPath: dir,
				label:   label,
				depth:   0,
			})
		}
		rows = append(rows, sidebarRow{
			kind:    sidebarRowFile,
			fileIdx: idx,
			dirPath: dir,
			label:   baseOfPath(p),
			depth:   0,
		})
	}
	return rows
}

func buildTreeRows(slots []fileSlot, filtered []int, collapsed map[string]bool) []sidebarRow {
	var rows []sidebarRow
	var openStack []string // active ancestor directory paths along current branch

	// Precompute file counts per directory prefix for collapsed labels.
	dirCounts := make(map[string]int)
	for _, idx := range filtered {
		for _, anc := range ancestorDirs(filepath.ToSlash(slots[idx].entry.Path)) {
			dirCounts[anc]++
		}
	}

	for _, idx := range filtered {
		p := filepath.ToSlash(slots[idx].entry.Path)
		ancs := ancestorDirs(p)

		// Find common prefix between openStack and this file's ancestor chain.
		common := 0
		for common < len(openStack) && common < len(ancs) && openStack[common] == ancs[common] {
			common++
		}
		openStack = openStack[:common]

		// Check if any shared ancestor is already collapsed.
		hidden := false
		for _, d := range openStack {
			if collapsed[d] {
				hidden = true
				break
			}
		}
		if hidden {
			continue
		}

		// Emit newly entered directory headers.
		for depth := common; depth < len(ancs); depth++ {
			dir := ancs[depth]
			openStack = append(openStack, dir)
			isCol := collapsed[dir]
			rows = append(rows, sidebarRow{
				kind:      sidebarRowDir,
				dirPath:   dir,
				label:     baseOfPath(dir) + "/",
				depth:     depth,
				collapsed: isCol,
				fileCount: dirCounts[dir],
			})
			if isCol {
				hidden = true
				break
			}
		}
		if hidden {
			continue
		}

		rows = append(rows, sidebarRow{
			kind:    sidebarRowFile,
			fileIdx: idx,
			dirPath: dirOfPath(p),
			label:   baseOfPath(p),
			depth:   len(ancs),
		})
	}
	return rows
}

func dirOfPath(slashPath string) string {
	slashPath = strings.TrimPrefix(slashPath, "./")
	i := strings.LastIndexByte(slashPath, '/')
	if i < 0 {
		return "."
	}
	if i == 0 {
		return "/"
	}
	return slashPath[:i]
}

func baseOfPath(slashPath string) string {
	i := strings.LastIndexByte(slashPath, '/')
	if i < 0 {
		return slashPath
	}
	return slashPath[i+1:]
}

func ancestorDirs(slashPath string) []string {
	slashPath = strings.TrimPrefix(slashPath, "./")
	dir := dirOfPath(slashPath)
	if dir == "." || dir == "/" || dir == "" {
		return nil
	}
	parts := strings.Split(dir, "/")
	out := make([]string, len(parts))
	cur := ""
	for i, part := range parts {
		if i == 0 {
			cur = part
		} else {
			cur += "/" + part
		}
		out[i] = cur
	}
	return out
}

func (a *App) sidebarRows(width int) []sidebarRow {
	treeMode := resolveSidebarTreeMode(width)
	if !a.sidebarRowsDirty && !a.filterDirty && a.sidebarTreeMode == treeMode && a.sidebarRowsCache != nil {
		return a.sidebarRowsCache
	}
	filtered := a.filteredIndices()
	rows := buildSidebarRows(a.slots, filtered, treeMode, a.collapsedDirs)
	idxMap := make(map[int]int, len(filtered))
	for i, r := range rows {
		if r.kind == sidebarRowFile {
			idxMap[r.fileIdx] = i
		}
	}
	a.sidebarRowsCache = rows
	a.sidebarFileToRow = idxMap
	a.sidebarTreeMode = treeMode
	a.sidebarRowsDirty = false
	return rows
}

func (a *App) toggleSidebarDir(dirPath string) {
	if dirPath == "" || dirPath == "." {
		return
	}
	if a.collapsedDirs == nil {
		a.collapsedDirs = make(map[string]bool)
	}
	if a.collapsedDirs[dirPath] {
		delete(a.collapsedDirs, dirPath)
	} else {
		a.collapsedDirs[dirPath] = true
	}
	a.sidebarRowsDirty = true
}

func (a *App) expandAncestors(filePath string) bool {
	if len(a.collapsedDirs) == 0 {
		return false
	}
	changed := false
	for _, anc := range ancestorDirs(filepath.ToSlash(filePath)) {
		if a.collapsedDirs[anc] {
			delete(a.collapsedDirs, anc)
			changed = true
		}
	}
	return changed
}

func (a *App) drawSidebar(x, y, w, h int) {
	bg := tcell.StyleDefault.Background(a.sidebarSurface(a.theme.SidebarBG)).Foreground(a.theme.FG)
	for row := 0; row < h; row++ {
		fillRow(a.screen, x, y+row, w, bg)
	}

	filtered := a.filteredIndices()
	if len(filtered) == 0 {
		msg := "No changes to review."
		if a.sidebarFilter != "" {
			msg = "No files match the current filter."
		}
		maxW := max(8, w-2)
		line := ""
		row := y
		for _, word := range strings.Fields(msg) {
			if line == "" {
				line = word
			} else if len(line)+1+len(word) <= maxW {
				line += " " + word
			} else {
				drawText(a.screen, x+1, row, x+w-1, line, bg.Foreground(a.theme.Muted))
				row++
				line = word
			}
		}
		if line != "" {
			drawText(a.screen, x+1, row, x+w-1, line, bg.Foreground(a.theme.Muted))
		}
		return
	}

	treeMode := resolveSidebarTreeMode(w)
	rows := a.sidebarRows(w)
	if len(rows) == 0 {
		return
	}
	var noteCounts map[string]int
	if len(a.notes) > 0 {
		noteCounts = make(map[string]int, len(a.notes))
		for i := range a.notes {
			noteCounts[a.notes[i].FilePath]++
		}
	}
	if a.sidebarCursor >= len(rows) {
		a.sidebarCursor = len(rows) - 1
	}
	if a.sidebarCursor < 0 {
		a.sidebarCursor = 0
	}
	if !a.sidebarManualScroll {
		if a.sidebarCursor < a.sidebarScroll {
			a.sidebarScroll = a.sidebarCursor
		}
		if a.sidebarCursor >= a.sidebarScroll+h {
			a.sidebarScroll = a.sidebarCursor - h + 1
		}
	}
	// Always keep the sidebar filled with surrounding tree rows instead of leaving
	// only the final file visible after collapsing directories, resizing, or jumping.
	if maxScroll := len(rows) - h; maxScroll >= 0 && a.sidebarScroll > maxScroll {
		a.sidebarScroll = maxScroll
	} else if maxScroll < 0 {
		a.sidebarScroll = 0
	}
	if a.sidebarScroll < 0 {
		a.sidebarScroll = 0
	}

	activeFile := a.activeFileIdx()
	for r := 0; r < h; r++ {
		ri := a.sidebarScroll + r
		if ri >= len(rows) {
			break
		}
		item := rows[ri]
		rowY := y + r
		rowSt := bg

		if item.kind == sidebarRowDir {
			if ri == a.sidebarCursor && a.focusSidebar {
				rowSt = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG).Bold(true)
				fillRow(a.screen, x, rowY, w, rowSt)
			}
			indent := item.depth * 2
			cx := x + 1 + indent
			if treeMode {
				glyph := "⌄ "
				if item.collapsed {
					glyph = "› "
				}
				cx = drawText(a.screen, cx, rowY, x+w-1, glyph, rowSt.Foreground(a.theme.Muted))
			}
			dirLabel := item.label
			rightW := 0
			if treeMode && item.collapsed && item.fileCount > 0 {
				if item.fileCount == 1 {
					rightW = len("1 file")
				} else {
					rightW = uintWidth(item.fileCount) + len(" files")
				}
			}
			maxDirX := x + w - 1
			if rightW > 0 {
				maxDirX -= rightW + 1
			}
			maxDirW := maxDirX - cx
			if maxDirW > 1 {
				drawEllipsizedLeft(a.screen, cx, rowY, maxDirX, dirLabel, maxDirW, rowSt.Foreground(a.theme.Muted).Bold(true))
			}
			if rightW > 0 {
				mst := rowSt.Foreground(a.theme.Muted)
				rx := x + w - 1 - rightW
				if item.fileCount == 1 {
					drawText(a.screen, rx, rowY, x+w-1, "1 file", mst)
				} else {
					rx = drawUint(a.screen, rx, rowY, x+w-1, item.fileCount, mst)
					drawText(a.screen, rx, rowY, x+w-1, " files", mst)
				}
			}
			continue
		}

		// File row
		e := a.slots[item.fileIdx].entry
		if ri == a.sidebarCursor && a.focusSidebar {
			rowSt = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG).Bold(true)
			fillRow(a.screen, x, rowY, w, rowSt)
		} else if item.fileIdx == activeFile {
			rowSt = tcell.StyleDefault.Background(a.theme.SidebarAct).Foreground(a.theme.FG)
			fillRow(a.screen, x, rowY, w, rowSt)
		}
		if item.fileIdx == activeFile {
			a.screen.SetContent(x, rowY, '▎', nil, rowSt.Foreground(a.theme.Accent))
		}

		indent := item.depth * 2
		if indent > w/2 {
			indent = w / 2
		}
		cx := x + 1 + indent
		badgeSt := rowSt.Foreground(a.statusColor(e.Status)).Bold(true)
		cx = drawText(a.screen, cx, rowY, x+w-1, statusCodeSpace(e.Status), badgeSt)

		statsW := compactStatsWidth(e)
		noteCount := 0
		if noteCounts != nil {
			noteCount = noteCounts[e.Path]
		}
		noteTag := ""
		if noteCount > 0 {
			noteTag = fmt.Sprintf("%d", noteCount)
		}
		noteW := 0
		if noteTag != "" {
			noteW = len(noteTag) + 1
		}
		nameMax := (x + w - 1) - cx - statsW - noteW
		if nameMax > 2 {
			name := item.label
			if e.Status == changeset.StatusRenamed && e.OldPath != "" {
				name = baseOfPath(e.Path)
			}
			nameSt := rowSt
			if a.slots[item.fileIdx].collapsed && (e.Generated || e.Vendored) &&
				(ri != a.sidebarCursor || !a.focusSidebar) && item.fileIdx != activeFile {
				nameSt = rowSt.Foreground(a.theme.Muted)
			}
			drawEllipsizedLeft(a.screen, cx, rowY, cx+nameMax, name, nameMax, nameSt)
		}
		if noteTag != "" {
			nx := x + w - 1 - statsW - len(noteTag)
			drawText(a.screen, nx, rowY, x+w-1-statsW, noteTag, rowSt.Foreground(a.theme.Accent))
		}
		drawRightStats(a.screen, x+w-1, rowY, e, rowSt, a.theme, false)
	}
}

type fileTypeCount struct {
	ext   string
	count int
}

func linguistFileLabel(path string) string {
	return linguist.FileSummaryLabel(path)
}

func fileSummaryExt(path string) string {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	if ext == "" || ext == strings.ToLower(base) {
		return "other"
	}
	return ext
}

// buildFileTypeSummary computes the top changed file extensions sorted by count
// plus the remaining count (e.g. ".go 82 · .md 41 · +9").
func buildFileTypeSummary(entries []changeset.FileEntry) (string, []fileTypeCount, int) {
	if len(entries) == 0 {
		return "", nil, 0
	}
	counts := make(map[string]int, 8)
	for _, e := range entries {
		counts[fileSummaryExt(e.Path)]++
	}
	list := make([]fileTypeCount, 0, len(counts))
	for ext, n := range counts {
		list = append(list, fileTypeCount{ext: ext, count: n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].ext < list[j].ext
	})
	const maxShown = 4
	shown := len(list)
	if shown > maxShown && len(list) > maxShown+1 {
		shown = maxShown
	}
	top := list[:shown]
	if len(top) == 1 && top[0].ext == "other" {
		return "", nil, 0
	}
	var b strings.Builder
	used := 0
	for i := 0; i < shown; i++ {
		if i > 0 {
			b.WriteString(" · ")
		}
		b.WriteString(top[i].ext)
		if len(top) > 1 && top[i].count > 1 {
			b.WriteByte(' ')
			fmt.Fprintf(&b, "%d", top[i].count)
		}
		used += top[i].count
	}
	rem := len(entries) - used
	if rem > 0 {
		b.WriteString(" · +")
		fmt.Fprintf(&b, "%d", rem)
	}
	return b.String(), top, rem
}

func (a *App) fileTypeColor(ext string) tcell.Color {
	pal := paletteFromTheme(a.theme)
	switch ext {
	case ".go", ".mod", ".sum", ".work":
		return a.theme.HunkFG
	case ".md", ".mdx", ".markdown", ".mdown", ".qmd", ".rmd":
		return a.theme.RenFG
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return a.theme.ModFG
	case ".json", ".jsonc", ".json5", ".jsonl", ".yaml", ".yml", ".toml", ".lock":
		return a.theme.AddFG
	case ".sh", ".bash", ".zsh", ".fish", ".nix", ".py", ".pyi", ".bzl", ".rs", "Shell", "Bazel":
		return a.theme.Accent
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hxx", ".mm", ".cu", ".cuh", ".cl", ".metal", ".zig", ".zon", ".blood", ".s", ".asm", ".ptx":
		if pal.Type != 0 && pal.Type != tcell.ColorDefault {
			return pal.Type
		}
		return a.theme.HunkFG
	case ".java", ".kt", ".kts", ".scala", ".sc", ".sbt", ".mill", ".swift", ".rb", ".rake", ".gemspec", "Ruby":
		if pal.Keyword != 0 && pal.Keyword != tcell.ColorDefault {
			return pal.Keyword
		}
		return a.theme.RenFG
	case ".html", ".htm", ".xml", ".svg", ".vue", ".svelte", ".css", ".scss", ".less", ".sass":
		if pal.Func != 0 && pal.Func != tcell.ColorDefault {
			return pal.Func
		}
		return a.theme.ModFG
	case ".sql", ".proto", ".tf", ".tfvars", ".hcl", "Dockerfile", "Makefile", "Justfile", "CMake", "CODEOWNERS":
		if pal.Number != 0 && pal.Number != tcell.ColorDefault {
			return pal.Number
		}
		return a.theme.Accent
	default:
		return a.theme.FG
	}
}
