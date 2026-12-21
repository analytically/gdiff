// Package stml parses and renders experimental STML markup inside review notes.
package stml

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/theme"
	"github.com/rivo/uniseg"
)

const (
	// DefaultWidth is the reference note render width.
	DefaultWidth  = 56
	maxInputBytes = 64 * 1024
)

// RenderResult is the output of rendering STML markup.
type RenderResult struct {
	Width int      `json:"width"`
	Lines []string `json:"lines"`
	Notes []string `json:"notes"`
}

// Node represents a parsed STML text or element node.
type Node struct {
	Tag      string
	Attrs    map[string]string
	Text     string
	Children []*Node
}

var (
	ansiRe    = regexp.MustCompile(`\x1b(?:\][^\x07\x1b]*(?:\x07|\x1b\\)|\[[0-?]*[ -/]*[@-~]|[@-_])`)
	voidTags  = map[string]bool{"hr": true, "br": true, "gauge": true}
	rawTags   = map[string]bool{"code": true, "pre": true}
	knownTags = map[string]bool{
		"box": true, "row": true, "col": true, "p": true, "h": true, "h1": true, "h2": true, "h3": true,
		"hr": true, "br": true, "b": true, "strong": true, "i": true, "em": true, "u": true, "dim": true,
		"span": true, "badge": true, "gauge": true, "list": true, "ul": true, "ol": true, "li": true,
		"code": true, "pre": true, "kv": true, "callout": true, "note": true, "warn": true, "error": true,
	}
)

