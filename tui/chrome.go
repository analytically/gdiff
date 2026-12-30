package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/core/theme"
	"github.com/analytically/gdiff/diff/search"
	"github.com/gdamore/tcell/v2"
)

type menuID int

const (
	menuNone menuID = iota
	menuView
	menuNavigate
	menuAgent
	menuTheme
	menuHelp
)

type menuSpec struct {
	id    menuID
	label string
	left  int
	width int
}

type menuItem struct {
	label        string
	hint         string
	checked      *bool
	radio        bool
	separator    bool
	submenu      menuID
	action       func(*App) bool   // returns true to quit
	onRightClick func(*App) string // optional: returns updated hint on right-click
}

const topBodyY = 2 // row 0 = menu bar, row 1 = hairline divider

func (a *App) effectiveBreadcrumbs() string {
	// Hide file breadcrumbs in commits mode so the commit header card sits flush at top.
	if a.showCommitsSidebar {
		return "off"
	}
	return a.opts.Breadcrumbs
}

func (a *App) diffTopY() int {
	y := topBodyY + a.pinnedCommitHeaderHeight()
	if a.effectiveBreadcrumbs() == "top" {
		y++
	}
	return y
}

func (a *App) sidebarPanelH() int {
	sub := topBodyY + 1
	if a.height <= sub {
		return 1
	}
	return a.height - sub
}

func (a *App) bodyH() int {
	sub := topBodyY + 1 + a.commitPromptBarHeight() + a.pinnedCommitHeaderHeight() + a.agentDrawerHeight()
	bc := a.effectiveBreadcrumbs()
	if bc == "top" || bc == "bottom" {
		sub++
	}
	if a.height <= sub {
		return 1
	}
	return a.height - sub
}

var staticMenuSpecs = [4]menuSpec{
	{id: menuView, label: "View"},
	{id: menuNavigate, label: "Navigate"},
	{id: menuAgent, label: "Agent"},
	{id: menuHelp, label: "Help"},
}

func menuMnemonicFromKey(ev *tcell.EventKey) (menuID, bool) {
	if ev.Key() != tcell.KeyRune || ev.Modifiers()&tcell.ModAlt == 0 {
		return menuNone, false
	}
	switch unicode.ToLower(ev.Rune()) {
	case 'v':
		return menuView, true
	case 'n':
		return menuNavigate, true
	case 'a':
		return menuAgent, true
	case 't':
		return menuTheme, true
	}
	return menuNone, false
}

func (a *App) openMenu(id menuID) {
	a.cancelThemePreview()
	a.activeMenu = id
	a.menuScroll = 0
	a.menuFollowCursor = true
	if id == menuTheme {
		a.menuCursor = a.activeThemeMenuIndex()
		a.syncMenuThemePreview()
		return
	}
	a.menuCursor = 0
}

func (a *App) menuSpecs() [4]menuSpec {
	specs := staticMenuSpecs
	specs[3].label = "?"
	x := 1
	for i := range specs {
		specs[i].left = x
		specs[i].width = len(specs[i].label) + 2
		x += specs[i].width + 1
	}
	return specs
}

func (a *App) cycleTopMenu(dir int) {
	specs := a.menuSpecs()
	idx := 0
	for i, sp := range specs {
		if sp.id == a.activeMenu {
			idx = i
			break
		}
	}
	next := (idx + dir + len(specs)) % len(specs)
	a.activeMenu = specs[next].id
	a.menuCursor = 0
	a.menuScroll = 0
}

func (a *App) applyTheme(id string) {
	a.themePreviewActive = false
	a.themePreviewOrig = ""
	a.theme = theme.Resolve(id)
	a.opts.Theme = id
	a.hl.SetStyle(a.theme.ChromaStyle)
	a.hl.SetPalette(paletteFromTheme(a.theme))
	a.savePref(func(p *config.Preferences) { p.Theme = id })
	if tracksOmarchyTheme(id) {
		a.omarchyGen = theme.OmarchyGeneration()
		if theme.HasOmarchy() {
			a.termCaps.LightBG = a.theme.Light
		}
		a.ensureOmarchyWatch()
		if name := theme.OmarchyThemeName(); name != "" {
			a.statusMsg = "theme: " + id + " (" + name + ")"
			return
		}
	} else {
		a.stopOmarchyWatch()
	}
	a.statusMsg = "theme: " + id
}

func (a *App) beginThemePreview() {
	if a.themePreviewActive {
		return
	}
	orig := a.opts.Theme
	if orig == "" {
		orig = a.theme.Name
	}
	a.themePreviewOrig = orig
	a.themePreviewActive = true
}

func (a *App) previewTheme(id string) {
	th := theme.Resolve(id)
	if a.theme.Name == th.Name {
		return
	}
	a.theme = th
	a.hl.SetStyle(th.ChromaStyle)
	a.hl.SetPalette(paletteFromTheme(th))
}

func (a *App) cancelThemePreview() {
	if !a.themePreviewActive {
		return
	}
	orig := a.themePreviewOrig
	a.themePreviewActive = false
	a.themePreviewOrig = ""
	a.previewTheme(orig)
	if tracksOmarchyTheme(orig) {
		a.omarchyGen = theme.OmarchyGeneration()
	}
}

func (a *App) syncPaletteThemePreview() {
	cmds := a.paletteCommands()
	if a.paletteIdx >= 0 && a.paletteIdx < len(cmds) {
		if strings.HasPrefix(cmds[a.paletteIdx].label, "Theme: ") {
			a.beginThemePreview()
			a.previewTheme(strings.TrimPrefix(cmds[a.paletteIdx].label, "Theme: "))
			return
		}
	}
	a.cancelThemePreview()
}

func (a *App) closeMenus() {
	a.cancelThemePreview()
	a.activeMenu = menuNone
	a.themeSubOpen = false
	a.themeSubBox = [4]int{}
}

func (a *App) openThemeSubmenu() {
	a.themeSubOpen = true
	a.themeSubScroll = 0
	a.themeSubFollowCursor = true
	a.themeSubCursor = a.activeThemeMenuIndex()
	a.syncMenuThemePreview()
}

func (a *App) closeThemeSubmenu() {
	if !a.themeSubOpen {
		return
	}
	a.themeSubOpen = false
	a.themeSubBox = [4]int{}
	a.cancelThemePreview()
}

func (a *App) syncMenuThemePreview() {
	if a.activeMenu == menuView && a.themeSubOpen {
		items := a.menuItems(menuTheme)
		if a.themeSubCursor >= 0 && a.themeSubCursor < len(items) && !items[a.themeSubCursor].separator {
			a.beginThemePreview()
			a.previewTheme(items[a.themeSubCursor].label)
		}
		return
	}
	if a.activeMenu != menuTheme {
		return
	}
	items := a.menuItems(menuTheme)
	if a.menuCursor >= 0 && a.menuCursor < len(items) && !items[a.menuCursor].separator {
		a.beginThemePreview()
		a.previewTheme(items[a.menuCursor].label)
	}
}

func (a *App) cycleTheme(delta int) {
	ids := theme.IDs()
	if len(ids) == 0 {
		return
	}
	cur := a.opts.Theme
	if cur == "" {
		cur = a.theme.Name
	}
	idx := -1
	for i, id := range ids {
		if id == cur || theme.Resolve(id).Name == a.theme.Name {
			idx = i
			break
		}
	}
	next := (idx + delta) % len(ids)
	if next < 0 {
		next += len(ids)
	}
	a.applyTheme(ids[next])
}

func (a *App) activeThemeMenuIndex() int {
	items := a.menuItems(menuTheme)
	cur := a.opts.Theme
	if cur == "" {
		cur = a.theme.Name
	}
	for i, it := range items {
		if it.separator {
			continue
		}
		if it.label == cur || theme.Resolve(it.label).Name == a.theme.Name {
			return i
		}
	}
	return 0
}

