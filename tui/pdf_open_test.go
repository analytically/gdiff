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