// Sanitize strips terminal escape sequences and unsafe C0/C1 control characters,
// expanding horizontal tabs to 4 spaces so <pre>/<code> indentation is preserved.
func Sanitize(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range s {
		if r == '\t' {
			b.WriteString("    ")
			continue
		}
		if r == '\n' || (!unicode.IsControl(r) && utf8.ValidRune(r) && r != utf8.RuneError) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isASCIITagStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// indexTagClose scans s for a closing '>' outside single- or double-quoted attributes.
func indexTagClose(s string) int {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '>' {
			return i
		}
	}
	return -1
}

func sanitizeAttr(s string) string {
	return strings.ReplaceAll(Sanitize(s), "\n", " ")
}

func indexASCIIFold(haystack, needleLower string) int {
	n := len(needleLower)
	if n == 0 || len(haystack) < n {
		return -1
	}
	for i := 0; i <= len(haystack)-n; i++ {
		match := true
		for j := range n {
			c := haystack[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != needleLower[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// Parse parses STML markup into a tolerant AST and collects diagnostic notes.
func Parse(input string) ([]*Node, []string) {
	var notes []string
	if len(input) > maxInputBytes {
		cut := maxInputBytes
		for cut > 0 && !utf8.RuneStart(input[cut]) {
			cut--
		}
		input = input[:cut]
		notes = append(notes, fmt.Sprintf("input truncated at %d byte(s)", cut))
	}

	root := &Node{Tag: "root"}
	stack := []*Node{root}
	top := func() *Node { return stack[len(stack)-1] }

	i := 0
	for i < len(input) {
		lt := strings.IndexByte(input[i:], '<')
		if lt < 0 {
			appendText(top(), input[i:])
			break
		}
		if lt > 0 {
			appendText(top(), input[i:i+lt])
		}
		i += lt

		// Closing tag?
		if i+1 < len(input) && input[i+1] == '/' {
			gt := strings.IndexByte(input[i:], '>')
			if gt < 0 {
				appendText(top(), input[i:])
				break
			}
			tag := strings.ToLower(strings.TrimSpace(input[i+2 : i+gt]))
			found := -1
			for k := len(stack) - 1; k >= 1; k-- {
				if stack[k].Tag == tag {
					found = k
					break
				}
			}
			if found >= 0 {
				stack = stack[:found]
			}
			i += gt + 1
			continue
		}

		// Opening tag must begin with an ASCII letter so "a < b" and "<±5ms" stay text.
		if i+1 >= len(input) || !isASCIITagStart(input[i+1]) {
			appendText(top(), "<")
			i++
			continue
		}

		gt := indexTagClose(input[i:])
		if gt < 0 {
			appendText(top(), input[i:])
			break
		}
		rawTag := input[i+1 : i+gt]
		i += gt + 1
		selfClose := strings.HasSuffix(strings.TrimSpace(rawTag), "/")
		if selfClose {
			rawTag = strings.TrimSuffix(strings.TrimSpace(rawTag), "/")
		}
		tag, attrs := parseTagAndAttrs(rawTag)
		if !knownTags[tag] {
			notes = append(notes, fmt.Sprintf("unknown tag <%s> rendered as text", tag))
		}
		el := &Node{Tag: tag, Attrs: attrs}
		top().Children = append(top().Children, el)

		if selfClose || voidTags[tag] {
			continue
		}
		if rawTags[tag] {
			closeTok := "</" + tag + ">"
			if idx := indexASCIIFold(input[i:], closeTok); idx >= 0 {
				appendText(el, input[i:i+idx])
				i += idx + len(closeTok)
			} else {
				appendText(el, input[i:])
				i = len(input)
			}
			continue
		}
		stack = append(stack, el)
	}
	return root.Children, notes
}

func appendText(parent *Node, raw string) {
	if raw == "" {
		return
	}
	txt := Sanitize(html.UnescapeString(raw))
	if txt == "" {
		return
	}
	if n := len(parent.Children); n > 0 && parent.Children[n-1].Tag == "" {
		parent.Children[n-1].Text += txt
		return
	}
	parent.Children = append(parent.Children, &Node{Text: txt})
}

func parseTagAndAttrs(raw string) (string, map[string]string) {
	raw = strings.TrimSpace(raw)
	attrs := make(map[string]string)
	sp := strings.IndexAny(raw, " \t\n\r")
	if sp < 0 {
		return sanitizeAttr(strings.ToLower(raw)), attrs
	}
	tag := sanitizeAttr(strings.ToLower(raw[:sp]))
	rest := raw[sp:]
	for len(rest) > 0 {
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		if rest == "" {
			break
		}
		eq := strings.IndexAny(rest, "= \t\n\r")
		if eq < 0 {
			attrs[sanitizeAttr(strings.ToLower(rest))] = "true"
			break
		}
		key := sanitizeAttr(strings.ToLower(rest[:eq]))
		rest = rest[eq:]
		if !strings.HasPrefix(rest, "=") {
			attrs[key] = "true"
			continue
		}
		rest = strings.TrimLeftFunc(rest[1:], unicode.IsSpace)
		if rest == "" {
			attrs[key] = ""
			break
		}
		if rest[0] == '"' || rest[0] == '\'' {
			q := rest[0]
			end := strings.IndexByte(rest[1:], q)
			if end < 0 {
				attrs[key] = sanitizeAttr(html.UnescapeString(rest[1:]))
				break
			}
			attrs[key] = sanitizeAttr(html.UnescapeString(rest[1 : 1+end]))
			rest = rest[end+2:]
		} else {
			sp2 := strings.IndexAny(rest, " \t\n\r")
			if sp2 < 0 {
				attrs[key] = sanitizeAttr(html.UnescapeString(rest))
				break
			}
			attrs[key] = sanitizeAttr(html.UnescapeString(rest[:sp2]))
			rest = rest[sp2:]
		}
	}
	return tag, attrs
}

// Render parses and lays out STML markup into terminal lines.
func Render(input string, width int, color bool, themeID string) RenderResult {
	if width <= 0 {
		width = DefaultWidth
	}
	th := theme.Resolve(themeID)
	nodes, notes := Parse(input)
	r := &renderer{width: width, color: color, theme: th, notes: notes}
	lines := r.renderBlocks(nodes, width)
	return RenderResult{Width: width, Lines: lines, Notes: r.notes}
}

type renderer struct {
	width int
	color bool
	theme theme.Theme
	notes []string
}

func (r *renderer) paint(text, code string) string {
	if !r.color || code == "" {
		return text
	}
	return code + text + "\x1b[0m"
}

func (r *renderer) renderBlocks(nodes []*Node, w int) []string {
	var out []string
	var inlineBuf strings.Builder
	flushInline := func() {
		s := strings.TrimSpace(inlineBuf.String())
		inlineBuf.Reset()
		if s == "" {
			return
		}
		out = append(out, wrapText(s, w)...)
	}

	for _, n := range nodes {
		if n.Tag == "" {
			inlineBuf.WriteString(n.Text)
			continue
		}
		switch n.Tag {
		case "b", "strong":
			inner := r.renderInline(n.Children)
			inlineBuf.WriteString(r.paint(inner, "\x1b[1m"))
		case "i", "em":
			inner := r.renderInline(n.Children)
			inlineBuf.WriteString(r.paint(inner, "\x1b[3m"))
		case "u":
			inner := r.renderInline(n.Children)
			inlineBuf.WriteString(r.paint(inner, "\x1b[4m"))
		case "dim":
			inner := r.renderInline(n.Children)
			inlineBuf.WriteString(r.paint(inner, theme.TrueColorFG(r.theme.Muted)))
		case "span":
			inlineBuf.WriteString(r.renderInline(n.Children))
		case "br":
			flushInline()
			out = append(out, "")
		case "badge":
			flushInline()
			label := strings.ToUpper(strings.TrimSpace(r.renderInline(n.Children)))
			if label == "" {
				label = strings.ToUpper(n.Attrs["label"])
			}
			badge := "[" + label + "]"
			tone := n.Attrs["tone"]
			fg := r.theme.Accent
			switch tone {
			case "ok", "success", "good":
				fg = r.theme.AddFG
			case "warn", "warning":
				fg = r.theme.WarnFG
			case "err", "error", "danger":
				fg = r.theme.ErrFG
			}
			out = append(out, r.paint(badge, "\x1b[1m"+theme.TrueColorFG(fg)))
		case "gauge":
			flushInline()
			out = append(out, r.renderGauge(n, w))
		case "hr":
			flushInline()
			out = append(out, r.paint(strings.Repeat("─", w), theme.TrueColorFG(r.theme.Border)))
		case "h", "h1", "h2", "h3":
			flushInline()
			txt := strings.TrimSpace(r.renderInline(n.Children))
			for _, ln := range wrapText(txt, w) {
				out = append(out, r.paint(ln, "\x1b[1m"+theme.TrueColorFG(r.theme.Accent)))
			}
		case "p":
			flushInline()
			txt := strings.TrimSpace(r.renderInline(n.Children))
			out = append(out, wrapText(txt, w)...)
		case "code", "pre":
			flushInline()
			txt := strings.Trim(r.renderInline(n.Children), "\n")
			for _, ln := range strings.Split(txt, "\n") {
				out = append(out, r.paint("  "+ln, theme.TrueColorFG(r.theme.HunkFG)))
			}
		case "kv":
			flushInline()
			k := n.Attrs["key"]
			v := strings.TrimSpace(r.renderInline(n.Children))
			line := fmt.Sprintf("%s: %s", r.paint(k, theme.TrueColorFG(r.theme.Muted)), v)
			out = append(out, line)
		case "list", "ul", "ol":
			flushInline()
			idx := 1
			for _, ch := range n.Children {
				if ch.Tag != "li" {
					continue
				}
				bullet := "• "
				if n.Tag == "ol" {
					bullet = fmt.Sprintf("%d. ", idx)
					idx++
				}
				txt := strings.TrimSpace(r.renderInline(ch.Children))
				bulletW := uniseg.StringWidth(bullet)
				wrapped := wrapText(txt, maxInt(4, w-bulletW))
				for li, ln := range wrapped {
					if li == 0 {
						out = append(out, bullet+ln)
					} else {
						out = append(out, strings.Repeat(" ", bulletW)+ln)
					}
				}
			}
		case "box", "callout", "note", "warn", "error":
			flushInline()
			innerW := w - 4
			if innerW < 8 {
				r.notes = append(r.notes, fmt.Sprintf("narrow width (%d) flattened <%s>", w, n.Tag))
				out = append(out, r.renderBlocks(n.Children, w)...)
				continue
			}
			body := r.renderBlocks(n.Children, innerW)
			title := n.Attrs["title"]
			bColor := theme.TrueColorFG(r.theme.Border)
			switch n.Tag {
			case "warn":
				bColor = theme.TrueColorFG(r.theme.WarnFG)
			case "error":
				bColor = theme.TrueColorFG(r.theme.ErrFG)
			case "note", "callout":
				bColor = theme.TrueColorFG(r.theme.InfoFG)
			}
			top := "┌" + strings.Repeat("─", innerW+2) + "┐"
			if title != "" {
				t := " " + title + " "
				tw := uniseg.StringWidth(t)
				rem := innerW + 2 - tw - 1
				if rem < 0 {
					rem = 0
				}
				top = "┌─" + t + strings.Repeat("─", rem) + "┐"
			}
			out = append(out, r.paint(top, bColor))
			for _, ln := range body {
				pad := innerW - visualWidth(ln)
				if pad < 0 {
					pad = 0
				}
				out = append(out, r.paint("│", bColor)+" "+ln+strings.Repeat(" ", pad)+" "+r.paint("│", bColor))
			}
			out = append(out, r.paint("└"+strings.Repeat("─", innerW+2)+"┘", bColor))
		case "row":
			flushInline()
			cols := make([]*Node, 0, len(n.Children))
			for _, ch := range n.Children {
				if ch.Tag != "" {
					cols = append(cols, ch)
				}
			}
			if len(cols) == 0 {
				continue
			}
			gap := 2
			colW := (w - gap*(len(cols)-1)) / len(cols)
			if colW < 8 {
				r.notes = append(r.notes, fmt.Sprintf("row stacked vertically at width %d", w))
				for _, c := range cols {
					out = append(out, r.renderBlocks([]*Node{c}, w)...)
				}
				continue
			}
			rendered := make([][]string, len(cols))
			maxH := 0
			for ci, c := range cols {
				rendered[ci] = r.renderBlocks([]*Node{c}, colW)
				if len(rendered[ci]) > maxH {
					maxH = len(rendered[ci])
				}
			}
			for row := 0; row < maxH; row++ {
				var b strings.Builder
				for ci := range cols {
					if ci > 0 {
						b.WriteString(strings.Repeat(" ", gap))
					}
					cell := ""
					if row < len(rendered[ci]) {
						cell = rendered[ci][row]
					}
					pad := colW - visualWidth(cell)
					if pad < 0 {
						pad = 0
					}
					b.WriteString(cell)
					b.WriteString(strings.Repeat(" ", pad))
				}
				out = append(out, b.String())
			}
		case "col":
			flushInline()
			out = append(out, r.renderBlocks(n.Children, w)...)
		default:
			// Unknown tag degrades cleanly to its inner text/children.
			out = append(out, r.renderBlocks(n.Children, w)...)
		}
	}
	flushInline()
	return out
}

func (r *renderer) renderInline(nodes []*Node) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Tag == "" {
			b.WriteString(n.Text)
			continue
		}
		inner := r.renderInline(n.Children)
		switch n.Tag {
		case "b", "strong":
			b.WriteString(r.paint(inner, "\x1b[1m"))
		case "i", "em":
			b.WriteString(r.paint(inner, "\x1b[3m"))
		case "u":
			b.WriteString(r.paint(inner, "\x1b[4m"))
		case "dim":
			b.WriteString(r.paint(inner, theme.TrueColorFG(r.theme.Muted)))
		case "code":
			b.WriteString(r.paint(inner, theme.TrueColorFG(r.theme.HunkFG)))
		case "br":
			b.WriteByte('\n')
		default:
			b.WriteString(inner)
		}
	}
	return b.String()
}

func (r *renderer) renderGauge(n *Node, w int) string {
	val, _ := strconv.ParseFloat(n.Attrs["value"], 64)
	maxVal, err := strconv.ParseFloat(n.Attrs["max"], 64)
	if err != nil || maxVal <= 0 {
		maxVal = 100
	}
	if val < 0 {
		val = 0
	}
	if val > maxVal {
		val = maxVal
	}
	label := n.Attrs["label"]
	barW := w - uniseg.StringWidth(label) - 8
	if barW < 8 {
		barW = 8
	}
	if barW > 30 {
		barW = 30
	}
	pct := val / maxVal
	filled := int(pct*float64(barW) + 0.5)
	if filled > barW {
		filled = barW
	}
	bar := r.paint(strings.Repeat("█", filled), theme.TrueColorFG(r.theme.AddFG)) +
		r.paint(strings.Repeat("░", barW-filled), theme.TrueColorFG(r.theme.Border))
	if label != "" {
		return fmt.Sprintf("%s %s %3.0f%%", label, bar, pct*100)
	}
	return fmt.Sprintf("%s %3.0f%%", bar, pct*100)
}

func wrapText(s string, width int) []string {
	if width <= 0 || s == "" {
		return []string{s}
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		activeSGR := ""
		var line string
		lineW := 0
		emitLine := func(ln string) {
			if activeSGR != "" && !strings.HasSuffix(ln, "\x1b[0m") {
				ln += "\x1b[0m"
			}
			out = append(out, ln)
		}
		for _, w := range words {
			ww := visualWidth(w)
			if line == "" {
				if activeSGR != "" {
					line = activeSGR + w
				} else {
					line = w
				}
				lineW = ww
			} else if lineW+1+ww > width {
				emitLine(line)
				if activeSGR != "" {
					line = activeSGR + w
				} else {
					line = w
				}
				lineW = ww
			} else {
				line += " " + w
				lineW += 1 + ww
			}
			activeSGR = trackActiveSGR(activeSGR, w)
		}
		if line != "" {
			emitLine(line)
		}
	}
	return out
}

func trackActiveSGR(cur, token string) string {
	matches := ansiRe.FindAllString(token, -1)
	for _, m := range matches {
		if m == "\x1b[0m" || m == "\x1b[m" {
			cur = ""
		} else if strings.HasPrefix(m, "\x1b[") && strings.HasSuffix(m, "m") {
			cur += m
		}
	}
	return cur
}

func visualWidth(s string) int {
	plain := ansiRe.ReplaceAllString(s, "")
	return uniseg.StringWidth(plain)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Guide returns the STML authoring guide printed by `gdiff markup guide`.
func Guide() string {
	return `# STML Authoring Guide (Experimental)

STML is a small, tolerant HTML-like markup rendered inside gdiff agent notes
when launched with --experimental.

Preview locally before attaching a note:
  echo '<box title="Summary"><p>All checks green.</p></box>' | gdiff markup render - --width 56

Common elements:
  <box title="Title">...</box>     Framed box (also <note>, <warn>, <error>, <callout>)
  <row><col>...</col><col>...</col></row>   Multi-column layout (stacks on narrow widths)
  <h>Heading</h>                    Bold accented heading
  <p>Paragraph text</p>             Wrapped body paragraph
  <badge tone="ok">PASS</badge>     Status badge (tones: ok, warn, err, info)
  <gauge label="Cov" value="84" max="100" />   Progress bar
  <list><li>Item one</li><li>Item two</li></list>
  <kv key="Risk">Low</kv>           Key/value line
  <code>raw snippet</code>          Monospace code block
  <hr />                            Horizontal divider
  <b>bold</b> <i>italic</i> <u>underline</u> <dim>muted</dim>

Rules:
  - Target width defaults to 56 columns (use session context noteMarkupWidth).
  - Always pass a plain-text --summary fallback alongside --markup.
  - Unknown tags and invalid control sequences degrade safely.
` + fmt.Sprintf("\nReference width: %d columns (UTF-8 max %d bytes)\n", DefaultWidth, maxInputBytes)
}

// Ensure rune package stays referenced if needed by future extensions.
var _ = utf8.RuneError