func (a *App) menuItems(id menuID) []menuItem {
	t := true
	f := false
	reloadLabel := "Reload diff"
	if a.showCommitsSidebar {
		reloadLabel = "Reload commits"
	}
	switch id {
	case menuView:
		isSplit := a.opts.Mode == changeset.ModeSplit
		isUni := a.opts.Mode == changeset.ModeUnified
		isSmart := a.opts.Mode == changeset.ModeSmart
		isAuto := a.opts.Mode == changeset.ModeAuto
		bc := a.opts.Breadcrumbs
		if bc == "" {
			bc = "off"
		}
		cursor := a.opts.CursorLine
		if cursor == "" {
			cursor = "off"
		}
		return []menuItem{
			// Layout
			{label: "Unified view", hint: "1", checked: boolPtr(isUni), radio: true, action: func(a *App) bool { a.setMode(changeset.ModeUnified); return false }},
			{label: "Split view", hint: "2", checked: boolPtr(isSplit), radio: true, action: func(a *App) bool { a.setMode(changeset.ModeSplit); return false }},
			{label: "Smart view", hint: "3", checked: boolPtr(isSmart), radio: true, action: func(a *App) bool { a.setMode(changeset.ModeSmart); return false }},
			{label: "Auto view", checked: boolPtr(isAuto), radio: true, action: func(a *App) bool { a.setMode(changeset.ModeAuto); return false }},
			{label: "Files sidebar", hint: "s", checked: &a.showSidebar, action: func(a *App) bool {
				a.showSidebar = !a.showSidebar
				if !a.showSidebar || a.sidebarWidth() == 0 {
					a.focusSidebar = false
				}
				a.savePref(func(p *config.Preferences) { p.ShowSidebar = ptrBool(a.showSidebar) })
				a.rebuildLayoutPreservingActiveFile(nil)
				return false
			}},
			{label: "Breadcrumbs: " + bc, action: func(a *App) bool {
				a.cycleBreadcrumbs()
				return false
			}},
			{separator: true},
			// Diff & Content
			{label: "Structural AST diff", hint: "a", checked: &a.opts.Structural, action: func(a *App) bool {
				a.toggleStructural()
				return false
			}},
			{label: "Ignore AST comments", checked: &a.opts.IgnoreComments, action: func(a *App) bool {
				a.toggleIgnoreComments()
				return false
			}},
			{label: "Render markdown", hint: "P", checked: &a.opts.RenderMarkdown, action: func(a *App) bool {
				a.toggleRenderMarkdown()
				return false
			}},
			{label: "Hide mermaid diffs", hint: "M", checked: &a.opts.HideMermaid, action: func(a *App) bool {
				a.toggleHideMermaid()
				return false
			}},
			{label: "Hide Go import changes", hint: "I", checked: &a.opts.HideGoImports, action: func(a *App) bool {
				a.toggleHideGoImports()
				return false
			}},
			{label: "Collapse generated & vendored", hint: "V", checked: &a.opts.CollapseGenerated, action: func(a *App) bool {
				a.toggleCollapseGenerated()
				return false
			}},
			{label: "Ignore: " + a.effectiveIgnoreMode().Label(), hint: "W", action: func(a *App) bool {
				a.toggleIgnoreWhitespace(a.runCtx)
				return false
			}},
			{label: "Whitespaces", checked: &a.opts.ShowWhitespaces, action: func(a *App) bool {
				a.opts.ShowWhitespaces = !a.opts.ShowWhitespaces
				a.savePref(func(p *config.Preferences) { p.ShowWhitespaces = ptrBool(a.opts.ShowWhitespaces) })
				return false
			}},
			{separator: true},
			// Overlays & Display
			{label: "Blame gutter", hint: "B", checked: &a.opts.Blame, action: func(a *App) bool {
				a.toggleBlame()
				return false
			}},
			{label: "Coverage overlay", hint: a.coverageMenuHint(), checked: &a.showCoverage, action: func(a *App) bool {
				a.toggleCoverage()
				return false
			}},
			{label: "Line numbers", checked: &a.opts.LineNumbers, action: func(a *App) bool {
				a.opts.LineNumbers = !a.opts.LineNumbers
				a.savePref(func(p *config.Preferences) { p.LineNumbers = ptrBool(a.opts.LineNumbers) })
				return false
			}},
			{label: "Hunk headers", checked: &a.opts.HunkHeaders, action: func(a *App) bool {
				a.opts.HunkHeaders = !a.opts.HunkHeaders
				a.savePref(func(p *config.Preferences) { p.HunkHeaders = ptrBool(a.opts.HunkHeaders) })
				a.rebuildLayoutPreservingActiveFile(nil)
				return false
			}},
			{label: "Soft-wrap", hint: "w", checked: &a.opts.Wrap, action: func(a *App) bool {
				a.opts.Wrap = !a.opts.Wrap
				a.savePref(func(p *config.Preferences) { p.Wrap = ptrBool(a.opts.Wrap) })
				return false
			}},
			{label: "Italic comments", checked: &a.opts.ItalicComments, action: func(a *App) bool {
				a.toggleItalicComments()
				return false
			}},
			{label: "Cursor: " + cursor, action: func(a *App) bool {
				switch a.opts.CursorLine {
				case "row":
					a.opts.CursorLine = "number"
				case "number":
					a.opts.CursorLine = "off"
				default:
					a.opts.CursorLine = "row"
				}
				a.savePref(func(p *config.Preferences) { p.CursorLine = a.opts.CursorLine })
				return false
			}},
			{separator: true},
			// Appearance
			{label: "Theme", hint: "▸", submenu: menuTheme},
			{label: "Transparent", checked: &a.opts.TransparentBG, action: func(a *App) bool {
				a.toggleTransparent()
				return false
			}},
			{separator: true},
			{label: reloadLabel, hint: "r", action: func(a *App) bool {
				a.reloadActiveView(a.runCtx)
				return false
			}},
		}
	case menuNavigate:
		filterLabel := "Filter files…"
		if a.showCommitsSidebar {
			filterLabel = "Filter commits…"
		}
		uncovHint := "U"
		if a.cov == nil {
			uncovHint = "U (no file)"
		}
		return []menuItem{
			// Files, hunks & annotations
			{label: "Next file", hint: ".", action: func(a *App) bool { a.jumpFile(1); return false }},
			{label: "Previous file", hint: ",", action: func(a *App) bool { a.jumpFile(-1); return false }},
			{label: "Next hunk", hint: "]", action: func(a *App) bool { a.jumpHunk(1); return false }},
			{label: "Previous hunk", hint: "[", action: func(a *App) bool { a.jumpHunk(-1); return false }},
			{label: "Next note", hint: "}", action: func(a *App) bool { a.jumpNote(1); return false }},
			{label: "Previous note", hint: "{", action: func(a *App) bool { a.jumpNote(-1); return false }},
			{label: "Next uncovered line", hint: uncovHint, action: func(a *App) bool { a.jumpNextUncovered(); return false }},
			{separator: true},
			// Search & Filter
			{label: filterLabel, hint: "f", action: func(a *App) bool {
				if !a.showSidebar && a.width >= 60 {
					a.showSidebar = true
					a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
				}
				a.filterStartScrollY = a.scrollY
				a.inputMode = inputFilter
				a.inputBuf = a.sidebarFilter
				return false
			}},
			{label: "Search modified files…", hint: "/ ⌘F", action: func(a *App) bool { a.openSearchModal(a.runCtx, search.ScopeModified); return false }},
			{label: "Search entire repo…", hint: "/ →", action: func(a *App) bool { a.openSearchModal(a.runCtx, search.ScopeRepo); return false }},
			{label: "Search commits…", hint: "/ →→", action: func(a *App) bool { a.openSearchModal(a.runCtx, search.ScopeCommits); return false }},
			{separator: true},
			// Scroll
			{label: "Top", hint: "g", action: func(a *App) bool { a.scrollToDiff(0); return false }},
			{label: "Bottom", hint: "G", action: func(a *App) bool { a.scrollToDiff(a.maxDiffScroll(a.bodyH())); return false }},
		}
	case menuAgent:
		return []menuItem{
			// Notes & Comment
			{label: "Show agent notes", checked: &a.opts.AgentNotes, action: func(a *App) bool {
				a.opts.AgentNotes = !a.opts.AgentNotes
				a.opts.NoAgentNotes = !a.opts.AgentNotes
				a.savePref(func(p *config.Preferences) { p.AgentNotes = ptrBool(a.opts.AgentNotes) })
				return false
			}},
			{label: "Comment in agent bar", hint: "c", action: func(a *App) bool {
				if a.commitPromptBarHeight() > 0 {
					a.commitPromptFocused = true
					a.inputMode = inputNone
					a.inputBuf = ""
				} else {
					a.statusMsg = "agent prompt bar is only available in commits mode"
				}
				return false
			}},
			{label: "Add inline note…", hint: "i", action: func(a *App) bool { a.inputMode = inputNote; a.inputBuf = ""; return false }},
			{separator: true},
			// Handoff & Copy
			{label: "Send commit to session…", hint: "o", action: func(a *App) bool { a.openAgentPicker(a.runCtx, sendKindCommit); return false }},
			{label: "Send pointer to session…", hint: "p", action: func(a *App) bool { a.openAgentPicker(a.runCtx, sendKindPointer); return false }},
			{label: "Copy commit for agent", hint: "Y", action: func(a *App) bool { a.copyCommitForAgent(a.runCtx); return false }},
			{label: "Copy rebase command", hint: "R", action: func(a *App) bool {
				if a.commitMeta != nil {
					_ = copyToClipboard(a.commitMeta.RebaseCommand())
					a.statusMsg = "copied rebase cmd"
				} else {
					a.statusMsg = "no commit loaded for rebase command"
				}
				return false
			}},
			{separator: true},
			// Verbosity
			{label: "Verbosity: brief", checked: boolPtr(a.effectiveModelVerbosity() == "brief"), radio: true, action: func(a *App) bool {
				a.setModelVerbosity("brief")
				return false
			}},
			{label: "Verbosity: normal", checked: boolPtr(a.effectiveModelVerbosity() == "normal"), radio: true, action: func(a *App) bool {
				a.setModelVerbosity("normal")
				return false
			}},
			{label: "Verbosity: detailed", checked: boolPtr(a.effectiveModelVerbosity() == "detailed"), radio: true, action: func(a *App) bool {
				a.setModelVerbosity("detailed")
				return false
			}},
		}
	case menuTheme:
		ids := theme.IDs()
		activeID := a.opts.Theme
		if a.themePreviewActive && a.themePreviewOrig != "" {
			activeID = a.themePreviewOrig
		}
		makeThemeItem := func(id string, isLight bool) menuItem {
			th := theme.Resolve(id)
			isCur := activeID == id || (!a.themePreviewActive && activeID == "" && a.theme.Name == th.Name)
			hint := "dark"
			if isLight {
				hint = "light"
			}
			if id == theme.OmarchyThemeID {
				hint = theme.OmarchyThemeName()
				if isLight {
					if hint != "" {
						hint += " · light"
					} else {
						hint = "light"
					}
				} else if hint != "" {
					hint += " · dark"
				} else {
					hint = "dark"
				}
			}
			return menuItem{
				label:   id,
				hint:    hint,
				checked: boolPtr(isCur),
				action: func(a *App) bool {
					a.applyTheme(id)
					return false
				},
			}
		}
		var omarchyItems, darkItems, lightItems []menuItem
		for _, id := range ids {
			th := theme.Resolve(id)
			it := makeThemeItem(id, th.Light)
			switch {
			case id == theme.OmarchyThemeID:
				omarchyItems = append(omarchyItems, it)
			case th.Light:
				lightItems = append(lightItems, it)
			default:
				darkItems = append(darkItems, it)
			}
		}
		items := make([]menuItem, 0, len(ids)+2)
		items = append(items, omarchyItems...)
		items = append(items, darkItems...)
		if len(lightItems) > 0 {
			if len(items) > 0 {
				items = append(items, menuItem{separator: true})
			}
			items = append(items, lightItems...)
		}
		return items
	case menuHelp:
		_ = t
		_ = f
		return []menuItem{
			{label: "Keyboard shortcuts", hint: "?", action: func(a *App) bool { a.showHelp = true; return false }},
			{label: "Command palette", hint: ":", action: func(a *App) bool { a.showPalette = true; a.paletteBuf = ""; a.paletteIdx = 0; return false }},
			{separator: true},
			{label: "Quit", hint: "q", action: func(a *App) bool { return true }},
		}
	}
	return nil
}

