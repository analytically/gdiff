package highlight

import "strings"

// appendSpan lazily allocates a right-sized slice on the first emitted span so
// plain/blank lines do zero allocations and typical code lines do 1 instead of 5.
func appendSpan(spans []Span, lineLen int, sp Span) []Span {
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
