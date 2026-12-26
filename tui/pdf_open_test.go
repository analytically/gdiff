package tui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func TestDoubleClickPDFOpensDefaultViewerFromSidebarAndFileBar(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	pdfRel := filepath.Join("docs", "paper", "report.pdf")
	pdfAbs := filepath.Join(repo, pdfRel)
	if err := os.MkdirAll(filepath.Dir(pdfAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	pdfV1 := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Version (v1) >>\nendobj\n%%EOF\n")
	pdfV2 := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Version (v2-working) >>\nendobj\n%%EOF\n")
	if err := os.WriteFile(pdfAbs, pdfV1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "code.go"), []byte("package p\nvar X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun("Alice", "2026-01-01T00:00:00Z", "add", ".")
	gitRun("Alice", "2026-01-01T00:00:00Z", "commit", "-qm", "add initial pdf and code")

	// Working tree modifies both code.go and report.pdf.
	if err := os.WriteFile(filepath.Join(repo, "code.go"), []byte("package p\nvar X = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdfAbs, pdfV2, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
		Mode:        changeset.ModeUnified,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	}
	entries, err := git.LoadIndex(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	app := New(opts)
	var opened []string
	var openedData [][]byte
	app.openViewerFn = func(path string) error {
		opened = append(opened, path)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		openedData = append(openedData, b)
		return nil
	}
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(130, 28)
	app.screen = sim
	app.width, app.height = 130, 28
	app.runCtx = ctx
	app.applyEntries(entries)
	for i, e := range entries {
		app.onPatchLoaded(i, git.LoadFileDiff(ctx, opts, e))
	}
	app.render()

	findTextRow := func(xStart, xEnd int, substr string) int {
		for y := 0; y < 28; y++ {
			var sb strings.Builder
			for x := xStart; x < xEnd; x++ {
				r, _, _, _ := sim.GetContent(x, y)
				if r == 0 {
					r = ' '
				}
				sb.WriteRune(r)
			}
			if strings.Contains(sb.String(), substr) {
				return y
			}
		}
		return -1
	}

	sw := app.sidebarWidth()
	sbRowY := findTextRow(0, sw, "report.pdf")
	if sbRowY < 0 {
		t.Fatalf("could not find report.pdf in left sidebar:\n%s", readSimScreen(sim, 130, 28))
	}

	// 1. Single click in left sidebar selects/scrolls to PDF without launching viewer.
	app.handleMouse(tcell.NewEventMouse(4, sbRowY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(4, sbRowY, tcell.ButtonNone, tcell.ModNone))
	if len(opened) != 0 {
		t.Fatalf("single click in sidebar should not open PDF viewer, got %v", opened)
	}

	// 2. Second click within double-click window in left sidebar opens working-tree PDF.
	app.handleMouse(tcell.NewEventMouse(4, sbRowY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(4, sbRowY, tcell.ButtonNone, tcell.ModNone))
	if len(opened) != 1 || !bytes.Equal(openedData[0], pdfV2) {
		t.Fatalf("double-click in sidebar did not open working-tree PDF: opened=%v", opened)
	}

	// 3. Double-clicking non-PDF code.go in sidebar must NOT open PDF viewer.
	codeSbY := findTextRow(0, sw, "code.go")
	if codeSbY < 0 {
		t.Fatalf("could not find code.go in left sidebar")
	}
	app.handleMouse(tcell.NewEventMouse(4, codeSbY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(4, codeSbY, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(4, codeSbY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(4, codeSbY, tcell.ButtonNone, tcell.ModNone))
	if len(opened) != 1 {
		t.Fatalf("double-clicking code.go should not open PDF viewer, opened=%v", opened)
	}

	// 4. Double-clicking the "M docs/paper/report.pdf" diff file header bar opens PDF viewer.
	app.render()
	diffX := sw + 1
	fbRowY := findTextRow(diffX, 130, "report.pdf")
	if fbRowY < 0 {
		t.Fatalf("could not find report.pdf file bar in diff pane:\n%s", readSimScreen(sim, 130, 28))
	}
	clickX := diffX + 6
	app.handleMouse(tcell.NewEventMouse(clickX, fbRowY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, fbRowY, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, fbRowY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(clickX, fbRowY, tcell.ButtonNone, tcell.ModNone))
	if len(opened) != 2 || !bytes.Equal(openedData[1], pdfV2) {
		t.Fatalf("double-clicking diff file header bar did not open PDF: opened=%v", opened)
	}

	// 5. Commit Mode (SourceShow): double-clicking report.pdf file bar opens the committed v1 PDF snapshot!
	app.toggleCommitsSidebar()
	app.wg.Wait()
	for sim.HasPendingEvent() {
		switch e := sim.PollEvent().(type) {
		case *commitsLoadedEvent:
			app.handleCommitsLoaded(e)
		case *commitDiffLoadedEvent:
			if e.err == nil {
				app.applyLoadedCommit(e.meta, e.entries, e.diffs, e.totalLines...)
			}
		}
		app.wg.Wait()
	}
	app.render()
	commitFbY := findTextRow(app.sidebarWidth()+1, 130, "report.pdf")
	if commitFbY < 0 {
		t.Fatalf("could not find report.pdf file bar in commit mode:\n%s", readSimScreen(sim, 130, 28))
	}
	cx := app.sidebarWidth() + 7
	app.handleMouse(tcell.NewEventMouse(cx, commitFbY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(cx, commitFbY, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(cx, commitFbY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(cx, commitFbY, tcell.ButtonNone, tcell.ModNone))
	if len(opened) != 3 || !strings.HasSuffix(opened[2], "report.pdf") || !bytes.Equal(openedData[2], pdfV1) {
		t.Fatalf("commit-mode double-click did not open v1 PDF snapshot: opened=%v", opened)
	}
}

func TestPDFNeverDisplaysRawPDFObjectsUntrackedAndCommitted(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	repo, gitRun := initTestRepo(t)

	// Seed initial commit so repo has a valid HEAD.
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun("Alice", "2026-01-01T00:00:00Z", "add", ".")
	gitRun("Alice", "2026-01-01T00:00:00Z", "commit", "-qm", "init")

	// Pure-ASCII ReportLab PDF (zero NUL bytes, matching user screenshot).
	reportLabPDF := []byte(strings.Join([]string{
		"%PDF-1.4",
		"%    ReportLab Generated PDF document (opensource)",
		"1 0 obj",
		"<<",
		"/F1 2 0 R /F2 3 0 R /F3 4 0 R",
		">>",
		"endobj",
		"2 0 obj",
		"<<",
		"/BaseFont /Helvetica /Encoding /WinAnsiEncoding /Name /F1 /Subtype /Type1 /Type /Font",
		">>",
		"endobj",
		"%%EOF",
		"",
	}, "\n"))

	pdfRel := filepath.Join("output", "pdf", "bosun-estate-proposal.pdf")
	pdfAbs := filepath.Join(repo, pdfRel)
	if err := os.MkdirAll(filepath.Dir(pdfAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdfAbs, reportLabPDF, 0o644); err != nil {
		t.Fatal(err)
	}
	// Also write an extensionless file with %PDF- magic header and zero NUL bytes.
	magicAbs := filepath.Join(repo, "output", "extensionless_proposal")
	if err := os.WriteFile(magicAbs, reportLabPDF, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	wtOpts := changeset.Options{
		Source:      changeset.SourceWorkingTree,
		RepoDir:     repo,
		Mode:        changeset.ModeUnified,
		ShowSidebar: false,
		LineNumbers: true,
		HunkHeaders: true,
		Theme:       "github-dark-default",
	}
	entries, err := git.LoadIndex(ctx, wtOpts)
	if err != nil {
		t.Fatal(err)
	}
	var pdfEntry *changeset.FileEntry
	var magicEntry *changeset.FileEntry
	for i := range entries {
		switch entries[i].Path {
		case "output/pdf/bosun-estate-proposal.pdf":
			pdfEntry = &entries[i]
		case "output/extensionless_proposal":
			magicEntry = &entries[i]
		}
	}
	if pdfEntry == nil || magicEntry == nil {
		t.Fatalf("expected untracked PDF and extensionless PDF in index, got %+v", entries)
	}
	if !pdfEntry.Binary || pdfEntry.Added != 0 {
		t.Fatalf("expected untracked .pdf entry marked Binary=true with Added=0 in index, got %+v", *pdfEntry)
	}

	pdfFD := git.LoadFileDiff(ctx, wtOpts, *pdfEntry)
	if !pdfFD.Binary || len(pdfFD.Hunks) != 0 || !pdfFD.HasSizes || pdfFD.NewSize != int64(len(reportLabPDF)) {
		t.Fatalf("expected untracked .pdf diff Binary=true HasSizes=true NewSize=%d Hunks=0, got Binary=%v HasSizes=%v NewSize=%d Hunks=%d",
			len(reportLabPDF), pdfFD.Binary, pdfFD.HasSizes, pdfFD.NewSize, len(pdfFD.Hunks))
	}
	magicFD := git.LoadFileDiff(ctx, wtOpts, *magicEntry)
	if !magicFD.Binary || len(magicFD.Hunks) != 0 {
		t.Fatalf("expected extensionless %%PDF- magic header detected as Binary=true with Hunks=0, got Binary=%v Hunks=%d",
			magicFD.Binary, len(magicFD.Hunks))
	}

	// Render untracked PDF in TUI: must NOT display raw %PDF-1.4 / 1 0 obj / /BaseFont,
	// MUST display binary size + double-click hint, and double-clicking notice row opens PDF!
	app := New(wtOpts)
	var opened []string
	app.openViewerFn = func(p string) error {
		opened = append(opened, p)
		return nil
	}
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(120, 20)
	app.screen = sim
	app.width, app.height = 120, 20
	app.runCtx = ctx
	app.applyEntries([]changeset.FileEntry{*pdfEntry})
	app.onPatchLoaded(0, pdfFD)
	app.render()

	screenTxt := readSimScreen(sim, 120, 20)
	for _, forbidden := range []string{"%PDF-1.4", "ReportLab", "/BaseFont", "1 0 obj"} {
		if strings.Contains(screenTxt, forbidden) {
			t.Fatalf("PDF leaked raw internal token %q onto diff screen:\n%s", forbidden, screenTxt)
		}
	}
	if !strings.Contains(screenTxt, "Binary · added") || !strings.Contains(screenTxt, "double-click to open PDF") {
		t.Fatalf("expected Binary size summary + double-click PDF hint, got:\n%s", screenTxt)
	}

	// Double-clicking the notice row itself also opens the PDF viewer.
	noticeY := -1
	for y := 0; y < 20; y++ {
		var sb strings.Builder
		for x := 0; x < 120; x++ {
			r, _, _, _ := sim.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			sb.WriteRune(r)
		}
		if strings.Contains(sb.String(), "double-click to open PDF") {
			noticeY = y
			break
		}
	}
	if noticeY < 0 {
		t.Fatalf("notice row not found on screen")
	}
	app.handleMouse(tcell.NewEventMouse(6, noticeY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(6, noticeY, tcell.ButtonNone, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(6, noticeY, tcell.Button1, tcell.ModNone))
	app.handleMouse(tcell.NewEventMouse(6, noticeY, tcell.ButtonNone, tcell.ModNone))
	if len(opened) != 1 {
		t.Fatalf("expected double-clicking PDF notice row to open viewer, opened=%v", opened)
	}

	// Commit the ASCII ReportLab PDF (without .gitattributes binary rule) and inspect via SourceShow:
	// must STILL suppress raw %PDF-1.4 hunks and report Binary=true with HasSizes=true!
	gitRun("Alice", "2026-01-02T00:00:00Z", "add", pdfRel)
	gitRun("Alice", "2026-01-02T00:00:00Z", "commit", "-qm", "add proposal pdf")
	showOpts := wtOpts
	showOpts.Source = changeset.SourceShow
	showOpts.Target = "HEAD"
	showEntries, showDiffs, _, err := git.LoadCommitFastFirst(ctx, showOpts, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(showEntries) != 1 || !showEntries[0].Binary || len(showDiffs) != 1 || !showDiffs[0].Binary || len(showDiffs[0].Hunks) != 0 || !showDiffs[0].HasSizes {
		t.Fatalf("expected committed ASCII PDF in SourceShow to be Binary=true HasSizes=true Hunks=0, got entries=%+v diffs=%+v",
			showEntries, showDiffs)
	}
}
