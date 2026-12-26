package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

func paletteFromTheme(th Theme) highlight.Palette {
	switch th.Name {
	case "github-dark-default":
		// GitHub Dark Default (@primer/primitives dark.css / prettylights-syntax-*) palette.
		return highlight.Palette{
			FG:      tcell.NewRGBColor(0xf0, 0xf6, 0xfc),
			Muted:   tcell.NewRGBColor(0x91, 0x98, 0xa1),
			Accent:  tcell.NewRGBColor(0x44, 0x93, 0xf8),
			Keyword: tcell.NewRGBColor(0xff, 0x7b, 0x72), // --color-prettylights-syntax-keyword
			Type:    tcell.NewRGBColor(0xff, 0xa6, 0x57), // --color-prettylights-syntax-variable
			Func:    tcell.NewRGBColor(0xd2, 0xa8, 0xff), // --color-prettylights-syntax-entity
			String:  tcell.NewRGBColor(0xa5, 0xd6, 0xff), // --color-prettylights-syntax-string
			Number:  tcell.NewRGBColor(0x79, 0xc0, 0xff), // --color-prettylights-syntax-constant
			Warning: tcell.NewRGBColor(0xd2, 0xa8, 0xff), // builtins
			Error:   tcell.NewRGBColor(0xf8, 0x51, 0x49),
			Comment: tcell.NewRGBColor(0x91, 0x98, 0xa1), // --color-prettylights-syntax-comment
		}
	case "github-light-default":
		// GitHub Light Default (--color-prettylights-syntax-*) palette.
		return highlight.Palette{
			FG:      tcell.NewRGBColor(0x1f, 0x23, 0x28),
			Muted:   tcell.NewRGBColor(0x59, 0x63, 0x6e),
			Accent:  tcell.NewRGBColor(0x09, 0x69, 0xda),
			Keyword: tcell.NewRGBColor(0xcf, 0x22, 0x2e),
			Type:    tcell.NewRGBColor(0x95, 0x38, 0x00),
			Func:    tcell.NewRGBColor(0x82, 0x50, 0xdf),
			String:  tcell.NewRGBColor(0x0a, 0x30, 0x69),
			Number:  tcell.NewRGBColor(0x05, 0x50, 0xae),
			Warning: tcell.NewRGBColor(0x82, 0x50, 0xdf),
			Error:   tcell.NewRGBColor(0xcf, 0x22, 0x2e),
			Comment: tcell.NewRGBColor(0x59, 0x63, 0x6e),
		}
	case "tokyo-night":
		return highlight.Palette{
			FG:      tcell.NewRGBColor(0xc0, 0xca, 0xf5),
			Muted:   tcell.NewRGBColor(0x56, 0x5f, 0x89),
			Accent:  tcell.NewRGBColor(0x7a, 0xa2, 0xf7),
			Keyword: tcell.NewRGBColor(0xbb, 0x9a, 0xf7),
			Type:    tcell.NewRGBColor(0x2a, 0xc3, 0xde),
			Func:    tcell.NewRGBColor(0x7a, 0xa2, 0xf7),
			String:  tcell.NewRGBColor(0x9e, 0xce, 0x6a),
			Number:  tcell.NewRGBColor(0xff, 0x9e, 0x64),
			Warning: tcell.NewRGBColor(0xe0, 0xaf, 0x68),
			Error:   tcell.NewRGBColor(0xf7, 0x76, 0x8e),
			Comment: tcell.NewRGBColor(0x56, 0x5f, 0x89),
		}
	case "catppuccin-mocha":
		return highlight.Palette{
			FG:      tcell.NewRGBColor(0xcd, 0xd6, 0xf4),
			Muted:   tcell.NewRGBColor(0x6c, 0x70, 0x86),
			Accent:  tcell.NewRGBColor(0x89, 0xb4, 0xfa),
			Keyword: tcell.NewRGBColor(0xcb, 0xa6, 0xf7),
			Type:    tcell.NewRGBColor(0xf9, 0xe2, 0xaf),
			Func:    tcell.NewRGBColor(0x89, 0xb4, 0xfa),
			String:  tcell.NewRGBColor(0xa6, 0xe3, 0xa1),
			Number:  tcell.NewRGBColor(0xfa, 0xb3, 0x87),
			Warning: tcell.NewRGBColor(0xf9, 0xe2, 0xaf),
			Error:   tcell.NewRGBColor(0xf3, 0x8b, 0xa8),
			Comment: tcell.NewRGBColor(0x6c, 0x70, 0x86),
		}
	case "goland-dark":
		// JetBrains GoLand Dark (New UI / Islands Dark) semantic syntax palette.
		return highlight.Palette{
			FG:      tcell.NewRGBColor(0xbc, 0xbe, 0xc4),
			Muted:   tcell.NewRGBColor(0x6f, 0x73, 0x7a),
			Accent:  tcell.NewRGBColor(0x56, 0xa8, 0xf5),
			Keyword: tcell.NewRGBColor(0xcf, 0x8e, 0x6d), // JetBrains orange keywords & directives
			Type:    tcell.NewRGBColor(0x2a, 0xac, 0xb8), // GoLand teal types, interfaces, type params & struct tags
			Func:    tcell.NewRGBColor(0x56, 0xa8, 0xf5), // GoLand blue function/method decls & calls
			String:  tcell.NewRGBColor(0x6a, 0xab, 0x73), // JetBrains sage green strings
			Number:  tcell.NewRGBColor(0xc7, 0x7d, 0xba), // GoLand purple struct fields, constants & literals
			Warning: tcell.NewRGBColor(0xd5, 0xb7, 0x78), // GoLand gold escapes, fmt verbs & builtins
			Error:   tcell.NewRGBColor(0xf7, 0x54, 0x64),
			Comment: tcell.NewRGBColor(0x7a, 0x7e, 0x85),
		}
	case "goland-light":
		// JetBrains GoLand Light (New UI / Islands Light) semantic syntax palette.
		return highlight.Palette{
			FG:      tcell.NewRGBColor(0x08, 0x08, 0x08),
			Muted:   tcell.NewRGBColor(0x6c, 0x70, 0x7e),
			Accent:  tcell.NewRGBColor(0x35, 0x74, 0xf0),
			Keyword: tcell.NewRGBColor(0x00, 0x33, 0xb3), // JetBrains navy blue keywords
			Type:    tcell.NewRGBColor(0x00, 0x73, 0x80), // GoLand deep teal types, interfaces & struct tags (WCAG AA on diff rows)
			Func:    tcell.NewRGBColor(0x00, 0x62, 0x7a), // GoLand teal-blue function/method decls & calls
			String:  tcell.NewRGBColor(0x06, 0x7d, 0x17), // JetBrains forest green strings
			Number:  tcell.NewRGBColor(0x87, 0x10, 0x94), // JetBrains purple struct fields & constants
			Warning: tcell.NewRGBColor(0x9e, 0x5c, 0x00), // GoLand amber escapes, fmt verbs & builtins
			Error:   tcell.NewRGBColor(0xc7, 0x22, 0x2d),
			Comment: tcell.NewRGBColor(0x70, 0x74, 0x80),
		}
	}
	return highlight.Palette{
		FG:      th.FG,
		Muted:   th.Muted,
		Accent:  th.Accent,
		Keyword: th.RenFG,
		Type:    th.HunkFG,
		Func:    th.Accent,
		String:  th.AddFG,
		Number:  th.ModFG,
		Warning: th.ModFG,
		Error:   th.DelFG,
		Comment: th.Muted,
	}
}

