package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

// filterRenderedMarkdownDiff removes structural CommonMark/Prettier blank lines
// immediately preceding a closing </details> tag of the same diff line kind so
// the rendered bottom rule ("───────────────") sits flush beneath the details body.
func filterRenderedMarkdownDiff(raw *changeset.FileDiff) *changeset.FileDiff {
	if raw == nil || raw.Binary || raw.Skipped || !isMarkdownFile(raw.Entry.Path) || len(raw.Hunks) == 0 {
		return raw
	}
	changed := false
	hunks := make([]changeset.Hunk, len(raw.Hunks))
	for hi, hk := range raw.Hunks {
		out := make([]changeset.DiffLine, 0, len(hk.Lines))
		for i := 0; i < len(hk.Lines); i++ {
			ln := hk.Lines[i]
			if strings.TrimSpace(ln.Text) == "" {
				// Look ahead across consecutive blank lines of the same kind to see if they precede </details>.
				j := i + 1
				for j < len(hk.Lines) && hk.Lines[j].Kind == ln.Kind && strings.TrimSpace(hk.Lines[j].Text) == "" {
					j++
				}
				if j < len(hk.Lines) && hk.Lines[j].Kind == ln.Kind &&
					strings.EqualFold(strings.TrimSpace(hk.Lines[j].Text), "</details>") {
					changed = true
					continue
				}
			}
			out = append(out, ln)
		}
		nh := hk
		if len(out) != len(hk.Lines) {
			nh.Lines = out
			nh.SplitRows = diff.BuildSplitRows(out)
		}
		hunks[hi] = nh
	}
	if !changed {
		return raw
	}
	cp := *raw
	cp.Hunks = hunks
	return &cp
}

// renderMarkdownLine converts a raw Markdown line into a visually rendered line
// with inline formatting markers (**bold**, *italic*, `code`, [label](url),
// headings, bullets, task lists, blockquotes, rules, and <summary>) stripped
// and replaced by styled spans and clean Unicode glyphs.
// Returns the rendered text, style spans, and any extracted clickable links.
func renderMarkdownLine(text string, pal highlight.Palette) (string, []highlight.Span, []lineLink) {
	if text == "" {
		return "", nil, nil
	}

	// Preserve leading indentation.
	indentEnd := 0
	for indentEnd < len(text) && (text[indentEnd] == ' ' || text[indentEnd] == '\t') {
		indentEnd++
	}
	indent := text[:indentEnd]
	trimmed := text[indentEnd:]
	if trimmed == "" {
		return text, nil, nil
	}

	// Horizontal rule: ---, ***, ___
	if isMarkdownHR(trimmed) {
		rule := indent + "────────────────────────────────────"
		return rule, []highlight.Span{{Start: len(indent), End: len(rule), FG: pal.Muted}}, nil
	}

	// Fenced code delimiter: ```lang
	if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
		lang := strings.TrimSpace(trimmed[3:])
		var label string
		if lang != "" {
			label = "─── " + lang + " ───"
		} else {
			label = "────────────────"
		}
		out := indent + label
		return out, []highlight.Span{{Start: len(indent), End: len(out), FG: pal.Muted}}, nil
	}

	// HTML <details> / </details> / <summary>Title</summary>
	lowTrim := strings.ToLower(trimmed)
	if strings.HasPrefix(lowTrim, "<details") && strings.HasSuffix(lowTrim, ">") {
		label := "─── details ───"
		out := indent + label
		return out, []highlight.Span{{Start: len(indent), End: len(out), FG: pal.Muted}}, nil
	}
	if lowTrim == "</details>" {
		label := "───────────────"
		out := indent + label
		return out, []highlight.Span{{Start: len(indent), End: len(out), FG: pal.Muted}}, nil
	}
	if strings.HasPrefix(lowTrim, "<summary") {
		if gt := strings.IndexByte(trimmed, '>'); gt >= 0 && (gt == len("<summary") || trimmed[len("<summary")] == ' ' || trimmed[len("<summary")] == '\t') {
			inner := trimmed[gt+1:]
			if idx := strings.Index(strings.ToLower(inner), "</summary>"); idx >= 0 {
				inner = inner[:idx]
			}
			inner = strings.TrimSpace(inner)
			rendered, inlineSpans, links := renderMarkdownInline(inner, pal)
			prefix := indent + "▸ "
			out := prefix + rendered
			spans := make([]highlight.Span, 0, len(inlineSpans)+2)
			spans = append(spans, highlight.Span{Start: len(indent), End: len(prefix), FG: pal.Accent, Bold: true})
			shift := len(prefix)
			spans = append(spans, fillBaseSpans(shift, len(out), inlineSpans, shift, pal.FG, true, false)...)
			for i := range links {
				links[i].startByte += shift
				links[i].endByte += shift
			}
			return out, spans, links
		}
	}

	// ATX headings: # H1 .. ###### H6
	if trimmed[0] == '#' {
		level := 0
		for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
			level++
		}
		if level > 0 && level < len(trimmed) && (trimmed[level] == ' ' || trimmed[level] == '\t') {
			headingText := strings.TrimSpace(trimmed[level:])
			rendered, inlineSpans, links := renderMarkdownInline(headingText, pal)
			var fg tcell.Color
			switch level {
			case 1:
				fg = pal.Keyword
			case 2:
				fg = pal.Accent
			case 3:
				fg = pal.Type
			default:
				fg = pal.Func
			}
			prefix := indent
			switch level {
			case 1:
				prefix += "▍ "
			case 2:
				prefix += "▎ "
			}
			out := prefix + rendered
			spans := make([]highlight.Span, 0, len(inlineSpans)+2)
			if len(prefix) > len(indent) {
				spans = append(spans, highlight.Span{Start: len(indent), End: len(prefix), FG: fg, Bold: true})
			}
			shift := len(prefix)
			spans = append(spans, fillBaseSpans(shift, len(out), inlineSpans, shift, fg, true, false)...)
			for i := range links {
				links[i].startByte += shift
				links[i].endByte += shift
			}
			return out, spans, links
		}
	}

	// Blockquote: > text
	if strings.HasPrefix(trimmed, "> ") || trimmed == ">" {
		body := ""
		if len(trimmed) > 2 {
			body = trimmed[2:]
		}
		rendered, inlineSpans, links := renderMarkdownInline(body, pal)
		prefix := indent + "│ "
		out := prefix + rendered
		spans := make([]highlight.Span, 0, len(inlineSpans)+2)
		spans = append(spans, highlight.Span{Start: len(indent), End: len(prefix), FG: pal.Accent})
		spans = append(spans, fillBaseSpans(len(prefix), len(out), inlineSpans, len(prefix), pal.Muted, false, false)...)
		shift := len(prefix)
		for i := range spans[1:] {
			spans[1+i].Italic = true
		}
		for i := range links {
			links[i].startByte += shift
			links[i].endByte += shift
		}
		return out, spans, links
	}

	// Task list items: - [ ] / - [x]
	if strings.HasPrefix(trimmed, "- [ ] ") || strings.HasPrefix(trimmed, "* [ ] ") {
		body := trimmed[6:]
		rendered, inlineSpans, links := renderMarkdownInline(body, pal)
		prefix := indent + "☐ "
		return buildPrefixedMarkdown(indent, prefix, rendered, pal.Muted, inlineSpans, links)
	}
	if strings.HasPrefix(trimmed, "- [x] ") || strings.HasPrefix(trimmed, "- [X] ") ||
		strings.HasPrefix(trimmed, "* [x] ") || strings.HasPrefix(trimmed, "* [X] ") {
		body := trimmed[6:]
		rendered, inlineSpans, links := renderMarkdownInline(body, pal)
		prefix := indent + "☑ "
		return buildPrefixedMarkdown(indent, prefix, rendered, pal.String, inlineSpans, links)
	}

	// Unordered list items: - item, * item, + item
	if (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && len(trimmed) > 1 && trimmed[1] == ' ' {
		bullet := "• "
		if len(indent) >= 2 {
			bullet = "◦ "
		}
		body := trimmed[2:]
		rendered, inlineSpans, links := renderMarkdownInline(body, pal)
		prefix := indent + bullet
		return buildPrefixedMarkdown(indent, prefix, rendered, pal.Accent, inlineSpans, links)
	}

	// Markdown table separator row: | --- | :---: |
	if strings.HasPrefix(trimmed, "|") && isTableSeparator(trimmed) {
		return renderMarkdownTableSep(indent, trimmed, nil, pal), []highlight.Span{{Start: len(indent), End: len(renderMarkdownTableSep(indent, trimmed, nil, pal)), FG: pal.Muted}}, nil
	}

	// Markdown table data/header row: render inline Markdown inside every cell.
	if strings.HasPrefix(trimmed, "|") {
		return renderMarkdownTableRow(indent, trimmed, nil, false, pal)
	}
	rendered, inlineSpans, links := renderMarkdownInline(trimmed, pal)
	if indent == "" {
		return rendered, inlineSpans, links
	}
	shift := len(indent)
	for i := range inlineSpans {
		inlineSpans[i].Start += shift
		inlineSpans[i].End += shift
	}
	for i := range links {
		links[i].startByte += shift
		links[i].endByte += shift
	}
	return indent + rendered, inlineSpans, links
}

