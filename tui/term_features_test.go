package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestDetectTermCaps(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "/usr/share/ghostty")
	t.Setenv("TERM", "xterm-ghostty")
	t.Setenv("GDIFF_NO_OSC8", "")
	t.Setenv("GDIFF_NO_UNDERCURL", "")
	t.Setenv("GDIFF_NO_PROGRESS", "")
	t.Setenv("GDIFF_NO_TITLE", "")
	t.Setenv("GDIFF_NO_KITTY_GRAPHICS", "")
	t.Setenv("GDIFF_NO_MOUSE_CURSOR", "")
	c := detectTermCaps()
	if !c.OSC8 || !c.Undercurl || !c.ProgressBar || !c.WindowTitle || !c.KittyGraphics || !c.MouseCursor {
		t.Fatalf("expected all Ghostty caps enabled, got %+v", c)
	}

	t.Setenv("GDIFF_NO_OSC8", "1")
	t.Setenv("GDIFF_NO_KITTY_GRAPHICS", "1")
	t.Setenv("GDIFF_NO_MOUSE_CURSOR", "1")
	c2 := detectTermCaps()
	if c2.OSC8 || c2.KittyGraphics || c2.MouseCursor || !c2.Undercurl {
		t.Fatalf("expected env opt-outs respected, got %+v", c2)
	}

	t.Setenv("GDIFF_NO_MOUSE_CURSOR", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("WEZTERM_EXECUTABLE", "")
	t.Setenv("WT_SESSION", "")
	t.Setenv("TERM", "dumb")
	c3 := detectTermCaps()
	if c3.OSC8 || c3.Undercurl || c3.ProgressBar || c3.WindowTitle || c3.KittyGraphics || c3.MouseCursor {
		t.Fatalf("expected all caps disabled on dumb terminal, got %+v", c3)
	}
}

