package stml

import (
	"strings"
	"testing"
)

func TestRound2STMLNonASCIILTQuotedGTTabsAndWrappedSGR(t *testing.T) {
	// 1. '<' followed by UTF-8 lead byte 0xC2 ('±') must stay literal text, not swallow '</p>'.
	res1 := Render("<p>jitter <±5ms ok</p>", 56, false, "github-dark-default")
	if len(res1.Notes) != 0 || !strings.Contains(strings.Join(res1.Lines, "\n"), "<±5ms ok") {
		t.Fatalf("expected '<±5ms ok' rendered without unknown-tag note, got lines=%q notes=%q", res1.Lines, res1.Notes)
	}

	// 2. Quoted '>' inside attribute must not prematurely close tag.
	res2 := Render(`<box title="a -> b"><p>body</p></box>`, 40, false, "github-dark-default")
	joined2 := strings.Join(res2.Lines, "\n")
	if !strings.Contains(joined2, "a -> b") || !strings.Contains(joined2, "body") {
		t.Fatalf("quoted '>' in title broke box parsing:\n%s", joined2)
	}

	// 3. Tabs in <pre> must expand to indentation spaces rather than being stripped.
	res3 := Render("<pre>\treturn nil</pre>", 40, false, "github-dark-default")
	if !strings.Contains(strings.Join(res3.Lines, "\n"), "    return nil") {
		t.Fatalf("expected tab in <pre> expanded to spaces, got %q", res3.Lines)
	}

	// 4. Wrapped styled inline span must close \x1b[0m on line 1 and re-open SGR on line 2.
	res4 := Render("<p><u>underlined text wrapping across two lines</u></p>", 22, true, "github-dark-default")
	if len(res4.Lines) < 2 {
		t.Fatalf("expected >=2 wrapped lines, got %q", res4.Lines)
	}
	if !strings.HasSuffix(res4.Lines[0], "\x1b[0m") || !strings.Contains(res4.Lines[1], "\x1b[4m") {
		t.Fatalf("expected SGR closed on line 0 and reopened on line 1, got: %q", res4.Lines)
	}
}
