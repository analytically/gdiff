package tui

import (
	"bytes"
	"math"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/diff/highlight"
	"github.com/gdamore/tcell/v2"
)

func FuzzWindowSnippetAndWrap(f *testing.F) {
	f.Add("prefix_日本語_INFERENCE_suffix_more_text", "inference", 24)
	f.Add("plain ascii line matching needle here", "needle", 16)
	f.Add("a\xffb\xc0c", "b", 10)
	f.Add("", "", 0)
	f.Add("short", "x", -5)

	f.Fuzz(func(t *testing.T, snippet, query string, maxW int) {
		if maxW > 512 {
			maxW = 512
		}
		out := windowSnippet(snippet, query, maxW)
		if maxW > 4 && len(snippet) > 0 && utf8.ValidString(snippet) && !utf8.ValidString(out) {
			t.Fatalf("windowSnippet returned invalid UTF-8 for valid input: %q", out)
		}
		if maxW > 0 {
			spans := wrapLineOffsets(snippet, maxW, 4)
			for _, sp := range spans {
				if sp.Start < 0 || sp.End < sp.Start || sp.End > len(snippet) {
					t.Fatalf("invalid wrap span %+v for len=%d", sp, len(snippet))
				}
			}
		}
	})
}

func FuzzExtractLineLinks(f *testing.F) {
	f.Add("See [docs](https://example.com/a) and http://localhost:8080/b.")
	f.Add("javascript:alert(1) file:///etc/passwd")
	f.Add("https://[::1]:bad/path)")
	f.Add("")

	f.Fuzz(func(t *testing.T, text string) {
		links := extractLineLinks(text)
		for _, ln := range links {
			if ln.startByte < 0 || ln.endByte < ln.startByte || ln.endByte > len(text) {
				t.Fatalf("invalid link range %+v for len=%d", ln, len(text))
			}
			if !isSafeBrowserURL(ln.url) {
				t.Fatalf("extractLineLinks returned unsafe URL %q", ln.url)
			}
		}
	})
}

func FuzzDiffFilters(f *testing.F) {
	f.Add("diff --git a/doc.md b/doc.md\n--- a/doc.md\n+++ b/doc.md\n@@ -1,4 +1,4 @@\n+```mermaid\n+graph LR\n+A-->B\n+```\n")
	f.Add("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1,4 +1,4 @@\n+import (\n+\t\"fmt\"\n+)\n")
	f.Add("")

	f.Fuzz(func(t *testing.T, patch string) {
		raw := diff.ParseSingleFile([]byte(patch), changeset.FileEntry{Path: "doc.md"})
		_, _ = hideMermaidInFileDiff(&raw)
		rawGo := diff.ParseSingleFile([]byte(patch), changeset.FileEntry{Path: "x.go"})
		_, _ = hideGoImportsInFileDiff(&rawGo)
	})
}

func FuzzRenderMarkdownLine(f *testing.F) {
	f.Add("# Heading **bold** *it* `code` [link](https://example.com/a)")
	f.Add("- [x] done **item**")
	f.Add("- [ ] open *item*")
	f.Add("> quoted [doc](https://example.com)")
	f.Add("<summary>Details</summary>")
	f.Add("| col1 | col2 |\n| --- | --- |")
	f.Add("```go")
	f.Add("---")
	f.Add("unclosed [a](https://x **b *c `d")
	f.Add("日本語 **強調** [リンク](https://example.com/日本語)")
	f.Add("a\xffb\xc0**c**")
	f.Add("")

	pal := defaultPaletteForTest()
	f.Fuzz(func(t *testing.T, line string) {
		rendered, spans, links := renderMarkdownLine(line, pal)
		for _, sp := range spans {
			if sp.Start < 0 || sp.End < sp.Start || sp.End > len(rendered) {
				t.Fatalf("invalid markdown span %+v for rendered len=%d (%q -> %q)", sp, len(rendered), line, rendered)
			}
		}
		for _, ln := range links {
			if ln.startByte < 0 || ln.endByte < ln.startByte || ln.endByte > len(rendered) {
				t.Fatalf("invalid markdown link %+v for rendered len=%d (%q -> %q)", ln, len(rendered), line, rendered)
			}
			if !isSafeBrowserURL(ln.url) {
				t.Fatalf("unsafe markdown link URL %q", ln.url)
			}
		}
	})
}

func defaultPaletteForTest() highlight.Palette {
	return paletteFromTheme(resolveTheme("github-dark-default"))
}

