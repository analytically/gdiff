package stml

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestParseAndRenderSTML(t *testing.T) {
	input := `<box title="Check"><h>Title</h><row><col><badge tone="ok">PASS</badge></col><col><gauge label="Cov" value="80" max="100" /></col></row><list><li>One &amp; two</li><li>3&lt;4</li></list><code>fmt.Println("hi")</code><kv key="Risk">Low</kv><hr /><unknown>fallback</unknown></box>`
	res := Render(input, 56, false, "github-dark-default")
	joined := strings.Join(res.Lines, "\n")
	for _, want := range []string{"Check", "Title", "[PASS]", "80%", "• One & two", "• 3<4", "fmt.Println", "Risk: Low", "fallback"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if len(res.Notes) == 0 || !strings.Contains(res.Notes[0], "unknown") {
		t.Fatalf("expected unknown tag note, got %v", res.Notes)
	}

	// ANSI injection is stripped.
	evil := Render("safe \x1b[31mred\x1b[0m text", 40, false, "mono")
	if strings.Contains(strings.Join(evil.Lines, "\n"), "\x1b") {
		t.Fatalf("ANSI sequence leaked: %q", evil.Lines)
	}

	// Color mode emits ANSI.
	colored := Render(`<badge tone="err">FAIL</badge>`, 40, true, "tokyo-night")
	if !strings.Contains(strings.Join(colored.Lines, "\n"), "\x1b[") {
		t.Fatalf("expected ANSI codes in color mode")
	}

	// Truncation note when oversized.
	big := strings.Repeat("a", maxInputBytes+100)
	_, notes := Parse(big)
	if len(notes) == 0 || !strings.Contains(notes[0], "truncated") {
		t.Fatalf("expected truncation note, got %v", notes)
	}

	if !strings.Contains(Guide(), "STML Authoring Guide") || !strings.Contains(Guide(), "gdiff markup render") {
		t.Fatalf("Guide() missing gdiff markup render command:\n%s", Guide())
	}
}

func TestSTMLRawTagUnicodeNoPanicAndExactText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "expanding_lowercase_utf8", input: "<code>ȺȺȺȺȺȺȺȺ</code>", want: "ȺȺȺȺȺȺȺȺ"},
		{name: "shrinking_lowercase_utf8", input: "<pre>İİİİ_ok</pre>", want: "İİİİ_ok"},
		{name: "case_insensitive_close", input: "<code>x := 1</CODE>", want: "x := 1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			res := Render(test.input, 40, false, "mono")
			got := strings.TrimSpace(strings.Join(res.Lines, "\n"))
			if got != test.want {
				t.Fatalf("Render(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestSTMLSanitizesAttributesUnknownTagsC1AndUTF8Truncation(t *testing.T) {
	payloads := []struct {
		name  string
		input string
	}{
		{name: "entity_osc52_attr", input: `<box title="&#x1b;]52;c;cHduZWQ=&#x07;">ok</box>`},
		{name: "raw_esc_kv_attr", input: "<kv key=\"k\x1b]52;c;x\x07\">v</kv>"},
		{name: "unknown_tag_escape", input: "<a\x1b]52;c;x\x07>body</a>"},
		{name: "c1_osc_controls", input: "<p>hi \u009d52;c;x\u009c\u009b31mthere</p>"},
	}
	for _, test := range payloads {
		t.Run(test.name, func(t *testing.T) {
			res := Render(test.input, 48, false, "mono")
			all := strings.Join(res.Lines, "\n") + "\n" + strings.Join(res.Notes, "\n")
			for _, r := range all {
				if r != '\n' && unicode.IsControl(r) {
					t.Fatalf("Render(%q) leaked control rune U+%04X in %q", test.input, r, all)
				}
			}
		})
	}

	// Multi-byte rune straddling maxInputBytes must remain valid UTF-8.
	pad := strings.Repeat("a", maxInputBytes-1) + "語tail"
	res := Render(pad, 48, false, "mono")
	for i, ln := range res.Lines {
		if !utf8.ValidString(ln) {
			t.Fatalf("line %d invalid UTF-8 after maxInputBytes truncation: %q", i, ln)
		}
	}
}

func TestSTMLListIndentAndColorWrapVisualWidth(t *testing.T) {
	list := Render("<list><li>alpha beta gamma delta</li></list>", 14, false, "mono")
	if len(list.Lines) < 2 || !strings.HasPrefix(list.Lines[1], "  ") || strings.HasPrefix(list.Lines[1], "   ") {
		t.Fatalf("expected 2-space continuation indent under '• ', got lines=%q", list.Lines)
	}
	colored := Render("<p>See <code>foo</code> and <dim>bar</dim></p>", 30, true, "tokyo-night")
	if len(colored.Lines) != 1 {
		t.Fatalf("expected short 19-col colored paragraph on 1 line at width=30, got %d lines: %q", len(colored.Lines), colored.Lines)
	}
}
