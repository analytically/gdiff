package tui

import (
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestExtractLineLinksAndSafety(t *testing.T) {
	// Bare URL strips trailing punctuation.
	got := extractLineLinks(`See https://github.com/analytically/gdiff, or (http://example.com/a).`)
	if len(got) != 2 || got[0].url != "https://github.com/analytically/gdiff" || got[1].url != "http://example.com/a" {
		t.Fatalf("unexpected bare links: %+v", got)
	}

	// Markdown link covers [label](url) without duplicating bare URL.
	md := extractLineLinks(`Read [Hunk](https://github.com/modem-dev/hunk) docs`)
	if len(md) != 1 || md[0].url != "https://github.com/modem-dev/hunk" {
		t.Fatalf("unexpected markdown link: %+v", md)
	}
	if gotStr := `Read [Hunk](https://github.com/modem-dev/hunk) docs`[md[0].startByte:md[0].endByte]; gotStr != "[Hunk](https://github.com/modem-dev/hunk)" {
		t.Fatalf("unexpected hit range %q", gotStr)
	}

	// Unsafe schemes are blocked.
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "ftp://example.com/a", "https://"} {
		if isSafeBrowserURL(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
	if !isSafeBrowserURL("https://example.com/docs?a=1") {
		t.Fatal("expected valid https URL to pass")
	}
}

func TestRenderedLinkHitsAndUnderline(t *testing.T) {
	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 16)
	app.screen = sim
	app.width, app.height = 120, 16

	patch := []byte(`diff --git a/README.md b/README.md
--- a/README.md
+++ b/README.md
@@ -1,1 +1,2 @@
 # gdiff
+See [repo](https://github.com/analytically/gdiff) now
`)
	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusModified, Added: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	app.render()
	if len(app.linkHits) != 1 {
		t.Fatalf("expected 1 link hit, got %d: %+v", len(app.linkHits), app.linkHits)
	}
	lh := app.linkHits[0]
	if lh.url != "https://github.com/analytically/gdiff" {
		t.Fatalf("unexpected hit url: %q", lh.url)
	}
	// Verify cell inside hit span has Underline attribute.
	_, _, st, _ := sim.GetContent(lh.startX+1, lh.y)
	_, _, attrs := st.Decompose()
	if attrs&tcell.AttrUnderline == 0 {
		t.Fatalf("expected underlined cell inside link hit %+v", lh)
	}

	// openLink blocks unsafe schemes without launching a browser.
	app.openLink("file:///etc/passwd")
	if app.statusMsg != "blocked unsafe URL scheme" {
		t.Fatalf("expected blocked status message, got %q", app.statusMsg)
	}
}