func FuzzFastScreenPutAndShow(f *testing.F) {
	f.Add("hello world", 0, 0, uint8(1), uint8(2), true)
	f.Add("日本語🚀test", -2, 5, uint8(255), uint8(0), false)
	f.Add("\xff\xc0\xfe\t\n", 39, 9, uint8(10), uint8(20), true)
	f.Add("", 100, 100, uint8(0), uint8(0), false)

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		f.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(40, 10)
	var out bytes.Buffer
	fs := newFastScreen(sim, &out)
	fs.useRaw = true
	fs.resizeBuf(40, 10)

	f.Fuzz(func(t *testing.T, s string, x, y int, fgB, bgB uint8, bold bool) {
		if x < -10 {
			x = -10
		}
		if x > 50 {
			x = 50
		}
		if y < -10 {
			y = -10
		}
		if y > 20 {
			y = 20
		}
		st := tcell.StyleDefault.
			Foreground(tcell.NewRGBColor(int32(fgB), int32(bgB), 128)).
			Background(tcell.NewRGBColor(int32(bgB), 32, int32(fgB))).
			Bold(bold)
		fs.PutStrStyled(x, y, s, st)
		_, _ = fs.Put(x, y, s, st)
		out.Reset()
		fs.Show()
		b := out.Bytes()
		if !bytes.HasPrefix(b, []byte("\x1b[?2026h")) || !bytes.HasSuffix(b, []byte("\x1b[0m\x1b[?2026l")) {
			t.Fatalf("missing DEC 2026 framing in fastScreen.Show output")
		}
	})
}

func FuzzEllipsizeAndComposeStyleRun(f *testing.F) {
	f.Add("packages/core/very/long/path/file.go", 18, 0, "long")
	f.Add("prefix\t日本語\t🚀\tsuffix", 12, 3, "日本")
	f.Add("a\xffb\xc0c", 4, -2, "b")
	f.Add("", 0, 0, "")

	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		LineNumbers: true,
		TabWidth:    4,
		Theme:       "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		f.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 8)
	app.screen = sim
	app.width, app.height = 80, 8
	baseSt := tcell.StyleDefault

	f.Fuzz(func(t *testing.T, text string, maxW, skip int, query string) {
		if maxW > 80 {
			maxW = 80
		}
		if maxW < -5 {
			maxW = -5
		}
		if skip < -5 {
			skip = -5
		}
		if skip > 80 {
			skip = 80
		}
		el := ellipsizeLeft(text, maxW)
		if maxW > 1 && utf8.ValidString(text) && !utf8.ValidString(el) {
			t.Fatalf("ellipsizeLeft returned invalid UTF-8: %q", el)
		}
		if len(text) > 512 {
			text = text[:512]
		}
		app.searchQuery = query
		app.linkHits = app.linkHits[:0]
		syn := app.hl.Line("main.go", text)
		app.drawCodeSlice(0, 0, maxW, text, skip, baseSt, tcell.ColorDefault, syn, nil)
		app.drawCodeByteRange(0, 1, maxW, text, 0, len(text), baseSt, tcell.ColorDefault, syn, nil)
		if strings.Contains(text, "http") {
			for _, lh := range app.linkHits {
				if lh.startX < 0 || lh.endX < lh.startX || lh.endX > 80 {
					t.Fatalf("invalid linkHit bounds %+v", lh)
				}
			}
		}
	})
}

func FuzzBreadcrumbsAndHeaderHelpers(f *testing.F) {
	f.Add("packages/core/domain/service/logbook/infer/voyage.go", "@@ -1,3 +1,5 @@ func (a *App) render() {", 64)
	f.Add("a/b/c/d/e/f/g/h/i/j/k/l/m/n/o/p/q/r/s/file.MD", "@@ -10,2 +10,2 @@ Usage", 48)
	f.Add("docs/日本語/ファイル.md", "@@ -1 +1 @@ § Heading", 28)
	f.Add("bare.txt", "", 10)
	f.Add("\xff/\xc0/bad.go", "@@ bad", 0)
	f.Add("", "@@ -1,1 +1,1 @@ ", -4)

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		f.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 10)
	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default", Breadcrumbs: "top"})
	app.screen = sim
	app.width, app.height = 120, 10

	f.Fuzz(func(t *testing.T, path, hdr string, w int) {
		if len(path) > 300 {
			path = path[:300]
		}
		if len(hdr) > 200 {
			hdr = hdr[:200]
		}
		if w > 120 {
			w = 120
		}
		prefix, body := formatBreadcrumbContextParts(hdr)
		if full := formatBreadcrumbContext(hdr); full != prefix+body {
			t.Fatalf("formatBreadcrumbContext mismatch: %q != %q+%q", full, prefix, body)
		}
		_ = fileExtLower(path)
		if tw := textDisplayWidth(path); tw < 0 {
			t.Fatalf("negative textDisplayWidth(%q) = %d", path, tw)
		}
		e := changeset.FileEntry{Index: 0, Path: path, Status: changeset.StatusModified, Added: 2, Deleted: 1}
		app.slots = []fileSlot{{entry: e, diff: &changeset.FileDiff{Loaded: true, Entry: e, Hunks: []changeset.Hunk{{Header: hdr}}}, hunkOffsets: []int{1}}}
		app.layout.offsets = []int{0}
		app.drawBreadcrumbs(0, 0, w)
	})
}