func newThemeHighlighter(th Theme, opts changeset.Options) *highlight.Highlighter {
	italicComments := opts.ItalicComments
	if !opts.NoItalicComments && !opts.ItalicComments {
		italicComments = true
	}
	hl := highlight.New(th.ChromaStyle)
	hl.SetItalicComments(italicComments)
	hl.SetPalette(paletteFromTheme(th))
	return hl
}

func isMarkdownFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".mdx", ".markdown":
		return true
	}
	return false
}

func (a *App) hasMarkdownSlot() bool {
	for i := range a.slots {
		if isMarkdownFile(a.slots[i].entry.Path) {
			return true
		}
	}
	return false
}

// isMermaidFenceStart matches opening ```mermaid or ~~~mermaid fences.
func isMermaidFenceStart(line string) (fence string, ok bool) {
	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, "```") {
		lang := strings.TrimSpace(strings.TrimLeft(t, "`"))
		if strings.EqualFold(lang, "mermaid") || strings.HasPrefix(strings.ToLower(lang), "mermaid ") {
			return "```", true
		}
	}
	if strings.HasPrefix(t, "~~~") {
		lang := strings.TrimSpace(strings.TrimLeft(t, "~"))
		if strings.EqualFold(lang, "mermaid") || strings.HasPrefix(strings.ToLower(lang), "mermaid ") {
			return "~~~", true
		}
	}
	return "", false
}