func (a *App) setMode(m changeset.DiffMode) {
	a.opts.Mode = m
	a.layout.smart = m == changeset.ModeSmart
	a.savePref(func(p *config.Preferences) { p.Mode = m.String() })
	anchor := a.activeFileIdx()
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
	if anchor >= 0 && anchor < len(a.layout.offsets) {
		a.scrollY = a.streamCommitHeaderHeight() + a.layout.offsets[anchor]
		a.clampScroll(a.bodyH())
	}
	a.statusMsg = "mode: " + m.String()
}

func boolPtr(v bool) *bool { return &v }

func (a *App) drawMenuBar(w int) {
	bg := a.surface(a.theme.HeaderBG)
	st := tcell.StyleDefault.Background(bg).Foreground(a.theme.HeaderFG)
	fillRow(a.screen, 0, 0, w, st)

	specs := a.menuSpecs()
	x := 1
	a.modePillHits = a.modePillHits[:0]
	if w >= 60 {
		// Flat modern menu bar (VS Code / Zed style): clean idle labels on HeaderBG,
		// highlighted only on hover or when open.
		btnSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.FooterFG)
		hoverSt := tcell.StyleDefault.Background(a.theme.SidebarAct).Foreground(a.theme.HeaderFG)
		activeSt := tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.Accent).Bold(true)
		for i, sp := range specs {
			if i > 0 {
				x++
			}
			mst := btnSt
			if a.activeMenu == sp.id || (a.activeMenu == menuTheme && sp.id == menuView) {
				mst = activeSt
			} else if a.hoveredMenu == sp.id {
				mst = hoverSt
			}
			x = drawText(a.screen, x, 0, w-1, " ", mst)
			if sp.id != menuHelp && len(sp.label) > 0 {
				x = drawText(a.screen, x, 0, w-1, sp.label[:1], mst.Underline(true))
				x = drawText(a.screen, x, 0, w-1, sp.label[1:], mst)
			} else {
				x = drawText(a.screen, x, 0, w-1, sp.label, mst)
			}
			x = drawText(a.screen, x, 0, w-1, " ", mst)
		}
		// Compact clickable segmented mode switcher (Diff | Commits).
		// Keep mode switching accessible on narrow splits by compacting padding before hiding.
		if w >= 60 {
			x = drawText(a.screen, x, 0, w-1, " │ ", st.Foreground(a.theme.Border))
			pills := [2]struct {
				id     string
				label  string
				active bool
			}{
				{"diff", " Diff ", !a.showCommitsSidebar},
				{"commits", " Commits ", a.showCommitsSidebar},
			}
			if w < 72 {
				pills[0].label = "Diff"
				pills[1].label = "Commits"
			}
			sep := " "
			if w < 66 {
				sep = ""
			}
			for i, p := range pills {
				if i > 0 && sep != "" {
					x = drawText(a.screen, x, 0, w-1, sep, st)
				}
				pst := tcell.StyleDefault.Background(bg).Foreground(a.theme.Muted)
				if p.active {
					pst = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG).Bold(true)
				}
				startX := x
				x = drawText(a.screen, x, 0, w-1, p.label, pst)
				if x > startX {
					a.modePillHits = append(a.modePillHits, modePillHit{
						id:     p.id,
						startX: startX,
						endX:   x,
					})
				}
			}
		}
	} else {
		x = drawText(a.screen, x, 0, w-1, " F10 menu ", tcell.StyleDefault.Background(a.theme.SidebarAct).Foreground(a.theme.FG))
	}

	// Right-aligned changeset label, short commit ID + copy button, and file count/type summary.
	a.commitIDHit = [2]int{}
	a.commitCopyHit = [2]int{}
	if len(a.slots) > 0 && w-x > 14 {
		x = drawText(a.screen, x, 0, w-1, " │ ", st.Foreground(a.theme.Border))
		label := a.opts.Label
		if a.showCommitsSidebar && a.commitShort != "" {
			label = ""
		} else if label == "" {
			label = "working tree"
		}
		nFiles := len(a.slots)
		fileWord := " files"
		if nFiles == 1 {
			fileWord = " file"
		}
		singleType := len(a.fileTypeItems) == 1 && a.fileTypeOther == 0 && a.fileTypeItems[0].ext != "other"
		showTypes := false
		sumW := uintWidth(nFiles) + len(fileWord)
		if len(a.fileTypeItems) > 0 {
			if singleType {
				// e.g. "2 .go files"
				fullW := uintWidth(nFiles) + 1 + textDisplayWidth(a.fileTypeItems[0].ext) + len(fileWord)
				if w-x-fullW >= 24 {
					showTypes = true
					sumW = fullW
				}
			} else if a.fileTypeSummary != "" {
				// e.g. "5 files · .go 3 · .md 2"
				typePartW := 3 + textDisplayWidth(a.fileTypeSummary)
				fullW := uintWidth(nFiles) + len(fileWord) + typePartW
				if w-x-fullW >= 24 {
					showTypes = true
					sumW = fullW
				}
			}
		}
		commitW := 0
		if a.commitShort != "" && w-x-sumW > len(a.commitShort)+12 {
			commitW = len(a.commitShort) + 3 // "<short> ⧉ " (⧉ renders 2 cells wide in symbol fallback fonts)
			if label != "" {
				commitW += 2
			}
		}
		if label != "" {
			maxW := w - x - sumW - commitW - 3
			if maxW >= 8 {
				x = drawEllipsizedLeft(a.screen, x, 0, x+maxW, label, maxW, st.Bold(true))
			} else {
				label = ""
			}
		}
		if commitW > 0 {
			if label != "" {
				x += 2
			}
			hashStart := x
			x = drawText(a.screen, x, 0, w-1-sumW, a.commitShort, st.Foreground(a.theme.Accent).Bold(true))
			a.commitIDHit = [2]int{hashStart, x}
			x++
			copyStart := x
			x = drawText(a.screen, x, 0, w-1-sumW, "⧉", st.Foreground(a.theme.Muted))
			a.commitCopyHit = [2]int{copyStart - 1, x + 1}
			x++ // reserve trailing cell for wide ⧉ glyph rendering
		}
		a.marqueeGap = [2]int{}
		a.menuBarConvTagShown = false
		a.mu.Lock()
		a.marqueeStop = true
		a.mu.Unlock()
		if a.showCommitsSidebar && a.commitMeta != nil {
			if pfx, _, ok := splitConventionalSubject(a.commitMeta.Subject); ok {
				tag := strings.TrimSuffix(pfx, ":")
				tx := x + 1
				limit := w - 1 - sumW - 1
				if tx+textDisplayWidth(tag) <= limit {
					x = drawText(a.screen, tx, 0, limit, tag, st.Foreground(a.theme.Accent).Bold(true))
					a.menuBarConvTagShown = true
				}
			}
		}
		if sx := w - 1 - sumW; sx > x {
			mst := st.Foreground(a.theme.Muted)
			numSt := st.Foreground(a.theme.FG).Bold(true)
			sx = drawUint(a.screen, sx, 0, w-1, nFiles, numSt)
			if showTypes && singleType {
				sx = drawText(a.screen, sx, 0, w-1, " ", mst)
				ext := a.fileTypeItems[0].ext
				sx = drawText(a.screen, sx, 0, w-1, ext, st.Foreground(a.fileTypeColor(ext)))
				drawText(a.screen, sx, 0, w-1, fileWord, mst)
			} else {
				sx = drawText(a.screen, sx, 0, w-1, fileWord, mst)
				if showTypes && len(a.fileTypeItems) > 0 {
					sx = drawText(a.screen, sx, 0, w-1, " · ", mst)
					cntSt := st.Foreground(a.theme.FG)
					for i, it := range a.fileTypeItems {
						if i > 0 {
							sx = drawText(a.screen, sx, 0, w-1, " · ", mst)
						}
						sx = drawText(a.screen, sx, 0, w-1, it.ext, st.Foreground(a.fileTypeColor(it.ext)))
						if it.count > 1 {
							sx = drawText(a.screen, sx, 0, w-1, " ", mst)
							sx = drawUint(a.screen, sx, 0, w-1, it.count, cntSt)
						}
					}
					if a.fileTypeOther > 0 {
						sx = drawText(a.screen, sx, 0, w-1, " · +", mst)
						drawUint(a.screen, sx, 0, w-1, a.fileTypeOther, mst)
					}
				}
			}
		}
	} else {
		drawText(a.screen, x+1, 0, w-1, a.opts.Label+" — clean", st.Foreground(a.theme.AddFG))
	}

	// Crisp hairline divider row beneath the menu bar with sidebar tee junction.
	// Accent highlights the top edge of whichever pane currently owns keyboard focus.
	if a.height >= 4 {
		ruleBG := a.surface(a.theme.BG)
		ruleSt := tcell.StyleDefault.Background(ruleBG).Foreground(a.theme.Border)
		accentRuleSt := ruleSt.Foreground(a.theme.Accent)
		_, borderX, _, _ := a.sidebarBounds(w)
		hasSplit := borderX >= 0 && borderX < w
		sidebarFocused := hasSplit && ((a.focusSidebar && !a.commitPromptFocused) || a.draggingSidebar)
		diffFocused := hasSplit && !a.focusSidebar && !a.commitPromptFocused && !a.draggingSidebar
		for cx := 0; cx < w; cx++ {
			st := ruleSt
			if sidebarFocused && cx < borderX {
				st = accentRuleSt
			} else if diffFocused && cx > borderX {
				st = accentRuleSt
			}
			a.screen.Put(cx, 1, "─", st)
		}
		if hasSplit {
			tee := "┬"
			teeSt := ruleSt
			if sidebarFocused {
				// Use ┐ / ┌ so the focused pane's top edge turns cleanly into the shared
				// vertical splitter with zero half-cell overhang or gap on the opposite side.
				tee = "┐"
				teeSt = accentRuleSt
			} else if diffFocused {
				tee = "┌"
				teeSt = accentRuleSt
			}
			a.screen.Put(borderX, 1, tee, teeSt)
		}
	}
}