func FuzzMermaidHunkHeader(f *testing.F) {
	f.Add("@@ -186,6 +186,11 @@ flowchart TD", "```")
	f.Add("@@ -1,3 +1,3 @@ graph LR", "~~~mermaid")
	f.Add("@@ -1,3 +1,3 @@ graph theory notes", "```go")
	f.Add("@@ -1,3 +1,3 @@ classDiagram", "```   ")
	f.Add("@@ -1,3 +1,3 @@ %%{init: {'theme':'dark'}}%%", "")
	f.Add("@@ -1,3 +1,3 @@ subgraph pkg_a", "~~~")
	f.Add("no header", "text")

	f.Fuzz(func(t *testing.T, hdr, line string) {
		_ = isMermaidHunkHeader(hdr)
		_ = isMermaidClosingFence(line, "")
		_ = isMermaidClosingFence(line, "```")
		_ = isMermaidClosingFence(line, "~~~")
		_, _ = isMermaidFenceStart(line)
		raw := changeset.FileDiff{
			Loaded: true,
			Entry:  changeset.FileEntry{Path: "README.md"},
			Hunks: []changeset.Hunk{{
				Header: hdr,
				Lines: []changeset.DiffLine{
					{Kind: changeset.LineContext, OldNum: 1, NewNum: 1, Text: line},
					{Kind: changeset.LineAdd, NewNum: 2, Text: "A --> B"},
				},
			}},
		}
		filtered, hidden := hideMermaidInFileDiff(&raw)
		if hidden < 0 || filtered == nil {
			t.Fatalf("invalid hideMermaidInFileDiff result: hidden=%d", hidden)
		}
	})
}

func FuzzSafeBrowserURL(f *testing.F) {
	f.Add("https://example.com/path?a=1#frag")
	f.Add("http://localhost:8080/api")
	f.Add("https://user:pass@example.com")
	f.Add("https://[::1]:8080/ok")
	f.Add("http://")
	f.Add("https:///nohost")
	f.Add("https://example.com:notaport")
	f.Add("javascript:alert(1)")
	f.Add("https://bad host/x")
	f.Add("https://ex\x00ample.com")
	f.Add("")

	f.Fuzz(func(t *testing.T, raw string) {
		got := isSafeBrowserURL(raw)
		u, err := url.Parse(raw)
		want := err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
		if got != want {
			t.Fatalf("isSafeBrowserURL(%q) = %v, url.Parse says %v", raw, got, want)
		}
	})
}

func FuzzSmoothScrollMath(f *testing.F) {
	f.Add(0, 24, uint16(16), 3)
	f.Add(50, -10, uint16(500), -5)
	f.Add(10, 99999, uint16(1), 0)
	f.Add(0, 0, uint16(0), 100)

	app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default"})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		f.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 16)
	app.screen = sim
	app.width, app.height = 80, 16
	entries := make([]changeset.FileEntry, 20)
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "f.go", Added: 10}
	}
	app.applyEntries(entries)
	maxScroll := max(0, app.totalStreamRows()-app.bodyH())

	f.Fuzz(func(t *testing.T, start, target int, dtMS uint16, wheel int) {
		if start < 0 {
			start = 0
		}
		if start > maxScroll {
			start = maxScroll
		}
		app.scrollY = start
		app.scrollCur = float64(start)
		app.scrollTarget = float64(target)
		if app.scrollTarget < 0 {
			app.scrollTarget = 0
		}
		if app.scrollTarget > float64(maxScroll) {
			app.scrollTarget = float64(maxScroll)
		}
		base := time.Unix(1000, 0)
		app.scrollLastTime = base
		app.momentumSidebar = false
		app.momentumActive = true

		now := base
		for i := 0; i < 120 && app.hasPendingScroll(); i++ {
			now = now.Add(time.Duration(dtMS) * time.Millisecond)
			app.onScrollTick(now)
			if math.IsNaN(app.scrollCur) || math.IsInf(app.scrollCur, 0) {
				t.Fatalf("scrollCur became non-finite: %v", app.scrollCur)
			}
			if app.scrollY < 0 || app.scrollY > maxScroll {
				t.Fatalf("scrollY out of bounds [0,%d]: %d", maxScroll, app.scrollY)
			}
		}
		app.snapToDiff(target + wheel)
		if app.scrollY < 0 || app.scrollY > maxScroll {
			t.Fatalf("snapToDiff out of bounds [0,%d]: %d", maxScroll, app.scrollY)
		}
	})
}