// isMermaidHunkHeader reports whether a hunk's @@ ... @@ context label starts
// inside a Mermaid diagram (for hunks whose opening ```mermaid fence sits above
// the hunk's context window).
func isMermaidHunkHeader(hdr string) bool {
	idx := strings.LastIndex(hdr, "@@")
	if idx < 0 {
		return false
	}
	ctx := strings.TrimSpace(hdr[idx+2:])
	if ctx == "" {
		return false
	}
	low := strings.ToLower(ctx)
	if strings.HasPrefix(low, "%%{") || strings.HasPrefix(low, "subgraph ") {
		return true
	}
	if low == "flowchart" || strings.HasPrefix(low, "flowchart ") || strings.HasPrefix(low, "flowchart\t") {
		return true
	}
	if strings.HasPrefix(low, "graph ") || strings.HasPrefix(low, "graph\t") {
		rest := strings.TrimSpace(low[5:])
		switch {
		case strings.HasPrefix(rest, "td"), strings.HasPrefix(rest, "tb"),
			strings.HasPrefix(rest, "bt"), strings.HasPrefix(rest, "rl"),
			strings.HasPrefix(rest, "lr"):
			if len(rest) == 2 || rest[2] == ' ' || rest[2] == '\t' || rest[2] == ';' {
				return true
			}
		}
	}
	first := low
	if sp := strings.IndexAny(low, " \t;"); sp >= 0 {
		first = low[:sp]
	}
	switch first {
	case "sequencediagram", "classdiagram", "statediagram", "statediagram-v2",
		"erdiagram", "gantt", "pie", "journey", "gitgraph", "mindmap",
		"timeline", "quadrantchart", "requirementdiagram", "c4context",
		"c4container", "c4component", "c4dynamic", "c4deployment",
		"sankey-beta", "xychart-beta", "block-beta", "packet-beta",
		"kanban", "architecture-beta", "zenuml":
		return true
	}
	return false
}

func isMermaidClosingFence(line, fence string) bool {
	t := strings.TrimSpace(line)
	if fence != "" {
		return strings.HasPrefix(t, fence) && strings.TrimSpace(strings.TrimLeft(t, fence[:1])) == ""
	}
	return (strings.HasPrefix(t, "```") && strings.TrimSpace(strings.TrimLeft(t, "`")) == "") ||
		(strings.HasPrefix(t, "~~~") && strings.TrimSpace(strings.TrimLeft(t, "~")) == "")
}

func looksLikeMermaidStmt(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return false
	}
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "%%") ||
		strings.HasPrefix(low, "subgraph ") || low == "end" ||
		strings.HasPrefix(low, "direction ") ||
		strings.HasPrefix(low, "classdef ") ||
		strings.HasPrefix(low, "linkstyle ") ||
		strings.HasPrefix(low, "participant ") ||
		strings.HasPrefix(low, "actor ") ||
		strings.HasPrefix(low, "activate ") ||
		strings.HasPrefix(low, "deactivate ") {
		return true
	}
	for _, arrow := range []string{"-->", "-.->", "==>", "<-->", "--->", "--o", "--x", "->>", "-->>"} {
		if strings.Contains(t, arrow) {
			return true
		}
	}
	// Node declarations such as pkg_foo["label"] or f_bar("label").
	if idx := strings.Index(t, `["`); idx > 0 && strings.HasSuffix(t, `"]`) && !strings.ContainsAny(t[:idx], " \t") {
		return true
	}
	return false
}