func TestFastScreenGhosttyProtocols(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(80, 16)

	var buf bytes.Buffer
	fs := newFastScreen(sim, &buf)
	fs.useRaw = true

	app := New(changeset.Options{
		Mode:           changeset.ModeUnified,
		ShowSidebar:    false,
		LineNumbers:    true,
		HunkHeaders:    true,
		RenderMarkdown: true,
		Label:          "origin/main\x1b]0;pwn\x07",
		Theme:          "github-dark-default",
	})
	app.termCaps = termCaps{
		OSC8:          true,
		Undercurl:     true,
		ProgressBar:   true,
		WindowTitle:   true,
		KittyGraphics: true,
	}
	app.screen = fs
	app.width, app.height = 80, 16

	patch := []byte("diff --git a/README.md b/README.md\n" +
		"--- a/README.md\n+++ b/README.md\n" +
		"@@ -1,1 +1,1 @@\n" +
		"-See [docs](https://example.com/old)\n" +
		"+See [docs](https://example.com/new)\n")
	e := changeset.FileEntry{Index: 0, Path: "README.md", Status: changeset.StatusModified, Added: 1, Deleted: 1}
	app.applyEntries([]changeset.FileEntry{e})
	app.notes = []changeset.Note{{FilePath: "README.md", Side: "new", Line: 1, Kind: "error", Summary: "check link"}}
	app.render() // before patch load -> progress 0%
	app.onPatchLoaded(0, diff.ParseSingleFile(patch, e))
	app.render() // loaded 1/1 -> progress cleared

	out := buf.String()
	// OSC 2 title sanitized (raw ESC/BEL stripped from label).
	if !strings.Contains(out, "\x1b]2;gdiff · origin/main]0;pwn (1 file)\x07") {
		t.Fatalf("expected sanitized OSC 2 title, got %q", out)
	}
	// OSC 9;4 progress bar shown at 0% then cleared.
	if !strings.Contains(out, "\x1b]9;4;1;0\x07") || !strings.Contains(out, "\x1b]9;4;0\x07") {
		t.Fatalf("expected OSC 9;4 progress start and clear, got %q", out)
	}
	// OSC 8 hyperlink emitted for rendered Markdown link and closed.
	if !strings.Contains(out, "\x1b]8;;https://example.com/new\x07") || !strings.Contains(out, "\x1b]8;;\x07") {
		t.Fatalf("expected OSC 8 hyperlink open/close, got %q", out)
	}
	// Undercurl (4:3) + colored underline (58;2;248;81;73 = DelFG) for error note line.
	if !strings.Contains(out, ";4:3") || !strings.Contains(out, ";58;2;248;81;73") {
		t.Fatalf("expected colored curly underline for error note, got %q", out)
	}

	// Steady second frame emits zero redundant OSC 2 / OSC 9;4 sequences.
	buf.Reset()
	app.render()
	steady := buf.String()
	if strings.Contains(steady, "\x1b]2;") || strings.Contains(steady, "\x1b]9;4;") {
		t.Fatalf("expected no redundant OSC 2 / 9;4 on steady frame, got %q", steady)
	}

	// Kitty Graphics Protocol inline PNG preview + Fini cleanup.
	tmpDir := t.TempDir()
	pngPath := filepath.Join(tmpDir, "shot.png")
	fakePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0x42}, 32)...)
	if err := os.WriteFile(pngPath, fakePNG, 0o600); err != nil {
		t.Fatal(err)
	}
	app.opts.RepoDir = tmpDir
	pe := changeset.FileEntry{Index: 0, Path: "shot.png", Status: changeset.StatusAdded, Binary: true}
	app.applyEntries([]changeset.FileEntry{pe})
	app.onPatchLoaded(0, changeset.FileDiff{Loaded: true, Binary: true, Entry: pe})
	buf.Reset()
	app.render()
	if !strings.Contains(buf.String(), "\x1b_Ga=T,f=100,t=d,q=2,i=1,") {
		t.Fatalf("expected Kitty PNG placement escape, got %q", buf.String())
	}

	// Fini clears OSC 8, OSC 9;4, Kitty image, and OSC 2 title cleanly.
	buf.Reset()
	fs.Fini()
	fin := buf.String()
	for _, want := range []string{"\x1b]8;;\x07", "\x1b]9;4;0\x07", "\x1b_Ga=d,d=i,i=1,q=2\x1b\\", "\x1b]2;\x07"} {
		if !strings.Contains(fin, want) {
			t.Fatalf("expected cleanup sequence %q in Fini(), got %q", want, fin)
		}
	}
}

func TestEncodeKittyPNGChunking(t *testing.T) {
	big := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0xab}, 6000)...)
	encoded := string(encodeKittyPNG(nil, big, 40, 10, 7))
	if !strings.Contains(encoded, "m=1;") || !strings.Contains(encoded, "m=0;") {
		t.Fatalf("expected multi-chunk Kitty PNG encoding with m=1 and m=0")
	}
}

