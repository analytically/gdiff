package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/core/config"
	"github.com/analytically/gdiff/diff"
	"github.com/gdamore/tcell/v2"
)

func TestRenderMarkdownDiffToggle(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	app := New(changeset.Options{
		Mode:         changeset.ModeUnified,
		ShowSidebar:  false,
		LineNumbers:  true,
		HunkHeaders:  true,
		TabWidth:     4,
		Theme:        "github-dark-default",
		PersistPrefs: true,
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 24)
	app.screen = sim
	app.width, app.height = 120, 24

	patch := []byte(`diff --git a/README.md b/README.md
--- /dev/null
+++ b/README.md
@@ -0,0 +1,8 @@
+# Heading One
+- A **vnode** with ` + "`ObjectStore`" + `
+- [x] Done task
+- [ ] Open task
+> Quoted note
+<summary>Details</summary>
+See [docs](https://example.com/docs)
+---
`)
	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusAdded, Added: 8}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))

	// Off by default: raw Markdown markers visible.
	app.render()
	raw := readSimScreen(sim, 120, 24)
	if !strings.Contains(raw, "# Heading One") || !strings.Contains(raw, "**vnode**") {
		t.Fatalf("expected raw markdown markers when disabled, got:\n%s", raw)
	}

	// Press 'P' to enable Render markdown.
	app.handleKey(context.Background(), tcell.NewEventKey(tcell.KeyRune, 'P', tcell.ModNone))
	if !app.opts.RenderMarkdown {
		t.Fatalf("expected 'P' to enable RenderMarkdown")
	}
	app.render()
	rendered := readSimScreen(sim, 120, 24)
	for _, want := range []string{"Heading One", "• A vnode with ObjectStore", "☑ Done task", "☐ Open task", "│ Quoted note", "▸ Details", "See docs", "────"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in rendered markdown frame, got:\n%s", want, rendered)
		}
	}
	for _, hide := range []string{"**vnode**", "`ObjectStore`", "<summary>", "https://example.com/docs"} {
		if strings.Contains(rendered, hide) {
			t.Fatalf("expected raw marker %q hidden in rendered markdown frame, got:\n%s", hide, rendered)
		}
	}
	// Clickable link hit must still be registered for 'docs'.
	foundLink := false
	for _, lh := range app.linkHits {
		if lh.url == "https://example.com/docs" {
			foundLink = true
			break
		}
	}
	if !foundLink {
		t.Fatalf("expected clickable URL preserved on rendered link label, got linkHits=%+v", app.linkHits)
	}

	// Persisted in preferences.json.
	prefs := config.LoadPreferencesFrom(filepath.Join(config.UserStateDir(), "gdiff", "preferences.json"))
	if prefs.RenderMarkdown == nil || !*prefs.RenderMarkdown {
		t.Fatalf("expected RenderMarkdown persisted true, got %+v", prefs.RenderMarkdown)
	}

	// Table rows render inline links/code cleanly and align columns + separator.
	tableLines := []string{
		"| Package | What it holds |",
		"|---|---|",
		"| [`state/`](state/) | vnode routing |",
		"| [`transport/`](transport/) | length-prefixed |",
	}
	pal := defaultPaletteForTest()
	hdr, _, _ := renderMarkdownTableLineWithContext(tableLines, 0, pal)
	sep, _, _ := renderMarkdownTableLineWithContext(tableLines, 1, pal)
	row1, _, _ := renderMarkdownTableLineWithContext(tableLines, 2, pal)
	row2, _, _ := renderMarkdownTableLineWithContext(tableLines, 3, pal)
	if strings.Contains(row1, "`") || strings.Contains(row1, "(state/)") || !strings.Contains(row1, "state/") {
		t.Fatalf("expected inline link+code stripped cleanly in table row, got %q", row1)
	}
	if !strings.HasPrefix(sep, "├") || !strings.Contains(sep, "┼") || !strings.HasSuffix(sep, "┤") {
		t.Fatalf("expected box-drawing table separator, got %q", sep)
	}
	// All 4 rows must have matching visual pipe positions!
	pipePos := func(s string) string {
		var out []int
		col := 0
		for _, r := range s {
			if r == '│' || r == '├' || r == '┼' || r == '┤' {
				out = append(out, col)
			}
			col++
		}
		var b strings.Builder
		for _, p := range out {
			b.WriteByte(byte(p))
		}
		return b.String()
	}
	wantPipes := pipePos(hdr)
	for name, ln := range map[string]string{"sep": sep, "row1": row1, "row2": row2} {
		if got := pipePos(ln); got != wantPipes {
			t.Fatalf("table %s pipe alignment mismatch:\nhdr:  %q\n%s: %q", name, hdr, name, ln)
		}
	}

	// Nested backticks inside bold/italic/headings strip markers and preserve String color.
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"**bold `code` here**", "bold code here"},
		{"*italic `fn()` here*", "italic fn() here"},
		{"# Title with `Vnode`", "▍ Title with Vnode"},
		{"Use ``a`b`` inline", "Use a`b inline"},
	} {
		out, spans, _ := renderMarkdownLine(tc.in, pal)
		if out != tc.want {
			t.Fatalf("renderMarkdownLine(%q) = %q, want %q", tc.in, out, tc.want)
		}
		sawCodeColor := false
		for _, sp := range spans {
			if sp.FG == pal.Type {
				sawCodeColor = true
				break
			}
		}
		if !sawCodeColor {
			t.Fatalf("expected inline code color %v in spans for %q: %+v", pal.Type, tc.in, spans)
		}
	}

	// <details>, <details open>, </details>, and <summary> with attributes & inline markdown.
	if out, _, _ := renderMarkdownLine("<details>", pal); out != "─── details ───" {
		t.Fatalf("expected <details> rule, got %q", out)
	}
	if out, _, _ := renderMarkdownLine("<details open>", pal); out != "─── details ───" {
		t.Fatalf("expected <details open> rule, got %q", out)
	}
	if out, _, _ := renderMarkdownLine("</details>", pal); out != "───────────────" {
		t.Fatalf("expected </details> closing rule, got %q", out)
	}
	if out, _, _ := renderMarkdownLine("<summary class=\"x\">Changelog with `code`</summary>", pal); out != "▸ Changelog with code" {
		t.Fatalf("expected <summary> inline markdown rendered cleanly, got %q", out)
	}
}