func looksLikeMarkdownProse(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return false
	}
	if t[0] == '#' && len(t) > 1 && (t[1] == ' ' || t[1] == '#') {
		return true
	}
	if (t[0] == '-' || t[0] == '*' || t[0] == '+') && len(t) > 1 && t[1] == ' ' {
		return true
	}
	if strings.HasPrefix(t, "<details") || strings.HasPrefix(t, "</details") || strings.HasPrefix(t, "<summary") {
		return true
	}
	if strings.Contains(t, "](") {
		return true
	}
	return false
}

// hunkStartsInMermaid detects hunks whose opening ```mermaid fence sits above
// the hunk's context window — both when git placed the Mermaid keyword in @@ ... @@
// and when git placed the enclosing Markdown section heading (e.g. "## Imports") or
// nothing in @@ ... @@ while the hunk body starts inside Mermaid statements before ```.
func hunkStartsInMermaid(hk changeset.Hunk) bool {
	if isMermaidHunkHeader(hk.Header) {
		return true
	}
	mermaidStmts := 0
	nonEmpty := 0
	for i, ln := range hk.Lines {
		t := strings.TrimSpace(ln.Text)
		if t == "" {
			continue
		}
		if _, ok := isMermaidFenceStart(t); ok {
			return false
		}
		if (strings.HasPrefix(t, "```") && strings.TrimSpace(strings.TrimLeft(t, "`")) != "") ||
			(strings.HasPrefix(t, "~~~") && strings.TrimSpace(strings.TrimLeft(t, "~")) != "") {
			// Opening fence for a non-mermaid language -> lines before it were prose.
			return false
		}
		if isMermaidClosingFence(t, "") {
			// Unmatched closing fence: check if the lines above it were Mermaid statements
			// or if it is immediately followed by a readme-graphs end comment.
			if mermaidStmts >= 1 {
				return true
			}
			if i+1 < len(hk.Lines) && strings.Contains(strings.ToLower(hk.Lines[i+1].Text), "readme-graphs:end") && nonEmpty > 0 {
				return true
			}
			return false
		}
		if looksLikeMarkdownProse(t) {
			return false
		}
		nonEmpty++
		if looksLikeMermaidStmt(t) {
			mermaidStmts++
		}
	}
	return nonEmpty >= 2 && mermaidStmts == nonEmpty
}

