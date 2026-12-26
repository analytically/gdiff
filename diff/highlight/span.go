package highlight

import (
	"strings"

	"github.com/gdamore/tcell/v2"
)

const maxInterpDepth = 8

const (
	ccIdentStart uint8 = 1 << iota
	ccIdentPart
	ccHex
	ccDigit
	ccGoOp
)

var asciiClassLUT = func() [256]uint8 {
	var t [256]uint8
	for c := byte('a'); c <= 'z'; c++ {
		t[c] |= ccIdentStart | ccIdentPart
	}
	for c := byte('A'); c <= 'Z'; c++ {
		t[c] |= ccIdentStart | ccIdentPart
	}
	t['_'] |= ccIdentStart | ccIdentPart
	for c := byte('0'); c <= '9'; c++ {
		t[c] |= ccIdentPart | ccHex | ccDigit
	}
	for c := byte('a'); c <= 'f'; c++ {
		t[c] |= ccHex
	}
	for c := byte('A'); c <= 'F'; c++ {
		t[c] |= ccHex
	}
	for _, c := range []byte{'=', '<', '>', '+', '-', '*', '/', '%', '&', '|', '^', '!', '~', ':', '.'} {
		t[c] |= ccGoOp
	}
	return t
}()

func isFastIdentStart(b byte) bool {
	return asciiClassLUT[b]&ccIdentStart != 0
}

func isFastIdentPart(b byte) bool {
	return asciiClassLUT[b]&ccIdentPart != 0
}

func isHexDigit(b byte) bool {
	return asciiClassLUT[b]&ccHex != 0
}

func shiftSpansFrom(spans []Span, mark, offset int) {
	for i := mark; i < len(spans); i++ {
		spans[i].Start += offset
		spans[i].End += offset
	}
}

func hasASCIIUpper(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return true
		}
	}
	return false
}

// appendSpan lazily allocates a right-sized slice on the first emitted span so
// plain/blank lines do zero allocations and typical code lines do 1 instead of 5.
func appendSpan(spans []Span, lineLen int, sp Span) []Span {
	if sp.End <= sp.Start || (sp.FG == tcell.ColorDefault && !sp.Bold && !sp.Italic && !sp.Underline) {
		return spans
	}
	if spans == nil {
		capHint := lineLen/6 + 2
		if capHint < 4 {
			capHint = 4
		} else if capHint > 24 {
			capHint = 24
		}
		spans = make([]Span, 0, capHint)
	}
	return append(spans, sp)
}

func consumeBlockCommentPrefix(text string, pal Palette) (spans []Span, nextIdx int, stillOpen bool) {
	n := len(text)
	j := 0
	for j+1 < n && (text[j] != '*' || text[j+1] != '/') {
		j++
	}
	if j+1 >= n {
		return appendSpan(nil, n, Span{Start: 0, End: n, FG: pal.Comment, Italic: pal.commentItalic()}), n, true
	}
	end := j + 2
	return appendSpan(nil, n, Span{Start: 0, End: end, FG: pal.Comment, Italic: pal.commentItalic()}), end, false
}

func scanPyTripleQuote(text string, start int, quote byte) (end int, closed bool) {
	n := len(text)
	for j := start; j < n; j++ {
		if text[j] == '\\' && j+1 < n {
			j++
			continue
		}
		if j+2 < n && text[j] == quote && text[j+1] == quote && text[j+2] == quote {
			return j + 3, true
		}
	}
	return n, false
}

func scanTripleQuote(text string, start int, quote byte, raw bool) (end int, closed bool) {
	if !raw {
		return scanPyTripleQuote(text, start, quote)
	}
	n := len(text)
	for j := start; j+2 < n; j++ {
		if text[j] == quote && text[j+1] == quote && text[j+2] == quote {
			return j + 3, true
		}
	}
	return n, false
}

// fastExtLower returns the lowercased extension of path (including leading '.')
// without calling filepath.Ext or allocating when the extension is already lowercase.
func fastExtLower(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		c := path[i]
		if c == '/' || c == '\\' {
			return ""
		}
		if c == '.' {
			ext := path[i:]
			for j := 1; j < len(ext); j++ {
				if ext[j] >= 'A' && ext[j] <= 'Z' {
					return strings.ToLower(ext)
				}
			}
			return ext
		}
	}
	return ""
}

// lowerASCIIBytes lowercases s into buf (when len(s) <= len(buf)) with zero heap allocations.
// Callers can index map[string]bool via m[string(b)] which Go compiles without allocating.
func lowerASCIIBytes(s string, buf []byte) []byte {
	if len(s) > len(buf) {
		buf = make([]byte, len(s))
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	return buf[:len(s)]
}

func bytesHasPrefix(b []byte, prefix string) bool {
	if len(b) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if b[i] != prefix[i] {
			return false
		}
	}
	return true
}

func bytesEqual(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

// fastBaseName returns the final path segment without allocating.
func fastBaseName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[i+1:]
		}
	}
	return path
}

func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func asciiHasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && asciiEqualFold(s[:len(prefix)], prefix)
}