func TestRenderedMarkdownShowsWordDiffPills(t *testing.T) {
	app := New(changeset.Options{
		Mode:           changeset.ModeUnified,
		ShowSidebar:    false,
		LineNumbers:    true,
		HunkHeaders:    true,
		RenderMarkdown: true,
		TabWidth:       4,
		Theme:          "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(100, 12)
	app.screen = sim
	app.width, app.height = 100, 12

	patch := []byte("diff --git a/README.md b/README.md\n" +
		"--- a/README.md\n+++ b/README.md\n" +
		"@@ -2700,1 +2708,1 @@\n" +
		"-25 packages import it, most heavily [`cmd/server`](cmd/server)\n" +
		"+27 packages import it, most heavily [`cmd/server`](cmd/server)\n")
	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render()

	// Find rendered "25" and "27" cells and assert they carry DelStrongBG / AddStrongBG + bright FG.
	var gotDelPill, gotAddPill bool
	for y := 0; y < 12; y++ {
		for x := 0; x < 99; x++ {
			r0, _, st, _ := sim.GetContent(x, y)
			r1, _, _, _ := sim.GetContent(x+1, y)
			fg, bg, _ := st.Decompose()
			if r0 == '2' && r1 == '5' && bg == app.theme.DelStrongBG && fg == app.wordDiffFG() {
				gotDelPill = true
			}
			if r0 == '2' && r1 == '7' && bg == app.theme.AddStrongBG && fg == app.wordDiffFG() {
				gotAddPill = true
			}
		}
	}
	if !gotDelPill || !gotAddPill {
		t.Fatalf("expected word-diff pills on rendered markdown (del=%v add=%v)\n%s", gotDelPill, gotAddPill, readSimScreen(sim, 100, 12))
	}
}

func TestRenderedMarkdownTableShowsPerCellWordDiffPills(t *testing.T) {
	patch := []byte("diff --git a/NOTES.md b/NOTES.md\n" +
		"--- a/NOTES.md\n+++ b/NOTES.md\n" +
		"@@ -66,3 +67,3 @@\n" +
		" | `core/plan` | Backend-agnostic execution graph (`Graph`, `Builder`, `BuildGraph`) | No |\n" +
		"-| `core/gpu` | Model-agnostic NVIDIA GPU runtime blocks (mixed-quant `Linear`, `UploadQ8`, 2-bit `EnableScreen2Bit`) | No |\n" +
		"+| `core/gpu` | Model-agnostic GPU runtime blocks (mixed-quant `Linear`, `UploadQ8`, 1-bit QuantHead `PackScreen1Bit*`, 2-bit `EnableScreen2Bit`) | No |\n")
	e := changeset.FileEntry{Index: 0, Path: "NOTES.md", Status: changeset.StatusModified, Added: 1, Deleted: 1}

	for _, mode := range []changeset.DiffMode{changeset.ModeUnified, changeset.ModeSplit} {
		t.Run(mode.String(), func(t *testing.T) {
			app := New(changeset.Options{
				Mode:           mode,
				ShowSidebar:    false,
				LineNumbers:    true,
				HunkHeaders:    true,
				RenderMarkdown: true,
				TabWidth:       4,
				Theme:          "github-light-default",
			})
			sim := tcell.NewSimulationScreen("UTF-8")
			if err := sim.Init(); err != nil {
				t.Fatal(err)
			}
			defer sim.Fini()
			sim.SetSize(220, 14)
			app.screen = sim
			app.width, app.height = 220, 14
			app.applyEntries([]changeset.FileEntry{e})
			app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
			app.render()

			findCellX := func(y int, needle string) int {
				nr := []rune(needle)
				for x := 0; x+len(nr) <= 220; x++ {
					ok := true
					for k, want := range nr {
						got, _, _, _ := sim.GetContent(x+k, y)
						if got != want {
							ok = false
							break
						}
					}
					if ok {
						return x
					}
				}
				return -1
			}

			var gotNVIDIAPill, gotQuantHeadPill, spuriousModelPill, spuriousPadPill bool
			for y := range 14 {
				if x := findCellX(y, "NVIDIA"); x >= 0 {
					_, _, st, _ := sim.GetContent(x, y)
					_, bg, _ := st.Decompose()
					if bg == app.theme.DelStrongBG {
						gotNVIDIAPill = true
					}
					if mx := findCellX(y, "Model"); mx >= 0 {
						_, _, mst, _ := sim.GetContent(mx, y)
						_, mbg, _ := mst.Decompose()
						if mbg == app.theme.DelStrongBG {
							spuriousModelPill = true
						}
					}
					// Padding spaces right before the final column border " │ No" must NOT carry DelStrongBG.
					if nx := findCellX(y, "  │ No"); nx >= 0 {
						_, _, pst, _ := sim.GetContent(nx, y)
						_, pbg, _ := pst.Decompose()
						if pbg == app.theme.DelStrongBG {
							spuriousPadPill = true
						}
					}
				}
				if x := findCellX(y, "QuantHead"); x >= 0 {
					_, _, st, _ := sim.GetContent(x, y)
					_, bg, _ := st.Decompose()
					if bg == app.theme.AddStrongBG {
						gotQuantHeadPill = true
					}
				}
			}
			if !gotNVIDIAPill || !gotQuantHeadPill {
				t.Fatalf("expected word-diff pills on Markdown table row (NVIDIA=%v QuantHead=%v)\n%s",
					gotNVIDIAPill, gotQuantHeadPill, readSimScreen(sim, 220, 14))
			}
			if spuriousModelPill || spuriousPadPill {
				t.Fatalf("unexpected strong pill on unchanged prefix (%v) or table padding (%v)",
					spuriousModelPill, spuriousPadPill)
			}
		})
	}
}

func TestRenderedMarkdownECSReadmeFixes(t *testing.T) {
	app := New(changeset.Options{
		Mode:            changeset.ModeUnified,
		ShowSidebar:     false,
		LineNumbers:     true,
		HunkHeaders:     true,
		RenderMarkdown:  true,
		ShowWhitespaces: true, // 'ws' mode ON must NOT draw '·' inside rendered Markdown or break link underlines!
		TabWidth:        4,
		Theme:           "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 32)
	app.screen = sim
	app.width, app.height = 130, 32

	mdDoc := strings.Join([]string{
		`# cep/pattern/ecs — every "A, then some Bs, then C" match`,
		``,
		`<details>`,
		`<summary>New to this algorithm? How the shared graph works</summary>`,
		``,
		`- The structure is the **enumerable compact set** of`,
		`  [CORE, a complex event](https://arxiv.org/abs/2111.04635). A node is either *an event added to every`,
		`  match below it* or *the union of two sets of matches*.`,
		`- **Enumeration:** _n_ Bs in pkg_cep_pattern_ecs.`,
		`  exponential.`,
		``,
		`</details>`,
		``,
		"```go",
		`val := *ptr * 2 // # keep code intact`,
		"```",
	}, "\n")

	var patch strings.Builder
	lines := strings.Split(mdDoc, "\n")
	patch.WriteString("diff --git a/README.md b/README.md\n--- /dev/null\n+++ b/README.md\n")
	patch.WriteString("@@ -0,0 +1," + itoa(len(lines)) + " @@\n")
	for _, l := range lines {
		patch.WriteString("+" + l + "\n")
	}

	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusAdded, Added: len(lines)}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patch.String()), e))
	app.render()

	screenText := readSimScreen(sim, 130, 32)

	// 1) Multi-line italic "*an event added to every\n  match below it*" must strip '*' on BOTH lines!
	if strings.Contains(screenText, "it*") || strings.Contains(screenText, "*an event") {
		t.Fatalf("multi-line italic leaked raw '*' marker:\n%s", screenText)
	}
	// 2) Underscore italic "_n_" must strip '_' while preserving snake_case "pkg_cep_pattern_ecs"!
	if strings.Contains(screenText, "_n_") || !strings.Contains(screenText, "pkg_cep_pattern_ecs") {
		t.Fatalf("underscore italic or snake_case identifier rendered wrong:\n%s", screenText)
	}
	// 3) Go fenced code block must preserve "*ptr * 2" and "# keep code intact" verbatim!
	if !strings.Contains(screenText, "val := *ptr * 2 // # keep code intact") {
		t.Fatalf("fenced Go code block inside Markdown was mangled:\n%s", screenText)
	}
	// 4) ShowWhitespaces ('ws') must NOT draw '·' middle-dot markers in rendered Markdown diff rows!
	diffEndY := app.height - 1 - app.commitPromptBarHeight()
	for y := topBodyY; y < diffEndY; y++ {
		if row := readSimRow(sim, y, 130); strings.Contains(row, "·") {
			t.Fatalf("ShowWhitespaces polluted rendered Markdown row %d with '·' dots: %q\n%s", y, row, screenText)
		}
	}

	findRow := func(sub string) int {
		for y := range 32 {
			r := readSimRow(sim, y, 130)
			if strings.Contains(r, sub) {
				return y
			}
		}
		return -1
	}
	findCol := func(y int, needle string) int {
		nr := []rune(needle)
		for x := 0; x+len(nr) <= 130; x++ {
			ok := true
			for k, want := range nr {
				got, _, _, _ := sim.GetContent(x+k, y)
				if got != want {
					ok = false
					break
				}
			}
			if ok {
				return x
			}
		}
		return -1
	}

	// 5) H1 heading must NOT be underlined (underlines are reserved for links).
	h1Row := findRow("cep/pattern/ecs")
	if h1Row < 0 {
		t.Fatalf("missing H1 row:\n%s", screenText)
	}
	h1Col := findCol(h1Row, "cep/pattern/ecs")
	_, _, h1St, _ := sim.GetContent(h1Col, h1Row)
	if h1St.GetUnderlineStyle() != tcell.UnderlineStyleNone {
		t.Fatalf("H1 heading text should not be underlined")
	}

	// 6) Link "[CORE, a complex event](...)" must keep continuous underline across spaces too!
	linkRow := findRow("CORE, a complex event")
	if linkRow < 0 {
		t.Fatalf("missing link row:\n%s", screenText)
	}
	linkCol := findCol(linkRow, "CORE, a complex")
	for off := range len("CORE, a complex") {
		_, _, lst, _ := sim.GetContent(linkCol+off, linkRow)
		if lst.GetUnderlineStyle() == tcell.UnderlineStyleNone {
			t.Fatalf("expected continuous underline across link text (broken at offset %d)", off)
		}
	}

	// 7) Wrapped second line "match below it" must carry Italic attribute!
	wrapRow := findRow("match below it")
	wrapCol := findCol(wrapRow, "match")
	_, _, wrapSt, _ := sim.GetContent(wrapCol, wrapRow)
	_, _, wrapAttr := wrapSt.Decompose()
	if wrapAttr&tcell.AttrItalic == 0 {
		t.Fatalf("expected wrapped multi-line italic span 'match below it' to have AttrItalic")
	}

	// 8) End of <details> block: no blank row between "exponential." and closing "+ ───────────────"!
	expRow := findRow("exponential.")
	closeRow := findRow("+ ───────────────")
	if expRow < 0 || closeRow != expRow+1 {
		t.Fatalf("expected closing </details> rule immediately below 'exponential.' (expRow=%d closeRow=%d):\n%s",
			expRow, closeRow, screenText)
	}
}