func FuzzHeaderCommitIDAndHunkLexState(f *testing.F) {
	f.Add(120, 20, "abcdef1", "/* open\nline\n*/ return x", 1)
	f.Add(60, 12, "1234567", "const q = `a\nb\nc`", 2)
	f.Add(40, 8, "", "int x = 1; /* c", 0)
	f.Add(90, 16, "deadbeef", "a := b + c", 3)

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		f.Fatal(err)
	}
	defer sim.Fini()

	f.Fuzz(func(t *testing.T, w, h int, shortHash, body string, lineIdx int) {
		if w < 10 {
			w = 10
		}
		if w > 160 {
			w = 160
		}
		if h < 5 {
			h = 5
		}
		if h > 40 {
			h = 40
		}
		if len(shortHash) > 16 {
			shortHash = shortHash[:16]
		}
		if len(body) > 512 {
			body = body[:512]
		}
		sim.SetSize(w, h)
		app := New(changeset.Options{Mode: changeset.ModeUnified, Theme: "github-dark-default", Breadcrumbs: "top"})
		app.screen = sim
		app.width, app.height = w, h
		app.commitShort = shortHash
		if shortHash != "" {
			app.commitHash = shortHash + "0000000000"
		}
		entry := changeset.FileEntry{Index: 0, Path: "a.go", Status: changeset.StatusModified}
		app.applyEntries([]changeset.FileEntry{entry})
		rawLines := strings.Split(body, "\n")
		dlines := make([]changeset.DiffLine, len(rawLines))
		for i, ln := range rawLines {
			kind := changeset.LineContext
			if i%3 == 1 {
				kind = changeset.LineDelete
			} else if i%3 == 2 {
				kind = changeset.LineAdd
			}
			dlines[i] = changeset.DiffLine{Kind: kind, OldNum: i + 1, NewNum: i + 1, Text: ln}
		}
		hk := &changeset.Hunk{Lines: dlines, SplitRows: diff.BuildSplitRows(dlines)}
		_ = app.hunkUnifiedLexState("a.go", hk, lineIdx)
		_, _ = app.hunkSplitLexState("a.go", hk, lineIdx)
		app.render()
		if app.commitIDHit[1] > app.commitIDHit[0] && app.commitCopyHit[1] > app.commitCopyHit[0] {
			if app.commitIDHit[1] > app.commitCopyHit[0] {
				t.Fatalf("commitIDHit %v overlaps commitCopyHit %v", app.commitIDHit, app.commitCopyHit)
			}
		}
	})
}

func FuzzSplitCommitStatsShards(f *testing.F) {
	f.Add(0, 4)
	f.Add(1, 4)
	f.Add(25, 4)
	f.Add(49, 4)
	f.Add(50, 4)
	f.Add(100, 4)
	f.Add(181, 4)
	f.Add(200, 0)
	f.Add(200, -3)
	f.Add(200, 1)
	f.Add(500, 16)

	f.Fuzz(func(t *testing.T, n, maxWorkers int) {
		if n < 0 {
			n = 0
		}
		if n > 2000 {
			n = 2000
		}
		if maxWorkers < -5 {
			maxWorkers = -5
		}
		if maxWorkers > 32 {
			maxWorkers = 32
		}
		hashes := make([]string, n)
		for i := range hashes {
			hashes[i] = string(rune('a' + (i % 26)))
		}
		shards := splitCommitStatsShards(hashes, maxWorkers)
		if n == 0 {
			if len(shards) != 0 {
				t.Fatalf("expected 0 shards for empty input, got %d", len(shards))
			}
			return
		}
		if len(shards) == 0 {
			t.Fatalf("expected >=1 shard for n=%d", n)
		}
		capWorkers := maxWorkers
		if capWorkers < 1 {
			capWorkers = 1
		}
		if len(shards) > capWorkers {
			t.Fatalf("got %d shards > maxWorkers %d", len(shards), capWorkers)
		}
		var flat []string
		minLen, maxLen := len(shards[0]), len(shards[0])
		for _, s := range shards {
			if len(s) == 0 {
				t.Fatalf("empty shard in %v for n=%d maxWorkers=%d", shards, n, maxWorkers)
			}
			minLen = min(minLen, len(s))
			maxLen = max(maxLen, len(s))
			flat = append(flat, s...)
		}
		if maxLen-minLen > 1 {
			t.Fatalf("unbalanced shards min=%d max=%d for n=%d maxWorkers=%d", minLen, maxLen, n, maxWorkers)
		}
		if !slices.Equal(flat, hashes) {
			t.Fatalf("sharded output mismatch for n=%d maxWorkers=%d", n, maxWorkers)
		}
	})
}