func buildPrefixedMarkdown(indent, prefix, rendered string, prefixFG tcell.Color, inlineSpans []highlight.Span, links []lineLink) (string, []highlight.Span, []lineLink) {
	out := prefix + rendered
	shift := len(prefix)
	spans := make([]highlight.Span, 0, len(inlineSpans)+1)
	spans = append(spans, highlight.Span{Start: len(indent), End: shift, FG: prefixFG, Bold: true})
	for _, sp := range inlineSpans {
		sp.Start += shift
		sp.End += shift
		spans = append(spans, sp)
	}
	for i := range links {
		links[i].startByte += shift
		links[i].endByte += shift
	}
	return out, spans, links
}

func isMarkdownHR(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	count := 0
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ch {
			count++
		} else if trimmed[i] != ' ' {
			return false
		}
	}
	return count >= 3
}

func isTableLine(text string) bool {
	i := 0
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	return i < len(text) && text[i] == '|'
}

func splitTableCells(trimmed string) []string {
	s := strings.TrimPrefix(trimmed, "|")
	s = strings.TrimSuffix(s, "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func displayCellWidth(s string) int {
	return textDisplayWidth(s)
}

func renderMarkdownTableSep(indent, trimmed string, widths []int, pal highlight.Palette) string {
	_ = pal
	cols := widths
	if len(cols) == 0 {
		rawCells := splitTableCells(trimmed)
		cols = make([]int, len(rawCells))
		for i, c := range rawCells {
			w := len(c)
			if w < 3 {
				w = 3
			}
			cols[i] = w
		}
	}
	var b strings.Builder
	b.WriteString(indent)
	b.WriteString("├")
	for i, w := range cols {
		if i > 0 {
			b.WriteString("┼")
		}
		if w < 1 {
			w = 1
		}
		for k := 0; k < w+2; k++ {
			b.WriteString("─")
		}
	}
	b.WriteString("┤")
	return b.String()
}

type mdTableCellSpan struct {
	start int
	text  string
}

func renderMarkdownTableRow(indent, trimmed string, widths []int, isHeader bool, pal highlight.Palette) (string, []highlight.Span, []lineLink) {
	out, spans, links, _ := renderMarkdownTableRowCells(indent, trimmed, widths, isHeader, pal)
	return out, spans, links
}

func renderMarkdownTableRowCells(indent, trimmed string, widths []int, isHeader bool, pal highlight.Palette) (string, []highlight.Span, []lineLink, []mdTableCellSpan) {
	rawCells := splitTableCells(trimmed)
	var b strings.Builder
	var spans []highlight.Span
	var links []lineLink
	cellOut := make([]mdTableCellSpan, 0, len(rawCells))

	b.WriteString(indent)
	writePipe := func() {
		s := b.Len()
		b.WriteString("│")
		spans = append(spans, highlight.Span{Start: s, End: b.Len(), FG: pal.Muted})
	}
	writePipe()
	for i, rawCell := range rawCells {
		rendered, cellSpans, cellLinks := renderMarkdownInline(rawCell, pal)
		b.WriteByte(' ')
		cellStart := b.Len()
		b.WriteString(rendered)
		cellEnd := b.Len()
		cellOut = append(cellOut, mdTableCellSpan{start: cellStart, text: rendered})
		if isHeader {
			spans = append(spans, fillBaseSpans(cellStart, cellEnd, cellSpans, cellStart, pal.FG, true, false)...)
		} else {
			for _, sp := range cellSpans {
				sp.Start += cellStart
				sp.End += cellStart
				spans = append(spans, sp)
			}
		}
		for _, ln := range cellLinks {
			ln.startByte += cellStart
			ln.endByte += cellStart
			links = append(links, ln)
		}
		if i < len(widths) {
			if pad := widths[i] - displayCellWidth(rendered); pad > 0 {
				for k := 0; k < pad; k++ {
					b.WriteByte(' ')
				}
			}
		}
		b.WriteByte(' ')
		writePipe()
	}
	return b.String(), spans, links, cellOut
}

func computeTableBlockWidths(texts []string) []int {
	var widths []int
	for _, raw := range texts {
		t := strings.TrimLeft(raw, " \t")
		if isTableSeparator(t) {
			continue
		}
		cells := splitTableCells(t)
		for ci, c := range cells {
			rendered, _, _ := renderMarkdownInline(c, palZero)
			w := displayCellWidth(rendered)
			if w < 3 {
				w = 3
			}
			for len(widths) <= ci {
				widths = append(widths, 3)
			}
			if w > widths[ci] {
				widths[ci] = w
			}
		}
	}
	return widths
}

func mergeTableWidths(a, b []int) []int {
	n := max(len(a), len(b))
	if n == 0 {
		return nil
	}
	out := make([]int, n)
	for i := range n {
		w := 3
		if i < len(a) && a[i] > w {
			w = a[i]
		}
		if i < len(b) && b[i] > w {
			w = b[i]
		}
		out[i] = w
	}
	return out
}

func markdownTableColWidths(texts []string, idx int) ([]int, int, int) {
	if idx < 0 || idx >= len(texts) {
		return nil, 0, 0
	}
	start := idx
	for start > 0 && isTableLine(texts[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(texts) && isTableLine(texts[end]) {
		end++
	}
	return computeTableBlockWidths(texts[start:end]), start, end
}

var palZero highlight.Palette

// computeMarkdownTableWordDiff computes per-cell inline word-diff byte spans against
// the rendered Markdown table rows so cross-row column padding never masks or pollutes
// word-level highlights inside table cells.
func computeMarkdownTableWordDiff(hunkLines []changeset.DiffLine, oldIdx, newIdx int, oldRaw, newRaw string, pal highlight.Palette) (oldSpans, newSpans []changeset.Span) {
	return computeMarkdownTableWordDiffWithWidths(hunkLines, nil, oldIdx, newIdx, oldRaw, newRaw, pal)
}

func computeMarkdownTableWordDiffWithWidths(hunkLines []changeset.DiffLine, lineWidths [][]int, oldIdx, newIdx int, oldRaw, newRaw string, pal highlight.Palette) (oldSpans, newSpans []changeset.Span) {
	oldTrim := strings.TrimLeft(oldRaw, " \t")
	newTrim := strings.TrimLeft(newRaw, " \t")
	if isTableSeparator(oldTrim) || isTableSeparator(newTrim) {
		return nil, nil
	}
	if oldIdx < 0 || newIdx < 0 {
		for i, l := range hunkLines {
			if oldIdx < 0 && l.Kind != changeset.LineAdd && l.Text == oldRaw {
				oldIdx = i
			}
			if newIdx < 0 && l.Kind != changeset.LineDelete && l.Text == newRaw {
				newIdx = i
			}
		}
	}
	if lineWidths == nil {
		lineWidths = tableWidthsForLines(hunkLines)
	}
	var oldWidths, newWidths []int
	if oldIdx >= 0 && oldIdx < len(lineWidths) {
		oldWidths = lineWidths[oldIdx]
	}
	if newIdx >= 0 && newIdx < len(lineWidths) {
		newWidths = lineWidths[newIdx]
	}
	if len(oldWidths) == 0 || len(newWidths) == 0 {
		texts := make([]string, len(hunkLines))
		for i, l := range hunkLines {
			texts[i] = l.Text
		}
		if len(oldWidths) == 0 {
			oldWidths, _, _ = markdownTableColWidths(texts, oldIdx)
		}
		if len(newWidths) == 0 {
			newWidths, _, _ = markdownTableColWidths(texts, newIdx)
		}
	}
	oldIndent := oldRaw[:len(oldRaw)-len(oldTrim)]
	newIndent := newRaw[:len(newRaw)-len(newTrim)]
	_, _, _, oldCells := renderMarkdownTableRowCells(oldIndent, oldTrim, oldWidths, false, pal)
	_, _, _, newCells := renderMarkdownTableRowCells(newIndent, newTrim, newWidths, false, pal)

	nCols := max(len(oldCells), len(newCells))
	for ci := range nCols {
		switch {
		case ci < len(oldCells) && ci < len(newCells):
			os, ns := diff.ComputeWordDiff(oldCells[ci].text, newCells[ci].text)
			for _, sp := range os {
				oldSpans = append(oldSpans, changeset.Span{
					Start: oldCells[ci].start + sp.Start,
					End:   oldCells[ci].start + sp.End,
				})
			}
			for _, sp := range ns {
				newSpans = append(newSpans, changeset.Span{
					Start: newCells[ci].start + sp.Start,
					End:   newCells[ci].start + sp.End,
				})
			}
		case ci < len(oldCells):
			if len(oldCells[ci].text) > 0 {
				oldSpans = append(oldSpans, changeset.Span{
					Start: oldCells[ci].start,
					End:   oldCells[ci].start + len(oldCells[ci].text),
				})
			}
		case ci < len(newCells):
			if len(newCells[ci].text) > 0 {
				newSpans = append(newSpans, changeset.Span{
					Start: newCells[ci].start,
					End:   newCells[ci].start + len(newCells[ci].text),
				})
			}
		}
	}
	return oldSpans, newSpans
}

// pairMarkdownTableDiffIndices aligns deleted and added rows of a Markdown table
// change block using LCS on column-0 keys when row counts differ (e.g. inserting
// a new row between two modified rows), falling back to positional pairing in gaps.
func pairMarkdownTableDiffIndices(lines []changeset.DiffLine, delStart, delEnd, addStart, addEnd int) [][2]int {
	delCount := delEnd - delStart
	addCount := addEnd - addStart
	if delCount <= 0 || addCount <= 0 {
		return nil
	}
	extractKey := func(raw string) (string, bool) {
		if !isTableLine(raw) {
			return "", false
		}
		trimmed := strings.TrimLeft(raw, " \t")
		if isTableSeparator(trimmed) {
			return "", false
		}
		cells := splitTableCells(trimmed)
		if len(cells) < 2 {
			return "", false
		}
		k, _, _ := renderMarkdownInline(cells[0], palZero)
		k = strings.TrimSpace(k)
		return k, k != ""
	}
	if delCount != addCount && delCount*addCount <= 4096 {
		delKeys := make([]string, delCount)
		addKeys := make([]string, addCount)
		allKeyed := true
		for i := range delCount {
			k, ok := extractKey(lines[delStart+i].Text)
			if !ok {
				allKeyed = false
				break
			}
			delKeys[i] = k
		}
		if allKeyed {
			for j := range addCount {
				k, ok := extractKey(lines[addStart+j].Text)
				if !ok {
					allKeyed = false
					break
				}
				addKeys[j] = k
			}
		}
		if allKeyed {
			dp := make([][]int, delCount+1)
			for i := range dp {
				dp[i] = make([]int, addCount+1)
			}
			for i := delCount - 1; i >= 0; i-- {
				for j := addCount - 1; j >= 0; j-- {
					if delKeys[i] == addKeys[j] {
						dp[i][j] = 1 + dp[i+1][j+1]
					} else {
						dp[i][j] = max(dp[i+1][j], dp[i][j+1])
					}
				}
			}
			if dp[0][0] > 0 {
				var anchors [][2]int
				i, j := 0, 0
				for i < delCount && j < addCount {
					if delKeys[i] == addKeys[j] {
						anchors = append(anchors, [2]int{i, j})
						i++
						j++
					} else if dp[i+1][j] >= dp[i][j+1] {
						i++
					} else {
						j++
					}
				}
				anchors = append(anchors, [2]int{delCount, addCount})
				var pairs [][2]int
				prevD, prevA := 0, 0
				for _, anc := range anchors {
					gapPairs := min(anc[0]-prevD, anc[1]-prevA)
					for p := range gapPairs {
						pairs = append(pairs, [2]int{delStart + prevD + p, addStart + prevA + p})
					}
					if anc[0] < delCount && anc[1] < addCount {
						pairs = append(pairs, [2]int{delStart + anc[0], addStart + anc[1]})
					}
					prevD = anc[0] + 1
					prevA = anc[1] + 1
				}
				return pairs
			}
		}
	}
	n := min(delCount, addCount)
	pairs := make([][2]int, n)
	for p := range n {
		pairs[p] = [2]int{delStart + p, addStart + p}
	}
	return pairs
}

// renderMarkdownTableLineWithContext renders a table row aligned against its
// contiguous table block in texts (and bolds the header row directly above |---|).
func renderMarkdownTableLineWithContext(texts []string, idx int, pal highlight.Palette) (string, []highlight.Span, []lineLink) {
	widths, _, end := markdownTableColWidths(texts, idx)
	return renderMarkdownTableLineWithWidths(texts, idx, end, widths, pal)
}

func renderMarkdownTableLineWithWidths(texts []string, idx, blockEnd int, widths []int, pal highlight.Palette) (string, []highlight.Span, []lineLink) {
	text := texts[idx]
	indentEnd := 0
	for indentEnd < len(text) && (text[indentEnd] == ' ' || text[indentEnd] == '\t') {
		indentEnd++
	}
	indent := text[:indentEnd]
	trimmed := text[indentEnd:]

	if len(widths) == 0 {
		widths, _, blockEnd = markdownTableColWidths(texts, idx)
	}
	if isTableSeparator(trimmed) {
		out := renderMarkdownTableSep(indent, trimmed, widths, pal)
		return out, []highlight.Span{{Start: len(indent), End: len(out), FG: pal.Muted}}, nil
	}
	isHeader := idx+1 < blockEnd && idx+1 < len(texts) && isTableSeparator(strings.TrimLeft(texts[idx+1], " \t"))
	return renderMarkdownTableRow(indent, trimmed, widths, isHeader, pal)
}

func isTableSeparator(trimmed string) bool {
	hasDash := false
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '-':
			hasDash = true
		case '|', ':', ' ', '\t':
		default:
			return false
		}
	}
	return hasDash
}

func isMDInlineSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// findClosingSingleStar finds the matching single '*' for text[openIdx] == '*',
// skipping inline backtick spans and '**' bold delimiters so single '*' never
// steals half of a '**bold**' delimiter or code pointer '*ptr'.
func findClosingSingleStar(text string, openIdx int) int {
	n := len(text)
	for j := openIdx + 1; j < n; {
		ch := text[j]
		if ch == '`' {
			ticks := 1
			for j+ticks < n && text[j+ticks] == '`' {
				ticks++
			}
			if end := strings.Index(text[j+ticks:], text[j:j+ticks]); end >= 0 {
				j += ticks + end + ticks
				continue
			}
			j += ticks
			continue
		}
		if ch == '*' {
			if j+1 < n && text[j+1] == '*' {
				j += 2
				continue
			}
			if j > openIdx+1 && !isMDInlineSpace(text[j-1]) {
				return j
			}
		}
		j++
	}
	return -1
}

// findClosingSingleUnderscore finds the matching CommonMark '_' emphasis closer
// (requiring a non-identifier boundary after '_') while skipping '__' and backticks.
func findClosingSingleUnderscore(text string, openIdx int) int {
	n := len(text)
	for j := openIdx + 1; j < n; {
		ch := text[j]
		if ch == '`' {
			ticks := 1
			for j+ticks < n && text[j+ticks] == '`' {
				ticks++
			}
			if end := strings.Index(text[j+ticks:], text[j:j+ticks]); end >= 0 {
				j += ticks + end + ticks
				continue
			}
			j += ticks
			continue
		}
		if ch == '_' {
			if j+1 < n && text[j+1] == '_' {
				j += 2
				continue
			}
			if j > openIdx+1 && !isMDInlineSpace(text[j-1]) {
				rightOK := true
				if j+1 < n {
					nr, _ := utf8.DecodeRuneInString(text[j+1:])
					rightOK = !isIdentRune(nr)
				}
				if rightOK {
					return j
				}
			}
		}
		j++
	}
	return -1
}

// renderMarkdownInline strips **bold**, *italic*, _italic_, `code`, and [label](url) markers
// while emitting sorted non-overlapping highlight spans and clickable link byte offsets.
// Preserves exact '\n' count when given a multi-line joined paragraph.
func renderMarkdownInline(text string, pal highlight.Palette) (string, []highlight.Span, []lineLink) {
	if !strings.ContainsAny(text, "*_`[") {
		return text, nil, nil
	}
	var out strings.Builder
	out.Grow(len(text))
	var spans []highlight.Span
	var links []lineLink

	n := len(text)
	for i := 0; i < n; {
		ch := text[i]

		// Inline code: ``code`` or `code`
		if ch == '`' {
			ticks := 1
			for i+ticks < n && text[i+ticks] == '`' {
				ticks++
			}
			delim := text[i : i+ticks]
			end := strings.Index(text[i+ticks:], delim)
			if end >= 0 {
				content := text[i+ticks : i+ticks+end]
				if ticks > 1 && len(content) >= 2 && content[0] == ' ' && content[len(content)-1] == ' ' {
					content = content[1 : len(content)-1]
				}
				start := out.Len()
				out.WriteString(content)
				spans = append(spans, highlight.Span{Start: start, End: out.Len(), FG: pal.Type})
				i += ticks + end + ticks
				continue
			}
		}

		// Markdown link: [label](url) — also strips relative targets like [pkg](pkg/).
		if ch == '[' {
			closeBracket := strings.IndexByte(text[i+1:], ']')
			if closeBracket >= 0 {
				mid := i + 1 + closeBracket
				if mid+1 < n && text[mid+1] == '(' {
					closeParen := strings.IndexByte(text[mid+2:], ')')
					if closeParen >= 0 {
						rawTarget := text[mid+2 : mid+2+closeParen]
						if !strings.ContainsRune(rawTarget, '\n') {
							label := text[i+1 : mid]
							rawURL := trimURLTrailing(rawTarget)
							renderedLabel, labelSpans, _ := renderMarkdownInline(label, pal)
							start := out.Len()
							out.WriteString(renderedLabel)
							end := out.Len()
							if isSafeBrowserURL(rawURL) {
								links = append(links, lineLink{startByte: start, endByte: end, url: rawURL})
							}
							spans = append(spans, fillBaseSpans(start, end, labelSpans, start, pal.Accent, false, true)...)
							i = mid + 2 + closeParen + 1
							continue
						}
					}
				}
			}
		}

		// Bold: **text** or __text__ (recurses so nested `code` / [links] render cleanly).
		if (ch == '*' || ch == '_') && i+1 < n && text[i+1] == ch {
			if ch == '_' && i > 0 {
				if pr, _ := utf8.DecodeLastRuneInString(text[:i]); isIdentRune(pr) {
					out.WriteByte(ch)
					i++
					continue
				}
			}
			delim := text[i : i+2]
			end := strings.Index(text[i+2:], delim)
			if end > 0 && !isMDInlineSpace(text[i+2]) && !isMDInlineSpace(text[i+2+end-1]) {
				content := text[i+2 : i+2+end]
				rendered, innerSpans, innerLinks := renderMarkdownInline(content, pal)
				start := out.Len()
				out.WriteString(rendered)
				spans = append(spans, fillBaseSpans(start, out.Len(), innerSpans, start, pal.FG, true, false)...)
				for _, ln := range innerLinks {
					ln.startByte += start
					ln.endByte += start
					links = append(links, ln)
				}
				i += end + 4
				continue
			}
		}

		// Italic: *text* (only when not adjacent to spaces; skips ** and `code`).
		if ch == '*' && i+1 < n && !isMDInlineSpace(text[i+1]) && text[i+1] != '*' {
			if closeIdx := findClosingSingleStar(text, i); closeIdx > i+1 {
				content := text[i+1 : closeIdx]
				rendered, innerSpans, innerLinks := renderMarkdownInline(content, pal)
				start := out.Len()
				out.WriteString(rendered)
				sub := fillBaseSpans(start, out.Len(), innerSpans, start, pal.FG, false, false)
				for k := range sub {
					sub[k].Italic = true
				}
				spans = append(spans, sub...)
				for _, ln := range innerLinks {
					ln.startByte += start
					ln.endByte += start
					links = append(links, ln)
				}
				i = closeIdx + 1
				continue
			}
		}

		// Italic: _text_ (CommonMark word-boundary emphasis so snake_case_ids stay untouched).
		if ch == '_' && i+1 < n && !isMDInlineSpace(text[i+1]) && text[i+1] != '_' {
			leftOK := true
			if i > 0 {
				pr, _ := utf8.DecodeLastRuneInString(text[:i])
				leftOK = !isIdentRune(pr)
			}
			if leftOK {
				if closeIdx := findClosingSingleUnderscore(text, i); closeIdx > i+1 {
					content := text[i+1 : closeIdx]
					rendered, innerSpans, innerLinks := renderMarkdownInline(content, pal)
					start := out.Len()
					out.WriteString(rendered)
					sub := fillBaseSpans(start, out.Len(), innerSpans, start, pal.FG, false, false)
					for k := range sub {
						sub[k].Italic = true
					}
					spans = append(spans, sub...)
					for _, ln := range innerLinks {
						ln.startByte += start
						ln.endByte += start
						links = append(links, ln)
					}
					i = closeIdx + 1
					continue
				}
			}
		}

		out.WriteByte(ch)
		i++
	}
	return out.String(), spans, links
}

type renderedMDLine struct {
	text  string
	spans []highlight.Span
	links []lineLink
}

type renderedMDHunk struct {
	byIdx     []renderedMDLine
	oldByLine map[int]renderedMDLine
	newByLine map[int]renderedMDLine
}

func splitMDIndent(text string) (indent, trimmed string) {
	i := 0
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	return text[:i], text[i:]
}

func parseMDOrderedMarker(trimmed string) (marker, rest string, ok bool) {
	d := 0
	for d < len(trimmed) && d < 9 && trimmed[d] >= '0' && trimmed[d] <= '9' {
		d++
	}
	if d == 0 || d+1 >= len(trimmed) {
		return "", "", false
	}
	if (trimmed[d] == '.' || trimmed[d] == ')') && trimmed[d+1] == ' ' {
		return trimmed[:d+2], trimmed[d+2:], true
	}
	return "", "", false
}

func isMDListStart(trimmed string) bool {
	if (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && len(trimmed) > 1 && trimmed[1] == ' ' {
		return true
	}
	_, _, ok := parseMDOrderedMarker(trimmed)
	return ok
}

func isStandaloneMDBlock(trimmed string) bool {
	if trimmed == "" {
		return true
	}
	if isMarkdownHR(trimmed) || strings.HasPrefix(trimmed, "<!--") || strings.HasPrefix(trimmed, "◈ ") {
		return true
	}
	if trimmed[0] == '#' {
		lvl := 0
		for lvl < len(trimmed) && lvl < 6 && trimmed[lvl] == '#' {
			lvl++
		}
		if lvl > 0 && lvl < len(trimmed) && (trimmed[lvl] == ' ' || trimmed[lvl] == '\t') {
			return true
		}
	}
	low := strings.ToLower(trimmed)
	if (strings.HasPrefix(low, "<details") && strings.HasSuffix(low, ">")) ||
		low == "</details>" || strings.HasPrefix(low, "<summary") {
		return true
	}
	return false
}

func parseMDListOrParaStart(indent, trimmed string, pal highlight.Palette) (prefix string, prefixSpan highlight.Span, hasPrefixSpan bool, body string) {
	if strings.HasPrefix(trimmed, "- [ ] ") || strings.HasPrefix(trimmed, "* [ ] ") {
		p := indent + "☐ "
		return p, highlight.Span{Start: len(indent), End: len(p), FG: pal.Muted, Bold: true}, true, trimmed[6:]
	}
	if strings.HasPrefix(trimmed, "- [x] ") || strings.HasPrefix(trimmed, "- [X] ") ||
		strings.HasPrefix(trimmed, "* [x] ") || strings.HasPrefix(trimmed, "* [X] ") {
		p := indent + "☑ "
		return p, highlight.Span{Start: len(indent), End: len(p), FG: pal.String, Bold: true}, true, trimmed[6:]
	}
	if (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') && len(trimmed) > 1 && trimmed[1] == ' ' {
		bullet := "• "
		if len(indent) >= 2 {
			bullet = "◦ "
		}
		p := indent + bullet
		return p, highlight.Span{Start: len(indent), End: len(p), FG: pal.Accent, Bold: true}, true, trimmed[2:]
	}
	if marker, rest, ok := parseMDOrderedMarker(trimmed); ok {
		p := indent + marker
		return p, highlight.Span{Start: len(indent), End: len(p), FG: pal.Accent, Bold: true}, true, rest
	}
	return indent, highlight.Span{}, false, trimmed
}

func renderJoinedMDParagraph(prefixes []string, prefixSpan0 highlight.Span, hasPrefix0 bool, bodies []string, pal highlight.Palette) []renderedMDLine {
	k := len(bodies)
	out := make([]renderedMDLine, k)
	if k == 1 {
		rendered, sp, lk := renderMarkdownInline(bodies[0], pal)
		p := prefixes[0]
		shift := len(p)
		spans := make([]highlight.Span, 0, len(sp)+1)
		if hasPrefix0 {
			spans = append(spans, prefixSpan0)
		}
		for _, s := range sp {
			s.Start += shift
			s.End += shift
			spans = append(spans, s)
		}
		for idx := range lk {
			lk[idx].startByte += shift
			lk[idx].endByte += shift
		}
		out[0] = renderedMDLine{text: p + rendered, spans: spans, links: lk}
		return out
	}

	joined := strings.Join(bodies, "\n")
	renderedJoined, spansJoined, linksJoined := renderMarkdownInline(joined, pal)
	parts := strings.Split(renderedJoined, "\n")
	byteOff := 0
	for m := 0; m < k; m++ {
		part := ""
		if m < len(parts) {
			part = parts[m]
		}
		partStart := byteOff
		partEnd := partStart + len(part)
		byteOff = partEnd + 1 // skip '\n'

		p := prefixes[m]
		shift := len(p)
		var lineSpans []highlight.Span
		if m == 0 && hasPrefix0 {
			lineSpans = append(lineSpans, prefixSpan0)
		}
		for _, sp := range spansJoined {
			if sp.End <= partStart || sp.Start >= partEnd {
				continue
			}
			s := max(sp.Start, partStart) - partStart + shift
			e := min(sp.End, partEnd) - partStart + shift
			if e > s {
				cp := sp
				cp.Start = s
				cp.End = e
				lineSpans = append(lineSpans, cp)
			}
		}
		var lineLinks []lineLink
		for _, ln := range linksJoined {
			if ln.endByte <= partStart || ln.startByte >= partEnd {
				continue
			}
			s := max(ln.startByte, partStart) - partStart + shift
			e := min(ln.endByte, partEnd) - partStart + shift
			if e > s {
				lineLinks = append(lineLinks, lineLink{startByte: s, endByte: e, url: ln.url})
			}
		}
		out[m] = renderedMDLine{
			text:  p + part,
			spans: lineSpans,
			links: lineLinks,
		}
	}
	return out
}

func mdFenceRunPrefix(trimmed string) (marker string, ok bool) {
	if len(trimmed) < 3 {
		return "", false
	}
	fc := trimmed[0]
	if (fc != '`' && fc != '~') || trimmed[1] != fc || trimmed[2] != fc {
		return "", false
	}
	j := 3
	for j < len(trimmed) && trimmed[j] == fc {
		j++
	}
	if fc == '`' && strings.IndexByte(trimmed[j:], '`') >= 0 {
		return "", false
	}
	return trimmed[:j], true
}

func isMDFenceCloser(trimmed, fenceMarker string) bool {
	if len(fenceMarker) < 3 || len(trimmed) < len(fenceMarker) || trimmed[0] != fenceMarker[0] {
		return false
	}
	j := 0
	for j < len(trimmed) && trimmed[j] == fenceMarker[0] {
		j++
	}
	if j < len(fenceMarker) {
		return false
	}
	return strings.TrimSpace(trimmed[j:]) == ""
}

func initialFenceState(texts []string) (inFence bool, fenceMarker string) {
	firstFenceMarker, firstFenceLang, fenceCount := "", "", 0
	for _, raw := range texts {
		_, trimmed := splitMDIndent(raw)
		if m, ok := mdFenceRunPrefix(trimmed); ok {
			if firstFenceMarker == "" {
				firstFenceMarker = m
				firstFenceLang = strings.TrimSpace(trimmed[len(m):])
			}
			if m[0] == firstFenceMarker[0] && len(m) >= len(firstFenceMarker) {
				fenceCount++
			}
		}
	}
	if firstFenceMarker != "" && firstFenceLang == "" && fenceCount%2 == 1 {
		return true, firstFenceMarker
	}
	return false, ""
}

// tableWidthsForLines computes unified column widths for each contiguous Markdown
// table block in lines (spanning Context, Deleted, and Added rows together so deleted
// table rows align their vertical column borders with surviving/added rows).
func tableWidthsForLines(lines []changeset.DiffLine) [][]int {
	if len(lines) == 0 {
		return nil
	}
	texts := make([]string, len(lines))
	for i, ln := range lines {
		texts[i] = ln.Text
	}
	out := make([][]int, len(texts))
	inFence, fenceMarker := initialFenceState(texts)
	for i := 0; i < len(texts); {
		raw := texts[i]
		_, trimmed := splitMDIndent(raw)
		if inFence {
			if isMDFenceCloser(trimmed, fenceMarker) {
				inFence = false
				fenceMarker = ""
			}
			i++
			continue
		}
		if m, ok := mdFenceRunPrefix(trimmed); ok {
			fenceMarker = m
			inFence = true
			i++
			continue
		}
		if isTableLine(raw) {
			end := i + 1
			for end < len(texts) && isTableLine(texts[end]) {
				end++
			}
			w := computeTableBlockWidths(texts[i:end])
			for k := i; k < end; k++ {
				out[k] = w
			}
			i = end
			continue
		}
		i++
	}
	return out
}

func renderMarkdownStream(texts []string, pal highlight.Palette, hl *highlight.Highlighter) []renderedMDLine {
	return renderMarkdownStreamWithWidths(texts, nil, pal, hl)
}

func renderMarkdownStreamWithWidths(texts []string, tableWidths [][]int, pal highlight.Palette, hl *highlight.Highlighter) []renderedMDLine {
	res := make([]renderedMDLine, len(texts))
	inFence, fenceMarker := initialFenceState(texts)
	fenceFile := ""
	var fenceLexState highlight.LexState
	fenceWidth := 0

	for i := 0; i < len(texts); {
		raw := texts[i]
		indent, trimmed := splitMDIndent(raw)

		if inFence {
			if isMDFenceCloser(trimmed, fenceMarker) {
				if fenceWidth > 0 {
					rule := indent + strings.Repeat("─", fenceWidth)
					res[i] = renderedMDLine{text: rule, spans: []highlight.Span{{Start: len(indent), End: len(rule), FG: pal.Muted}}}
				} else {
					t, sp, _ := renderMarkdownLine(raw, pal)
					res[i] = renderedMDLine{text: t, spans: sp}
				}
				inFence = false
				fenceMarker = ""
				fenceFile = ""
				fenceLexState = highlight.StateNormal
				fenceWidth = 0
				i++
				continue
			}
			var syn []highlight.Span
			if hl != nil && fenceFile != "" {
				syn, fenceLexState = hl.LineState(fenceFile, raw, fenceLexState)
			} else if len(raw) > 0 {
				syn = []highlight.Span{{Start: 0, End: len(raw), FG: pal.Type}}
			}
			res[i] = renderedMDLine{text: raw, spans: syn}
			i++
			continue
		}

		if trimmed == "" {
			res[i] = renderedMDLine{text: raw}
			i++
			continue
		}
		if m, ok := mdFenceRunPrefix(trimmed); ok {
			fenceMarker = m
			fenceFile = highlight.ResolveFenceLangFile(trimmed[len(m):])
			fenceLexState = highlight.StateNormal
			t, sp, _ := renderMarkdownLine(raw, pal)
			fenceWidth = textDisplayWidth(strings.TrimPrefix(t, indent))
			res[i] = renderedMDLine{text: t, spans: sp}
			inFence = true
			i++
			continue
		}
		if isTableLine(raw) {
			end := i + 1
			for end < len(texts) && isTableLine(texts[end]) {
				end++
			}
			var fallbackW []int
			for k := i; k < end; k++ {
				var w []int
				if k < len(tableWidths) && len(tableWidths[k]) > 0 {
					w = tableWidths[k]
				} else {
					if len(fallbackW) == 0 {
						fallbackW = computeTableBlockWidths(texts[i:end])
					}
					w = fallbackW
				}
				t, sp, lk := renderMarkdownTableLineWithWidths(texts, k, end, w, pal)
				res[k] = renderedMDLine{text: t, spans: sp, links: lk}
			}
			i = end
			continue
		}
		if isStandaloneMDBlock(trimmed) {
			if strings.HasPrefix(trimmed, "<!--") || strings.HasPrefix(trimmed, "◈ ") {
				res[i] = renderedMDLine{
					text:  raw,
					spans: []highlight.Span{{Start: len(indent), End: len(raw), FG: pal.Muted, Italic: true}},
				}
			} else {
				t, sp, lk := renderMarkdownLine(raw, pal)
				res[i] = renderedMDLine{text: t, spans: sp, links: lk}
			}
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "> ") || trimmed == ">" {
			t, sp, lk := renderMarkdownLine(raw, pal)
			res[i] = renderedMDLine{text: t, spans: sp, links: lk}
			i++
			continue
		}

		p0, pSpan0, hasP0, b0 := parseMDListOrParaStart(indent, trimmed, pal)
		prefixes := []string{p0}
		bodies := []string{b0}
		j := i + 1
		for j < len(texts) {
			indJ, trimJ := splitMDIndent(texts[j])
			if trimJ == "" ||
				strings.HasPrefix(trimJ, "```") || strings.HasPrefix(trimJ, "~~~") ||
				isTableLine(texts[j]) ||
				isStandaloneMDBlock(trimJ) ||
				strings.HasPrefix(trimJ, "> ") || trimJ == ">" ||
				isMDListStart(trimJ) {
				break
			}
			prefixes = append(prefixes, indJ)
			bodies = append(bodies, trimJ)
			j++
		}
		paraOut := renderJoinedMDParagraph(prefixes, pSpan0, hasP0, bodies, pal)
		copy(res[i:j], paraOut)
		i = j
	}
	return res
}

func buildRenderedMDHunk(hk changeset.Hunk, pal highlight.Palette, hl *highlight.Highlighter) *renderedMDHunk {
	return buildRenderedMDHunkWithWidths(hk, tableWidthsForLines(hk.Lines), pal, hl)
}

func buildRenderedMDHunkWithWidths(hk changeset.Hunk, lineWidths [][]int, pal highlight.Palette, hl *highlight.Highlighter) *renderedMDHunk {
	if lineWidths == nil && len(hk.Lines) > 0 {
		lineWidths = tableWidthsForLines(hk.Lines)
	}
	var oldTexts []string
	var oldIdxs []int
	var oldWidths [][]int
	var newTexts []string
	var newIdxs []int
	var newWidths [][]int
	for idx, ln := range hk.Lines {
		var w []int
		if idx < len(lineWidths) {
			w = lineWidths[idx]
		}
		if ln.Kind != changeset.LineAdd {
			oldTexts = append(oldTexts, ln.Text)
			oldIdxs = append(oldIdxs, idx)
			oldWidths = append(oldWidths, w)
		}
		if ln.Kind != changeset.LineDelete {
			newTexts = append(newTexts, ln.Text)
			newIdxs = append(newIdxs, idx)
			newWidths = append(newWidths, w)
		}
	}
	oldOut := renderMarkdownStreamWithWidths(oldTexts, oldWidths, pal, hl)
	newOut := renderMarkdownStreamWithWidths(newTexts, newWidths, pal, hl)

	rh := &renderedMDHunk{
		byIdx:     make([]renderedMDLine, len(hk.Lines)),
		oldByLine: make(map[int]renderedMDLine, len(oldOut)),
		newByLine: make(map[int]renderedMDLine, len(newOut)),
	}
	for k, idx := range oldIdxs {
		ln := hk.Lines[idx]
		if ln.OldNum > 0 {
			rh.oldByLine[ln.OldNum] = oldOut[k]
		}
		if ln.Kind == changeset.LineDelete {
			rh.byIdx[idx] = oldOut[k]
		}
	}
	for k, idx := range newIdxs {
		ln := hk.Lines[idx]
		if ln.NewNum > 0 {
			rh.newByLine[ln.NewNum] = newOut[k]
		}
		rh.byIdx[idx] = newOut[k]
	}
	return rh
}

// fillBaseSpans merges inner spans (shifted by shift) with a base style over gaps
// so emitted spans stay sorted and non-overlapping (preventing base spans from
// hiding nested inline `code` or link colors in composeStyleRun).
func fillBaseSpans(from, to int, inner []highlight.Span, shift int, baseFG tcell.Color, baseBold, baseUnderline bool) []highlight.Span {
	if to <= from {
		return nil
	}
	out := make([]highlight.Span, 0, len(inner)*2+1)
	cur := from
	for _, sp := range inner {
		s := sp.Start + shift
		e := sp.End + shift
		if e <= cur || s >= to {
			continue
		}
		if s < cur {
			s = cur
		}
		if e > to {
			e = to
		}
		if s > cur {
			out = append(out, highlight.Span{Start: cur, End: s, FG: baseFG, Bold: baseBold, Underline: baseUnderline})
		}
		sp.Start = s
		sp.End = e
		if baseBold {
			sp.Bold = true
		}
		if baseUnderline {
			sp.Underline = true
		}
		out = append(out, sp)
		cur = e
	}
	if cur < to {
		out = append(out, highlight.Span{Start: cur, End: to, FG: baseFG, Bold: baseBold, Underline: baseUnderline})
	}
	return out
}