func TestMarkdownMidFenceHunkRendersTrailingInlineCode(t *testing.T) {
	pal := paletteFromTheme(New(changeset.Options{}).theme)
	lines := []string{
		"      fzf --preview 'chafa --view-size ${FZF_PREVIEW_COLUMNS}'",
		"      ```",
		"- `wait` now groups updates",
		"- Fixed `nth` for CTRL-R",
	}
	got := renderMarkdownStream(lines, pal, nil)
	if len(got) != len(lines) {
		t.Fatalf("expected %d rendered lines, got %d", len(lines), len(got))
	}
	// Trailing bullet lines after the closing fence must render inline code without backticks.
	if strings.Contains(got[2].text, "`") {
		t.Fatalf("expected backticks stripped after closing fence, got %q", got[2].text)
	}
	if !strings.Contains(got[2].text, "• wait now groups updates") {
		t.Fatalf("expected rendered bullet + inline code, got %q", got[2].text)
	}
	if strings.Contains(got[3].text, "`") || !strings.Contains(got[3].text, "• Fixed nth for CTRL-R") {
		t.Fatalf("expected rendered bullet + inline code on line 3, got %q", got[3].text)
	}

	// Negative case: a hunk opening a tagged fence (```go) with no closing marker
	// must stay in code mode instead of treating the opening marker as a closer.
	tagged := []string{
		"```go",
		"- not a bullet",
		"x := `raw`",
	}
	gotTagged := renderMarkdownStream(tagged, pal, nil)
	if strings.Contains(gotTagged[1].text, "•") || !strings.Contains(gotTagged[2].text, "`raw`") {
		t.Fatalf("expected tagged opening fence to keep subsequent lines as raw code, got %+v", gotTagged)
	}
}