func (a *App) measureDropdownWidth(w int, items []menuItem) int {
	hasChecks := false
	maxContentW := 22
	for _, it := range items {
		if it.separator {
			continue
		}
		if it.checked != nil {
			hasChecks = true
		}
		lw := len([]rune(it.label))
		if it.hint != "" {
			lw += 3 + len([]rune(it.hint))
		}
		if lw > maxContentW {
			maxContentW = lw
		}
	}
	checkW := 0
	if hasChecks {
		checkW = 2
	}
	boxW := maxContentW + checkW + 4
	if boxW > w-2 {
		boxW = w - 2
	}
	return boxW
}

func dropdownMaxVisible(topY, h int) int {
	maxVisible := h - topY - 3
	if maxVisible < 3 {
		maxVisible = 3
	}
	return maxVisible
}

const menuWheelMinInterval = 45 * time.Millisecond

func (a *App) menuWheelInterval() time.Duration {
	if a.opts.MenuWheelDebounceMs == nil {
		return menuWheelMinInterval
	}
	ms := *a.opts.MenuWheelDebounceMs
	if ms <= 0 {
		return 0
	}
	if ms > 250 {
		ms = 250
	}
	return time.Duration(ms) * time.Millisecond
}

// allowMenuWheelStep coalesces multi-event terminal/trackpad wheel bursts (same direction
// inside menuWheelInterval) into exactly one deterministic menu step. Direction
// reversals always apply immediately. Setting menu_wheel_debounce_ms = 0 disables coalescing.
func (a *App) allowMenuWheelStep(delta int) bool {
	if delta == 0 {
		return false
	}
	interval := a.menuWheelInterval()
	if interval <= 0 {
		return true
	}
	now := a.currentNow()
	if !a.lastMenuWheelAt.IsZero() && delta == a.lastMenuWheelDir && now.Sub(a.lastMenuWheelAt) < interval {
		return false
	}
	a.lastMenuWheelAt = now
	a.lastMenuWheelDir = delta
	return true
}

