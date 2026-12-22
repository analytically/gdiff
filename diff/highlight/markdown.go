package highlight

import (
	"regexp"
	"strings"

	"github.com/gdamore/tcell/v2"
)

func isMarkdownExt(ext string) bool {
	return ext == ".md" || ext == ".mdx" || ext == ".markdown"
}

var (
	mdHeadingRe = regexp.MustCompile(`^(\s*)(#{1,6})(\s+.*)$`)
	mdFenceRe   = regexp.MustCompile("^(\\s*)(```+|~~~+)\\s*([A-Za-z0-9_+-]*)(.*)$")
	mdAlertRe   = regexp.MustCompile(`^(\s*>\s*)(\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\])(.*)$`)
	mdListRe    = regexp.MustCompile(`^(\s*)([-*+]|\d+\.)(\s+)(\[[ xX]\]\s+)?(.*)$`)
	mdHRRe      = regexp.MustCompile(`^\s*([-*_])\s*([-*_]\s*){2,}$`)
)

func highlightMarkdownLine(text string, pal Palette) []Span {
	if text == "" {
		return nil
	}

	// Horizontal rule
	if mdHRRe.MatchString(text) {
		return []Span{{Start: 0, End: len(text), FG: pal.Muted}}
	}

	// Fenced code block delimiter (e.g. ```go, ```mermaid, ```)
	if m := mdFenceRe.FindStringSubmatchIndex(text); m != nil {
		spans := []Span{{Start: m[4], End: m[5], FG: pal.Muted}}
		if m[7] > m[6] {
			fg := pal.Type
			if strings.EqualFold(text[m[6]:m[7]], "mermaid") {
				fg = pal.Keyword
			}
			spans = append(spans, Span{Start: m[6], End: m[7], FG: fg, Bold: true})
		}
		if m[9] > m[8] {
			spans = append(spans, Span{Start: m[8], End: m[9], FG: pal.Muted})
		}
		return spans
	}

	// ATX headings (# .. ######)
	if m := mdHeadingRe.FindStringSubmatchIndex(text); m != nil {
		hashes := m[5] - m[4]
		var fg tcell.Color
		switch hashes {
		case 1:
			fg = pal.Keyword
		case 2:
			fg = pal.Accent
		case 3:
			fg = pal.Type
		default:
			fg = pal.Func
		}
		return []Span{
			{Start: m[4], End: m[5], FG: fg, Bold: true},
			{Start: m[6], End: m[7], FG: fg, Bold: true},
		}
	}

	// GitHub-style alert callouts (> [!NOTE], > [!WARNING], ...)
	if m := mdAlertRe.FindStringSubmatchIndex(text); m != nil {
		kind := text[m[6]:m[7]]
		badgeFG := pal.Accent
		switch kind {
		case "TIP":
			badgeFG = pal.String
		case "IMPORTANT":
			badgeFG = pal.Keyword
		case "WARNING":
			badgeFG = pal.Warning
		case "CAUTION":
			badgeFG = pal.Error
		}
		spans := []Span{
			{Start: m[2], End: m[3], FG: pal.Muted},
			{Start: m[4], End: m[5], FG: badgeFG, Bold: true},
		}
		if m[9] > m[8] {
			spans = append(spans, highlightMarkdownInline(text, m[8], m[9], pal, pal.FG, true)...)
		}
		return spans
	}

	// Blockquote
	if trim := strings.TrimLeft(text, " \t"); strings.HasPrefix(trim, ">") {
		idx := strings.IndexByte(text, '>')
		spans := []Span{{Start: idx, End: idx + 1, FG: pal.Accent, Bold: true}}
		spans = append(spans, highlightMarkdownInline(text, idx+1, len(text), pal, pal.Muted, true)...)
		return spans
	}

	// List item (with optional task checkbox)
	if m := mdListRe.FindStringSubmatchIndex(text); m != nil {
		spans := []Span{{Start: m[4], End: m[5], FG: pal.Warning, Bold: true}}
		if m[9] > m[8] {
			box := text[m[8]:m[9]]
			bfg := pal.Muted
			if strings.ContainsAny(box, "xX") {
				bfg = pal.String
			}
			spans = append(spans, Span{Start: m[8], End: m[9], FG: bfg, Bold: true})
		}
		spans = append(spans, highlightMarkdownInline(text, m[10], m[11], pal, pal.FG, false)...)
		return spans
	}

	// Table rows (lines starting/containing pipe delimiters)
	if strings.HasPrefix(strings.TrimSpace(text), "|") {
		var spans []Span
		segStart := 0
		for i := 0; i < len(text); i++ {
			if text[i] == '|' {
				if i > segStart {
					spans = append(spans, highlightMarkdownInline(text, segStart, i, pal, pal.FG, false)...)
				}
				spans = append(spans, Span{Start: i, End: i + 1, FG: pal.Muted})
				segStart = i + 1
			}
		}
		if segStart < len(text) {
			spans = append(spans, highlightMarkdownInline(text, segStart, len(text), pal, pal.FG, false)...)
		}
		return spans
	}

	return highlightMarkdownInline(text, 0, len(text), pal, pal.FG, false)
}