func TestMarkdownFenceClosingLineMatchesOpeningWidth(t *testing.T) {
	pal := paletteFromTheme(New(changeset.Options{}).theme)
	for _, lang := range []string{"go", "json", "typescript", ""} {
		lines := []string{"```" + lang, "body", "```"}
		got := renderMarkdownStream(lines, pal, nil)
		topW := textDisplayWidth(got[0].text)
		botW := textDisplayWidth(got[2].text)
		if topW != botW {
			t.Fatalf("fence lang=%q: top=%q (%d) bottom=%q (%d) widths differ", lang, got[0].text, topW, got[2].text, botW)
		}
	}
	// Indented fenced block preserves indent and matches rule width (not including indent).
	ind := []string{"  ```json", `  {"a": 1}`, "  ```"}
	gotInd := renderMarkdownStream(ind, pal, nil)
	if gotInd[2].text != "  "+strings.Repeat("─", textDisplayWidth("─── json ───")) {
		t.Fatalf("indented json closing fence = %q, want %q", gotInd[2].text, "  "+strings.Repeat("─", textDisplayWidth("─── json ───")))
	}
}

func TestRenderedMarkdownTableDeletedRowColumnAlignmentAndKeyedWordDiff(t *testing.T) {
	patch := []byte(strings.Join([]string{
		"diff --git a/WAVE.md b/WAVE.md",
		"--- a/WAVE.md",
		"+++ b/WAVE.md",
		"@@ -4,6 +4,11 @@",
		" | HTSGW | 3 | m | Significant wave height |",
		"-| WVDIR | 4 | deg | Wave direction |",
		"-| WVPER | 6 | s | Mean wave period |",
		"+| WVDIR | 4 | deg | Wind-wave direction (not decoded) |",
		"+| WVHGT | 5 | m | Wind-wave height (not decoded) |",
		"+| WVPER | 6 | s | Wind-wave mean period (not decoded) |",
		" | SWELL | 8 | m | Swell height |",
		" | SWDIR | 7 | deg | Swell direction |",
		" | SWPER | 9 | s | Swell period |",
		"+| DIRPW | 10 | deg | Primary wave direction; used when WWSDIR is absent (GFS-Wave) |",
		"+| PERPW | 11 | s | Primary wave period; used when MWSPER is absent (GFS-Wave) |",
		"+| WWSDIR | 14 | deg | Direction of combined wind waves and swell |",
		"+| MWSPER | 15 | s | Mean period of combined wind waves and swell |",
		"@@ -30,2 +35,2 @@",
		" | WIND | 1 | m/s | Wind speed |",
		"-| GUST | 2 | m/s | Gust |",
		"+| GUST | 2 | m/s | Surface wind gust |",
		"",
	}, "\n"))
	e := changeset.FileEntry{Index: 0, Path: "WAVE.md", Status: changeset.StatusModified, Added: 8, Deleted: 3}

	app := New(changeset.Options{
		Mode:           changeset.ModeUnified,
		ShowSidebar:    false,
		LineNumbers:    true,
		HunkHeaders:    true,
		RenderMarkdown: true,
		TabWidth:       4,
		Theme:          "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(140, 28)
	app.screen = sim
	app.width, app.height = 140, 28
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	// Expand one context table row in the middle gap between Hunk 0 and Hunk 1 too.
	app.slots[0].expandedGaps = map[int]gapState{
		1: {topLines: []string{"| PRES | 12 | Pa | Surface pressure |"}},
	}
	app.layout.rebuild(app.slots, false, true)
	app.render()

	pipeColsAtRow := func(y int) []int {
		var cols []int
		for x := range 140 {
			r, _, _, _ := sim.GetContent(x, y)
			if r == '│' {
				cols = append(cols, x)
			}
		}
		return cols
	}

	var refPipes []int
	tableRowsChecked := 0
	var gotDelMeanPill, gotAddWVPERPill, spuriousWVHGTPill bool
	for y := topBodyY; y < 27; y++ {
		rowStr := readSimRow(sim, y, 140)
		if !strings.Contains(rowStr, "│") || strings.Contains(rowStr, "───") {
			continue
		}
		pipes := pipeColsAtRow(y)
		if len(pipes) < 5 {
			continue
		}
		tableRowsChecked++
		if refPipes == nil {
			refPipes = pipes
		} else {
			if len(pipes) != len(refPipes) {
				t.Fatalf("row %d pipe count %v != ref %v\nrow=%q", y, pipes, refPipes, rowStr)
			}
			for i := range pipes {
				if pipes[i] != refPipes[i] {
					t.Fatalf("row %d pipe[%d] at col %d != ref col %d (all=%v vs %v)\nrow=%q\nscreen:\n%s",
						y, i, pipes[i], refPipes[i], pipes, refPipes, rowStr, readSimScreen(sim, 140, 28))
				}
			}
		}
		if idx := strings.Index(rowStr, "Mean wave period"); idx >= 0 {
			x := len([]rune(rowStr[:idx]))
			_, _, st, _ := sim.GetContent(x, y)
			_, bg, _ := st.Decompose()
			if bg == app.theme.DelStrongBG {
				gotDelMeanPill = true
			}
		}
		if idx := strings.Index(rowStr, "Wind-wave mean period"); idx >= 0 {
			x := len([]rune(rowStr[:idx]))
			_, _, st, _ := sim.GetContent(x, y)
			_, bg, _ := st.Decompose()
			if bg == app.theme.AddStrongBG {
				gotAddWVPERPill = true
			}
		}
		if strings.Contains(rowStr, "WVHGT") {
			for x := range 140 {
				_, _, st, _ := sim.GetContent(x, y)
				_, bg, _ := st.Decompose()
				if bg == app.theme.AddStrongBG {
					spuriousWVHGTPill = true
				}
			}
		}
	}
	if tableRowsChecked < 15 {
		t.Fatalf("expected >=15 aligned table rows (context, deleted, added, expanded, second hunk), checked %d\n%s",
			tableRowsChecked, readSimScreen(sim, 140, 28))
	}
	if !gotDelMeanPill || !gotAddWVPERPill || spuriousWVHGTPill {
		t.Fatalf("expected keyed WVPER word-diff pills without WVHGT false pill (delMean=%v addWVPER=%v wvhgtSpurious=%v)\n%s",
			gotDelMeanPill, gotAddWVPERPill, spuriousWVHGTPill, readSimScreen(sim, 140, 28))
	}
}