func (a *App) scrollDropdownByWheel(box [4]int, items []menuItem, mx, my, delta int, cursor, scroll *int, followCursor *bool) bool {
	bx, by, bw, bh := box[0], box[1], box[2], box[3]
	if bw <= 0 || mx < bx || mx >= bx+bw || my < by || my >= by+bh || len(items) == 0 {
		return false
	}
	if !a.allowMenuWheelStep(delta) {
		return true
	}
	maxVis := dropdownMaxVisible(by, a.height)
	maxScr := len(items) - maxVis
	if maxScr > 0 {
		// Overflowing menu: decouple viewport scroll from cursor selection so wheel
		// moves *scroll by exactly +/-1 row per tick without teleporting the cursor
		// or fighting drawDropdownBox.
		*followCursor = false
		nextScr := *scroll + delta
		if nextScr < 0 {
			nextScr = 0
		}
		if nextScr > maxScr {
			nextScr = maxScr
		}
		*scroll = nextScr
		return true
	}
	// Non-scrolling menu: step cursor by 1 non-separator item, clamping at ends (no wrap jump).
	next := *cursor + delta
	for next >= 0 && next < len(items) && items[next].separator {
		next += delta
	}
	if next >= 0 && next < len(items) {
		*cursor = next
	}
	return true
}

func (a *App) drawDropdownBox(w, h, anchorX, topY int, items []menuItem, cursor int, scroll *int, followCursor bool) [4]int {
	if len(items) == 0 {
		return [4]int{}
	}
	hasChecks := false
	for _, it := range items {
		if !it.separator && it.checked != nil {
			hasChecks = true
			break
		}
	}
	boxW := a.measureDropdownWidth(w, items)
	if anchorX+boxW >= w {
		anchorX = max(0, w-boxW-1)
	}
	if anchorX < 0 {
		anchorX = 0
	}
	if topY < 1 {
		topY = 1
	}
	maxVisible := dropdownMaxVisible(topY, h)
	shown := len(items)
	if shown > maxVisible {
		shown = maxVisible
	}
	start := 0
	if len(items) > maxVisible {
		if followCursor {
			if cursor < *scroll {
				*scroll = cursor
			}
			if cursor >= *scroll+maxVisible {
				*scroll = cursor - maxVisible + 1
			}
		}
		if *scroll > len(items)-maxVisible {
			*scroll = len(items) - maxVisible
		}
		if *scroll < 0 {
			*scroll = 0
		}
		start = *scroll
	} else {
		*scroll = 0
	}
	boxH := shown + 2
	if boxH > h-topY-1 {
		boxH = h - topY - 1
	}
	if boxH < 3 {
		return [4]int{}
	}
	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	border := bg.Foreground(a.theme.Accent)

	for r := 0; r < boxH; r++ {
		fillRow(a.screen, anchorX, topY+r, boxW, bg)
		a.screen.SetContent(anchorX, topY+r, '│', nil, border)
		a.screen.SetContent(anchorX+boxW-1, topY+r, '│', nil, border)
	}
	for c := 0; c < boxW; c++ {
		a.screen.SetContent(anchorX+c, topY, '─', nil, border)
		a.screen.SetContent(anchorX+c, topY+boxH-1, '─', nil, border)
	}
	a.screen.SetContent(anchorX, topY, '╭', nil, border)
	a.screen.SetContent(anchorX+boxW-1, topY, '╮', nil, border)
	a.screen.SetContent(anchorX, topY+boxH-1, '╰', nil, border)
	a.screen.SetContent(anchorX+boxW-1, topY+boxH-1, '╯', nil, border)
	if len(items) > maxVisible {
		rangeLbl := fmt.Sprintf(" %d–%d / %d ", start+1, start+shown, len(items))
		if rw := textDisplayWidth(rangeLbl); rw < boxW-4 {
			drawText(a.screen, anchorX+boxW-2-rw, topY+boxH-1, anchorX+boxW-1, rangeLbl, bg.Foreground(a.theme.Muted))
		}
	}

	for v := 0; v < shown; v++ {
		i := start + v
		it := items[i]
		ry := topY + 1 + v
		if ry >= topY+boxH-1 {
			break
		}
		if it.separator {
			for c := 1; c < boxW-1; c++ {
				a.screen.SetContent(anchorX+c, ry, '─', nil, bg.Foreground(a.theme.Border))
			}
			continue
		}
		st := bg
		hintSt := st.Foreground(a.theme.Muted)
		if i == cursor {
			st = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.FG).Bold(true)
			hintSt = st.Foreground(a.theme.Accent).Bold(true)
			fillRow(a.screen, anchorX+1, ry, boxW-2, st)
		}
		cx := anchorX + 2
		if hasChecks {
			check := "  "
			checkSt := st.Foreground(a.theme.AddFG)
			if it.radio {
				if it.checked != nil && *it.checked {
					check = "● "
					checkSt = st.Foreground(a.theme.Accent)
				} else {
					check = "○ "
					checkSt = st.Foreground(a.theme.Muted)
				}
			} else if it.checked != nil && *it.checked {
				check = "✓ "
			}
			cx = drawText(a.screen, cx, ry, anchorX+boxW-2, check, checkSt)
		}
		hintW := textDisplayWidth(it.hint)
		drawText(a.screen, cx, ry, anchorX+boxW-2-hintW-1, it.label, st)
		if it.hint != "" {
			drawText(a.screen, anchorX+boxW-2-hintW, ry, anchorX+boxW-2, it.hint, hintSt)
		}
	}
	return [4]int{anchorX, topY, boxW, boxH}
}

