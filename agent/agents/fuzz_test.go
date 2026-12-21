package agents

import (
	"testing"
	"unicode/utf8"
)

func FuzzTruncateAndPreview(f *testing.F) {
	f.Add("hello\nworld", 20)
	f.Add("日本語テスト", 5)
	f.Add("", 0)
	f.Add("abc", -3)

	f.Fuzz(func(t *testing.T, s string, maxLen int) {
		if maxLen > 256 {
			maxLen = 256
		}
		got1 := truncateOneLine(s, maxLen)
		got2 := extractContentPreview(s)
		got3 := shortID(s)
		if utf8.ValidString(s) {
			if !utf8.ValidString(got1) || !utf8.ValidString(got2) || !utf8.ValidString(got3) {
				t.Fatalf("invalid UTF-8 produced from valid input %q (maxLen=%d): %q / %q / %q", s, maxLen, got1, got2, got3)
			}
		}
	})
}
