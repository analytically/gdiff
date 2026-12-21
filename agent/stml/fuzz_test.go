package stml

import "testing"

func FuzzRender(f *testing.F) {
	f.Add(`<box title="Review"><badge tone="ok">OK</badge><text>hello</text></box>`, 60)
	f.Add(`<list><item>one</item><item>two</item></list>`, 40)
	f.Add(`<unclosed attr="x`, 20)
	f.Add("", 0)

	f.Fuzz(func(t *testing.T, input string, width int) {
		if width < 1 {
			width = 1
		}
		if width > 300 {
			width = 300
		}
		_ = Render(input, width, true, "tokyo-night")
	})
}