func TestOSC22MouseCursorShapesAcrossZonesAndFiniReset(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	t.Setenv("TERM", "xterm-ghostty")
	t.Setenv("GDIFF_NO_MOUSE_CURSOR", "")

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	sim.SetSize(120, 20)

	var buf bytes.Buffer
	fs := newFastScreen(sim, &buf)
	fs.useRaw = true

	app := New(changeset.Options{
		Mode:           changeset.ModeUnified,
		ShowSidebar:    true,
		LineNumbers:    true,
		HunkHeaders:    true,
		RenderMarkdown: false,
		Theme:          "github-dark-default",
	})
	app.screen = fs
	app.width, app.height = 120, 20

	var patchBuilder strings.Builder
	patchBuilder.WriteString("diff --git a/doc.go b/doc.go\n--- a/doc.go\n+++ b/doc.go\n@@ -10,3 +10,25 @@\n context\n")
	patchBuilder.WriteString("+see https://example.com/spec for details\n")
	for i := 0; i < 23; i++ {
		patchBuilder.WriteString("+line := 1\n")
	}
	e := changeset.FileEntry{Index: 0, Path: "doc.go", Status: changeset.StatusModified, Added: 24}
	app.applyEntries([]changeset.FileEntry{e})
	app.onPatchLoaded(0, diff.ParseSingleFile([]byte(patchBuilder.String()), e))
	app.render()
	buf.Reset()

	// 1) Hover top "View" menu button -> pointer hand.
	app.handleMouse(tcell.NewEventMouse(3, 0, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;pointer\x07" {
		t.Fatalf("expected menu hover to emit OSC 22 pointer, got %q", got)
	}

	// 2) Hover 1 cell over inside same "View" button -> deduplicated (0 bytes emitted).
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(4, 0, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "" {
		t.Fatalf("expected same-zone hover to emit 0 bytes, got %q", got)
	}

	// 3) Hover diff line-number gutter -> default arrow.
	_, _, diffX, diffW := app.sidebarBounds(120)
	if len(app.codeRows) == 0 {
		t.Fatalf("expected rendered codeRows")
	}
	codeRow := app.codeRows[0]
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(diffX+2, codeRow.y, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;default\x07" {
		t.Fatalf("expected gutter hover to emit OSC 22 default, got %q", got)
	}

	// 4) Hover diff code text -> text I-beam.
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(codeRow.startX+1, codeRow.y, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;text\x07" {
		t.Fatalf("expected code text hover to emit OSC 22 text, got %q", got)
	}

	// 5) Hover inline URL link inside diff code -> pointer hand.
	if len(app.linkHits) == 0 {
		t.Fatalf("expected rendered linkHit")
	}
	lh := app.linkHits[0]
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(lh.startX+2, lh.y, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;pointer\x07" {
		t.Fatalf("expected URL hover to emit OSC 22 pointer, got %q", got)
	}

	// 6) Hover vertical scrollbar -> grab, and Button1 drag -> grabbing.
	sbX := diffX + diffW - 1
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(sbX, app.diffTopY()+2, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;grab\x07" {
		t.Fatalf("expected scrollbar hover to emit OSC 22 grab, got %q", got)
	}
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(sbX, app.diffTopY()+2, tcell.Button1, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;grabbing\x07" {
		t.Fatalf("expected scrollbar drag to emit OSC 22 grabbing, got %q", got)
	}
	app.handleMouse(tcell.NewEventMouse(sbX, app.diffTopY()+2, tcell.ButtonNone, tcell.ModNone))

	// 7) Hover collapsed gap bar -> pointer hand.
	if len(app.gapHits) == 0 {
		t.Fatalf("expected rendered gapHit")
	}
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(diffX+3, app.gapHits[0].y, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;pointer\x07" {
		t.Fatalf("expected collapsed gap bar hover to emit OSC 22 pointer, got %q", got)
	}

	// 8) Hover permanent agent prompt input bar -> text I-beam.
	promptInputY := app.height - 1 - app.commitPromptBarHeight() + 1
	buf.Reset()
	app.handleMouse(tcell.NewEventMouse(50, promptInputY, tcell.ButtonNone, tcell.ModNone))
	if got := buf.String(); got != "\x1b]22;text\x07" {
		t.Fatalf("expected agent prompt bar hover to emit OSC 22 text, got %q", got)
	}

	// 9) Fini() resets OSC 22 back to terminal default ("\x1b]22;\x07").
	buf.Reset()
	fs.Fini()
	if !strings.Contains(buf.String(), "\x1b]22;\x07") {
		t.Fatalf("expected Fini() to reset OSC 22 cursor shape, got %q", buf.String())
	}
}

func FuzzTermFeatures(f *testing.F) {
	f.Add("hello\x1b]2;bad\x07\x9b31m", 50, uint32(1))
	f.Add("https://example.com/\x00test", -5, uint32(99))
	f.Add("", 150, uint32(0))

	f.Fuzz(func(t *testing.T, s string, pct int, id uint32) {
		clean := sanitizeTermText(s)
		if strings.ToValidUTF8(s, "") == s && strings.ToValidUTF8(clean, "") != clean {
			t.Fatalf("sanitizeTermText corrupted valid UTF-8 %q into %q", s, clean)
		}
		for _, r := range clean {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
				t.Fatalf("sanitizeTermText leaked control rune U+%04X", r)
			}
		}
		_ = appendOSC2Title(nil, s)
		_ = appendOSC8(nil, s)
		_ = appendOSC94Progress(nil, pct)
		_ = appendKittyClearImage(nil, id)
	})
}

func TestFastScreenBlocksCellEscapeInjection(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(60, 4)

	var buf bytes.Buffer
	fs := newFastScreen(sim, &buf)
	fs.useRaw = true
	fs.PutStrStyled(0, 0, "// \x1b]52;c;cHduZWQ=\x07", tcell.StyleDefault)
	fs.SetContent(0, 1, '\x1b', []rune{'\x07', '\u009d'}, tcell.StyleDefault)
	_, _ = fs.Put(0, 2, "\u009d52;c;cHduZWQ=\u009c", tcell.StyleDefault)
	fs.Show()

	out := buf.String()
	if strings.Contains(out, "\x1b]52;") || strings.Contains(out, "\x07") || strings.Contains(out, "\u009d") || strings.Contains(out, "\u009c") {
		t.Fatalf("fastScreen.Show leaked injected OSC/C1 control sequences into terminal stream: %q", out)
	}
}

func TestSanitizeTermTextPreservesUTF8AndBlocksC1(t *testing.T) {
	valid := "四 Û ś Л 😛 https://ja.wikipedia.org/wiki/四"
	if got := sanitizeTermText(valid); got != valid {
		t.Fatalf("sanitizeTermText(%q) = %q, want exact UTF-8 preserved", valid, got)
	}
	c1 := "https://example.com/\u009c\u009d52;c;pwn\u009c"
	got := sanitizeTermText(c1)
	if strings.ContainsRune(got, '\u009c') || strings.ContainsRune(got, '\u009d') {
		t.Fatalf("sanitizeTermText(%q) leaked UTF-8 C1 controls: %q", c1, got)
	}
}

func TestLoadSafePNGBlocksSymlinkEscape(t *testing.T) {
	repoDir := t.TempDir()
	outsideDir := t.TempDir()
	outsidePNG := filepath.Join(outsideDir, "secret.png")
	fakePNG := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0x42}, 32)...)
	if err := os.WriteFile(outsidePNG, fakePNG, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsidePNG, filepath.Join(repoDir, "leak.png")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	app := New(changeset.Options{RepoDir: repoDir})
	if data := app.loadSafePNG("leak.png"); data != nil {
		t.Fatalf("loadSafePNG followed symlink outside RepoDir (%d bytes), want nil", len(data))
	}
}