func (a *App) drawMenuDropdown(w, h int) {
	a.themeSubBox = [4]int{}
	if a.activeMenu == menuNone {
		return
	}
	var anchorX int
	anchorID := a.activeMenu
	if anchorID == menuTheme {
		anchorID = menuView
	}
	for _, sp := range a.menuSpecs() {
		if sp.id == anchorID {
			anchorX = sp.left
			break
		}
	}
	items := a.menuItems(a.activeMenu)
	if len(items) == 0 {
		return
	}
	a.menuBox = a.drawDropdownBox(w, h, anchorX, 1, items, a.menuCursor, &a.menuScroll, a.menuFollowCursor)

	// Render cascading Theme submenu next to View (never overlapping View).
	if a.activeMenu == menuView && a.themeSubOpen {
		subItems := a.menuItems(menuTheme)
		if len(subItems) == 0 {
			return
		}
		themeRow := 0
		for i, it := range items {
			if it.submenu == menuTheme {
				themeRow = i
				break
			}
		}
		subW := a.measureDropdownWidth(w, subItems)
		subX := a.menuBox[0] + a.menuBox[2]
		if subX+subW >= w {
			subX = max(0, a.menuBox[0]-subW)
		}
		subY := a.menuBox[1] + themeRow - a.menuScroll
		if subY < 1 {
			subY = 1
		}
		// Ensure submenu has room vertically by sliding upward when near the bottom.
		desiredH := min(len(subItems)+2, max(5, h-3))
		if subY+desiredH > h-1 {
			subY = max(1, h-1-desiredH)
		}
		a.themeSubBox = a.drawDropdownBox(w, h, subX, subY, subItems, a.themeSubCursor, &a.themeSubScroll, a.themeSubFollowCursor)
	}
}

func scrollbarMetrics(h, total, scrollY int) (thumbPos, thumbH, maxScroll int) {
	if h <= 2 || total <= h {
		return 0, h, 0
	}
	thumbH = (h * h) / total
	if thumbH < 2 {
		thumbH = 2
	}
	if thumbH > h {
		thumbH = h
	}
	maxScroll = total - h
	if maxScroll < 0 {
		maxScroll = 0
	}
	return scrollbarMetricsWithMax(h, total, scrollY, maxScroll)
}

func scrollbarMetricsWithMax(h, total, scrollY, maxScroll int) (thumbPos, thumbH, outMax int) {
	if h <= 0 || total <= h {
		return 0, h, 0
	}
	thumbH = (h * h) / total
	if thumbH < 2 {
		thumbH = 2
	}
	if thumbH > h {
		thumbH = h
	}
	if maxScroll < 0 {
		maxScroll = 0
	}
	if scrollY < 0 {
		scrollY = 0
	}
	if scrollY > maxScroll {
		scrollY = maxScroll
	}
	if maxScroll > 0 {
		thumbPos = (scrollY * (h - thumbH)) / maxScroll
		if thumbPos < 0 {
			thumbPos = 0
		}
		if thumbPos > h-thumbH {
			thumbPos = h - thumbH
		}
	}
	return thumbPos, thumbH, maxScroll
}

var lowerEighths = [8]rune{'█', '▇', '▆', '▅', '▄', '▃', '▂', '▁'}

func (a *App) drawScrollbar(x, y, h int) {
	total := a.totalStreamRows()
	maxScroll := a.maxDiffScroll(h)
	if h <= 2 || maxScroll <= 0 {
		return
	}
	bg := a.codeSurface(a.theme.BG)
	trackSt := tcell.StyleDefault.Background(bg).Foreground(a.theme.Border)
	thumbFG := a.theme.Muted
	if a.draggingScrollbar {
		thumbFG = a.theme.Accent
	}
	thumbSt := tcell.StyleDefault.Background(bg).Foreground(thumbFG)

	_, thumbH, _ := scrollbarMetricsWithMax(h, total, a.scrollY, maxScroll)
	clampedY := min(max(0, a.scrollY), maxScroll)
	// Use 8x sub-cell resolution for smooth thumb motion when BG is opaque.
	if bg != tcell.ColorDefault && maxScroll > 0 && h > thumbH {
		pos8 := (clampedY * (h - thumbH) * 8) / maxScroll
		top := pos8 / 8
		sub := pos8 % 8
		for i := 0; i < h; i++ {
			a.screen.SetContent(x, y+i, '│', nil, trackSt)
		}
		if sub == 0 {
			for i := 0; i < thumbH && top+i < h; i++ {
				a.screen.SetContent(x, y+top+i, '█', nil, thumbSt)
			}
			return
		}
		// Top fractional cap: bottom (8-sub)/8 filled with thumbFG.
		if top >= 0 && top < h {
			a.screen.SetContent(x, y+top, lowerEighths[sub], nil, thumbSt)
		}
		// Full interior cells.
		for i := 1; i < thumbH && top+i < h; i++ {
			a.screen.SetContent(x, y+top+i, '█', nil, thumbSt)
		}
		// Bottom fractional cap: top sub/8 filled with thumbFG (inverted lowerEighths[sub]).
		if bot := top + thumbH; bot >= 0 && bot < h {
			invSt := tcell.StyleDefault.Background(thumbFG).Foreground(bg)
			a.screen.SetContent(x, y+bot, lowerEighths[sub], nil, invSt)
		}
		return
	}

	pos := 0
	if maxScroll > 0 {
		pos = (clampedY * (h - thumbH)) / maxScroll
	}
	thumbRune := '┃'
	if a.draggingScrollbar {
		thumbRune = '█'
	}
	for i := 0; i < h; i++ {
		if i >= pos && i < pos+thumbH {
			a.screen.SetContent(x, y+i, thumbRune, nil, thumbSt)
		} else {
			a.screen.SetContent(x, y+i, '│', nil, trackSt)
		}
	}
}

type paletteCmd struct {
	label  string
	group  string
	action func(*App) bool
}