// hideMermaidInFileDiff returns a copy of raw with every fenced mermaid block
// inside each hunk (including mid-diagram hunks and interleaved delete/add fences)
// collapsed to a single clean placeholder line, plus the count of hidden blocks.
func hideMermaidInFileDiff(raw *changeset.FileDiff) (*changeset.FileDiff, int) {
	if raw == nil || raw.Binary || raw.Skipped || !isMarkdownFile(raw.Entry.Path) || len(raw.Hunks) == 0 {
		return raw, 0
	}
	hiddenBlocks := 0
	hunks := make([]changeset.Hunk, len(raw.Hunks))
	for hi, hk := range raw.Hunks {
		var outLines []changeset.DiffLine
		startIn := hunkStartsInMermaid(hk)
		inOld := startIn
		inNew := startIn
		oldFence := ""
		newFence := ""
		blockLines := 0
		blockOld := 0
		blockNew := 0
		blockKind := changeset.LineContext

		flush := func() {
			if blockLines == 0 {
				return
			}
			label := fmt.Sprintf("◈ mermaid diagram hidden (%d line%s — M to show)", blockLines, pluralS(blockLines))
			outLines = append(outLines, changeset.DiffLine{
				Kind:   blockKind,
				OldNum: blockOld,
				NewNum: blockNew,
				Text:   label,
			})
			hiddenBlocks++
			inOld = false
			inNew = false
			oldFence = ""
			newFence = ""
			blockLines = 0
		}

		recordHidden := func(ln changeset.DiffLine) {
			if blockLines == 0 {
				blockOld = ln.OldNum
				blockNew = ln.NewNum
				blockKind = ln.Kind
			}
			blockLines++
			if (ln.Kind == changeset.LineAdd || ln.Kind == changeset.LineDelete) && blockKind == changeset.LineContext {
				blockKind = ln.Kind
			}
		}

		for i, ln := range hk.Lines {
			switch ln.Kind {
			case changeset.LineContext:
				if !inOld && !inNew {
					if f, ok := isMermaidFenceStart(ln.Text); ok {
						inOld, inNew = true, true
						oldFence, newFence = f, f
						recordHidden(ln)
						continue
					}
					outLines = append(outLines, ln)
					continue
				}
				recordHidden(ln)
				if (inOld && isMermaidClosingFence(ln.Text, oldFence)) || (inNew && isMermaidClosingFence(ln.Text, newFence)) {
					inOld, inNew = false, false
					oldFence, newFence = "", ""
					flush()
				}

			case changeset.LineDelete:
				if !inOld {
					if f, ok := isMermaidFenceStart(ln.Text); ok {
						inOld = true
						oldFence = f
						recordHidden(ln)
						continue
					}
					if inNew {
						flush()
					}
					outLines = append(outLines, ln)
					continue
				}
				recordHidden(ln)
				if isMermaidClosingFence(ln.Text, oldFence) {
					inOld = false
					oldFence = ""
					// Wait to flush if new-side mermaid lines or an immediate +```mermaid replacement follow.
					if !inNew {
						nextStartsNewMermaid := false
						if i+1 < len(hk.Lines) && hk.Lines[i+1].Kind == changeset.LineAdd {
							_, nextStartsNewMermaid = isMermaidFenceStart(hk.Lines[i+1].Text)
						}
						if !nextStartsNewMermaid {
							flush()
						}
					}
				}

			case changeset.LineAdd:
				if !inNew {
					if f, ok := isMermaidFenceStart(ln.Text); ok {
						inNew = true
						newFence = f
						recordHidden(ln)
						continue
					}
					if inOld {
						flush()
					}
					outLines = append(outLines, ln)
					continue
				}
				recordHidden(ln)
				if isMermaidClosingFence(ln.Text, newFence) {
					inNew = false
					newFence = ""
					if !inOld {
						flush()
					}
				}
			}
		}
		if blockLines > 0 {
			flush()
		}

		newH := hk
		newH.Lines = outLines
		newH.SplitRows = diff.BuildSplitRows(outLines)
		hunks[hi] = newH
	}
	if hiddenBlocks == 0 {
		return raw, 0
	}
	cp := *raw
	cp.Hunks = hunks
	return &cp, hiddenBlocks
}

func isHiddenPlaceholderLine(text string) bool {
	return strings.HasPrefix(text, "◈ mermaid diagram hidden (") ||
		(strings.HasPrefix(text, "◈ ") && strings.Contains(text, "Go import line") && strings.HasSuffix(text, "hidden (I to show)"))
}