func TestOSC94ClearsWhenLazyFilesIdleAndCommitSplitScrollProgress(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 26)
	var buf bytes.Buffer
	fs := newFastScreen(sim, &buf)

	app := New(changeset.Options{
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	})
	app.termCaps = termCaps{ProgressBar: true}
	app.screen = fs
	app.width, app.height = 120, 26
	app.showCommitsSidebar = true

	// Build a 21-file commit where only the first 16 files are preloaded (like commitPreloadFiles=16)
	// and files 16..20 remain lazy on-demand while workers are idle.
	entries := make([]changeset.FileEntry, 21)
	diffs := make([]changeset.FileDiff, 16)
	lines := make([]changeset.DiffLine, 12)
	for li := range lines {
		lines[li] = changeset.DiffLine{Kind: changeset.LineAdd, NewNum: li + 1, Text: "line"}
	}
	for i := range entries {
		entries[i] = changeset.FileEntry{Index: i, Path: "pkg/f" + itoa(i) + ".go", Status: changeset.StatusModified, Added: 12}
		if i < len(diffs) {
			diffs[i] = changeset.FileDiff{
				Entry:  entries[i],
				Loaded: true,
				Hunks:  []changeset.Hunk{{Header: "@@ -1,0 +1,12 @@", OldStart: 1, NewStart: 1, NewCount: 12, Lines: lines}},
			}
		}
	}
	meta := git.CommitMeta{
		Hash:    strings.Repeat("b", 40),
		Short:   "b504890",
		Subject: "feat(weather): say the ocean current from the marine forecast",
		Body:    "Details about the commit.",
	}
	// First force an active load state so fastScreen sets OSC 9;4 determinate progress,
	// then apply the 16/21 idle-preloaded commit and verify OSC 9;4 clears immediately.
	app.applyEntries(entries[:1])
	app.render()
	if !strings.Contains(buf.String(), "\x1b]9;4;1;0\x07") {
		t.Fatalf("expected initial active load OSC 9;4 progress, got %q", buf.String())
	}
	buf.Reset()
	app.applyLoadedCommit(meta, entries, diffs)
	app.render()
	if !strings.Contains(buf.String(), "\x1b]9;4;0\x07") || strings.Contains(buf.String(), "\x1b]9;4;1;") {
		t.Fatalf("expected OSC 9;4 cleared when 16/21 preloaded files are idle, got %q", buf.String())
	}

	// Verify commit split scroll progress indicator:
	// 1) At scrollY=0: 0 Accent '─' cells on the split line.
	bx, by, bw, bh := app.commitHdrBox[0], app.commitHdrBox[1], app.commitHdrBox[2], app.commitHdrBox[3]
	if bw <= 0 || bh < 3 {
		t.Fatalf("expected pinned commitHdrBox, got %+v", app.commitHdrBox)
	}
	splitY := by + bh - 1
	countSplitColors := func() (accentCount, borderCount int, gripMuted bool) {
		for x := bx; x < bx+bw; x++ {
			r, _, st, _ := fs.GetContent(x, splitY)
			fg, _, _ := st.Decompose()
			switch r {
			case '─':
				switch fg {
				case app.theme.Accent:
					accentCount++
				case app.theme.Border:
					borderCount++
				}
			case '↕':
				gripMuted = fg == app.theme.Muted
			}
		}
		return
	}

	acc0, brd0, grip0 := countSplitColors()
	if acc0 != 0 || brd0 == 0 || !grip0 {
		t.Fatalf("at scrollY=0 expected 0 Accent rules, >0 Border rules, and Muted grip; got acc=%d brd=%d grip=%v", acc0, brd0, grip0)
	}

	// 2) At 50% scroll: partial Accent fill on left, Border on right, Muted '↕' grip preserved.
	maxDiff := app.maxDiffScroll(app.bodyH())
	if maxDiff < 10 {
		t.Fatalf("expected scrollable commit diff (maxDiff >= 10), got %d", maxDiff)
	}
	app.scrollY = maxDiff / 2
	app.render()
	accMid, brdMid, gripMid := countSplitColors()
	if accMid < bw/4 || brdMid < bw/4 || !gripMid {
		t.Fatalf("at 50%% scroll expected mixed Accent/Border split progress with Muted grip; got acc=%d brd=%d bw=%d grip=%v",
			accMid, brdMid, bw, gripMid)
	}

	// 3) At 100% scroll (bottom): full Accent fill across split rules, Muted '↕' grip preserved.
	app.scrollY = maxDiff
	app.render()
	accEnd, brdEnd, gripEnd := countSplitColors()
	if accEnd == 0 || brdEnd != 0 || !gripEnd {
		t.Fatalf("at 100%% scroll expected full Accent split progress (brd=0) with Muted grip; got acc=%d brd=%d grip=%v",
			accEnd, brdEnd, gripEnd)
	}
}