func (a *App) paletteCommands() []paletteCmd {
	cmds := []paletteCmd{
		{label: "View: Unified mode (1)", group: "View", action: func(a *App) bool { a.setMode(changeset.ModeUnified); return false }},
		{label: "View: Split mode (2)", group: "View", action: func(a *App) bool { a.setMode(changeset.ModeSplit); return false }},
		{label: "View: Smart mode — auto + unified new/del (3)", group: "View", action: func(a *App) bool { a.setMode(changeset.ModeSmart); return false }},
		{label: "View: Toggle wrap", group: "View", action: func(a *App) bool { a.opts.Wrap = !a.opts.Wrap; return false }},
		{label: "View: Toggle sidebar", group: "View", action: func(a *App) bool {
			a.showSidebar = !a.showSidebar
			if !a.showSidebar || a.sidebarWidth() == 0 {
				a.focusSidebar = false
			}
			a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
			return false
		}},
		{label: "View: Toggle line numbers", group: "View", action: func(a *App) bool { a.opts.LineNumbers = !a.opts.LineNumbers; return false }},
		{label: "View: Toggle hunk headers", group: "View", action: func(a *App) bool {
			a.opts.HunkHeaders = !a.opts.HunkHeaders
			a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
			return false
		}},
		{label: "View: Toggle coverage overlay (C)", group: "View", action: func(a *App) bool {
			a.toggleCoverage()
			return false
		}},
		{label: "Navigate: Next uncovered line (U)", group: "Nav", action: func(a *App) bool {
			a.jumpNextUncovered()
			return false
		}},
		{label: "View: Toggle moved-block indicators (S)", group: "View", action: func(a *App) bool {
			a.toggleMovedBlocks()
			return false
		}},
		{label: "View: Toggle structural AST diff (a)", group: "View", action: func(a *App) bool {
			a.toggleStructural()
			return false
		}},
		{label: "View: Toggle ignore AST comments", group: "View", action: func(a *App) bool {
			a.toggleIgnoreComments()
			return false
		}},
		{label: "View: Toggle hide mermaid diffs (M)", group: "View", action: func(a *App) bool {
			a.toggleHideMermaid()
			return false
		}},
		{label: "View: Toggle render markdown (P)", group: "View", action: func(a *App) bool {
			a.toggleRenderMarkdown()
			return false
		}},
		{label: "View: Toggle hide Go import changes (I)", group: "View", action: func(a *App) bool {
			a.toggleHideGoImports()
			return false
		}},
		{label: "View: Toggle collapse generated & vendored (V)", group: "View", action: func(a *App) bool {
			a.toggleCollapseGenerated()
			return false
		}},
		{label: "Ignore: None", group: "View", action: func(a *App) bool { a.setIgnoreMode(a.runCtx, changeset.IgnoreNone); return false }},
		{label: "Ignore: Trim whitespaces", group: "View", action: func(a *App) bool { a.setIgnoreMode(a.runCtx, changeset.IgnoreTrimWhitespace); return false }},
		{label: "Ignore: Ignore whitespaces (W)", group: "View", action: func(a *App) bool { a.setIgnoreMode(a.runCtx, changeset.IgnoreWhitespace); return false }},
		{label: "Ignore: Whitespaces & empty lines", group: "View", action: func(a *App) bool { a.setIgnoreMode(a.runCtx, changeset.IgnoreWhitespaceEmpty); return false }},
		{label: "Ignore: Imports & formatting", group: "View", action: func(a *App) bool { a.setIgnoreMode(a.runCtx, changeset.IgnoreImportsFormat); return false }},
		{label: "Appearance: Toggle italic comments", group: "View", action: func(a *App) bool {
			a.toggleItalicComments()
			return false
		}},
		{label: "Appearance: Toggle show whitespaces", group: "View", action: func(a *App) bool {
			a.opts.ShowWhitespaces = !a.opts.ShowWhitespaces
			a.savePref(func(p *config.Preferences) { p.ShowWhitespaces = ptrBool(a.opts.ShowWhitespaces) })
			return false
		}},
		{label: "Appearance: Breadcrumbs off", group: "View", action: func(a *App) bool { a.setBreadcrumbs("off"); return false }},
		{label: "Appearance: Breadcrumbs top", group: "View", action: func(a *App) bool { a.setBreadcrumbs("top"); return false }},
		{label: "Appearance: Breadcrumbs bottom", group: "View", action: func(a *App) bool { a.setBreadcrumbs("bottom"); return false }},
		{label: "View: Cycle ignore diff mode (W)", group: "View", action: func(a *App) bool {
			a.toggleIgnoreWhitespace(a.runCtx)
			return false
		}},
		{label: "View: Expand/collapse context gap (z)", group: "View", action: func(a *App) bool {
			a.toggleContextGap(a.runCtx)
			return false
		}},
		{label: "View: Toggle agent notes", group: "View", action: func(a *App) bool {
			a.opts.AgentNotes = !a.opts.AgentNotes
			a.opts.NoAgentNotes = !a.opts.AgentNotes
			a.savePref(func(p *config.Preferences) { p.AgentNotes = ptrBool(a.opts.AgentNotes) })
			return false
		}},
		{label: "View: Toggle transparent", group: "View", action: func(a *App) bool {
			a.toggleTransparent()
			return false
		}},
		{label: "Navigate: Search modified files (/)", group: "Nav", action: func(a *App) bool { a.openSearchModal(a.runCtx, search.ScopeModified); return false }},
		{label: "Navigate: Search entire repo (rg)", group: "Nav", action: func(a *App) bool { a.openSearchModal(a.runCtx, search.ScopeRepo); return false }},
		{label: "Navigate: Search commit history", group: "Nav", action: func(a *App) bool { a.openSearchModal(a.runCtx, search.ScopeCommits); return false }},
		{label: "Navigate: Next file", group: "Nav", action: func(a *App) bool { a.jumpFile(1); return false }},
		{label: "Navigate: Previous file", group: "Nav", action: func(a *App) bool { a.jumpFile(-1); return false }},
		{label: "Navigate: Next hunk", group: "Nav", action: func(a *App) bool { a.jumpHunk(1); return false }},
		{label: "Navigate: Previous hunk", group: "Nav", action: func(a *App) bool { a.jumpHunk(-1); return false }},
		{label: "Agent: Add inline note", group: "Agent", action: func(a *App) bool { a.inputMode = inputNote; a.inputBuf = ""; return false }},
		{label: "Agent: Copy commit for review (Y)", group: "Agent", action: func(a *App) bool { a.copyCommitForAgent(a.runCtx); return false }},
		{label: "Agent: Send commit to session (o)", group: "Agent", action: func(a *App) bool { a.openAgentPicker(a.runCtx, sendKindCommit); return false }},
		{label: "Agent: Send code pointer to session (p)", group: "Agent", action: func(a *App) bool { a.openAgentPicker(a.runCtx, sendKindPointer); return false }},
		{label: "View: Reload diff / commits (r)", group: "View", action: func(a *App) bool { a.reloadActiveView(a.runCtx); return false }},
		{label: "Help: Keyboard shortcuts", group: "Help", action: func(a *App) bool { a.showHelp = true; return false }},
		{label: "App: Quit", group: "App", action: func(a *App) bool { return true }},
	}
	for _, tid := range theme.IDs() {
		id := tid
		cmds = append(cmds, paletteCmd{
			label: "Theme: " + id,
			group: "Theme",
			action: func(a *App) bool {
				a.applyTheme(id)
				return false
			},
		})
	}
	rawQ := strings.TrimSpace(a.paletteBuf)
	q := strings.ToLower(rawQ)
	if q == "" {
		return cmds
	}
	var out []paletteCmd
	if isHexCommitQuery(rawQ) && len(rawQ) >= 7 && a.opts.RepoDir != "" {
		targetQ := rawQ
		out = append(out, paletteCmd{
			label: "Navigate: Jump to commit " + ellipsizeRight(targetQ, 12),
			group: "Nav",
			action: func(a *App) bool {
				a.jumpToCommitQuery(a.runCtx, targetQ)
				return false
			},
		})
	}
	for _, c := range cmds {
		if strings.Contains(strings.ToLower(c.label), q) {
			out = append(out, c)
		}
	}
	return out
}

func splitPaletteEntry(c paletteCmd) (group, name, hint string) {
	group = c.group
	name = c.label
	if colon := strings.Index(name, ": "); colon > 0 && colon < 14 {
		prefix := name[:colon]
		if group == "" || prefix == "Ignore" || prefix == "Appearance" {
			group = prefix
		}
		name = name[colon+2:]
	}
	if strings.HasSuffix(name, ")") {
		if open := strings.LastIndex(name, " ("); open > 0 {
			cand := name[open+2 : len(name)-1]
			if len(cand) <= 4 && !strings.Contains(cand, " ") {
				hint = cand
				name = name[:open]
			}
		}
	}
	return group, name, hint
}

func (a *App) paletteGroupColor(group string) tcell.Color {
	switch group {
	case "View", "Appearance":
		return a.theme.Accent
	case "Ignore":
		return a.theme.ModFG
	case "Nav", "Navigate":
		return a.theme.AddFG
	case "Agent":
		return a.theme.RenFG
	case "Theme":
		return a.theme.HunkFG
	case "Help":
		return a.theme.FooterFG
	default:
		return a.theme.Muted
	}
}