// hunkHasVisibleDiff reports whether hk contains at least one added or deleted line
// that is not a collapsed Mermaid/Go-imports placeholder.
func hunkHasVisibleDiff(hk changeset.Hunk) bool {
	for _, ln := range hk.Lines {
		if (ln.Kind == changeset.LineAdd || ln.Kind == changeset.LineDelete) && !isHiddenPlaceholderLine(ln.Text) {
			return true
		}
	}
	return false
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (a *App) applySlotFilters(slot *fileSlot) (mermaidHidden, importsHidden int) {
	if slot.rawDiff == nil && slot.structuralDiff == nil {
		return 0, 0
	}
	cur := slot.rawDiff
	if a.opts.Structural && slot.structuralReady && slot.structuralDiff != nil {
		cur = slot.structuralDiff
	}
	if cur == nil {
		return 0, 0
	}
	if a.opts.HideMermaid {
		cur, mermaidHidden = hideMermaidInFileDiff(cur)
	}
	if a.opts.HideGoImports || a.opts.IgnoreMode.Effective(a.opts.IgnoreWhitespace) == changeset.IgnoreImportsFormat {
		cur, importsHidden = hideGoImportsInFileDiff(cur)
	}
	if a.opts.RenderMarkdown && isMarkdownFile(slot.entry.Path) {
		cur = filterRenderedMarkdownDiff(cur)
	}
	slot.diff = cur
	slot.importsHidden = importsHidden
	slot.wordDiffs = nil
	slot.unifiedWordDiffs = nil
	slot.mdHunks = nil
	return mermaidHidden, importsHidden
}

// stripGoLineComment strips a trailing // or /*...*/ comment outside Go string literals
// and trims surrounding whitespace so `import ( ... ) // note` closes cleanly.
func stripGoLineComment(s string) string {
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote != 0 {
			if ch == '\\' && inQuote == '"' {
				i++
				continue
			}
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			return strings.TrimSpace(s[:i])
		}
		if ch == '/' && i+1 < len(s) && s[i+1] == '*' {
			if end := strings.Index(s[i+2:], "*/"); end >= 0 {
				return strings.TrimSpace(s[:i] + " " + s[i+2+end+2:])
			}
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

func isGoNonImportKeyword(s string) bool {
	switch s {
	case "break", "case", "chan", "const", "continue", "default", "defer", "else",
		"fallthrough", "for", "func", "go", "goto", "if", "import", "interface",
		"map", "package", "range", "return", "select", "struct", "switch", "type", "var":
		return true
	}
	return false
}

func isValidGoIdentASCII(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

// isGoImportSpecLine reports whether trim (with Go comments stripped) is a valid
// spec inside an `import (...)` block, e.g. `"fmt"`, `f "fmt"`, `_ "embed"`, `. "pkg"`.
func isGoImportSpecLine(trim string) bool {
	if trim == "" || strings.ContainsAny(trim, "=:{};(),") {
		return false
	}
	qIdx := strings.IndexAny(trim, "\"`")
	if qIdx < 0 {
		return false
	}
	prefix := strings.TrimSpace(trim[:qIdx])
	lit := trim[qIdx:]
	if len(lit) < 3 || lit[len(lit)-1] != lit[0] {
		return false
	}
	inner := lit[1 : len(lit)-1]
	if inner == "" || strings.ContainsAny(inner, " \t\"`") {
		return false
	}
	if prefix == "" || prefix == "." || prefix == "_" {
		return true
	}
	return isValidGoIdentASCII(prefix) && !isGoNonImportKeyword(prefix)
}

func isSingleGoImportLine(trim string) bool {
	if (strings.HasPrefix(trim, "import (") || strings.HasPrefix(trim, "import(")) && strings.HasSuffix(trim, ")") {
		inner := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(trim, "import"), "(")), ")")
		return inner == "" || isGoImportSpecLine(strings.TrimSpace(inner))
	}
	if strings.HasPrefix(trim, "import \"") || strings.HasPrefix(trim, "import\t\"") ||
		strings.HasPrefix(trim, "import `") || strings.HasPrefix(trim, "import\t`") {
		return isGoImportSpecLine(strings.TrimSpace(trim[len("import"):]))
	}
	if strings.HasPrefix(trim, "import ") || strings.HasPrefix(trim, "import\t") {
		return isGoImportSpecLine(strings.TrimSpace(trim[len("import"):]))
	}
	return false
}

func isGoImportBlockOpen(trim string) bool {
	if strings.Contains(trim, ")") {
		return false
	}
	if trim == "import (" || trim == "import(" {
		return true
	}
	if strings.HasPrefix(trim, "import (") || strings.HasPrefix(trim, "import(") {
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(trim, "import")), "("))
		return rest == "" || isGoImportSpecLine(rest)
	}
	return false
}

func hunkStartsInGoImportBlock(hk changeset.Hunk) bool {
	if idx := strings.LastIndex(hk.Header, "@@"); idx >= 0 {
		ctx := stripGoLineComment(hk.Header[idx+2:])
		if ctx == "~ imports" || isGoImportBlockOpen(ctx) {
			return true
		}
	}
	specs := 0
	for _, ln := range hk.Lines {
		trim := stripGoLineComment(ln.Text)
		if trim == "" {
			continue
		}
		if trim == ")" {
			return specs >= 1
		}
		if isGoImportBlockOpen(trim) || isSingleGoImportLine(trim) {
			return false
		}
		if !isGoImportSpecLine(trim) {
			return false
		}
		specs++
	}
	return specs >= 2
}