func highlightMarkdownInline(text string, start, end int, pal Palette, baseFG tcell.Color, baseItalic bool) []Span {
	if start >= end {
		return nil
	}
	emitBase := baseItalic || baseFG != pal.FG
	var spans []Span
	plainStart := start
	flushPlain := func(to int) {
		if emitBase && to > plainStart {
			spans = append(spans, Span{Start: plainStart, End: to, FG: baseFG, Italic: baseItalic})
		}
	}

	for i := start; i < end; {
		b := text[i]
		// Inline code: `...` or ``...`` (exact matching backtick run length)
		if b == '`' {
			ticks := 1
			for i+ticks < end && text[i+ticks] == '`' {
				ticks++
			}
			closePos := -1
			for j := i + ticks; j+ticks <= end; {
				if text[j] != '`' {
					j++
					continue
				}
				run := 1
				for j+run < end && text[j+run] == '`' {
					run++
				}
				if run == ticks {
					closePos = j
					break
				}
				j += run
			}
			if closePos >= 0 {
				flushPlain(i)
				tokEnd := closePos + ticks
				spans = append(spans, Span{Start: i, End: tokEnd, FG: pal.Number})
				i = tokEnd
				plainStart = i
				continue
			}
			i += ticks
			continue
		}
		// Bold: **...** or __...__
		if (b == '*' || b == '_') && i+1 < end && text[i+1] == b {
			closeRel := -1
			for j := i + 2; j+1 < end; j++ {
				if text[j] == b && text[j+1] == b && j > i+2 {
					closeRel = j
					break
				}
			}
			if closeRel >= 0 {
				flushPlain(i)
				tokEnd := closeRel + 2
				spans = append(spans, Span{Start: i, End: tokEnd, FG: pal.Number, Bold: true})
				i = tokEnd
				plainStart = i
				continue
			}
		}
		// Italic: *...*
		if b == '*' {
			if rel := strings.IndexByte(text[i+1:end], '*'); rel > 0 {
				flushPlain(i)
				tokEnd := i + 1 + rel + 1
				spans = append(spans, Span{Start: i, End: tokEnd, FG: pal.FG, Italic: true})
				i = tokEnd
				plainStart = i
				continue
			}
		}
		// Link: [label](url)
		if b == '[' {
			closeB := strings.IndexByte(text[i+1:end], ']')
			if closeB > 0 {
				mid := i + 1 + closeB
				if mid+1 < end && text[mid+1] == '(' {
					closeP := strings.IndexByte(text[mid+2:end], ')')
					if closeP > 0 {
						flushPlain(i)
						tokEnd := mid + 2 + closeP + 1
						spans = append(spans,
							Span{Start: i + 1, End: mid, FG: pal.Accent, Underline: true},
							Span{Start: mid + 2, End: tokEnd - 1, FG: pal.Muted},
						)
						i = tokEnd
						plainStart = i
						continue
					}
				}
			}
		}
		i++
	}
	flushPlain(end)
	return spans
}