func (a *App) drawPalette(w, h int) {
	cmds := a.paletteCommands()
	boxW := 66
	if boxW > w-4 {
		boxW = w - 4
	}
	if boxW < 28 || h < 7 {
		return
	}
	maxItems := 14
	if maxItems > h-6 {
		maxItems = h - 6
	}
	if maxItems < 1 {
		maxItems = 1
	}
	shown := len(cmds)
	if shown > maxItems {
		shown = maxItems
	}
	if shown == 0 {
		shown = 1
	}
	// Keep active cursor inside the visible scrolling window.
	start := 0
	if len(cmds) > maxItems {
		if a.paletteIdx >= maxItems {
			start = a.paletteIdx - maxItems + 1
		}
		if start+maxItems > len(cmds) {
			start = len(cmds) - maxItems
		}
		if start < 0 {
			start = 0
		}
	}

	boxH := shown + 4
	bx := (w - boxW) / 2
	by := max(1, (h-boxH)/4)
	a.paletteBox = [4]int{bx, by, boxW, boxH}
	a.paletteStart = start

	bg := tcell.StyleDefault.Background(a.theme.HeaderBG).Foreground(a.theme.FG)
	border := bg.Foreground(a.theme.Accent)
	rule := bg.Foreground(a.theme.Border)
	for r := 0; r < boxH; r++ {
		fillRow(a.screen, bx, by+r, boxW, bg)
		a.screen.SetContent(bx, by+r, '│', nil, border)
		a.screen.SetContent(bx+boxW-1, by+r, '│', nil, border)
	}
	for c := 1; c < boxW-1; c++ {
		a.screen.SetContent(bx+c, by, '─', nil, border)
		a.screen.SetContent(bx+c, by+2, '─', nil, rule)
		a.screen.SetContent(bx+c, by+boxH-1, '─', nil, border)
	}
	a.screen.SetContent(bx, by, '╭', nil, border)
	a.screen.SetContent(bx+boxW-1, by, '╮', nil, border)
	a.screen.SetContent(bx, by+2, '├', nil, border)
	a.screen.SetContent(bx+boxW-1, by+2, '┤', nil, border)
	a.screen.SetContent(bx, by+boxH-1, '╰', nil, border)
	a.screen.SetContent(bx+boxW-1, by+boxH-1, '╯', nil, border)

	// Top border title + live count / scroll range.
	drawText(a.screen, bx+2, by, bx+boxW-2, " Command Palette ", bg.Foreground(a.theme.Accent).Bold(true))
	countLabel := fmt.Sprintf(" %d cmds ", len(cmds))
	if len(cmds) > maxItems {
		countLabel = fmt.Sprintf(" %d–%d / %d ", start+1, start+shown, len(cmds))
	} else if strings.TrimSpace(a.paletteBuf) != "" {
		countLabel = fmt.Sprintf(" %d match%s ", len(cmds), map[bool]string{true: "", false: "es"}[len(cmds) == 1])
	}
	if cw := textDisplayWidth(countLabel); bx+boxW-2-cw > bx+22 {
		drawText(a.screen, bx+boxW-2-cw, by, bx+boxW-1, countLabel, bg.Foreground(a.theme.Muted))
	}

	// Input row with '>' prompt, cursor, and placeholder when empty.
	cx := drawText(a.screen, bx+2, by+1, bx+boxW-2, "› ", bg.Foreground(a.theme.Accent).Bold(true))
	if a.paletteBuf == "" {
		a.screen.SetContent(cx, by+1, '█', nil, bg.Foreground(a.theme.Accent))
		drawTextEllipRight(a.screen, cx+1, by+1, bx+boxW-2, " Type to filter commands…", bg.Foreground(a.theme.Muted))
	} else {
		cx = drawText(a.screen, cx, by+1, bx+boxW-3, a.paletteBuf, bg.Foreground(a.theme.FG).Bold(true))
		a.screen.SetContent(cx, by+1, '█', nil, bg.Foreground(a.theme.Accent))
	}

	// Empty state.
	if len(cmds) == 0 {
		drawTextEllipRight(a.screen, bx+3, by+3, bx+boxW-2, fmt.Sprintf("No command matches %q", a.paletteBuf), bg.Foreground(a.theme.Muted))
	} else {
		qLow := strings.ToLower(strings.TrimSpace(a.paletteBuf))
		for i := 0; i < shown; i++ {
			idx := start + i
			ry := by + 3 + i
			isSel := idx == a.paletteIdx
			st := bg
			if isSel {
				st = tcell.StyleDefault.Background(a.theme.SidebarSel).Foreground(a.theme.HeaderFG)
				fillRow(a.screen, bx+1, ry, boxW-2, st)
				a.screen.SetContent(bx+1, ry, '▎', nil, st.Foreground(a.theme.Accent).Bold(true))
			}

			group, name, hint := splitPaletteEntry(cmds[idx])
			// Fixed-width aligned group label for instant scannability.
			gx := bx + 3
			groupColW := 10
			if boxW < 48 {
				groupColW = 6
			}
			gFG := a.paletteGroupColor(group)
			if isSel {
				gFG = a.theme.Accent
			}
			drawTextEllipRight(a.screen, gx, ry, gx+groupColW, group, st.Foreground(gFG).Bold(true))

			// Right-aligned keycap hint.
			nameMax := bx + boxW - 2
			if hint != "" && boxW >= 40 {
				hx := bx + boxW - 2 - textDisplayWidth(hint)
				keySt := st.Foreground(a.theme.FooterFG)
				if !isSel {
					keySt = tcell.StyleDefault.Background(a.theme.SidebarAct).Foreground(a.theme.FooterFG)
				}
				drawText(a.screen, hx-1, ry, bx+boxW-1, " "+hint+" ", keySt)
				nameMax = hx - 2
			}

			// Action label with matched query substring emphasized.
			nx := gx + groupColW + 1
			nameSt := st
			if isSel {
				nameSt = st.Bold(true)
			}
			if qLow != "" {
				if spans := findAllCaseInsensitive(name, qLow); len(spans) > 0 {
					sp := spans[0]
					px := drawTextEllipRight(a.screen, nx, ry, nameMax, name[:sp.Start], nameSt)
					px = drawText(a.screen, px, ry, nameMax, name[sp.Start:sp.End], nameSt.Foreground(a.theme.Accent).Bold(true))
					drawTextEllipRight(a.screen, px, ry, nameMax, name[sp.End:], nameSt)
					continue
				}
			}
			drawTextEllipRight(a.screen, nx, ry, nameMax, name, nameSt)
		}
	}

	// Bottom border key legend.
	footer := " ↑/↓ move · Enter run · Esc close "
	if textDisplayWidth(footer) < boxW-4 {
		drawText(a.screen, bx+2, by+boxH-1, bx+boxW-2, footer, bg.Foreground(a.theme.Muted))
	}
}

// allowTransparency prevents unreadable opposing-polarity rendering
// (e.g. light-theme dark ink over a dark terminal background via ColorDefault).
func (a *App) allowTransparency() bool {
	if tracksOmarchyTheme(a.opts.Theme) && theme.HasOmarchy() {
		return true
	}
	return a.theme.Light == a.termCaps.LightBG
}

func (a *App) coverageMenuHint() string {
	if a.cov == nil {
		return "C (no file)"
	}
	return "C"
}

func (a *App) toggleTransparent() {
	next := !a.opts.TransparentBG
	a.opts.TransparentBG = next
	a.opts.TransparentSidebar = false
	a.opts.TransparentCode = false
	a.savePref(func(p *config.Preferences) {
		p.TransparentBG = ptrBool(next)
		p.TransparentSidebar = ptrBool(false)
		p.TransparentCode = ptrBool(false)
	})
	if next && !a.allowTransparency() {
		a.statusMsg = "transparent: disabled (theme polarity differs from terminal)"
	} else if next {
		a.statusMsg = "transparent: on"
	} else {
		a.statusMsg = "transparent: off"
	}
}

func (a *App) surface(c tcell.Color) tcell.Color {
	if a.opts.TransparentBG && a.allowTransparency() {
		return tcell.ColorDefault
	}
	return c
}

func (a *App) sidebarSurface(c tcell.Color) tcell.Color {
	return a.surface(c)
}

func (a *App) codeSurface(c tcell.Color) tcell.Color {
	return a.surface(c)
}