// hideGoImportsInFileDiff hides added and deleted Go import changes while leaving
// unchanged import context lines untouched (and dropping hunks whose only changes
// were Go import additions/removals/reordering).
func hideGoImportsInFileDiff(raw *changeset.FileDiff) (*changeset.FileDiff, int) {
	if raw == nil || raw.Binary || raw.Skipped || !strings.HasSuffix(strings.ToLower(raw.Entry.Path), ".go") || len(raw.Hunks) == 0 {
		return raw, 0
	}
	hiddenLines := 0
	outHunks := make([]changeset.Hunk, 0, len(raw.Hunks))
	for _, hk := range raw.Hunks {
		startIn := hunkStartsInGoImportBlock(hk)
		inOld, inNew := startIn, startIn
		outLines := make([]changeset.DiffLine, 0, len(hk.Lines))
		hunkHidden := 0
		skipNextAddBlank := false
		skipNextDelBlank := false

		for _, ln := range hk.Lines {
			trim := stripGoLineComment(ln.Text)
			switch ln.Kind {
			case changeset.LineContext:
				skipNextAddBlank = false
				skipNextDelBlank = false
				if !inOld && !inNew && isGoImportBlockOpen(trim) {
					inOld, inNew = true, true
				} else if (inOld || inNew) && (trim == ")" || strings.HasSuffix(trim, ")")) {
					inOld, inNew = false, false
				}
				outLines = append(outLines, ln)

			case changeset.LineDelete:
				if skipNextDelBlank && strings.TrimSpace(ln.Text) == "" {
					skipNextDelBlank = false
					hunkHidden++
					continue
				}
				skipNextDelBlank = false
				if !inOld {
					if isGoImportBlockOpen(trim) {
						inOld = true
						hunkHidden++
						continue
					}
					if isSingleGoImportLine(trim) {
						skipNextDelBlank = true
						hunkHidden++
						continue
					}
					outLines = append(outLines, ln)
					continue
				}
				if trim == ")" || strings.HasSuffix(trim, ")") {
					inOld = false
					skipNextDelBlank = true
				}
				hunkHidden++

			case changeset.LineAdd:
				if skipNextAddBlank && strings.TrimSpace(ln.Text) == "" {
					skipNextAddBlank = false
					hunkHidden++
					continue
				}
				skipNextAddBlank = false
				if !inNew {
					if isGoImportBlockOpen(trim) {
						inNew = true
						hunkHidden++
						continue
					}
					if isSingleGoImportLine(trim) {
						skipNextAddBlank = true
						hunkHidden++
						continue
					}
					outLines = append(outLines, ln)
					continue
				}
				if trim == ")" || strings.HasSuffix(trim, ")") {
					inNew = false
					skipNextAddBlank = true
				}
				hunkHidden++
			}
		}

		if hunkHidden == 0 {
			outHunks = append(outHunks, hk)
			continue
		}
		hiddenLines += hunkHidden
		hasRemainingDiff := false
		for _, ol := range outLines {
			if ol.Kind == changeset.LineAdd || ol.Kind == changeset.LineDelete {
				hasRemainingDiff = true
				break
			}
		}
		if !hasRemainingDiff {
			// Entire hunk only changed Go imports -> omit hunk completely.
			continue
		}
		newH := hk
		newH.Lines = outLines
		newH.SplitRows = diff.BuildSplitRows(outLines)
		outHunks = append(outHunks, newH)
	}
	if hiddenLines == 0 {
		return raw, 0
	}
	cp := *raw
	cp.Hunks = outHunks
	return &cp, hiddenLines
}

