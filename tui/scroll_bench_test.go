package tui

import (
	"fmt"
	"testing"

	"github.com/analytically/gdiff/core/changeset"
	"github.com/analytically/gdiff/diff"
	"github.com/analytically/gdiff/vcs/git"
	"github.com/gdamore/tcell/v2"
)

func BenchmarkScrollRender358Files(b *testing.B) {
	app := New(changeset.Options{
		Mode:        changeset.ModeSplit,
		ShowSidebar: true,
		LineNumbers: true,
		HunkHeaders: true,
		TabWidth:    4,
		Theme:       "tokyo-night",
		Label:       "origin/main",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		b.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(160, 48)
	app.screen = sim
	app.width, app.height = 160, 48

	entries := make([]changeset.FileEntry, 358)
	for i := range entries {
		p := fmt.Sprintf("packages/core/pkg%02d/sub%02d/file_%03d.go", i/20, (i/5)%4, i)
		entries[i] = changeset.FileEntry{Index: i, Path: p, Status: changeset.StatusModified, Added: 12, Deleted: 6}
	}
	app.applyEntries(entries)
	for i := 0; i < 40; i++ {
		patch := []byte(fmt.Sprintf(`diff --git a/%s b/%s
--- a/%s
+++ b/%s
@@ -1,5 +1,6 @@
 package pkg
-var oldVal = 1
+var newVal = 2
+var extra = 3
 func Run() { return }
`, entries[i].Path, entries[i].Path, entries[i].Path, entries[i].Path))
		app.onPatchLoaded(i, diff.ParseSingleFile(patch, entries[i]))
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		app.scrollY = (i * 3) % max(1, app.layout.totalRows-46)
		app.syncSidebarToActive()
		app.render()
	}
}

func BenchmarkCommitsModeScrollAndSwitch(b *testing.B) {
	app := New(changeset.Options{
		Mode:            changeset.ModeUnified,
		ShowSidebar:     true,
		LineNumbers:     true,
		HunkHeaders:     true,
		ShowWhitespaces: true,
		TabWidth:        4,
		Theme:           "github-dark-default",
	})
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		b.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(160, 48)
	app.screen = sim
	app.width, app.height = 160, 48
	app.showCommitsSidebar = true

	commits := make([]git.CommitMeta, 40)
	for i := range commits {
		h := fmt.Sprintf("%040x", i+1)
		commits[i] = git.CommitMeta{
			Hash:    h,
			Short:   h[:10],
			Author:  "Mathias Bogaert",
			Date:    fmt.Sprintf("%d minutes ago", (i*4)+5),
			Day:     "Dec 20, 2026",
			Subject: fmt.Sprintf("perf(kernel): optimize kernel batch %02d with register-cached softmax state", i),
			Body:    "Moves per-subgroup online softmax state into constant-indexed registers m_max[4] / l_sum[4] to avoid private memory spills and eliminate redundant global memory passes.\n\nCo-authored-by: Claude Opus <noreply@anthropic.com>",
		}
	}
	app.commits = commits
	e := changeset.FileEntry{Index: 0, Path: "attention_fp16_flash.cl", Status: changeset.StatusModified, Added: 65, Deleted: 31}
	var pb stringsBuilderWrap
	pb.WriteString("diff --git a/attention_fp16_flash.cl b/attention_fp16_flash.cl\n--- a/attention_fp16_flash.cl\n+++ b/attention_fp16_flash.cl\n@@ -1,40 +1,40 @@\n")
	for i := 0; i < 40; i++ {
		pb.WriteString("    local float smemL[2][8]; // 64 B\n")
	}
	fd := diff.ParseSingleFile([]byte(pb.String()), e)
	app.applyLoadedCommit(commits[0], []changeset.FileEntry{e}, []changeset.FileDiff{fd})
	app.render()

	b.Run("FullRenderWheel", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.scrollCommitsBy(1)
			if app.commitsScroll > 25 {
				app.commitsScroll = 0
			}
			app.render()
		}
	})
	b.Run("CommitsSidebarOnly", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.scrollCommitsBy(1)
			if app.commitsScroll > 25 {
				app.commitsScroll = 0
			}
			app.renderCommitsSidebarOnly()
		}
	})
}

type stringsBuilderWrap struct {
	buf []byte
}

func (s *stringsBuilderWrap) WriteString(v string) { s.buf = append(s.buf, v...) }
func (s *stringsBuilderWrap) String() string       { return string(s.buf) }