// rebuildLayoutPreservingActiveFile runs mutate (if non-nil), rebuilds layout
// across all slots, and restores scrollY so the currently viewed file and line
// remain pinned on screen without jumping to adjacent files.
func (a *App) rebuildLayoutPreservingActiveFile(mutate func()) {
	a.stopMomentum()
	if len(a.slots) == 0 {
		if mutate != nil {
			mutate()
		}
		a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
		return
	}
	hdrH := a.streamCommitHeaderHeight()
	if a.scrollY < hdrH {
		if mutate != nil {
			mutate()
		}
		a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)
		a.clampScroll(a.bodyH())
		return
	}
	streamY := a.scrollY - hdrH
	curIdx, localRow := a.layout.locate(streamY)
	anchorHeader := localRow <= 0
	anchorSide := ""
	anchorLine := 0
	if !anchorHeader && curIdx >= 0 && curIdx < len(a.slots) {
		slot := &a.slots[curIdx]
		if slot.diff != nil && slot.diff.Loaded && len(slot.diff.Hunks) > 0 {
			fileSplit := splitForFile(slot, a.currentSplit(), a.layout.smart)
			sr := resolveStreamRow(slot, curIdx, localRow, fileSplit, a.opts.HunkHeaders, a.layout.fileGap, a.layout.hunkGap)
			switch sr.kind {
			case rowUnifiedLine:
				ln := slot.diff.Hunks[sr.hunkIdx].Lines[sr.lineIdx]
				if ln.Kind == changeset.LineDelete {
					anchorSide, anchorLine = "old", ln.OldNum
				} else {
					anchorSide, anchorLine = "new", ln.NewNum
				}
			case rowSplitLine:
				r := slot.diff.Hunks[sr.hunkIdx].SplitRows[sr.lineIdx]
				if r.HasNew {
					anchorSide, anchorLine = "new", r.NewNum
				} else if r.HasOld {
					anchorSide, anchorLine = "old", r.OldNum
				}
			case rowExpandedContext:
				anchorSide, anchorLine = "new", sr.lineIdx
			}
		}
	}

	if mutate != nil {
		mutate()
	}
	a.layout.rebuild(a.slots, a.currentSplit(), a.opts.HunkHeaders)

	if curIdx < 0 || curIdx >= len(a.slots) {
		a.clampScroll(a.bodyH())
		return
	}
	slot := &a.slots[curIdx]
	contentRows := slot.rowCount - max(0, a.layout.fileGap)
	if contentRows < 1 {
		contentRows = max(1, slot.rowCount)
	}
	maxLocal := max(0, contentRows-1)
	newLocal := 0
	if !anchorHeader {
		if anchorLine > 0 {
			if _, resolved, ok := a.resolveHunkAndOffsetForLine(slot, anchorSide, anchorLine); ok {
				newLocal = min(resolved, maxLocal)
			} else {
				newLocal = min(localRow, maxLocal)
			}
		} else {
			newLocal = min(localRow, maxLocal)
		}
	}
	a.scrollY = hdrH + a.layout.offsets[curIdx] + newLocal
	a.clampScroll(a.bodyH())
	if !a.focusSidebar {
		a.syncSidebarToFile(curIdx)
	}
}

func (a *App) toggleHideMermaid() {
	a.opts.HideMermaid = !a.opts.HideMermaid
	a.savePref(func(p *config.Preferences) { p.HideMermaid = ptrBool(a.opts.HideMermaid) })
	total := 0
	a.rebuildLayoutPreservingActiveFile(func() {
		for i := range a.slots {
			n, _ := a.applySlotFilters(&a.slots[i])
			total += n
		}
	})
	if a.opts.HideMermaid {
		if total > 0 {
			a.statusMsg = fmt.Sprintf("mermaid diffs: hidden (%d block%s)", total, pluralS(total))
		} else {
			a.statusMsg = "mermaid diffs: hidden (none in loaded files)"
		}
	} else {
		a.statusMsg = "mermaid diffs: shown"
	}
}

func (a *App) toggleHideGoImports() {
	a.opts.HideGoImports = !a.opts.HideGoImports
	a.savePref(func(p *config.Preferences) { p.HideGoImports = ptrBool(a.opts.HideGoImports) })
	total := 0
	a.rebuildLayoutPreservingActiveFile(func() {
		for i := range a.slots {
			_, n := a.applySlotFilters(&a.slots[i])
			total += n
		}
	})
	if a.opts.HideGoImports {
		if total > 0 {
			a.statusMsg = fmt.Sprintf("go import changes: hidden (%d line%s)", total, pluralS(total))
		} else {
			a.statusMsg = "go import changes: hidden (none in loaded files)"
		}
	} else {
		a.statusMsg = "go import changes: shown"
	}
}
